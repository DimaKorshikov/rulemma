// Package rulemma provides a fast, dictionary-backed Russian & e-commerce lemmatizer,
// lemma-key normalizer, adjective agreement engine, and SEO name builder.
//
// Dictionaries are read-only after Load, making every method safe for concurrent use
// across goroutines with zero lock contention.
//
// Official website: https://rulemma.ru/ (browser WASM demo: https://rulemma.ru/tools/,
// documentation: https://rulemma.ru/api/).
package rulemma

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

// DefaultKeyStopWords are service & commercial words excluded from LemmaKey and SemanticKey.
// Negation markers ("без", "не", "нет") are intentionally NOT excluded so opposite queries
// (e.g. "шоколад без сахара" vs "шоколад с сахаром") never collide.
var DefaultKeyStopWords = map[string]struct{}{
	"в": {}, "во": {}, "на": {}, "для": {}, "и": {}, "с": {}, "со": {}, "по": {},
	"из": {}, "от": {}, "до": {}, "под": {}, "к": {}, "у": {}, "о": {},
	"об": {}, "а": {}, "или": {}, "купить": {}, "цена": {}, "цены": {},
	"недорого": {}, "дешево": {}, "магазин": {},
}

// GeneralKeyStopWords contains only neutral Russian prepositions and conjunctions
// (no commercial terms like "купить"/"магазин" and no negations like "без"/"не").
var GeneralKeyStopWords = map[string]struct{}{
	"в": {}, "во": {}, "на": {}, "для": {}, "и": {}, "с": {}, "со": {}, "по": {},
	"из": {}, "от": {}, "до": {}, "под": {}, "к": {}, "у": {}, "о": {},
	"об": {}, "а": {}, "или": {},
}

// EcommerceKeyStopWords is an explicit alias for the e-commerce stop-word profile (same as DefaultKeyStopWords).
var EcommerceKeyStopWords = map[string]struct{}{
	"в": {}, "во": {}, "на": {}, "для": {}, "и": {}, "с": {}, "со": {}, "по": {},
	"из": {}, "от": {}, "до": {}, "под": {}, "к": {}, "у": {}, "о": {},
	"об": {}, "а": {}, "или": {}, "купить": {}, "цена": {}, "цены": {},
	"недорого": {}, "дешево": {}, "магазин": {},
}

// DefaultSEONameStopWords are prepositions ignored during SEO name deduplication.
var DefaultSEONameStopWords = map[string]struct{}{
	"и": {}, "в": {}, "на": {}, "с": {}, "по": {}, "для": {},
	"из": {}, "к": {}, "о": {}, "от": {}, "до": {},
}

// WordSource constants returned by LookupWord.
const (
	SourceOverride = "override"
	SourceDict     = "dict"
	SourceRule     = "rule"
	SourceOOV      = "oov"
)

// sharedTables holds lazily loaded and optional dictionary tables shared across
// a Lemmatizer and any zero-copy overlay views created via WithOverrides.
type sharedTables struct {
	fsys          fs.FS
	manifest      *Manifest
	types         atomic.Pointer[map[string]GramInfo]
	adjForms      atomic.Pointer[adjFormsTable]
	adjToNoun     atomic.Pointer[compactStrMap]
	morphMu       sync.Mutex
	morphTried    atomic.Bool
	altTried      atomic.Bool
	morphStore    atomic.Pointer[morphStore]
	paradigmMu    sync.Mutex
	paradigmTried atomic.Bool
	paradigmStore atomic.Pointer[paradigmStore]
	tableSHAMu    sync.RWMutex
	tableSHA      map[string]string
}

func (s *sharedTables) clearTableSHA(key string) {
	if s == nil {
		return
	}
	s.tableSHAMu.Lock()
	delete(s.tableSHA, key)
	s.tableSHAMu.Unlock()
}

func (s *sharedTables) verifyLazyTable(key, fname, sumHex string) bool {
	if s == nil {
		return false
	}
	if err := verifyManifestTableSHA(s.manifest, key, fname, sumHex); err != nil {
		s.clearTableSHA(key)
		return false
	}
	s.tableSHAMu.Lock()
	defer s.tableSHAMu.Unlock()
	if s.tableSHA == nil {
		s.tableSHA = make(map[string]string, 8)
	}
	if expected := s.tableSHA[key]; expected != "" {
		if !strings.EqualFold(expected, sumHex) {
			delete(s.tableSHA, key)
			return false
		}
		return true
	}
	s.tableSHA[key] = sumHex
	return true
}

func (s *sharedTables) snapshotTableSHA() map[string]string {
	if s == nil {
		return nil
	}
	s.tableSHAMu.RLock()
	defer s.tableSHAMu.RUnlock()
	if len(s.tableSHA) == 0 {
		return nil
	}
	cp := make(map[string]string, len(s.tableSHA))
	for k, v := range s.tableSHA {
		cp[k] = v
	}
	return cp
}

// Lemmatizer holds preloaded immutable dictionaries for fast concurrent Russian morphology.
type Lemmatizer struct {
	shared          *sharedTables
	lemmas          *compactStrMap
	overrides       map[string]struct{}
	overlay         map[string]string
	overridesPaths  []string
	overridesSHA256 string
	manifest        *Manifest
	suffixFallback  bool
	overridesCount  int
}

// Stats describes loaded dictionary sizes.
type Stats struct {
	Lemmas        int
	Types         int
	AdjForms      int
	AdjNoun       int
	Overrides     int
	Morph         int
	AltLemmas     int
	Paradigms     int
	ParadigmWords int
}

// Load initializes a Lemmatizer from dataDir using default options.
func Load(dataDir string) (*Lemmatizer, error) {
	return LoadWithOptions(dataDir, Options{})
}

// LoadWithOptions initializes a Lemmatizer from dataDir with custom options.
func LoadWithOptions(dataDir string, opts Options) (*Lemmatizer, error) {
	info, err := os.Stat(dataDir)
	if err != nil {
		return nil, fmt.Errorf("stat data dir %s: %w", dataDir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("data path %s is not a directory", dataDir)
	}
	return loadFS(os.DirFS(dataDir), dataDir, opts)
}

// LoadWithOverrides initializes a Lemmatizer from dataDir and layers one or more
// TSV/TSV.GZ override files in order (later entries win) on top of data/overrides.tsv.
func LoadWithOverrides(dataDir string, overridesPaths ...string) (*Lemmatizer, error) {
	base, err := Load(dataDir)
	if err != nil {
		return nil, err
	}
	if len(overridesPaths) == 0 {
		return base, nil
	}
	return base.WithOverrides(overridesPaths...)
}

// LoadFS initializes a Lemmatizer from an fs.FS (such as embed.FS, os.DirFS, or MemoryFS).
// If opts.ExtraOverridesPath is set, it is loaded from the local filesystem on top of base overrides.
func LoadFS(fsys fs.FS, opts Options) (*Lemmatizer, error) {
	return loadFS(fsys, "fs.FS", opts)
}

// LoadMemory initializes a Lemmatizer directly from in-memory dictionary byte slices
// (e.g. files fetched on demand in WebAssembly or loaded from object storage).
// Only lemmas.tsv.gz (or lemmas.tsv) is required; optional tables can be included here
// or loaded later via LoadTable.
func LoadMemory(files map[string][]byte, opts Options) (*Lemmatizer, error) {
	return loadFS(NewMemoryFS(files), "memory", opts)
}

func loadFS(fsys fs.FS, label string, opts Options) (*Lemmatizer, error) {
	manifest, err := LoadManifestFS(fsys)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		manifest = nil
	}

	var (
		typesMap   map[string]GramInfo
		typesSum   string
		adjForms   *adjFormsTable
		adjFormSum string
		adjToNoun  *compactStrMap
		adjNounSum string
		auxErr     error
		wg         sync.WaitGroup
	)
	loadAux := func() {
		var (
			fname string
			sum   string
			lerr  error
		)
		if typesMap, fname, sum, lerr = loadTypesFS(fsys); lerr != nil {
			auxErr = lerr
			return
		}
		if fname != "" {
			if lerr = verifyManifestTableSHA(manifest, "types", fname, sum); lerr != nil {
				auxErr = lerr
				return
			}
			typesSum = sum
		}
		if adjForms, fname, sum, lerr = loadAdjFormsFS(fsys); lerr != nil {
			auxErr = lerr
			return
		}
		if fname != "" {
			if lerr = verifyManifestTableSHA(manifest, "adj_forms", fname, sum); lerr != nil {
				auxErr = lerr
				return
			}
			adjFormSum = sum
		}
		if adjToNoun, fname, sum, lerr = loadAdjNounFS(fsys); lerr != nil {
			auxErr = lerr
			return
		}
		if fname != "" {
			if lerr = verifyManifestTableSHA(manifest, "adj_noun", fname, sum); lerr != nil {
				auxErr = lerr
				return
			}
			adjNounSum = sum
		}
	}

	parallel := runtime.GOMAXPROCS(0) > 1
	if parallel {
		wg.Add(1)
		go func() {
			defer wg.Done()
			loadAux()
		}()
	}

	lemmas, lemmasFile, lemmasSum, err := loadLemmasFS(fsys, label)
	if err != nil {
		if parallel {
			wg.Wait()
		}
		return nil, err
	}
	if err := verifyManifestTableSHA(manifest, "lemmas", lemmasFile, lemmasSum); err != nil {
		if parallel {
			wg.Wait()
		}
		return nil, err
	}
	overrides := make(map[string]struct{}, 512)
	ovCnt := 0
	ovSum := ""
	if _, err := fs.Stat(fsys, "overrides.tsv"); err == nil {
		n, sum, err := applyOverridesFS(lemmas, overrides, fsys, "overrides.tsv")
		if err != nil {
			if parallel {
				wg.Wait()
			}
			return nil, fmt.Errorf("load overrides.tsv: %w", err)
		}
		if err := verifyManifestTableSHA(manifest, "overrides", "overrides.tsv", sum); err != nil {
			if parallel {
				wg.Wait()
			}
			return nil, err
		}
		ovSum = sum
		ovCnt += n
	}
	var overlay map[string]string
	if opts.ExtraOverridesPath != "" {
		overlay = make(map[string]string, 64)
		n, err := readOverridesMapFile(overlay, opts.ExtraOverridesPath)
		if err != nil {
			if parallel {
				wg.Wait()
			}
			return nil, fmt.Errorf("load extra overrides %s: %w", opts.ExtraOverridesPath, err)
		}
		if len(overlay) == 0 {
			overlay = nil
		}
		ovCnt += n
	}
	lemmas.freeze()

	if parallel {
		wg.Wait()
	} else {
		loadAux()
	}
	if auxErr != nil {
		return nil, auxErr
	}

	tableSHA := make(map[string]string, 8)
	if lemmasSum != "" {
		tableSHA["lemmas"] = lemmasSum
	}
	if typesSum != "" {
		tableSHA["types"] = typesSum
	}
	if adjFormSum != "" {
		tableSHA["adj_forms"] = adjFormSum
	}
	if adjNounSum != "" {
		tableSHA["adj_noun"] = adjNounSum
	}
	if ovSum != "" {
		tableSHA["overrides"] = ovSum
	}
	if err := initLazyTableSHA256(fsys, manifest, tableSHA); err != nil {
		return nil, err
	}
	shared := &sharedTables{
		fsys:     fsys,
		manifest: manifest,
		tableSHA: tableSHA,
	}
	if len(typesMap) > 0 {
		tm := typesMap
		shared.types.Store(&tm)
	}
	if adjForms != nil {
		shared.adjForms.Store(adjForms)
	}
	if adjToNoun != nil {
		shared.adjToNoun.Store(adjToNoun)
	}
	var ovPaths []string
	if opts.ExtraOverridesPath != "" {
		ovPaths = []string{opts.ExtraOverridesPath}
	}
	lem := &Lemmatizer{
		shared:          shared,
		lemmas:          lemmas,
		overrides:       overrides,
		overlay:         overlay,
		overridesPaths:  ovPaths,
		overridesSHA256: computeEffectiveOverridesSHA256(lemmas, overrides, overlay),
		manifest:        manifest,
		suffixFallback:  !opts.DisableSuffixFallback,
		overridesCount:  ovCnt,
	}
	if opts.PreloadAll {
		lem.Preload()
	}
	return lem, nil
}

