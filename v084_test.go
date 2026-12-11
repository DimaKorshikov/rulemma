package rulemma_test

import (
	"strings"
	"testing"

	"github.com/DimaKorshikov/rulemma"
)

func TestV084NonIdempotentNeutAdjectives(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Phrases with oblique substantivized neuter adjectives
	phraseCases := []struct {
		in   string
		want string
	}{
		{"подушки кузова уаз буханка старого образца", "подушка кузов уаз буханка старый образец"},
		{"срок годности пластыря кордового холодного", "срок годность пластырь кордовый холодный"},
		{"кран горячего водоснабжения", "кран горячий водоснабжение"},
		{"сковорода с тефлоновым покрытием", "сковорода с тефлоновый покрытие"},
		{"насос для частного дома", "насос для частный дом"},
		{"масло с аргановым экстрактом", "масло с аргановый экстракт"},
		{"итоги прошлого года", "итог прошлый год"},
		{"в основном режиме", "в основной режим"},
	}
	for _, tc := range phraseCases {
		if got := strings.Join(l.Lemmatize(tc.in), " "); got != tc.want {
			t.Errorf("Lemmatize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Fixed oblique/plural neuter substantivized adjective forms must match their canonical adjective lemma and be idempotent.
	adjCases := []struct {
		word    string
		want    string
		wantAlt string // optional preserved secondary candidate lemma
	}{
		{"старого", "старый", "старое"},
		{"холодного", "холодный", "холодное"},
		{"горячего", "горячий", "горячее"},
		{"горячем", "горячий", "горячее"},
		{"горючего", "горючий", "горючее"},
		{"горючем", "горючий", "горючее"},
		{"заливного", "заливной", "заливное"},
		{"заливным", "заливной", "заливное"},
		{"кратным", "кратный", "кратное"},
		{"малого", "малый", "малое"},
		{"малым", "малый", "малое"},
		{"наружного", "наружный", "наружное"},
		{"наружном", "наружный", "наружное"},
		{"наружным", "наружный", "наружное"},
		{"наружными", "наружный", "наружное"},
		{"основном", "основной", "основное"},
		{"прочего", "прочий", "прочее"},
		{"прочем", "прочий", "прочее"},
		{"прошедшем", "прошедший", "прошедшее"},
		{"прошедших", "прошедший", "прошедшее"},
		{"прошлого", "прошлый", "прошлое"},
		{"прошлому", "прошлый", "прошлое"},
		{"прошлым", "прошлый", "прошлое"},
		{"прошлыми", "прошлый", "прошлое"},
		{"сладкого", "сладкий", "сладкое"},
		{"сладкому", "сладкий", "сладкое"},
		{"сладкими", "сладкий", "сладкое"},
		{"среднего", "средний", "среднее"},
		{"среднем", "средний", "среднее"},
		{"частного", "частный", "частное"},
		{"чужого", "чужой", "чужое"},
		{"аргановым", "аргановый", ""},
		{"тефлоновым", "тефлоновый", ""},
		{"тефлоновых", "тефлоновый", ""},
	}
	for _, tc := range adjCases {
		got := l.Word(tc.word)
		if got != tc.want {
			t.Errorf("Word(%q) = %q, want %q", tc.word, got, tc.want)
		}
		if again := l.Word(got); again != got {
			t.Errorf("Word not idempotent: %q -> %q -> %q", tc.word, got, again)
		}
		if tc.wantAlt != "" {
			an := l.Analyze(tc.word)
			if an.Lemma != tc.want || !an.Known || !an.InVocab {
				t.Errorf("Analyze(%q) = %+v, want lemma=%q known=true in_vocab=true", tc.word, an, tc.want)
			}
			foundAlt := false
			for _, c := range an.Candidates {
				if c.Lemma == tc.wantAlt {
					foundAlt = true
					break
				}
			}
			if !foundAlt {
				t.Errorf("Analyze(%q).Candidates = %+v, want preserved alt lemma %q", tc.word, an.Candidates, tc.wantAlt)
			}
		}
	}

	// Verify ADJF primary POS on reported and same-lemma-homonym tokens.
	for _, w := range []string{"старого", "холодного", "основном", "малого"} {
		if an := l.Analyze(w); an.POS != "ADJF" {
			t.Errorf("Analyze(%q).POS = %q, want ADJF", w, an.POS)
		}
	}
	// Ensure малого keeps both NOUN alternatives (малый/NOUN and малое/NOUN) alongside primary малый/ADJF.
	anMalogo := l.Analyze("малого")
	hasMalyiNoun, hasMaloeNoun := false, false
	for _, c := range anMalogo.Candidates {
		if c.Lemma == "малый" && c.POS == "NOUN" {
			hasMalyiNoun = true
		}
		if c.Lemma == "малое" && c.POS == "NOUN" {
			hasMaloeNoun = true
		}
	}
	if !hasMalyiNoun || !hasMaloeNoun {
		t.Errorf("Analyze(малого).Candidates = %+v, want both малый/NOUN and малое/NOUN preserved", anMalogo.Candidates)
	}

	// Unified stressed -ой lemma family for основной while preserving основный as a known dict form & alt candidate.
	for _, form := range []string{
		"основной", "основный", "основная", "основное", "основные",
		"основного", "основному", "основном", "основную",
		"основным", "основными", "основных",
	} {
		if got := l.Word(form); got != "основной" {
			t.Errorf("Word(%q) = %q, want основной", form, got)
		}
	}
	anOsnOld := l.Analyze("основный")
	if anOsnOld.Lemma != "основной" || anOsnOld.POS != "ADJF" || anOsnOld.Source != rulemma.SourceDict || !anOsnOld.InVocab || !anOsnOld.Known {
		t.Errorf("Analyze(основный) = %+v, want lemma=основной pos=ADJF source=dict in_vocab=true known=true", anOsnOld)
	}
	anOsnFemn := l.Analyze("основная")
	hasOsnAlt := false
	for _, c := range anOsnFemn.Candidates {
		if c.Lemma == "основный" && c.POS == "ADJF" {
			hasOsnAlt = true
			break
		}
	}
	if !hasOsnAlt {
		t.Errorf("Analyze(основная).Candidates = %+v, want candidate основный/ADJF", anOsnFemn.Candidates)
	}
	if res, ok := l.InflectWithOptions("основная", "datv", "sing", rulemma.InflectOptions{Lemma: "основный"}); !ok || res != "основной" {
		t.Errorf("InflectWithOptions(основная, datv, sing, lemma=основный) = (%q, %v), want (основной, true)", res, ok)
	}
	if res, ok := l.InflectWithOptions("основная", "nomn", "sing", rulemma.InflectOptions{Lemma: "основный"}); !ok || res != "основная" {
		t.Errorf("InflectWithOptions(основная, nomn, sing, lemma=основный) = (%q, %v), want (основная, true)", res, ok)
	}
	if res, ok := l.InflectWithOptions("основного", "nomn", "sing", rulemma.InflectOptions{Lemma: "основный"}); !ok || res != "основный" {
		t.Errorf("InflectWithOptions(основного, nomn, sing, lemma=основный) = (%q, %v), want (основный, true)", res, ok)
	}

	// Counterexamples: standalone substantivized neuter nouns and Geox toponyms remain intact.
	keepCases := []struct {
		word string
		want string
	}{
		{"мороженого", "мороженое"},
		{"мороженым", "мороженое"},
		{"пирожного", "пирожное"},
		{"пирожные", "пирожное"},
		{"животного", "животное"},
		{"животных", "животное"},
		{"насекомого", "насекомое"},
		{"насекомых", "насекомое"},
		{"шампанского", "шампанское"},
		{"шампанским", "шампанское"},
		{"спиртного", "спиртное"},
		{"будущего", "будущее"},
		{"будущем", "будущее"},
		{"целого", "целое"},
		{"целом", "целое"},
		{"слабительным", "слабительное"},
		{"отрадном", "отрадное"},
		{"раменском", "раменское"},
		{"усолья-сибирского", "усолье-сибирское"},
	}
	for _, tc := range keepCases {
		if got := l.Word(tc.word); got != tc.want {
			t.Errorf("counterexample Word(%q) = %q, want %q", tc.word, got, tc.want)
		}
	}

	// Preserved neuter noun paradigms stay explicitly inflectable to exact nominative neuter forms via InflectOptions.
	for _, tc := range []struct {
		word  string
		lemma string
		want  string
	}{
		{"старого", "старое", "старое"},
		{"холодного", "холодное", "холодное"},
		{"горячего", "горячее", "горячее"},
		{"прошлого", "прошлое", "прошлое"},
		{"основном", "основное", "основное"},
	} {
		res, ok := l.InflectWithOptions(tc.word, "nomn", "sing", rulemma.InflectOptions{Lemma: tc.lemma})
		if !ok || res != tc.want {
			t.Errorf("InflectWithOptions(%q, nomn, sing, lemma=%q) = (%q, %v), want (%q, true)", tc.word, tc.lemma, res, ok, tc.want)
		}
	}
}

func TestV084OrdinalAndVerbCoverage(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	for _, form := range []string{
		"третий", "третьего", "третьему", "третьим", "третьем",
		"третья", "третьей", "третью", "третье", "третьи", "третьих", "третьими",
	} {
		an := l.Analyze(form)
		if an.Lemma != "третий" || an.POS != "ADJF" || !an.InVocab || !an.Known || an.Source != rulemma.SourceDict {
			t.Errorf("Analyze(%q) = %+v, want lemma=третий pos=ADJF source=dict in_vocab=true known=true", form, an)
		}
	}

	inf := l.Analyze("прогонять")
	if inf.Lemma != "прогонять" || inf.POS != "INFN" || !inf.InVocab || !inf.Known || inf.Source != rulemma.SourceDict {
		t.Errorf("Analyze(прогонять) = %+v, want lemma=прогонять pos=INFN source=dict in_vocab=true known=true", inf)
	}
	for _, form := range []string{
		"прогоняю", "прогоняешь", "прогоняет", "прогоняем", "прогоняете", "прогоняют",
		"прогонял", "прогоняла", "прогоняло", "прогоняли",
	} {
		an := l.Analyze(form)
		if an.Lemma != "прогонять" || an.POS != "VERB" || !an.InVocab || !an.Known || an.Source != rulemma.SourceDict {
			t.Errorf("Analyze(%q) = %+v, want lemma=прогонять pos=VERB source=dict in_vocab=true known=true", form, an)
		}
	}
}
