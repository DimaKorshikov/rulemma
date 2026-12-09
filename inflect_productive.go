package rulemma

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// invariableAnalyticalModifiers lists indeclinable (Fixd) analytical prefix-words that act
// as preposed modifiers rather than phrase heads when followed by a declinable nominative noun
// (e.g. "авто палатка" -> "авто палаток", "аудио кабель" -> "аудио кабелей",
// "видео карта" -> "видео карт", "эко кожа" -> "эко кожи").
// Standalone product heads such as "кофе", "пальто", "акб", "какао", "такси" are NOT listed here.
var invariableAnalyticalModifiers = map[string]struct{}{
	"авто": {}, "аудио": {}, "видео": {}, "фото": {}, "радио": {}, "теле": {}, "кино": {},
	"мото": {}, "вело": {}, "авиа": {}, "аэро": {}, "аква": {}, "био": {}, "эко": {},
	"гео": {}, "нео": {}, "евро": {}, "микро": {}, "макро": {}, "нано": {}, "моно": {},
	"поли": {}, "мини": {}, "макси": {}, "мульти": {}, "супер": {}, "мега": {}, "гипер": {},
	"ультра": {}, "смарт": {}, "турбо": {}, "термо": {}, "гидро": {}, "вибро": {}, "пневмо": {},
	"электро": {}, "веб": {}, "флеш": {}, "дизель": {}, "фитнес": {}, "спорт": {}, "офис": {},
	"экспресс": {}, "премиум": {}, "люкс": {}, "эконом": {}, "элит": {}, "бэби": {}, "беби": {},
	"проф": {}, "спец": {}, "зоо": {}, "мед": {}, "вет": {}, "тех": {}, "ретро": {}, "винтаж": {},
	"арт": {}, "спа": {}, "барбекю": {}, "биде": {}, "онлайн": {}, "офлайн": {}, "оффлайн": {},
	"бизнес": {}, "бьюти": {}, "фэшн": {}, "кибер": {}, "робо": {}, "стрим": {}, "гейм": {},
	"экстра": {}, "тренд": {}, "лайт": {}, "фаст": {}, "кросс": {}, "стрит": {}, "сплит": {},
	"тв": {}, "двд": {}, "сд": {}, "дрип": {}, "селфи": {}, "блютус": {},
}

// possessiveFixdModifiers lists Fixd entries from invariableAnalyticalModifiers that also
// frequently stand as autonomous possessed nouns governing a genitive singular tail
// ("селфи девушки" -> "5 селфи девушки", "фото девушки" -> "5 фото девушки",
// "видео компании", "авто семьи"). When followed by a form ambiguous between genitive singular
// and nominative plural, the Fixd noun stays head; strictly nominative heads still shift right
// ("селфи палка" -> "селфи палки", "селфи штативы" -> "селфи штативов", "авто палатка" -> "авто палаток").
var possessiveFixdModifiers = map[string]struct{}{
	"селфи": {}, "фото": {}, "видео": {}, "аудио": {}, "авто": {},
	"кино": {}, "радио": {}, "барбекю": {}, "биде": {}, "спа": {},
	"тв": {}, "двд": {}, "сд": {},
}

// preposedNounModifiers lists declinable (non-Fixd) analytical noun modifiers that remain
// uninflected in their citation (nominative singular) form before a nominative head noun
// (e.g. "блютуз колонка" -> "блютуз колонки", "степ платформа" -> "степ платформы",
// "фитнес браслет" -> "фитнес браслеты", "бизнес план" -> "бизнес планы"),
// while still declining normally when used standalone ("блютуз" -> "блютуза", "степ" -> "степом").
//
// The boolean value controls handling of right nouns ambiguous between genitive singular and
// nominative plural (e.g. "колонки", "платформы", "компании", "директора", "картины"):
//   - true:  purely attributive in Russian noun phrases ("блютуз колонки" -> "блютуз колонок",
//            "степ платформы" -> "степ платформ", "сплит системы" -> "сплит систем");
//   - false: may govern a possessive genitive ("офис компании", "бизнес директора",
//            "интернет компании", "дизель трактора", "спорт страны", "штрих картины"),
//            so the right noun must be strictly nominative without genitive overlap
//            (citation form, productive plural, or nomn without gent such as "бизнес планы" -> "бизнес планов").
var preposedNounModifiers = map[string]bool{
	"блютуз": true, "блютус": true, "степ": true, "вайфай": true,
	"фитнес": true, "онлайн": true, "офлайн": true, "оффлайн": true,
	"сплит": true, "экспресс": true, "премиум": true, "эконом": true, "элит": true,
	"смарт": true, "флеш": true, "веб": true,
	"кибер": true, "робо": true, "бьюти": true, "фэшн": true,
	"лайт": true, "фаст": true, "стрит": true, "дрип": true,
	"штрих": false, "интернет": false, "бизнес": false, "спорт": false, "офис": false,
	"дизель": false, "гриль": false, "лазер": false, "вакуум": false,
	"винтаж": false, "люкс": false, "кросс": false, "тренд": false,
	"стрим": false, "гейм": false,
}

// productiveMascNounSuffixes lists high-precision Russian and international noun-forming suffixes
// for regular masculine OOV nouns ending in a consonant. Requiring either a dictionary NOUN tag
// or one of these positive noun suffixes guarantees that OOV past verbs ("шифранул", "задеплоил"),
// 3sg verbs ("морозит"), and short participles ("зарефакторен") are never falsely inflected.
var productiveMascNounSuffixes = []string{
	// Russian tool, device, agent, and compound noun heads
	"приемник", "отбойник", "инструмент", "комплект", "автомат", "сборник", "фермент",
	"датчик", "массажер", "инвертор", "бластер", "стример", "сабвуфер", "диффузор",
	"секвенсор", "камкордер", "перлит", "гранит", "дорнит", "винил", "картон",
	"верт", "плав", "съем", "ввод", "шланг", "каток", "канал", "мешок", "шлем", "лист", "звук", "тент",
	"рез", "гиб", "лом", "мет", "ход", "кол", "дув", "мер", "дав", "жим", "лов", "воз", "нос", "гон", "вар", "грев",
	"ник", "чик", "щик", "унок", "енок", "онок", "ачек", "очек", "ичек",
	// Productive international & modern technical noun suffixes
	"атор", "ятор", "итор", "тор", "метр", "скоп", "граф", "стат", "трон", "фон", "лог",
	"борд", "гард", "корд", "блок", "бокс", "шоп", "шот", "пад", "бар", "байк", "фойл", "тейп",
	"стик", "стрим", "трек", "драйв", "лайт", "лайн", "фреш", "фог", "шуз", "шлаг", "лаг", "лок", "пак",
	"инг", "ант", "ент", "лакт", "лат", "мат", "диак", "троп", "цид", "изм", "окс", "екс", "икс", "акс",
	"тин", "лин", "мин", "зин", "рин", "пин", "син", "фин", "лон", "зон", "тон", "рон", "мон", "кон",
	"ист", "аст", "ост", "уст", "аж", "уж", "оз", "ез", "ид", "ер", "эр", "ор", "ик", "ак",
}

