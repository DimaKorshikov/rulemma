package rulemma

import (
	"bytes"
	"compress/gzip"
	"os"
	"testing"
)

func TestV053EvalCorpusTechnicalAndInflectFixes(t *testing.T) {
	l := loadTestLem(t)

	// 1. Technical profile: "3000 об" == "3000об" and "24 в 2 а" == "24в 2а" (while "3 в 1" stays preposition!)
	techOpts := KeyOptions{Profile: "technical", Tokenizer: TechnicalTokenizerOptions()}
	eqPairs := [][2]string{
		{"двигатель 3000об", "двигатель 3000 об"},
		{"блок питания 24в 2а", "блок питания 24 в 2 а"},
	}
	for _, p := range eqPairs {
		ka := l.KeyWithOptions(p[0], techOpts)
		kb := l.KeyWithOptions(p[1], techOpts)
		if ka != kb {
			t.Errorf("KeyWithOptions technical mismatch: %q -> %q vs %q -> %q", p[0], ka, p[1], kb)
		}
	}
	// Guard: "3 в 1" must still NOT treat "в" as Volts
	k31 := l.KeyWithOptions("фильтр 3 в 1", techOpts)
	k51 := l.KeyWithOptions("фильтр 5 в 1", techOpts)
	if k31 == k51 {
		t.Errorf("expected 3 в 1 != 5 в 1, got %q", k31)
	}

	// 2. adj_noun semantic drift guard: "русский" must NOT map to "русь"
	if got := l.SemanticKey("русский язык"); got != "русский язык" {
		t.Errorf("SemanticKey(русский язык) = %q, want %q", got, "русский язык")
	}

	// 3. InflectPhrase: inanimate plural suppletive "цветы" stays "цветы" in accs,
	//    and invariable foreign first parts ("лава-лампа", "сюрприз-бокс") stay uninflected.
	infCases := []struct {
		phrase, kase, num, want string
	}{
		{"цветы поштучно", "accs", "", "цветы поштучно"},
		{"лава-лампа", "accs", "", "лава-лампу"},
		{"сюрприз-бокс", "gent", "", "сюрприз-бокса"},
		{"3d-принтер", "gent", "", "3d-принтера"},
	}
	for _, tc := range infCases {
		got, ok := l.InflectPhrase(tc.phrase, tc.kase, tc.num)
		if !ok || got != tc.want {
			t.Errorf("InflectPhrase(%q, %q, %q) = (%q, %v), want (%q, true)", tc.phrase, tc.kase, tc.num, got, ok, tc.want)
		}
	}

	// 4. AgreeAdjective: two-part declinable hyphenated nouns inherit head gender from left noun
	adjCases := []struct {
		adj, typ, want string
	}{
		{"оцинкованный", "Маркер-краска", "оцинкованный"},
		{"черный", "Нож-шинковка", "чёрный"},
		{"черный", "ТВ-антенна", "чёрная"},
	}
	for _, tc := range adjCases {
		got, _ := l.AgreeAdjective(tc.adj, tc.typ)
		if got != tc.want {
			t.Errorf("AgreeAdjective(%q, %q) = %q, want %q", tc.adj, tc.typ, got, tc.want)
		}
	}

	// 5. AgreeNumber: hybrid Latin-Cyrillic compounds, invariable prefixes, and OOV prefixed compounds
	numCases := []struct {
		n      float64
		phrase string
		want   string
	}{
		{5, "cd-проигрыватель", "5 cd-проигрывателей"},
		{2, "фитнес-браслет", "2 фитнес-браслета"},
		{3, "биоурна", "3 биоурны"},
		{22, "хромакей", "22 хромакея"},
		{3, "фотобокс", "3 фотобокса"},
		{25, "орехокол", "25 орехоколов"},
		{2, "аромабудильник", "2 аромабудильника"},
	}
	for _, tc := range numCases {
		got := l.AgreeNumber(tc.n, tc.phrase)
		if got != tc.want {
			t.Errorf("AgreeNumber(%v, %q) = %q, want %q", tc.n, tc.phrase, got, tc.want)
		}
	}
}

