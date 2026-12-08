package rulemma_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DimaKorshikov/rulemma"
)

func TestV081ShortAdjectivesAndGuards(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Curated short adjectives (ADJS) directly in dictionary
	for _, tc := range []struct {
		word   string
		lemma  string
		gender string
		number string
	}{
		{"активны", "активный", "", "plur"},
		{"активен", "активный", "masc", "sing"},
		{"активна", "активный", "femn", "sing"},
		{"эффективны", "эффективный", "", "plur"},
		{"надежен", "надежный", "masc", "sing"},
		{"компактна", "компактный", "femn", "sing"},
		{"прочны", "прочный", "", "plur"},
	} {
		info := l.Analyze(tc.word)
		if info.Lemma != tc.lemma || !info.Known || !info.InVocab || info.POS != "ADJS" {
			t.Errorf("Analyze(%q) = %+v, want lemma=%q pos=ADJS known=true in_vocab=true", tc.word, info, tc.lemma)
		}
		if tc.gender != "" && info.Gender != tc.gender {
			t.Errorf("Analyze(%q).Gender = %q, want %q", tc.word, info.Gender, tc.gender)
		}
		if info.Number != tc.number {
			t.Errorf("Analyze(%q).Number = %q, want %q", tc.word, info.Number, tc.number)
		}
	}

	// Must never falsely inflect short adjectives ("112 активны" -> not "112 активнов")
	if got := l.AgreeNumber(112, "активны"); got != "112 активны" {
		t.Errorf("AgreeNumber(112, активны) = %q, want %q", got, "112 активны")
	}
	if got, ok := l.Inflect("активны", "gent", "plur"); ok || got != "активны" {
		t.Errorf("Inflect(активны, gent, plur) = (%q, %v), want unchanged false", got, ok)
	}

	// OOV short adjectives & short passive participles must NOT be inferred as NOUN
	for _, w := range []string{"сверхактивны", "основаны", "подключены", "ограничены", "абсолютна", "аккуратна", "бесплатна", "быстра", "вкусна"} {
		info := l.Analyze(w)
		if info.Inferred && info.POS == "NOUN" {
			t.Errorf("Analyze(%q) falsely inferred NOUN: %+v", w, info)
		}
		if got, ok := l.Inflect(w, "gent", "plur"); ok {
			t.Errorf("Inflect(%q, gent, plur) unexpectedly succeeded: %q", w, got)
		}
	}

	// OOV feminine short adjectives must NOT collapse into homonymous -о adverbs
	for _, tc := range []struct {
		word    string
		badAdvb string
	}{
		{"абсолютна", "абсолютно"},
		{"аккуратна", "аккуратно"},
		{"бесплатна", "бесплатно"},
		{"быстра", "быстро"},
		{"вкусна", "вкусно"},
	} {
		if got := l.Word(tc.word); got == tc.badAdvb {
			t.Errorf("Word(%q) = %q, must not fold short femn adj into adverb", tc.word, got)
		}
	}

	// Real nouns must keep working (counterexamples)
	if got, ok := l.Inflect("активы", "gent", "plur"); !ok || got != "активов" {
		t.Errorf("Inflect(активы, gent, plur) = (%q, %v), want (активов, true)", got, ok)
	}
	if got, ok := l.Inflect("пиньяты", "gent", "plur"); !ok || got != "пиньят" {
		t.Errorf("Inflect(пиньяты, gent, plur) = (%q, %v), want (пиньят, true)", got, ok)
	}
	if got, ok := l.Inflect("адаптогены", "gent", "plur"); !ok || got != "адаптогенов" {
		t.Errorf("Inflect(адаптогены, gent, plur) = (%q, %v), want (адаптогенов, true)", got, ok)
	}
	if got := l.Word("активно"); got != "активно" {
		t.Errorf("Word(активно) = %q, want активно (adverb preserved)", got)
	}
	if got := l.Word("золота"); got != "золото" {
		t.Errorf("Word(золота) = %q, want золото", got)
	}
}

