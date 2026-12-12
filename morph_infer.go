package rulemma

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// morphBits returns dictionary morphology bits for w, falling back to paradigm-based inference
// for word forms absent from morph.tsv.gz (e.g. "дипломом", "выдачей", "фритюрнице").
func (l *Lemmatizer) morphBits(w string) (uint32, bool) {
	if bits, ok := l.lookupMorphBits(w); ok {
		return bits, true
	}
	return l.inferMorphBits(w)
}

// inferMorphBits infers POS, gender, number and case bits for a word form that is missing from the
// morph table.
func (l *Lemmatizer) inferMorphBits(word string) (uint32, bool) {
	bits, _, _, ok := l.inferMorphFull(word)
	return bits, ok
}

// inferMorphFull infers POS, gender, number, case bits (and optionally lemma/candidates for reverse
// paradigm matches) for a word form that is missing from morph.tsv.gz:
//  1. Exact match of the form against its lemma's inflection paradigm in paradigms.tsv.gz;
//  2. Reverse paradigm lookup for OOV inflected noun forms of dictionary lemmas in paradigms.tsv.gz
//     (e.g. "налогоплательщика" -> "налогоплательщик", "вандалами" -> "вандал", "мэру" -> "мэр");
//  3. Regular superlative adjective endings on -ш- (высшим, лучшего, крупнейших);
//  4. Unambiguous Russian reflexive/infinitive/gerund OOV verb endings (-ться, -лась, -ется, -овать, -вшись);
//  5. Compound/prefixed Cyrillic words whose known tail (>= 5 runes, e.g. поддержкой in господдержкой)
//     exists as NOUN/ADJF/PRTF in morph.tsv.gz (excluding feminine past-tense verbs like "закрыла");
//  6. Productive OOV noun paradigms (guarded against past-tense verbs and masc/neut genitives).
func (l *Lemmatizer) inferMorphFull(word string) (uint32, string, []Candidate, bool) {
	w := normYo(strings.Trim(strings.ToLower(word), "-"))
	if w == "" {
		return 0, "", nil, false
	}
	if !isPureCyrillicWord(w) {
		// Support hybrid Latin/alphanumeric-prefixed hyphenated Russian nouns ("wi-fi-адаптер", "usb-флеш-накопитель").
		if strings.ContainsRune(w, '-') {
			bits, ok := l.inferFromHyphenNoun(w)
			return bits, "", nil, ok
		}
		return 0, "", nil, false
	}
	lemma, src := l.LookupWord(w)
	if src == SourceOOV {
		if bits, revLm, revCands, ok := l.inferFromParadigmReverse(w); ok {
			return bits, revLm, revCands, true
		}
		if lemma != "" {
			if bits, ok := l.inferFromParadigm(w, lemma); ok {
				return bits, "", nil, true
			}
		}
	} else if lemma != "" {
		if bits, ok := l.inferFromParadigm(w, lemma); ok {
			return bits, "", nil, true
		}
	}
	if bits, ok := l.inferSuperlativeAdj(w); ok {
		return bits, "", nil, true
	}
	if bits, ok := inferUnambigVerb(w); ok {
		return bits, "", nil, true
	}
	skipNounTail := (src == SourceDict || src == SourceOverride) && strings.HasSuffix(w, "ой") && strings.TrimSuffix(w, "ой")+"ый" == lemma
	if bits, ok := l.inferFromCompoundTail(w, skipNounTail); ok {
		return bits, "", nil, true
	}
	if bits, ok := l.inferFromProductive(word, w); ok {
		if !(skipNounTail && (bits&morphPOSMask) == 1) {
			return bits, "", nil, true
		}
	}
	return 0, "", nil, false
}