// WithOverrides returns a lightweight zero-copy Lemmatizer sharing all base dictionary arenas
// (lemmas, adj_forms, types, adj_noun, morph, paradigms) with the receiver, layered with one
// or more TSV/TSV.GZ override files applied in order (later entries win).
// Designed for multi-tenant servers holding dozens of domain override profiles at near-zero RAM.
func (l *Lemmatizer) WithOverrides(paths ...string) (*Lemmatizer, error) {
	if l == nil || l.shared == nil {
		return nil, fmt.Errorf("cannot layer overrides onto nil or uninitialized Lemmatizer")
	}
	overlay := make(map[string]string, len(l.overlay)+64)
	for k, v := range l.overlay {
		overlay[k] = v
	}
	ovPaths := make([]string, 0, len(l.overridesPaths)+len(paths))
	ovPaths = append(ovPaths, l.overridesPaths...)
	added := 0
	for _, p := range paths {
		if p == "" {
			continue
		}
		n, err := readOverridesMapFile(overlay, p)
		if err != nil {
			return nil, fmt.Errorf("load overlay overrides %s: %w", p, err)
		}
		ovPaths = append(ovPaths, p)
		added += n
	}
	if len(overlay) == 0 {
		overlay = nil
	}
	return &Lemmatizer{
		shared:          l.shared,
		lemmas:          l.lemmas,
		overrides:       l.overrides,
		overlay:         overlay,
		overridesPaths:  ovPaths,
		overridesSHA256: computeEffectiveOverridesSHA256(l.lemmas, l.overrides, overlay),
		manifest:        l.manifest,
		suffixFallback:  l.suffixFallback,
		overridesCount:  l.overridesCount + added,
	}, nil
}

// WithOverridesMap returns a lightweight zero-copy Lemmatizer sharing all base dictionary arenas
// with the receiver, layered with an immutable copy of entries (word -> lemma).
// Keys are normalized deterministically (lowercase, trimmed, ё -> е). Returns an error if
// any key/value contains invalid UTF-8 or embedded NUL bytes, or if two entries normalize to
// the same key with conflicting lemmas.
func (l *Lemmatizer) WithOverridesMap(entries map[string]string) (*Lemmatizer, error) {
	if l == nil || l.shared == nil {
		return nil, fmt.Errorf("cannot layer overrides onto nil or uninitialized Lemmatizer")
	}
	overlay := make(map[string]string, len(l.overlay)+len(entries))
	for k, v := range l.overlay {
		overlay[k] = v
	}
	rawKeys := make([]string, 0, len(entries))
	for rawW := range entries {
		rawKeys = append(rawKeys, rawW)
	}
	sort.Strings(rawKeys)

	type normEntry struct {
		rawKey string
		lemma  string
	}
	seenNorm := make(map[string]normEntry, len(rawKeys))
	added := 0
	for _, rawW := range rawKeys {
		rawL := entries[rawW]
		if !utf8.ValidString(rawW) || !utf8.ValidString(rawL) {
			return nil, fmt.Errorf("invalid UTF-8 in override entry")
		}
		if strings.IndexByte(rawW, 0) >= 0 || strings.IndexByte(rawL, 0) >= 0 {
			return nil, fmt.Errorf("override entry must not contain NUL byte")
		}
		wn := normYo(strings.ToLower(strings.TrimSpace(rawW)))
		lm := normYo(strings.ToLower(strings.TrimSpace(rawL)))
		if wn == "" || lm == "" {
			continue
		}
		if prev, exists := seenNorm[wn]; exists {
			if prev.lemma != lm {
				return nil, fmt.Errorf("conflicting overrides for normalized key %q (%q -> %q vs %q -> %q)", wn, prev.rawKey, prev.lemma, rawW, lm)
			}
			continue
		}
		seenNorm[wn] = normEntry{rawKey: rawW, lemma: lm}
		overlay[wn] = lm
		added++
	}
	if len(overlay) == 0 {
		overlay = nil
	}
	var ovPaths []string
	if len(l.overridesPaths) > 0 {
		ovPaths = make([]string, len(l.overridesPaths))
		copy(ovPaths, l.overridesPaths)
	}
	return &Lemmatizer{
		shared:          l.shared,
		lemmas:          l.lemmas,
		overrides:       l.overrides,
		overlay:         overlay,
		overridesPaths:  ovPaths,
		overridesSHA256: computeEffectiveOverridesSHA256(l.lemmas, l.overrides, overlay),
		manifest:        l.manifest,
		suffixFallback:  l.suffixFallback,
		overridesCount:  l.overridesCount + added,
	}, nil
}