// productiveAnimMascSuffixes lists high-confidence animate masculine person/agent suffixes and roots
// for Class 10 productive OOV nouns ("вайбкодер" -> accs "нового вайбкодера", "стример" -> "стримера",
// "геймер" -> "геймера", "блогер" -> "блогера", "тестировщик" -> "тестировщика"),
// while explicitly excluding inanimate electronic/hardware devices ("энкодер", "декодер", "фоторезист", "гофролист").
var productiveAnimMascSuffixes = []string{
	"кодер", "блогер", "стример", "геймер", "хейтер", "трейдер",
	"дизайнер", "менеджер", "разработчик", "тестировщик", "подписчик", "продавец",
	"инженер", "монтажер", "продюсер", "режиссер", "тренер", "мастер", "юзер",
	"админ", "модератор", "куратор", "спикер", "спидраннер", "косплеер",
	"тиктокер", "ютубер", "подкастер", "программист", "журналист", "специалист",
	"навт", "вед", "фил", "фоб", "ист",
}

func isProductiveAnimMasc(lm string, runeLen int) bool {
	// Exclude inanimate devices/materials that happen to share -кодер/-ист endings
	for _, inanSuf := range []string{
		"энкодер", "декодер", "транскодер", "вокодер", "рекодер",
		"резист", "твист", "прайслист", "плейлист", "треклист", "чеклист",
		"гофролист", "профлист", "евролист", "термолист", "пенолист", "стеклолист", "автолист",
	} {
		if strings.HasSuffix(lm, inanSuf) {
			return false
		}
	}
	for _, suf := range productiveAnimMascSuffixes {
		if strings.HasSuffix(lm, suf) {
			sufRunes := len([]rune(suf))
			if sufRunes >= 5 || runeLen-sufRunes >= 3 {
				return true
			}
		}
	}
	return false
}

// matchCasingAndYo preserves capitalization from orig and restores explicit 'ё'/'Ё'
// on matching unchanged stem prefix positions (e.g. "шуруповёрт" -> "шуруповёртов",
// "отвёртка" -> "отвёрток", "Ёршик" -> "Ёршиков", while "ковёр" -> "ковров").
// Callers MUST skip this helper (calling matchCasing directly) for dictionary lemmas
// flagged with pfYoAlt (stress/ё-alternating paradigms such as звёзды/звезда, сёстры/сестра,
// колёса/колесо, зёрна/зерно, ёж/ежом).
func matchCasingAndYo(orig, inflected string) string {
	if orig == "" || inflected == "" {
		return inflected
	}
	if strings.ContainsAny(orig, "ёЁ") {
		origLow := []rune(strings.ToLower(orig))
		infRunes := []rune(inflected)
		limit := len(origLow)
		if len(infRunes) < limit {
			limit = len(infRunes)
		}
		changed := false
		for i := 0; i < limit; i++ {
			or := origLow[i]
			ir := infRunes[i]
			if or == 'ё' && ir == 'е' {
				infRunes[i] = 'ё'
				changed = true
				continue
			}
			if or != ir {
				break
			}
		}
		if changed {
			inflected = string(infRunes)
		}
	}
	return matchCasing(orig, inflected)
}

func isShortUpperAcronym(s string) bool {
	runes := []rune(s)
	if len(runes) < 2 || len(runes) > 5 {
		return false
	}
	hasLetter := false
	for _, r := range runes {
		if unicode.IsLetter(r) {
			hasLetter = true
			if !unicode.IsUpper(r) {
				return false
			}
		} else {
			return false
		}
	}
	return hasLetter
}

func isRusVowel(r rune) bool {
	switch r {
	case 'а', 'е', 'ё', 'и', 'о', 'у', 'ы', 'э', 'ю', 'я':
		return true
	}
	return false
}

func isVelarOrSibilant(r rune) bool {
	switch r {
	case 'г', 'к', 'х', 'ж', 'ш', 'ч', 'щ':
		return true
	}
	return false
}

func isSibilant(r rune) bool {
	switch r {
	case 'ж', 'ш', 'ч', 'щ':
		return true
	}
	return false
}

func hasProductiveMascSuffix(lm string, runeLen int) bool {
	for _, suf := range productiveMascNounSuffixes {
		if strings.HasSuffix(lm, suf) {
			sufRunes := len([]rune(suf))
			// Require at least 2 stem runes before the suffix (3 before 2-rune suffixes like -ер/-ор/-ик/-ак/-ид/-оз/-ез/-аж/-уж).
			minStem := 2
			if sufRunes <= 2 {
				minStem = 3
			}
			if runeLen-sufRunes >= minStem {
				return true
			}
		}
	}
	return false
}

// buildProductiveFemnKa constructs a 12-slot feminine 1st-declension -ка paradigm with Russian
// fleeting-vowel rules in genitive plural. Pure non-recursive helper (never calls Word()).
func buildProductiveFemnKa(lm string, isPl, isAnim bool) (productiveNounMeta, bool) {
	runes := []rune(lm)
	n := len(runes)
	if n < 5 || !strings.HasSuffix(lm, "ка") {
		return productiveNounMeta{}, false
	}
	stem := strings.TrimSuffix(lm, "а") // ends with 'к'
	preK := runes[n-3]
	var genPl string
	switch {
	case isRusVowel(preK):
		genPl = stem
	case preK == 'ь' || preK == 'й':
		genPl = string(runes[:n-3]) + "ек"
	case isSibilant(preK) || preK == 'ц':
		genPl = string(runes[:n-2]) + "ек"
	default:
		genPl = string(runes[:n-2]) + "ок"
	}
	animFlag := pfInan
	accsPl := stem + "и"
	if isAnim {
		animFlag = pfAnim
		accsPl = genPl
	}
	return productiveNounMeta{
		lemma: lm,
		ref:   paradigmRef{flags: pfKindNoun | (2 << pfGenderShift) | animFlag},
		forms: [12]string{
			lm, stem + "и", stem + "е", stem + "у", stem + "ой", stem + "е",
			stem + "и", genPl, stem + "ам", accsPl, stem + "ами", stem + "ах",
		},
		isPl: isPl,
	}, true
}