// inferFromParadigmReverse resolves an OOV pure-Cyrillic inflected noun form with 100% recall
// across every declinable noun paradigm in paradigms.tsv.gz by querying ps.revIndex on every
// rune-aligned suffix of w and verifying exact slot generation via inferFromParadigm.
func (l *Lemmatizer) inferFromParadigmReverse(w string) (uint32, string, []Candidate, bool) {
	if strings.ContainsRune(w, '-') || looksLikePastFemVerb(w) {
		return 0, "", nil, false
	}
	ps := l.getParadigmStore()
	if ps == nil || ps.words.Len() == 0 || len(ps.revIndex) == 0 {
		return 0, "", nil, false
	}

	type hit struct {
		cand Candidate
		bits uint32
	}
	var hits []hit
	seen := make(map[string]struct{}, 4)

	// Walk every rune boundary from end of w down to maxRevEnd (including empty ending "" for zero-ending gen.pl like "папах" -> "папаха").
	for pos := len(w); ; {
		end := w[pos:]
		if len(end) > ps.maxRevEnd {
			break
		}
		if lemSufs, ok := ps.revIndex[end]; ok {
			stem := w[:pos]
			for _, lemSuf := range lemSufs {
				cand := stem + lemSuf
				if cand == "" {
					continue
				}
				if _, dup := seen[cand]; dup {
					continue
				}
				ref, found := ps.getWord(cand)
				if !found || (ref.flags&pfKindMask) != pfKindNoun || (ref.flags&pfFixd) != 0 {
					continue
				}
				bits, okP := l.inferFromParadigm(w, cand)
				if !okP {
					continue
				}
				seen[cand] = struct{}{}
				c6 := uint8((bits & morphCasesMask) >> morphCasesShift)
				gIdx := int((bits & morphGenderMask) >> morphGenderShift)
				gName := ""
				if gIdx > 0 && gIdx < len(genderNames) {
					gName = genderNames[gIdx]
				}
				nIdx := int((bits & morphNumberMask) >> morphNumberShift)
				nName := ""
				if nIdx > 0 && nIdx < len(numberNames) {
					nName = numberNames[nIdx]
				}
				hits = append(hits, hit{
					cand: Candidate{
						Lemma:  cand,
						POS:    "NOUN",
						Cases:  decodeCases6(c6),
						Gender: gName,
						Number: nName,
					},
					bits: bits,
				})
			}
		}
		if pos == 0 {
			break
		}
		_, sz := utf8.DecodeLastRuneInString(w[:pos])
		if sz <= 0 {
			break
		}
		pos -= sz
	}

	if len(hits) == 0 {
		return 0, "", nil, false
	}
	sort.Slice(hits, func(i, j int) bool {
		return hits[i].cand.Lemma < hits[j].cand.Lemma
	})

	mergedBits := hits[0].bits
	firstLemma := hits[0].cand.Lemma
	limit := len(hits)
	if limit > 5 {
		limit = 5
	}
	cands := make([]Candidate, 0, limit)
	for i, h := range hits {
		if i < limit {
			cands = append(cands, h.cand)
		}
		if i == 0 {
			continue
		}
		c6 := (h.bits & morphCasesMask) >> morphCasesShift
		mergedCases := ((mergedBits & morphCasesMask) >> morphCasesShift) | c6
		mergedBits = (mergedBits &^ morphCasesMask) | (mergedCases << morphCasesShift)
		n1 := (mergedBits & morphNumberMask) >> morphNumberShift
		n2 := (h.bits & morphNumberMask) >> morphNumberShift
		if n1 != n2 && n1 != 0 && n2 != 0 {
			mergedBits = (mergedBits &^ morphNumberMask) | (uint32(3) << morphNumberShift)
		}
		if h.bits&morphFlagHasNomnNoun != 0 {
			mergedBits |= morphFlagHasNomnNoun
		}
	}
	return mergedBits, firstLemma, cands, true
}

// inferUnambigVerb classifies OOV pure-Cyrillic words with zero-ambiguity Russian verb/infinitive/gerund endings.
func inferUnambigVerb(w string) (uint32, bool) {
	if strings.ContainsRune(w, '-') {
		return 0, false
	}
	n := utf8.RuneCountInString(w)
	if n < 6 {
		return 0, false
	}
	// Reflexive infinitives (100% INFN across OpenCorpora).
	if strings.HasSuffix(w, "ться") || strings.HasSuffix(w, "тись") || strings.HasSuffix(w, "чься") {
		return 6 | morphFlagHasVerb, true
	}
	// Productive -овать/-евать/-ировать infinitives (exclude "кровать" compounds).
	if n >= 7 && !strings.HasSuffix(w, "кровать") &&
		(strings.HasSuffix(w, "овать") || strings.HasSuffix(w, "евать") || strings.HasSuffix(w, "ировать")) {
		return 6 | morphFlagHasVerb, true
	}
	// Reflexive finite verbs (100% VERB for len >= 6 across OpenCorpora).
	switch {
	case strings.HasSuffix(w, "лась"):
		return 5 | (2 << morphGenderShift) | (1 << morphNumberShift) | morphFlagHasVerb, true
	case strings.HasSuffix(w, "лось"):
		return 5 | (3 << morphGenderShift) | (1 << morphNumberShift) | morphFlagHasVerb, true
	case strings.HasSuffix(w, "лись"):
		return 5 | (2 << morphNumberShift) | morphFlagHasVerb, true
	case strings.HasSuffix(w, "ется"), strings.HasSuffix(w, "ится"):
		return 5 | (1 << morphNumberShift) | morphFlagHasVerb, true
	case strings.HasSuffix(w, "ются"), strings.HasSuffix(w, "утся"),
		strings.HasSuffix(w, "атся"), strings.HasSuffix(w, "ятся"):
		return 5 | (2 << morphNumberShift) | morphFlagHasVerb, true
	}
	// Reflexive past gerunds (e.g. "отравившись").
	if n >= 7 && (strings.HasSuffix(w, "вшись") || strings.HasSuffix(w, "шись")) {
		return 9 | morphFlagHasVerb, true
	}
	return 0, false
}

