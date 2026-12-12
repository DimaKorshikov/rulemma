package rulemma_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DimaKorshikov/rulemma"
)

func TestV080CandidateNumber(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Homonym "добавок": primary "добавка" (femn, plur, gent) + alt "добавок" (masc, sing, nomn/accs)
	info := l.Analyze("добавок")
	if info.Lemma != "добавка" || !info.Known || !info.IsHomonym {
		t.Fatalf("Analyze(добавок) = %+v", info)
	}
	var gotFemn, gotMasc bool
	for _, c := range info.Candidates {
		if c.Lemma == "добавка" && c.POS == "NOUN" && c.Gender == "femn" && c.Number == "plur" {
			gotFemn = true
		}
		if c.Lemma == "добавок" && c.POS == "NOUN" && c.Gender == "masc" && c.Number == "sing" {
			gotMasc = true
		}
	}
	if !gotFemn || !gotMasc {
		t.Errorf("добавок candidates missing expected gender/number: %+v", info.Candidates)
	}

	// Single-candidate word carries Candidate.Number matching WordInfo.Number
	sg := l.Analyze("корпус")
	if len(sg.Candidates) == 0 || sg.Candidates[0].Number != "sing" {
		t.Errorf("корпус candidate number = %+v, want sing", sg.Candidates)
	}
	pl := l.Analyze("анимаций")
	if pl.Lemma != "анимация" || !pl.Known || len(pl.Candidates) == 0 || pl.Candidates[0].Number != "plur" {
		t.Errorf("анимаций = %+v, want lemma=анимация known=true number=plur", pl)
	}

	// Homonym "топик" preserves OpenCorpora femn "топика" alongside primary masc "топик"
	tp := l.Analyze("топик")
	if tp.Lemma != "топик" || tp.Gender != "masc" || !tp.Known {
		t.Errorf("Analyze(топик) = %+v, want топик masc", tp)
	}
	tpi := l.Analyze("топики")
	if tpi.Lemma != "топик" || tpi.Gender != "masc" || !tpi.Known {
		t.Errorf("Analyze(топики) = %+v, want топик masc", tpi)
	}
}

func TestV080NonNounInflectAndAgreeGuards(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Pure adverbs with oblique noun homonyms (hasNomnNoun=false) must NOT be inflected via inferProductiveNoun
	noChange := []string{
		"рядом", "утром", "вечером", "кругом", "верхом", "боком", "бочком", "волчком", "галопом", "путем",
		// Pure finite verbs / gerunds / short participles whose lemma collides with a noun paradigm ("стать", "выть", "подать")
		"стал", "став", "воет", "выла", "выли", "выло", "подано",
		// Pure conjunctions/particles
		"якобы",
	}
	for _, w := range noChange {
		if got, ok := l.Inflect(w, "gent", "plur"); ok || got != w {
			t.Errorf("Inflect(%q, gent, plur) = (%q, %v), want (%q, false)", w, got, ok, w)
		}
		want := "40 " + w
		if got := l.AgreeNumber(40, w); got != want {
			t.Errorf("AgreeNumber(40, %q) = %q, want %q", w, got, want)
		}
	}

	// Valid noun homonyms with hasNomnNoun=true must remain inflectable
	for _, tc := range []struct {
		n    float64
		word string
		want string
	}{
		{40, "добавок", "40 добавок"},
		{2, "добавка", "2 добавки"},
		{5, "плюс", "5 плюсов"},
		{5, "минус", "5 минусов"},
		{5, "блин", "5 блинов"},
		{5, "корпус", "5 корпусов"},
	} {
		if got := l.AgreeNumber(tc.n, tc.word); got != tc.want {
			t.Errorf("AgreeNumber(%v, %q) = %q, want %q", tc.n, tc.word, got, tc.want)
		}
	}

	// Explicit lemma option for "добавка" agrees as feminine genitive plural; absent archaic "добавок" paradigm stays safe
	if got := l.AgreeNumberWithOptions(2, "добавок", rulemma.InflectOptions{Lemma: "добавка"}); got != "2 добавки" {
		t.Errorf("AgreeNumberWithOptions(2, добавок, lemma=добавка) = %q, want %q", got, "2 добавки")
	}
	if got := l.AgreeNumberWithOptions(40, "добавок", rulemma.InflectOptions{Lemma: "добавок"}); got != "40 добавок" {
		t.Errorf("AgreeNumberWithOptions(40, добавок, lemma=добавок) = %q, want %q", got, "40 добавок")
	}

	// Normative plural "корпуса"
	if got, ok := l.Inflect("корпус", "nomn", "plur"); !ok || got != "корпуса" {
		t.Errorf("Inflect(корпус, nomn, plur) = (%q, %v), want (корпуса, true)", got, ok)
	}
	if got, ok := l.InflectPhrase("компьютерный корпус", "nomn", "plur"); !ok || got != "компьютерные корпуса" {
		t.Errorf("InflectPhrase(компьютерный корпус, nomn, plur) = (%q, %v), want (компьютерные корпуса, true)", got, ok)
	}
}