func TestV081VerbsSuffixOyGuard(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Dictionary forms of пробовать / попробовать
	for _, tc := range []struct {
		word  string
		lemma string
	}{
		{"пробую", "пробовать"},
		{"пробуешь", "пробовать"},
		{"пробуем", "пробовать"},
		{"пробуете", "пробовать"},
		{"попробую", "попробовать"},
		{"использую", "использовать"},
		{"рекомендую", "рекомендовать"},
		{"протестирую", "протестировать"},
	} {
		info := l.Analyze(tc.word)
		if info.Lemma != tc.lemma || !info.Known || !info.InVocab || info.POS != "VERB" {
			t.Errorf("Analyze(%q) = %+v, want lemma=%q VERB", tc.word, info, tc.lemma)
		}
	}
	if got := strings.Join(l.Lemmatize("купил диагностический сканер пробую прошить"), " "); got != "купить диагностический сканер пробовать прошить" {
		t.Errorf("Lemmatize = %q", got)
	}

	// Fallback suffix guard: OOV -ую must NOT collapse into pure NOUN -ой
	for _, tc := range []struct {
		word    string
		badNoun string
	}{
		{"покую", "покой"},
		{"гиперструю", "гиперстрой"},
		{"мегаструю", "мегастрой"},
		{"забую", "забой"},
		{"перебую", "перебой"},
	} {
		if got := l.Word(tc.word); got == tc.badNoun {
			t.Errorf("Word(%q) = %q, must not fold -ую into NOUN -ой", tc.word, got)
		}
	}

	// Counterexamples: genuine -ой adjectives still lemmatize from -ую
	for _, tc := range []struct {
		word string
		want string
	}{
		{"пищевую", "пищевой"},
		{"беспроводную", "беспроводной"},
		{"втяжную", "втяжной"},
		{"большую", "большой"},
	} {
		if got := l.Word(tc.word); got != tc.want {
			t.Errorf("Word(%q) = %q, want %q", tc.word, got, tc.want)
		}
	}
	// Preserve NOUN "пробой" itself
	if got := l.Word("пробой"); got != "пробой" {
		t.Errorf("Word(пробой) = %q, want пробой", got)
	}
}

func TestV081FixdAbbrArtifactAndMistAndIndefinitePronouns(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// FakeDictionary Fixd inflection guard: пвам must not map to пво
	if got := l.Word("пвам"); got != "пвам" {
		t.Errorf("Word(пвам) = %q, want пвам", got)
	}
	if got := strings.Join(l.Lemmatize("провод автомобильный пвам"), " "); got != "провод автомобильный пвам" {
		t.Errorf("Lemmatize(провод автомобильный пвам) = %q", got)
	}
	if got := l.Word("грушка"); got == "грушко" {
		t.Errorf("Word(грушка) = %q, must not map to Fixd surname грушко", got)
	}
	if got := l.Word("тобиах"); got == "тоби" {
		t.Errorf("Word(тобиах) = %q, must not map to Fixd toponym тоби", got)
	}

	// Cosmetic noun "мист" (full masc paradigm replacing broken archaic "мистый")
	for _, tc := range []struct {
		word   string
		number string
	}{
		{"мист", "sing"},
		{"миста", "sing"},
		{"мисту", "sing"},
		{"мистом", "sing"},
		{"мисте", "sing"},
		{"мисты", "plur"},
		{"мистов", "plur"},
		{"мистам", "plur"},
		{"мистами", "plur"},
		{"мистах", "plur"},
	} {
		info := l.Analyze(tc.word)
		if info.Lemma != "мист" || !info.Known || !info.InVocab || info.POS != "NOUN" || info.Gender != "masc" || info.Number != tc.number {
			t.Errorf("Analyze(%q) = %+v, want lemma=мист NOUN masc %s in_vocab=true", tc.word, info, tc.number)
		}
	}
	if got := l.AgreeNumber(5, "мист"); got != "5 мистов" {
		t.Errorf("AgreeNumber(5, мист) = %q, want 5 мистов", got)
	}

	// Indefinite pronouns & adverbs (-то, -нибудь, -либо, кое-)
	for _, tc := range []struct {
		word  string
		lemma string
	}{
		{"какие-то", "какой-то"},
		{"какое-то", "какой-то"},
		{"какого-то", "какой-то"},
		{"каких-то", "какой-то"},
		{"каким-то", "какой-то"},
		{"какую-то", "какой-то"},
		{"чем-то", "что-то"},
		{"чего-то", "что-то"},
		{"кому-то", "кто-то"},
		{"кем-то", "кто-то"},
		{"какой-нибудь", "какой-нибудь"},
		{"какие-нибудь", "какой-нибудь"},
		{"чем-нибудь", "что-нибудь"},
		{"кого-либо", "кто-либо"},
		{"какие-либо", "какой-либо"},
		{"кое-кто", "кое-кто"},
		{"кое-какие", "кое-какой"},
	} {
		info := l.Analyze(tc.word)
		if info.Lemma != tc.lemma || !info.Known || !info.InVocab {
			t.Errorf("Analyze(%q) = %+v, want lemma=%q known=true in_vocab=true", tc.word, info, tc.lemma)
		}
	}

	// Ensure LookupWord never triggers lazy morph table load
	cold, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load cold: %v", err)
	}
	_ = cold.Word("покую")
	_ = cold.Word("абсолютна")
	_ = cold.Word("пробую")
	if cold.Stats().Morph != 0 {
		t.Errorf("LookupWord unexpectedly triggered lazy morph load: Morph=%d", cold.Stats().Morph)
	}
}