// WithOverridesBytes returns a lightweight zero-copy Lemmatizer sharing all base dictionary arenas
// with the receiver, layered with one or more in-memory TSV or gzip-compressed TSV (.tsv.gz) override blobs.
// Useful in WebAssembly, embedded, or service environments without local filesystem paths.
// As with WithOverrides(paths...), later lines override earlier ones and OverridesCount reflects accepted TSV lines.
// Each decompressed blob is capped at 32 MiB to guard against unbounded gzip expansion.
func (l *Lemmatizer) WithOverridesBytes(blobs ...[]byte) (*Lemmatizer, error) {
	const maxOverridesBlobBytes = 32 * 1024 * 1024
	if l == nil || l.shared == nil {
		return nil, fmt.Errorf("cannot layer overrides onto nil or uninitialized Lemmatizer")
	}
	overlay := make(map[string]string, len(l.overlay)+64)
	for k, v := range l.overlay {
		overlay[k] = v
	}
	added := 0
	for i, blob := range blobs {
		if len(blob) == 0 {
			continue
		}
		var r io.Reader = bytes.NewReader(blob)
		var gz *gzip.Reader
		if len(blob) >= 2 && blob[0] == 0x1f && blob[1] == 0x8b {
			var err error
			gz, err = gzip.NewReader(bytes.NewReader(blob))
			if err != nil {
				return nil, fmt.Errorf("open gzip overrides blob #%d: %w", i, err)
			}
			r = gz
		}
		raw, err := io.ReadAll(io.LimitReader(r, maxOverridesBlobBytes+1))
		if gz != nil {
			_ = gz.Close()
		}
		if err != nil {
			return nil, fmt.Errorf("read overrides blob #%d: %w", i, err)
		}
		if len(raw) > maxOverridesBlobBytes {
			return nil, fmt.Errorf("overrides blob #%d exceeds maximum decompressed size (%d bytes)", i, maxOverridesBlobBytes)
		}
		if !utf8.Valid(raw) {
			return nil, fmt.Errorf("invalid UTF-8 in overrides blob #%d", i)
		}
		if bytes.IndexByte(raw, 0) >= 0 {
			return nil, fmt.Errorf("overrides blob #%d must not contain NUL byte", i)
		}
		n, err := readOverridesMapReader(overlay, bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("parse overrides blob #%d: %w", i, err)
		}
		added += n
	}
	if len(overlay) == 0 {
		overlay = nil
	}
	var ovPaths []string
	if len(l.overridesPaths) > 0 {
		ovPaths = make([]string, len(l.overridesPaths))
		copy(ovPaths, l.overridesPaths)
	}
	return &Lemmatizer{
		shared:          l.shared,
		lemmas:          l.lemmas,
		overrides:       l.overrides,
		overlay:         overlay,
		overridesPaths:  ovPaths,
		overridesSHA256: computeEffectiveOverridesSHA256(l.lemmas, l.overrides, overlay),
		manifest:        l.manifest,
		suffixFallback:  l.suffixFallback,
		overridesCount:  l.overridesCount + added,
	}, nil
}

// LoadTable loads or replaces an optional dictionary table from raw (plain or .gz) bytes
// into an already initialized Lemmatizer (concurrency-safe). Useful for on-demand lazy loading
// in WebAssembly browsers without bundling every table into the initial .wasm binary.
// Supported table names: adj_forms.tsv[.gz], types.tsv[.gz], adj_noun.tsv[.gz],
// morph.tsv[.gz], alt_lemmas.tsv[.gz], paradigms.tsv[.gz].
func (l *Lemmatizer) LoadTable(name string, data []byte) error {
	if l == nil || l.shared == nil {
		return fmt.Errorf("cannot load table onto nil or uninitialized Lemmatizer")
	}
	clean := path.Base(strings.TrimSpace(name))
	if len(data) == 0 {
		return fmt.Errorf("empty table data for %s", clean)
	}
	tableKey, ok := tableKeyForFilename(clean)
	if !ok {
		return fmt.Errorf("unsupported optional table %q", name)
	}
	sumHex := sha256HexBytes(data)
	if err := verifyManifestTableSHA(l.manifest, tableKey, clean, sumHex); err != nil {
		return err
	}
	mfs := NewMemoryFS(map[string][]byte{clean: data})

	switch tableKey {
	case "adj_forms":
		t, _, _, err := loadAdjFormsFS(mfs)
		if err != nil {
			return err
		}
		if t == nil || t.Len() == 0 {
			return fmt.Errorf("empty or malformed table %s", clean)
		}
		l.shared.tableSHAMu.Lock()
		l.shared.adjForms.Store(t)
		if l.shared.tableSHA == nil {
			l.shared.tableSHA = make(map[string]string, 8)
		}
		l.shared.tableSHA["adj_forms"] = sumHex
		l.shared.tableSHAMu.Unlock()
		return nil
	case "types":
		t, _, _, err := loadTypesFS(mfs)
		if err != nil {
			return err
		}
		if len(t) == 0 {
			return fmt.Errorf("empty or malformed table %s", clean)
		}
		l.shared.tableSHAMu.Lock()
		l.shared.types.Store(&t)
		if l.shared.tableSHA == nil {
			l.shared.tableSHA = make(map[string]string, 8)
		}
		l.shared.tableSHA["types"] = sumHex
		l.shared.tableSHAMu.Unlock()
		return nil
	case "adj_noun":
		t, _, _, err := loadAdjNounFS(mfs)
		if err != nil {
			return err
		}
		if t == nil || t.Len() == 0 {
			return fmt.Errorf("empty or malformed table %s", clean)
		}
		l.shared.tableSHAMu.Lock()
		l.shared.adjToNoun.Store(t)
		if l.shared.tableSHA == nil {
			l.shared.tableSHA = make(map[string]string, 8)
		}
		l.shared.tableSHA["adj_noun"] = sumHex
		l.shared.tableSHAMu.Unlock()
		return nil
	case "morph":
		l.shared.morphMu.Lock()
		defer l.shared.morphMu.Unlock()
		m, _, _, err := loadMorphFS(mfs)
		if err != nil {
			return err
		}
		if m == nil || m.Len() == 0 {
			return fmt.Errorf("empty or malformed table %s", clean)
		}
		var alt *compactStrMap
		var altG *compactStrMap
		var altN *compactStrMap
		if cur := l.shared.morphStore.Load(); cur != nil {
			alt = cur.altLemmas
			altG = cur.altGenders
			altN = cur.altNumbers
		}
		l.shared.tableSHAMu.Lock()
		l.shared.morphStore.Store(&morphStore{morph: m, altLemmas: alt, altGenders: altG, altNumbers: altN})
		l.shared.morphTried.Store(true)
		if l.shared.tableSHA == nil {
			l.shared.tableSHA = make(map[string]string, 8)
		}
		l.shared.tableSHA["morph"] = sumHex
		l.shared.tableSHAMu.Unlock()
		return nil
	case "alt_lemmas":
		l.shared.morphMu.Lock()
		defer l.shared.morphMu.Unlock()
		a, ag, an, _, _, err := loadAltLemmasFS(mfs)
		if err != nil {
			return err
		}
		if a == nil || a.Len() == 0 {
			return fmt.Errorf("empty or malformed table %s", clean)
		}
		var m *compactU32Map
		if cur := l.shared.morphStore.Load(); cur != nil {
			m = cur.morph
		}
		l.shared.tableSHAMu.Lock()
		l.shared.morphStore.Store(&morphStore{morph: m, altLemmas: a, altGenders: ag, altNumbers: an})
		l.shared.altTried.Store(true)
		if l.shared.tableSHA == nil {
			l.shared.tableSHA = make(map[string]string, 8)
		}
		l.shared.tableSHA["alt_lemmas"] = sumHex
		l.shared.tableSHAMu.Unlock()
		return nil
	case "paradigms":
		l.shared.paradigmMu.Lock()
		defer l.shared.paradigmMu.Unlock()
		ps, _, _, err := loadParadigmsFS(mfs)
		if err != nil {
			return err
		}
		if ps == nil || ps.words == nil || ps.words.Len() == 0 {
			return fmt.Errorf("empty or malformed table %s", clean)
		}
		l.shared.tableSHAMu.Lock()
		l.shared.paradigmStore.Store(ps)
		l.shared.paradigmTried.Store(true)
		if l.shared.tableSHA == nil {
			l.shared.tableSHA = make(map[string]string, 8)
		}
		l.shared.tableSHA["paradigms"] = sumHex
		l.shared.tableSHAMu.Unlock()
		return nil
	default:
		return fmt.Errorf("unsupported optional table %q", name)
	}
}

func (l *Lemmatizer) ensureMorph() {
	if l == nil || l.shared == nil {
		return
	}
	if l.shared.morphTried.Load() && l.shared.altTried.Load() {
		return
	}
	l.shared.morphMu.Lock()
	defer l.shared.morphMu.Unlock()
	needMorph := !l.shared.morphTried.Load()
	needAlt := !l.shared.altTried.Load()
	if !needMorph && !needAlt {
		return
	}
	if l.shared.fsys != nil {
		var m *compactU32Map
		var a *compactStrMap
		var ag *compactStrMap
		var an *compactStrMap
		if cur := l.shared.morphStore.Load(); cur != nil {
			m = cur.morph
			a = cur.altLemmas
			ag = cur.altGenders
			an = cur.altNumbers
		}
		if needMorph && m == nil {
			if loaded, fname, sum, err := loadMorphFS(l.shared.fsys); err == nil && loaded != nil && loaded.Len() > 0 {
				if l.shared.verifyLazyTable("morph", fname, sum) {
					m = loaded
				}
			} else {
				l.shared.clearTableSHA("morph")
			}
		}
		if needAlt && a == nil {
			if loaded, loadedG, loadedN, fname, sum, err := loadAltLemmasFS(l.shared.fsys); err == nil && loaded != nil && loaded.Len() > 0 {
				if l.shared.verifyLazyTable("alt_lemmas", fname, sum) {
					a = loaded
					ag = loadedG
					an = loadedN
				}
			} else {
				l.shared.clearTableSHA("alt_lemmas")
			}
		}
		if m != nil || a != nil {
			l.shared.morphStore.Store(&morphStore{morph: m, altLemmas: a, altGenders: ag, altNumbers: an})
		}
	}
	if needMorph {
		l.shared.morphTried.Store(true)
	}
	if needAlt {
		l.shared.altTried.Store(true)
	}
}