func TestV080DictLexiconAndFallbackGuards(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Dictionary fixes from live feedback
	wordChecks := []struct {
		in, wantLemma, wantPOS string
		wantKnown              bool
		wantInVocab            bool
	}{
		{"биотин", "биотин", "NOUN", true, true},
		{"биотина", "биотин", "NOUN", true, true},
		{"пребиотики", "пребиотик", "NOUN", true, true},
		{"пробиотики", "пробиотик", "NOUN", true, true},
		{"синбиотики", "синбиотик", "NOUN", true, true},
		{"постбиотики", "постбиотик", "NOUN", true, true},
		{"метабиотики", "метабиотик", "NOUN", true, true},
		{"эубиотики", "эубиотик", "NOUN", true, true},
		{"топик", "топик", "NOUN", true, true},
		{"топики", "топик", "NOUN", true, true},
		{"деним", "деним", "NOUN", true, true},
		{"бакли", "бакля", "NOUN", true, true},
		{"анимаций", "анимация", "NOUN", true, true},
		{"алоказий", "алоказия", "NOUN", true, true},
		{"инфузий", "инфузия", "NOUN", true, true},
		{"запеканий", "запекание", "NOUN", true, true},
		{"слёживания", "слеживание", "NOUN", true, true},
		{"полулитром", "полулитр", "NOUN", true, true},
		{"кодить", "кодить", "INFN", true, true},
		{"полосит", "полосить", "VERB", true, true},
		{"ботанически", "ботанически", "ADVB", true, true},
		{"синтетически", "синтетически", "ADVB", true, true},
		{"климатически", "климатически", "ADVB", true, true},
		{"направленно", "направленно", "ADVB", true, true},
		{"гибко", "гибко", "ADVB", true, true},
		{"настоятельно", "настоятельно", "ADVB", true, true},
		{"похвастаться", "похвастаться", "INFN", true, true},
		{"сузить", "сузить", "INFN", true, true},
		{"умолчанию", "умолчание", "NOUN", true, true},
		{"держу", "держать", "VERB", true, true},
		{"молчу", "молчать", "VERB", true, true},
		{"кружу", "кружить", "VERB", true, true},
		{"торчу", "торчать", "VERB", true, true},
		{"выключу", "выключить", "VERB", true, true},
		{"положу", "положить", "VERB", true, true},
		{"увеличу", "увеличить", "VERB", true, true},
		{"подвесок", "подвеска", "NOUN", true, true},
		{"присадок", "присадка", "NOUN", true, true},
		{"присосок", "присоска", "NOUN", true, true},
		// Guard: "кожу" must remain accs of "кожа" (not verb "кодить")
		{"кожу", "кожа", "NOUN", true, true},
	}
	for _, tc := range wordChecks {
		info := l.Analyze(tc.in)
		if info.Lemma != tc.wantLemma || info.POS != tc.wantPOS || info.Known != tc.wantKnown || info.InVocab != tc.wantInVocab {
			t.Errorf("Analyze(%q) = (lemma=%q, pos=%q, known=%v, in_vocab=%v), want (%q, %q, %v, %v)",
				tc.in, info.Lemma, info.POS, info.Known, info.InVocab,
				tc.wantLemma, tc.wantPOS, tc.wantKnown, tc.wantInVocab)
		}
	}

	// Fake -ыч -> -ович patronymic guard
	for _, w := range []string{"мармеладыч", "горыныч", "диваныч", "приправыч", "семяныч"} {
		if got := l.Word(w); got != w {
			t.Errorf("Word(%q) = %q, want %q (must not hallucinate -ович)", w, got, w)
		}
	}

	// OOV neuter verbal-noun oblique/plural -вания must NOT be inferred as feminine -ия noun
	oovVan := l.Analyze("пересклеивания")
	if oovVan.Gender == "femn" {
		t.Errorf("Analyze(пересклеивания) hallucinated femn gender: %+v", oovVan)
	}
}

