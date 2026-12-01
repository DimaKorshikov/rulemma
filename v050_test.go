package rulemma

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestV050DictionaryAndFallbackFixes(t *testing.T) {
	l := loadTestLem(t)

	cases := []struct {
		in   string
		want string
	}{
		// Systemic *лет* -> *год* oblique fixes & пеллета paradigm
		{"пеллетах", "пеллета"},
		{"пеллетам", "пеллета"},
		{"пеллетами", "пеллета"},
		{"пеллет", "пеллета"},
		{"пеллеты", "пеллета"},
		{"каллетах", "каллетах"},
		{"роллетами", "роллетами"},
		// General-language disambiguation & OOV guards
		{"половой", "половой"},
		{"семенной", "семенной"},
		{"перечней", "перечень"},
		{"излив", "излив"},
		{"излива", "излив"},
		{"вырыв", "вырыв"},
		{"вырыва", "вырыв"},
		{"спила", "спил"},
		{"ухе", "ухо"},
		{"хорека", "хорека"},
		{"сеам", "сеам"},
		{"нитевой", "нитевой"},
		{"липоевой", "липоевой"},
		{"койевой", "койевой"},
		// 1st-person plural imperfective verb fallback
		{"перекрашиваем", "перекрашивать"},
		// Technical nouns & official abbreviations
		{"тэн", "тэн"},
		{"тэна", "тэн"},
		{"хаб", "хаб"},
		{"хабы", "хаб"},
		{"пнд", "пнд"},
		{"пдф", "пдф"},
		{"инн", "инн"},
		{"кофемашина", "кофемашина"},
		{"кофемашины", "кофемашина"},
	}
	for _, tc := range cases {
		if got := l.Word(tc.in); got != tc.want {
			t.Errorf("Word(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Verify morph POS alignment for fixed nouns/adjectives/abbreviations
	morphChecks := []struct {
		word string
		pos  string
	}{
		{"пеллетах", "NOUN"},
		{"половой", "ADJF"},
		{"семенной", "ADJF"},
		{"перечней", "NOUN"},
		{"излив", "NOUN"},
		{"вырыв", "NOUN"},
		{"тэн", "NOUN"},
		{"хаб", "NOUN"},
		{"пнд", "NOUN"},
		{"пдф", "NOUN"},
		{"инн", "NOUN"},
	}
	for _, mc := range morphChecks {
		info := l.Analyze(mc.word)
		if !info.Known || info.POS != mc.pos {
			t.Errorf("Analyze(%q) = (known=%v, pos=%q), want (true, %q)", mc.word, info.Known, info.POS, mc.pos)
		}
	}

	// материнский must NOT fold to материнство
	if noun, ok := l.AdjToNoun("материнский"); ok {
		t.Errorf("AdjToNoun(материнский) = (%q, true), want (_, false)", noun)
	}
	if k := l.SemanticKey("материнская плата msi b650m"); strings.Contains(k, "материнство") {
		t.Errorf("SemanticKey(материнская плата) wrongly folded to материнство: %q", k)
	}
}

func TestV050TechnicalUnicodeDashesSpecifiersAndStopWords(t *testing.T) {
	l := loadTestLem(t)
	techOpts := KeyOptions{
		Semantic: true,
		Profile:  "technical",
		Tokenizer: TokenizerOptions{
			NormalizeHomoglyphs: true,
			SplitNumberUnit:     true,
			CompactCodes:        true,
		},
	}

	// 1. Unicode dashes (en-dash, em-dash, figure dash, minus, fullwidth) match ASCII hyphen
	asciiKey := l.KeyWithOptions("робот-пылесос p-6000", techOpts)
	for _, dash := range []string{"\u2010", "\u2013", "\u2014", "\u2212", "\uFF0D"} {
		got := l.KeyWithOptions("робот"+dash+"пылесос p"+dash+"6000", techOpts)
		if got != asciiKey {
			t.Errorf("Unicode dash %U mismatch: got %q, want %q", []rune(dash)[0], got, asciiKey)
		}
	}

	// 2. Lowercase single-letter specifiers after anchors + Latin/Cyrillic homoglyph unification
	if got := l.KeyWithOptions("витамин с", techOpts); got != "витамин с" {
		t.Errorf("Key(витамин с) = %q, want %q", got, "витамин с")
	}
	if got := l.KeyWithOptions("витамин C", techOpts); got != "витамин с" {
		t.Errorf("Key(витамин C) = %q, want %q", got, "витамин с")
	}
	if got := l.KeyWithOptions("витамин а", techOpts); got != "а витамин" {
		t.Errorf("Key(витамин а) = %q, want %q", got, "а витамин")
	}
	if got := l.KeyWithOptions("витамин A", techOpts); got != "а витамин" {
		t.Errorf("Key(витамин A) = %q, want %q", got, "а витамин")
	}
	if got := l.KeyWithOptions("витамин с 1000", techOpts); got != "1000 витамин с" {
		t.Errorf("Key(витамин с 1000) = %q, want %q", got, "1000 витамин с")
	}
	if got := l.KeyWithOptions("класс а", techOpts); got != "а класс" {
		t.Errorf("Key(класс а) = %q, want %q", got, "а класс")
	}
	if got := l.KeyWithOptions("класс A", techOpts); got != "а класс" {
		t.Errorf("Key(класс A) = %q, want %q", got, "а класс")
	}
	if got := l.KeyWithOptions("витамин с для лица", techOpts); got != "витамин лицо с" {
		t.Errorf("Key(витамин с для лица) = %q, want %q", got, "витамин лицо с")
	}
	// Prepositional phrases MUST NOT mistake prepositions "с"/"в" for specifiers
	if got := l.KeyWithOptions("витамины с цинком", techOpts); got != "витамин цинк" {
		t.Errorf("Key(витамины с цинком) = %q, want %q", got, "витамин цинк")
	}
	if got := l.KeyWithOptions("витамины в капсулах", techOpts); got != "витамин капсула" {
		t.Errorf("Key(витамины в капсулах) = %q, want %q", got, "витамин капсула")
	}
	if got := l.KeyWithOptions("класс в школе", techOpts); got != "класс школа" {
		t.Errorf("Key(класс в школе) = %q, want %q", got, "класс школа")
	}
	// Latin anchor stays Latin
	if got := l.KeyWithOptions("кабель usb c", techOpts); got != "c usb кабель" {
		t.Errorf("Key(кабель usb c) = %q, want %q", got, "c usb кабель")
	}

	// 3. Explicit custom StopWords drops numeric year tokens in technical profile, while preserving units/classes and KeepWords
	swOpts := techOpts
	swOpts.StopWords = MakeStopWords([]string{"2026", "рейтинг", "для", "в", "а", "с"})
	if got := l.KeyWithOptions("рейтинг кресел для дома 2026", swOpts); got != "дом кресло" {
		t.Errorf("custom stopwords year drop = %q, want %q", got, "дом кресло")
	}
	if got := l.KeyWithOptions("аккумулятор 12 в 2026", swOpts); got != "12 аккумулятор в" {
		t.Errorf("custom stopwords must keep unit в = %q, want %q", got, "12 аккумулятор в")
	}
	if got := l.KeyWithOptions("класс а 2026", swOpts); got != "а класс" {
		t.Errorf("custom stopwords must keep class а = %q, want %q", got, "а класс")
	}
	swOpts.KeepWords = MakeStopWords([]string{"2026"})
	if got := l.KeyWithOptions("рейтинг кресел 2026", swOpts); got != "2026 кресло" {
		t.Errorf("KeepWords must win over custom numeric stopwords = %q, want %q", got, "2026 кресло")
	}
}

func TestV050AgreeAdjectiveFallbackAndHyphenInflection(t *testing.T) {
	l := loadTestLem(t)

	// AgreeAdjective fallback via morph.tsv.gz for nouns outside types.tsv
	if got, ok := l.AgreeAdjective("мужской", "Парка"); !ok || got != "мужская" {
		t.Errorf("AgreeAdjective(мужской, Парка) = (%q, %v), want (мужская, true)", got, ok)
	}
	if got, ok := l.AgreeAdjective("зимний", "пальто"); !ok || got != "зимнее" {
		t.Errorf("AgreeAdjective(зимний, пальто) = (%q, %v), want (зимнее, true)", got, ok)
	}

	// Hyphenated compound nouns and кофемашина in Inflect / InflectPhrase
	infCases := []struct {
		phrase, kase, num, want string
	}{
		{"кофемашины", "nomn", "sing", "кофемашина"},
		{"кофемашины DeLonghi", "nomn", "sing", "кофемашина DeLonghi"},
		{"роботы-пылесосы", "nomn", "sing", "робот-пылесос"},
		{"роботы-пылесосы Roborock", "nomn", "sing", "робот-пылесос Roborock"},
		{"сплит-системы", "nomn", "sing", "сплит-система"},
		{"сплит-системы Haier", "nomn", "sing", "сплит-система Haier"},
		{"инверторные сплит-системы", "nomn", "sing", "инверторная сплит-система"},
		{"мини-пилы аккумуляторные", "nomn", "sing", "мини-пила аккумуляторная"},
		{"кресла-качалки", "nomn", "sing", "кресло-качалка"},
		{"диваны-кровати", "nomn", "sing", "диван-кровать"},
		{"Роботы-пылесосы", "nomn", "sing", "Робот-пылесос"},
		{"человек-паук", "gent", "sing", "человека-паука"},
		{"киловатт-час", "gent", "sing", "киловатт-часа"},
		{"ньютон-метр", "gent", "plur", "ньютон-метров"},
	}
	for _, tc := range infCases {
		got, ok := l.InflectPhrase(tc.phrase, tc.kase, tc.num)
		if !ok || got != tc.want {
			t.Errorf("InflectPhrase(%q, %q, %q) = (%q, %v), want (%q, true)", tc.phrase, tc.kase, tc.num, got, ok, tc.want)
		}
	}
}

func TestV050FingerprintVersionInfoAndInspectionAPIs(t *testing.T) {
	l := loadTestLem(t)

	vi := l.VersionInfo()
	if vi.Version != Version || vi.ABIVersion != ABIVersion {
		t.Fatalf("unexpected VersionInfo header: %+v", vi)
	}
	if vi.DictVersion == "" || len(vi.DictSHA256) != 64 || len(vi.OverridesSHA256) != 64 {
		t.Fatalf("expected populated hashes in VersionInfo: %+v", vi)
	}

	// Fingerprint stability & sensitivity
	fpDef := l.Fingerprint(KeyOptions{})
	fpTech1 := l.Fingerprint(KeyOptions{Profile: "technical"})
	fpTech2 := l.Fingerprint(KeyOptions{Profile: "technical", Tokenizer: TechnicalTokenizerOptions()})
	if fpTech1 != fpTech2 {
		t.Errorf("normalized technical fingerprints should match: %s vs %s", fpTech1, fpTech2)
	}
	if fpDef == fpTech1 {
		t.Errorf("default and technical fingerprints must differ")
	}

	// Multi-layer overrides change OverridesSHA256 and Fingerprint deterministically
	dir := t.TempDir()
	f1 := filepath.Join(dir, "ov1.tsv")
	if err := os.WriteFile(f1, []byte("тесттокен\tтестлемма\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	child1, err := l.WithOverrides(f1)
	if err != nil {
		t.Fatal(err)
	}
	child2, err := l.WithOverridesMap(map[string]string{"тесттокен": "тестлемма"})
	if err != nil {
		t.Fatal(err)
	}
	if child1.OverridesSHA256() != child2.OverridesSHA256() {
		t.Errorf("same effective overrides from file vs map must have identical OverridesSHA256: %s vs %s",
			child1.OverridesSHA256(), child2.OverridesSHA256())
	}
	if child1.OverridesSHA256() == l.OverridesSHA256() {
		t.Errorf("overlay must change OverridesSHA256")
	}
	if child1.Fingerprint(KeyOptions{}) == l.Fingerprint(KeyOptions{}) {
		t.Errorf("overlay must change Fingerprint")
	}
	if paths := child1.OverridesPaths(); len(paths) != 1 || paths[0] != f1 {
		t.Errorf("OverridesPaths() = %v, want [%s]", paths, f1)
	}

	// NounToAdjs, AdjNounPairs, IsKnownBatch, NormalizeHomoglyphsBatch
	adjs := l.NounToAdjs("зимы")
	foundZim := false
	for _, a := range adjs {
		if a == "зимний" {
			foundZim = true
		}
	}
	if !foundZim {
		t.Errorf("NounToAdjs(зимы) = %v, expected зимний", adjs)
	}
	pairs := l.AdjNounPairs()
	if pairs["зимний"] != "зима" || len(pairs) < 3000 {
		t.Errorf("AdjNounPairs() unexpected: len=%d, зимний=%q", len(pairs), pairs["зимний"])
	}
	known := l.IsKnownBatch([]string{"зимние", "пвх", "несуществующееслово123"})
	if len(known) != 3 || !known[0] || !known[1] || known[2] {
		t.Errorf("IsKnownBatch() = %v, want [true true false]", known)
	}

	in := make([]string, 600)
	for i := range in {
		in[i] = "рrо 10 cм intеl"
	}
	batch := NormalizeHomoglyphsBatch(in, 4)
	if len(batch) != len(in) || batch[0] != "pro 10 см intel" || batch[599] != "pro 10 см intel" {
		t.Errorf("NormalizeHomoglyphsBatch mismatch: len=%d, first=%q", len(batch), batch[0])
	}

	// Concurrent safety smoke test under -race
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				_ = child1.Fingerprint(KeyOptions{Profile: "technical"})
				_ = child1.VersionInfo()
				_ = child1.NounToAdjs("зима")
				_ = child1.IsKnown("пвх")
			}
		}()
	}
	wg.Wait()

	// Regression checks (P1-1): collision resistance of Fingerprint and shared profile normalization
	fpSwA := l.Fingerprint(KeyOptions{StopWords: MakeStopWords([]string{"чай", "сок"})})
	fpSwB := l.Fingerprint(KeyOptions{StopWords: MakeStopWords([]string{"сок,чай"})})
	if fpSwA == fpSwB {
		t.Errorf("stopwords ['чай','сок'] and ['сок,чай'] collided in Fingerprint")
	}
	fpSwNil := l.Fingerprint(KeyOptions{StopWords: nil})
	fpSwDefaultLit := l.Fingerprint(KeyOptions{StopWords: MakeStopWords([]string{"<default>"})})
	fpSwEmpty := l.Fingerprint(KeyOptions{StopWords: map[string]struct{}{}})
	if fpSwNil == fpSwDefaultLit || fpSwNil == fpSwEmpty || fpSwDefaultLit == fpSwEmpty {
		t.Errorf("nil / '<default>' / empty stopwords collided in Fingerprint")
	}
	ovSingle, err := l.WithOverridesMap(map[string]string{"а": "б\nв\tг"})
	if err != nil {
		t.Fatal(err)
	}
	ovPair, err := l.WithOverridesMap(map[string]string{"а": "б", "в": "г"})
	if err != nil {
		t.Fatal(err)
	}
	if ovSingle.OverridesSHA256() == ovPair.OverridesSHA256() || ovSingle.Fingerprint(KeyOptions{}) == ovPair.Fingerprint(KeyOptions{}) {
		t.Errorf("embedded tab/newline override collided with two separate overrides")
	}
	if l.KeyWithOptions("витамин с 1000", KeyOptions{Semantic: true, Profile: " technical "}) !=
		l.KeyWithOptions("витамин с 1000", KeyOptions{Semantic: true, Profile: "technical"}) {
		t.Errorf("Profile with whitespace must behave identically to trimmed Profile")
	}
	if l.Fingerprint(KeyOptions{Profile: " technical "}) != l.Fingerprint(KeyOptions{Profile: "technical"}) {
		t.Errorf("Profile with whitespace must produce identical Fingerprint")
	}

	// Regression checks (P1-2): Manifest() defensive copy, LoadMemory without manifest, and LoadTable updates DictSHA256
	mCopy := l.Manifest()
	if mCopy != nil && mCopy.SHA256 != nil {
		origFP := l.Fingerprint(KeyOptions{})
		mCopy.SHA256["lemmas.tsv.gz"] = "tampered"
		if l.Fingerprint(KeyOptions{}) != origFP {
			t.Errorf("mutating Manifest() copy must not change Fingerprint")
		}
	}
	mem1, err := LoadMemory(map[string][]byte{"lemmas.tsv": []byte("коты\tкот\n")}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	mem2, err := LoadMemory(map[string][]byte{"lemmas.tsv": []byte("коты\tкотик\n")}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if mem1.DictSHA256() == "" || mem1.DictSHA256() == mem2.DictSHA256() {
		t.Errorf("LoadMemory without manifest must hash loaded tables: %q vs %q", mem1.DictSHA256(), mem2.DictSHA256())
	}
	fpBeforeTable := mem1.Fingerprint(KeyOptions{Semantic: true})
	if err := mem1.LoadTable("adj_noun.tsv", []byte("зимний\tзима\n")); err != nil {
		t.Fatal(err)
	}
	fpAfterTable := mem1.Fingerprint(KeyOptions{Semantic: true})
	if fpBeforeTable == fpAfterTable {
		t.Errorf("LoadTable(adj_noun.tsv) must update DictSHA256 and Fingerprint")
	}

	// Pass 2 regression (P1-1): raw Go StopWords map preserves exact key sensitivity
	fpRawLower := l.Fingerprint(KeyOptions{StopWords: map[string]struct{}{"чай": {}}})
	fpRawUpper := l.Fingerprint(KeyOptions{StopWords: map[string]struct{}{"ЧАЙ": {}}})
	if fpRawLower == fpRawUpper {
		t.Errorf("raw Go StopWords map {'чай'} and {'ЧАЙ'} must not collide in Fingerprint")
	}

	// Pass 2 regression (P1-2a): subset delivery (core-like) WITH full manifest.json must differ from full
	// and change DictSHA256/Fingerprint when original adj_forms.tsv.gz is loaded later via LoadTable.
	lemmasBytes, err := os.ReadFile("data/lemmas.tsv.gz")
	if err != nil {
		t.Fatal(err)
	}
	ovBytes, err := os.ReadFile("data/overrides.tsv")
	if err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := os.ReadFile("data/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	adjFormsBytes, err := os.ReadFile("data/adj_forms.tsv.gz")
	if err != nil {
		t.Fatal(err)
	}
	coreSubset, err := LoadMemory(map[string][]byte{
		"lemmas.tsv.gz": lemmasBytes,
		"overrides.tsv": ovBytes,
		"manifest.json": manifestBytes,
	}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if coreSubset.DictSHA256() == l.DictSHA256() {
		t.Errorf("partial subset with full manifest.json must not share DictSHA256 with full dictionary")
	}
	fpCoreBefore := coreSubset.Fingerprint(KeyOptions{})
	if err := coreSubset.LoadTable("adj_forms.tsv.gz", adjFormsBytes); err != nil {
		t.Fatal(err)
	}
	if coreSubset.Fingerprint(KeyOptions{}) == fpCoreBefore {
		t.Errorf("LoadTable(adj_forms.tsv.gz) onto core subset with full manifest must update Fingerprint")
	}

	// Pass 2 regression (P1-2b): concurrent LoadTable publishes table pointer & SHA atomically
	refA, _ := LoadMemory(map[string][]byte{"lemmas.tsv": []byte("зимние\tзимний\n")}, Options{})
	_ = refA.LoadTable("adj_noun.tsv", []byte("зимний\tальфа\n"))
	shaA := refA.DictSHA256()
	refB, _ := LoadMemory(map[string][]byte{"lemmas.tsv": []byte("зимние\tзимний\n")}, Options{})
	_ = refB.LoadTable("adj_noun.tsv", []byte("зимний\tбета\n"))
	shaB := refB.DictSHA256()

	raceLem, _ := LoadMemory(map[string][]byte{"lemmas.tsv": []byte("зимние\tзимний\n")}, Options{})
	for iter := 0; iter < 50; iter++ {
		var rwg sync.WaitGroup
		rwg.Add(2)
		go func() {
			defer rwg.Done()
			_ = raceLem.LoadTable("adj_noun.tsv", []byte("зимний\tальфа\n"))
		}()
		go func() {
			defer rwg.Done()
			_ = raceLem.LoadTable("adj_noun.tsv", []byte("зимний\tбета\n"))
		}()
		rwg.Wait()
		gotNoun, _ := raceLem.AdjToNoun("зимний")
		gotSHA := raceLem.DictSHA256()
		if !((gotNoun == "альфа" && gotSHA == shaA) || (gotNoun == "бета" && gotSHA == shaB)) {
			t.Fatalf("LoadTable table/SHA mismatch at iter %d: noun=%q sha=%s (want альфа/%s or бета/%s)",
				iter, gotNoun, gotSHA, shaA, shaB)
		}
	}
}
