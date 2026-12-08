package rulemma

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Compact 32-bit grammatical tag bitmask layout (matches tools/build_dicts.py).
const (
	morphPOSMask     uint32 = 0x1F
	morphGenderShift        = 5
	morphGenderMask  uint32 = 0x3 << morphGenderShift
	morphNumberShift        = 7
	morphNumberMask  uint32 = 0x3 << morphNumberShift
	morphCasesShift         = 9
	morphCasesMask   uint32 = 0x3F << morphCasesShift

	morphFlagAnim        uint32 = 1 << 15
	morphFlagInan        uint32 = 1 << 16
	morphFlagPltm        uint32 = 1 << 17
	morphFlagSgtm        uint32 = 1 << 18
	morphFlagFixd        uint32 = 1 << 19
	morphFlagHasNoun     uint32 = 1 << 20
	morphFlagHasAdj      uint32 = 1 << 21
	morphFlagHasVerb     uint32 = 1 << 22
	morphFlagHasGoverned uint32 = 1 << 23
	morphFlagHasNomnNoun uint32 = 1 << 24
	morphFlagHasPropn    uint32 = 1 << 25
	morphFlagYoAmbig     uint32 = 1 << 26
	morphFlagHasYo       uint32 = 1 << 27
)

// 6-bit Russian grammatical case bitmask values.
const (
	caseBitNomn uint8 = 1 << 0
	caseBitGent uint8 = 1 << 1
	caseBitDatv uint8 = 1 << 2
	caseBitAccs uint8 = 1 << 3
	caseBitAblt uint8 = 1 << 4
	caseBitLoct uint8 = 1 << 5
)

var posNames = [...]string{
	"",     // 0
	"NOUN", // 1
	"ADJF", // 2
	"ADJS", // 3
	"COMP", // 4
	"VERB", // 5
	"INFN", // 6
	"PRTF", // 7
	"PRTS", // 8
	"GRND", // 9
	"NUMR", // 10
	"ADVB", // 11
	"NPRO", // 12
	"PRED", // 13
	"PREP", // 14
	"CONJ", // 15
	"PRCL", // 16
	"INTJ", // 17
}

var genderNames = [...]string{"", "masc", "femn", "neut"}
var numberNames = [...]string{"", "sing", "plur", "both"}
var caseNames = [...]string{"nomn", "gent", "datv", "accs", "ablt", "loct"}

// Preposition government table: maps Russian prepositions to the 6-bit mask of governed cases.
var prepGovernedCases = map[string]uint8{
	"с":      caseBitGent | caseBitAblt,
	"со":     caseBitGent | caseBitAblt,
	"к":      caseBitDatv,
	"ко":     caseBitDatv,
	"в":      caseBitAccs | caseBitLoct,
	"во":     caseBitAccs | caseBitLoct,
	"на":     caseBitAccs | caseBitLoct,
	"по":     caseBitDatv | caseBitAccs | caseBitLoct,
	"о":      caseBitAccs | caseBitLoct,
	"об":     caseBitAccs | caseBitLoct,
	"обо":    caseBitAccs | caseBitLoct,
	"при":    caseBitLoct,
	"от":     caseBitGent,
	"ото":    caseBitGent,
	"из":     caseBitGent,
	"изо":    caseBitGent,
	"до":     caseBitGent,
	"без":    caseBitGent,
	"безо":   caseBitGent,
	"у":      caseBitGent,
	"для":    caseBitGent,
	"кроме":  caseBitGent,
	"около":  caseBitGent,
	"после":  caseBitGent,
	"против": caseBitGent,
	"из-за":  caseBitGent,
	"из-под": caseBitGent,
	"под":    caseBitAccs | caseBitAblt,
	"подо":   caseBitAccs | caseBitAblt,
	"за":     caseBitAccs | caseBitAblt,
	"над":    caseBitAblt,
	"надо":   caseBitAblt,
	"перед":  caseBitAblt,
	"передо": caseBitAblt,
	"между":  caseBitAblt,
	"про":    caseBitAccs,
	"через":  caseBitAccs,
	"сквозь": caseBitAccs,
}

