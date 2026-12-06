package rulemma

import (
	"reflect"
	"testing"
)

func TestV070BatchMethodsAndDictFixes(t *testing.T) {
	lem, err := Load("data")
	if err != nil {
		t.Fatalf("Load(data): %v", err)
	}

	// 1. Batch methods: exact 1-to-1 parity with single-word methods (including empty strings, homonyms, OOV, duplicates)
	sample := []string{"", "пил", "зимние", "стали", "гастроемкости", "выпасти", "zzz_unknown_token", "малярный", "пар", "пил", "  "}
	gotAnalyze := lem.AnalyzeBatch(sample)
	if len(gotAnalyze) != len(sample) {
		t.Fatalf("AnalyzeBatch len=%d, want %d", len(gotAnalyze), len(sample))
	}
	for i, w := range sample {
		want := lem.Analyze(w)
		if !reflect.DeepEqual(gotAnalyze[i], want) {
			t.Errorf("AnalyzeBatch[%d](%q) = %+v, want %+v", i, w, gotAnalyze[i], want)
		}
	}

	gotCands := lem.WordCandidatesBatch(sample)
	if len(gotCands) != len(sample) {
		t.Fatalf("WordCandidatesBatch len=%d, want %d", len(gotCands), len(sample))
	}
	for i, w := range sample {
		if gotCands[i] == nil {
			t.Errorf("WordCandidatesBatch[%d](%q) returned nil slice, want non-nil empty slice", i, w)
		}
		want := lem.WordCandidates(w)
		if want == nil {
			want = []Candidate{}
		}
		if !reflect.DeepEqual(gotCands[i], want) {
			t.Errorf("WordCandidatesBatch[%d](%q) = %+v, want %+v", i, w, gotCands[i], want)
		}
	}

	gotAdj := lem.AdjToNounBatch(sample)
	if len(gotAdj) != len(sample) {
		t.Fatalf("AdjToNounBatch len=%d, want %d", len(gotAdj), len(sample))
	}
	for i, w := range sample {
		wn, wm := lem.AdjToNoun(w)
		want := AdjToNounResult{Noun: wn, Matched: wm}
		if gotAdj[i] != want {
			t.Errorf("AdjToNounBatch[%d](%q) = %+v, want %+v", i, w, gotAdj[i], want)
		}
	}

	// Empty batch & nil/zero receiver safety
	if res := lem.AnalyzeBatch(nil); res == nil || len(res) != 0 {
		t.Errorf("AnalyzeBatch(nil) = %#v, want empty non-nil slice", res)
	}
	if res := lem.WordCandidatesBatch([]string{}); res == nil || len(res) != 0 {
		t.Errorf("WordCandidatesBatch([]) = %#v, want empty non-nil slice", res)
	}
	if res := lem.AdjToNounBatch(nil); res == nil || len(res) != 0 {
		t.Errorf("AdjToNounBatch(nil) = %#v, want empty non-nil slice", res)
	}
	var zero Lemmatizer
	if res := zero.AnalyzeBatch([]string{"тест"}); len(res) != 1 || res[0].Source != SourceOOV {
		t.Errorf("zero.AnalyzeBatch unexpected: %+v", res)
	}
	if res := zero.WordCandidatesBatch([]string{"тест"}); len(res) != 1 || res[0] == nil || len(res[0]) != 0 {
		t.Errorf("zero.WordCandidatesBatch unexpected: %+v", res)
	}
	if res := zero.AdjToNounBatch([]string{"зимний"}); len(res) != 1 || res[0].Matched {
		t.Errorf("zero.AdjToNounBatch unexpected: %+v", res)
	}

	// 2. Systemic fix for indirect forms of types.tsv.gz (no longer forced to nomn, sing)
	if !lem.PrepGoverns("о", "гастроемкости") {
		t.Errorf("PrepGoverns('о', 'гастроемкости') = false, want true")
	}
	if !lem.PrepGoverns("для", "гастроемкости") {
		t.Errorf("PrepGoverns('для', 'гастроемкости') = false, want true")
	}
	if !lem.PrepGoverns("с", "алкотестером") {
		t.Errorf("PrepGoverns('с', 'алкотестером') = false, want true")
	}
	if info := lem.Analyze("алкотестером"); info.HasNomnNoun || info.Number != "sing" {
		t.Errorf("Analyze('алкотестером') = %+v, want non-nomn sing", info)
	}
	if !lem.PrepGoverns("в", "алькантаре") {
		t.Errorf("PrepGoverns('в', 'алькантаре') = false, want true")
	}
	if info := lem.Analyze("алькантаре"); info.HasNomnNoun {
		t.Errorf("Analyze('алькантаре') should not be nominative: %+v", info)
	}
	if !lem.PrepGoverns("с", "берушами") {
		t.Errorf("PrepGoverns('с', 'берушами') = false, want true")
	}
	if !lem.PrepGoverns("для", "беговела") {
		t.Errorf("PrepGoverns('для', 'беговела') = false, want true")
	}
	if !lem.PrepGoverns("для", "подсачка") {
		t.Errorf("PrepGoverns('для', 'подсачка') = false, want true")
	}
	if !lem.PrepGoverns("для", "подступенка") {
		t.Errorf("PrepGoverns('для', 'подступенка') = false, want true")
	}
	if info := lem.Analyze("антикражные"); info.POS != "ADJF" {
		t.Errorf("Analyze('антикражные').POS = %q, want ADJF", info.POS)
	}
	if !lem.PrepGoverns("для", "сверел") {
		t.Errorf("PrepGoverns('для', 'сверел') = false, want true")
	}
	if info := lem.Analyze("втирки"); !info.Known || info.Gender != "femn" {
		t.Errorf("Analyze('втирки') = %+v, want known femn", info)
	}

	// 3. Unambiguous OpenCorpora -и infinitives guarded against fallbackSuffix (-и -> -ь/-а/-я/"")
	for _, inf := range []string{"выпасти", "запасти", "упасти", "попасти", "нейти"} {
		w, src := lem.LookupWord(inf)
		if w != inf || src != SourceDict {
			t.Errorf("LookupWord(%q) = (%q, %q), want (%q, %q)", inf, w, src, inf, SourceDict)
		}
		if info := lem.Analyze(inf); info.POS != "INFN" || !info.Known {
			t.Errorf("Analyze(%q) = %+v, want known INFN", inf, info)
		}
	}
	// Contrastive: 3rd-declension -сть nouns keep normal fallback/dict lemmatization
	for form, want := range map[string]string{
		"радости":        "радость",
		"гастроемкости":  "гастроемкость",
		"крепости":       "крепость",
	} {
		if got := lem.Word(form); got != want {
			t.Errorf("Word(%q) = %q, want %q", form, got, want)
		}
	}

	// 4. General-language forms & abbreviations from live feedback
	if got := lem.Word("вничью"); got != "вничью" {
		t.Errorf("Word('вничью') = %q, want 'вничью'", got)
	}
	if info := lem.Analyze("вничью"); !info.Known || info.POS != "ADVB" {
		t.Errorf("Analyze('вничью') = %+v, want known ADVB", info)
	}
	for _, f := range []string{"двухсот", "двумстам", "двумястами", "двухстах"} {
		if got := lem.Word(f); got != "двести" {
			t.Errorf("Word(%q) = %q, want 'двести'", f, got)
		}
		if info := lem.Analyze(f); !info.Known || info.POS != "NUMR" {
			t.Errorf("Analyze(%q) = %+v, want known NUMR", f, info)
		}
	}
	if info := lem.Analyze("произошедшего"); !info.Known || info.POS != "PRTF" {
		t.Errorf("Analyze('произошедшего') = %+v, want known PRTF", info)
	}
	if got := lem.Word("произошедшего"); got != "произошедший" {
		t.Errorf("Word('произошедшего') = %q, want 'произошедший'", got)
	}
	if info := lem.Analyze("цум"); !info.Known || info.POS != "NOUN" || info.Gender != "masc" {
		t.Errorf("Analyze('цум') = %+v, want known NOUN masc", info)
	}
	if got := lem.Word("цуме"); got != "цум" {
		t.Errorf("Word('цуме') = %q, want 'цум'", got)
	}
	if info := lem.Analyze("крс"); !info.Known || info.POS != "NOUN" || info.Gender != "masc" || !info.Fixd {
		t.Errorf("Analyze('крс') = %+v, want known Fixd NOUN masc", info)
	}
	if info := lem.Analyze("мма"); !info.Known || info.POS != "NOUN" || !info.Fixd {
		t.Errorf("Analyze('мма') = %+v, want known Fixd NOUN", info)
	}

	// 5. adj_noun semantic-drift fix: малярный != маляр
	if noun, ok := lem.AdjToNoun("малярный"); ok || noun != "малярный" {
		t.Errorf("AdjToNoun('малярный') = (%q, %v), want ('малярный', false)", noun, ok)
	}
	if lem.SemanticKey("малярный скотч") == lem.SemanticKey("скотч для маляра") {
		t.Errorf("SemanticKey('малярный скотч') must not collide with 'скотч для маляра'")
	}

	// 6. CompactCodes multi-segment model codes with single-letter modifier ("реле ел 12 м 15")
	ccOpts := KeyOptions{
		Semantic: true,
		Tokenizer: TokenizerOptions{
			NormalizeHomoglyphs: true,
			SplitNumberUnit:     true,
			CompactCodes:        true,
		},
	}
	if got := lem.KeyWithOptions("реле ел 12 м 15", ccOpts); got != "ел12 м15 реле" {
		t.Errorf("KeyWithOptions('реле ел 12 м 15', compact) = %q, want 'ел12 м15 реле'", got)
	}
	// Contrastive: real unit before another number+unit or counted noun MUST NOT merge into a model code
	if got := lem.KeyWithOptions("кабель пв 12 м 220 в", ccOpts); got != "12 220 в кабель м пв" {
		t.Errorf("KeyWithOptions('кабель пв 12 м 220 в', compact) = %q, want '12 220 в кабель м пв'", got)
	}
	if got := lem.KeyWithOptions("qrevo 5 л", ccOpts); got != "5 qrevo л" {
		t.Errorf("KeyWithOptions('qrevo 5 л', compact) = %q, want '5 qrevo л'", got)
	}
	if got := lem.KeyWithOptions("qrevo 5 л 2 фильтра", ccOpts); got != "2 5 qrevo л фильтр" {
		t.Errorf("KeyWithOptions('qrevo 5 л 2 фильтра', compact) = %q, want '2 5 qrevo л фильтр'", got)
	}
	if got := lem.KeyWithOptions("кабель пв 12 м 2 жилы", ccOpts); got != "12 2 жила кабель м пв" {
		t.Errorf("KeyWithOptions('кабель пв 12 м 2 жилы', compact) = %q, want '12 2 жила кабель м пв'", got)
	}
	if got := lem.KeyWithOptions("бак 5 л 2 фильтра", ccOpts); got != "2 5 бак л фильтр" {
		t.Errorf("KeyWithOptions('бак 5 л 2 фильтра', compact) = %q, want '2 5 бак л фильтр'", got)
	}
	if got := lem.KeyWithOptions("реле ел 12 м 15 400в", ccOpts); got != "400 в ел12 м15 реле" {
		t.Errorf("KeyWithOptions('реле ел 12 м 15 400в', compact) = %q, want '400 в ел12 м15 реле'", got)
	}
	if got := lem.KeyWithOptions("реле ел 12 м 15 т 3", ccOpts); got != "ел12 м15 реле т3" {
		t.Errorf("KeyWithOptions('реле ел 12 м 15 т 3', compact) = %q, want 'ел12 м15 реле т3'", got)
	}

	// 7. Typed-nil (*Lemmatizer)(nil) safety on heuristic words ("учиться")
	var nilLem *Lemmatizer
	nilInfo := nilLem.Analyze("учиться")
	if nilInfo.Word != "учиться" || nilInfo.Lemma != "учиться" || nilInfo.Source != SourceOOV || nilInfo.Known {
		t.Errorf("(*Lemmatizer)(nil).Analyze('учиться') = %+v, want OOV without panic", nilInfo)
	}
	if res := nilLem.AnalyzeBatch([]string{"учиться", "стали", ""}); len(res) != 3 || res[0].Source != SourceOOV || res[2].Word != "" {
		t.Errorf("(*Lemmatizer)(nil).AnalyzeBatch unexpected: %+v", res)
	}
	if res := nilLem.WordCandidatesBatch([]string{"учиться", ""}); len(res) != 2 || res[0] == nil || len(res[0]) != 0 {
		t.Errorf("(*Lemmatizer)(nil).WordCandidatesBatch unexpected: %+v", res)
	}
	if res := nilLem.AdjToNounBatch([]string{"зимний", ""}); len(res) != 2 || res[0].Matched {
		t.Errorf("(*Lemmatizer)(nil).AdjToNounBatch unexpected: %+v", res)
	}
}

