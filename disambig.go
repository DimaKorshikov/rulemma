package rulemma

import (
	"strings"
	"unicode/utf8"
)

type prepModKind uint8

const (
	prepModNone    prepModKind = iota // preposition immediately precedes the token ("в другом", "в сыром")
	prepModFemnObl                    // 0..2 feminine oblique adjectives (-ой/-ей) ("из нержавеющей стали")
	prepModPlurGen                    // 0..2 plural genitive adjectives (-ых/-их) ("для торцевых пил", "из медных жил")
	prepModMascGen                    // 0..2 masc/neut genitive adjectives (-ого/-его) ("для чистого запила")
	prepModMascDat                    // 0..2 masc/neut dative adjectives (-ому/-ему) ("к плиточному клею")
)

type prepHomonymRule struct {
	prepMask        uint8       // 6-bit case mask of governing prepositions that force the alternative lemma
	modKind         prepModKind // allowed intervening agreeing adjective endings (0..2 tokens)
	lemma           string      // disambiguated lemma (ё -> е)
	takesInfinitive bool        // true only for Russian phase verbs ("стали", "начал") that open a predicate + imperfective infinitive
	allowGenPlurGov bool        // true for inanimate genitive-plural nouns disambiguated after container/quantifier nouns ("комплект сопел")
}

// prepHomonymRules lists high-confidence Russian phrase-level homonyms whose dictionary primary lemma
// is grammatically incompatible with a governing preposition (e.g. verb "стать" in "из нержавеющей стали" -> "сталь",
// verb "пить" in "для торцевых пил" -> "пила", noun ablt "друг" in "в другом регионе" -> "другой").
// Does not trigger lazy morph/alt_lemmas loading and has O(1) fast-path miss.
var prepHomonymRules = map[string]prepHomonymRule{
	// Feminine singular oblique NOUN vs VERB / ADJS / nominative-only NOUN
	"стали":    {prepMask: caseBitGent | caseBitDatv | caseBitLoct, modKind: prepModFemnObl, lemma: "сталь", takesInfinitive: true},
	"ели":      {prepMask: caseBitGent | caseBitDatv | caseBitLoct, modKind: prepModFemnObl, lemma: "ель"},
	"извести":  {prepMask: caseBitGent | caseBitDatv | caseBitLoct, modKind: prepModFemnObl, lemma: "известь"},
	"поросли":  {prepMask: caseBitGent | caseBitDatv | caseBitLoct, modKind: prepModFemnObl, lemma: "поросль"},
	"дали":     {prepMask: caseBitGent | caseBitDatv | caseBitLoct, modKind: prepModFemnObl, lemma: "даль"},
	"гибки":    {prepMask: caseBitGent, modKind: prepModFemnObl, lemma: "гибка"},
	"отрезки":  {prepMask: caseBitGent, modKind: prepModFemnObl, lemma: "отрезка"},
	"проводки": {prepMask: caseBitGent, modKind: prepModFemnObl, lemma: "проводка"},

	// Plural genitive NOUN vs VERB / ADJS
	"пил":    {prepMask: caseBitGent, modKind: prepModPlurGen, lemma: "пила", allowGenPlurGov: true},
	"жил":    {prepMask: caseBitGent, modKind: prepModPlurGen, lemma: "жила", allowGenPlurGov: true},
	"седел":  {prepMask: caseBitGent, modKind: prepModPlurGen, lemma: "седло", allowGenPlurGov: true},
	"сопел":  {prepMask: caseBitGent, modKind: prepModPlurGen, lemma: "сопло", allowGenPlurGov: true},
	"весел":  {prepMask: caseBitGent, modKind: prepModPlurGen, lemma: "весло", allowGenPlurGov: true},
	"сел":    {prepMask: caseBitGent, modKind: prepModPlurGen, lemma: "село"},
	"начал":  {prepMask: caseBitGent, modKind: prepModPlurGen, lemma: "начало", takesInfinitive: true},
	"дам":    {prepMask: caseBitGent, modKind: prepModPlurGen, lemma: "дама"},
	"примет": {prepMask: caseBitGent, modKind: prepModPlurGen, lemma: "примета"},

	// Masculine / neuter singular genitive NOUN vs VERB / GRND
	"шила":      {prepMask: caseBitGent, modKind: prepModMascGen, lemma: "шило"},
	"запила":    {prepMask: caseBitGent, modKind: prepModMascGen, lemma: "запил"},
	"запала":    {prepMask: caseBitGent, modKind: prepModMascGen, lemma: "запал"},
	"забрала":   {prepMask: caseBitGent, modKind: prepModMascGen, lemma: "забрало"},
	"поддувала": {prepMask: caseBitGent, modKind: prepModMascGen, lemma: "поддувало"},
	"плача":     {prepMask: caseBitGent, modKind: prepModMascGen, lemma: "плач"},

	// Masculine singular dative NOUN vs VERB
	"клею": {prepMask: caseBitDatv, modKind: prepModMascDat, lemma: "клей"},
	"льну": {prepMask: caseBitDatv, modKind: prepModMascDat, lemma: "лен"},

	// Locative ADJF vs instrumental-only NOUN ("в другом регионе" -> "другой", while "с другом" -> "друг")
	"другом": {prepMask: caseBitLoct, modKind: prepModNone, lemma: "другой"},
	"сыром":  {prepMask: caseBitLoct, modKind: prepModNone, lemma: "сырой"},
}