// Candidate represents one valid dictionary (lemma, POS, cases, optional gender and number) parse for a wordform.
type Candidate struct {
	Lemma  string   `json:"lemma"`
	POS    string   `json:"pos"`
	Cases  []string `json:"cases,omitempty"`
	Gender string   `json:"gender,omitempty"`
	Number string   `json:"number,omitempty"`
}

// WordInfo holds compact morphological analysis results for a Russian wordform (v0.3+).
type WordInfo struct {
	Word        string      `json:"word"`
	Lemma       string      `json:"lemma"`
	Source      string      `json:"source"`             // override | dict | rule | oov
	InVocab     bool        `json:"in_vocab,omitempty"` // true when word matched dict or overrides table
	Known       bool        `json:"known"`              // true when grammatical tags came from morph dictionary or inferred paradigm
	Inferred    bool        `json:"inferred,omitempty"` // true when tags were inferred from the lemma's inflection paradigm (word absent from morph table)
	POS         string      `json:"pos"`
	Gender      string      `json:"gender,omitempty"`
	Number      string      `json:"number,omitempty"`
	Cases       []string    `json:"cases,omitempty"`
	Animacy     string      `json:"animacy,omitempty"`
	Pltm        bool        `json:"pltm,omitempty"`
	Sgtm        bool        `json:"sgtm,omitempty"`
	Fixd        bool        `json:"fixd,omitempty"`
	HasNoun     bool        `json:"has_noun,omitempty"`
	HasNomnNoun bool        `json:"has_nomn_noun,omitempty"`
	HasYo       bool        `json:"has_yo,omitempty"`       // true when a canonical spelling with 'ё' exists in dictionary
	YoAmbiguous bool        `json:"yo_ambiguous,omitempty"` // true when distinct е/ё spellings coexist in dictionary (homograph)
	IsHomonym   bool        `json:"is_homonym,omitempty"`
	Candidates  []Candidate `json:"candidates,omitempty"`
}

func decodeCases6(mask uint8) []string {
	if mask == 0 {
		return nil
	}
	out := make([]string, 0, 4)
	for i, name := range caseNames {
		if mask&(1<<uint(i)) != 0 {
			out = append(out, name)
		}
	}
	return out
}

type morphStore struct {
	morph      *compactU32Map
	altLemmas  *compactStrMap
	altGenders *compactStrMap // optional "#G\t<word>\t<g0>|<g1>" sidecar lines inside alt_lemmas.tsv.gz (ignored by v0.3..v0.6.1 readers)
	altNumbers *compactStrMap // optional "#N\t<word>\t<n0>|<n1>" sidecar lines inside alt_lemmas.tsv.gz (ignored by v0.3..v0.7.0 readers)
}

func loadMorphFS(fsys fs.FS) (*compactU32Map, string, string, error) {
	name := firstExistingFS(fsys, "morph.tsv.gz", "morph.tsv")
	if name == "" {
		return nil, "", "", nil
	}
	rc, finalize, err := openHashedMaybeGzipFS(fsys, name)
	if err != nil {
		return nil, "", "", fmt.Errorf("open %s: %w", name, err)
	}
	defer rc.Close()

	out := newCompactU32Map(140000, 2450*1024)
	sc := bufio.NewScanner(rc)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := trimCR(sc.Bytes())
		if len(line) == 0 || line[0] == '#' {
			continue
		}
		tab := bytes.IndexByte(line, '\t')
		if tab <= 0 || tab+1 >= len(line) {
			continue
		}
		v, ok := parseHexUint32Bytes(line[tab+1:])
		if !ok {
			continue
		}
		out.putBytes(line[:tab], v)
	}
	if err := sc.Err(); err != nil {
		return nil, "", "", fmt.Errorf("scan %s: %w", name, err)
	}
	sumHex, err := finalize()
	if err != nil {
		return nil, "", "", fmt.Errorf("hash %s: %w", name, err)
	}
	out.freeze()
	return out, name, sumHex, nil
}

