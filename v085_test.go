package rulemma_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DimaKorshikov/rulemma"
)

func TestV085OOVUnknownPrefixAndPluralFixes(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// OOV masculine genitives, surnames, plural -ы forms, re-attached incoming chains, and short -ии/-ию/-ией forms
	wordCases := []struct {
		in   string
		want string
	}{
		// Botanical & everyday nouns
		{"аглаонема", "аглаонема"},
		{"аглаонемы", "аглаонема"},
		{"аглаонему", "аглаонема"},
		{"аглаонеме", "аглаонема"},
		{"алиссум", "алиссум"},
		{"алиссума", "алиссум"},
		{"алиссумы", "алиссум"},
		{"алиссумов", "алиссум"},
		{"алиссумом", "алиссум"},
		{"абутилона", "абутилон"},
		{"джимнемы", "джимнема"},
		{"долмы", "долма"},
		{"теслы", "тесла"},
		// Masculine loanwords with oblique/sibling cascade repair (including -и/-ов and ё-variants)
		{"глиттера", "глиттер"},
		{"глиттеры", "глиттер"},
		{"дамплинги", "дамплинг"},
		{"спининги", "спининг"},
		{"шинопроводы", "шинопровод"},
		{"шинопроводов", "шинопровод"},
		{"шейвера", "шейвер"},
		{"шейверы", "шейвер"},
		{"эублефара", "эублефар"},
		{"эублефары", "эублефар"},
		{"клампа", "кламп"},
		{"клампы", "кламп"},
		{"клампе", "кламп"},
		{"пуллера", "пуллер"},
		{"пуллеры", "пуллер"},
		{"скалера", "скалер"},
		{"скалеры", "скалер"},
		{"мирамистина", "мирамистин"},
		{"куркумина", "куркумин"},
		{"хитозана", "хитозан"},
		{"детейлинга", "детейлинг"},
		{"отливанта", "отливант"},
		{"отливанты", "отливант"},
		{"флоссера", "флоссер"},
		{"флоссеры", "флоссер"},
		{"дайвера", "дайвер"},
		{"дайверы", "дайвер"},
		{"каттера", "каттер"},
		{"каттеры", "каттер"},
		{"батера", "батер"},
		{"батеры", "батер"},
		{"ямахи", "ямаха"},
		// OOV surnames previously split by UnknownPrefixAnalyzer (including ё-variants)
		{"чарушин", "чарушин"},
		{"чарушина", "чарушин"},
		{"сутеева", "сутеев"},
		{"толкина", "толкин"},
		{"виленкина", "виленкин"},
		{"перышкина", "перышкин"},
		{"цыпкина", "цыпкин"},
		{"юдашкина", "юдашкин"},
		{"агутина", "агутин"},
		{"обручева", "обручев"},
		{"обручёва", "обручев"},
		{"шепелева", "шепелев"},
		{"шепелёва", "шепелев"},
		{"щеголева", "щеголев"},
		{"щёголева", "щеголев"},
		// Short -ия/-ие/-ий dictionary-verified fallback (rLen >= 5: -ии, -ию, -ией)
		{"иксия", "иксия"},
		{"иксии", "иксия"},
		{"иксию", "иксия"},
		{"иксией", "иксия"},
		{"бамии", "бамия"},
		{"бамию", "бамия"},
		{"бамией", "бамия"},
		{"бытии", "бытие"},
		{"барии", "барий"},
		{"агонии", "агония"},
		{"агонией", "агония"},
		{"арией", "ария"},
		// Materialized OpenCorpora short -ии/-ию conflicts (must not fold into incompatible base)
		{"абелии", "абелий"},
		{"абелию", "абелий"},
		{"курии", "курия"},
		{"лории", "лория"},
		{"лорию", "лория"},
		{"турии", "турия"},
		{"турию", "турия"},
		{"андрии", "андрий"},
		{"андрию", "андрий"},
		{"васлии", "васлия"},
		{"дахии", "дахия"},
		{"ливдии", "ливдия"},
		{"луции", "луция"},
		// Preserved genuine feminine nouns, compounds, and brands (no over-stripping)
		{"амадина", "амадина"},
		{"аскона", "аскона"},
		{"мандала", "мандала"},
		{"мандела", "мандела"},
		{"робуста", "робуста"},
		{"сарма", "сарма"},
		{"прессформа", "прессформа"},
		{"рольворота", "рольворота"},
		{"мосавтошина", "мосавтошина"},
		{"хорека", "хорека"},
		{"этника", "этника"},
		{"ортека", "ортека"},
		{"фемина", "фемина"},
	}
	for _, tc := range wordCases {
		got := l.Word(tc.in)
		if got != tc.want {
			t.Errorf("Word(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if again := l.Word(got); again != got {
			t.Errorf("Word not idempotent: %q -> %q -> %q", tc.in, got, again)
		}
	}

	// Surname phrase deduplication
	if k1, k2 := l.LemmaKey("Книги Чарушина для детей"), l.LemmaKey("Книги для детей Чарушин"); k1 != k2 || k1 != "книга ребенок чарушин" {
		t.Errorf("LemmaKey Чарушин mismatch: %q vs %q", k1, k2)
	}
}

func TestV085ShortSuffixLazyInvariance(t *testing.T) {
	fresh, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	probes := []string{"иксии", "иксию", "иксией", "бамии", "бамию", "бамией", "арией", "курии", "лории", "турии", "андрии"}
	type res struct {
		lm  string
		src string
	}
	before := make([]res, len(probes))
	for i, w := range probes {
		lm, src := fresh.LookupWord(w)
		before[i] = res{lm: lm, src: src}
		if wGot := fresh.Word(w); wGot != lm {
			t.Errorf("before Preload: Word(%q)=%q != LookupWord=%q", w, wGot, lm)
		}
	}
	if st := fresh.Stats(); st.Morph != 0 || st.AltLemmas != 0 || st.Paradigms != 0 {
		t.Errorf("LookupWord on short suffixes triggered lazy tables: %+v", st)
	}
	fresh.Preload()
	for i, w := range probes {
		lm, src := fresh.LookupWord(w)
		if lm != before[i].lm || src != before[i].src {
			t.Errorf("after Preload: LookupWord(%q)=(%q,%q), before=(%q,%q)", w, lm, src, before[i].lm, before[i].src)
		}
		if wGot := fresh.Word(w); wGot != before[i].lm {
			t.Errorf("after Preload: Word(%q)=%q, before=%q", w, wGot, before[i].lm)
		}
	}
}

func TestV085YamaOverArchaicYamAndTomYam(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Standalone oblique/genitive-plural forms of яма
	for _, w := range []string{"ям", "яма", "ямы", "яме", "яму", "ямой", "ямам", "ямами", "ямах"} {
		if got := l.Word(w); got != "яма" {
			t.Errorf("Word(%q) = %q, want яма", w, got)
		}
		an := l.Analyze(w)
		if an.Lemma != "яма" || an.POS != "NOUN" || !an.Known || !an.InVocab {
			t.Errorf("Analyze(%q) = %+v, want lemma=яма pos=NOUN known=true in_vocab=true", w, an)
		}
	}
	// Preserve archaic ям as alternative candidate and in paradigms
	anYam := l.Analyze("ям")
	hasYamAlt := false
	for _, c := range anYam.Candidates {
		if c.Lemma == "ям" && c.POS == "NOUN" {
			hasYamAlt = true
			break
		}
	}
	if !hasYamAlt {
		t.Errorf("Analyze(ям).Candidates = %+v, want preserved alt lemma ям/NOUN", anYam.Candidates)
	}
	if inf, ok := l.InflectWithOptions("ям", "gent", "sing", rulemma.InflectOptions{Lemma: "ям"}); !ok || inf != "яма" {
		t.Errorf("Inflect(ям, gent, sing, lemma=ям) = (%q, %v), want (яма, true)", inf, ok)
	}
	if inf, ok := l.InflectWithOptions("ям", "ablt", "sing", rulemma.InflectOptions{Lemma: "ям"}); !ok || inf != "ямом" {
		t.Errorf("Inflect(ям, ablt, sing, lemma=ям) = (%q, %v), want (ямом, true)", inf, ok)
	}

	// Full Analyze + all 12 inflection slots + reverse lemmatization + agreement for hyphenated "том-ям"
	anTomYam := l.Analyze("том-ям")
	if anTomYam.Lemma != "том-ям" || anTomYam.POS != "NOUN" || anTomYam.Gender != "masc" || anTomYam.Number != "sing" || !anTomYam.Known {
		t.Errorf("Analyze(том-ям) = %+v, want lemma=том-ям NOUN masc sing known=true", anTomYam)
	}
	inflectCases := []struct {
		cas  string
		num  string
		want string
	}{
		{"nomn", "sing", "том-ям"},
		{"gent", "sing", "том-яма"},
		{"datv", "sing", "том-яму"},
		{"accs", "sing", "том-ям"},
		{"ablt", "sing", "том-ямом"},
		{"loct", "sing", "том-яме"},
		{"nomn", "plur", "том-ямы"},
		{"gent", "plur", "том-ямов"},
		{"datv", "plur", "том-ямам"},
		{"accs", "plur", "том-ямы"},
		{"ablt", "plur", "том-ямами"},
		{"loct", "plur", "том-ямах"},
	}
	for _, tc := range inflectCases {
		got, ok := l.Inflect("том-ям", tc.cas, tc.num)
		if !ok || got != tc.want {
			t.Errorf("Inflect(том-ям, %s, %s) = (%q, %v), want (%q, true)", tc.cas, tc.num, got, ok, tc.want)
		}
		if back := l.Word(got); back != "том-ям" {
			t.Errorf("reverse Word(%q) = %q, want том-ям", got, back)
		}
		anF := l.Analyze(got)
		if anF.Lemma != "том-ям" || anF.POS != "NOUN" || anF.Gender != "masc" || anF.Number != tc.num {
			t.Errorf("Analyze(%q) = %+v, want lemma=том-ям NOUN masc %s", got, anF, tc.num)
		}
	}
	if got, ok := l.Inflect("том-ямы", "gent", ""); !ok || got != "том-ямов" {
		t.Errorf("Inflect(том-ямы, gent, '') = (%q, %v), want (том-ямов, true)", got, ok)
	}
	if got, ok := l.Inflect("Том-ям", "ablt", "sing"); !ok || got != "Том-ямом" {
		t.Errorf("Inflect(Том-ям, ablt, sing) = (%q, %v), want (Том-ямом, true)", got, ok)
	}
	if got := l.AgreeNumber(5, "том-ям"); got != "5 том-ямов" {
		t.Errorf("AgreeNumber(5, том-ям) = %q, want 5 том-ямов", got)
	}
	if got, ok := l.AgreeAdjective("острая", "том-ям"); !ok || got != "острый" {
		t.Errorf("AgreeAdjective(острая, том-ям) = (%q, %v), want (острый, true)", got, ok)
	}
	if got, ok := l.AgreeAdjective("острый", "том-ям"); ok || got != "острый" {
		t.Errorf("AgreeAdjective(острый, том-ям) = (%q, %v), want (острый, false)", got, ok)
	}

	// Phrase-level яма vs protected culinary bigram "том ям" / "том-ям"
	phraseCases := []struct {
		in   string
		want string
	}{
		{"Каустическая сода для выгребных ям", "каустический сода для выгребной яма"},
		{"Каустическая сода для выгребной ямы", "каустический сода для выгребной яма"},
		{"дорога в ямах и трещинах", "дорога в яма и трещина"},
		{"дорога с ямами", "дорога с яма"},
		{"прыгать по ямам", "прыгать по яма"},
		// Culinary bigram preserved in both space and hyphen forms
		{"паста том ям", "паста том ям"},
		{"том ям с креветками", "том ям с креветка"},
		{"рецепт том яма", "рецепт том яма"},
		{"суп том-ям с креветками", "суп том-ям с креветка"},
		{"суп с том-ямом", "суп с том-ям"},
		// Punctuation/clause boundaries break the bigram so both tokens fall back to general Russian
		{"в том, ям много", "в тот яма много"},
		{"в том. Ям много", "в тот яма много"},
		{"в том: ям нет", "в тот яма нет"},
		{"в том\nям много", "в тот яма много"},
	}
	for _, tc := range phraseCases {
		if got := strings.Join(l.Lemmatize(tc.in), " "); got != tc.want {
			t.Errorf("Lemmatize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Regular vs technical mode parity across all tomYamNextForms
	techOpts := rulemma.TechnicalTokenizerOptions()
	for _, f := range []string{"ям", "яма", "яму", "ямом", "яме", "ямы", "ямов"} {
		ph := "паста том " + f
		reg := l.LemmatizeString(ph)
		tech := l.LemmatizeWithOptions(ph, techOpts)
		if reg != tech {
			t.Errorf("regular vs technical mismatch for %q: reg=%q tech=%q", ph, reg, tech)
		}
		if !strings.HasPrefix(reg, "паста том ") {
			t.Errorf("expected protected том in %q, got %q", ph, reg)
		}
	}

	// Equality on key deduplication
	if k1, k2 := l.LemmaKey("Каустическая сода для выгребных ям"), l.LemmaKey("Каустическая сода для выгребной ямы"); k1 != k2 {
		t.Errorf("LemmaKey выгребных ям != выгребной ямы: %q vs %q", k1, k2)
	}

	// Technical key with SplitHyphens aligns "том-ям" with "том ям"
	techSplit := rulemma.KeyOptions{
		Profile: "technical",
		Tokenizer: rulemma.TokenizerOptions{
			NormalizeHomoglyphs: true,
			SplitNumberUnit:     true,
			SplitHyphens:        true,
		},
	}
	if k1, k2 := l.KeyWithOptions("суп том-ям", techSplit), l.KeyWithOptions("суп том ям", techSplit); k1 != k2 || k1 != "суп том ям" {
		t.Errorf("KeyWithOptions split_hyphens том-ям vs том ям: %q vs %q", k1, k2)
	}

	// Component-wise override priority on "том-ям" / "том ям":
	// 1. whole-word override; 2. left-part override; 3. right-part override; 4. both parts.
	ovWhole, err := l.WithOverridesMap(map[string]string{"том-ям": "суп"})
	if err != nil {
		t.Fatalf("WithOverridesMap(whole): %v", err)
	}
	if got := ovWhole.Word("том-ям"); got != "суп" {
		t.Errorf("whole-word override on том-ям: got %q, want суп", got)
	}

	ovLeft, err := l.WithOverridesMap(map[string]string{"том": "тот"})
	if err != nil {
		t.Fatalf("WithOverridesMap(left): %v", err)
	}
	if got := ovLeft.LemmatizeString("паста том ям"); got != "паста тот ям" {
		t.Errorf("left override on том ям: got %q, want паста тот ям", got)
	}
	if got := ovLeft.Word("том-ям"); got != "тот-ям" {
		t.Errorf("left override on том-ям must match space symmetry: got %q, want тот-ям", got)
	}

	ovRight, err := l.WithOverridesMap(map[string]string{"ям": "яма"})
	if err != nil {
		t.Fatalf("WithOverridesMap(right): %v", err)
	}
	if got := ovRight.LemmatizeString("паста том ям"); got != "паста том яма" {
		t.Errorf("right override on том ям: got %q, want паста том яма", got)
	}
	if got := ovRight.Word("том-ям"); got != "том-яма" {
		t.Errorf("right override on том-ям: got %q, want том-яма", got)
	}

	ovRightPl, err := l.WithOverridesMap(map[string]string{"ямы": "супы"})
	if err != nil {
		t.Fatalf("WithOverridesMap(ямы): %v", err)
	}
	// Parity across ALL override loading paths (ExtraOverridesPath, LoadWithOverrides, WithOverrides, WithOverridesMap, WithOverridesBytes)
	ovTSV := filepath.Join(t.TempDir(), "yamy.tsv")
	if err := os.WriteFile(ovTSV, []byte("ямы\tсупы\n"), 0o600); err != nil {
		t.Fatalf("WriteFile(yamy.tsv): %v", err)
	}
	byExtraOpt, err := rulemma.LoadWithOptions("data", rulemma.Options{ExtraOverridesPath: ovTSV})
	if err != nil {
		t.Fatalf("LoadWithOptions(ExtraOverridesPath): %v", err)
	}
	byLoadOv, err := rulemma.LoadWithOverrides("data", ovTSV)
	if err != nil {
		t.Fatalf("LoadWithOverrides(yamy.tsv): %v", err)
	}
	byWithOv, err := l.WithOverrides(ovTSV)
	if err != nil {
		t.Fatalf("WithOverrides(yamy.tsv): %v", err)
	}
	byWithBytes, err := l.WithOverridesBytes([]byte("ямы\tсупы\n"))
	if err != nil {
		t.Fatalf("WithOverridesBytes(yamy.tsv): %v", err)
	}
	wantFP := ovRightPl.Fingerprint(rulemma.KeyOptions{})
	for name, inst := range map[string]*rulemma.Lemmatizer{
		"ExtraOverridesPath": byExtraOpt,
		"LoadWithOverrides":  byLoadOv,
		"WithOverrides":      byWithOv,
		"WithOverridesMap":   ovRightPl,
		"WithOverridesBytes": byWithBytes,
	} {
		if got := inst.Word("ямы"); got != "супы" {
			t.Errorf("%s Word(ямы) = %q, want супы", name, got)
		}
		if got := inst.Word("том-ямы"); got != "том-супы" {
			t.Errorf("%s Word(том-ямы) = %q, want том-супы", name, got)
		}
		if an := inst.Analyze("том-ямы"); an.Lemma != "том-супы" {
			t.Errorf("%s Analyze(том-ямы).Lemma = %q, want том-супы", name, an.Lemma)
		}
		if fp := inst.Fingerprint(rulemma.KeyOptions{}); fp != wantFP {
			t.Errorf("%s Fingerprint() = %q, want %q", name, fp, wantFP)
		}
	}
	// Fingerprint/behavior purity invariant:
	// 1. No-op re-assertion of built-in overrides.tsv ("ямы" -> "яма") keeps BOTH Fingerprint() and Word("том-ямы") identical to base.
	baseFP := l.Fingerprint(rulemma.KeyOptions{})
	ovYamaTSV := filepath.Join(t.TempDir(), "yama.tsv")
	if err := os.WriteFile(ovYamaTSV, []byte("ямы\tяма\n"), 0o600); err != nil {
		t.Fatalf("WriteFile(yama.tsv): %v", err)
	}
	byExtraNoop, err := rulemma.LoadWithOptions("data", rulemma.Options{ExtraOverridesPath: ovYamaTSV})
	if err != nil {
		t.Fatalf("LoadWithOptions(yama.tsv): %v", err)
	}
	byMapNoop, err := l.WithOverridesMap(map[string]string{"ямы": "яма"})
	if err != nil {
		t.Fatalf("WithOverridesMap(ямы->яма): %v", err)
	}
	for name, inst := range map[string]*rulemma.Lemmatizer{
		"ExtraOverridesPath(noop)": byExtraNoop,
		"WithOverridesMap(noop)":   byMapNoop,
	} {
		if got := inst.Word("том-ямы"); got != "том-ям" {
			t.Errorf("%s Word(том-ямы) = %q, want том-ям (identical to base when effective overrides match)", name, got)
		}
		if fp := inst.Fingerprint(rulemma.KeyOptions{}); fp != baseFP {
			t.Errorf("%s Fingerprint() = %q, want base %q", name, fp, baseFP)
		}
	}
	// 2. Any effective override changing behavior ("ямы"->"супы", "ям"->"яма", or "том-ямы"->"том-яма") MUST yield a distinct Fingerprint().
	if wantFP == baseFP {
		t.Errorf("remapped ямы->супы Fingerprint() collided with base %q", baseFP)
	}
	if got := ovRight.Word("том-ямы"); got != "том-яма" {
		t.Errorf("ovRight(ям->яма) Word(том-ямы) = %q, want том-яма", got)
	}
	if fp := ovRight.Fingerprint(rulemma.KeyOptions{}); fp == baseFP {
		t.Errorf("ovRight(ям->яма) Fingerprint() collided with base %q", baseFP)
	}
	ovWholePl, err := l.WithOverridesMap(map[string]string{"том-ямы": "том-яма"})
	if err != nil {
		t.Fatalf("WithOverridesMap(том-ямы): %v", err)
	}
	if got := ovWholePl.Word("том-ямы"); got != "том-яма" {
		t.Errorf("whole-word override on том-ямы: got %q, want том-яма", got)
	}
	if fp := ovWholePl.Fingerprint(rulemma.KeyOptions{}); fp == baseFP {
		t.Errorf("whole-word override on том-ямы Fingerprint() collided with base %q", baseFP)
	}

	ovBoth, err := l.WithOverridesMap(map[string]string{"том": "тот", "ям": "яма"})
	if err != nil {
		t.Fatalf("WithOverridesMap(both): %v", err)
	}
	if got := ovBoth.Word("том-ям"); got != "тот-яма" {
		t.Errorf("both overrides on том-ям: got %q, want тот-яма", got)
	}
}

func TestV085CoreLexiconLikhva(t *testing.T) {
	l, err := rulemma.Load("data")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	for _, w := range []string{"лихва", "лихвы", "лихве", "лихву", "лихвой", "лихвою"} {
		an := l.Analyze(w)
		if an.Lemma != "лихва" || an.POS != "NOUN" || an.Source != rulemma.SourceDict || !an.Known || !an.InVocab {
			t.Errorf("Analyze(%q) = %+v, want lemma=лихва pos=NOUN source=dict known=true in_vocab=true", w, an)
		}
	}
	if got := l.LemmatizeString("мощности хватает с лихвой"); got != "мощность хватать с лихва" {
		t.Errorf("LemmatizeString(лихвой) = %q", got)
	}
}