func TestV070PreposedNounModifiersInflect(t *testing.T) {
	lem, err := Load("data")
	if err != nil {
		t.Fatalf("Load(data): %v", err)
	}

	cases := []struct {
		phrase, cs, num, want string
	}{
		// Reported cases (spaced & hyphenated)
		{"блютуз колонка", "nomn", "plur", "блютуз колонки"},
		{"блютуз колонка", "gent", "plur", "блютуз колонок"},
		{"блютуз колонка", "gent", "sing", "блютуз колонки"},
		{"блютуз колонки", "gent", "plur", "блютуз колонок"},
		{"блютуз-колонка", "nomn", "plur", "блютуз-колонки"},
		{"блютуз-колонка", "gent", "plur", "блютуз-колонок"},
		{"блютус колонка", "nomn", "plur", "блютус колонки"},
		{"беспроводная блютуз колонка", "nomn", "plur", "беспроводные блютуз колонки"},
		{"беспроводная блютуз колонка", "gent", "sing", "беспроводной блютуз колонки"},
		{"мини блютуз колонка", "nomn", "plur", "мини блютуз колонки"},
		{"блютуз мини колонка", "nomn", "plur", "блютуз мини колонки"},
		{"степ платформа", "nomn", "plur", "степ платформы"},
		{"степ платформа", "gent", "plur", "степ платформ"},
		{"степ платформы", "gent", "plur", "степ платформ"},
		{"степ-платформа", "nomn", "plur", "степ-платформы"},
		{"черная степ платформа", "nomn", "plur", "черные степ платформы"},
		// Related declinable analytical modifiers & Fixd "селфи"
		{"фитнес браслет", "nomn", "plur", "фитнес браслеты"},
		{"онлайн касса", "nomn", "plur", "онлайн кассы"},
		{"онлайн кассы", "gent", "plur", "онлайн касс"},
		{"сплит система", "nomn", "plur", "сплит системы"},
		{"сплит системы", "gent", "plur", "сплит систем"},
		{"экспресс доставка", "nomn", "plur", "экспресс доставки"},
		{"вайфай роутер", "nomn", "plur", "вайфай роутеры"},
		{"вайфай-роутер", "nomn", "plur", "вайфай-роутеры"},
		{"селфи палка", "nomn", "plur", "селфи палки"},
		{"селфи штативы", "gent", "plur", "селфи штативов"},
		{"селфи-палка", "nomn", "plur", "селфи-палки"},
		{"штрих код", "nomn", "plur", "штрих коды"},
		{"штрих-коды", "gent", "plur", "штрихкодов"},
		{"штрих принтеры", "gent", "plur", "штрих принтеров"},
		{"бизнес план", "nomn", "plur", "бизнес планы"},
		{"бизнес планы", "gent", "plur", "бизнес планов"},
		{"интернет магазин", "nomn", "plur", "интернет магазины"},
		{"интернет магазины", "gent", "plur", "интернет магазинов"},
		{"офис менеджер", "nomn", "plur", "офис менеджеры"},
		{"спорт зал", "nomn", "plur", "спорт залы"},
		{"дизель генератор", "nomn", "plur", "дизель генераторы"},
		{"гриль сковорода", "nomn", "plur", "гриль сковороды"},
		// Standalone declinable modifiers must still decline normally
		{"блютуз", "gent", "sing", "блютуза"},
		{"степ", "ablt", "sing", "степом"},
		{"интернет", "loct", "sing", "интернете"},
		// Contrastive: possessive / dependent genitive tails MUST keep left noun as head
		{"блютуз телефона", "nomn", "plur", "блютузы телефона"},
		{"степ танцора", "nomn", "plur", "степы танцора"},
		{"офис компании", "nomn", "plur", "офисы компании"},
		{"бизнес директора", "nomn", "plur", "бизнесы директора"},
		{"интернет компании", "gent", "sing", "интернета компании"},
		{"дизель трактора", "nomn", "plur", "дизели трактора"},
		{"спорт страны", "gent", "sing", "спорта страны"},
		{"фильтр воды", "nomn", "plur", "фильтры воды"},
		// Explicit ё in "Стёп" must not trigger "степ" modifier
		{"Стёп платформа", "nomn", "plur", "Стёпы платформа"},
	}
	for _, tc := range cases {
		got, ok := lem.InflectPhrase(tc.phrase, tc.cs, tc.num)
		if !ok || got != tc.want {
			t.Errorf("InflectPhrase(%q, %q, %q) = (%q, %v), want (%q, true)", tc.phrase, tc.cs, tc.num, got, ok, tc.want)
		}
	}

	if got := lem.AgreeNumber(5, "блютуз колонка"); got != "5 блютуз колонок" {
		t.Errorf("AgreeNumber(5, 'блютуз колонка') = %q, want '5 блютуз колонок'", got)
	}
	if got := lem.AgreeNumber(2, "степ платформа"); got != "2 степ платформы" {
		t.Errorf("AgreeNumber(2, 'степ платформа') = %q, want '2 степ платформы'", got)
	}
	if got := lem.AgreeNumber(5, "штрих код"); got != "5 штрих кодов" {
		t.Errorf("AgreeNumber(5, 'штрих код') = %q, want '5 штрих кодов'", got)
	}
	if got := lem.AgreeNumber(5, "штрих картины"); got != "5 штрихов картины" {
		t.Errorf("AgreeNumber(5, 'штрих картины') = %q, want '5 штрихов картины'", got)
	}
	if got := lem.AgreeNumber(5, "селфи палка"); got != "5 селфи палок" {
		t.Errorf("AgreeNumber(5, 'селфи палка') = %q, want '5 селфи палок'", got)
	}
	if got := lem.AgreeNumber(5, "селфи девушки"); got != "5 селфи девушки" {
		t.Errorf("AgreeNumber(5, 'селфи девушки') = %q, want '5 селфи девушки'", got)
	}
	if got := lem.AgreeNumber(5, "фото девушки"); got != "5 фото девушки" {
		t.Errorf("AgreeNumber(5, 'фото девушки') = %q, want '5 фото девушки'", got)
	}
}