// nonAdjOyNouns protects masculine nouns / adverbs ending in -ой whose lemma equals themselves
// from being mistaken for feminine oblique -ой adjectives (e.g. "в строй стали", "в слой стали").
var nonAdjOyNouns = map[string]struct{}{
	"слой": {}, "строй": {}, "покой": {}, "настой": {}, "застой": {}, "отстой": {},
	"прибой": {}, "разбой": {}, "забой": {}, "отбой": {}, "убой": {}, "сбой": {},
	"перебой": {}, "герой": {}, "ковбой": {}, "конвой": {}, "изгой": {}, "домой": {},
	"бой": {}, "рой": {}, "гной": {}, "зной": {}, "крой": {}, "простой": {},
}

// determinerStopMod lists pronominal adjectives/determiners and common substantivized
// place/people adjectives that routinely complete a prepositional phrase on their own
// ("для всех начал действовать", "для взрослых начал работу клуб", "с одной стали брать",
// "из операционной стали вывозить больных", "в детской стали печь пироги")
// and therefore must not bridge a preposition onto a following verb homonym.
var determinerStopMod = map[string]struct{}{
	// Pronominal determiners & ordinals
	"такой": {}, "таких": {}, "такого": {}, "такому": {},
	"какой": {}, "каких": {}, "какого": {}, "какому": {},
	"любой": {}, "любых": {}, "любого": {}, "любому": {},
	"другой": {}, "других": {}, "другого": {}, "другому": {},
	"каждой": {}, "каждых": {}, "каждого": {}, "каждому": {},
	"самой": {}, "самих": {}, "самого": {}, "самому": {},
	"многих": {}, "многого": {}, "многому": {},
	"одной": {}, "одних": {}, "одного": {}, "одному": {},
	"некоторых": {}, "некоторой": {}, "некоторого": {}, "некоторому": {},
	"остальных": {}, "прочих": {}, "последних": {},
	"первой": {}, "второй": {}, "третьей": {},
	"первых": {}, "вторых": {}, "третьих": {},
	// Substantivized rooms / places (feminine oblique -ой/-ей)
	"операционной": {}, "ванной": {}, "детской": {}, "столовой": {}, "гостиной": {},
	"прихожей": {}, "приемной": {}, "набережной": {}, "учительской": {}, "котельной": {},
	"бойлерной": {}, "диспетчерской": {}, "парикмахерской": {}, "мастерской": {},
	"прачечной": {}, "булочной": {}, "закусочной": {}, "пельменной": {}, "блинной": {},
	"пивной": {}, "чайной": {}, "кофейной": {}, "шашлычной": {}, "переговорной": {},
	"душевой": {}, "кладовой": {}, "гардеробной": {}, "ординаторской": {}, "лаборантской": {},
	"дежурной": {}, "перевязочной": {}, "процедурной": {}, "смотровой": {}, "родовой": {},
	"реанимационной": {}, "морозильной": {}, "холодильной": {}, "сушильной": {},
	"гладильной": {}, "курительной": {}, "читальной": {}, "бильярдной": {}, "кальянной": {},
	"соседней": {},
	// Substantivized people groups (plural genitive -ых/-их)
	"взрослых": {}, "больных": {}, "пожилых": {}, "военных": {}, "ученых": {},
	"знакомых": {}, "родных": {}, "близких": {}, "приезжих": {}, "прохожих": {},
	"раненых": {}, "слепых": {}, "глухих": {}, "беременных": {}, "начинающих": {},
	"желающих": {}, "нуждающихся": {}, "пострадавших": {}, "потерпевших": {},
	"безработных": {}, "учащихся": {}, "отдыхающих": {}, "окружающих": {}, "присутствующих": {},
}

