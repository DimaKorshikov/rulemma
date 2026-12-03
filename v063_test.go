package rulemma_test

import (
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/DimaKorshikov/rulemma"
)

func TestV063VerbMorphologyAndPastFemGuard(t *testing.T) {
	lem := mustLoadTest(t)

	// 1. Dictionary-attested general/news verbs & adverb
	verbCases := []struct {
		word    string
		lemma   string
		wantPOS string
	}{
		{"оспорить", "оспорить", "INFN"},
		{"стоило", "стоить", "VERB"},
		{"унесли", "унести", "VERB"},
		{"встала", "встать", "VERB"},
		{"подешевела", "подешеветь", "VERB"},
		{"подешевел", "подешеветь", "VERB"},
		{"вывела", "вывести", "VERB"},
		{"подошла", "подойти", "VERB"},
		{"закрыла", "закрыть", "VERB"},
		{"снизила", "снизить", "VERB"},
		{"повысила", "повысить", "VERB"},
		{"вложить", "вложить", "INFN"},
		{"добавит", "добавить", "VERB"},
		{"доехать", "доехать", "INFN"},
		{"задерживают", "задерживать", "VERB"},
		{"набирают", "набирать", "VERB"},
		{"основал", "основать", "VERB"},
		{"отозвал", "отозвать", "VERB"},
		{"переделывать", "переделывать", "INFN"},
		{"покупаю", "покупать", "VERB"},
		{"поражают", "поражать", "VERB"},
		{"празднует", "праздновать", "VERB"},
		{"приступил", "приступить", "VERB"},
		{"рвануло", "рвануть", "VERB"},
		{"скакнут", "скакнуть", "VERB"},
		{"снималась", "сниматься", "VERB"},
		{"наперерез", "наперерез", "ADVB"},
	}
	for _, tc := range verbCases {
		info := lem.Analyze(tc.word)
		if !info.InVocab || !info.Known {
			t.Errorf("Analyze(%q): InVocab=%v Known=%v, want true/true (info=%+v)", tc.word, info.InVocab, info.Known, info)
			continue
		}
		if info.Lemma != tc.lemma || info.POS != tc.wantPOS {
			t.Errorf("Analyze(%q) = (lemma=%q, pos=%q), want (%q, %q)", tc.word, info.Lemma, info.POS, tc.lemma, tc.wantPOS)
		}
	}

	// 2. OOV past-tense verbs must NEVER be misclassified as NOUN by productive heuristics or tail inference
	for _, oovVerb := range []string{"задеплоила", "пофиксила", "заскринила", "отрефакторила", "закрылабыла", "задеплоил", "отрефакторил", "переподвел"} {
		info := lem.Analyze(oovVerb)
		if info.POS == "NOUN" {
			t.Errorf("Analyze(%q) falsely inferred POS=NOUN (info=%+v)", oovVerb, info)
		}
		if _, ok := lem.Inflect(oovVerb, "gent", "plur"); ok {
			t.Errorf("Inflect(%q, gent, plur) unexpectedly succeeded", oovVerb)
		}
	}

	// 3. Unambiguous OOV reflexive/infinitive/gerund verb forms get accurate inferred POS
	unambigOOV := []struct {
		word    string
		wantPOS string
	}{
		{"задеплоиться", "INFN"},
		{"откешировать", "INFN"},
		{"пофиксилась", "VERB"},
		{"отрендерилось", "VERB"},
		{"отрефакторились", "VERB"},
		{"отрендерится", "VERB"},
		{"откешируются", "VERB"},
		{"задеплоившись", "GRND"},
	}
	for _, tc := range unambigOOV {
		info := lem.Analyze(tc.word)
		if !info.Known || !info.Inferred || info.POS != tc.wantPOS {
			t.Errorf("Analyze(%q) = (known=%v, inferred=%v, pos=%q), want (true, true, %q)", tc.word, info.Known, info.Inferred, info.POS, tc.wantPOS)
		}
	}

	// 4. Productive OOV nouns & compound nouns (including feminine -ла heads like биокапсула, мини-метла) keep working cleanly
	if got, ok := lem.Inflect("квазидонгл", "gent", "plur"); !ok || got != "квазидонглов" {
		t.Errorf("Inflect(квазидонгл, gent, plur) = (%q, %v), want (квазидонглов, true)", got, ok)
	}
	for _, comp := range []string{"биокапсула", "мини-метла", "господдержкой"} {
		info := lem.Analyze(comp)
		if !info.Known || info.POS != "NOUN" {
			t.Errorf("Analyze(%q) = %+v, want Known NOUN", comp, info)
		}
	}
	if info := lem.Analyze("минитрусики"); !info.Known || info.POS != "NOUN" || !info.Pltm {
		t.Errorf("Analyze(минитрусики) = %+v, want NOUN Pltm", info)
	}
	// 5. Strict verb expansion must not pull multi-lemma or cross-POS homonyms into lemmas.tsv.gz
	for _, ambVerb := range []string{"признают", "выпили", "завернут"} {
		if lem.Analyze(ambVerb).InVocab {
			t.Errorf("Analyze(%q).InVocab = true, want false (multi-lemma/cross-POS verb must not be materialized as unambiguous)", ambVerb)
		}
	}
}