func TestV070BareSteelAndGenPlurGovernorDisambiguation(t *testing.T) {
	lem, err := Load("data")
	if err != nil {
		t.Fatalf("Load(data): %v", err)
	}

	// 1. Prepositionless metallurgical adjective + "стали" -> "сталь"
	steelCases := []struct {
		in, want string
	}{
		{"нержавеющей стали", "нержавеющий сталь"},
		{"Нержавеющей стали", "нержавеющий сталь"},
		{"труба нержавеющей стали", "труба нержавеющий сталь"},
		{"труба из нержавеющей стали", "труба из нержавеющий сталь"},
		{"шплинт из нержавеющей стали", "шплинт из нержавеющий сталь"},
		{"лист оцинкованной стали 2 мм", "лист оцинкованный сталь 2 мм"},
		{"резка углеродистой стали", "резка углеродистый сталь"},
		{"сварка легированной стали", "сварка легированный сталь"},
		{"марка инструментальной стали", "марка инструментальный сталь"},
		{"прокат листовой стали", "прокат листовой сталь"},
		{"серьги хирургической стали купить", "серьга хирургический сталь купить"},
		{"нож медицинской стали", "нож медицинский сталь"},
		{"прокат чёрной стали", "прокат черный сталь"},
		{"заготовка закалённой стали", "заготовка закаленный сталь"},
		{"нержавеющей прочной стали", "нержавеющий прочный сталь"},
		{"из нержавеющей прочной стали делать ножи", "из нержавеющий прочный сталь делать нож"},
		// Contrastive guards: standalone, phase-verb + imperfective infinitive, broad adjectives, incompatible prep
		{"стали", "стать"},
		{"они стали работать", "они стать работать"},
		{"больной стали давать таблетки", "больной стать давать таблетка"},
		{"в хирургической стали оперировать", "в хирургический стать оперировать"},
		{"медицинской стали проверять", "медицинский стать проверять"},
		{"под нержавеющей стали", "под нержавеющий стать"},
		{"после зимы российской стали дороги хуже", "после зима российский стать дорога плохой"},
	}
	for _, tc := range steelCases {
		if got := lem.LemmatizeString(tc.in); got != tc.want {
			t.Errorf("LemmatizeString(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Technical mode across IsTech boundary ("лист 304 нержавеющей стали")
	techOpts := KeyOptions{
		Semantic: false,
		Tokenizer: TokenizerOptions{
			NormalizeHomoglyphs: true,
			SplitNumberUnit:     true,
		},
	}
	if got := lem.KeyWithOptions("лист 304 нержавеющей стали", techOpts); got != "304 лист нержавеющий сталь" {
		t.Errorf("KeyWithOptions('лист 304 нержавеющей стали', tech) = %q, want '304 лист нержавеющий сталь'", got)
	}

	// 2. Genitive-plural homonyms after inanimate container/quantifier/maintenance nouns
	govCases := []struct {
		in, want string
	}{
		{"продувочный пистолет с комплектом сопел", "продувочный пистолет с комплект сопло"},
		{"комплект сменных сопел для газовой плиты", "комплект сменный сопло для газовый плита"},
		{"набор запасных латунных сопел", "набор запасной латунный сопло"},
		{"2 комплекта сопел", "2 комплект сопло"},
		{"чистка сопел принтера", "чистка сопло принтер"},
		{"игла для прочистки сопел", "игла для прочистка сопло"},
		{"после промывки сопел двигатель заработал", "после промывка сопло двигатель заработать"},
		{"после промывки сменных сопел", "после промывка сменный сопло"},
		{"в комплекте сопел", "в комплект сопло"},
		{"диаметр сопел", "диаметр сопло"},
		{"пара пил по дереву", "пара пила по дерево"},
		{"заточка дисковых пил", "заточка дисковый пила"},
		{"станок для заточки пил", "станок для заточка пила"},
		{"набор пил по дереву", "набор пила по дерево"},
		{"количество медных жил", "количество медный жила"},
		{"пара медных жил", "пара медный жила"},
		{"пара жил кабеля", "пара жила кабель"},
		{"сечение жил кабеля", "сечение жила кабель"},
		{"пара весел для лодки", "пара весло для лодка"},
		{"купить пару весел", "купить пара весло"},
		{"замена седел клапанов", "замена седло клапан"},
		{"инструмент для замены седел", "инструмент для замена седло"},
		// Contrastive guards: verb/ADJS usage, arbitrary modifier chains, oblique forms & excluded homonyms
		{"сопел", "сопеть"},
		{"он тихо сопел во сне", "он тихо сопеть в сон"},
		{"он много пил", "он много пить"},
		{"он мало сопел", "он мало сопеть"},
		{"он пару пил", "он пара пить"},
		{"после промывки пил воду", "после промывка пить вода"},
		{"после быстрой промывки пил воду", "после быстрый промывка пить вода"},
		{"он после каждой такой промывки пил воду", "он после каждый такой промывка пить вода"},
		{"он после каждой такой длительной повторной промывки пил воду", "он после каждый такой длительный повторный промывка пить вода"},
		{"в ходе промывки пил воду", "в ход промывка пить вода"},
		{"при чистке пил чай", "при чистка пить чай"},
		{"после заточки пил чай", "после заточка пить чай"},
		{"после замены дежурных пил воду", "после замена дежурный пить вода"},
		{"гость с набором пил кофе", "гость с набор пить кофе"},
		{"турист с упаковкой пил сок", "турист с упаковка пить сок"},
		{"он без пары жил много лет", "он без пара жить много год"},
		{"он без своей пары жил", "он без свой пара жить"},
		{"он с парой жил в Москве", "он с пара жить в москва"},
		{"он на пару жил с братом", "он на пара жить с брат"},
		{"он с парой весел", "он с пара веселый"},
		{"он после замены весел", "он после замена веселый"},
		{"он после его срочной полной замены весел", "он после он срочный полный замена веселый"},
		{"он после замены седел", "он после замена седеть"},
		{"мастер чисткой жил", "мастер чистка жить"},
		{"мастер ремонтом жил", "мастер ремонт жить"},
		{"чехол сел идеально", "чехол сесть идеально"},
		{"комплект начал дорожать", "комплект начать дорожать"},
		{"я набор дам завтра", "я набор дать завтра"},
		{"партия примет решение", "партия принять решение"},
	}
	for _, tc := range govCases {
		if got := lem.LemmatizeString(tc.in); got != tc.want {
			t.Errorf("LemmatizeString(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
