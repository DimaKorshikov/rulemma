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
	"пил":    {prepMask: caseBitGent, modKind: prepModPlurGen, lemma: "пила"},
	"жил":    {prepMask: caseBitGent, modKind: prepModPlurGen, lemma: "жила"},
	"седел":  {prepMask: caseBitGent, modKind: prepModPlurGen, lemma: "седло"},
	"сопел":  {prepMask: caseBitGent, modKind: prepModPlurGen, lemma: "сопло"},
	"весел":  {prepMask: caseBitGent, modKind: prepModPlurGen, lemma: "весло"},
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

// steelMaterialAdj lists metallurgical/grade adjectives that unambiguously identify "стали"
// after "из" as the metal noun "сталь" even when followed by an infinitive ("из нержавеющей стали делать ножи").
var steelMaterialAdj = map[string]struct{}{
	"нержавеющей": {}, "легированной": {}, "углеродистой": {}, "высокоуглеродистой": {},
	"высоколегированной": {}, "инструментальной": {}, "дамасской": {}, "хирургической": {},
	"медицинской": {}, "пищевой": {}, "оцинкованной": {}, "листовой": {}, "тонколистовой": {},
	"толстолистовой": {}, "рулонной": {}, "прокатной": {}, "кованой": {}, "каленой": {},
	"закаленной": {}, "пружинной": {}, "рессорной": {}, "быстрорежущей": {},
	"конструкционной": {}, "жаропрочной": {}, "жаростойкой": {}, "термостойкой": {},
	"кислотостойкой": {}, "коррозионностойкой": {}, "износостойкой": {}, "хромистой": {},
	"высокопрочной": {}, "ударопрочной": {}, "хромованадиевой": {}, "хромомолибденовой": {},
	"холоднокатаной": {}, "горячекатаной": {}, "вороненой": {}, "полированной": {},
	"матовой": {}, "шлифованной": {}, "травленой": {}, "черной": {},
	"аустенитной": {}, "ферритной": {}, "мартенситной": {}, "титановой": {},
	"прочной": {}, "толстой": {}, "тонкой": {}, "мягкой": {}, "твердой": {},
	"японской": {}, "немецкой": {}, "шведской": {}, "швейцарской": {},
	"российской": {}, "китайской": {}, "качественной": {}, "высококачественной": {},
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

func (l *Lemmatizer) disambiguatePrepToken(raw string, idx int, prevAt func(int) (string, bool), nextTok string, nextIsLast bool) (string, bool) {
	if idx <= 0 || l == nil {
		return "", false
	}
	wn := normYo(strings.ToLower(strings.Trim(raw, "-")))
	rule, ok := prepHomonymRules[wn]
	if !ok {
		return "", false
	}
	// Respect explicit user / Pro-dictionary overrides on this exact token.
	if l.overlay != nil {
		if _, hasOv := l.overlay[wn]; hasOv {
			return "", false
		}
	}
	if l.overrides != nil {
		if _, hasOv := l.overrides[wn]; hasOv {
			return "", false
		}
	}

	maxBridge := 2
	if rule.modKind == prepModNone {
		maxBridge = 0
	}
	lastMod := ""
	for back := 1; back <= maxBridge+1 && idx-back >= 0; back++ {
		prevTok, okTok := prevAt(idx - back)
		if !okTok || prevTok == "" {
			return "", false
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
					_, isSteelMat := steelMaterialAdj[lastMod]
					if !(wn == "стали" && pLow == "из" && isSteelMat) {
						return "", false
					}
				}
				return rule.lemma, true
			}
			return "", false
		}
		if back <= maxBridge && l.isAgreeingPrepModifier(prevTok, rule.modKind) {
			if back == 1 {
				lastMod = pLow
			}
			continue
		}
		return "", false
	}
	return "", false
}

func (l *Lemmatizer) wordInStrings(toks []string, idx int) string {
	nextTok := ""
	nextIsLast := false
	if idx+1 < len(toks) {
		nextTok = toks[idx+1]
		nextIsLast = idx+2 == len(toks)
	}
	if lm, ok := l.disambiguatePrepToken(toks[idx], idx, func(j int) (string, bool) {
		return toks[j], true
	}, nextTok, nextIsLast); ok {
		return lm
	}
	return l.Word(toks[idx])
}

func (l *Lemmatizer) wordInTechTokens(toks []TechToken, idx int) string {
	nextTok := ""
	nextIsLast := false
	if idx+1 < len(toks) && !toks[idx+1].IsTech {
		nextTok = toks[idx+1].Text
		nextIsLast = idx+2 == len(toks)
	}
	if lm, ok := l.disambiguatePrepToken(toks[idx].Text, idx, func(j int) (string, bool) {
		if toks[j].IsTech {
			return "", false
		}
		return toks[j].Text, true
	}, nextTok, nextIsLast); ok {
		return lm
	}
	return l.Word(toks[idx].Text)
}