// genPlurGovForms maps an exact normalized (lowercase, ё->е) left governor surface form to a map
// of eligible genitive-plural homonyms and their optional required immediate left preposition
// ("" = any non-forbidden left token, "для" = immediate "для" required before the governor form).
//
// Using exact surface forms instead of collapsed lemmas preserves grammatical case distinctions
// (e.g. nominative femn "пара пил по дереву" -> "пила", while oblique "без пары жил", "с парой жил",
// "на пару жил", "он пару пил" stay verbs; arbitrary modifier chains like
// "он после каждой такой длительной повторной промывки пил воду" stay verbs because
// ("промывки", "пил") is never enabled).
//
// Documented scope boundary (context-free O(1) engine without syntactic parsing or morphStore):
// technical maintenance forms ("промывки", "чистки", "прочистки", "продувки", "замены", "калибровки")
// before "сопел" intentionally prefer the noun reading "сопло" ("после промывки сопел двигатель заработал").
var genPlurGovForms = map[string]map[string]string{
	"сопел": {
		"комплект": "", "комплекта": "", "комплектом": "", "комплекте": "", "комплекты": "", "комплектов": "",
		"набор": "", "набора": "", "набором": "", "наборе": "",
		"чистка": "", "чистки": "", "прочистка": "", "прочистки": "",
		"промывка": "", "промывки": "", "продувка": "", "продувки": "",
		"замена": "", "замены": "", "калибровка": "", "калибровки": "",
		"диаметр": "", "диаметра": "", "диаметром": "", "диаметру": "",
		"размер": "", "количество": "", "число": "", "пара": "",
	},
	"пил": {
		"пара": "", "комплект": "", "набор": "", "заточка": "",
		"заточки": "для",
	},
	"жил": {
		"пара": "", "количество": "", "число": "", "сечение": "", "диаметр": "",
	},
	"седел": {
		"замена": "", "комплект": "", "набор": "",
		"замены": "для",
	},
	"весел": {
		"пара": "", "пару": "", "комплект": "", "набор": "",
	},
}

// bareSteelMaterialAdj lists metallurgical/grade feminine oblique adjectives that identify
// a following "стали" as the noun "сталь" even without a governing preposition
// ("нержавеющей стали", "лист оцинкованной стали", "прокат черной стали"),
// provided "стали" is not followed by an imperfective phase-verb complement infinitive.
// Broad general adjectives ("российской", "китайской", "качественной", "мягкой", etc.)
// are intentionally kept only in steelMaterialAdj (after "из").
var bareSteelMaterialAdj = map[string]struct{}{
	"нержавеющей": {}, "легированной": {}, "углеродистой": {},
	"низкоуглеродистой": {}, "среднеуглеродистой": {}, "высокоуглеродистой": {},
	"низколегированной": {}, "среднелегированной": {}, "высоколегированной": {},
	"инструментальной": {}, "дамасской": {}, "булатной": {},
	"хирургической": {}, "медицинской": {}, "пищевой": {},
	"оцинкованной": {}, "листовой": {}, "тонколистовой": {}, "толстолистовой": {},
	"рулонной": {}, "прокатной": {}, "кованой": {}, "каленой": {}, "закаленной": {},
	"пружинной": {}, "рессорной": {}, "быстрорежущей": {}, "конструкционной": {},
	"электротехнической": {}, "криогенной": {}, "подшипниковой": {}, "штамповой": {},
	"клапанной": {}, "арматурной": {}, "кремнистой": {}, "марганцовистой": {},
	"никелевой": {}, "вольфрамовой": {}, "молибденовой": {}, "кобальтовой": {}, "ванадиевой": {},
	"жаропрочной": {}, "жаростойкой": {}, "термостойкой": {},
	"кислотостойкой": {}, "коррозионностойкой": {}, "износостойкой": {}, "хромистой": {},
	"высокопрочной": {}, "ударопрочной": {}, "хромованадиевой": {}, "хромомолибденовой": {},
	"холоднокатаной": {}, "горячекатаной": {}, "вороненой": {}, "полированной": {},
	"матовой": {}, "шлифованной": {}, "травленой": {}, "черной": {},
	"аустенитной": {}, "ферритной": {}, "мартенситной": {}, "титановой": {},
}