func (l *Lemmatizer) inferFromHyphenNoun(w string) (uint32, bool) {
	left, right, ok := splitTwoPartHyphenNoun(w)
	if !ok || !isPureCyrillicWord(right) {
		return 0, false
	}
	rBits, hasR := l.lookupMorphBits(right)
	if !hasR {
		rBits, hasR = l.inferFromParadigm(right, l.Word(right))
	}
	if !hasR {
		rBits, hasR = l.inferFromProductive(right, right)
	}
	if !hasR || (rBits&morphPOSMask) != 1 {
		return 0, false
	}
	const yoBitMask = morphFlagHasYo | morphFlagYoAmbig
	rLm := l.Word(right)
	if isPureCyrillicWord(left) && !l.isInvariableHyphenFirst(left, rLm) {
		if lBits, hasL := l.lookupMorphBits(left); hasL && (lBits&morphPOSMask) == 1 && (lBits&morphFlagFixd) == 0 {
			rNum := int((rBits & morphNumberMask) >> morphNumberShift)
			if !(left == l.Word(left) && rNum == 2) {
				return lBits &^ yoBitMask, true
			}
		}
	}
	return rBits &^ yoBitMask, true
}

func (l *Lemmatizer) inferFromProductive(orig, w string) (uint32, bool) {
	pm, ok := l.inferProductiveNoun(orig, w)
	if !ok {
		return 0, false
	}
	var cases uint8
	var sing, plur bool
	for slot, form := range pm.forms {
		if form == "" || form != w {
			continue
		}
		if slot < 6 {
			cases |= 1 << uint(slot)
			sing = true
		} else {
			cases |= 1 << uint(slot-6)
			plur = true
		}
	}
	if cases == 0 {
		return 0, false
	}
	g := uint32((pm.ref.flags & pfGenderMask) >> pfGenderShift)
	var numBits uint32
	switch {
	case sing && plur:
		numBits = 3
	case plur:
		numBits = 2
	default:
		numBits = 1
	}
	animFlag := morphFlagInan
	if pm.ref.flags&pfAnim != 0 {
		animFlag = morphFlagAnim
	}
	bits := uint32(1) | (g << morphGenderShift) | (numBits << morphNumberShift) |
		(uint32(cases) << morphCasesShift) | animFlag | morphFlagHasNoun | morphFlagHasGoverned
	if pm.ref.flags&pfPltm != 0 {
		bits |= morphFlagPltm
	}
	if cases&caseBitNomn != 0 {
		bits |= morphFlagHasNomnNoun
	}
	return bits, true
}

