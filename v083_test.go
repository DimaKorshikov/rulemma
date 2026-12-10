package rulemma_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/DimaKorshikov/rulemma"
)

func TestV083AdjectiveParadigmsAndGeneralLexicon(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Full modern paradigms: флис (NOUN masc sgtm) & флисовый (ADJF)
	for _, form := range []string{
		"флис", "флиса", "флису", "флисом", "флисе",
	} {
		an := l.Analyze(form)
		if an.Lemma != "флис" || an.POS != "NOUN" || !an.InVocab || !an.Known {
			t.Errorf("Analyze(%q) = %+v, want lemma=флис pos=NOUN in_vocab=true known=true", form, an)
		}
	}
	for _, form := range []string{
		"флисовый", "флисовая", "флисовое", "флисовые",
		"флисовой", "флисового", "флисовому", "флисовом",
		"флисовую", "флисовых", "флисовым", "флисовыми",
	} {
		an := l.Analyze(form)
		if an.Lemma != "флисовый" || an.POS != "ADJF" || !an.InVocab || !an.Known {
			t.Errorf("Analyze(%q) = %+v, want lemma=флисовый pos=ADJF in_vocab=true known=true", form, an)
		}
	}
	if got := l.LemmatizeString("средства для ухода за флисовой одеждой"); got != "средство для уход за флисовый одежда" {
		t.Errorf("Lemmatize(флисовой одеждой) = %q", got)
	}
	if got, ok := l.AgreeAdjective("флисовый", "одежда"); !ok || got != "флисовая" {
		t.Errorf("AgreeAdjective(флисовый, одежда) = (%q, %v), want (флисовая, true)", got, ok)
	}

	// Systemic fix_oov_prefix_adj_oy & fix_known_geox_vs_adj
	for _, tc := range []struct {
		word string
		want string
	}{
		{"дыневой", "дыневый"},
		{"линзованной", "линзованный"},
		{"ободковой", "ободковый"},
		{"однотонной", "однотонный"},
		{"семистрельной", "семистрельный"},
		{"супатной", "супатный"},
		{"фундуковой", "фундуковый"},
		{"шампаневой", "шампаневый"},
		{"безремневой", "безремневый"},
		{"феруловой", "феруловый"},
		{"вареной", "вареный"},
		{"карий", "карий"},
		{"хромой", "хромой"},
		// Counterexamples: real nouns, weapon homonym, major toponym, common names/surnames remain intact
		{"головой", "голова"},
		{"коровой", "корова"},
		{"антенной", "антенна"},
		{"колонной", "колонна"},
		{"берестой", "береста"},
		{"системой", "система"},
		{"тайной", "тайна"},
		{"охраной", "охрана"},
		{"катаной", "катана"},
		{"никой", "ника"},
		{"чусовой", "чусовая"},
		{"крыловой", "крылов"},
	} {
		if got := l.Word(tc.word); got != tc.want {
			t.Errorf("Word(%q) = %q, want %q", tc.word, got, tc.want)
		}
	}

	// General-language adverb "локально"
	an := l.Analyze("локально")
	if an.Lemma != "локально" || an.POS != "ADVB" || !an.InVocab || !an.Known {
		t.Errorf("Analyze(локально) = %+v, want lemma=локально pos=ADVB in_vocab=true known=true", an)
	}
	// Repaired *-ой -> *-ый adjectives must not carry stale/inferred NOUN tags (dict and override parity),
	// while valid ADJF/PRTF tail inference on *-ой -> *-ый remains intact (Astra P1-1).
	for _, w := range []string{"линзованной", "безремневой", "фибергласовой", "флокированной", "холоднокатанной"} {
		if aw := l.Analyze(w); aw.POS == "NOUN" {
			t.Errorf("Analyze(%q) must not have POS=NOUN: %+v", w, aw)
		}
	}
	for _, tc := range []struct {
		word    string
		wantPOS string
	}{
		{"восьмиступенчатой", "ADJF"},
		{"альгиновой", "ADJF"},
		{"светостабилизированной", "PRTF"},
	} {
		aw := l.Analyze(tc.word)
		if !aw.Known || aw.POS != tc.wantPOS {
			t.Errorf("Analyze(%q) = %+v, want known=true pos=%s", tc.word, aw, tc.wantPOS)
		}
	}
	ovAdjPath := filepath.Join(t.TempDir(), "ov_adj.tsv")
	if err := os.WriteFile(ovAdjPath, []byte("линзованной\tлинзованный\nвосьмиступенчатой\tвосьмиступенчатый\n"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	ovAdj, err := l.WithOverrides(ovAdjPath)
	if err != nil {
		t.Fatalf("WithOverrides: %v", err)
	}
	if aw := ovAdj.Analyze("линзованной"); aw.POS == "NOUN" {
		t.Errorf("override Analyze(линзованной) must not have POS=NOUN: %+v", aw)
	}
	if aw := ovAdj.Analyze("восьмиступенчатой"); !aw.Known || aw.POS != "ADJF" {
		t.Errorf("override Analyze(восьмиступенчатой) = %+v, want known=true pos=ADJF", aw)
	}

	// Demoted Geox alternatives remain explicitly inflectable when exposed via WordCandidates (Astra P1-3).
	for _, tc := range []struct {
		word  string
		lemma string
		kase  string
	}{
		{"вареной", "варена", "datv"},
		{"сумской", "сумский", "datv"},
	} {
		inf, ok := l.InflectWithOptions(tc.word, tc.kase, "", rulemma.InflectOptions{Lemma: tc.lemma})
		if !ok || inf == "" {
			t.Errorf("InflectWithOptions(%q, %q, lemma=%q) = (%q, %v), want ok=true", tc.word, tc.kase, tc.lemma, inf, ok)
		}
	}
}

func TestV083VinCodeDisambiguation(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	for _, tc := range []struct {
		in   string
		want string
	}{
		{"подобрать краску для автомобиля по вин коду", "подобрать краска для автомобиль по вин код"},
		{"вин код автомобиля", "вин код автомобиль"},
		{"проверка вин кода", "проверка вин код"},
		{"расшифровка по вин кодом", "расшифровка по вин код"},
		{"подобрать запчасти по вин номеру", "подобрать запчасть по вин номер"},
		{"вин номер кузова", "вин номер кузов"},
		{"вин-код автомобиля", "вин-код автомобиль"},
		{"подбор краски по вин-коду", "подбор краска по вин-код"},
		{"пробить по вин-номеру", "пробить по вин-номер"},
		// Counterexamples: wine meaning & clause separators preserved
		{"купить красное вино", "купить красный вино"},
		{"бокал для вина", "бокал для вина"},
		{"магазин вин", "магазин вино"},
		{"коллекция вин крыма", "коллекция вино крым"},
		{"дегустация вин", "дегустация вино"},
		{"красных вин, код 123", "красный вино код 123"},
		{"каталог вин; номер 5", "каталог вино номер 5"},
		{"каталог вин. Код указан", "каталог вино код указать"},
		{"каталог вин! Код", "каталог вино код"},
		{"каталог вин? Код", "каталог вино код"},
		{"каталог вин: код", "каталог вино код"},
		{"каталог вин\nкод", "каталог вино код"},
		{"каталог вин- код", "каталог вино код"},
		{"ВИН КОДУ", "вин код"},
	} {
		if got := l.LemmatizeString(tc.in); got != tc.want {
			t.Errorf("LemmatizeString(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	// Sentence-boundary guard also holds on LemmatizeAllWithStop and technical path (Astra P1-5).
	if lemT, lemK, _ := l.LemmatizeAllWithStop("каталог вин. Код указан", rulemma.DefaultKeyStopWords); lemT != "каталог вино код указать" || lemK != "вино каталог код указать" {
		t.Errorf("LemmatizeAllWithStop(каталог вин. Код указан) = (%q, %q)", lemT, lemK)
	}
	for _, s := range []string{"каталог вин. Код указан", "каталог вин: код", "каталог вин\nкод"} {
		if got := l.LemmatizeWithOptions(s, rulemma.TokenizerOptions{}); got != l.LemmatizeString(s) {
			t.Errorf("LemmatizeWithOptions(%q) = %q, want %q", s, got, l.LemmatizeString(s))
		}
	}

	// Hyphenated "вин-код" / "вин-номер" keep invariable first part in Analyze & Inflect (Astra P1-2).
	anVin := l.Analyze("вин-коду")
	if anVin.Lemma != "вин-код" || anVin.POS != "NOUN" || anVin.Gender != "masc" || anVin.Number != "sing" {
		t.Errorf("Analyze(вин-коду) = %+v, want lemma=вин-код NOUN masc sing", anVin)
	}
	if got, ok := l.Inflect("вин-код", "datv", "sing"); !ok || got != "вин-коду" {
		t.Errorf("Inflect(вин-код, datv, sing) = (%q, %v), want (вин-коду, true)", got, ok)
	}
	if got, ok := l.Inflect("вин-номер", "ablt", "sing"); !ok || got != "вин-номером" {
		t.Errorf("Inflect(вин-номер, ablt, sing) = (%q, %v), want (вин-номером, true)", got, ok)
	}

	// Technical profile path matches too (including clause separator guard and SplitHyphens)
	tech := rulemma.TokenizerOptions{}
	if got := l.LemmatizeWithOptions("подобрать краску для автомобиля по вин коду", tech); got != "подобрать краска для автомобиль по вин код" {
		t.Errorf("LemmatizeWithOptions(вин коду) = %q", got)
	}
	if got := l.LemmatizeWithOptions("красных вин, код 123", tech); got != "красный вино код 123" {
		t.Errorf("LemmatizeWithOptions(красных вин, код 123) = %q", got)
	}
	if got := l.LemmatizeWithOptions("подбор по вин-коду", rulemma.TokenizerOptions{SplitHyphens: true}); got != "подбор по вин код" {
		t.Errorf("LemmatizeWithOptions(вин-коду, SplitHyphens) = %q", got)
	}

	// Explicit user override must still win over the built-in bigram rule
	ovPath := filepath.Join(t.TempDir(), "ov.tsv")
	if err := os.WriteFile(ovPath, []byte("вин\tвино\n"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	ov, err := l.WithOverrides(ovPath)
	if err != nil {
		t.Fatalf("WithOverrides: %v", err)
	}
	if got := ov.LemmatizeString("по вин коду"); got != "по вино код" {
		t.Errorf("override must win on вин коду: got %q", got)
	}
	if got := ov.LemmatizeString("по вин-коду"); got != "по вино-код" {
		t.Errorf("override must win on вин-коду: got %q", got)
	}
}

func TestV083TechnicalUnitsAndCompactCodes(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	opts := rulemma.KeyOptions{
		Semantic: false,
		Profile:  "technical",
		Tokenizer: rulemma.TokenizerOptions{
			CompactCodes:        true,
			NormalizeHomoglyphs: true,
		},
	}

	for _, tc := range []struct {
		a    string
		b    string
		want string
	}{
		{"Водонагреватели DEXP 80 литров", "Водонагреватель DEXP 80 л", "80 dexp водонагреватель л"},
		{"Розетка 16 ампер", "Розетки 16 А", "16 а розетка"},
		{"Автомат DEXP 16 ампер", "Автомат DEXP 16 А", "16 dexp а автомат"},
		{"Автомат 16.5 ампер", "Автомат 16,5 А", "16.5 а автомат"},
		{"Аккумуляторные болгарки 21V", "Болгарка аккумуляторная 21 V", "21 v аккумуляторный болгарка"},
		{"Зарядка DEXP 65W", "Зарядка DEXP 65 W", "65 dexp w зарядка"},
		{"Батарея 3.7V", "Батарея 3,7 V", "3.7 v батарея"},
		{"Стульчики для кормления 3в1", "Стульчик 3 в 1 для кормления", "1 3 кормление стульчик"},
		{"Стульчик 3В1 для кормления", "Стульчик 3 в 1 для кормления", "1 3 кормление стульчик"},
		{"Мультитул DEXP 12в1", "Мультитул DEXP 12 в 1", "1 12 dexp мультитул"},
		{"7600XT видеокарта", "Видеокарты 7600 XT", "7600xt видеокарта"},
		{"7600-XT видеокарта", "Видеокарты 7600 XT", "7600xt видеокарта"},
		{"видеокарта rx 7600 xt 16 гб", "видеокарта rx7600xt 16 gb", "16 rx7600xt видеокарта гб"},
		{"rtx 4060 ti oc", "rtx 4060ti oc", "oc rtx4060ti"},
		{"rtx4060 ti", "rtx 4060 ti", "rtx4060ti"},
		{"rx 7600-xt", "rx-7600 xt", "rx7600xt"},
		{"rx-7600-xt", "rx 7600 xt", "rx7600xt"},
		{"3 в 1 А", "3 в 1 ампер", "1 3 а в"},
		{"16.5gb", "16,5 гб", "16.5 гб"},
		{"16 амперы", "16 А", "16 а"},
		{"кабель пв 12 м 220В", "кабель пв 12 м 220 В", "12 220 в кабель м пв"},
		{"реле ел 12 м 15 400в", "реле ел 12 м 15 400 в", "400 в ел12 м15 реле"},
	} {
		ga := l.KeyWithOptions(tc.a, opts)
		gb := l.KeyWithOptions(tc.b, opts)
		if ga != tc.want || gb != tc.want {
			t.Errorf("pair (%q, %q) = (%q, %q), want %q", tc.a, tc.b, ga, gb, tc.want)
		}
	}

	// Full Russian measurement unit prevents CompactCodes merge with preceding brand/prefix
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"чайник dexp 2000 ватт", "2000 dexp ватт чайник"},
		{"шуруповерт dexp 18 вольт", "18 dexp вольт шуруповерт"},
		{"гель nivea 750 миллилитров", "750 nivea гель миллилитр"},
		{"диск sony 256 гигабайт", "256 sony гигабайт диск"},
		{"диск dexp 80 гигабайтах", "80 dexp гигабайт диск"},
		{"диск dexp 80 гигабайты", "80 dexp гигабайт диск"},
		{"экран dexp 80 дюймах", "80 dexp дюйм экран"},
		{"карта 256/gb", "256 gb карта"},
		{"болгарка bosch 21v", "21 bosch v болгарка"},
		// Counterexamples: clauses, punctuation gaps, decimals, oil viscosity, brands, standards, apparel sizes, single digits
		{"видеокарта RX/7600-XT", "7600xt rx видеокарта"},
		{"видеокарта RX. 7600 XT", "7600xt rx видеокарта"},
		{"розетка 16. Ампер", "16 ампер розетка"},
		{"розетка 16/ампер", "16 ампер розетка"},
		{"видеокарта 7600/XT", "7600 xt видеокарта"},
		{"видеокарта 7600+XT", "7600 xt видеокарта"},
		{"видеокарта 7600. XT", "7600 xt видеокарта"},
		{"масло 5w-30", "5w-30 масло"},
		{"масло 5w30", "5w30 масло"},
		{"телевизор 55 lg", "55 lg телевизор"},
		{"ноутбук 15 hp", "15 hp ноутбук"},
		{"монитор 24 tv", "24 tv монитор"},
		{"куртка 52 xl", "52 xl куртка"},
		{"видеокарта 7600, xt", "7600 xt видеокарта"},
		{"розетка 16, ампер", "16 ампер розетка"},
		{"плата 5 xt", "5 xt плата"},
		{"версия 1.5 xt", "1.5 xt версия"},
		{"прибор 7600 xt 500", "7600 xt500 прибор"},
		{"код 100в1", "100в1 код"},
	} {
		if got := l.KeyWithOptions(tc.in, opts); got != tc.want {
			t.Errorf("KeyWithOptions(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// KeepWords and StopWords still apply to "ампер" before unit folding to "а"
	if got := l.KeyWithOptions("16 ампер", rulemma.KeyOptions{
		Profile:   "technical",
		KeepWords: map[string]struct{}{"ампер": {}},
	}); got != "16 ампер" {
		t.Errorf("KeepWords(ампер) = %q, want '16 ампер'", got)
	}
	if got := l.KeyWithOptions("16 ампер", rulemma.KeyOptions{
		Profile:   "technical",
		StopWords: map[string]struct{}{"ампер": {}},
	}); got != "16" {
		t.Errorf("StopWords(ампер) = %q, want '16'", got)
	}
	// GeneralKeyStopWords / explicit default preset must keep "16 ампер" == "16 А" symmetric
	for _, sw := range []map[string]struct{}{rulemma.GeneralKeyStopWords, rulemma.DefaultKeyStopWords} {
		o := rulemma.KeyOptions{Profile: "technical", StopWords: sw}
		if ga, gb := l.KeyWithOptions("Розетка 16 ампер", o), l.KeyWithOptions("Розетки 16 А", o); ga != "16 а розетка" || gb != "16 а розетка" {
			t.Errorf("StopWords preset broke ампер/А symmetry: got (%q, %q)", ga, gb)
		}
	}
	// LemmatizeWithOptions does not abbreviate "ампер" in surface output
	if got := l.LemmatizeWithOptions("розетка 16 ампер", rulemma.TokenizerOptions{}); got != "розетка 16 ампер" {
		t.Errorf("LemmatizeWithOptions(16 ампер) = %q", got)
	}
	// Default tokenizer keeps "3в1" untouched when SplitNumberUnit is off
	if got := l.LemmatizeString("стульчик 3в1"); got != "стульчик 3в1" {
		t.Errorf("LemmatizeString(стульчик 3в1) = %q", got)
	}
	// Nв1 splits "в" strictly as non-unit even before an electrical token ("3в1 а")
	toks31 := rulemma.TokenizeTechnical("3в1 2 а", rulemma.TokenizerOptions{SplitNumberUnit: true})
	if len(toks31) < 3 || toks31[0].Text != "3" || toks31[1].Text != "в" || toks31[1].IsTech || toks31[2].Text != "1" {
		t.Errorf("TokenizeTechnical('3в1 2 а') = %+v", toks31)
	}
}