func TestV063ReverseParadigmAndParakhHomonym(t *testing.T) {
	lem := mustLoadTest(t)

	// 1. Dictionary oblique plural forms of пара / пар with both gendered candidates
	for _, tc := range []struct {
		word     string
		wantCase string
	}{
		{"парах", "loct"},
		{"парам", "datv"},
		{"парами", "ablt"},
	} {
		info := lem.Analyze(tc.word)
		if !info.InVocab || !info.Known || info.POS != "NOUN" || !info.IsHomonym {
			t.Fatalf("Analyze(%q) = %+v, want InVocab/Known NOUN homonym", tc.word, info)
		}
		var sawParaFemn, sawParMasc bool
		for _, c := range info.Candidates {
			if c.Lemma == "пара" && c.POS == "NOUN" && c.Gender == "femn" && hasCase(c.Cases, tc.wantCase) {
				sawParaFemn = true
			}
			if c.Lemma == "пар" && c.POS == "NOUN" && c.Gender == "masc" && hasCase(c.Cases, tc.wantCase) {
				sawParMasc = true
			}
		}
		if !sawParaFemn || !sawParMasc {
			t.Errorf("Analyze(%q).Candidates = %+v, want both пара(femn,%s) and пар(masc,%s)", tc.word, info.Candidates, tc.wantCase, tc.wantCase)
		}
	}

	// 1b. Exact OpenCorpora candidate genders from #G (never cross-contaminate across homonymous wordforms)
	for _, tc := range []struct {
		word       string
		wantCands  [][2]string // (lemma, gender)
	}{
		{"аватару", [][2]string{{"аватар", "masc"}, {"аватара", "femn"}}},
		{"августа", [][2]string{{"август", "masc"}, {"августа", "femn"}}},
	} {
		info := lem.Analyze(tc.word)
		for _, wc := range tc.wantCands {
			found := false
			for _, c := range info.Candidates {
				if c.Lemma == wc[0] && c.POS == "NOUN" && c.Gender == wc[1] {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("Analyze(%q).Candidates = %+v, want NOUN candidate (%q, gender=%q)", tc.word, info.Candidates, wc[0], wc[1])
			}
		}
	}

	// 2. Reverse paradigm lookup for OOV inflected forms of dictionary nouns (Analyze + Inflect + AgreeNumber parity)
	revCases := []struct {
		word       string
		wantLemma  string
		wantGender string
		wantCase   string
	}{
		{"газами", "газ", "masc", "ablt"},
		{"мэру", "мэр", "masc", "datv"},
		{"боте", "бот", "masc", "loct"},
		{"золой", "зола", "femn", "ablt"},
		{"напоминаний", "напоминание", "neut", "gent"},
		{"тестировщика", "тестировщик", "masc", "gent"},
		{"налогоплательщика", "налогоплательщик", "masc", "gent"},
	}
	for _, tc := range revCases {
		info := lem.Analyze(tc.word)
		if !info.Known || info.POS != "NOUN" || info.Lemma != tc.wantLemma || info.Gender != tc.wantGender || !hasCase(info.Cases, tc.wantCase) {
			t.Errorf("Analyze(%q) = (known=%v lemma=%q pos=%q gen=%q cases=%v), want (true %q NOUN %q contains %s)",
				tc.word, info.Known, info.Lemma, info.POS, info.Gender, info.Cases, tc.wantLemma, tc.wantGender, tc.wantCase)
		}
	}
	// Unique reverse-paradigm OOV forms also inflect and agree cleanly
	if got, ok := lem.Inflect("мэру", "nomn", "sing"); !ok || got != "мэр" {
		t.Errorf("Inflect(мэру, nomn, sing) = (%q, %v), want (мэр, true)", got, ok)
	}
	if got := lem.AgreeNumber(5, "мэру"); got != "5 мэров" {
		t.Errorf("AgreeNumber(5, мэру) = %q, want %q", got, "5 мэров")
	}
	if got, ok := lem.Inflect("напоминаний", "nomn", "sing"); !ok || got != "напоминание" {
		t.Errorf("Inflect(напоминаний, nomn, sing) = (%q, %v), want (напоминание, true)", got, ok)
	}
	if got := lem.AgreeNumber(2, "напоминаний"); got != "2 напоминания" {
		t.Errorf("AgreeNumber(2, напоминаний) = %q, want %q", got, "2 напоминания")
	}
	// Unknown OOV agent genitive -щика must never be misclassified as feminine nominative NOUN
	if oovAgent := lem.Analyze("суперналогоплательщика"); oovAgent.Gender == "femn" && hasCase(oovAgent.Cases, "nomn") {
		t.Errorf("Analyze(суперналогоплательщика) falsely inferred femn nomn: %+v", oovAgent)
	}

	// 2b. Full reverse paradigm recall on zero-ending & -ий/-ье OOV homonyms ("папах", "печений", "калам")
	// and guard against productive OOV guessing on ambiguous reverse forms ("сушей", "медей", "бриджей")
	for _, tc := range []struct {
		word      string
		wantCands [][2]string // (lemma, gender)
	}{
		{"папах", [][2]string{{"папа", "masc"}, {"папаха", "femn"}}},
		{"печений", [][2]string{{"печение", "neut"}, {"печенье", "neut"}}},
		{"сушей", [][2]string{{"суша", "femn"}, {"сушь", "femn"}}},
		{"медей", [][2]string{{"медея", "femn"}, {"медь", "femn"}}},
		{"бриджей", [][2]string{{"бридж", "masc"}, {"бриджи", ""}}},
		{"калам", [][2]string{{"кал", "masc"}, {"калам", "masc"}}},
	} {
		info := lem.Analyze(tc.word)
		if !info.Known || !info.Inferred || !info.IsHomonym {
			t.Errorf("Analyze(%q) = %+v, want Known Inferred homonym", tc.word, info)
			continue
		}
		for _, wc := range tc.wantCands {
			found := false
			for _, c := range info.Candidates {
				if c.Lemma == wc[0] && c.POS == "NOUN" && (wc[1] == "" || c.Gender == wc[1]) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("Analyze(%q).Candidates = %+v, want NOUN (%q, gender=%q)", tc.word, info.Candidates, wc[0], wc[1])
			}
		}
		if got, ok := lem.Inflect(tc.word, "nomn", "sing"); ok || got != tc.word {
			t.Errorf("Inflect(%q, nomn, sing) without opts = (%q, %v), want unchanged (%q, false)", tc.word, got, ok, tc.word)
		}
		if got, ok := lem.Inflect(tc.word, "gent", "plur"); ok || got != tc.word {
			t.Errorf("Inflect(%q, gent, plur) without opts = (%q, %v), want unchanged (%q, false)", tc.word, got, ok, tc.word)
		}
		if got, ok := lem.Inflect(tc.word, "datv", "sing"); ok || got != tc.word {
			t.Errorf("Inflect(%q, datv, sing) without opts = (%q, %v), want unchanged (%q, false)", tc.word, got, ok, tc.word)
		}
		if forms := lem.AllForms(tc.word); len(forms) != 0 {
			t.Errorf("AllForms(%q) on ambiguous reverse homonym = %v, want nil/empty", tc.word, forms)
		}
	}
	// Explicit disambiguation options still resolve ambiguous reverse-paradigm OOV forms cleanly,
	// while incompatible Gender must reject instead of falling back to productive heuristics.
	if got, ok := lem.InflectWithOptions("папах", "nomn", "sing", rulemma.InflectOptions{Lemma: "папаха"}); !ok || got != "папаха" {
		t.Errorf("InflectWithOptions(папах, nomn, sing, lemma=папаха) = (%q, %v), want (папаха, true)", got, ok)
	}
	if got, ok := lem.InflectWithOptions("папах", "nomn", "sing", rulemma.InflectOptions{Gender: "femn"}); !ok || got != "папаха" {
		t.Errorf("InflectWithOptions(папах, nomn, sing, gender=femn) = (%q, %v), want (папаха, true)", got, ok)
	}
	if got, ok := lem.InflectWithOptions("печений", "nomn", "sing", rulemma.InflectOptions{Lemma: "печенье"}); !ok || got != "печенье" {
		t.Errorf("InflectWithOptions(печений, nomn, sing, lemma=печенье) = (%q, %v), want (печенье, true)", got, ok)
	}
	if got, ok := lem.InflectWithOptions("сушей", "nomn", "sing", rulemma.InflectOptions{Lemma: "суша"}); !ok || got != "суша" {
		t.Errorf("InflectWithOptions(сушей, nomn, sing, lemma=суша) = (%q, %v), want (суша, true)", got, ok)
	}
	if got, ok := lem.InflectWithOptions("калам", "datv", "sing", rulemma.InflectOptions{Lemma: "калам"}); !ok || got != "каламу" {
		t.Errorf("InflectWithOptions(калам, datv, sing, lemma=калам) = (%q, %v), want (каламу, true)", got, ok)
	}
	if got, ok := lem.InflectWithOptions("калам", "nomn", "sing", rulemma.InflectOptions{Lemma: "кал"}); !ok || got != "кал" {
		t.Errorf("InflectWithOptions(калам, nomn, sing, lemma=кал) = (%q, %v), want (кал, true)", got, ok)
	}
	for _, badGen := range [][2]string{
		{"сушей", "masc"},
		{"медей", "masc"},
		{"мэру", "femn"},
		{"папах", "neut"},
		{"калам", "femn"},
	} {
		if got, ok := lem.InflectWithOptions(badGen[0], "datv", "sing", rulemma.InflectOptions{Gender: badGen[1]}); ok || got != badGen[0] {
			t.Errorf("InflectWithOptions(%q, datv, sing, gender=%q) = (%q, %v), want unchanged (%q, false)", badGen[0], badGen[1], got, ok, badGen[0])
		}
	}
	// Explicit Lemma equal to surface form must not bypass attested candidates into productive guessing
	for _, badOpts := range []struct {
		word string
		opts rulemma.InflectOptions
	}{
		{"сушей", rulemma.InflectOptions{Lemma: "сушей", Gender: "masc"}},
		{"сушей", rulemma.InflectOptions{Lemma: "сушей"}},
		{"медей", rulemma.InflectOptions{Lemma: "медей", Gender: "masc"}},
		{"синего", rulemma.InflectOptions{Lemma: "синего"}},
	} {
		if got, ok := lem.InflectWithOptions(badOpts.word, "datv", "sing", badOpts.opts); ok || got != badOpts.word {
			t.Errorf("InflectWithOptions(%q, datv, sing, %+v) = (%q, %v), want unchanged (%q, false)", badOpts.word, badOpts.opts, got, ok, badOpts.word)
		}
	}
	// Phrase-level & AgreeNumber handling of ambiguous reverse-paradigm heads (no partial adjective-only inflection)
	if got, ok := lem.InflectPhrase("древний калам", "datv", "sing"); ok || got != "древний калам" {
		t.Errorf("InflectPhrase(древний калам, datv, sing) = (%q, %v), want unchanged (древний калам, false)", got, ok)
	}
	if got, ok := lem.InflectPhraseWithOptions("древний калам", "datv", "sing", rulemma.InflectOptions{Lemma: "калам"}); !ok || got != "древнему каламу" {
		t.Errorf("InflectPhraseWithOptions(древний калам, datv, sing, lemma=калам) = (%q, %v), want (древнему каламу, true)", got, ok)
	}
	if got, ok := lem.InflectPhraseWithOptions("древний калам", "datv", "sing", rulemma.InflectOptions{Gender: "femn"}); ok || got != "древний калам" {
		t.Errorf("InflectPhraseWithOptions(древний калам, datv, sing, gender=femn) = (%q, %v), want unchanged", got, ok)
	}
	if got, ok := lem.InflectPhrase("новые папах", "nomn", "sing"); ok || got != "новые папах" {
		t.Errorf("InflectPhrase(новые папах, nomn, sing) = (%q, %v), want unchanged", got, ok)
	}
	if got, ok := lem.InflectPhraseWithOptions("новые папах", "nomn", "sing", rulemma.InflectOptions{Gender: "femn"}); !ok || got != "новая папаха" {
		t.Errorf("InflectPhraseWithOptions(новые папах, nomn, sing, gender=femn) = (%q, %v), want (новая папаха, true)", got, ok)
	}
	if got := lem.AgreeNumber(5, "древний калам"); got != "5 древний калам" {
		t.Errorf("AgreeNumber(5, древний калам) = %q, want %q", got, "5 древний калам")
	}
	if got := lem.AgreeNumberWithOptions(5, "древний калам", rulemma.InflectOptions{Lemma: "калам"}); got != "5 древних каламов" {
		t.Errorf("AgreeNumberWithOptions(5, древний калам, lemma=калам) = %q, want %q", got, "5 древних каламов")
	}
	// Gender hint must also reject when multiple attested OOV paradigms still share that gender
	for _, ambGen := range [][2]string{
		{"сушей", "femn"},
		{"печений", "neut"},
		{"калам", "masc"},
	} {
		if got, ok := lem.InflectWithOptions(ambGen[0], "nomn", "sing", rulemma.InflectOptions{Gender: ambGen[1]}); ok || got != ambGen[0] {
			t.Errorf("InflectWithOptions(%q, nomn, sing, gender=%q) = (%q, %v), want unchanged (%q, false)", ambGen[0], ambGen[1], got, ok, ambGen[0])
		}
	}
	if got, ok := lem.InflectPhraseWithOptions("новые сушей", "nomn", "sing", rulemma.InflectOptions{Gender: "femn"}); ok || got != "новые сушей" {
		t.Errorf("InflectPhraseWithOptions(новые сушей, nomn, sing, gender=femn) = (%q, %v), want unchanged", got, ok)
	}
	if got, ok := lem.InflectPhraseWithOptions("древний калам", "datv", "sing", rulemma.InflectOptions{Gender: "masc"}); ok || got != "древний калам" {
		t.Errorf("InflectPhraseWithOptions(древний калам, datv, sing, gender=masc) = (%q, %v), want unchanged", got, ok)
	}
	if got := lem.AgreeNumberWithOptions(5, "новые сушей", rulemma.InflectOptions{Gender: "femn"}); got != "5 новые сушей" {
		t.Errorf("AgreeNumberWithOptions(5, новые сушей, gender=femn) = %q, want unchanged", got)
	}
	if got, ok := lem.InflectWithOptions("бриджей", "datv", "sing", rulemma.InflectOptions{Gender: "masc"}); !ok || got != "бриджу" {
		t.Errorf("InflectWithOptions(бриджей, datv, sing, gender=masc) = (%q, %v), want (бриджу, true)", got, ok)
	}

	// 3. Isolated reverse paradigm test on minimal MapFS (verifying multi-candidate reverse lookup without lemmas entry)
	fsys := fstest.MapFS{
		"lemmas.tsv":   &fstest.MapFile{Data: []byte("пара\tпара\nпар\tпар\n")},
		"adj_forms.tsv": &fstest.MapFile{Data: []byte("")},
		"types.tsv":    &fstest.MapFile{Data: []byte("")},
		"adj_noun.tsv": &fstest.MapFile{Data: []byte("")},
		"overrides.tsv": &fstest.MapFile{Data: []byte("")},
		"morph.tsv":    &fstest.MapFile{Data: []byte("пара\t1910241\nпар\t1911221\n")},
		"paradigms.tsv": &fstest.MapFile{Data: []byte(
			"P\t1\tN\t1\tа,ы,е,у,ой,е,ы,-,ам,ы,ами,ах\n" +
				"P\t2\tN\t0\t,а,у,,ом,е,ы,ов,ам,ы,ами,ах\n" +
				"W\tпара\t1\t29\n" +
				"W\tпар\t2\t25\n",
		)},
	}
	mini, err := rulemma.LoadFS(fsys, rulemma.Options{})
	if err != nil {
		t.Fatalf("LoadFS: %v", err)
	}
	info := mini.Analyze("парах")
	if !info.Known || !info.Inferred || info.InVocab || !info.IsHomonym || len(info.Candidates) != 2 {
		t.Fatalf("mini.Analyze(парах) = %+v, want inferred non-InVocab homonym with 2 candidates", info)
	}
	var miniPar, miniPara bool
	for _, c := range info.Candidates {
		if c.Lemma == "пар" && c.Gender == "masc" {
			miniPar = true
		}
		if c.Lemma == "пара" && c.Gender == "femn" {
			miniPara = true
		}
	}
	if !miniPar || !miniPara {
		t.Errorf("mini.Analyze(парах).Candidates = %+v, want both пар(masc) and пара(femn)", info.Candidates)
	}
}

func TestV063CountingUnitsAndModernTerms(t *testing.T) {
	lem := mustLoadTest(t)

	agreeCases := []struct {
		n      float64
		phrase string
		want   string
	}{
		{1, "фьючерс", "1 фьючерс"},
		{2, "фьючерс", "2 фьючерса"},
		{32, "фьючерс", "32 фьючерса"},
		{32, "фьючерса", "32 фьючерса"},
		{1, "фьючерса", "1 фьючерс"},
		{5, "фьючерс", "5 фьючерсов"},
		{5, "фьючерса", "5 фьючерсов"},
		{1, "нит", "1 нит"},
		{2, "нит", "2 нита"},
		{5, "нит", "5 нит"},
		{140, "нит", "140 нит"},
		{140, "нитов", "140 нит"},
		{2, "нитов", "2 нита"},
		{1, "бит", "1 бит"},
		{2, "бит", "2 бита"},
		{5, "бит", "5 бит"},
		{8, "бит", "8 бит"},
		{16, "бит", "16 бит"},
		{24, "бит", "24 бита"},
		{64, "бит", "64 бита"},
		{128, "бит", "128 бит"},
		{256, "бит", "256 бит"},
		{24, "бита", "24 биты"},
		{5, "бита", "5 бит"},
		{42, "суток", "42 суток"},
	}
	for _, tc := range agreeCases {
		if got := lem.AgreeNumber(tc.n, tc.phrase); got != tc.want {
			t.Errorf("AgreeNumber(%v, %q) = %q, want %q", tc.n, tc.phrase, got, tc.want)
		}
	}
	if got := lem.AgreeNumberWithOptions(24, "бит", rulemma.InflectOptions{Gender: "femn"}); got != "24 биты" {
		t.Errorf("AgreeNumberWithOptions(24, бит, femn) = %q, want %q", got, "24 биты")
	}

	fInfo := lem.Analyze("фильтруемость")
	if !fInfo.InVocab || !fInfo.Known || fInfo.POS != "NOUN" || fInfo.Gender != "femn" || !fInfo.Sgtm {
		t.Errorf("Analyze(фильтруемость) = %+v, want InVocab NOUN femn Sgtm", fInfo)
	}
	sInfo := lem.Analyze("суток")
	if !sInfo.Pltm || sInfo.Lemma != "сутки" {
		t.Errorf("Analyze(суток) = %+v, want Pltm lemma=сутки", sInfo)
	}
	// Education/general adjectives from feedback
	if got := lem.LemmatizeString("план воспитательной работы школы фгос"); got != "план воспитательный работа школа фгос" {
		t.Errorf("LemmatizeString(план воспитательной работы школы фгос) = %q", got)
	}
	for _, adj := range [][2]string{
		{"воспитательной", "воспитательный"},
		{"преподавательской", "преподавательский"},
		{"аттестационной", "аттестационный"},
		{"профориентационной", "профориентационный"},
	} {
		if got := lem.Word(adj[0]); got != adj[1] {
			t.Errorf("Word(%q) = %q, want %q", adj[0], got, adj[1])
		}
	}
}

func TestV063HybridHomoglyphs(t *testing.T) {
	cases := [][2]string{
		// Intentional multi-script hybrid brands/titles must NOT be corrupted
		{"MusikФет", "MusikФет"},
		{"БрянскToday", "БрянскToday"},
		{"iconрадио", "iconрадио"},
		{"СберBank", "СберBank"},
		{"WiFiроутер", "WiFiроутер"},
		{"USBкабель", "USBкабель"},
		{"LEDлампа", "LEDлампа"},
		{"Кuпить", "Кuпить"},
		{"ательеprogoroduhta", "ательеprogoroduhta"},
		{"делалаprogoroduhta", "делалаprogoroduhta"},
		{"шикомprogoroduhta", "шикомprogoroduhta"},
		{"японцевprogoroduhta", "японцевprogoroduhta"},
		// Pure-homoglyph typos strictly embedded inside a segment of a hybrid ARE repaired idempotently
		{"БрянcкToday", "БрянскToday"},
		{"БрянскTоday", "БрянскToday"},
		{"СберBаnk", "СберBank"},
		{"MusikФeт", "MusikФет"},
		{"icоnрадио", "iconрадио"},
		{"МocкваToday", "МоскваToday"},
		{"БрянcоcкToday", "БрянсоскToday"},
		// Classic single-script homoglyph repairs (including lowercase k/к and non-ASCII token boundaries) remain intact
		{"ноутбуk", "ноутбук"},
		{"kнига", "книга"},
		{"ноутбуk\u0130day", "ноутбук\u0130day"},
		{"ноутбуk\u212aday", "ноутбук\u212aday"},
		{"cм", "см"},
		{"5cм", "5см"},
		{"рrо", "pro"},
		{"intеl", "intel"},
		{"аsus", "asus"},
		{"sоny", "sony"},
		{"cтoл", "стол"},
		{"рaботa", "работа"},
		{"Аpple", "Apple"},
		{"VА", "VA"},
		{"Iа", "Iа"},
		{"IIб", "IIб"},
	}
	for _, tc := range cases {
		got := rulemma.NormalizeHomoglyphs(tc[0])
		if got != tc[1] {
			t.Errorf("NormalizeHomoglyphs(%q) = %q, want %q", tc[0], got, tc[1])
		}
		// Strict idempotency: a second pass must never change the result
		if got2 := rulemma.NormalizeHomoglyphs(got); got2 != got {
			t.Errorf("NormalizeHomoglyphs not idempotent on %q: pass1=%q pass2=%q", tc[0], got, got2)
		}
	}

	// Linear O(N) performance and idempotency on adversarial long alternating mixed-script token
	longTok := "б" + strings.Repeat("cо", 800) + "d"
	t0 := time.Now()
	longOut := rulemma.NormalizeHomoglyphs(longTok)
	if dt := time.Since(t0); dt > 100*time.Millisecond {
		t.Errorf("NormalizeHomoglyphs on %d-rune alternating token took %v, expected linear O(N) (<100ms)", len([]rune(longTok)), dt)
	}
	if longOut2 := rulemma.NormalizeHomoglyphs(longOut); longOut2 != longOut {
		t.Errorf("NormalizeHomoglyphs not idempotent on long alternating token")
	}
}

func hasCase(cases []string, want string) bool {
	for _, c := range cases {
		if c == want {
			return true
		}
	}
	return false
}