// buildProductiveFemnA constructs a 12-slot regular feminine 1st-declension -а paradigm
// (after a true consonant). Pure non-recursive helper (never calls Word()).
func buildProductiveFemnA(lm string, isPl, isAnim, allowShort bool) (productiveNounMeta, bool) {
	if strings.HasSuffix(lm, "ка") {
		return buildProductiveFemnKa(lm, isPl, isAnim)
	}
	runes := []rune(lm)
	n := len(runes)
	minLen := 5
	if allowShort {
		minLen = 4
	}
	if n < minLen || !strings.HasSuffix(lm, "а") || !isRusConsonant(runes[n-2]) || runes[n-2] == 'й' {
		return productiveNounMeta{}, false
	}
	stem := strings.TrimSuffix(lm, "а")
	lastC := runes[n-2]
	gentSg := stem + "ы"
	if isVelarOrSibilant(lastC) {
		gentSg = stem + "и"
	}
	abltSg := stem + "ой"
	if isSibilant(lastC) || lastC == 'ц' {
		abltSg = stem + "ей"
	}
	animFlag := pfInan
	accsPl := gentSg
	if isAnim {
		animFlag = pfAnim
		accsPl = stem
	}
	return productiveNounMeta{
		lemma: lm,
		ref:   paradigmRef{flags: pfKindNoun | (2 << pfGenderShift) | animFlag},
		forms: [12]string{
			lm, gentSg, stem + "е", stem + "у", abltSg, stem + "е",
			gentSg, stem, stem + "ам", accsPl, stem + "ами", stem + "ах",
		},
		isPl: isPl,
	}, true
}

// lookupTailFlags mirrors morph_infer.go's inferFromCompoundTail lookup (>= 5 rune
// dictionary NOUN tail after >= 2 rune prefix) so Analyze and Inflect/InflectPhrase
// always agree on gender, animacy and Pltm for prefixed nouns like "сопоручитель",
// "госпредставитель", "кибержурналист", "госчиновники", "госполиклиники", "минитрусики".
func (l *Lemmatizer) lookupTailFlags(lm string) (animFound bool, isAnim bool, isPltm bool, gender uint32) {
	l.walkMorphTails(lm, 2, 5, func(tBits uint32) bool {
		if (tBits & morphPOSMask) != 1 {
			return false
		}
		isPltm = tBits&morphFlagPltm != 0
		gender = (tBits & morphGenderMask) >> morphGenderShift
		if tBits&morphFlagAnim != 0 {
			animFound, isAnim = true, true
		} else if tBits&morphFlagInan != 0 {
			animFound, isAnim = true, false
		}
		return true
	})
	return
}

// splitInterfixCompoundNoun splits Russian compound nouns joined by linking -о-/-е-
// whose right component (>= 4 runes) is a dictionary-attested declinable noun in ps
// (e.g. "флягодержатель" -> "фляго"+"держатель", "скобоудалитель" -> "скобо"+"удалитель",
// "гофролист" -> "гофро"+"лист", "агроволокно" -> "агро"+"волокно", "пулелейка" -> "пуле"+"лейка").
func (l *Lemmatizer) splitInterfixCompoundNoun(low string, ps *paradigmStore) (prefix, tail string, ref paradigmRef, ok bool) {
	if strings.ContainsRune(low, '-') {
		return "", "", paradigmRef{}, false
	}
	runes := []rune(low)
	n := len(runes)
	if n < 8 {
		return "", "", paradigmRef{}, false
	}
	// Never hijack a known non-noun word from the dictionary.
	if bits, has := l.lookupMorphBits(low); has {
		pos := bits & morphPOSMask
		if pos != 0 && pos != 1 && bits&morphFlagHasNoun == 0 {
			return "", "", paradigmRef{}, false
		}
	}
	known := l.IsKnown(low)
	if !known {
		if _, isVerb := inferUnambigVerb(low); isVerb || l.isOOVShortAdjOrPart(low) {
			return "", "", paradigmRef{}, false
		}
	}
	lm := ""
	if known {
		lm = l.Word(low)
		if lm != low {
			if lBits, hasL := l.lookupMorphBits(lm); hasL {
				lPos := lBits & morphPOSMask
				if lPos != 0 && lPos != 1 && lBits&morphFlagHasNoun == 0 {
					return "", "", paradigmRef{}, false
				}
			}
		}
	}

	// Scan from shortest prefix (>= 3 runes + linking о/е) so longest matching right noun wins.
	for i := 3; i <= n-5; i++ {
		if runes[i] != 'о' && runes[i] != 'е' {
			continue
		}
		tailPart := string(runes[i+1:])
		if !l.IsKnown(tailPart) {
			continue
		}
		tailPropn := false
		if tBits, hasT := l.lookupMorphBits(tailPart); hasT {
			tPos := tBits & morphPOSMask
			tailPropn = tBits&morphFlagHasPropn != 0
			// Reject tails whose primary POS is VERB/INFN (e.g. "стать" in "нед"+"о"+"стать")
			// even if they carry a secondary HasNoun homonym bit.
			if tPos == 5 || tPos == 6 || (tPos != 1 && (tBits&morphFlagHasNoun) == 0) {
				continue
			}
		}
		tLm := l.Word(tailPart)
		pref := string(runes[:i+1])
		if known && lm != pref+tLm {
			continue
		}
		tRef, found := ps.getWord(tLm)
		if !found || tRef.flags&pfKindMask != pfKindNoun || tRef.flags&pfFixd != 0 {
			continue
		}
		// Reject OOV past-tense verbs like "отрефакторила" accidentally matching an oblique
		// genitive tail ("рила" -> "рил"), while allowing true compound nouns with a canonical
		// feminine -ла head ("электропила", "бензопила", "биокапсула").
		if looksLikePastFemVerb(low) && (tailPart != tLm || ((tRef.flags&pfGenderMask)>>pfGenderShift) != 2) {
			continue
		}
		// Reject OOV infinitives accidentally matching archaic/short 4-rune -ть tails via -о-/-е-
		// (e.g. "намотать" = "нам"+"о"+"тать", "перемотать" = "перем"+"о"+"тать", "переметать"),
		// while preserving true compound nouns with productive -ть heads ("стеклонить", "электросеть",
		// "фотопечать", "видеопамять", "автокровать").
		if strings.HasSuffix(tailPart, "ть") && len([]rune(tailPart)) <= 4 &&
			tailPart != "нить" && tailPart != "сеть" && tailPart != "путь" {
			continue
		}
		// Reject linking -о- splits onto the 3-rune noun "ван" (e.g. "оптимизир"+"о"+"вана",
		// "синхронизир"+"о"+"вана", "интегрир"+"о"+"вана"), which collide with passive participles.
		if runes[i] == 'о' && tLm == "ван" {
			continue
		}
		// Avoid inheriting Sgtm from abstract action nouns onto countable appliance compounds
		// (e.g. "рисоварка" -> "рисо"+"варка" where "варка" is Sgtm, while "рисоварка" is countable)
		// or from short proper-noun Sgtm tails (e.g. "хамонера" -> "хамо"+"нера").
		if tRef.flags&pfSgtm != 0 && (strings.HasSuffix(tLm, "ка") || (tailPropn && utf8.RuneCountInString(tailPart) <= 5)) {
			continue
		}
		return pref, tailPart, tRef, true
	}
	return "", "", paradigmRef{}, false
}

