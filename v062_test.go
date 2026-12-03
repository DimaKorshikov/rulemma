package rulemma_test

import (
	"bufio"
	"compress/gzip"
	"os"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/DimaKorshikov/rulemma"
)

func TestV062CountingHomonymAndInflectOptions(t *testing.T) {
	lem := mustLoadTest(t)

	// 1. Default AgreeNumber for "55 пар" counting homonym vs masculine "водяной пар"
	agreeCases := []struct {
		n      float64
		phrase string
		want   string
	}{
		{55, "пар", "55 пар"},
		{5, "пар", "5 пар"},
		{0, "пар", "0 пар"},
		{11, "пар", "11 пар"},
		{55, "Пар", "55 Пар"},
		{55, "новых пар", "55 новых пар"},
		{55, "пар обуви", "55 пар обуви"},
		{55, "красных пар носков", "55 красных пар носков"},
		{55, "пара", "55 пар"},
		{55, "водяной пар", "55 водяных паров"},
		{55, "горячий пар", "55 горячих паров"},
		// Zero regressions on other masc nouns with femn alt_lemma homonyms
		{5, "аналитик", "5 аналитиков"},
		{5, "чек", "5 чеков"},
		{5, "тест", "5 тестов"},
		{5, "график", "5 графиков"},
		{5, "носок", "5 носков"},
		{5, "гвоздик", "5 гвоздиков"},
		{5, "душ", "5 душей"},
	}
	for _, tc := range agreeCases {
		if got := lem.AgreeNumber(tc.n, tc.phrase); got != tc.want {
			t.Errorf("AgreeNumber(%v, %q) = %q, want %q", tc.n, tc.phrase, got, tc.want)
		}
	}

	// 2. Explicit InflectOptions (Lemma / Gender) on AgreeNumberWithOptions
	agreeOptCases := []struct {
		n      float64
		phrase string
		opts   rulemma.InflectOptions
		want   string
	}{
		{55, "пар", rulemma.InflectOptions{Lemma: "пара"}, "55 пар"},
		{55, "пар", rulemma.InflectOptions{Gender: "femn"}, "55 пар"},
		{55, "пар", rulemma.InflectOptions{Lemma: "пар"}, "55 паров"},
		{55, "пар", rulemma.InflectOptions{Gender: "masc"}, "55 паров"},
		{2, "пар", rulemma.InflectOptions{Lemma: "пара"}, "2 пары"},
		{2, "пар", rulemma.InflectOptions{Gender: "femn"}, "2 пары"},
		{1, "пар", rulemma.InflectOptions{Lemma: "пара"}, "1 пара"},
		{1, "пар", rulemma.InflectOptions{Gender: "femn"}, "1 пара"},
		{2, "новых пар", rulemma.InflectOptions{Gender: "femn"}, "2 новые пары"},
		{2, "новых пар", rulemma.InflectOptions{Lemma: "пара"}, "2 новые пары"},
		{55, "душ", rulemma.InflectOptions{Lemma: "душа"}, "55 душ"},
		{55, "душ", rulemma.InflectOptions{Gender: "femn"}, "55 душ"},
		{55, "гвоздик", rulemma.InflectOptions{Gender: "femn"}, "55 гвоздик"},
		{55, "гвоздик", rulemma.InflectOptions{Gender: "masc"}, "55 гвоздиков"},
		// Invalid or incompatible options degrade safely without mangling (P1-1, P1-2)
		{5, "стол", rulemma.InflectOptions{Gender: "femn"}, "5 стол"},
		{5, "новый стол", rulemma.InflectOptions{Lemma: "кошка"}, "5 новый стол"},
		{5, "пар", rulemma.InflectOptions{Gender: "invalid"}, "5 пар"},
		{5, "киловатт-час", rulemma.InflectOptions{Gender: "masc"}, "5 киловатт-часов"},
		{5, "киловатт-час", rulemma.InflectOptions{Gender: "femn"}, "5 киловатт-час"},
		{5, "USB-кабель", rulemma.InflectOptions{Gender: "masc"}, "5 USB-кабелей"},
		{5, "сплит-система", rulemma.InflectOptions{Gender: "femn"}, "5 сплит-систем"},
		{5, "квазидонгл", rulemma.InflectOptions{Gender: "masc"}, "5 квазидонглов"},
		// Explicit disambiguation for "пар" across number buckets & modifiers (P2-2)
		{55, "водяных пар", rulemma.InflectOptions{Gender: "masc"}, "55 водяных паров"},
		{2, "пар обуви", rulemma.InflectOptions{Gender: "femn"}, "2 пары обуви"},
	}
	for _, tc := range agreeOptCases {
		if got := lem.AgreeNumberWithOptions(tc.n, tc.phrase, tc.opts); got != tc.want {
			t.Errorf("AgreeNumberWithOptions(%v, %q, %+v) = %q, want %q", tc.n, tc.phrase, tc.opts, got, tc.want)
		}
	}

	// 3. InflectWithOptions & InflectPhraseWithOptions
	inflectOptCases := []struct {
		word   string
		cas    string
		num    string
		opts   rulemma.InflectOptions
		want   string
		wantOK bool
	}{
		{"пар", "gent", "plur", rulemma.InflectOptions{}, "паров", true},
		{"пар", "gent", "plur", rulemma.InflectOptions{Lemma: "пара"}, "пар", true},
		{"пар", "gent", "plur", rulemma.InflectOptions{Gender: "femn"}, "пар", true},
		{"пар", "nomn", "sing", rulemma.InflectOptions{Gender: "femn"}, "пара", true},
		{"пар", "gent", "sing", rulemma.InflectOptions{Lemma: "пара"}, "пары", true},
		{"пар", "datv", "", rulemma.InflectOptions{Lemma: "пара"}, "парам", true},
		{"пар", "gent", "plur", rulemma.InflectOptions{Lemma: "пар"}, "паров", true},
		{"пар", "gent", "plur", rulemma.InflectOptions{Gender: "masc"}, "паров", true},
		{"грейс", "gent", "sing", rulemma.InflectOptions{}, "грейса", true},
		{"грейс", "gent", "sing", rulemma.InflectOptions{Gender: "masc"}, "грейса", true},
		{"грейс", "gent", "sing", rulemma.InflectOptions{Gender: "femn"}, "грейс", true},
		{"грейс", "ablt", "sing", rulemma.InflectOptions{Lemma: "грейс", Gender: "femn"}, "грейс", true},
		{"красный", "gent", "sing", rulemma.InflectOptions{Gender: "femn"}, "красной", true},
		// Contradictory, foreign-lemma, or invalid constraints must return ok=false (P1-1)
		{"пар", "gent", "plur", rulemma.InflectOptions{Lemma: "пар", Gender: "femn"}, "пар", false},
		{"стол", "gent", "sing", rulemma.InflectOptions{Gender: "femn"}, "стол", false},
		{"стол", "gent", "", rulemma.InflectOptions{Lemma: "кошка"}, "стол", false},
		{"стол", "gent", "", rulemma.InflectOptions{Lemma: "зззххх"}, "стол", false},
		{"пар", "gent", "plur", rulemma.InflectOptions{Gender: "unknown"}, "пар", false},
		// Compound, hyphenated, and productive words with matching vs conflicting gender (P1-2)
		{"киловатт-час", "gent", "sing", rulemma.InflectOptions{Gender: "masc"}, "киловатт-часа", true},
		{"киловатт-час", "gent", "sing", rulemma.InflectOptions{Gender: "femn"}, "киловатт-час", false},
		{"USB-кабель", "gent", "sing", rulemma.InflectOptions{Gender: "masc"}, "USB-кабеля", true},
		{"USB-кабель", "gent", "sing", rulemma.InflectOptions{Gender: "femn"}, "USB-кабель", false},
		{"сплит-система", "gent", "sing", rulemma.InflectOptions{Gender: "femn"}, "сплит-системы", true},
		{"сплит-система", "gent", "sing", rulemma.InflectOptions{Gender: "masc"}, "сплит-система", false},
		{"квазидонгл", "gent", "sing", rulemma.InflectOptions{Gender: "masc"}, "квазидонгла", true},
		{"квазидонгл", "gent", "sing", rulemma.InflectOptions{Gender: "femn"}, "квазидонгл", false},
		// Explicit lemma on inflected compound words must preserve original number and exact prefix casing (Pass 2 P1)
		{"USB-кабелей", "datv", "", rulemma.InflectOptions{Lemma: "USB-кабель"}, "USB-кабелям", true},
		{"USB-кабелей", "datv", "sing", rulemma.InflectOptions{Lemma: "USB-кабель"}, "USB-кабелю", true},
		{"киловатт-часов", "datv", "", rulemma.InflectOptions{Lemma: "киловатт-час"}, "киловатт-часам", true},
		{"квазидонглов", "datv", "", rulemma.InflectOptions{Lemma: "квазидонгл"}, "квазидонглам", true},
	}
	for _, tc := range inflectOptCases {
		got, ok := lem.InflectWithOptions(tc.word, tc.cas, tc.num, tc.opts)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("InflectWithOptions(%q, %q, %q, %+v) = (%q, %v), want (%q, %v)",
				tc.word, tc.cas, tc.num, tc.opts, got, ok, tc.want, tc.wantOK)
		}
	}

	phraseCases := []struct {
		phrase string
		cas    string
		num    string
		opts   rulemma.InflectOptions
		want   string
		wantOK bool
	}{
		{"новые пар", "gent", "plur", rulemma.InflectOptions{Lemma: "пара"}, "новых пар", true},
		{"новый пар", "accs", "sing", rulemma.InflectOptions{Gender: "femn"}, "новую пару", true},
		{"новый пар", "nomn", "sing", rulemma.InflectOptions{Lemma: "пара"}, "новая пара", true},
		{"водяной пар", "gent", "plur", rulemma.InflectOptions{Gender: "masc"}, "водяных паров", true},
		{"новый USB-кабель", "gent", "sing", rulemma.InflectOptions{Gender: "masc"}, "нового USB-кабеля", true},
		{"новая сплит-система", "gent", "sing", rulemma.InflectOptions{Gender: "femn"}, "новой сплит-системы", true},
		{"новый стол", "gent", "sing", rulemma.InflectOptions{Gender: "femn"}, "новый стол", false},
		{"новый стол", "gent", "", rulemma.InflectOptions{Lemma: "зззххх"}, "новый стол", false},
		{"новый стол", "gent", "", rulemma.InflectOptions{Lemma: "кошка"}, "новый стол", false},
		{"новый красивый", "gent", "", rulemma.InflectOptions{Lemma: "кошка"}, "новый красивый", false},
		// Headless phrases must not partially mutate when opts.Lemma rejects one of the adjectives (Pass 2 P1-1)
		{"яркая красная", "gent", "", rulemma.InflectOptions{Lemma: "красный"}, "яркая красная", false},
		{"яркая красная", "gent", "", rulemma.InflectOptions{Gender: "femn"}, "яркой красной", true},
		{"красная LG", "gent", "", rulemma.InflectOptions{Lemma: "красный"}, "красной LG", true},
	}
	for _, tc := range phraseCases {
		got, ok := lem.InflectPhraseWithOptions(tc.phrase, tc.cas, tc.num, tc.opts)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("InflectPhraseWithOptions(%q, %q, %q, %+v) = (%q, %v), want (%q, %v)",
				tc.phrase, tc.cas, tc.num, tc.opts, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestV062AnalyzeInVocabGraceAndYoFlags(t *testing.T) {
	lem := mustLoadTest(t)

	// 1. "донгл": full declinable NOUN, masc, inan + InVocab=true, Known=true
	dongle := lem.Analyze("донгл")
	if !dongle.InVocab || !dongle.Known || dongle.Source != rulemma.SourceDict || dongle.POS != "NOUN" || dongle.Gender != "masc" || dongle.Animacy != "inan" {
		t.Errorf("Analyze(донгл) = %+v", dongle)
	}
	if got, ok := lem.Inflect("донгл", "gent", "plur"); !ok || got != "донглов" {
		t.Errorf("Inflect(донгл, gent, plur) = (%q, %v), want (донглов, true)", got, ok)
	}
	if got := lem.Word("донглов"); got != "донгл" {
		t.Errorf("Word(донглов) = %q, want донгл", got)
	}

	// 1b. InVocab=true even when morph.tsv.gz is absent (preserving Known=false contract)
	fsys := fstest.MapFS{
		"lemmas.tsv": &fstest.MapFile{Data: []byte("кроссовки\tкроссовок\n")},
	}
	minimalLem, err := rulemma.LoadFS(fsys, rulemma.Options{})
	if err != nil {
		t.Fatalf("LoadFS minimal: %v", err)
	}
	minInfo := minimalLem.Analyze("кроссовки")
	if !minInfo.InVocab || minInfo.Known || minInfo.Source != rulemma.SourceDict {
		t.Errorf("minimal Analyze(кроссовки) expected InVocab=true, Known=false, Source=dict; got %+v", minInfo)
	}
	oovInfo := lem.Analyze("абракадабра999")
	if oovInfo.InVocab || oovInfo.Known || oovInfo.Source != rulemma.SourceOOV {
		t.Errorf("Analyze(OOV) expected InVocab=false, Known=false, Source=oov; got %+v", oovInfo)
	}

	// 2. "грейс": primary masculine financial noun + preserved feminine proper-name homonym
	grace := lem.Analyze("грейс")
	if !grace.InVocab || !grace.Known || grace.POS != "NOUN" || grace.Gender != "masc" || grace.Animacy != "inan" || grace.Fixd || !grace.IsHomonym {
		t.Errorf("Analyze(грейс) expected masc inan declinable homonym, got %+v", grace)
	}
	hasMasc, hasFemn := false, false
	for _, c := range grace.Candidates {
		if c.Lemma == "грейс" && c.POS == "NOUN" && c.Gender == "masc" {
			hasMasc = true
		}
		if c.Lemma == "грейс" && c.POS == "NOUN" && c.Gender == "femn" {
			hasFemn = true
		}
	}
	if !hasMasc || !hasFemn {
		t.Errorf("Analyze(грейс) expected both masc and femn NOUN candidates, got %+v", grace.Candidates)
	}
	// P1-3: verify data/alt_lemmas.tsv.gz stays strictly 3-field (lemma:POS:mask6) for v0.3..v0.6.1 compatibility
	f, err := os.Open("data/alt_lemmas.tsv.gz")
	if err != nil {
		t.Fatalf("open data/alt_lemmas.tsv.gz: %v", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip data/alt_lemmas.tsv.gz: %v", err)
	}
	defer gz.Close()
	foundGraceRow, foundGraceGender := false, false
	sc := bufio.NewScanner(gz)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#G\tгрейс\t") {
			foundGraceGender = true
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			continue
		}
		for _, cand := range strings.Split(parts[1], "|") {
			cparts := strings.Split(cand, ":")
			if len(cparts) != 3 {
				t.Fatalf("alt_lemmas row %q has non-3-field candidate %q (breaks v0.3..v0.6.1 compatibility)", parts[0], cand)
			}
			if _, err := strconv.ParseUint(cparts[2], 16, 8); err != nil {
				t.Fatalf("alt_lemmas row %q candidate %q invalid hex mask: %v", parts[0], cand, err)
			}
		}
		if parts[0] == "грейс" {
			foundGraceRow = true
		}
	}
	if !foundGraceRow || !foundGraceGender {
		t.Errorf("alt_lemmas.tsv.gz missing expected грейс row (%v) or #G metadata (%v)", foundGraceRow, foundGraceGender)
	}
	if !lem.PrepGoverns("у", "грейс") {
		t.Errorf("PrepGoverns(у, грейс) = false, want true (femn Name homonym)")
	}
	for _, form := range []string{"грейса", "грейсу", "грейсом", "грейсе", "грейсы", "грейсов"} {
		fi := lem.Analyze(form)
		if !fi.InVocab || !fi.Known || fi.Lemma != "грейс" || fi.POS != "NOUN" || fi.Gender != "masc" {
			t.Errorf("Analyze(%q) = %+v, want lemma=грейс NOUN masc", form, fi)
		}
	}
	if got := lem.AgreeNumber(5, "грейс"); got != "5 грейсов" {
		t.Errorf("AgreeNumber(5, грейс) = %q, want 5 грейсов", got)
	}

	// 3. Dictionary 'ё' flags: HasYo & YoAmbiguous
	yoCases := []struct {
		word     string
		hasYo    bool
		yoAmbig  bool
	}{
		// Ambiguous е/ё homographs (unsafe for context-free yo-ification)
		{"сложенный", true, true},
		{"сложённый", true, true},
		{"сложенным", true, true},
		{"небо", true, true},
		{"все", true, true},
		{"всем", true, true},
		{"мел", true, true},
		{"совершенный", true, true},
		{"передохнем", true, true},
		{"узнаем", true, true},
		{"берет", true, true},
		{"села", true, true},
		{"осел", true, true},
		{"ведро", true, true},
		{"колеса", true, true},
		{"четвертую", true, true},
		{"беленного", true, true},
		// Unambiguous canonical 'ё' words
		{"елка", true, false},
		{"ёлка", true, false},
		{"ежик", true, false},
		{"щетка", true, false},
		{"лед", true, false},
		{"мед", true, false},
		{"черный", true, false},
		{"черному", true, false},
		{"желтый", true, false},
		{"зеленый", true, false},
		{"самолет", true, false},
		{"ребенок", true, false},
		{"счет", true, false},
		{"прием", true, false},
		// Words without 'ё' (and compounds must not inherit spurious 'ё' flags from a standalone tail)
		{"дом", false, false},
		{"книга", false, false},
		{"грейс", false, false},
		{"донгл", false, false},
		{"мини-мел", false, false},
	}
	for _, tc := range yoCases {
		info := lem.Analyze(tc.word)
		if info.HasYo != tc.hasYo || info.YoAmbiguous != tc.yoAmbig {
			t.Errorf("Analyze(%q) HasYo=%v YoAmbiguous=%v, want HasYo=%v YoAmbiguous=%v",
				tc.word, info.HasYo, info.YoAmbiguous, tc.hasYo, tc.yoAmbig)
		}
	}
}

func TestV062ModernGeneralLexicon(t *testing.T) {
	lem := mustLoadTest(t)

	// Verified modern general-language Russian lexemes (public lexicon, full paradigms)
	wordChecks := []struct {
		form  string
		lemma string
		pos   string
	}{
		// Nouns (both ритейлер and ретейлер are independent valid norms — must not rewrite each other)
		{"ритейлер", "ритейлер", "NOUN"},
		{"ритейлеры", "ритейлер", "NOUN"},
		{"ритейлеров", "ритейлер", "NOUN"},
		{"ретейлер", "ретейлер", "NOUN"},
		{"ретейлеры", "ретейлер", "NOUN"},
		{"ретейлеров", "ретейлер", "NOUN"},
		{"даркстор", "даркстор", "NOUN"},
		{"дарксторы", "даркстор", "NOUN"},
		{"дарксторов", "даркстор", "NOUN"},
		{"вентзазор", "вентзазор", "NOUN"},
		{"вентзазора", "вентзазор", "NOUN"},
		{"вентзазоров", "вентзазор", "NOUN"},
		{"рассинхронизация", "рассинхронизация", "NOUN"},
		{"рассинхронизации", "рассинхронизация", "NOUN"},
		{"рассинхронизаций", "рассинхронизация", "NOUN"},
		// Adjectives & full participles
		{"фитинговый", "фитинговый", "ADJF"},
		{"фитинговых", "фитинговый", "ADJF"},
		{"фитинговая", "фитинговый", "ADJF"},
		{"акционный", "акционный", "ADJF"},
		{"акционных", "акционный", "ADJF"},
		{"акционная", "акционный", "ADJF"},
		{"стриминговый", "стриминговый", "ADJF"},
		{"стриминговых", "стриминговый", "ADJF"},
		{"стриминговая", "стриминговый", "ADJF"},
		{"предзаполненный", "предзаполненный", "PRTF"},
		{"предзаполненных", "предзаполненный", "PRTF"},
		{"предзаполненная", "предзаполненный", "PRTF"},
		{"задвоенный", "задвоенный", "PRTF"},
		{"задвоенных", "задвоенный", "PRTF"},
		// Verbs & short participles
		{"задвоить", "задвоить", "INFN"},
		{"задвоили", "задвоить", "VERB"},
		{"задвоит", "задвоить", "VERB"},
		{"задвоен", "задвоить", "PRTS"},
		{"задвоиться", "задвоиться", "INFN"},
		{"задвоился", "задвоиться", "VERB"},
		{"задвоилась", "задвоиться", "VERB"},
		{"задвоились", "задвоиться", "VERB"},
		{"предзаполнить", "предзаполнить", "INFN"},
		{"предзаполнит", "предзаполнить", "VERB"},
		{"предзаполнен", "предзаполнить", "PRTS"},
	}
	for _, tc := range wordChecks {
		info := lem.Analyze(tc.form)
		if !info.InVocab || !info.Known || info.Source != rulemma.SourceDict || info.Lemma != tc.lemma || info.POS != tc.pos {
			t.Errorf("Analyze(%q) = {InVocab:%v Known:%v Source:%q Lemma:%q POS:%q}, want {true true dict %q %q}",
				tc.form, info.InVocab, info.Known, info.Source, info.Lemma, info.POS, tc.lemma, tc.pos)
		}
	}

	// Inflection & agreement for new nouns & adjectives
	if got, ok := lem.Inflect("ритейлер", "accs", "plur"); !ok || got != "ритейлеров" {
		t.Errorf("Inflect(ритейлер, accs, plur) = (%q, %v), want (ритейлеров, true)", got, ok)
	}
	if got, ok := lem.Inflect("ретейлер", "accs", "plur"); !ok || got != "ретейлеров" {
		t.Errorf("Inflect(ретейлер, accs, plur) = (%q, %v), want (ретейлеров, true)", got, ok)
	}
	if got, ok := lem.InflectPhrase("стриминговый сервис", "gent", "plur"); !ok || got != "стриминговых сервисов" {
		t.Errorf("InflectPhrase(стриминговый сервис, gent, plur) = (%q, %v)", got, ok)
	}
	if got, ok := lem.InflectPhrase("акционный товар", "gent", "plur"); !ok || got != "акционных товаров" {
		t.Errorf("InflectPhrase(акционный товар, gent, plur) = (%q, %v)", got, ok)
	}
	if got, ok := lem.InflectPhrase("фитинговое соединение", "gent", "plur"); !ok || got != "фитинговых соединений" {
		t.Errorf("InflectPhrase(фитинговое соединение, gent, plur) = (%q, %v)", got, ok)
	}
	if got, ok := lem.Inflect("предзаполненный", "gent", "plur"); !ok || got != "предзаполненных" {
		t.Errorf("Inflect(предзаполненный, gent, plur) = (%q, %v)", got, ok)
	}
	if got, ok := lem.Inflect("задвоенный", "gent", "plur"); !ok || got != "задвоенных" {
		t.Errorf("Inflect(задвоенный, gent, plur) = (%q, %v)", got, ok)
	}
	if got := lem.AgreeNumber(5, "даркстор"); got != "5 дарксторов" {
		t.Errorf("AgreeNumber(5, даркстор) = %q, want 5 дарксторов", got)
	}
	if got := lem.AgreeNumber(2, "вентзазор"); got != "2 вентзазора" {
		t.Errorf("AgreeNumber(2, вентзазор) = %q, want 2 вентзазора", got)
	}
}