func (l *Lemmatizer) inferSuperlativeAdj(w string) (uint32, bool) {
	// Regular Russian superlative adjectives in -ш- whose nominative -ший exists in l.lemmas (высший->высокий).
	type sufSpec struct {
		suf    string
		cases  uint8
		num    uint32 // 1=sing, 2=plur, 3=both
		gender uint32 // 0=none, 1=masc, 2=femn, 3=neut
	}
	specs := [...]sufSpec{
		{"шими", caseBitAblt, 2, 0},
		{"шего", caseBitGent | caseBitAccs, 1, 0},
		{"шему", caseBitDatv, 1, 0},
		{"шим", caseBitAblt | caseBitDatv, 3, 0},
		{"ших", caseBitGent | caseBitAccs | caseBitLoct, 2, 0},
		{"шем", caseBitLoct, 1, 0},
		{"шей", caseBitGent | caseBitDatv | caseBitAblt | caseBitLoct, 1, 2},
		{"шую", caseBitAccs, 1, 2},
		{"шая", caseBitNomn, 1, 2},
		{"шее", caseBitNomn | caseBitAccs, 1, 3},
		{"шие", caseBitNomn | caseBitAccs, 2, 0},
		{"ший", caseBitNomn | caseBitAccs, 1, 1},
	}
	for _, sp := range specs {
		if !strings.HasSuffix(w, sp.suf) {
			continue
		}
		stem := strings.TrimSuffix(w, sp.suf)
		if len([]rune(stem)) < 2 {
			continue
		}
		if _, ok := l.lookupMergedEntry(stem + "ший"); ok {
			bits := uint32(2) | (sp.gender << morphGenderShift) | (sp.num << morphNumberShift) |
				(uint32(sp.cases) << morphCasesShift) | morphFlagHasAdj | morphFlagHasGoverned
			return bits, true
		}
	}
	return 0, false
}

func (l *Lemmatizer) inferFromCompoundTail(w string, skipNounTail bool) (uint32, bool) {
	// For two-part hyphenated Russian nouns ("маркер-краска", "нож-шинковка", "кресло-качалка", "мини-метла"),
	// follow standard Russian compound-noun head gender rules instead of blindly taking the right tail:
	// invariable prefixes ("тв-антенна", "мини-юбка", "фитнес-браслет") inherit from the right noun,
	// while two declinable nouns ("маркер-краска", "нож-шинковка") inherit gender from the left head noun.
	const yoBitMask = morphFlagHasYo | morphFlagYoAmbig
	if !skipNounTail {
		if left, right, ok := splitTwoPartHyphenNoun(w); ok {
			if isTomYamHyphen(left, right) && !l.hasExplicitOverride(w) && !l.hasTomYamRightOverride(right) {
				if bits, okP := l.inferFromParadigm(right, "ям"); okP {
					return bits &^ yoBitMask, true
				}
			}
			rBits, hasR := l.lookupMorphBits(right)
			if hasR && (rBits&morphPOSMask) == 1 { // right is NOUN
				rLm := l.Word(right)
				if !l.isInvariableHyphenFirst(left, rLm) {
					if lBits, hasL := l.lookupMorphBits(left); hasL && (lBits&morphPOSMask) == 1 && (lBits&morphFlagFixd) == 0 {
						// If left is frozen singular before an explicitly plural right noun ("флеш-карты"), keep right.
						rNum := int((rBits & morphNumberMask) >> morphNumberShift)
						if !(left == l.Word(left) && rNum == 2) {
							return lBits &^ yoBitMask, true
						}
					}
				}
				return rBits &^ yoBitMask, true
			}
		}
		if ps := l.getParadigmStore(); ps != nil && ps.words.Len() > 0 {
			if pref, tail, _, ok := l.splitCompoundPrefixNoun(w, ps); ok {
				if !(pref == "со" && looksLikePastFemVerb(w)) {
					if bits, okM := l.lookupMorphBits(tail); okM && (bits&morphPOSMask) == 1 {
						return bits &^ yoBitMask, true
					}
					if bits, okP := l.inferFromParadigm(tail, l.Word(tail)); okP && (bits&morphPOSMask) == 1 {
						return bits &^ yoBitMask, true
					}
				}
			}
			if _, tail, _, ok := l.splitInterfixCompoundNoun(w, ps); ok {
				if bits, okM := l.lookupMorphBits(tail); okM && (bits&morphPOSMask) == 1 {
					return bits &^ yoBitMask, true
				}
				if bits, okP := l.inferFromParadigm(tail, l.Word(tail)); okP && (bits&morphPOSMask) == 1 {
					return bits &^ yoBitMask, true
				}
			}
		}
	}
	if looksLikePastFemVerb(w) {
		return 0, false
	}
	// Try longest known suffix >= 5 runes with at least a 2-rune Cyrillic prefix (e.g. гос+поддержкой, авто+мойкой).
	// When w already resolves to a dictionary -а/-я lemma (e.g. дицентра, королла, минерва, монарда),
	// skip arbitrary masculine noun tails (центра, ролла, нерва, нарда) so gender stays consistent with the lemma.
	dictFemnEnd := false
	if lm, src := l.LookupWord(w); src == SourceDict && (strings.HasSuffix(lm, "а") || strings.HasSuffix(lm, "я")) {
		dictFemnEnd = true
	}
	var foundBits uint32
	found := false
	l.walkMorphTails(w, 2, 5, func(bits uint32) bool {
		pos := bits & morphPOSMask
		if pos == 1 && skipNounTail {
			return false
		}
		if pos == 1 && dictFemnEnd && ((bits&morphGenderMask)>>morphGenderShift) == 1 {
			return false
		}
		if pos == 1 || pos == 2 || pos == 7 { // NOUN, ADJF, PRTF
			foundBits = bits &^ yoBitMask
			found = true
			return true
		}
		return false
	})
	return foundBits, found
}

