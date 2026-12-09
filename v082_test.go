package rulemma_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DimaKorshikov/rulemma"
)

func TestV082ModernParadigmsAndFemnPlurals(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Full inanimate paradigms replacing broken FakeDictionary / UnknownPrefix entries
	for _, tc := range []struct {
		word   string
		lemma  string
		gender string
		number string
	}{
		{"флизелин", "флизелин", "masc", "sing"},
		{"флизелина", "флизелин", "masc", "sing"},
		{"флизелину", "флизелин", "masc", "sing"},
		{"флизелином", "флизелин", "masc", "sing"},
		{"флизелине", "флизелин", "masc", "sing"},
		{"флизелинов", "флизелин", "masc", "plur"},
		{"трансформер", "трансформер", "masc", "sing"},
		{"трансформера", "трансформер", "masc", "sing"},
		{"трансформере", "трансформер", "masc", "sing"},
		{"трансформерами", "трансформер", "masc", "plur"},
		{"буддлеи", "буддлея", "femn", "both"},
		{"катальпы", "катальпа", "femn", "both"},
		{"кордилины", "кордилина", "femn", "both"},
		{"пилеи", "пилея", "femn", "both"},
		{"хойи", "хойя", "femn", "both"},
	} {
		info := l.Analyze(tc.word)
		if info.Lemma != tc.lemma || !info.Known || !info.InVocab || info.POS != "NOUN" {
			t.Errorf("Analyze(%q) = %+v, want lemma=%q pos=NOUN known=true in_vocab=true", tc.word, info, tc.lemma)
		}
		if info.Gender != tc.gender {
			t.Errorf("Analyze(%q).Gender = %q, want %q", tc.word, info.Gender, tc.gender)
		}
		if info.Number != tc.number {
			t.Errorf("Analyze(%q).Number = %q, want %q", tc.word, info.Number, tc.number)
		}
	}

	if got := strings.Join(l.Lemmatize("обои черные винил на флизелине"), " "); got != "обои черный винил на флизелин" {
		t.Errorf("Lemmatize phrase = %q, want %q", got, "обои черный винил на флизелин")
	}
	if got := l.AgreeNumber(5, "флизелин"); got != "5 флизелинов" {
		t.Errorf("AgreeNumber(5, флизелин) = %q, want %q", got, "5 флизелинов")
	}
	if got := l.AgreeNumber(5, "трансформер"); got != "5 трансформеров" {
		t.Errorf("AgreeNumber(5, трансформер) = %q, want %q", got, "5 трансформеров")
	}
	if got := l.AgreeNumber(5, "катальпа"); got != "5 катальп" {
		t.Errorf("AgreeNumber(5, катальпа) = %q, want %q", got, "5 катальп")
	}
	// skip_forms guard: standalone "хой" must stay intact
	if got := l.Word("хой"); got != "хой" {
		t.Errorf("Word(хой) = %q, want %q", got, "хой")
	}
	if got := l.AgreeNumber(5, "хойя"); got != "5 хой" {
		t.Errorf("AgreeNumber(5, хойя) = %q, want %q", got, "5 хой")
	}

	// Build-time rules c4 / c5 / c6 across non-OpenCorpora feminine nouns
	for _, tc := range [][2]string{
		{"фунчозы", "фунчоза"},
		{"фитостены", "фитостена"},
		{"приспособы", "приспособа"},
		{"кран-буксы", "кран-букса"},
		{"астильбы", "астильба"},
		{"диффенбахии", "диффенбахия"},
		{"стевии", "стевия"},
		{"тилапии", "тилапия"},
		{"калатеи", "калатея"},
		{"эхинацеи", "эхинацея"},
		{"питахайи", "питахайя"},
		{"бровекто", "бровекто"},
	} {
		if got := l.Word(tc[0]); got != tc[1] {
			t.Errorf("Word(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}

	// Audit P1-2: gender and AgreeNumber consistency between singular and plural feminine nouns
	for _, tc := range []struct {
		sg    string
		pl    string
		agree string
		vocab bool
	}{
		{"кран-букса", "кран-буксы", "5 кран-букс", true},
		{"приспособа", "приспособы", "5 приспособ", true},
		{"калимба", "калимбы", "5 калимб", true},
		{"дицентра", "дицентры", "5 дицентр", false},
		{"королла", "короллы", "5 королл", false},
		{"минерва", "минервы", "5 минерв", false},
		{"монарда", "монарды", "5 монард", false},
		{"амла", "амлы", "5 амл", false},
		{"вейгела", "вейгелы", "5 вейгел", false},
		{"рокла", "роклы", "5 рокл", false},
		{"мория", "мории", "5 морий", false},
		{"икея", "икеи", "5 икей", false},
		{"калатея", "калатеи", "5 калатей", false},
		{"эхинацея", "эхинацеи", "5 эхинацей", false},
		{"питахайя", "питахайи", "5 питахай", false},
		{"диаскорея", "диаскореи", "5 диаскорей", false},
		{"немофила", "немофилы", "5 немофил", false},
		{"хамонера", "хамонеры", "5 хамонер", false},
		{"цефалофора", "цефалофоры", "5 цефалофор", false},
	} {
		for _, form := range []string{tc.sg, tc.pl} {
			info := l.Analyze(form)
			if info.Lemma != tc.sg || info.POS != "NOUN" || info.Gender != "femn" || info.Sgtm {
				t.Errorf("Analyze(%q) = {Lemma:%q POS:%q Gender:%q Sgtm:%v}, want Lemma=%q POS=NOUN Gender=femn Sgtm=false", form, info.Lemma, info.POS, info.Gender, info.Sgtm, tc.sg)
			}
			if tc.vocab && (!info.InVocab || !info.Known) {
				t.Errorf("Analyze(%q) expected InVocab && Known, got %+v", form, info)
			}
			if got := l.AgreeNumber(5, form); got != tc.agree {
				t.Errorf("AgreeNumber(5, %q) = %q, want %q", form, got, tc.agree)
			}
		}
	}

	// Counterexample: pure OOV past feminine verb and short 4-rune -а word without attested plural stay uninflected
	for _, w := range []string{"задеплоила", "абвг"} {
		if got := l.AgreeNumber(5, w); got != "5 "+w {
			t.Errorf("AgreeNumber(5, %q) = %q, want unchanged", w, got)
		}
	}
	// Counterexample (audit P2): SourceOverride -а lemma does NOT activate SourceDict-only dictFemnEnd suppression
	ovLem, err := l.WithOverridesMap(map[string]string{"псевдоцентра": "псевдоцентра"})
	if err != nil {
		t.Fatalf("WithOverridesMap: %v", err)
	}
	if info := ovLem.Analyze("псевдоцентра"); info.Gender != "masc" {
		t.Errorf("override-sourced псевдоцентра Gender = %q, want masc (tail центра)", info.Gender)
	}
}

func TestV082FataDisambiguationAndCoreLexicon(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	for _, w := range []string{"фата", "фаты", "фату", "фате", "фатой", "фатам", "фатами", "фатах"} {
		info := l.Analyze(w)
		if info.Lemma != "фата" || !info.Known || !info.InVocab || info.POS != "NOUN" || info.Gender != "femn" {
			t.Errorf("Analyze(%q) = %+v, want lemma=фата pos=NOUN gender=femn known=true in_vocab=true", w, info)
		}
	}
	// Alternate archaic candidate "фат" stays exposed in homonym forms, and base "фат" stays "фат"
	infoFaty := l.Analyze("фаты")
	hasAltFat := false
	for _, c := range infoFaty.Candidates {
		if c.Lemma == "фат" && c.POS == "NOUN" {
			hasAltFat = true
		}
	}
	if !hasAltFat {
		t.Errorf("Analyze(фаты).Candidates = %+v, want alternate lemma=фат", infoFaty.Candidates)
	}
	if got := l.Word("фат"); got != "фат" {
		t.Errorf("Word(фат) = %q, want фат", got)
	}

	// Completed past short passive participles (PRTS,past) & general-language OpenCorpora additions
	for _, tc := range []struct {
		word  string
		lemma string
		pos   string
	}{
		{"оснащен", "оснастить", "PRTS"},
		{"оснащена", "оснастить", "PRTS"},
		{"оснащено", "оснастить", "PRTS"},
		{"оснащены", "оснастить", "PRTS"},
		{"интегрирован", "интегрировать", "PRTS"},
		{"интегрирована", "интегрировать", "PRTS"},
		{"интегрировано", "интегрировать", "PRTS"},
		{"интегрированы", "интегрировать", "PRTS"},
		{"заодно", "заодно", "ADVB"},
		{"нововведение", "нововведение", "NOUN"},
		{"нововведений", "нововведение", "NOUN"},
		{"нововведениям", "нововведение", "NOUN"},
		{"подхватить", "подхватить", "INFN"},
		{"подхватил", "подхватить", "VERB"},
		{"подхватила", "подхватить", "VERB"},
		{"подхватили", "подхватить", "VERB"},
		{"подхватит", "подхватить", "VERB"},
	} {
		info := l.Analyze(tc.word)
		if info.Lemma != tc.lemma || info.POS != tc.pos || !info.Known || !info.InVocab {
			t.Errorf("Analyze(%q) = %+v, want lemma=%q pos=%q known=true in_vocab=true", tc.word, info, tc.lemma, tc.pos)
		}
	}

	// True contextual homonyms remain untouched in base public dictionary
	for _, tc := range [][2]string{
		{"еду", "еда"},
		{"примера", "пример"},
		{"вину", "вина"},
		{"троя", "троить"},
	} {
		if got := l.Word(tc[0]); got != tc[1] {
			t.Errorf("Word(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}

	// Audit P1-1: PRTS/ADJS homographs must NOT be forced to verb lemmas by supplement_prts_past_forms
	if got := strings.Join(l.Lemmatize("министерство намерено продолжить работу"), " "); got == "министерство намерить продолжить работа" {
		t.Errorf("Lemmatize unexpectedly folded ADJS homograph намерено -> намерить: %q", got)
	}
	for _, tc := range [][2]string{
		{"намерено", "намерить"},
		{"обязано", "обязать"},
		{"избран", "избрать"},
		{"положены", "положить"},
		{"принята", "принять"},
		{"варен", "варить"},
	} {
		if got := l.Word(tc[0]); got == tc[1] {
			t.Errorf("Word(%q) = %q, must not fold ambiguous PRTS/ADJS homograph into verb", tc[0], got)
		}
	}
}

func TestV082InterfixShortParticipleGuard(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// OOV short passive participles in -ована must NOT be split across interfix -о- into "вана" (gen of "ван")
	for _, w := range []string{
		"оптимизирована",
		"реализована",
		"модернизирована",
		"синхронизирована",
		"сбалансирована",
		"сертифицирована",
		"автоматизирована",
	} {
		info := l.Analyze(w)
		if info.POS == "NOUN" {
			t.Errorf("Analyze(%q) misclassified short participle as NOUN: %+v", w, info)
		}
		if got := l.AgreeNumber(5, w); got != "5 "+w {
			t.Errorf("AgreeNumber(5, %q) = %q, want unchanged", w, got)
		}
	}

	// Real interfix compound nouns continue to inflect normally
	for _, tc := range [][2]string{
		{"флягодержатель", "5 флягодержателей"},
		{"гофролист", "5 гофролистов"},
		{"агроволокно", "агроволокна"},
		{"пулелейка", "5 пулелеек"},
	} {
		if tc[1][0] == '5' {
			if got := l.AgreeNumber(5, tc[0]); got != tc[1] {
				t.Errorf("AgreeNumber(5, %q) = %q, want %q", tc[0], got, tc[1])
			}
		} else {
			if got, ok := l.Inflect(tc[0], "gent", "sing"); !ok || got != tc[1] {
				t.Errorf("Inflect(%q, gent, sing) = (%q, %v), want (%q, true)", tc[0], got, ok, tc[1])
			}
		}
	}
}

func TestV082FallbackSuffixEyaYya(t *testing.T) {
	dir := t.TempDir()
	lemmas := "" +
		"тестомея\tтестомея\n" +
		"лицея\tлицея\n" +
		"лицей\tлицей\n" +
		"фея\tфея\n" +
		"урея\tурея\n" +
		"туйя\tтуйя\n" +
		"тестойя\tтестойя\n" +
		"тестой\tтестой\n" +
		"мурайя\tмурайя\n"
	if err := os.WriteFile(filepath.Join(dir, "lemmas.tsv"), []byte(lemmas), 0o600); err != nil {
		t.Fatalf("write lemmas: %v", err)
	}
	l, err := rulemma.Load(dir)
	if err != nil {
		t.Fatalf("Load temp dir: %v", err)
	}
	for _, tc := range [][2]string{
		{"тестомеи", "тестомея"}, // stem len 7 >= 4, no тестомей
		{"лицеи", "лицеи"},       // blocked by canonical лицей
		{"феи", "феи"},           // len 3 < 5 global fallbackSuffix threshold
		{"уреи", "уреи"},         // len 4 < 5 (guards archaic урей)
		{"туйи", "туйи"},         // len 4 < 5 global fallbackSuffix threshold
		{"мурайи", "мурайя"},     // stem len 5 >= 4, no мурай
		{"тестойи", "тестойи"},   // blocked by canonical тестой
	} {
		if got := l.Word(tc[0]); got != tc[1] {
			t.Errorf("Word(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
}