func (l *Lemmatizer) ensureParadigms() {
	if l == nil || l.shared == nil {
		return
	}
	if l.shared.paradigmTried.Load() {
		return
	}
	l.shared.paradigmMu.Lock()
	defer l.shared.paradigmMu.Unlock()
	if l.shared.paradigmTried.Load() {
		return
	}
	if l.shared.fsys != nil {
		if ps, fname, sum, err := loadParadigmsFS(l.shared.fsys); err == nil && ps != nil && ps.words != nil && ps.words.Len() > 0 {
			if l.shared.verifyLazyTable("paradigms", fname, sum) {
				l.shared.paradigmStore.Store(ps)
			}
		} else {
			l.shared.clearTableSHA("paradigms")
		}
	}
	l.shared.paradigmTried.Store(true)
}

// Preload eagerly loads the optional v0.3 morphology and inflection tables (normally loaded lazily on first use).
func (l *Lemmatizer) Preload() {
	if runtime.GOMAXPROCS(0) > 1 {
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			l.ensureParadigms()
		}()
		l.ensureMorph()
		wg.Wait()
		return
	}
	l.ensureMorph()
	l.ensureParadigms()
}

// Manifest returns a defensive copy of the dictionary manifest loaded alongside the dictionaries, or nil if absent.
func (l *Lemmatizer) Manifest() *Manifest {
	if l == nil || l.manifest == nil {
		return nil
	}
	return l.manifest.clone()
}

func (l *Lemmatizer) getTypesMap() map[string]GramInfo {
	if l == nil || l.shared == nil {
		return nil
	}
	if p := l.shared.types.Load(); p != nil {
		return *p
	}
	return nil
}

func (l *Lemmatizer) lookupAdjToNoun(lm string) (string, bool) {
	if l == nil || l.shared == nil {
		return "", false
	}
	if t := l.shared.adjToNoun.Load(); t != nil {
		return t.Get(lm)
	}
	return "", false
}

// Stats returns dictionary entry counts.
func (l *Lemmatizer) Stats() Stats {
	if l == nil {
		return Stats{}
	}
	pCnt, pwCnt := 0, 0
	mCnt, altCnt := 0, 0
	adjFormsCnt, adjNounCnt := 0, 0
	if l.shared != nil {
		if ps := l.shared.paradigmStore.Load(); ps != nil {
			if len(ps.defs) > 1 {
				pCnt = len(ps.defs) - 1
			}
			pwCnt = ps.words.Len()
		}
		if ms := l.shared.morphStore.Load(); ms != nil {
			mCnt = ms.morph.Len()
			altCnt = ms.altLemmas.Len()
		}
		adjFormsCnt = l.shared.adjForms.Load().Len()
		adjNounCnt = l.shared.adjToNoun.Load().Len()
	}
	return Stats{
		Lemmas:        l.lemmas.Len(),
		Types:         len(l.getTypesMap()),
		AdjForms:      adjFormsCnt,
		AdjNoun:       adjNounCnt,
		Overrides:     l.overridesCount,
		Morph:         mCnt,
		AltLemmas:     altCnt,
		Paradigms:     pCnt,
		ParadigmWords: pwCnt,
	}
}

// normYo normalizes Russian ё/Ё to е/е for consistent dictionary lookup.
func normYo(s string) string {
	if !strings.ContainsAny(s, "ёЁ") {
		return s
	}
	r := strings.ReplaceAll(s, "ё", "е")
	return strings.ReplaceAll(r, "Ё", "е")
}

// isTokenRune matches Cyrillic, Latin, digits, and internal hyphens.
func isWordRune(r rune) bool {
	return (r >= 'а' && r <= 'я') || (r >= 'А' && r <= 'Я') || r == 'ё' || r == 'Ё' ||
		(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9')
}

// hasCyrillic reports whether s contains at least one Cyrillic rune.
func hasCyrillic(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			for _, r := range s[i:] {
				if (r >= 'а' && r <= 'я') || (r >= 'А' && r <= 'Я') || r == 'ё' || r == 'Ё' {
					return true
				}
			}
			return false
		}
	}
	return false
}

// Tokenize extracts lowercase alphanumeric/hyphen tokens in a single fast pass (no regex).
// Consecutive hyphens (e.g. "a--b") act as token separators, matching Python's regex tokenizer.
func Tokenize(text string) []string {
	toks, _, _ := tokenizeDetailed(text, false, false)
	return toks
}

func tokenizeWithSepAndSpace(text string) ([]string, []bool, []bool) {
	hasClauseSep := strings.ContainsAny(text, ",;")
	hasNonHSpace := false
	for i := 0; i < len(text); i++ {
		b := text[i]
		if b < 0x80 && b != ' ' && b != '\t' && b != '-' &&
			!(b >= 'a' && b <= 'z') && !(b >= 'A' && b <= 'Z') && !(b >= '0' && b <= '9') {
			hasNonHSpace = true
			break
		}
	}
	if !hasNonHSpace && strings.ContainsRune(text, '-') {
		hasNonHSpace = strings.HasPrefix(text, "-") || strings.HasSuffix(text, "-") ||
			strings.Contains(text, "- ") || strings.Contains(text, " -") ||
			strings.Contains(text, "-\t") || strings.Contains(text, "\t-") ||
			strings.Contains(text, "-\u00a0") || strings.Contains(text, "\u00a0-") ||
			strings.Contains(text, "--")
	}
	if !hasNonHSpace && !hasClauseSep {
		for _, r := range text {
			if r >= 0x80 && !isWordRune(r) && r != '\u00a0' {
				hasNonHSpace = true
				break
			}
		}
	}
	if !hasClauseSep && !hasNonHSpace {
		return Tokenize(text), nil, nil
	}
	return tokenizeDetailed(text, hasClauseSep, hasNonHSpace)
}

func tokenizeDetailed(text string, trackSep, trackSpace bool) ([]string, []bool, []bool) {
	var tokens []string
	var afterSep []bool
	var prevSpace []bool
	var buf strings.Builder
	buf.Grow(32)
	prevHyphen := false
	pendingSep := false
	hasPrevTok := false
	gapLen := 0
	gapOnlySpace := false

	flush := func() {
		if buf.Len() == 0 {
			prevHyphen = false
			return
		}
		raw := buf.String()
		hadTrailingHyphen := strings.HasSuffix(raw, "-")
		tok := strings.Trim(raw, "-")
		buf.Reset()
		prevHyphen = false
		if tok != "" {
			tokens = append(tokens, tok)
			if trackSep {
				afterSep = append(afterSep, pendingSep)
			}
			if trackSpace {
				prevSpace = append(prevSpace, hasPrevTok && gapLen > 0 && gapOnlySpace)
			}
			hasPrevTok = true
			pendingSep = false
			if hadTrailingHyphen {
				gapLen = 1
				gapOnlySpace = false
			} else {
				gapLen = 0
				gapOnlySpace = false
			}
		} else if hadTrailingHyphen {
			gapLen++
			gapOnlySpace = false
		}
	}

	for _, r := range text {
		if isWordRune(r) {
			buf.WriteRune(unicode.ToLower(r))
			prevHyphen = false
		} else if r == '-' && buf.Len() > 0 && !prevHyphen {
			buf.WriteByte('-')
			prevHyphen = true
		} else {
			flush()
			if trackSep && (r == ',' || r == ';') {
				pendingSep = true
			}
			if trackSpace {
				isHSpace := r == ' ' || r == '\t' || r == '\u00a0'
				if gapLen == 0 {
					gapOnlySpace = isHSpace
				} else if !isHSpace {
					gapOnlySpace = false
				}
				gapLen++
			}
		}
	}
	flush()
	return tokens, afterSep, prevSpace
}

// NormalizePhrase tokenizes text into lowercase alphanumeric/hyphen tokens, strips
// surrounding punctuation and repeated whitespace, and joins them with a single space.
// When keepYo is false (recommended for caching and deduplication), 'ё'/'Ё' is normalized to 'е'.
func NormalizePhrase(text string, keepYo bool) string {
	toks := Tokenize(text)
	if len(toks) == 0 {
		return ""
	}
	if !keepYo {
		for i, t := range toks {
			toks[i] = normYo(t)
		}
	}
	return strings.Join(toks, " ")
}

// MakeStopWords builds a normalized stop-word set for LemmaKeyWithStop and SemanticKeyWithStop.
// Each word is trimmed, lowercased, and stored in both original and ё->е normalized forms.
func MakeStopWords(words []string) map[string]struct{} {
	out := make(map[string]struct{}, len(words))
	for _, w := range words {
		w = strings.ToLower(strings.TrimSpace(w))
		if w == "" {
			continue
		}
		out[w] = struct{}{}
		if wn := normYo(w); wn != w {
			out[wn] = struct{}{}
		}
	}
	return out
}