// productiveNounMeta describes a productively inferred Russian declension paradigm for
// regular OOV nouns absent from OpenCorpora (e.g. шуруповерт, отпариватель, шашлычница,
// материнка, бокорезы, рашгард, плейсмат, формикарий, сухпай).
type productiveNounMeta struct {
	lemma string
	ref   paradigmRef
	forms [12]string // 0..5: sing (nomn..loct), 6..11: plur (nomn..loct)
	isPl  bool       // input surface form was plural
}

// looksLikePastFemVerb reports whether an OOV pure-Cyrillic word matches Russian feminine past-tense
// verb endings (-ала/-ела/-ила/-ыла/-ула/-яла/-шла/-зла/-сла/-рла/-гла/-кла/-бла/-пла/-вла/-тла/-мла),
// e.g. "встала", "подешевела", "подошла", "вывела", "закрыла", "снизила", "повысила", "задеплоила".
// Used to prevent productive OOV noun heuristics from misclassifying past verbs as feminine nominative nouns.
func looksLikePastFemVerb(w string) bool {
	if len([]rune(w)) < 5 || !strings.HasSuffix(w, "ла") {
		return false
	}
	for _, suf := range []string{
		"ала", "ела", "ила", "ыла", "ула", "яла",
		"шла", "зла", "сла", "рла", "гла", "кла", "бла", "пла", "вла", "тла", "мла",
	} {
		if strings.HasSuffix(w, suf) {
			return true
		}
	}
	return false
}

// stemIsDictNonFemnNoun reports whether stem is an attested dictionary masculine or neuter noun,
// indicating that stem+"а" is likely its genitive/accusative singular rather than a feminine nominative noun
// (e.g. "налогоплательщика" -> "налогоплательщик", "фьючерса" -> "фьючерс").
func (l *Lemmatizer) stemIsDictNonFemnNoun(stem string) bool {
	if len([]rune(stem)) < 3 {
		return false
	}
	if bits, ok := l.lookupMorphBits(stem); ok {
		pos := bits & morphPOSMask
		g := (bits & morphGenderMask) >> morphGenderShift
		if (pos == 1 || bits&morphFlagHasNoun != 0) && (g == 1 || g == 3) {
			return true
		}
	}
	if ps := l.getParadigmStore(); ps != nil && ps.words.Len() > 0 {
		if ref, found := ps.getWord(stem); found && (ref.flags&pfKindMask) == pfKindNoun && (ref.flags&pfFixd) == 0 {
			g := (ref.flags & pfGenderMask) >> pfGenderShift
			if g == 1 || g == 3 {
				return true
			}
		}
	}
	return false
}

// looksLikeShortAdjOrPartStem reports whether stem belongs to an attested dictionary adjective
// (ADJF) or full participle (PRTF) without a competing dictionary noun stem (or feminine -а noun
// when checkFemnNoun is true). Prevents OOV short adjectives and short passive participles
// ("активны", "пассивны", "абсолютна", "основаны", "подключены", "ограничены") from being
// misclassified as productive NOUN paradigms and falsely inflected ("112 активнов").
func (l *Lemmatizer) looksLikeShortAdjOrPartStem(stem string, checkFemnNoun bool) bool {
	suf := "а"
	if checkFemnNoun {
		suf = "ы"
	}
	return l.looksLikeShortAdjOrPartStemWithSuffix(stem, suf, checkFemnNoun)
}

func (l *Lemmatizer) looksLikeShortAdjOrPartStemWithSuffix(stem, suf string, checkFemnNoun bool) bool {
	if utf8.RuneCountInString(stem) < 4 {
		return false
	}
	if bits, ok := l.lookupMorphBits(stem); ok {
		pos := bits & morphPOSMask
		if pos == 1 || (bits&morphFlagHasNomnNoun != 0 && pos != 2 && pos != 7) {
			return false
		}
	}
	if checkFemnNoun {
		if bits, ok := l.lookupMorphBits(stem + "а"); ok {
			pos := bits & morphPOSMask
			if pos == 1 || (bits&morphFlagHasNomnNoun != 0 && pos != 2 && pos != 7) {
				return false
			}
		}
	}
	for _, aCand := range [...]string{stem + "ый", stem + "ой", stem + "ий"} {
		if bits, ok := l.lookupMorphBits(aCand); ok {
			pos := bits & morphPOSMask
			if pos == 2 || pos == 7 {
				return true
			}
		}
	}
	// Short passive participle forms with single -н- (основаны <- основанный,
	// подключены <- подключенный, ограничены <- ограниченный).
	if strings.HasSuffix(stem, "ан") || strings.HasSuffix(stem, "ян") || strings.HasSuffix(stem, "ен") {
		if bits, ok := l.lookupMorphBits(stem + "ный"); ok {
			pos := bits & morphPOSMask
			if pos == 2 || pos == 7 {
				return true
			}
		}
	}
	// Productive -ирован- short passive participle stems (from -ировать verbs such as
	// "оптимизирована", "синхронизирована", "кастомизирована") even when the full -ированный
	// participle is absent from morph.tsv.gz. O(1) length check (>= 2 runes before "ирован").
	if strings.HasSuffix(stem, "ирован") {
		prefix := strings.TrimSuffix(stem, "ирован")
		if _, sz := utf8.DecodeLastRuneInString(prefix); sz > 0 && len(prefix) > sz {
			return true
		}
	}
	// Prefixed/compound OOV short adjectives & short participles whose longest known tail (>= 6 runes)
	// is a pure dictionary ADJS/PRTS without NOUN parses (e.g. "сверхактивны" -> "активны",
	// "малоэффективны" -> "эффективны", "переподключены" -> "подключены").
	matchedShort := false
	l.walkMorphTails(stem+suf, 2, 6, func(tBits uint32) bool {
		tPos := tBits & morphPOSMask
		if tPos == 1 || (tBits&morphFlagHasNoun) != 0 {
			return true // stop: noun tail takes precedence
		}
		if tPos == 3 || tPos == 8 {
			matchedShort = true
			return true
		}
		return false
	})
	return matchedShort
}

