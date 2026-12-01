package rulemma

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"sort"
	"strings"
)

// VersionInfo describes the exact engine, ABI, dictionary manifest, and active override layers
// of a Lemmatizer instance so consumers and HTTP APIs can verify reproducibility and detect drift.
type VersionInfo struct {
	Version           string   `json:"version"`
	ABIVersion        int      `json:"abi_version"`
	DictVersion       string   `json:"dict_version"`
	DictSchemaVersion int      `json:"dict_schema_version"`
	DictSHA256        string   `json:"dict_sha256"`
	OverridesPaths    []string `json:"overrides_paths"`
	OverridesSHA256   string   `json:"overrides_sha256"`
	OverridesCount    int      `json:"overrides_count"`
	SuffixFallback    bool     `json:"suffix_fallback"`
}

func sha256HexBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func writeHashU64(h hash.Hash, v uint64) {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], v)
	h.Write(buf[:])
}

func writeHashStr(h hash.Hash, s string) {
	writeHashU64(h, uint64(len(s)))
	h.Write([]byte(s))
}

func writeHashBool(h hash.Hash, b bool) {
	if b {
		h.Write([]byte{1})
	} else {
		h.Write([]byte{0})
	}
}

func sha256FSFile(fsys fs.FS, name string) (string, bool) {
	f, err := fsys.Open(name)
	if err != nil {
		return "", false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", false
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

var tableFileCandidates = map[string][]string{
	"lemmas":     {"lemmas.tsv.gz", "lemmas.tsv", "lemmas.json.gz", "lemmas.json"},
	"adj_forms":  {"adj_forms.tsv.gz", "adj_forms.tsv", "adj_forms.json.gz", "adj_forms.json"},
	"types":      {"types.tsv.gz", "types.tsv", "types.json.gz", "types.json"},
	"adj_noun":   {"adj_noun.tsv.gz", "adj_noun.tsv"},
	"morph":      {"morph.tsv.gz", "morph.tsv"},
	"alt_lemmas": {"alt_lemmas.tsv.gz", "alt_lemmas.tsv"},
	"paradigms":  {"paradigms.tsv.gz", "paradigms.tsv"},
	"overrides":  {"overrides.tsv"},
}

func tableKeyForFilename(clean string) (string, bool) {
	switch clean {
	case "adj_forms.tsv.gz", "adj_forms.tsv", "adj_forms.json.gz", "adj_forms.json":
		return "adj_forms", true
	case "types.tsv.gz", "types.tsv", "types.json.gz", "types.json":
		return "types", true
	case "adj_noun.tsv.gz", "adj_noun.tsv":
		return "adj_noun", true
	case "morph.tsv.gz", "morph.tsv":
		return "morph", true
	case "alt_lemmas.tsv.gz", "alt_lemmas.tsv":
		return "alt_lemmas", true
	case "paradigms.tsv.gz", "paradigms.tsv":
		return "paradigms", true
	default:
		return "", false
	}
}

func verifyManifestTableSHA(manifest *Manifest, tableKey, fname, sumHex string) error {
	if manifest == nil || len(manifest.SHA256) == 0 || fname == "" {
		return nil
	}
	if expected := manifest.SHA256[fname]; expected != "" {
		if !strings.EqualFold(expected, sumHex) {
			return fmt.Errorf("manifest sha256 mismatch for %s: got %s, expected %s", fname, sumHex, expected)
		}
		return nil
	}
	for _, cand := range tableFileCandidates[tableKey] {
		if cand != fname && manifest.SHA256[cand] != "" {
			return fmt.Errorf("manifest expects %s for table %s, got %s", cand, tableKey, fname)
		}
	}
	return nil
}

func initLazyTableSHA256(fsys fs.FS, manifest *Manifest, dst map[string]string) error {
	if fsys == nil {
		return nil
	}
	for _, key := range []string{"morph", "alt_lemmas", "paradigms"} {
		fname := firstExistingFS(fsys, tableFileCandidates[key]...)
		if fname == "" {
			continue
		}
		sum, ok := sha256FSFile(fsys, fname)
		if !ok {
			return fmt.Errorf("compute sha256 for %s", fname)
		}
		if err := verifyManifestTableSHA(manifest, key, fname, sum); err != nil {
			return err
		}
		dst[key] = sum
	}
	return nil
}

// computeEffectiveOverridesSHA256 hashes the sorted effective override table (base overrides + overlay)
// using unambiguous length-prefixed framing so embedded tabs/newlines cannot cause collisions.
func computeEffectiveOverridesSHA256(lemmas *compactStrMap, baseOverrides map[string]struct{}, overlay map[string]string) string {
	total := len(baseOverrides) + len(overlay)
	h := sha256.New()
	writeHashStr(h, "rulemma-overrides-v1")
	if total == 0 {
		writeHashU64(h, 0)
		return hex.EncodeToString(h.Sum(nil))
	}
	merged := make(map[string]string, total)
	if lemmas != nil {
		for k := range baseOverrides {
			if v, ok := lemmas.Get(k); ok {
				merged[k] = v
			}
		}
	}
	for k, v := range overlay {
		merged[k] = v
	}
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	writeHashU64(h, uint64(len(keys)))
	for _, k := range keys {
		writeHashStr(h, k)
		writeHashStr(h, merged[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// computeTableSHA256 hashes the sorted (table_key, sha256) map with length-prefixed framing.
func computeTableSHA256(tableSHA map[string]string) string {
	if len(tableSHA) == 0 {
		return ""
	}
	keys := make([]string, 0, len(tableSHA))
	for k := range tableSHA {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	writeHashStr(h, "rulemma-dict-v1")
	writeHashU64(h, uint64(len(keys)))
	for _, k := range keys {
		writeHashStr(h, k)
		writeHashStr(h, tableSHA[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// OverridesPaths returns a defensive copy of filesystem override paths layered on this Lemmatizer.
func (l *Lemmatizer) OverridesPaths() []string {
	if l == nil || len(l.overridesPaths) == 0 {
		return nil
	}
	out := make([]string, len(l.overridesPaths))
	copy(out, l.overridesPaths)
	return out
}

// OverridesSHA256 returns the deterministic SHA-256 hex digest of the effective override entries
// (base data/overrides.tsv plus any ExtraOverridesPath, WithOverrides, and WithOverridesMap layers).
func (l *Lemmatizer) OverridesSHA256() string {
	if l == nil {
		return ""
	}
	return l.overridesSHA256
}

// DictSHA256 returns the deterministic SHA-256 hex digest of the active dictionary tables
// (initialized from manifest.json or raw files in fs.FS and updated dynamically on LoadTable).
func (l *Lemmatizer) DictSHA256() string {
	if l == nil || l.shared == nil {
		return ""
	}
	return computeTableSHA256(l.shared.snapshotTableSHA())
}

// VersionInfo returns complete machine-readable version, dictionary, and override provenance metadata.
func (l *Lemmatizer) VersionInfo() VersionInfo {
	if l == nil {
		return VersionInfo{
			Version:           Version,
			ABIVersion:        ABIVersion,
			DictSchemaVersion: DictSchemaVersion,
			OverridesPaths:    []string{},
		}
	}
	dictVer := ""
	dictSchema := DictSchemaVersion
	if l.manifest != nil {
		dictVer = l.manifest.DictVersion
		if l.manifest.SchemaVersion > 0 {
			dictSchema = l.manifest.SchemaVersion
		}
	}
	paths := l.OverridesPaths()
	if paths == nil {
		paths = []string{}
	}
	return VersionInfo{
		Version:           Version,
		ABIVersion:        ABIVersion,
		DictVersion:       dictVer,
		DictSchemaVersion: dictSchema,
		DictSHA256:        l.DictSHA256(),
		OverridesPaths:    paths,
		OverridesSHA256:   l.overridesSHA256,
		OverridesCount:    l.overridesCount,
		SuffixFallback:    l.suffixFallback,
	}
}

// Fingerprint computes a deterministic, collision-resistant SHA-256 hex digest covering engine
// version, ABI, active dictionary table checksums (including LoadTable updates), effective
// override layers (base + WithOverrides + WithOverridesMap), suffix fallback mode, and normalized
// KeyOptions using unambiguous length-prefixed framing.
func (l *Lemmatizer) Fingerprint(opts KeyOptions) string {
	info := l.VersionInfo()
	profile := normalizeKeyProfile(opts.Profile)
	tok := opts.Tokenizer
	if profile == "technical" {
		tok.NormalizeHomoglyphs = true
		tok.SplitNumberUnit = true
	}

	h := sha256.New()
	writeHashStr(h, "rulemma-fp-v1")
	writeHashStr(h, info.Version)
	writeHashU64(h, uint64(info.ABIVersion))
	writeHashStr(h, info.DictVersion)
	writeHashU64(h, uint64(info.DictSchemaVersion))
	writeHashStr(h, info.DictSHA256)
	writeHashStr(h, info.OverridesSHA256)
	writeHashBool(h, info.SuffixFallback)
	writeHashBool(h, opts.Semantic)
	writeHashStr(h, profile)
	writeHashBool(h, tok.NormalizeHomoglyphs)
	writeHashBool(h, tok.SplitHyphens)
	writeHashBool(h, tok.SplitNumberUnit)
	writeHashBool(h, tok.CompactCodes)
	writeHashBool(h, opts.PreservePrepBindings)
	writeHashBool(h, opts.BindPurposePrep)

	writeSet := func(set map[string]struct{}, isNilDefault bool) {
		if isNilDefault {
			h.Write([]byte{0}) // explicit nil-default tag
			return
		}
		h.Write([]byte{1}) // explicit custom set tag
		items := make([]string, 0, len(set))
		for s := range set {
			items = append(items, s)
		}
		sort.Strings(items)
		writeHashU64(h, uint64(len(items)))
		for _, s := range items {
			writeHashStr(h, s)
		}
	}

	writeSet(opts.StopWords, opts.StopWords == nil)
	writeSet(opts.KeepWords, false)
	writeSet(opts.ExcludeAdjToNoun, false)

	return hex.EncodeToString(h.Sum(nil))
}