// LookupWord returns the normalized lemma (ё -> е) for a single token along with its provenance:
//   - SourceOverride ("override"): matched an explicit rule in overrides.tsv / ExtraOverridesPath;
//   - SourceDict ("dict"): matched an entry in the base dictionary;
//   - SourceRule ("rule"): derived by hyphenated compound splitting or dictionary-verified suffix fallback;
//   - SourceOOV ("oov"): unseen word or non-Cyrillic token returned unchanged.
func (l *Lemmatizer) LookupWord(word string) (string, string) {
	w := strings.Trim(strings.ToLower(word), "-")
	if w == "" || l == nil {
		return w, SourceOOV
	}
	wn := normYo(w)
	// Unified layer priority (consistent for Cyrillic, Latin, and ё/е):
	//   1. Child zero-copy overlay (WithOverrides / WithOverridesMap)
	//   2. Base overrides (overrides.tsv / ExtraOverridesPath)
	//   3. Non-Cyrillic early exit (OOV)
	//   4. Base dictionary (exact w, then ё->е normalized wn)
	if l.overlay != nil {
		if lm, ok := l.overlay[wn]; ok {
			return lm, SourceOverride
		}
	}
	if _, isOv := l.overrides[wn]; isOv {
		if lm, ok := l.lemmas.Get(wn); ok {
			return lm, SourceOverride
		}
	}
	if !hasCyrillic(w) {
		return w, SourceOOV
	}
	if lm, ok := l.lemmas.Get(w); ok {
		return lm, SourceDict
	}
	if wn != w {
		if lm, ok := l.lemmas.Get(wn); ok {
			return lm, SourceDict
		}
	}
	// Hyphenated compound word: protect indeclinable Russian hyphenated adverbs ("по-моему",
	// "по-другому", "по-русски", "во-первых", "во-вторых", "в-третьих") and keep linking -о/-е
	// prefixoids ("южно-курильск", "ново-огарево", "красно-белый") from turning into adjectives,
	// while lemmatizing inflected compound parts ("роботов-пылесосов" -> "робот-пылесос").
	if strings.ContainsRune(wn, '-') {
		parts := strings.Split(wn, "-")
		if len(parts) == 2 {
			p0, p1 := parts[0], parts[1]
			if p0 == "вин" {
				if _, isVin := vinNextForms[p1]; isVin && !l.hasExplicitOverride("вин") {
					lp1, _ := l.LookupWord(p1)
					if lp1 == "" {
						lp1 = p1
					}
					return "вин-" + lp1, SourceRule
				}
			}
			if isTomYamHyphen(p0, p1) {
				// Component-wise priority (whole-word override already returned above):
				// explicit override on component -> culinary compound ("том" + masc "ям").
				lp0 := "том"
				if l.hasExplicitOverride("том") {
					if ov0, _ := l.LookupWord("том"); ov0 != "" {
						lp0 = ov0
					}
				}
				lp1 := "ям"
				if l.hasTomYamRightOverride(p1) {
					if ov1, _ := l.LookupWord(p1); ov1 != "" {
						lp1 = ov1
					}
				}
				return lp0 + "-" + lp1, SourceRule
			}
			if p0 == "по" && utf8.RuneCountInString(p1) >= 4 &&
				(strings.HasSuffix(p1, "ому") || strings.HasSuffix(p1, "ему") ||
					strings.HasSuffix(p1, "ски") || strings.HasSuffix(p1, "цки") ||
					strings.HasSuffix(p1, "ьи")) {
				return wn, SourceOOV
			}
			if (p0 == "во" || p0 == "в") &&
				(strings.HasSuffix(p1, "ых") || strings.HasSuffix(p1, "их")) &&
				utf8.RuneCountInString(p1) >= 5 {
				return wn, SourceOOV
			}
		}
		hasDigitPart := false
		for _, p := range parts {
			if hasASCIIDigit(p) {
				hasDigitPart = true
				break
			}
		}
		changed := false
		lastIdx := len(parts) - 1
		for i, p := range parts {
			if p == "" {
				continue
			}
			// Protect alphanumeric model/series codes with short 1..3-char prefixes/suffixes
			// ("ел-11м-15", "ту-154", "те-100", "та-20", "ем-5", "100-ту", "виз-15") from
			// lemmatizing code tokens into Russian words ("есть-11м-15", "тот-154"), while still
			// lemmatizing full inflected words attached to numbers ("3-комнатной" -> "3-комнатный",
			// "5-литровые" -> "5-литровый", "дома-2" -> "дом-2").
			if hasDigitPart && (hasASCIIDigit(p) || utf8.RuneCountInString(p) <= 3) {
				continue
			}
			lp, _ := l.LookupWord(p)
			if lp != p {
				// Linking -о/-е prefixoid before hyphen (южно-, ново-, восточно-, красно-, верхне-):
				// do not lemmatize it into a full masculine adjective (южный-курильск, новый-огарево).
				if i < lastIdx && (strings.HasSuffix(p, "о") || strings.HasSuffix(p, "е")) &&
					(strings.HasSuffix(lp, "ый") || strings.HasSuffix(lp, "ий") || strings.HasSuffix(lp, "ой")) {
					continue
				}
				parts[i] = lp
				changed = true
			}
		}
		if changed {
			return strings.Join(parts, "-"), SourceRule
		}
		return wn, SourceOOV
	}
	if l.suffixFallback {
		if lm, ok := l.fallbackSuffix(wn); ok {
			return lm, SourceRule
		}
	}
	return wn, SourceOOV
}

func hasASCIIDigit(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			return true
		}
	}
	return false
}

// Word returns the normalized lemma (ё -> е) for a single token.
func (l *Lemmatizer) Word(word string) string {
	lm, _ := l.LookupWord(word)
	return lm
}

// lookupMergedEntry looks up a normalized (ё -> е) key in l.overlay first, then l.lemmas.
func (l *Lemmatizer) lookupMergedEntry(k string) (string, bool) {
	if l == nil {
		return "", false
	}
	if l.overlay != nil {
		if lm, ok := l.overlay[k]; ok {
			return lm, true
		}
	}
	return l.lemmas.Get(k)
}

// isCanonicalLemma reports whether cand is a known base lemma in l.overlay or l.lemmas (maps to itself).
func (l *Lemmatizer) isCanonicalLemma(cand string) bool {
	lm, ok := l.lookupMergedEntry(cand)
	return ok && lm == cand
}

func (l *Lemmatizer) tryCanon(cands ...string) (string, bool) {
	for _, c := range cands {
		if l.isCanonicalLemma(c) {
			return c, true
		}
	}
	return "", false
}

// looksLikeAdjOy reports whether a canonical -ой lemma has positive adjective evidence
// directly in lemmas/overlay (sibling -ая/-ые/-ого/-ых forms mapped to cand).
// Deliberately avoids optional tables (adj_forms, morph) so Word/LookupWord stay strictly
// invariant before and after lazy LoadTable calls (including rulemma_core / thin WASM profiles).
func (l *Lemmatizer) looksLikeAdjOy(stem, cand string) bool {
	for _, end := range [...]string{"ая", "ые", "ого", "ых"} {
		if lm, ok := l.lookupMergedEntry(stem + end); ok && lm == cand {
			return true
		}
	}
	return false
}

// looksLikeAdjStemInLemmas reports whether stem corresponds to a canonical -ый or attested -ой
// adjective directly in lemmas/overlay (independent of optional adj_forms/morph tables).
func (l *Lemmatizer) looksLikeAdjStemInLemmas(stem string) bool {
	if l.isCanonicalLemma(stem + "ый") {
		return true
	}
	if cand := stem + "ой"; l.isCanonicalLemma(cand) && l.looksLikeAdjOy(stem, cand) {
		return true
	}
	return false
}

// tryFleeting restores a Russian fleeting vowel ('о'/'е') before the final stem consonant
// (e.g. осколк -> осколок, шлепанц -> шлепанец, противн -> противень) ONLY when the last two
// runes are true consonants (never after a vowel/й/ь/ъ, preventing шалава->шалаев, крайне->крайон)
// and the candidate is a verified canonical lemma in l.lemmas.
func (l *Lemmatizer) tryFleeting(stem string) (string, bool) {
	runes := []rune(stem)
	n := len(runes)
	if n < 4 {
		return "", false
	}
	prevR, lastR := runes[n-2], runes[n-1]
	if !isRusConsonant(prevR) || !isRusConsonant(lastR) || prevR == 'й' || lastR == 'й' {
		return "", false
	}
	prefix := string(runes[:n-1])
	last := string(lastR)
	return l.tryCanon(
		prefix+"о"+last,
		prefix+"е"+last,
		prefix+"е"+last+"ь",
		prefix+"о"+last+"ь",
	)
}

func endsWithCyrVowel(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	switch r {
	case 'а', 'е', 'ё', 'и', 'о', 'у', 'ы', 'э', 'ю', 'я':
		return true
	}
	return false
}