func loadAltLemmasFS(fsys fs.FS) (*compactStrMap, *compactStrMap, *compactStrMap, string, string, error) {
	name := firstExistingFS(fsys, "alt_lemmas.tsv.gz", "alt_lemmas.tsv")
	if name == "" {
		return nil, nil, nil, "", "", nil
	}
	rc, finalize, err := openHashedMaybeGzipFS(fsys, name)
	if err != nil {
		return nil, nil, nil, "", "", fmt.Errorf("open %s: %w", name, err)
	}
	defer rc.Close()

	out := newCompactStrMap(12800, 760*1024)
	var altGenders *compactStrMap
	var altNumbers *compactStrMap
	sc := bufio.NewScanner(rc)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := trimCR(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		if line[0] == '#' {
			// Backward-compatible optional candidate metadata sidecar lines:
			// "#G\t<word>\t<g0>|<g1>" (v0.6.2+) and "#N\t<word>\t<n0>|<n1>" (v0.8.0+).
			// Older engines treat '#' lines as comments and still read full 3-field candidate masks.
			if bytes.HasPrefix(line, []byte("#G\t")) {
				rest := line[3:]
				if tab := bytes.IndexByte(rest, '\t'); tab > 0 && tab+1 < len(rest) {
					if altGenders == nil {
						altGenders = newCompactStrMap(10000, 180*1024)
					}
					altGenders.putBytes(rest[:tab], rest[tab+1:], false)
				}
			} else if bytes.HasPrefix(line, []byte("#N\t")) {
				rest := line[3:]
				if tab := bytes.IndexByte(rest, '\t'); tab > 0 && tab+1 < len(rest) {
					if altNumbers == nil {
						altNumbers = newCompactStrMap(12800, 220*1024)
					}
					altNumbers.putBytes(rest[:tab], rest[tab+1:], false)
				}
			}
			continue
		}
		tab := bytes.IndexByte(line, '\t')
		if tab <= 0 || tab+1 >= len(line) {
			continue
		}
		out.putBytes(line[:tab], line[tab+1:], false)
	}
	if err := sc.Err(); err != nil {
		return nil, nil, nil, "", "", fmt.Errorf("scan %s: %w", name, err)
	}
	sumHex, err := finalize()
	if err != nil {
		return nil, nil, nil, "", "", fmt.Errorf("hash %s: %w", name, err)
	}
	out.freeze()
	if altGenders != nil {
		altGenders.freeze()
	}
	if altNumbers != nil {
		altNumbers.freeze()
	}
	return out, altGenders, altNumbers, name, sumHex, nil
}

func applyAltGenders(cands []Candidate, rawGenders string) {
	if rawGenders == "" || len(cands) == 0 {
		return
	}
	parts := strings.Split(rawGenders, "|")
	for i := 0; i < len(cands) && i < len(parts); i++ {
		if cands[i].Gender == "" && parts[i] != "" {
			cands[i].Gender = parts[i]
		}
	}
}

func applyAltNumbers(cands []Candidate, rawNumbers string) {
	if rawNumbers == "" || len(cands) == 0 {
		return
	}
	parts := strings.Split(rawNumbers, "|")
	for i := 0; i < len(cands) && i < len(parts); i++ {
		if cands[i].Number == "" && parts[i] != "" {
			cands[i].Number = parts[i]
		}
	}
}

func parseAltCandidates(raw string) []Candidate {
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "|")
	out := make([]Candidate, 0, len(parts))
	for _, p := range parts {
		c1 := strings.IndexByte(p, ':')
		if c1 <= 0 {
			continue
		}
		rest := p[c1+1:]
		c2 := strings.IndexByte(rest, ':')
		if c2 < 0 {
			out = append(out, Candidate{Lemma: p[:c1], POS: rest})
			continue
		}
		tail := rest[c2+1:]
		maskPart := tail
		genderPart := ""
		if c3 := strings.IndexByte(tail, ':'); c3 >= 0 {
			maskPart = tail[:c3]
			genderPart = tail[c3+1:]
		}
		mask6, _ := strconv.ParseUint(maskPart, 16, 8)
		out = append(out, Candidate{
			Lemma:  p[:c1],
			POS:    rest[:c2],
			Cases:  decodeCases6(uint8(mask6)),
			Gender: genderPart,
		})
	}
	return out
}