// steelMaterialAdj lists broader adjectives that, together with bareSteelMaterialAdj,
// unambiguously identify "стали" after "из" as the metal noun "сталь" even when followed
// by an infinitive ("из нержавеющей стали делать ножи").
var steelMaterialAdj = map[string]struct{}{
	"прочной": {}, "толстой": {}, "тонкой": {}, "мягкой": {}, "твердой": {},
	"японской": {}, "немецкой": {}, "шведской": {}, "швейцарской": {},
	"российской": {}, "китайской": {}, "качественной": {}, "высококачественной": {},
}

func isSteelMaterialMod(w string) bool {
	if _, ok := bareSteelMaterialAdj[w]; ok {
		return true
	}
	_, ok := steelMaterialAdj[w]
	return ok
}

// nonPhaseInfinitives lists perfective & commercial search-query tail infinitives that are
// grammatically incompatible with Russian phase verbs "стали"/"начал" (which require an
// imperfective complement: "стали покупать" is valid, while "печь из жаростойкой стали купить"
// has a trailing commercial verb "купить", never a phase-verb predicate).
var nonPhaseInfinitives = map[string]struct{}{
	"купить": {}, "заказать": {}, "выбрать": {}, "подобрать": {}, "скачать": {},
	"найти": {}, "узнать": {}, "посмотреть": {}, "сравнить": {}, "проверить": {},
	"сделать": {}, "получить": {}, "взять": {}, "дать": {}, "установить": {},
	"подключить": {}, "заменить": {}, "поменять": {}, "починить": {}, "отремонтировать": {},
	"продать": {}, "собрать": {}, "сварить": {}, "вырезать": {}, "отрезать": {},
	"просверлить": {}, "покрасить": {}, "покрыть": {}, "изготовить": {}, "приобрести": {},
	"оформить": {}, "рассчитать": {}, "посчитать": {}, "вычислить": {}, "определить": {},
	"увидеть": {}, "понять": {}, "прочитать": {}, "открыть": {}, "закрыть": {},
	"включить": {}, "выключить": {}, "настроить": {}, "подготовить": {}, "подарить": {},
}

// nonVerbInfinitiveNouns blocks nouns/adverbs ending in -ть/-ти/-чь from being mistaken for infinitives.
// Note: "печь", "течь", "сечь" are intentionally NOT excluded because after verb homonyms
// ("стали печь пироги", "начал течь кран") they function as infinitives.
var nonVerbInfinitiveNouns = map[string]struct{}{
	"кровать": {}, "печать": {}, "память": {}, "мать": {}, "путь": {},
	"нить": {}, "сеть": {}, "плеть": {}, "клеть": {}, "мякоть": {},
	"копоть": {}, "локоть": {}, "ноготь": {}, "коготь": {}, "деготь": {},
	"лапоть": {}, "ломоть": {}, "знать": {}, "рать": {}, "благодать": {},
	"суть": {}, "муть": {}, "жуть": {}, "ртуть": {}, "рукоять": {},
	"есть": {}, "почти": {},
	"речь": {}, "ночь": {}, "дочь": {}, "мелочь": {}, "горечь": {},
	"дичь": {}, "желчь": {}, "сволочь": {}, "немочь": {},
}

func (l *Lemmatizer) isPhaseComplementInfinitive(tok string, isLastTok bool) bool {
	w := normYo(strings.ToLower(strings.Trim(tok, "-")))
	if utf8.RuneCountInString(w) < 4 {
		return false
	}
	if _, notInf := nonVerbInfinitiveNouns[w]; notInf {
		return false
	}
	if _, nonPhase := nonPhaseInfinitives[w]; nonPhase {
		return false
	}
	if isLastTok && w == "смотреть" {
		return false
	}
	if strings.HasSuffix(w, "ться") || strings.HasSuffix(w, "тись") || strings.HasSuffix(w, "чься") {
		return l.Word(w) == w
	}
	if strings.HasSuffix(w, "ать") || strings.HasSuffix(w, "ять") ||
		strings.HasSuffix(w, "еть") || strings.HasSuffix(w, "ить") ||
		strings.HasSuffix(w, "оть") || strings.HasSuffix(w, "уть") ||
		strings.HasSuffix(w, "ыть") ||
		strings.HasSuffix(w, "сти") || strings.HasSuffix(w, "зти") ||
		strings.HasSuffix(w, "йти") || strings.HasSuffix(w, "дти") ||
		strings.HasSuffix(w, "чь") {
		return l.Word(w) == w
	}
	return false
}