// Dictionary-verified suffix fallback for Russian inflected forms whose base lemma is present
// in l.lemmas, preventing truncated non-word stems (e.g. пищевом->пищевой, нервном->нервный,
// условием->условие, сухарями->сухарь, судебного->судебный, приказа->приказ, осколком->осколок).
// Never returns an unverified truncated stem.
func (l *Lemmatizer) fallbackSuffix(w string) (string, bool) {
	rLen := utf8.RuneCountInString(w)
	if rLen < 5 {
		return w, false
	}

	// 1. Productive -ие / -ия / -ий nouns (условием->условие, обозначениями->обозначение,
	//    асимметрию->асимметрия, иксии->иксия, иксию->иксия, иксией->иксия)
	if rLen >= 5 {
		if strings.HasSuffix(w, "ию") {
			p := strings.TrimSuffix(w, "ию")
			if utf8.RuneCountInString(p) >= 2 {
				if lm, ok := l.tryCanon(p+"ия", p+"ие"); ok {
					return lm, true
				}
			}
		}
		if strings.HasSuffix(w, "ии") {
			p := strings.TrimSuffix(w, "ии")
			if utf8.RuneCountInString(p) >= 3 {
				if lm, ok := l.tryCanon(p+"ия", p+"ие", p+"ий"); ok {
					return lm, true
				}
			}
			if rLen >= 7 {
				// Productive Greco-Latin feminine -ия nouns (e.g. бодиметрии -> бодиметрия)
				for _, root := range []string{"метр", "лог", "граф", "скоп", "терап", "ном", "фоб", "ман"} {
					if strings.HasSuffix(p, root) {
						return p + "ия", true
					}
				}
			}
		}
		if strings.HasSuffix(w, "ией") {
			p := strings.TrimSuffix(w, "ией")
			if utf8.RuneCountInString(p) >= 2 {
				if lm, ok := l.tryCanon(p + "ия"); ok {
					return lm, true
				}
			}
		}
	}
	if rLen >= 6 {
		for _, suf := range []string{"иями", "иях", "иям", "ием"} {
			if strings.HasSuffix(w, suf) {
				p := strings.TrimSuffix(w, suf)
				if utf8.RuneCountInString(p) >= 2 {
					if lm, ok := l.tryCanon(p+"ие", p+"ия"); ok {
						return lm, true
					}
				}
			}
		}
	}

	// 2. Adjective & participle inflections (unambiguous endings: stemLen >= 3)
	for _, suf := range []string{"ого", "ому", "ыми", "ая", "ую", "ое", "ые", "ых", "ым"} {
		if strings.HasSuffix(w, suf) {
			stem := strings.TrimSuffix(w, suf)
			if utf8.RuneCountInString(stem) >= 3 {
				if suf == "ую" {
					if l.isCanonicalLemma(stem + "ый") {
						return stem + "ый", true
					}
					if cand := stem + "ой"; l.isCanonicalLemma(cand) && l.looksLikeAdjOy(stem, cand) {
						return cand, true
					}
					if l.isCanonicalLemma(stem + "ий") {
						return stem + "ий", true
					}
				} else if lm, ok := l.tryCanon(stem+"ый", stem+"ой", stem+"ий"); ok {
					return lm, true
				}
			}
		}
	}
	for _, suf := range []string{"его", "ему", "ими", "яя", "юю", "ее", "ие", "их", "им"} {
		if strings.HasSuffix(w, suf) {
			stem := strings.TrimSuffix(w, suf)
			if utf8.RuneCountInString(stem) >= 3 {
				// Soft/sibilant/velar adjective endings never belong to hard -ый adjectives
				// (prevents 2nd-conjugation verbs like наполним->наполный), and take -ой ONLY
				// after velars/sibilants г, к, х, ж, ш, ч, щ (большим->большой, сухим->сухой;
				// prevents крутим->крутой).
				lastR, _ := utf8.DecodeLastRuneInString(stem)
				switch lastR {
				case 'г', 'к', 'х', 'ж', 'ш', 'ч', 'щ':
					if lm, ok := l.tryCanon(stem+"ий", stem+"ой"); ok {
						return lm, true
					}
				default:
					if lm, ok := l.tryCanon(stem + "ий"); ok {
						return lm, true
					}
				}
				// Superlative adjectives mapped to base degree in l.overlay or l.lemmas (e.g. высший->высокий, лучшего->хороший)
				if strings.HasSuffix(stem, "ш") {
					if mapped, ok := l.lookupMergedEntry(stem + "ий"); ok && (strings.HasSuffix(mapped, "ый") || strings.HasSuffix(mapped, "ий") || strings.HasSuffix(mapped, "ой")) {
						return mapped, true
					}
				}
			}
		}
	}

	// 3. Shared adjective / noun endings (stemLen >= 4)
	if strings.HasSuffix(w, "ом") {
		stem := strings.TrimSuffix(w, "ом")
		if utf8.RuneCountInString(stem) >= 4 && !endsWithCyrVowel(stem) {
			if lm, ok := l.tryCanon(stem+"ый", stem+"ой", stem+"ий", stem, stem+"о", stem+"а"); ok {
				return lm, true
			}
			if lm, ok := l.tryFleeting(stem); ok {
				return lm, true
			}
		}
	}
	if strings.HasSuffix(w, "ем") {
		stem := strings.TrimSuffix(w, "ем")
		if utf8.RuneCountInString(stem) >= 4 && !endsWithCyrVowel(stem) {
			if lm, ok := l.tryCanon(stem+"ий", stem+"ый", stem+"ь", stem+"й", stem+"е"); ok {
				return lm, true
			}
			if lm, ok := l.tryFleeting(stem); ok {
				return lm, true
			}
		}
	}
	if strings.HasSuffix(w, "ой") {
		stem := strings.TrimSuffix(w, "ой")
		if utf8.RuneCountInString(stem) >= 4 && !endsWithCyrVowel(stem) {
			if lm, ok := l.tryCanon(stem+"ый", stem+"ий", stem+"ой", stem+"а"); ok {
				return lm, true
			}
		}
	}
	if strings.HasSuffix(w, "ей") {
		stem := strings.TrimSuffix(w, "ей")
		if utf8.RuneCountInString(stem) >= 4 && !endsWithCyrVowel(stem) {
			// After sibilants/ц (ж, ш, ч, щ, ц), 1st-declension feminine -а nouns take instrumental -ей (выдача -> выдачей)
			lastR, _ := utf8.DecodeLastRuneInString(stem)
			if lastR == 'ж' || lastR == 'ш' || lastR == 'ч' || lastR == 'щ' || lastR == 'ц' {
				if lm, ok := l.tryCanon(stem+"а", stem+"ий", stem+"ый", stem+"ь", stem+"я", stem+"е"); ok {
					return lm, true
				}
			} else if lm, ok := l.tryCanon(stem+"ий", stem+"ый", stem+"ь", stem+"я", stem+"е"); ok {
				return lm, true
			}
		}
	}

	// 4. Productive plural & oblique noun endings (stemLen >= 4, consonant stem)
	for _, suf := range []string{"ами", "ах", "ам"} {
		if strings.HasSuffix(w, suf) {
			stem := strings.TrimSuffix(w, suf)
			if utf8.RuneCountInString(stem) >= 4 && !endsWithCyrVowel(stem) {
				if lm, ok := l.tryCanon(stem+"а", stem, stem+"о"); ok {
					return lm, true
				}
				if lm, ok := l.tryFleeting(stem); ok {
					return lm, true
				}
			}
		}
	}
	for _, suf := range []string{"ями", "ях", "ям"} {
		if strings.HasSuffix(w, suf) {
			stem := strings.TrimSuffix(w, suf)
			if utf8.RuneCountInString(stem) >= 4 && !endsWithCyrVowel(stem) {
				if lm, ok := l.tryCanon(stem+"ь", stem+"я", stem+"е"); ok {
					return lm, true
				}
				if lm, ok := l.tryFleeting(stem); ok {
					return lm, true
				}
			}
		}
	}
	if strings.HasSuffix(w, "ов") {
		stem := strings.TrimSuffix(w, "ов")
		if utf8.RuneCountInString(stem) >= 4 && !endsWithCyrVowel(stem) {
			if lm, ok := l.tryCanon(stem, stem+"о"); ok {
				return lm, true
			}
			if lm, ok := l.tryFleeting(stem); ok {
				return lm, true
			}
		}
	}
	if strings.HasSuffix(w, "ев") {
		stem := strings.TrimSuffix(w, "ев")
		if utf8.RuneCountInString(stem) >= 4 && !endsWithCyrVowel(stem) {
			if lm, ok := l.tryCanon(stem+"й", stem+"ь", stem+"е"); ok {
				return lm, true
			}
			if lm, ok := l.tryFleeting(stem); ok {
				return lm, true
			}
		}
	}

	// 5. Single-char noun case endings (strict: stemLen >= 4, consonant stem, verified canonical lemma only)
	if rLen >= 5 {
		if strings.HasSuffix(w, "у") {
			stem := strings.TrimSuffix(w, "у")
			if utf8.RuneCountInString(stem) >= 4 && !endsWithCyrVowel(stem) {
				if lm, ok := l.tryCanon(stem+"а", stem, stem+"о"); ok {
					return lm, true
				}
				if lm, ok := l.tryFleeting(stem); ok {
					return lm, true
				}
			}
		} else if strings.HasSuffix(w, "ю") {
			stem := strings.TrimSuffix(w, "ю")
			if utf8.RuneCountInString(stem) >= 4 && !endsWithCyrVowel(stem) {
				if lm, ok := l.tryCanon(stem+"я", stem+"ь", stem+"й"); ok {
					return lm, true
				}
			}
		} else if strings.HasSuffix(w, "е") {
			stem := strings.TrimSuffix(w, "е")
			if utf8.RuneCountInString(stem) >= 4 && !endsWithCyrVowel(stem) {
				if lm, ok := l.tryCanon(stem+"а", stem+"я", stem, stem+"ь", stem+"о"); ok {
					return lm, true
				}
				if lm, ok := l.tryFleeting(stem); ok {
					return lm, true
				}
			}
		} else if strings.HasSuffix(w, "а") {
			stem := strings.TrimSuffix(w, "а")
			if utf8.RuneCountInString(stem) >= 4 && !endsWithCyrVowel(stem) {
				if lm, ok := l.tryCanon(stem); ok {
					return lm, true
				}
				// Do not fold OOV feminine short adjectives ("активна", "быстра", "вкусна")
				// into homonymous -о adverbs ("активно", "быстро", "вкусно").
				// Confirmed neut/numr genitive -а forms (e.g. "камешкова"->"камешково",
				// "девяноста"->"девяносто") are materialized directly in lemmas.tsv.gz.
				if l.isCanonicalLemma(stem+"о") && !l.looksLikeAdjStemInLemmas(stem) {
					return stem + "о", true
				}
				if lm, ok := l.tryFleeting(stem); ok {
					return lm, true
				}
			}
		} else if strings.HasSuffix(w, "я") {
			stem := strings.TrimSuffix(w, "я")
			if utf8.RuneCountInString(stem) >= 4 && !endsWithCyrVowel(stem) {
				if lm, ok := l.tryCanon(stem+"ь", stem+"й", stem+"е"); ok {
					return lm, true
				}
			}
		} else if strings.HasSuffix(w, "еи") {
			stem := strings.TrimSuffix(w, "и")
			if utf8.RuneCountInString(stem) >= 4 && !l.isCanonicalLemma(stem+"й") {
				if lm, ok := l.tryCanon(stem + "я"); ok {
					return lm, true
				}
			}
		} else if strings.HasSuffix(w, "йи") {
			stem := strings.TrimSuffix(w, "и")
			if utf8.RuneCountInString(stem) >= 4 && !l.isCanonicalLemma(stem) {
				if lm, ok := l.tryCanon(stem + "я"); ok {
					return lm, true
				}
			}
		} else if strings.HasSuffix(w, "и") {
			stem := strings.TrimSuffix(w, "и")
			if utf8.RuneCountInString(stem) >= 4 && !endsWithCyrVowel(stem) {
				if lm, ok := l.tryCanon(stem+"а", stem+"я", stem+"ь", stem); ok {
					return lm, true
				}
			}
		} else if strings.HasSuffix(w, "ы") {
			stem := strings.TrimSuffix(w, "ы")
			if utf8.RuneCountInString(stem) >= 4 && !endsWithCyrVowel(stem) {
				if lm, ok := l.tryCanon(stem+"а", stem); ok {
					return lm, true
				}
			}
		}
	}

	// 6. Unambiguous imperfective 1st-person plural verb endings -иваем / -ываем
	//    (e.g. перекрашиваем->перекрашивать, заказываем->заказывать, обслуживаем->обслуживать).
	if rLen >= 7 && (strings.HasSuffix(w, "иваем") || strings.HasSuffix(w, "ываем")) {
		cand := strings.TrimSuffix(w, "ем") + "ть"
		if lm, ok := l.tryCanon(cand); ok {
			return lm, true
		}
	}

	return w, false
}