func (l *Lemmatizer) lookupMorphBits(w string) (uint32, bool) {
	if l == nil || l.shared == nil {
		return 0, false
	}
	l.ensureMorph()
	ms := l.shared.morphStore.Load()
	if ms == nil || ms.morph == nil || ms.morph.Len() == 0 {
		return 0, false
	}
	if bits, ok := ms.morph.Get(w); ok {
		return bits, true
	}
	if wn := normYo(w); wn != w {
		if bits, ok := ms.morph.Get(wn); ok {
			return bits, true
		}
	}
	return 0, false
}

func (l *Lemmatizer) morphMaxKeyBytes() int {
	if l == nil || l.shared == nil {
		return 0
	}
	l.ensureMorph()
	ms := l.shared.morphStore.Load()
	if ms == nil || ms.morph == nil {
		return 0
	}
	return ms.morph.MaxKeyLen()
}

// walkMorphTails invokes fn for every suffix of full present in morph.tsv.gz, from longest to
// shortest, requiring at least minPrefRunes leading runes and minTailRunes trailing runes.
// Starts at len(full)-morphMaxKeyBytes() using zero-alloc string slices so work is O(1) in len(full).
func (l *Lemmatizer) walkMorphTails(full string, minPrefRunes, minTailRunes int, fn func(bits uint32) bool) {
	maxBytes := l.morphMaxKeyBytes()
	if maxBytes <= 0 || full == "" {
		return
	}
	minOff := 0
	prefCount := 0
	for prefCount < minPrefRunes && minOff < len(full) {
		_, sz := utf8.DecodeRuneInString(full[minOff:])
		if sz <= 0 {
			return
		}
		minOff += sz
		prefCount++
	}
	maxOff := len(full)
	tailCount := 0
	for tailCount < minTailRunes && maxOff > 0 {
		_, sz := utf8.DecodeLastRuneInString(full[:maxOff])
		if sz <= 0 {
			return
		}
		maxOff -= sz
		tailCount++
	}
	if prefCount < minPrefRunes || tailCount < minTailRunes || minOff > maxOff {
		return
	}
	start := minOff
	if bound := len(full) - maxBytes; bound > start {
		start = bound
		for start < len(full) && !utf8.RuneStart(full[start]) {
			start++
		}
	}
	for off := start; off <= maxOff; {
		tail := full[off:]
		if bits, ok := l.lookupMorphBits(tail); ok {
			if fn(bits) {
				return
			}
		}
		_, sz := utf8.DecodeRuneInString(tail)
		if sz <= 0 {
			return
		}
		off += sz
	}
}