func TestV060WithOverridesBytes(t *testing.T) {
	base := loadTestLem(t)

	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	_, _ = gw.Write([]byte("# gzip overlay\nквазибренд\tквазибренд\nбитой\tбита\n"))
	_ = gw.Close()

	plain := []byte("тестовер\tтестлемма\n")
	layered, err := base.WithOverridesBytes(plain, gzBuf.Bytes())
	if err != nil {
		t.Fatalf("WithOverridesBytes failed: %v", err)
	}
	if layered.Word("тестовер") != "тестлемма" {
		t.Errorf("expected тестовер -> тестлемма, got %q", layered.Word("тестовер"))
	}
	if layered.Word("битой") != "бита" {
		t.Errorf("expected битой -> бита, got %q", layered.Word("битой"))
	}
	if base.Word("тестовер") == "тестлемма" {
		t.Errorf("base lemmatizer must not be mutated")
	}
	if layered.Fingerprint(KeyOptions{}) == base.Fingerprint(KeyOptions{}) {
		t.Errorf("expected Fingerprint to change after WithOverridesBytes")
	}

	// Reject invalid UTF-8 and NUL bytes
	if _, err := base.WithOverridesBytes([]byte{0xff, 0xfe, '\t', 'a'}); err == nil {
		t.Errorf("expected error for invalid UTF-8 blob")
	}
	if _, err := base.WithOverridesBytes([]byte("foo\x00\tbar\n")); err == nil {
		t.Errorf("expected error for NUL byte in blob")
	}
}

func TestV060AuditRegressions(t *testing.T) {
	l := loadTestLem(t)

	// P1-1: Compound prefix heuristic must NOT inflect known verbs/numerals ("получат", "полутора")
	for _, w := range []string{"получат", "полутора"} {
		if got, ok := l.Inflect(w, "datv", ""); ok || got != w {
			t.Errorf("Inflect(%q, datv) = (%q, %v), want (%q, false)", w, got, ok, w)
		}
	}

	// P1-2: "царь-пушка" has invariable first part, feminine inanimate gender, and agrees as "новая"
	info := l.Analyze("царь-пушка")
	if info.Gender != "femn" || info.Animacy != "inan" {
		t.Errorf("Analyze(царь-пушка) = %+v, want femn/inan", info)
	}
	if got, _ := l.AgreeAdjective("новый", "царь-пушка"); got != "новая" {
		t.Errorf("AgreeAdjective(новый, царь-пушка) = %q, want %q", got, "новая")
	}
	if got, ok := l.Inflect("царь-пушка", "accs", ""); !ok || got != "царь-пушку" {
		t.Errorf("Inflect(царь-пушка, accs) = (%q, %v), want (царь-пушку, true)", got, ok)
	}

	// P1-3: Direct IsTech checks for "3 в 1", "3 в 1 шт", "12, а 2" vs "24 в 2 а" and "3000 об"
	toks := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, tk := range TokenizeTechnical(s, TechnicalTokenizerOptions()) {
			m[tk.Text] = tk.IsTech
		}
		return m
	}
	if toks("фильтр 3 в 1")["в"] {
		t.Errorf("expected 'в' in 'фильтр 3 в 1' to have IsTech=false")
	}
	if toks("набор 3 в 1 шт")["в"] {
		t.Errorf("expected 'в' in 'набор 3 в 1 шт' to have IsTech=false")
	}
	if toks("12, а 2")["а"] {
		t.Errorf("expected 'а' in '12, а 2' to have IsTech=false")
	}
	t24 := toks("блок питания 24 в 2 а")
	if !t24["в"] || !t24["а"] {
		t.Errorf("expected 'в' and 'а' in 'блок питания 24 в 2 а' to have IsTech=true, got %+v", t24)
	}
	if !toks("двигатель 3000 об")["об"] {
		t.Errorf("expected 'об' in 'двигатель 3000 об' to have IsTech=true")
	}

	// P1-4: Tampered dictionary bytes with stale manifest.json must be rejected (never spoof DictSHA256)
	manifestBytes, err := os.ReadFile("data/manifest.json")
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var tamperedBuf bytes.Buffer
	gw := gzip.NewWriter(&tamperedBuf)
	_, _ = gw.Write([]byte("тесттокен\tшкаф\n"))
	_ = gw.Close()
	if _, err := LoadMemory(map[string][]byte{
		"lemmas.tsv.gz": tamperedBuf.Bytes(),
		"manifest.json": manifestBytes,
	}, Options{}); err == nil {
		t.Errorf("expected checksum mismatch error when lemmas.tsv.gz disagrees with manifest.json")
	}
}