func TestV081AuditP1Regressions(t *testing.T) {
	// P1.1 & P1.2: Word() must stay strictly identical before and after loading optional adj_forms.tsv.gz
	// on the minimal rulemma_core table set (lemmas, adj_noun, overrides, manifest).
	coreFiles := map[string][]byte{}
	for _, name := range []string{"lemmas.tsv.gz", "adj_noun.tsv.gz", "overrides.tsv", "manifest.json"} {
		b, err := os.ReadFile(filepath.Join("data", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		coreFiles[name] = b
	}
	memLem, err := rulemma.LoadMemory(coreFiles, rulemma.Options{})
	if err != nil {
		t.Fatalf("LoadMemory core: %v", err)
	}
	adjBytes, err := os.ReadFile(filepath.Join("data", "adj_forms.tsv.gz"))
	if err != nil {
		t.Fatalf("read adj_forms.tsv.gz: %v", err)
	}

	checks := []struct {
		word string
		want string
	}{
		{"камешкова", "камешково"},
		{"девяноста", "девяносто"},
		{"гнедую", "гнедой"},
		{"затяжную", "затяжной"},
		{"быстра", "быстра"},
		{"покую", "покую"},
		{"активна", "активный"},
		{"пробую", "пробовать"},
	}
	before := make(map[string]string, len(checks))
	for _, tc := range checks {
		got := memLem.Word(tc.word)
		before[tc.word] = got
		if got != tc.want {
			t.Errorf("before LoadTable(adj_forms): Word(%q) = %q, want %q", tc.word, got, tc.want)
		}
	}
	if err := memLem.LoadTable("adj_forms.tsv.gz", adjBytes); err != nil {
		t.Fatalf("LoadTable adj_forms: %v", err)
	}
	for _, tc := range checks {
		after := memLem.Word(tc.word)
		if after != before[tc.word] || after != tc.want {
			t.Errorf("after LoadTable(adj_forms): Word(%q) = %q (before=%q, want=%q)", tc.word, after, before[tc.word], tc.want)
		}
	}

	// P1.3: looksLikeShortAdjOrPartStem tail scan handles arbitrarily long unknown words without quadratic slowdown,
	// AND respects custom morph keys > 255 bytes (stored in compactU32Map overflow).
	longTail := strings.Repeat("б", 140) + "активны" // 294 UTF-8 bytes (> 255 overflow)
	customMorph := longTail + "\t3\n"                // POS=3 (ADJS), HasNoun=0
	customLem, err := rulemma.LoadMemory(map[string][]byte{
		"lemmas.tsv": []byte("дом\tдом\n"),
		"morph.tsv":  []byte(customMorph),
	}, rulemma.Options{})
	if err != nil {
		t.Fatalf("LoadMemory custom morph: %v", err)
	}
	prefixedLong := "пр" + longTail
	if info := customLem.Analyze(prefixedLong); info.Inferred && info.POS == "NOUN" {
		t.Errorf("Analyze(298-byte prefixed ADJS) falsely inferred NOUN: %+v", info)
	}

	full, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load full: %v", err)
	}
	// Round 2 P1: only pure OpenCorpora DictionaryAnalyzer forms are materialized (no KnownPrefixAnalyzer artifacts)
	if info := full.Analyze("гнедую"); !info.InVocab || !info.Known || info.Lemma != "гнедой" {
		t.Errorf("Analyze(гнедую) = %+v, want in_vocab=true known=true lemma=гнедой", info)
	}
	for _, bad := range []string{"делихую", "дерябую", "безпроводную"} {
		if info := full.Analyze(bad); info.InVocab {
			t.Errorf("Analyze(%q) unexpectedly materialized with in_vocab=true: %+v", bad, info)
		}
	}
	full.Preload()
	hugeWord := strings.Repeat("к", 2047) + "а"
	start := time.Now()
	_, _ = full.Inflect(hugeWord, "gent", "sing")
	if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
		t.Errorf("Inflect(2048-rune OOV word) took %v, expected bounded fast scan", elapsed)
	}
}