// hasAttestedFemnPlural reports whether lm is a canonical entry in lemmas/overlay with its
// expected feminine plural/genitive form pl explicitly mapped back to lm (non-recursive).
func (l *Lemmatizer) hasAttestedFemnPlural(lm, pl string) bool {
	if !l.isCanonicalLemma(lm) {
		return false
	}
	got, ok := l.lookupMergedEntry(pl)
	return ok && got == lm
}

// isOOVShortAdjOrPart reports whether an unknown Cyrillic word looks like a short adjective
// or short passive participle (masc -ан/-ян/-ен, femn -а, neut -о, plur -ы). Guards compound
// prefix/interfix splitters so words like "интегрирована" or "оптимизирована" are never split
// across linking -о- into unrelated noun tails (e.g. "интегрир"+"о"+"вана" -> genitive of "ван").
func (l *Lemmatizer) isOOVShortAdjOrPart(low string) bool {
	switch {
	case strings.HasSuffix(low, "а"):
		return l.looksLikeShortAdjOrPartStemWithSuffix(strings.TrimSuffix(low, "а"), "а", false)
	case strings.HasSuffix(low, "ы"):
		return l.looksLikeShortAdjOrPartStemWithSuffix(strings.TrimSuffix(low, "ы"), "ы", true)
	case strings.HasSuffix(low, "о"):
		return l.looksLikeShortAdjOrPartStemWithSuffix(strings.TrimSuffix(low, "о"), "о", false)
	case strings.HasSuffix(low, "ан") || strings.HasSuffix(low, "ян") || strings.HasSuffix(low, "ен"):
		return l.looksLikeShortAdjOrPartStemWithSuffix(low, "", false)
	default:
		return false
	}
}