func (l *Lemmatizer) inferFromParadigm(w, lemma string) (uint32, bool) {
	ps := l.getParadigmStore()
	ref, found := ps.getWord(lemma)
	if !found {
		return 0, false
	}

	var bits uint32
	kind := ref.flags & pfKindMask
	if kind == pfKindNoun {
		if ref.flags&pfAnim != 0 {
			bits |= morphFlagAnim
		} else if ref.flags&pfInan != 0 {
			bits |= morphFlagInan
		}
	}
	if ref.flags&pfPltm != 0 {
		bits |= morphFlagPltm
	}
	if ref.flags&pfSgtm != 0 {
		bits |= morphFlagSgtm
	}

	// Indeclinable (Fixd): the form must equal the lemma; all cases are possible.
	if ref.flags&pfFixd != 0 || ref.pid == 0 {
		if w != lemma {
			return 0, false
		}
		bits |= morphFlagFixd | uint32(caseBitNomn|caseBitGent|caseBitDatv|caseBitAccs|caseBitAblt|caseBitLoct)<<morphCasesShift
		bits |= uint32(3) << morphNumberShift
		if kind == pfKindAdj {
			bits |= 2 | morphFlagHasAdj | morphFlagHasGoverned
		} else {
			g := uint32((ref.flags & pfGenderMask) >> pfGenderShift)
			bits |= 1 | g<<morphGenderShift | morphFlagHasNoun | morphFlagHasNomnNoun | morphFlagHasGoverned
		}
		return bits, true
	}
	if int(ref.pid) >= len(ps.defs) {
		return 0, false
	}
	def := ps.defs[ref.pid]

	var cases uint8
	var sing, plur bool
	var genders [4]bool
	for slot := range def.endings {
		form, ok := applyParadigmSlot(lemma, def, slot)
		if !ok || form != w {
			continue
		}
		switch def.kind {
		case 'N':
			if slot < 6 {
				cases |= 1 << uint(slot)
				sing = true
			} else if slot < 12 {
				cases |= 1 << uint(slot-6)
				plur = true
			}
		case 'A':
			switch {
			case slot < 18:
				cases |= 1 << uint(slot%6)
				sing = true
				genders[1+slot/6] = true
			case slot < 24:
				cases |= 1 << uint(slot-18)
				plur = true
			case slot == 24:
				cases |= caseBitAccs
				sing = true
				genders[1] = true
			case slot == 25:
				cases |= caseBitAccs
				plur = true
			}
		}
	}
	if cases == 0 {
		return 0, false
	}

	bits |= uint32(cases) << morphCasesShift
	switch {
	case sing && plur:
		bits |= uint32(3) << morphNumberShift
	case plur:
		bits |= uint32(2) << morphNumberShift
	default:
		bits |= uint32(1) << morphNumberShift
	}
	if def.kind == 'N' {
		g := uint32((ref.flags & pfGenderMask) >> pfGenderShift)
		bits |= 1 | g<<morphGenderShift | morphFlagHasNoun | morphFlagHasGoverned
		if cases&caseBitNomn != 0 {
			bits |= morphFlagHasNomnNoun
		}
	} else {
		bits |= 2 | morphFlagHasAdj | morphFlagHasGoverned
		gCount, gIdx := 0, 0
		for i := 1; i <= 3; i++ {
			if genders[i] {
				gCount++
				gIdx = i
			}
		}
		if gCount == 1 && !plur {
			bits |= uint32(gIdx) << morphGenderShift
		}
		if ref.flags&pfYoAlt == 0 {
			if lBits, okL := l.lookupMorphBits(lemma); okL {
				bits |= lBits & (morphFlagHasYo | morphFlagYoAmbig)
			}
		}
	}
	return bits, true
}