// Analyze returns compact morphological information (POS, gender, number, cases, flags, and
// homonym candidates) for a single wordform using preloaded dictionary tables.
func (l *Lemmatizer) Analyze(word string) WordInfo {
	w := strings.Trim(strings.ToLower(word), "-")
	if w == "" {
		return WordInfo{Source: SourceOOV}
	}
	if l == nil {
		return WordInfo{Word: w, Lemma: w, Source: SourceOOV}
	}
	lemma, src := l.LookupWord(w)
	info := WordInfo{
		Word:    w,
		Lemma:   lemma,
		Source:  src,
		InVocab: src == SourceDict || src == SourceOverride,
	}

	bits, ok := l.lookupMorphBits(w)
	inferred := false
	var revLemma string
	var revCands []Candidate
	if !ok {
		bits, revLemma, revCands, ok = l.inferMorphFull(w)
		inferred = ok
	}
	if !ok {
		return info
	}
	if info.Source == SourceOOV && revLemma != "" {
		info.Lemma = revLemma
	}

	info.Known = true
	info.Inferred = inferred
	posIdx := int(bits & morphPOSMask)
	if posIdx > 0 && posIdx < len(posNames) {
		info.POS = posNames[posIdx]
	}
	genIdx := int((bits & morphGenderMask) >> morphGenderShift)
	if genIdx > 0 && genIdx < len(genderNames) {
		info.Gender = genderNames[genIdx]
	}
	numIdx := int((bits & morphNumberMask) >> morphNumberShift)
	if numIdx > 0 && numIdx < len(numberNames) {
		info.Number = numberNames[numIdx]
	}
	cases6 := uint8((bits & morphCasesMask) >> morphCasesShift)
	info.Cases = decodeCases6(cases6)
	if bits&morphFlagAnim != 0 {
		info.Animacy = "anim"
	} else if bits&morphFlagInan != 0 {
		info.Animacy = "inan"
	}
	info.Pltm = bits&morphFlagPltm != 0
	info.Sgtm = bits&morphFlagSgtm != 0
	info.Fixd = bits&morphFlagFixd != 0
	info.HasNoun = bits&morphFlagHasNoun != 0
	info.HasNomnNoun = bits&morphFlagHasNomnNoun != 0
	info.HasYo = bits&morphFlagHasYo != 0
	info.YoAmbiguous = bits&morphFlagYoAmbig != 0

	var rawAlt string
	var rawGenders string
	var rawNumbers string
	if l != nil && l.shared != nil {
		if ms := l.shared.morphStore.Load(); ms != nil && ms.altLemmas != nil && ms.altLemmas.Len() > 0 {
			if s, found := ms.altLemmas.Get(w); found {
				rawAlt = s
				if ms.altGenders != nil {
					rawGenders, _ = ms.altGenders.Get(w)
				}
				if ms.altNumbers != nil {
					rawNumbers, _ = ms.altNumbers.Get(w)
				}
			} else if wn := normYo(w); wn != w {
				rawAlt, _ = ms.altLemmas.Get(wn)
				if ms.altGenders != nil {
					rawGenders, _ = ms.altGenders.Get(wn)
				}
				if ms.altNumbers != nil {
					rawNumbers, _ = ms.altNumbers.Get(wn)
				}
			}
		}
	}
	if rawAlt != "" {
		info.Candidates = parseAltCandidates(rawAlt)
		applyAltGenders(info.Candidates, rawGenders)
		applyAltNumbers(info.Candidates, rawNumbers)
		info.IsHomonym = len(info.Candidates) >= 2
	} else if len(revCands) > 0 {
		info.Candidates = revCands
		info.IsHomonym = len(revCands) >= 2
	} else if info.POS != "" {
		info.Candidates = []Candidate{{
			Lemma:  info.Lemma,
			POS:    info.POS,
			Cases:  info.Cases,
			Gender: info.Gender,
			Number: info.Number,
		}}
	}
	return info
}

// WordCandidates returns all valid dictionary (lemma, POS, cases) parses for word.
// For unambiguous words returns a single-element slice; for homonyms like "пил" returns
// both "пить" (VERB) and "пила" (NOUN, gent).
func (l *Lemmatizer) WordCandidates(word string) []Candidate {
	return l.Analyze(word).Candidates
}

// AnalyzeBatch returns compact morphological analyses for words in exact 1-to-1 order.
func (l *Lemmatizer) AnalyzeBatch(words []string) []WordInfo {
	out := make([]WordInfo, len(words))
	for i, w := range words {
		out[i] = l.Analyze(w)
	}
	return out
}

// WordCandidatesBatch returns morphological candidates for each word in exact 1-to-1 order.
// Words without known/inferred candidates yield an empty non-nil slice.
func (l *Lemmatizer) WordCandidatesBatch(words []string) [][]Candidate {
	out := make([][]Candidate, len(words))
	for i, w := range words {
		cands := l.WordCandidates(w)
		if cands == nil {
			cands = []Candidate{}
		}
		out[i] = cands
	}
	return out
}

// PrepGoverns reports whether Russian preposition prep grammatically governs nextWord
// (e.g. PrepGoverns("с", "цинком") == true, PrepGoverns("к", "применению") == true,
// PrepGoverns("с", "1000") == false, PrepGoverns("в", "д") == false).
func (l *Lemmatizer) PrepGoverns(prep, nextWord string) bool {
	p := normYo(strings.ToLower(strings.TrimSpace(prep)))
	wantCases, ok := prepGovernedCases[p]
	if !ok {
		return false
	}
	nw := strings.Trim(strings.ToLower(strings.TrimSpace(nextWord)), "-")
	if nw == "" || utf8.RuneCountInString(nw) <= 1 {
		return false
	}
	bits, found := l.morphBits(nw)
	if !found {
		return false
	}
	if bits&morphFlagHasGoverned == 0 {
		return false
	}
	cases6 := uint8((bits & morphCasesMask) >> morphCasesShift)
	return (cases6 & wantCases) != 0
}
