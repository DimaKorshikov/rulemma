package rulemma_test

import (
	"slices"
	"testing"

	"github.com/DimaKorshikov/rulemma"
)

func TestV065AdjNounAuditAndGeneralLexicon(t *testing.T) {
	lem := mustLoadTest(t)

	// 1. Blocked false adj -> noun collisions (including surname/toponym truncations & semantic drift)
	for _, adj := range []string{
		"душевный", "сорочий", "стрелковый", "окский",
		"борисовский", "демидовский", "львовский", "максимовский",
		"обуховский", "третьяковский", "федотовский", "юсуповский",
		"семенной", "разливной",
	} {
		if got, ok := lem.AdjToNoun(adj); ok {
			t.Errorf("AdjToNoun(%q) = (%q, true), want (\"\", false)", adj, got)
		}
	}
	if k1, k2 := lem.SemanticKey("душевный подарок"), lem.SemanticKey("подарок для душа"); k1 == k2 {
		t.Errorf("semantic key collision: %q == %q", k1, k2)
	}
	if k1, k2 := lem.SemanticKey("семенной картофель"), lem.SemanticKey("семена картофеля"); k1 == k2 {
		t.Errorf("семенной картофель must not collide with семена картофеля: %q == %q", k1, k2)
	}
	if k1, k2 := lem.SemanticKey("разливное пиво"), lem.SemanticKey("разлив пива"); k1 == k2 {
		t.Errorf("разливное пиво must not collide with разлив пива: %q == %q", k1, k2)
	}
	// Preserve intentional e-commerce override душа -> душ
	if got := lem.Word("душа"); got != "душ" {
		t.Errorf("Word(душа) = %q, want %q", got, "душ")
	}

	// 2. Fixed distorted noun targets & curated general relational pairs in adj_noun
	for _, tc := range []struct {
		adj  string
		want string
	}{
		{"паровой", "пар"},
		{"денежный", "деньги"},
		{"вагинальный", "вагина"},
		{"гальванический", "гальваника"},
		{"кракелюрный", "кракелюр"},
		{"бойловый", "бойл"},
		{"крестильный", "крестины"},
		{"муромский", "муром"},
		{"паллетный", "паллет"},
		{"аминокислотный", "аминокислота"},
		{"углекислотный", "углекислота"},
		{"галетный", "галета"},
		{"гвоздевой", "гвоздь"},
		{"нитевой", "нить"},
		{"ульевой", "улей"},
		{"манжетный", "манжета"},
		{"каретный", "карета"},
		{"планетный", "планета"},
	} {
		if got, ok := lem.AdjToNoun(tc.adj); !ok || got != tc.want {
			t.Errorf("AdjToNoun(%q) = (%q, %v), want (%q, true)", tc.adj, got, ok, tc.want)
		}
		if got := lem.Word(tc.want); got != tc.want {
			t.Errorf("Word(%q) = %q, want self-canonical target %q", tc.want, got, tc.want)
		}
	}
	if k1, k2 := lem.SemanticKey("паровая швабра"), lem.SemanticKey("швабра пар"); k1 != k2 || k1 != "пар швабра" {
		t.Errorf("expected steam phrasing to fold to 'пар швабра': %q vs %q", k1, k2)
	}
	if k1, k2 := lem.SemanticKey("паровая швабра"), lem.SemanticKey("пара швабр"); k1 == k2 {
		t.Errorf("паровая швабра must not collide with пара швабр: %q == %q", k1, k2)
	}
	if k1, k2 := lem.SemanticKey("паллетный стеллаж"), lem.SemanticKey("стеллаж для паллет"); k1 != k2 {
		t.Errorf("expected паллетный стеллаж == стеллаж для паллет: %q != %q", k1, k2)
	}

	// 3. General-language OpenCorpora homonym/declension fixes (вагина, гальваника, кракелюр, муром)
	for _, tc := range []struct {
		form   string
		lemma  string
		gender string
	}{
		{"вагина", "вагина", "femn"},
		{"вагины", "вагина", "femn"},
		{"вагине", "вагина", "femn"},
		{"вагину", "вагина", "femn"},
		{"вагиной", "вагина", "femn"},
		{"гальваника", "гальваника", "femn"},
		{"гальваники", "гальваника", "femn"},
		{"гальванике", "гальваника", "femn"},
		{"гальванику", "гальваника", "femn"},
		{"гальваникой", "гальваника", "femn"},
		{"кракелюр", "кракелюр", "masc"},
		{"кракелюра", "кракелюр", "masc"},
		{"кракелюром", "кракелюр", "masc"},
		{"кракелюры", "кракелюр", "masc"},
		{"муром", "муром", "masc"},
		{"мурома", "муром", "masc"},
		{"муроме", "муром", "masc"},
	} {
		info := lem.Analyze(tc.form)
		if !info.InVocab || !info.Known || info.POS != "NOUN" || info.Lemma != tc.lemma || info.Gender != tc.gender {
			t.Errorf("Analyze(%q) = %+v, want InVocab/Known NOUN %s/%s", tc.form, info, tc.lemma, tc.gender)
		}
	}
	// Preserve unaffected distinct base words
	if got := lem.Word("вагин"); got != "вагин" {
		t.Errorf("Word(вагин) = %q, want вагин", got)
	}
	if got := lem.Word("гальваник"); got != "гальваник" {
		t.Errorf("Word(гальваник) = %q, want гальваник", got)
	}
	if got := lem.Word("мур"); got != "мур" {
		t.Errorf("Word(мур) = %q, want мур", got)
	}

	// Preserve pure OpenCorpora alternate candidates across ALL forced forms of the 4 lemmas
	for _, tc := range []struct {
		form     string
		priLem   string
		priGen   string
		priCase  string
		altLem   string
		altGen   string
		altCase  string
		wantNomn bool
	}{
		{"муром", "муром", "masc", "nomn", "мур", "masc", "ablt", true},
		{"муром", "муром", "masc", "nomn", "мурома", "femn", "gent", true},
		{"мурома", "муром", "masc", "gent", "мурома", "femn", "nomn", true},
		{"мурому", "муром", "masc", "datv", "мурома", "femn", "accs", false},
		{"муроме", "муром", "masc", "loct", "мурома", "femn", "loct", false},
		{"гальваника", "гальваника", "femn", "nomn", "гальваник", "masc", "gent", true},
		{"гальваники", "гальваника", "femn", "gent", "гальваник", "masc", "nomn", true},
		{"гальванике", "гальваника", "femn", "loct", "гальваник", "masc", "loct", false},
		{"гальванику", "гальваника", "femn", "accs", "гальваник", "masc", "datv", false},
		{"вагина", "вагина", "femn", "nomn", "вагин", "masc", "gent", true},
		{"вагины", "вагина", "femn", "nomn", "вагин", "", "nomn", true},
		{"вагине", "вагина", "femn", "loct", "вагин", "masc", "loct", false},
		{"вагину", "вагина", "femn", "accs", "вагин", "masc", "datv", false},
		{"вагиной", "вагина", "femn", "ablt", "вагин", "femn", "ablt", false},
		{"вагин", "вагин", "masc", "nomn", "вагина", "femn", "gent", true},
		{"кракелюр", "кракелюр", "masc", "nomn", "кракелюра", "femn", "gent", true},
		{"кракелюра", "кракелюр", "masc", "gent", "кракелюра", "femn", "nomn", true},
		{"кракелюру", "кракелюр", "masc", "datv", "кракелюра", "femn", "accs", false},
		{"кракелюре", "кракелюр", "masc", "loct", "кракелюра", "femn", "loct", false},
		{"кракелюры", "кракелюр", "masc", "nomn", "кракелюра", "femn", "nomn", true},
		{"кракелюрам", "кракелюр", "masc", "datv", "кракелюра", "femn", "datv", false},
		{"кракелюрами", "кракелюр", "masc", "ablt", "кракелюра", "femn", "ablt", false},
		{"кракелюрах", "кракелюр", "masc", "loct", "кракелюра", "femn", "loct", false},
	} {
		info := lem.Analyze(tc.form)
		if !info.IsHomonym {
			t.Errorf("Analyze(%q): expected IsHomonym=true, got %+v", tc.form, info)
		}
		if info.HasNomnNoun != tc.wantNomn {
			t.Errorf("Analyze(%q).HasNomnNoun = %v, want %v", tc.form, info.HasNomnNoun, tc.wantNomn)
		}
		if len(info.Candidates) == 0 || info.Candidates[0].Lemma != tc.priLem {
			t.Errorf("Analyze(%q).Candidates[0] = %+v, want primary lemma %q", tc.form, info.Candidates, tc.priLem)
		}
		hasPri := slices.ContainsFunc(info.Candidates, func(c rulemma.Candidate) bool {
			return c.Lemma == tc.priLem && c.POS == "NOUN" && c.Gender == tc.priGen && slices.Contains(c.Cases, tc.priCase)
		})
		hasAlt := slices.ContainsFunc(info.Candidates, func(c rulemma.Candidate) bool {
			return c.Lemma == tc.altLem && c.POS == "NOUN" && c.Gender == tc.altGen && slices.Contains(c.Cases, tc.altCase)
		})
		if !hasPri || !hasAlt {
			t.Errorf("Analyze(%q).Candidates = %+v, want pri=(%s/%s/%s) and alt=(%s/%s/%s)",
				tc.form, info.Candidates, tc.priLem, tc.priGen, tc.priCase, tc.altLem, tc.altGen, tc.altCase)
		}
	}
	if got, ok := lem.InflectWithOptions("гальванику", "nomn", "sing", rulemma.InflectOptions{Lemma: "гальваник", Gender: "masc"}); !ok || got != "гальваник" {
		t.Errorf("InflectWithOptions(гальванику, nomn, sing, lemma=гальваник) = (%q, %v), want (гальваник, true)", got, ok)
	}
	for _, form := range []string{"кракелюрам", "кракелюрами", "кракелюрах"} {
		if got, ok := lem.InflectWithOptions(form, "nomn", "sing", rulemma.InflectOptions{Lemma: "кракелюра", Gender: "femn"}); !ok || got != "кракелюра" {
			t.Errorf("InflectWithOptions(%q, nomn, sing, lemma=кракелюра) = (%q, %v), want (кракелюра, true)", form, got, ok)
		}
	}

	// 4. Modern everyday/technical declinable nouns & adjectives
	for _, tc := range []struct {
		form   string
		lemma  string
		pos    string
		gender string
	}{
		{"видяха", "видяха", "NOUN", "femn"},
		{"видяхи", "видяха", "NOUN", "femn"},
		{"видяху", "видяха", "NOUN", "femn"},
		{"видях", "видяха", "NOUN", "femn"},
		{"лыжероллер", "лыжероллер", "NOUN", "masc"},
		{"лыжероллера", "лыжероллер", "NOUN", "masc"},
		{"лыжероллеры", "лыжероллер", "NOUN", "masc"},
		{"лыжероллеров", "лыжероллер", "NOUN", "masc"},
		{"эспадрилья", "эспадрилья", "NOUN", "femn"},
		{"эспадрильи", "эспадрилья", "NOUN", "femn"},
		{"эспадрилий", "эспадрилья", "NOUN", "femn"},
		{"эспадрильях", "эспадрилья", "NOUN", "femn"},
		{"ошиповка", "ошиповка", "NOUN", "femn"},
		{"ошиповки", "ошиповка", "NOUN", "femn"},
		{"ошиповку", "ошиповка", "NOUN", "femn"},
		{"ошиповкой", "ошиповка", "NOUN", "femn"},
		{"ошиповок", "ошиповка", "NOUN", "femn"},
		{"аудиобар", "аудиобар", "NOUN", "masc"},
		{"аудиобара", "аудиобар", "NOUN", "masc"},
		{"аудиобару", "аудиобар", "NOUN", "masc"},
		{"аудиобаре", "аудиобар", "NOUN", "masc"},
		{"аудиобары", "аудиобар", "NOUN", "masc"},
		{"аэрогрильницы", "аэрогрильница", "NOUN", "femn"},
		{"бумагоуничтожителя", "бумагоуничтожитель", "NOUN", "masc"},
		{"термовентиляторы", "термовентилятор", "NOUN", "masc"},
		{"велосидения", "велосидение", "NOUN", "neut"},
		{"велосиденьем", "велосиденье", "NOUN", "neut"},
		{"антипробуксовочные", "антипробуксовочный", "ADJF", ""},
		{"противобуксовочной", "противобуксовочный", "ADJF", "femn"},
		{"мусоросжигательного", "мусоросжигательный", "ADJF", "masc"},
	} {
		info := lem.Analyze(tc.form)
		if !info.InVocab || !info.Known || info.Lemma != tc.lemma || info.POS != tc.pos {
			t.Errorf("Analyze(%q) = %+v, want InVocab/Known %s/%s", tc.form, info, tc.lemma, tc.pos)
		}
		if tc.gender != "" && info.Gender != tc.gender {
			t.Errorf("Analyze(%q).Gender = %q, want %q", tc.form, info.Gender, tc.gender)
		}
	}
	// No prefix-guesser hallucinated homonyms (аудиобарин / аудиобару) on аудиобар forms
	for _, form := range []string{"аудиобар", "аудиобару", "аудиобаре", "аудиобары"} {
		info := lem.Analyze(form)
		if info.IsHomonym {
			t.Errorf("Analyze(%q): unexpected hallucinated homonym candidates %+v", form, info.Candidates)
		}
	}
	// Full plural inflection & agreement for ошиповка
	if got, ok := lem.Inflect("ошиповка", "nomn", "plur"); !ok || got != "ошиповки" {
		t.Errorf("Inflect(ошиповка, nomn, plur) = (%q, %v), want (ошиповки, true)", got, ok)
	}
	if got := lem.AgreeNumber(5, "ошиповка"); got != "5 ошиповок" {
		t.Errorf("AgreeNumber(5, ошиповка) = %q, want %q", got, "5 ошиповок")
	}
	if got, ok := lem.AgreeAdjective("новый", "видяха"); !ok || got != "новая" {
		t.Errorf("AgreeAdjective(новый, видяха) = (%q, %v), want (новая, true)", got, ok)
	}
	if got, ok := lem.AgreeAdjective("новый", "эспадрилья"); !ok || got != "новая" {
		t.Errorf("AgreeAdjective(новый, эспадрилья) = (%q, %v), want (новая, true)", got, ok)
	}
	if got := lem.AgreeNumber(5, "лыжероллер"); got != "5 лыжероллеров" {
		t.Errorf("AgreeNumber(5, лыжероллер) = %q, want %q", got, "5 лыжероллеров")
	}
	if got := lem.AgreeNumber(5, "видяха"); got != "5 видях" {
		t.Errorf("AgreeNumber(5, видяха) = %q, want %q", got, "5 видях")
	}
	if got := lem.KeyWithOptions("лыжероллеры карбоновые", rulemma.KeyOptions{Semantic: true}); got != "карбон лыжероллер" {
		t.Errorf("KeyWithOptions(лыжероллеры карбоновые) = %q, want %q", got, "карбон лыжероллер")
	}
}