func (l *Lemmatizer) isAgreeingPrepModifier(tok string, kind prepModKind) bool {
	if kind == prepModNone || tok == "" {
		return false
	}
	w := normYo(strings.ToLower(tok))
	if _, stop := determinerStopMod[w]; stop {
		return false
	}
	switch kind {
	case prepModFemnObl:
		if utf8.RuneCountInString(w) < 4 || (!strings.HasSuffix(w, "ой") && !strings.HasSuffix(w, "ей")) {
			return false
		}
		if _, bad := nonAdjOyNouns[w]; bad {
			return false
		}
	case prepModPlurGen:
		if utf8.RuneCountInString(w) < 4 || (!strings.HasSuffix(w, "ых") && !strings.HasSuffix(w, "их")) {
			return false
		}
	case prepModMascGen:
		if utf8.RuneCountInString(w) < 5 || (!strings.HasSuffix(w, "ого") && !strings.HasSuffix(w, "его")) {
			return false
		}
	case prepModMascDat:
		if utf8.RuneCountInString(w) < 5 || (!strings.HasSuffix(w, "ому") && !strings.HasSuffix(w, "ему")) {
			return false
		}
	default:
		return false
	}
	// Verify via already-loaded l.lemmas (without triggering lazy tables) that token is an adjective/participle,
	// blocking nouns like "детей"->"ребенок", "друзей"->"друг", "женой"->"жена", "музей"->"музей".
	lm := l.Word(w)
	return strings.HasSuffix(lm, "ый") || strings.HasSuffix(lm, "ий") || strings.HasSuffix(lm, "ой")
}

var (
	// Strictly predicates that grammatically govern perfective infinitive "повести"
	// (excludes phase verbs "начать"/"стать" and analytical future "будет" which require imperfective "вести",
	// and avoids false positives on noun phrases like "начало повести").
	modalPovestiPrev = map[string]struct{}{
		"мог": {}, "могу": {}, "можешь": {}, "может": {}, "можем": {}, "можете": {}, "могут": {},
		"могло": {}, "могла": {}, "могли": {},
		"должен": {}, "должна": {}, "должно": {}, "должны": {},
		"способен": {}, "способна": {}, "способно": {}, "способны": {},
		"нужно": {}, "надо": {}, "можно": {}, "нельзя": {}, "пора": {},
		"хочет": {}, "хотят": {}, "хотел": {}, "хотела": {}, "хотели": {},
		"решил": {}, "решила": {}, "решили": {},
		"попробовал": {}, "попробовала": {}, "попробовали": {},
		"готов": {}, "готова": {}, "готово": {}, "готовы": {},
	}
	modalPovestiParticles = map[string]struct{}{
		"ли": {}, "же": {}, "бы": {}, "не": {}, "уже": {}, "даже": {}, "еще": {}, "ведь": {},
	}
	tomYamNextForms = map[string]struct{}{
		"ям": {}, "яма": {}, "яму": {}, "ямом": {}, "яме": {}, "ямы": {}, "ямов": {},
	}
	tomYamHyphenForms = map[string]struct{}{
		"ям": {}, "яма": {}, "яму": {}, "ямом": {}, "яме": {},
		"ямы": {}, "ямов": {}, "ямам": {}, "ямами": {}, "ямах": {},
	}
	vinNextForms = map[string]struct{}{
		"код": {}, "кода": {}, "коду": {}, "кодом": {}, "коде": {},
		"коды": {}, "кодов": {}, "кодам": {}, "кодами": {}, "кодах": {},
		"номер": {}, "номера": {}, "номеру": {}, "номером": {}, "номере": {},
		"номеров": {}, "номерам": {}, "номерами": {}, "номерах": {},
	}
)

func (l *Lemmatizer) hasExplicitOverride(wn string) bool {
	if l.overlay != nil {
		if _, hasOv := l.overlay[wn]; hasOv {
			return true
		}
	}
	if l.overrides != nil {
		if _, hasOv := l.overrides[wn]; hasOv {
			return true
		}
	}
	return false
}