// Lemmatize tokenizes text and returns the slice of lemmas in original token order.
func (l *Lemmatizer) Lemmatize(text string) []string {
	toks, seps, spaces := tokenizeWithSepAndSpace(text)
	out := make([]string, len(toks))
	for i := range toks {
		out[i] = l.wordInStringsSepSpace(toks, seps, spaces, i)
	}
	return out
}

// LemmatizeString returns space-joined lemmas of text in original token order.
func (l *Lemmatizer) LemmatizeString(text string) string {
	return strings.Join(l.Lemmatize(text), " ")
}

// LemmaKey returns a canonical sorted, deduplicated lemma key excluding DefaultKeyStopWords.
// Order-independent sorted-token lemma key, 100x+ faster than Python morphological analyzers.
func (l *Lemmatizer) LemmaKey(text string) string {
	return l.LemmaKeyWithStop(text, DefaultKeyStopWords)
}

// LemmaKeyWithStop returns a sorted, deduplicated lemma key excluding the given stop set.
func (l *Lemmatizer) LemmaKeyWithStop(text string, stop map[string]struct{}) string {
	toks, seps, spaces := tokenizeWithSepAndSpace(text)
	if len(toks) == 0 {
		return ""
	}
	seen := make(map[string]struct{}, len(toks))
	keys := make([]string, 0, len(toks))
	for i, t := range toks {
		if stop != nil {
			if _, skip := stop[t]; skip {
				continue
			}
			if tn := normYo(t); tn != t {
				if _, skip := stop[tn]; skip {
					continue
				}
			}
		}
		lm := l.wordInStringsSepSpace(toks, seps, spaces, i)
		if lm == "" {
			continue
		}
		if stop != nil {
			if _, skip := stop[lm]; skip {
				continue
			}
		}
		if _, dup := seen[lm]; dup {
			continue
		}
		seen[lm] = struct{}{}
		keys = append(keys, lm)
	}
	sort.Strings(keys)
	return strings.Join(keys, " ")
}

// AdjToNoun maps a relational Russian adjective (in any inflected form) to its canonical noun
// when present in the curated derivational table (e.g. "зимние" -> "зима", "детского" -> "ребенок",
// "школьных" -> "школа"). Returns (lemma, false) if no safe derivational mapping exists.
func (l *Lemmatizer) AdjToNoun(word string) (string, bool) {
	lm := l.Word(word)
	if lm == "" {
		return "", false
	}
	if noun, ok := l.lookupAdjToNoun(lm); ok {
		return noun, true
	}
	return lm, false
}

// AdjToNounResult holds a single relational adjective -> noun mapping outcome for AdjToNounBatch.
type AdjToNounResult struct {
	Noun    string `json:"noun"`
	Matched bool   `json:"matched"`
}

// AdjToNounBatch maps each word through AdjToNoun in exact 1-to-1 order.
func (l *Lemmatizer) AdjToNounBatch(words []string) []AdjToNounResult {
	out := make([]AdjToNounResult, len(words))
	for i, w := range words {
		noun, matched := l.AdjToNoun(w)
		out[i] = AdjToNounResult{Noun: noun, Matched: matched}
	}
	return out
}

// NounToAdjs returns the sorted list of canonical relational adjectives mapped to noun in adj_noun.tsv.gz
// (e.g. NounToAdjs("зима") -> ["зимний"]). Accepts any inflected form of the noun.
func (l *Lemmatizer) NounToAdjs(noun string) []string {
	if l == nil || l.shared == nil {
		return nil
	}
	m := l.shared.adjToNoun.Load()
	if m == nil {
		return nil
	}
	target := l.Word(noun)
	if target == "" {
		return nil
	}
	var out []string
	m.ForEach(func(adj, n string) {
		if n == target {
			out = append(out, adj)
		}
	})
	if len(out) > 1 {
		sort.Strings(out)
	}
	return out
}

// AdjNounPairs returns a copy of the curated relational adjective -> noun mapping (adj_noun.tsv.gz).
func (l *Lemmatizer) AdjNounPairs() map[string]string {
	if l == nil || l.shared == nil {
		return map[string]string{}
	}
	m := l.shared.adjToNoun.Load()
	if m == nil {
		return map[string]string{}
	}
	out := make(map[string]string, m.Len())
	m.ForEach(func(adj, n string) {
		out[adj] = n
	})
	return out
}

// IsKnown reports whether word is resolved from an override or dictionary entry (not heuristic rule or OOV).
func (l *Lemmatizer) IsKnown(word string) bool {
	_, src := l.LookupWord(word)
	return src == SourceOverride || src == SourceDict
}

// IsKnownBatch reports dictionary/override membership for each word in words.
func (l *Lemmatizer) IsKnownBatch(words []string) []bool {
	out := make([]bool, len(words))
	for i, w := range words {
		_, src := l.LookupWord(w)
		out[i] = src == SourceOverride || src == SourceDict
	}
	return out
}

// SemanticKey returns a sorted, deduplicated canonical search key that ALSO folds relational
// adjectives into their canonical nouns via AdjToNoun.
// Example: "зимние кроссовки найк" and "кроссовки на зиму найк" both yield "зима кроссовок найк";
// "детский рюкзак" and "рюкзак для детей" both yield "ребенок рюкзак".
func (l *Lemmatizer) SemanticKey(text string) string {
	return l.SemanticKeyWithStop(text, DefaultKeyStopWords)
}

// LemmatizeAll returns (lemmatized_text, lemma_key, semantic_key) in a single tokenization & lookup pass.
func (l *Lemmatizer) LemmatizeAll(text string) (lemText, lemmaKey, semanticKey string) {
	return l.LemmatizeAllWithStop(text, DefaultKeyStopWords)
}