func TestV060AuditPass2Regressions(t *testing.T) {
	l := loadTestLem(t)

	// Pass2 P1-2: Dictionary compound nouns ("аромадиффузоров", "бензогенератора") must decline cleanly
	// while still protecting non-noun words ("получат", "полутора").
	if got, ok := l.Inflect("аромадиффузоров", "datv", ""); !ok || got != "аромадиффузорам" {
		t.Errorf("Inflect(аромадиффузоров, datv) = (%q, %v), want (аромадиффузорам, true)", got, ok)
	}
	if got, ok := l.Inflect("бензогенератора", "datv", ""); !ok || got != "бензогенератору" {
		t.Errorf("Inflect(бензогенератора, datv) = (%q, %v), want (бензогенератору, true)", got, ok)
	}
	if got, ok := l.InflectPhrase("новых аромадиффузоров", "datv", ""); !ok || got != "новым аромадиффузорам" {
		t.Errorf("InflectPhrase(новых аромадиффузоров, datv) = (%q, %v), want (новым аромадиффузорам, true)", got, ok)
	}
	for _, w := range []string{"получат", "полутора"} {
		if got, ok := l.Inflect(w, "datv", ""); ok || got != w {
			t.Errorf("Inflect(%q, datv) = (%q, %v), want (%q, false)", w, got, ok, w)
		}
	}

	// Pass2 P1-3: Declinable appositions ("царь-освободитель", "кран-манипулятор", "бой-реванш")
	// decline BOTH parts, while lexicalized pairs ("царь-пушка", "кран-балка", "бой-баба") keep first part invariable.
	for _, tc := range []struct {
		word, kase, want string
	}{
		{"царь-освободитель", "datv", "царю-освободителю"},
		{"кран-манипулятор", "datv", "крану-манипулятору"},
		{"бой-реванш", "datv", "бою-реваншу"},
		{"царь-пушка", "datv", "царь-пушке"},
		{"кран-балка", "datv", "кран-балке"},
		{"бой-баба", "datv", "бой-бабе"},
	} {
		if got, ok := l.Inflect(tc.word, tc.kase, ""); !ok || got != tc.want {
			t.Errorf("Inflect(%q, %q) = (%q, %v), want (%q, true)", tc.word, tc.kase, got, ok, tc.want)
		}
	}

	// Pass2/Pass3 P1-4: Verify full token sequences and exact IsTech flags for conjunction/preposition
	// vs electrical-chain cases (including "12 а 2 в школе" and "24 в 2 а 48 вт").
	type tokWant struct {
		text   string
		isTech bool
	}
	assertTokSeq := func(input string, want []tokWant) {
		got := TokenizeTechnical(input, TechnicalTokenizerOptions())
		if len(got) != len(want) {
			t.Errorf("TokenizeTechnical(%q): got %d tokens (%+v), want %d", input, len(got), got, len(want))
			return
		}
		for i, w := range want {
			if got[i].Text != w.text || got[i].IsTech != w.isTech {
				t.Errorf("TokenizeTechnical(%q)[%d] = {%q, IsTech:%v}, want {%q, IsTech:%v}",
					input, i, got[i].Text, got[i].IsTech, w.text, w.isTech)
			}
		}
	}
	assertTokSeq("12, а 2 в 1", []tokWant{
		{"12", true}, {"а", false}, {"2", true}, {"в", false}, {"1", true},
	})
	assertTokSeq("12 а 2 в 1", []tokWant{
		{"12", true}, {"а", false}, {"2", true}, {"в", false}, {"1", true},
	})
	assertTokSeq("12 а 2 в школе", []tokWant{
		{"12", true}, {"а", false}, {"2", true}, {"в", false}, {"школе", false},
	})
	assertTokSeq("12, а 24 в", []tokWant{
		{"12", true}, {"а", false}, {"24", true}, {"в", true},
	})
	assertTokSeq("24 в, 2 а", []tokWant{
		{"24", true}, {"в", true}, {"2", true}, {"а", true},
	})
	assertTokSeq("24 в 2 а 48 вт", []tokWant{
		{"24", true}, {"в", true}, {"2", true}, {"а", true}, {"48", true}, {"вт", true},
	})
	assertTokSeq("24 в 2а 48вт", []tokWant{
		{"24", true}, {"в", true}, {"2", true}, {"а", true}, {"48", true}, {"вт", true},
	})

	// Pass2 P1-5a: Malformed manifest.json must be rejected instead of silently disabling checksum verification.
	lemmasGz, err := os.ReadFile("data/lemmas.tsv.gz")
	if err != nil {
		t.Fatalf("read lemmas.tsv.gz: %v", err)
	}
	if _, err := LoadMemory(map[string][]byte{
		"lemmas.tsv.gz": lemmasGz,
		"manifest.json": []byte("{not valid json"),
	}, Options{}); err == nil {
		t.Errorf("expected error for malformed manifest.json, got nil")
	}

	// Pass2 P1-5b: LoadTable must reject empty buffers and manifest filename swaps ("morph.tsv" when manifest tracks "morph.tsv.gz")
	// without wiping already-loaded tables.
	manifestBytes, err := os.ReadFile("data/manifest.json")
	if err != nil {
		t.Fatalf("read manifest.json: %v", err)
	}
	morphGz, err := os.ReadFile("data/morph.tsv.gz")
	if err != nil {
		t.Fatalf("read morph.tsv.gz: %v", err)
	}
	mfs := NewMemoryFS(map[string][]byte{
		"lemmas.tsv.gz": lemmasGz,
		"morph.tsv.gz":  morphGz,
		"manifest.json": manifestBytes,
	})
	lemMem, err := LoadFS(mfs, Options{})
	if err != nil {
		t.Fatalf("LoadFS failed: %v", err)
	}
	if err := lemMem.LoadTable("morph.tsv", []byte{}); err == nil {
		t.Errorf("expected error for empty LoadTable payload")
	}
	if err := lemMem.LoadTable("morph.tsv", []byte("стол\t00000001\n")); err == nil {
		t.Errorf("expected manifest error when loading plain morph.tsv while manifest tracks morph.tsv.gz")
	}

	// Pass2 P1-5c: Tampering MemoryFS between LoadFS and lazy ensureMorph() must reject the tampered bytes
	// and invalidate stale DictSHA256 instead of silently loading tampered content under the old digest.
	mfsTamper := NewMemoryFS(map[string][]byte{
		"lemmas.tsv.gz": lemmasGz,
		"morph.tsv.gz":  morphGz,
		"manifest.json": manifestBytes,
	})
	lemTamper, err := LoadFS(mfsTamper, Options{})
	if err != nil {
		t.Fatalf("LoadFS tamper setup failed: %v", err)
	}
	origSHA := lemTamper.VersionInfo().DictSHA256
	var fakeMorph bytes.Buffer
	gw := gzip.NewWriter(&fakeMorph)
	_, _ = gw.Write([]byte("абвгдейка\t00000001\n"))
	_ = gw.Close()
	mfsTamper.Set("morph.tsv.gz", fakeMorph.Bytes())
	// Trigger lazy ensureMorph()
	_ = lemTamper.Analyze("стол")
	if st := lemTamper.Stats(); st.Morph != 0 {
		t.Errorf("expected tampered lazy morph table to be rejected (Morph=0), got %d", st.Morph)
	}
	if lemTamper.VersionInfo().DictSHA256 == origSHA {
		t.Errorf("expected DictSHA256 to drop rejected lazy table instead of reporting stale hash")
	}
}