// isTomYamHyphen reports whether lLow+"-"+rLow matches the culinary compound noun "том-ям"
// in any inflected singular or plural form of the masculine paradigm "ям".
func isTomYamHyphen(lLow, rLow string) bool {
	if lLow != "том" {
		return false
	}
	_, isYam := tomYamHyphenForms[rLow]
	return isYam
}

// hasTomYamRightOverride reports whether the right component of "том-ям*" has an explicit
// override that should disable the culinary compound protection.
// Pure function of the effective override table (so Fingerprint() never collides with differing
// outputs): because built-in overrides.tsv maps standalone "ямы" -> "яма", "ямы" disables
// culinary protection only when its effective override maps away from "яма" (e.g. "ямы" -> "супы")
// or when "ям" itself is explicitly overridden (e.g. "ям" -> "яма").
func (l *Lemmatizer) hasTomYamRightOverride(rLow string) bool {
	if rLow == "ямы" {
		if l.hasExplicitOverride("ям") {
			return true
		}
		if l.hasExplicitOverride("ямы") {
			if lm, ok := l.lookupMergedEntry("ямы"); ok && lm != "яма" {
				return true
			}
		}
		return false
	}
	return l.hasExplicitOverride(rLow)
}

func (l *Lemmatizer) disambiguatePrepToken(raw string, idx int, prevAt func(int) (string, bool), prevOnlySpace bool, nextTok string, nextIsLast, nextOnlySpace bool) (string, bool) {
	if l == nil {
		return "", false
	}
	wn := normYo(strings.ToLower(strings.Trim(raw, "-")))

	// Fixed culinary bigram "том ям" (works even at idx == 0: "том ям рецепт").
	// Requires direct horizontal whitespace (or split hyphen) between the two tokens so punctuation
	// boundaries ("в том, ям много", "в том. Ям много") preserve "тот" and "яма".
	if wn == "том" && nextTok != "" && nextOnlySpace {
		if _, isYam := tomYamNextForms[normYo(strings.ToLower(strings.Trim(nextTok, "-")))]; isYam {
			if !l.hasExplicitOverride(wn) {
				return "том", true
			}
		}
	}
	if wn == "ям" && idx > 0 && prevOnlySpace && !l.hasExplicitOverride(wn) {
		if p1, ok1 := prevAt(idx - 1); ok1 && normYo(strings.ToLower(strings.Trim(p1, "-"))) == "том" {
			return "ям", true
		}
	}

	// Fixed automotive bigram "вин код" / "вин номер" (VIN identifier, not genitive plural of "вино").
	// Requires direct horizontal whitespace between the two tokens so sentence/punctuation boundaries
	// ("каталог вин. Код указан", "каталог вин: код", "каталог вин\nкод") preserve "вино".
	if wn == "вин" && nextTok != "" && nextOnlySpace {
		if _, isVin := vinNextForms[normYo(strings.ToLower(strings.Trim(nextTok, "-")))]; isVin {
			if !l.hasExplicitOverride(wn) {
				return "вин", true
			}
		}
	}

	if idx <= 0 {
		return "", false
	}

	// Modal predicate + optional particle + infinitive "повести"
	// (e.g. "может ли повести блок цилиндров от перегрева" -> "повести", not noun "повесть").
	if wn == "повести" && !l.hasExplicitOverride(wn) {
		if p1, ok1 := prevAt(idx - 1); ok1 && p1 != "" {
			p1Low := normYo(strings.ToLower(p1))
			if _, isMod := modalPovestiPrev[p1Low]; isMod {
				return "повести", true
			}
			if _, isPart := modalPovestiParticles[p1Low]; isPart && idx >= 2 {
				if p2, ok2 := prevAt(idx - 2); ok2 && p2 != "" {
					if _, isMod := modalPovestiPrev[normYo(strings.ToLower(p2))]; isMod {
						return "повести", true
					}
				}
			}
		}
	}

	rule, ok := prepHomonymRules[wn]
	if !ok {
		return "", false
	}
	// Respect explicit user / Pro-dictionary overrides on this exact token.
	if l.hasExplicitOverride(wn) {
		return "", false
	}

	maxBridge := 2
	if rule.modKind == prepModNone {
		maxBridge = 0
	}
	hasSteelMat := false
	hasBareSteelMat := false
	for back := 1; back <= maxBridge+1 && idx-back >= 0; back++ {
		prevTok, okTok := prevAt(idx - back)
		if !okTok || prevTok == "" {
			break
		}
		pLow := normYo(strings.ToLower(prevTok))
		if pMask, isPrep := prepGovernedCases[pLow]; isPrep {
			if pMask&rule.prepMask != 0 {
				// Guard against clause boundaries where a modifier completes the PP
				// and a phase verb ("стали"/"начал") opens a predicate + imperfective infinitive
				// ("из операционной стали вывозить больных", "в детской стали печь пироги"),
				// while preserving explicit material phrases ("из нержавеющей стали делать ножи")
				// and commercial query tails ("печь из жаростойкой стали купить", "чехол для цепных пил купить").
				if rule.takesInfinitive && back > 1 && nextTok != "" && l.isPhaseComplementInfinitive(nextTok, nextIsLast) {
					if !(wn == "стали" && pLow == "из" && hasSteelMat) {
						return "", false
					}
				}
				return rule.lemma, true
			}
			return "", false
		}
		if rule.allowGenPlurGov {
			if forms, hasForms := genPlurGovForms[wn]; hasForms {
				if reqPrep, isGov := forms[pLow]; isGov {
					if reqPrep != "" {
						if idx-back-1 < 0 {
							return "", false
						}
						before, okBefore := prevAt(idx - back - 1)
						if !okBefore || normYo(strings.ToLower(before)) != reqPrep {
							return "", false
						}
					} else if pLow == "пару" && idx-back-1 >= 0 {
						// Protect adverbial "на пару" ("он на пару весел").
						if before, okBefore := prevAt(idx - back - 1); okBefore && normYo(strings.ToLower(before)) == "на" {
							return "", false
						}
					}
					return rule.lemma, true
				}
			}
		}
		if back <= maxBridge && l.isAgreeingPrepModifier(prevTok, rule.modKind) {
			if wn == "стали" {
				if isSteelMaterialMod(pLow) {
					hasSteelMat = true
				}
				if _, isBare := bareSteelMaterialAdj[pLow]; isBare {
					hasBareSteelMat = true
				}
			}
			continue
		}
		break
	}
	if wn == "стали" && hasBareSteelMat {
		if nextTok != "" && l.isPhaseComplementInfinitive(nextTok, nextIsLast) {
			return "", false
		}
		return rule.lemma, true
	}
	return "", false
}

