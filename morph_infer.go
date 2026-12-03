package rulemma

import "strings"

// morphBits returns dictionary morphology bits for w, falling back to paradigm-based inference
// for word forms absent from morph.tsv.gz (e.g. "дипломом", "выдачей", "фритюрнице").
func (l *Lemmatizer) morphBits(w string) (uint32, bool) {
	if bits, ok := l.lookupMorphBits(w); ok {
		return bits, true
	}
	return l.inferMorphBits(w)
}

// inferMorphBits infers POS, gender, number and case bits for a word form that is missing from the
// morph table:
//  1. Exact match of the form against its lemma's inflection paradigm in paradigms.tsv.gz;
//  2. Regular superlative adjective endings on -ш- (высшим, лучшего, крупнейших);
//  3. Compound/prefixed Cyrillic words whose known tail (>= 5 runes, e.g. поддержкой in господдержкой)
//     exists as NOUN/ADJF/PRTF in morph.tsv.gz.
func (l *Lemmatizer) inferMorphBits(word string) (uint32, bool) {
	w := normYo(strings.Trim(strings.ToLower(word), "-"))
	if w == "" {
		return 0, false
	}
	if !isPureCyrillicWord(w) {
		// Support hybrid Latin/alphanumeric-prefixed hyphenated Russian nouns ("wi-fi-адаптер", "usb-флеш-накопитель").
		if strings.ContainsRune(w, '-') {
			return l.inferFromHyphenNoun(w)
		}
		return 0, false
	}
	lemma := l.Word(w)
	if lemma != "" {
		if bits, ok := l.inferFromParadigm(w, lemma); ok {
			return bits, true
		}
	}
	if bits, ok := l.inferSuperlativeAdj(w); ok {
		return bits, true
	}
	if bits, ok := l.inferFromCompoundTail(w); ok {
		return bits, true
	}
	if bits, ok := l.inferFromProductive(word, w); ok {
		return bits, true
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
	if isPureCyrillicWord(left) && !isInvariableHyphenFirstPart(left, rLm) {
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

func (l *Lemmatizer) inferFromCompoundTail(w string) (uint32, bool) {
	// For two-part hyphenated Russian nouns ("маркер-краска", "нож-шинковка", "кресло-качалка"),
	// follow standard Russian compound-noun head gender rules instead of blindly taking the right tail:
	// invariable prefixes ("тв-антенна", "мини-юбка", "фитнес-браслет") inherit from the right noun,
	// while two declinable nouns ("маркер-краска", "нож-шинковка") inherit gender from the left head noun.
	const yoBitMask = morphFlagHasYo | morphFlagYoAmbig
	if left, right, ok := splitTwoPartHyphenNoun(w); ok {
		rBits, hasR := l.lookupMorphBits(right)
		if hasR && (rBits&morphPOSMask) == 1 { // right is NOUN
			rLm := l.Word(right)
			if !isInvariableHyphenFirstPart(left, rLm) {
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
		if _, tail, _, ok := l.splitCompoundPrefixNoun(w, ps); ok {
			if bits, okM := l.lookupMorphBits(tail); okM {
				return bits &^ yoBitMask, true
			}
			if bits, okP := l.inferFromParadigm(tail, l.Word(tail)); okP {
				return bits &^ yoBitMask, true
			}
		}
		if _, tail, _, ok := l.splitInterfixCompoundNoun(w, ps); ok {
			if bits, okM := l.lookupMorphBits(tail); okM {
				return bits &^ yoBitMask, true
			}
			if bits, okP := l.inferFromParadigm(tail, l.Word(tail)); okP {
				return bits &^ yoBitMask, true
			}
		}
	}
	runes := []rune(w)
	n := len(runes)
	if n < 7 {
		return 0, false
	}
	// Try longest known suffix >= 5 runes with at least a 2-rune Cyrillic prefix (e.g. гос+поддержкой, авто+мойкой).
	for cut := 2; cut <= n-5; cut++ {
		tail := string(runes[cut:])
		if bits, ok := l.lookupMorphBits(tail); ok {
			pos := bits & morphPOSMask
			if pos == 1 || pos == 2 || pos == 7 { // NOUN, ADJF, PRTF
				return bits &^ yoBitMask, true
			}
		}
	}
	return 0, false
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