// inferProductiveNoun returns a deterministic 12-slot Russian noun paradigm for high-confidence
// regular OOV nouns absent from paradigms.tsv.gz. Strictly guards against abbreviations,
// non-nouns, OOV verbs, short participles, adjectives, and indeclinable loanwords.
// Strictly non-recursive (safe against arbitrary user overrides).
func (l *Lemmatizer) inferProductiveNoun(orig, low string) (productiveNounMeta, bool) {
	if low == "" || strings.ContainsRune(low, '-') || isShortUpperAcronym(orig) {
		return productiveNounMeta{}, false
	}
	if !isPureCyrillicWord(low) {
		return productiveNounMeta{}, false
	}
	// Never inflect indeclinable analytical prefix-words ("смарт", "флеш", "лайт", "мини", "дрип", "эко").
	if _, isMod := invariableAnalyticalModifiers[low]; isMod {
		return productiveNounMeta{}, false
	}

	hasDictNoun := false
	hasDictAnim := false
	// Never hijack a dictionary-attested non-noun or Fixd entry.
	if bits, has := l.lookupMorphBits(low); has {
		if bits&morphFlagFixd != 0 {
			return productiveNounMeta{}, false
		}
		pos := bits & morphPOSMask
		if pos == 1 || (bits&morphFlagHasNomnNoun != 0 && pos != 15 && pos != 16 && pos != 17) {
			hasDictNoun = true
			if bits&morphFlagAnim != 0 {
				hasDictAnim = true
			}
		} else if pos != 0 {
			return productiveNounMeta{}, false
		}
	}
	lm := l.Word(low)
	if lm != low {
		if lBits, hasL := l.lookupMorphBits(lm); hasL {
			if lBits&morphFlagFixd != 0 {
				return productiveNounMeta{}, false
			}
			lPos := lBits & morphPOSMask
			if lPos == 1 || lBits&morphFlagHasNoun != 0 {
				hasDictNoun = true
				if lBits&morphFlagAnim != 0 {
					hasDictAnim = true
				}
			} else if lPos != 0 {
				return productiveNounMeta{}, false
			}
		}
	}

	if !hasDictNoun {
		if _, isVerb := inferUnambigVerb(low); isVerb {
			return productiveNounMeta{}, false
		}
	}
	runes := []rune(lm)
	n := len(runes)
	if n < 4 {
		return productiveNounMeta{}, false
	}
	// Require at least one vowel and one consonant (blocks acronyms like грпш, дстп, квкг, тнвд).
	hasVowel, hasCons := false, false
	for _, r := range runes {
		if isRusVowel(r) {
			hasVowel = true
		} else if isRusConsonant(r) {
			hasCons = true
		}
	}
	if !hasVowel || !hasCons {
		return productiveNounMeta{}, false
	}
	// Block 4-letter acronym patterns ending in 3 consecutive consonants (e.g. "авдт").
	if n == 4 && isRusConsonant(runes[1]) && isRusConsonant(runes[2]) && isRusConsonant(runes[3]) {
		return productiveNounMeta{}, false
	}
	// Block obvious verb/participle/adjective suffixes.
	for _, badSuf := range []string{
		"ться", "тись", "чься", "лась", "лось", "лись",
		"ать", "ять", "ить", "еть", "оть", "уть", "ыть", "ти", "чь",
		"ый", "ой", "ая", "яя", "ое", "ее", "ые",
	} {
		if strings.HasSuffix(lm, badSuf) {
			return productiveNounMeta{}, false
		}
	}
	// Block -ие except productive neuter noun suffixes (-ние/-тие/-чие/-лие/-рие/-вие/-бие).
	if strings.HasSuffix(lm, "ие") &&
		!strings.HasSuffix(lm, "ние") && !strings.HasSuffix(lm, "тие") &&
		!strings.HasSuffix(lm, "чие") && !strings.HasSuffix(lm, "лие") &&
		!strings.HasSuffix(lm, "рие") && !strings.HasSuffix(lm, "вие") &&
		!strings.HasSuffix(lm, "бие") {
		return productiveNounMeta{}, false
	}
	// Block -ий unless it is a productive -арий/-орий/-ерий/-урий noun (формикарий).
	if strings.HasSuffix(lm, "ий") &&
		!strings.HasSuffix(lm, "арий") && !strings.HasSuffix(lm, "орий") &&
		!strings.HasSuffix(lm, "ерий") && !strings.HasSuffix(lm, "урий") {
		return productiveNounMeta{}, false
	}

	inputIsPl := false
	if low != lm && (strings.HasSuffix(low, "ы") || strings.HasSuffix(low, "и") ||
		strings.HasSuffix(low, "ов") || strings.HasSuffix(low, "ев") || strings.HasSuffix(low, "ей") ||
		strings.HasSuffix(low, "ам") || strings.HasSuffix(low, "ям") ||
		strings.HasSuffix(low, "ами") || strings.HasSuffix(low, "ями") ||
		strings.HasSuffix(low, "ах") || strings.HasSuffix(low, "ях")) {
		inputIsPl = true
	}

	// Resolve animacy, Pltm & gender once across all productive classes consistently with Analyze/morph_infer.go.
	tailAnimSet, tailAnim, tailPltm, tailGender := false, false, false, uint32(0)
	if !hasDictNoun {
		tailAnimSet, tailAnim, tailPltm, tailGender = l.lookupTailFlags(lm)
	}
	baseAnim := hasDictAnim || (!hasDictNoun && tailAnimSet && tailAnim)

	// Class 1: -тель (masc, soft 2nd declension: отпариватель/inan vs сопоручитель, госпредставитель/anim).
	if n >= 6 && strings.HasSuffix(lm, "тель") {
		stem := strings.TrimSuffix(lm, "ь")
		animFlag := pfInan
		accsSg := lm
		accsPl := stem + "и"
		if baseAnim {
			animFlag = pfAnim
			accsSg = stem + "я"
			accsPl = stem + "ей"
		}
		return productiveNounMeta{
			lemma: lm,
			ref:   paradigmRef{flags: pfKindNoun | (1 << pfGenderShift) | animFlag},
			forms: [12]string{
				lm, stem + "я", stem + "ю", accsSg, stem + "ем", stem + "е",
				stem + "и", stem + "ей", stem + "ям", accsPl, stem + "ями", stem + "ях",
			},
			isPl: inputIsPl,
		}, true
	}

	// Class 2: -ость / -есть (femn, 3rd declension: износостойкость, гастроемкость).
	if n >= 6 && (strings.HasSuffix(lm, "ость") || strings.HasSuffix(lm, "есть")) {
		stem := strings.TrimSuffix(lm, "ь")
		return productiveNounMeta{
			lemma: lm,
			ref:   paradigmRef{flags: pfKindNoun | (2 << pfGenderShift) | pfInan},
			forms: [12]string{
				lm, stem + "и", stem + "и", lm, lm + "ю", stem + "и",
				stem + "и", stem + "ей", stem + "ям", stem + "и", stem + "ями", stem + "ях",
			},
			isPl: inputIsPl,
		}, true
	}

	// Class 3: -арий / -орий / -ерий / -урий (masc: формикарий, солярий).
	if n >= 6 && (strings.HasSuffix(lm, "арий") || strings.HasSuffix(lm, "орий") ||
		strings.HasSuffix(lm, "ерий") || strings.HasSuffix(lm, "урий")) {
		stem := strings.TrimSuffix(lm, "й")
		animFlag := pfInan
		accsSg := lm
		accsPl := stem + "и"
		if baseAnim {
			animFlag = pfAnim
			accsSg = stem + "я"
			accsPl = stem + "ев"
		}
		return productiveNounMeta{
			lemma: lm,
			ref:   paradigmRef{flags: pfKindNoun | (1 << pfGenderShift) | animFlag},
			forms: [12]string{
				lm, stem + "я", stem + "ю", accsSg, stem + "ем", stem + "и",
				stem + "и", stem + "ев", stem + "ям", accsPl, stem + "ями", stem + "ях",
			},
			isPl: inputIsPl,
		}, true
	}

	// Class 4: -ия (femn: макадамия, ароматерапия; 5-rune lemmas allowed only with attested -и -> -ия pair).
	// Exclude productive neuter verbal-noun oblique/plural -ивания/-ывания/-ования/-евания
	// (e.g. слёживания, переохлаждения-style -вания forms belong to -вание, not femn -ия).
	if strings.HasSuffix(lm, "ия") &&
		!strings.HasSuffix(lm, "ивания") && !strings.HasSuffix(lm, "ывания") &&
		!strings.HasSuffix(lm, "ования") && !strings.HasSuffix(lm, "евания") {
		stem := strings.TrimSuffix(lm, "я")
		if n >= 6 || (n >= 5 && l.hasAttestedFemnPlural(lm, stem+"и")) {
			return productiveNounMeta{
				lemma: lm,
				ref:   paradigmRef{flags: pfKindNoun | (2 << pfGenderShift) | pfInan},
				forms: [12]string{
					lm, stem + "и", stem + "и", stem + "ю", stem + "ей", stem + "и",
					stem + "и", stem + "й", stem + "ям", stem + "и", stem + "ями", stem + "ях",
				},
				isPl: inputIsPl,
			}, true
		}
	}

	// Class 4b: feminine -ея / -йя (калатея -> калатей, эхинацея -> эхинацей, питахайя -> питахай),
	// activated strictly when the dictionary/overlay attests the plural/genitive -и -> -я pair.
	if n >= 4 && (strings.HasSuffix(lm, "ея") || strings.HasSuffix(lm, "йя")) {
		stem := strings.TrimSuffix(lm, "я")
		isEya := strings.HasSuffix(lm, "ея")
		if l.hasAttestedFemnPlural(lm, stem+"и") &&
			(!isEya || !l.stemIsDictNonFemnNoun(stem+"й")) {
			genPl := stem
			if isEya {
				genPl = stem + "й"
			}
			return productiveNounMeta{
				lemma: lm,
				ref:   paradigmRef{flags: pfKindNoun | (2 << pfGenderShift) | pfInan},
				forms: [12]string{
					lm, stem + "и", stem + "е", stem + "ю", stem + "ей", stem + "е",
					stem + "и", genPl, stem + "ям", stem + "и", stem + "ями", stem + "ях",
				},
				isPl: inputIsPl,
			}, true
		}
	}

	// Class 5: -ие (neut: пятилучие).
	if n >= 6 && strings.HasSuffix(lm, "ие") {
		stem := strings.TrimSuffix(lm, "е")
		return productiveNounMeta{
			lemma: lm,
			ref:   paradigmRef{flags: pfKindNoun | (3 << pfGenderShift) | pfInan},
			forms: [12]string{
				lm, stem + "я", stem + "ю", lm, stem + "ем", stem + "и",
				stem + "я", stem + "й", stem + "ям", stem + "я", stem + "ями", stem + "ях",
			},
			isPl: inputIsPl,
		}, true
	}

	// Class 6: -ница / -ица (femn: шашлычница/inan vs соучредительница/anim).
	if n >= 6 && strings.HasSuffix(lm, "ица") {
		stem := strings.TrimSuffix(lm, "а")
		animFlag := pfInan
		accsPl := stem + "ы"
		if baseAnim || strings.HasSuffix(lm, "тельница") {
			animFlag = pfAnim
			accsPl = stem
		}
		return productiveNounMeta{
			lemma: lm,
			ref:   paradigmRef{flags: pfKindNoun | (2 << pfGenderShift) | animFlag},
			forms: [12]string{
				lm, stem + "ы", stem + "е", stem + "у", stem + "ей", stem + "е",
				stem + "ы", stem, stem + "ам", accsPl, stem + "ами", stem + "ах",
			},
			isPl: inputIsPl,
		}, true
	}

	// Class 7: -ка (femn, 1st declension with fleeting vowel in genitive plural).
	if n >= 5 && strings.HasSuffix(lm, "ка") {
		// Guard against masc/neut genitive -а of attested dictionary nouns and -щика agent genitives ("налогоплательщика").
		if !hasDictNoun && ((n >= 7 && strings.HasSuffix(lm, "щика")) || l.stemIsDictNonFemnNoun(strings.TrimSuffix(lm, "а"))) {
			return productiveNounMeta{}, false
		}
		return buildProductiveFemnKa(lm, inputIsPl, baseAnim)
	}

	// Class 8: regular feminine -а after a true consonant (бандана, пиньята, бахила, макивара, джезва).
	// 4-rune lemmas (амла) and -ла lemmas (вейгела, рокла) are enabled strictly when lemmas/overlay
	// attests the matching plural/genitive (-ы/-и -> -а) pair; pure OOV words keep the stricter guards.
	if n >= 4 && strings.HasSuffix(lm, "а") && isRusConsonant(runes[n-2]) && runes[n-2] != 'й' {
		stemA := strings.TrimSuffix(lm, "а")
		plCand := stemA + "ы"
		if isVelarOrSibilant(runes[n-2]) {
			plCand = stemA + "и"
		}
		attestedFemn := l.hasAttestedFemnPlural(lm, plCand)
		if n >= 5 || attestedFemn {
			if !hasDictNoun && ((!attestedFemn && looksLikePastFemVerb(lm)) || l.stemIsDictNonFemnNoun(stemA) || l.looksLikeShortAdjOrPartStem(stemA, false)) {
				return productiveNounMeta{}, false
			}
			return buildProductiveFemnA(lm, inputIsPl, baseAnim, attestedFemn)
		}
	}

	// Class 9: regular masculine -ай / -ей / -уй (сухпай, пескоструй, чахай).
	if n >= 5 && (strings.HasSuffix(lm, "ай") || strings.HasSuffix(lm, "ей") || strings.HasSuffix(lm, "уй")) {
		stem := strings.TrimSuffix(lm, "й")
		animFlag := pfInan
		accsSg := lm
		accsPl := stem + "и"
		if baseAnim {
			animFlag = pfAnim
			accsSg = stem + "я"
			accsPl = stem + "ев"
		}
		return productiveNounMeta{
			lemma: lm,
			ref:   paradigmRef{flags: pfKindNoun | (1 << pfGenderShift) | animFlag},
			forms: [12]string{
				lm, stem + "я", stem + "ю", accsSg, stem + "ем", stem + "е",
				stem + "и", stem + "ев", stem + "ям", accsPl, stem + "ями", stem + "ях",
			},
			isPl: inputIsPl,
		}, true
	}

	// Class 10: regular masculine on a hard/sibilant consonant.
	// Require a positive noun signal (dictionary NOUN tag OR productive masculine noun suffix)
	// so OOV past verbs ("шифранул", "задеплоил"), 3sg verbs ("морозит"), and short participles
	// ("зарефакторен") are never falsely inflected as nouns.
	lastR := runes[n-1]
	if isRusConsonant(lastR) && lastR != 'й' && (hasDictNoun || hasProductiveMascSuffix(lm, n)) {
		nomPl := lm + "ы"
		if isVelarOrSibilant(lastR) {
			nomPl = lm + "и"
		}
		abltSg := lm + "ом"
		if isSibilant(lastR) || lastR == 'ц' {
			abltSg = lm + "ем"
		}
		genPl := lm + "ов"
		if isSibilant(lastR) {
			genPl = lm + "ей"
		} else if lastR == 'ц' {
			genPl = lm + "ев"
		}
		// Productive Russian diminutive/tool -унок/-енок/-онок/-ачек/-очек/-ичек fleeting vowel
		// (грызунок -> грызунков, подступенок -> подступенков, подсачек -> подсачков),
		// avoiding loanwords like бедлок/оверлок.
		if n >= 6 && (strings.HasSuffix(lm, "унок") || strings.HasSuffix(lm, "енок") || strings.HasSuffix(lm, "онок") ||
			strings.HasSuffix(lm, "ачек") || strings.HasSuffix(lm, "очек") || strings.HasSuffix(lm, "ичек")) {
			fstem := string(runes[:n-2]) + "к"
			animFlag := pfInan
			accsSg := lm
			accsPl := fstem + "и"
			if baseAnim {
				animFlag = pfAnim
				accsSg = fstem + "а"
				accsPl = fstem + "ов"
			}
			return productiveNounMeta{
				lemma: lm,
				ref:   paradigmRef{flags: pfKindNoun | (1 << pfGenderShift) | animFlag},
				forms: [12]string{
					lm, fstem + "а", fstem + "у", accsSg, fstem + "ом", fstem + "е",
					fstem + "и", fstem + "ов", fstem + "ам", accsPl, fstem + "ами", fstem + "ах",
				},
				isPl: inputIsPl,
			}, true
		}
		isAnim := hasDictAnim
		if !hasDictNoun {
			if tailAnimSet {
				isAnim = tailAnim
			} else {
				isAnim = isProductiveAnimMasc(lm, n)
			}
		}
		animFlag := pfInan
		accsSg := lm
		accsPl := nomPl
		if isAnim {
			animFlag = pfAnim
			accsSg = lm + "а"
			accsPl = genPl
		}
		return productiveNounMeta{
			lemma: lm,
			ref:   paradigmRef{flags: pfKindNoun | (1 << pfGenderShift) | animFlag},
			forms: [12]string{
				lm, lm + "а", lm + "у", accsSg, abltSg, lm + "е",
				nomPl, genPl, lm + "ам", accsPl, lm + "ами", lm + "ах",
			},
			isPl: inputIsPl,
		}, true
	}

	// Class 11: Plural / Pltm nouns ending in -ы (бокорезы, круглогубцы, адаптогены, аквашузы,
	// амбушуры, антациды, вейдерсы, наггетсы, ноотропы, пиньяты, хондропротекторы).
	if n >= 5 && strings.HasSuffix(lm, "ы") && isRusConsonant(runes[n-2]) && runes[n-2] != 'й' {
		stem := strings.TrimSuffix(lm, "ы")
		if !hasDictNoun && l.looksLikeShortAdjOrPartStem(stem, true) {
			return productiveNounMeta{}, false
		}
		// If stem+"а" is an attested feminine singular noun (e.g. "пиньята" for "пиньяты"),
		// build feminine plural directly without re-entering inferProductiveNoun/Word().
		if l.isCanonicalLemma(stem+"а") && !l.isCanonicalLemma(stem) {
			return buildProductiveFemnA(stem+"а", true, baseAnim, false)
		}
		genPl := stem + "ов"
		if runes[n-2] == 'ц' {
			genPl = stem + "ев"
		}
		animFlag := pfInan
		accsPl := lm
		if baseAnim {
			animFlag = pfAnim
			accsPl = genPl
		}
		return productiveNounMeta{
			lemma: lm,
			ref:   paradigmRef{flags: pfKindNoun | animFlag | pfPltm},
			forms: [12]string{
				"", "", "", "", "", "",
				lm, genPl, stem + "ам", accsPl, stem + "ами", stem + "ах",
			},
			isPl: true,
		}, true
	}

	// Class 12: Productive plural nouns ending in -ки / -нги / -ши
	// (strict suffix allowlist so indeclinable loanwords like багги, васаби, гриссини, дзюдоги, тахини stay intact).
	if n >= 6 && strings.HasSuffix(lm, "и") {
		stem := strings.TrimSuffix(lm, "и")
		// Masculine plural -ники / -чики / -щики / -ики / -байки / -нги
		// Respect feminine tail gender (e.g. "*поликлиники", "*фабрики") by delegating to femn -ка,
		// build full 12-slot masc sing+plur paradigm when singular is valid (not Pltm),
		// and preserve pfPltm guard for true pluralia tantum tails (e.g. "минитрусики") and -унки.
		for _, mSuf := range []string{"ники", "чики", "щики", "ики", "байки", "нги"} {
			if strings.HasSuffix(lm, mSuf) {
				if tailGender == 2 && strings.HasSuffix(lm, "ки") {
					candSg := stem + "а"
					if mapped, exists := l.lookupMergedEntry(candSg); exists && mapped != candSg && mapped != lm {
						return productiveNounMeta{}, false
					}
					return buildProductiveFemnKa(candSg, true, baseAnim)
				}
				animFlag := pfInan
				accsPl := lm
				if baseAnim {
					animFlag = pfAnim
					accsPl = stem + "ов"
				}
				if tailPltm {
					return productiveNounMeta{
						lemma: lm,
						ref:   paradigmRef{flags: pfKindNoun | animFlag | pfPltm},
						forms: [12]string{
							"", "", "", "", "", "",
							lm, stem + "ов", stem + "ам", accsPl, stem + "ами", stem + "ах",
						},
						isPl: true,
					}, true
				}
				if mapped, exists := l.lookupMergedEntry(stem); exists && mapped != stem && mapped != lm {
					return productiveNounMeta{}, false
				}
				accsSg := stem
				if baseAnim {
					accsSg = stem + "а"
				}
				return productiveNounMeta{
					lemma: stem,
					ref:   paradigmRef{flags: pfKindNoun | (1 << pfGenderShift) | animFlag},
					forms: [12]string{
						stem, stem + "а", stem + "у", accsSg, stem + "ом", stem + "е",
						lm, stem + "ов", stem + "ам", accsPl, stem + "ами", stem + "ах",
					},
					isPl: true,
				}, true
			}
		}
		// Fleeting-vowel / Pltm plural -унки (e.g. автоходунки / миниползунки)
		if strings.HasSuffix(lm, "унки") {
			animFlag := pfInan
			accsPl := lm
			if baseAnim {
				animFlag = pfAnim
				accsPl = stem + "ов"
			}
			return productiveNounMeta{
				lemma: lm,
				ref:   paradigmRef{flags: pfKindNoun | animFlag | pfPltm},
				forms: [12]string{
					"", "", "", "", "", "",
					lm, stem + "ов", stem + "ам", accsPl, stem + "ами", stem + "ах",
				},
				isPl: true,
			}, true
		}
		// Feminine plural -ерки / -овки / -алки / -олки / -улки / -илки / -елки / -тки / -чки / -шки
		// (боксерки, борцовки, москитки, настолки, обручалки, пайетки, шпикачки).
		// Non-recursive: rejects if stem+"а" is explicitly mapped to a different dictionary lemma.
		for _, fSuf := range []string{"ерки", "овки", "алки", "олки", "улки", "илки", "елки", "тки", "чки", "шки"} {
			if strings.HasSuffix(lm, fSuf) {
				candSg := stem + "а"
				if mapped, exists := l.lookupMergedEntry(candSg); exists && mapped != candSg && mapped != lm {
					return productiveNounMeta{}, false
				}
				return buildProductiveFemnKa(candSg, true, baseAnim)
			}
		}
		// Sibilant plural -браши / -квиши (микробраши, сквиши -> -ей)
		if strings.HasSuffix(lm, "браши") || strings.HasSuffix(lm, "квиши") {
			return productiveNounMeta{
				lemma: lm,
				ref:   paradigmRef{flags: pfKindNoun | pfInan | pfPltm},
				forms: [12]string{
					"", "", "", "", "", "",
					lm, stem + "ей", stem + "ам", lm, stem + "ами", stem + "ах",
				},
				isPl: true,
			}, true
		}
	}

	return productiveNounMeta{}, false
}

func applyProductiveNounSlot(pm productiveNounMeta, caseIdx int, numWant string) (string, bool) {
	effNum := numWant
	if pm.ref.flags&pfPltm != 0 {
		effNum = "plur"
	} else if effNum == "" {
		if pm.isPl {
			effNum = "plur"
		} else {
			effNum = "sing"
		}
	}
	slot := caseIdx
	if effNum == "plur" {
		slot = 6 + caseIdx
	}
	if slot < 0 || slot >= len(pm.forms) || pm.forms[slot] == "" {
		return "", false
	}
	return pm.forms[slot], true
}