func (l *Lemmatizer) wordInStringsSepSpace(toks []string, afterSep, prevSpace []bool, idx int) string {
	nextTok := ""
	nextIsLast := false
	nextOnlySpace := false
	if idx+1 < len(toks) && (afterSep == nil || !afterSep[idx+1]) {
		nextTok = toks[idx+1]
		nextIsLast = idx+2 == len(toks)
		nextOnlySpace = prevSpace == nil || prevSpace[idx+1]
	}
	prevOnlySpace := idx > 0 && (afterSep == nil || !afterSep[idx]) && (prevSpace == nil || prevSpace[idx])
	if lm, ok := l.disambiguatePrepToken(toks[idx], idx, func(j int) (string, bool) {
		if afterSep != nil && j+1 <= idx && afterSep[j+1] {
			return "", false
		}
		return toks[j], true
	}, prevOnlySpace, nextTok, nextIsLast, nextOnlySpace); ok {
		return lm
	}
	return l.Word(toks[idx])
}

func (l *Lemmatizer) wordInTechTokens(toks []TechToken, idx int) string {
	nextTok := ""
	nextIsLast := false
	nextOnlySpace := false
	if idx+1 < len(toks) && !toks[idx+1].IsTech && !toks[idx+1].afterClauseSep {
		nextTok = toks[idx+1].Text
		nextIsLast = idx+2 == len(toks)
		nextOnlySpace = toks[idx+1].prevGapOnlySpace || toks[idx+1].fromSplitHyphen
	}
	prevOnlySpace := idx > 0 && !toks[idx-1].IsTech && !toks[idx].afterClauseSep && (toks[idx].prevGapOnlySpace || toks[idx].fromSplitHyphen)
	if lm, ok := l.disambiguatePrepToken(toks[idx].Text, idx, func(j int) (string, bool) {
		if toks[j].IsTech {
			return "", false
		}
		if j+1 <= idx && toks[j+1].afterClauseSep {
			return "", false
		}
		return toks[j].Text, true
	}, prevOnlySpace, nextTok, nextIsLast, nextOnlySpace); ok {
		return lm
	}
	return l.Word(toks[idx].Text)
}