// LemmatizeAllWithStop returns (lemmatized_text, lemma_key, semantic_key) using a custom stop set
// in a single pass (one Tokenize + one Word lookup per token instead of three separate passes).
func (l *Lemmatizer) LemmatizeAllWithStop(text string, stop map[string]struct{}) (lemText, lemmaKey, semanticKey string) {
	toks, seps, spaces := tokenizeWithSepAndSpace(text)
	if len(toks) == 0 {
		return "", "", ""
	}
	lemmas := make([]string, len(toks))
	seenKey := make(map[string]struct{}, len(toks))
	keys := make([]string, 0, len(toks))
	seenSem := make(map[string]struct{}, len(toks))
	semKeys := make([]string, 0, len(toks))

	for i, t := range toks {
		lm := l.wordInStringsSepSpace(toks, seps, spaces, i)
		lemmas[i] = lm
		if lm == "" {
			continue
		}
		if stop != nil {
			if _, skip := stop[t]; skip {
				continue
			}
			if tn := normYo(t); tn != t {
				if _, skip := stop[tn]; skip {
					continue
				}
			}
			if _, skip := stop[lm]; skip {
				continue
			}
		}
		if _, dup := seenKey[lm]; !dup {
			seenKey[lm] = struct{}{}
			keys = append(keys, lm)
		}
		sem := lm
		if noun, ok := l.lookupAdjToNoun(lm); ok {
			sem = noun
		}
		if _, dup := seenSem[sem]; !dup {
			seenSem[sem] = struct{}{}
			semKeys = append(semKeys, sem)
		}
	}
	sort.Strings(keys)
	sort.Strings(semKeys)
	return strings.Join(lemmas, " "), strings.Join(keys, " "), strings.Join(semKeys, " ")
}

// SemanticKeyWithStop returns a derivational-aware canonical key excluding the given stop set.
func (l *Lemmatizer) SemanticKeyWithStop(text string, stop map[string]struct{}) string {
	toks, seps, spaces := tokenizeWithSepAndSpace(text)
	if len(toks) == 0 {
		return ""
	}
	seen := make(map[string]struct{}, len(toks))
	keys := make([]string, 0, len(toks))
	for i, t := range toks {
		if stop != nil {
			if _, skip := stop[t]; skip {
				continue
			}
			if tn := normYo(t); tn != t {
				if _, skip := stop[tn]; skip {
					continue
				}
			}
		}
		lm := l.wordInStringsSepSpace(toks, seps, spaces, i)
		if lm == "" {
			continue
		}
		if stop != nil {
			if _, skip := stop[lm]; skip {
				continue
			}
		}
		if noun, ok := l.lookupAdjToNoun(lm); ok {
			lm = noun
		}
		if _, dup := seen[lm]; dup {
			continue
		}
		seen[lm] = struct{}{}
		keys = append(keys, lm)
	}
	sort.Strings(keys)
	return strings.Join(keys, " ")
}

// lookupTypeToken resolves a single-word product type (singular or plural) against l.types,
// falling back to compact dictionary morphology (morph.tsv.gz) for general Russian nouns.
func (l *Lemmatizer) lookupTypeToken(tok string) (GramInfo, bool) {
	types := l.getTypesMap()
	if len(types) > 0 {
		if g, ok := types[tok]; ok && g.Number != "" {
			return g, true
		}
		tn := normYo(tok)
		if tn != tok {
			if g, ok := types[tn]; ok && g.Number != "" {
				return g, true
			}
		}
		lm := l.Word(tn)
		if lm != "" && lm != tn {
			if g, ok := types[lm]; ok && g.Number != "" {
				if g.Number == "plur" {
					return g, true
				}
				// Plural Russian nominative forms of a singular product type (купальники, триммеры, пилы, ведра, кресла)
				if strings.HasSuffix(tn, "ы") || strings.HasSuffix(tn, "и") ||
					strings.HasSuffix(tn, "а") || strings.HasSuffix(tn, "я") {
					return GramInfo{Gender: g.Gender, Number: "plur"}, true
				}
			}
		}
	}
	// v0.5.0: Fallback to dictionary morphology (morph.tsv.gz) for nouns outside types.tsv
	// (e.g. "Парка" -> femn/sing, "Пальто" -> neut/sing).
	tn := normYo(tok)
	if info := l.Analyze(tn); info.Known && info.POS == "NOUN" && info.HasNomnNoun {
		if info.Pltm || info.Number == "plur" {
			return GramInfo{Gender: info.Gender, Number: "plur"}, true
		}
		if info.Gender == "masc" || info.Gender == "femn" || info.Gender == "neut" {
			return GramInfo{Gender: info.Gender, Number: "sing"}, true
		}
	}
	return GramInfo{}, false
}

// TypeGram returns grammatical gender/number for a Russian product type name (singular or plural,
// single-word or multi-word such as "купальники", "кофемашина", "стиральные машины", "парка").
func (l *Lemmatizer) TypeGram(typeName string) (GramInfo, bool) {
	tn := strings.ToLower(strings.TrimSpace(typeName))
	if tn == "" {
		return GramInfo{}, false
	}
	types := l.getTypesMap()
	if len(types) > 0 {
		if g, ok := types[tn]; ok && g.Number != "" {
			return g, true
		}
	}
	fields := strings.Fields(tn)
	if len(fields) == 1 {
		return l.lookupTypeToken(fields[0])
	}
	if len(fields) > 1 {
		if g, ok := l.lookupTypeToken(fields[0]); ok {
			return g, true
		}
		if g, ok := l.lookupTypeToken(fields[len(fields)-1]); ok {
			return g, true
		}
	}
	return GramInfo{}, false
}

// AgreeAdjective inflects a single-word Russian adjective to agree with productType's gender/number.
func (l *Lemmatizer) AgreeAdjective(adj, productType string) (string, bool) {
	gram, ok := l.TypeGram(productType)
	if !ok {
		return adj, false
	}
	return l.AgreeAdjectiveGram(adj, gram)
}

// AgreeAdjectiveGram inflects a single-word Russian adjective to match gram.
func (l *Lemmatizer) AgreeAdjectiveGram(adj string, gram GramInfo) (string, bool) {
	if gram.Number == "" {
		return adj, false
	}
	if gram.Number != "plur" && gram.Gender != "masc" && gram.Gender != "femn" && gram.Gender != "neut" {
		return adj, false
	}
	words := strings.Fields(adj)
	if len(words) != 1 {
		return adj, false
	}
	word := strings.ToLower(words[0])
	lemma := l.Word(word)
	if lemma == "" {
		return adj, false
	}
	gender := gram.Gender
	if gram.Number == "plur" {
		gender = ""
	}
	if l == nil || l.shared == nil {
		return adj, false
	}
	form, ok := l.shared.adjForms.Load().Get(lemma, gender, gram.Number)
	if !ok {
		// v0.5.0: Fallback to paradigm-based adjective inflection when not present in adj_forms.tsv.gz
		if inf, ok2 := l.InflectAdj(lemma, "nomn", gender, gram.Number, false); ok2 {
			form = inf
			ok = true
		}
	}
	if !ok {
		return adj, false
	}
	if form != word {
		return form, true
	}
	return form, false
}

// BuildSEOName appends deduplicated, grammatically agreed keywords to baseName up to maxLen runes.
// Migrated and generalized from SeoName Go builder.
func (l *Lemmatizer) BuildSEOName(baseName, productType string, keywords []string, maxLen int) (seoName string, numAdded, numAgreed int) {
	if maxLen <= 0 {
		maxLen = 100
	}
	base := stripSEOName(baseName)
	if utf8.RuneCountInString(base) > maxLen {
		return base, 0, 0
	}
	used := l.lemmaSetForSEOName(base)
	gram, _ := l.TypeGram(productType)
	result := base

	for _, kw := range keywords {
		kw = strings.TrimSpace(kw)
		if kw == "" {
			continue
		}
		kwLemmas := l.lemmaSetForSEOName(kw)
		if len(kwLemmas) == 0 || hasSetIntersection(kwLemmas, used) {
			continue
		}
		kwOut, agreed := l.AgreeAdjectiveGram(kw, gram)
		candidate := result + ", " + kwOut
		if utf8.RuneCountInString(candidate) > maxLen {
			continue
		}
		result = candidate
		for k := range kwLemmas {
			used[k] = struct{}{}
		}
		numAdded++
		if agreed {
			numAgreed++
		}
	}
	return stripSEOName(result), numAdded, numAgreed
}

func (l *Lemmatizer) lemmaSetForSEOName(text string) map[string]struct{} {
	toks, seps, spaces := tokenizeWithSepAndSpace(text)
	out := make(map[string]struct{}, len(toks))
	for i, tok := range toks {
		if utf8.RuneCountInString(tok) < 2 {
			continue
		}
		if _, skip := DefaultSEONameStopWords[tok]; skip {
			continue
		}
		out[l.wordInStringsSepSpace(toks, seps, spaces, i)] = struct{}{}
	}
	return out
}

func hasSetIntersection(a, b map[string]struct{}) bool {
	for k := range a {
		if _, ok := b[k]; ok {
			return true
		}
	}
	return false
}

func stripSEOName(text string) string {
	const trash = " \t\n\r.,;:-–—/\\"
	text = strings.Trim(strings.TrimSpace(text), trash)
	for strings.Contains(text, "  ") {
		text = strings.ReplaceAll(text, "  ", " ")
	}
	return text
}