func TestV080TechnicalTokenizerStopwordsAndKeys(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	tech := rulemma.KeyOptions{Profile: "technical", Semantic: true}
	techBind := rulemma.KeyOptions{Profile: "technical", Semantic: true, BindPurposePrep: true}
	tokOpts := rulemma.TokenizerOptions{NormalizeHomoglyphs: true, SplitNumberUnit: true}

	// 1. "интернет" is no longer stripped as a default stop word
	if got := l.LemmaKey("интернет роутер"); got != "интернет роутер" {
		t.Errorf("LemmaKey(интернет роутер) = %q, want %q", got, "интернет роутер")
	}
	if got := l.LemmaKey("интернет"); got != "интернет" {
		t.Errorf("LemmaKey(интернет) = %q, want %q", got, "интернет")
	}

	// 2. Short Latin ampersand brands preserved in technical tokenizer
	for _, tc := range []struct {
		in, want string
	}{
		{"h&m", "h&m"},
		{"H&M джинсы", "h&m джинсы"},
		{"m&m", "m&m"},
		{"d&g парфюм", "d&g парфюм"},
		{"at&t", "at&t"},
	} {
		if got := l.LemmatizeWithOptions(tc.in, tokOpts); got != tc.want {
			t.Errorf("LemmatizeWithOptions(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := l.KeyWithOptions("m&m", tech); got != "m&m" {
		t.Errorf("Key(m&m) = %q, want m&m", got)
	}
	// Query params and chains must NOT turn into single ampersand brand tokens
	for _, bad := range []string{"foo=a&b=2", "a&b&c"} {
		for _, tk := range rulemma.TokenizeTechnical(bad, tokOpts) {
			if tk.Text == "a&b" || tk.Text == "b&c" {
				t.Errorf("TokenizeTechnical(%q) wrongly emitted ampersand brand %q", bad, tk.Text)
			}
		}
	}

	// 3. Unified "б/у" across б/у, б у, б.у., б.у + negative guards for conditional "б" and addresses
	for _, ph := range []string{"айфон 15 б/у", "айфон 15 б у", "айфон 15 б.у.", "айфон 15 б.у"} {
		if got := l.KeyWithOptions(ph, tech); got != "15 айфон б/у" {
			t.Errorf("KeyWithOptions(%q) = %q, want %q", ph, got, "15 айфон б/у")
		}
	}
	if got := l.KeyWithOptions("б у велосипед", tech); got != "б/у велосипед" {
		t.Errorf("KeyWithOptions(б у велосипед) = %q, want %q", got, "б/у велосипед")
	}
	for _, neg := range []string{
		"если б у меня был айфон",
		"хотя б у него спросили",
		"класс б у школы",
		"дом 5 б у метро",
		"корпус Б у входа",
		"айфон, б, у друга",
	} {
		for _, tk := range rulemma.TokenizeTechnical(neg, tokOpts) {
			if tk.Text == "б/у" {
				t.Errorf("TokenizeTechnical(%q) wrongly merged 'б у' into 'б/у'", neg)
			}
		}
	}

	// 4. Contextual measurement unit normalization after numeric tokens in technical keys
	unitPairs := [][3]string{
		{"iphone 15 256 гб", "iphone 15 256 gb", "15 256 iphone гб"},
		{"iphone 15 256гб", "iphone 15 256gb", "15 256 iphone гб"},
		{"ssd 1 тб", "ssd 1 tb", "1 ssd тб"},
		{"кэш 64 мб", "кэш 64 mb", "64 кэш мб"},
		{"термос 1 л", "термос 1 литр", "1 л термос"},
		{"чайник 1.5 л", "чайник 1,5 литра", "1.5 л чайник"},
		{"канистра 5 л", "канистра 5 литров", "5 канистра л"},
	}
	for _, p := range unitPairs {
		ka := l.KeyWithOptions(p[0], tech)
		kb := l.KeyWithOptions(p[1], tech)
		if ka != p[2] || kb != p[2] {
			t.Errorf("unit key pair (%q, %q) = (%q, %q), want %q", p[0], p[1], ka, kb, p[2])
		}
	}
	// Initial "л" without preceding number must NOT change; clause separator blocks folding
	if got := l.KeyWithOptions("л толстой", tech); got != "л толстой" {
		t.Errorf("Key(л толстой) = %q, want %q", got, "л толстой")
	}
	if got := l.KeyWithOptions("15, литр молока", tech); got != "15 литр молоко" {
		t.Errorf("Key(15, литр молока) = %q, want %q", got, "15 литр молоко")
	}
	// Lemmatize preserves surface "литр" (does not silently abbreviate prose)
	if got := l.LemmatizeWithOptions("термос 1 литр", tokOpts); got != "термос 1 литр" {
		t.Errorf("LemmatizeWithOptions(термос 1 литр) = %q, want %q", got, "термос 1 литр")
	}

	// 5. BindPurposePrep binds both "для" and "под"
	if k1, k2 := l.KeyWithOptions("золотая цепочка", techBind), l.KeyWithOptions("цепочка под золото", techBind); k1 == k2 || k2 != "под_золото цепочка" {
		t.Errorf("BindPurposePrep под failed: %q vs %q", k1, k2)
	}
	if k1, k2 := l.KeyWithOptions("бензиновый триммер", techBind), l.KeyWithOptions("бензин для триммера", techBind); k1 == k2 {
		t.Errorf("BindPurposePrep для failed: %q vs %q", k1, k2)
	}
}

func TestV080ContextualDisambig(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	cases := []struct {
		in, want string
	}{
		{"может ли повести блок цилиндров от перегрева", "мочь ли повести блок цилиндр от перегрев"},
		{"может повести головку блока", "мочь повести головка блок"},
		{"должно повести металл", "должный повести металл"},
		// Contrasts: noun "повесть" preserved
		{"читать повести пушкина", "читать повесть пушкин"},
		{"в повести гоголя", "в повесть гоголь"},
		// Culinary bigram "том ям" (mid-phrase and start-of-phrase)
		{"паста том ям", "паста том ям"},
		{"том ям с креветками", "том ям с креветка"},
		{"рецепт том яма", "рецепт том яма"},
		// Contrasts: pronoun "тот" preserved
		{"в том числе", "в тот число"},
		{"о том как выбрать", "о тот как выбрать"},
	}
	for _, tc := range cases {
		if got := l.LemmatizeString(tc.in); got != tc.want {
			t.Errorf("LemmatizeString(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Clause separator blocks cross-clause triggering in technical tokenization
	tokOpts := rulemma.TokenizerOptions{NormalizeHomoglyphs: true, SplitNumberUnit: true}
	if got := l.LemmatizeWithOptions("он может, повести лежат", tokOpts); got != "он мочь повесть лежать" {
		t.Errorf("clause-guard повести: got %q", got)
	}
	if got := l.LemmatizeWithOptions("в том, ям много", tokOpts); got != "в тот яма много" {
		t.Errorf("clause-guard том/ям: got %q", got)
	}

	// Explicit user override still wins over contextual rule
	ov, err := l.WithOverridesMap(map[string]string{"том": "тот"})
	if err != nil {
		t.Fatalf("WithOverridesMap: %v", err)
	}
	if got := ov.LemmatizeString("паста том ям"); got != "паста тот ям" {
		t.Errorf("override must win on том ям: got %q", got)
	}
}

func TestV080AuditRegressions(t *testing.T) {
	// P1-1: Word() on sibilant -у must NOT trigger lazy loading of morph/alt_lemmas tables
	fresh, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := fresh.Word("арбитражу"); got != "арбитраж" {
		t.Errorf("fresh.Word(арбитражу) = %q, want арбитраж", got)
	}
	st := fresh.Stats()
	if st.Morph != 0 || st.AltLemmas != 0 {
		t.Errorf("Word(арбитражу) triggered lazy morph load: morph=%d alt=%d", st.Morph, st.AltLemmas)
	}
	for _, vf := range []string{"окрашу", "обучу", "озвучу", "занижу", "увлажу", "черчу"} {
		if got := fresh.Word(vf); got == vf[:len(vf)-len("у")] {
			t.Errorf("Word(%q) truncated to typo stub %q", vf, got)
		}
	}

	// P1-2: InflectOptions (Gender / Lemma) must NOT bypass pure non-noun or mismatch guards
	for _, tc := range []struct {
		w    string
		opts rulemma.InflectOptions
	}{
		{"стал", rulemma.InflectOptions{Gender: "femn"}},
		{"стал", rulemma.InflectOptions{Lemma: "стать"}},
		{"подано", rulemma.InflectOptions{Gender: "femn"}},
		{"подано", rulemma.InflectOptions{Lemma: "подать"}},
		{"воет", rulemma.InflectOptions{Gender: "femn"}},
		{"воет", rulemma.InflectOptions{Lemma: "выть"}},
		{"став", rulemma.InflectOptions{Gender: "femn"}},
		{"став", rulemma.InflectOptions{Lemma: "стать"}},
	} {
		if got, ok := fresh.InflectWithOptions(tc.w, "gent", "plur", tc.opts); ok || got != tc.w {
			t.Errorf("InflectWithOptions(%q, %+v) = (%q, %v), want (%q, false)", tc.w, tc.opts, got, ok, tc.w)
		}
	}
	if got := fresh.AgreeNumberWithOptions(2, "добавок", rulemma.InflectOptions{Lemma: "добавка"}); got != "2 добавки" {
		t.Errorf("AgreeNumberWithOptions(2, добавок, lemma=добавка) = %q, want 2 добавки", got)
	}

	// P1-3: Fixd + Sgtm candidate ("агнес") must report number="sing" (not "both"), while "пальто" remains "both"
	agCands := fresh.WordCandidates("агнес")
	var agSg, agPl bool
	for _, c := range agCands {
		if c.Lemma == "агнес" && c.POS == "NOUN" && c.Number == "sing" {
			agSg = true
		}
		if c.Lemma == "агнеса" && c.POS == "NOUN" && c.Number == "plur" {
			agPl = true
		}
	}
	if !agSg || !agPl {
		t.Errorf("WordCandidates(агнес) = %+v, want агнес(sing) + агнеса(plur)", agCands)
	}
	if pInfo := fresh.Analyze("пальто"); pInfo.Number != "both" {
		t.Errorf("Analyze(пальто).Number = %q, want both", pInfo.Number)
	}

	// P1-4: "начало повести" keeps noun lemma "повесть"
	if got := fresh.LemmatizeString("начало повести было скучным"); got != "начало повесть быть скучный" {
		t.Errorf("LemmatizeString(начало повести было скучным) = %q", got)
	}
	if got := fresh.LemmatizeString("начал повести"); got != "начать повесть" {
		t.Errorf("LemmatizeString(начал повести) = %q", got)
	}

	// P2-1: Default Lemmatize / LemmaKey respect comma/semicolon clause boundaries just like technical profile
	if got := fresh.LemmatizeString("может, повести из сборника лучше"); got != "мочь повесть из сборник хороший" {
		t.Errorf("LemmatizeString comma guard повести = %q", got)
	}
	if got := fresh.LemmatizeString("в том, ямы ли это"); got != "в тот яма ли это" {
		t.Errorf("LemmatizeString comma guard том = %q", got)
	}

	// P2-2: Past-tense verb + conditional particle "б" + "у" + noun must NOT merge to "б/у"
	tokOpts := rulemma.TokenizerOptions{NormalizeHomoglyphs: true, SplitNumberUnit: true}
	for _, neg := range []string{
		"попросил б у врача",
		"спросила б у мамы",
		"купили б у мастера",
		"взял б у друга",
		"договорился б у офиса",
	} {
		for _, tk := range rulemma.TokenizeTechnical(neg, tokOpts) {
			if tk.Text == "б/у" {
				t.Errorf("TokenizeTechnical(%q) wrongly merged past-verb 'б у' to 'б/у'", neg)
			}
		}
	}
	for _, pos := range []string{
		"айфон 15 б у",
		"стол б у недорого",
		"бензопила б у штиль",
		"акрил б у купить",
		"самосвал б у камаз",
	} {
		found := false
		for _, tk := range rulemma.TokenizeTechnical(pos, tokOpts) {
			if tk.Text == "б/у" {
				found = true
			}
		}
		if !found {
			t.Errorf("TokenizeTechnical(%q) missed 'б/у'", pos)
		}
	}

	// P2-3: HTML entity "H&amp;M" normalizes identically to "H&M" while preserving Orig, and "x&lt;y" is not a brand
	ampToks := rulemma.TokenizeTechnical("H&amp;M", tokOpts)
	if len(ampToks) != 1 || ampToks[0].Text != "h&m" || ampToks[0].Orig != "H&amp;M" {
		t.Errorf("TokenizeTechnical(H&amp;M) = %+v", ampToks)
	}
	if got := fresh.KeyWithOptions("H&amp;M джинсы", rulemma.KeyOptions{Profile: "technical"}); got != "h&m джинсы" {
		t.Errorf("Key(H&amp;M джинсы) = %q, want h&m джинсы", got)
	}
	semiToks := rulemma.TokenizeTechnical("H&amp;M; Zara", tokOpts)
	if len(semiToks) != 2 || semiToks[0].Text != "h&m" || semiToks[1].Text != "zara" {
		t.Errorf("TokenizeTechnical(H&amp;M; Zara) = %+v", semiToks)
	}
	for _, tk := range rulemma.TokenizeTechnical("x&lt;y", tokOpts) {
		if tk.Text == "x&lt" {
			t.Errorf("TokenizeTechnical(x&lt;y) wrongly emitted %q", tk.Text)
		}
	}

	// P2-4: StopWords and KeepWords apply by lemma ("литр") before unit folding ("2 литра" -> "2 л")
	if got := fresh.KeyWithOptions("2 литра", rulemma.KeyOptions{
		Profile:   "technical",
		StopWords: map[string]struct{}{"литр": {}},
	}); got != "2" {
		t.Errorf("Key(2 литра, stop=литр) = %q, want 2", got)
	}
	if got := fresh.KeyWithOptions("2 литра", rulemma.KeyOptions{
		Profile:   "technical",
		KeepWords: map[string]struct{}{"литр": {}},
	}); got != "2 литр" {
		t.Errorf("Key(2 литра, keep=литр) = %q, want 2 литр", got)
	}

	// P2-5: Pending bound preposition flushes across clause separators (",", ";")
	if got := fresh.KeyWithOptions("фильтр под, золото", rulemma.KeyOptions{
		Profile:         "technical",
		Semantic:        true,
		BindPurposePrep: true,
	}); got != "золото под фильтр" {
		t.Errorf("Key(фильтр под, золото, bind) = %q, want %q", got, "золото под фильтр")
	}
}

func TestV080Round2AuditRegressions(t *testing.T) {
	fresh, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// R2-1: Core + paradigms without morph.tsv.gz must NOT inflect non-noun "стал" into "статей"
	coreFiles := make(map[string][]byte)
	for _, name := range []string{
		"lemmas.tsv.gz", "adj_forms.tsv.gz", "types.tsv.gz",
		"adj_noun.tsv.gz", "overrides.tsv", "paradigms.tsv.gz",
	} {
		b, rerr := os.ReadFile(filepath.Join("data", name))
		if rerr != nil {
			t.Fatalf("ReadFile(%s): %v", name, rerr)
		}
		coreFiles[name] = b
	}
	coreLem, err := rulemma.LoadMemory(coreFiles, rulemma.Options{})
	if err != nil {
		t.Fatalf("LoadMemory(core+paradigms): %v", err)
	}
	if st := coreLem.Stats(); st.Morph != 0 {
		t.Fatalf("expected Morph=0 in core+paradigms, got %d", st.Morph)
	}
	for _, tc := range []struct {
		w    string
		opts rulemma.InflectOptions
	}{
		{"стал", rulemma.InflectOptions{}},
		{"стал", rulemma.InflectOptions{Gender: "femn"}},
		{"стал", rulemma.InflectOptions{Lemma: "стать"}},
	} {
		if got, ok := coreLem.InflectWithOptions(tc.w, "gent", "plur", tc.opts); ok || got != tc.w {
			t.Errorf("core+paradigms InflectWithOptions(%q, %+v) = (%q, %v), want (%q, false)", tc.w, tc.opts, got, ok, tc.w)
		}
	}
	if got, ok := coreLem.Inflect("машина", "gent", ""); !ok || got != "машины" {
		t.Errorf("core+paradigms Inflect(машина, gent) = (%q, %v), want (машины, true)", got, ok)
	}
	if got, ok := coreLem.Inflect("машины", "datv", ""); !ok || got != "машине" {
		t.Errorf("core+paradigms Inflect(машины, datv) = (%q, %v), want (машине, true)", got, ok)
	}
	morphBytes, err := os.ReadFile(filepath.Join("data", "morph.tsv.gz"))
	if err != nil {
		t.Fatalf("ReadFile(morph.tsv.gz): %v", err)
	}
	if err := coreLem.LoadTable("morph.tsv.gz", morphBytes); err != nil {
		t.Fatalf("LoadTable(morph.tsv.gz): %v", err)
	}
	if got, ok := coreLem.InflectWithOptions("стал", "gent", "plur", rulemma.InflectOptions{Gender: "femn"}); ok || got != "стал" {
		t.Errorf("post-morph InflectWithOptions(стал, femn) = (%q, %v), want (стал, false)", got, ok)
	}

	// R2-2: Explicit noun Lemma override works in AgreeNumberWithOptions & InflectPhraseWithOptions
	// even when primary POS is VERB/GRND ("жила", "став")
	for _, tc := range []struct {
		n      float64
		phrase string
		opts   rulemma.InflectOptions
		want   string
	}{
		{2, "жила", rulemma.InflectOptions{Lemma: "жила"}, "2 жилы"},
		{2, "став", rulemma.InflectOptions{Lemma: "став"}, "2 става"},
		{2, "медная жила", rulemma.InflectOptions{Lemma: "жила"}, "2 медные жилы"},
		{2, "старый став", rulemma.InflectOptions{Lemma: "став"}, "2 старых става"},
		{2, "став", rulemma.InflectOptions{Lemma: "стать"}, "2 став"},
	} {
		if got := fresh.AgreeNumberWithOptions(tc.n, tc.phrase, tc.opts); got != tc.want {
			t.Errorf("AgreeNumberWithOptions(%g, %q, %+v) = %q, want %q", tc.n, tc.phrase, tc.opts, got, tc.want)
		}
	}
	if got, ok := fresh.InflectPhraseWithOptions("медная жила", "gent", "sing", rulemma.InflectOptions{Lemma: "жила"}); !ok || got != "медной жилы" {
		t.Errorf("InflectPhraseWithOptions(медная жила, gent, sing, lemma=жила) = (%q, %v)", got, ok)
	}
	if got, ok := fresh.InflectPhraseWithOptions("медных жил", "nomn", "", rulemma.InflectOptions{Lemma: "жила"}); !ok || got != "медные жилы" {
		t.Errorf("InflectPhraseWithOptions(медных жил, nomn, '', lemma=жила) = (%q, %v)", got, ok)
	}

	// R2-4: Non-technical (!useTech) KeyWithOptions & LemmatizeAllWithOptions preserve clause boundaries
	defBind := rulemma.KeyOptions{Profile: "default", BindPurposePrep: true}
	if got := fresh.KeyWithOptions("может, повести из сборника лучше", defBind); !strings.Contains(got, "повесть") {
		t.Errorf("default KeyWithOptions comma guard повести = %q, want повесть", got)
	}
	if lemT, lk, _ := fresh.LemmatizeAllWithOptions("может, повести из сборника лучше", defBind); !strings.Contains(lemT, "повесть") || !strings.Contains(lk, "повесть") {
		t.Errorf("default LemmatizeAllWithOptions comma guard = (%q, %q), want повесть", lemT, lk)
	}
	if got := fresh.KeyWithOptions("фильтр под, золото", defBind); strings.Contains(got, "под_золото") || got != "золото под фильтр" {
		t.Errorf("default KeyWithOptions(фильтр под, золото) = %q, want 'золото под фильтр'", got)
	}

	// R2-5: afterClauseSep preserved across tech items, CompactCodes and output tokens
	techBind := rulemma.KeyOptions{Profile: "technical", Semantic: true, BindPurposePrep: true}
	for _, tc := range []struct {
		in, forbid string
	}{
		{"фильтр под; 2х3", "под_2x3"},
		{"фильтр под, 12.5 мм", "под_12.5"},
		{"фильтр под, 256gb", "под_256"},
	} {
		if got := fresh.KeyWithOptions(tc.in, techBind); strings.Contains(got, tc.forbid) {
			t.Errorf("KeyWithOptions(%q, bind) = %q, must not contain %q", tc.in, got, tc.forbid)
		}
	}
	compactToks := rulemma.TokenizeTechnical("p, 6000", rulemma.TokenizerOptions{CompactCodes: true})
	for _, tk := range compactToks {
		if tk.Text == "p6000" {
			t.Errorf("TokenizeTechnical('p, 6000', CompactCodes) wrongly merged across comma: %+v", compactToks)
		}
	}

	// R2-6 & R2-7: Past-verb "знал", punctuation/newline gaps, and dotted "б. У" guard
	tokOpts := rulemma.TokenizerOptions{NormalizeHomoglyphs: true, SplitNumberUnit: true}
	for _, neg := range []string{
		"узнал б у врача",
		"признал б у судьи",
		"спросил б. У врача",
		"б! у",
		"б\nу",
		"б(у)",
	} {
		for _, tk := range rulemma.TokenizeTechnical(neg, tokOpts) {
			if tk.Text == "б/у" {
				t.Errorf("TokenizeTechnical(%q) wrongly emitted 'б/у'", neg)
			}
		}
	}
	for _, pos := range []string{
		"сигнал б у купить",
		"развал б у стенд",
		"б. у. айфон",
		"айфон б.у.",
		"айфон б.у",
	} {
		found := false
		for _, tk := range rulemma.TokenizeTechnical(pos, tokOpts) {
			if tk.Text == "б/у" {
				found = true
			}
		}
		if !found {
			t.Errorf("TokenizeTechnical(%q) missed 'б/у'", pos)
		}
	}

	// R2-8: Full symmetry of StopWords/KeepWords between attached "256gb" and spaced "256 GB"
	for _, tc := range []struct {
		stop, keep map[string]struct{}
		want       string
	}{
		{map[string]struct{}{"гб": {}}, nil, "256"},
		{map[string]struct{}{"gb": {}}, nil, "256"},
		{map[string]struct{}{"gb": {}}, map[string]struct{}{"гб": {}}, "256 гб"},
		{nil, map[string]struct{}{"gb": {}}, "256 gb"},
	} {
		o := rulemma.KeyOptions{Profile: "technical", StopWords: tc.stop, KeepWords: tc.keep}
		k1 := fresh.KeyWithOptions("256gb", o)
		k2 := fresh.KeyWithOptions("256 GB", o)
		if k1 != tc.want || k2 != tc.want {
			t.Errorf("unit stop/keep symmetry (%v, %v): 256gb=%q, 256 GB=%q, want %q", tc.stop, tc.keep, k1, k2, tc.want)
		}
	}
	if got := fresh.KeyWithOptions("2 литра", rulemma.KeyOptions{
		Profile:   "technical",
		StopWords: map[string]struct{}{"литр": {}},
		KeepWords: map[string]struct{}{"л": {}},
	}); got != "2 л" {
		t.Errorf("Key(2 литра, stop=литр, keep=л) = %q, want '2 л'", got)
	}

	// R2-9: Chained HTML entity ampersands must not emit partial tail brands
	for _, tc := range []struct {
		in, forbid string
	}{
		{"h&amp;m&amp;s", "m&s"},
		{"A&amp;B&C", "b&c"},
		{"foo=1&amp;b&c", "b&c"},
	} {
		for _, tk := range rulemma.TokenizeTechnical(tc.in, tokOpts) {
			if tk.Text == tc.forbid {
				t.Errorf("TokenizeTechnical(%q) wrongly emitted %q", tc.in, tc.forbid)
			}
		}
	}

	// R2-10: Extended modal forms of "мочь" before "повести"
	for _, tc := range []struct {
		in, want string
	}{
		{"он мог повести детей", "он мочь повести ребенок"},
		{"я могу повести детей", "я мочь повести ребенок"},
		{"ты можешь повести", "ты мочь повести"},
		{"мог ли повести", "мочь ли повести"},
		{"мог, повести из сборника", "мочь повесть из сборник"},
	} {
		if got := fresh.LemmatizeString(tc.in); got != tc.want {
			t.Errorf("LemmatizeString(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
