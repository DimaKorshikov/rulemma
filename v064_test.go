package rulemma_test

import (
	"slices"
	"testing"

	"github.com/DimaKorshikov/rulemma"
)

func TestV064AdjNounSemanticDriftAndLexicon(t *testing.T) {
	lem := mustLoadTest(t)

	// 1. Blocked adj -> noun semantic drift pairs from production feedback
	for _, adj := range []string{"балтийский", "жидкий"} {
		if got, ok := lem.AdjToNoun(adj); ok {
			t.Errorf("AdjToNoun(%q) = (%q, true), want (\"\", false)", adj, got)
		}
	}

	opts := rulemma.KeyOptions{
		Semantic:  true,
		Profile:   "technical",
		Tokenizer: rulemma.TokenizerOptions{CompactCodes: true},
	}
	k1 := lem.KeyWithOptions("пиво балтика", opts)
	k2 := lem.KeyWithOptions("балтийское пиво", opts)
	if k1 == k2 {
		t.Errorf("semantic key collision: %q == %q", k1, k2)
	}
	if k1 != "балтика пиво" || k2 != "балтийский пиво" {
		t.Errorf("unexpected keys: балтика=%q, балтийское=%q", k1, k2)
	}

	kAkril := lem.KeyWithOptions("жидкий акрил", rulemma.KeyOptions{Semantic: true, Profile: "technical"})
	if kAkril != "акрил жидкий" {
		t.Errorf("KeyWithOptions(жидкий акрил) = %q, want %q", kAkril, "акрил жидкий")
	}

	// 2. Modern general-language nouns (ревью, превью, бад) & adverb (небыстро)
	for _, fixdWord := range []string{"ревью", "превью"} {
		info := lem.Analyze(fixdWord)
		if !info.InVocab || !info.Known || info.POS != "NOUN" || info.Gender != "neut" || !info.Fixd || info.Lemma != fixdWord {
			t.Errorf("Analyze(%q) = %+v, want InVocab/Known NOUN neut Fixd", fixdWord, info)
		}
		if got, ok := lem.Inflect(fixdWord, "gent", "sing"); !ok || got != fixdWord {
			t.Errorf("Inflect(%q, gent, sing) = (%q, %v), want (%q, true)", fixdWord, got, ok, fixdWord)
		}
		if got, ok := lem.InflectPhrase("подробное "+fixdWord, "gent", "sing"); !ok || got != "подробного "+fixdWord {
			t.Errorf("InflectPhrase(подробное %s, gent) = (%q, %v), want (%q, true)", fixdWord, got, ok, "подробного "+fixdWord)
		}
		if got := lem.AgreeNumber(5, fixdWord); got != "5 "+fixdWord {
			t.Errorf("AgreeNumber(5, %q) = %q, want %q", fixdWord, got, "5 "+fixdWord)
		}
	}

	// небыстро: primary ADVB + secondary ADJS candidate must both be preserved
	adv := lem.Analyze("небыстро")
	if !adv.InVocab || !adv.Known || adv.POS != "ADVB" || adv.Lemma != "небыстро" || !adv.IsHomonym {
		t.Errorf("Analyze(небыстро) = %+v, want InVocab/Known ADVB homonym", adv)
	}
	hasAdvCand, hasAdjsCand := false, false
	for _, c := range adv.Candidates {
		if c.Lemma == "небыстро" && c.POS == "ADVB" {
			hasAdvCand = true
		}
		if c.Lemma == "небыстрый" && c.POS == "ADJS" {
			hasAdjsCand = true
		}
	}
	if !hasAdvCand || !hasAdjsCand {
		t.Errorf("Analyze(небыстро).Candidates = %+v, want both (небыстро/ADVB) and (небыстрый/ADJS)", adv.Candidates)
	}

	// бад: primary masculine declension + secondary feminine "бада" candidate preserved on бада/баде
	for _, form := range []string{"бад", "бада", "баду", "бадом", "баде", "бады", "бадов", "бадам", "бадами", "бадах"} {
		info := lem.Analyze(form)
		if !info.InVocab || !info.Known || info.POS != "NOUN" || info.Gender != "masc" || info.Lemma != "бад" {
			t.Errorf("Analyze(%q) = %+v, want InVocab/Known NOUN masc lemma=бад", form, info)
		}
	}
	if got := lem.AgreeNumber(5, "бад"); got != "5 бадов" {
		t.Errorf("AgreeNumber(5, бад) = %q, want %q", got, "5 бадов")
	}
	if gram, ok := lem.TypeGram("бад"); !ok || gram.Gender != "masc" || gram.Number != "sing" {
		t.Errorf("TypeGram(бад) = (%+v, %v), want (masc/sing, true)", gram, ok)
	}
	if got, ok := lem.AgreeAdjective("новая", "бад"); !ok || got != "новый" {
		t.Errorf("AgreeAdjective(новая, бад) = (%q, %v), want (новый, true)", got, ok)
	}
	if got, ok := lem.AgreeAdjective("новый", "бад"); ok || got != "новый" {
		t.Errorf("AgreeAdjective(новый, бад) = (%q, %v), want (новый, false)", got, ok)
	}

	for _, tc := range []struct {
		form        string
		wantBadCase string
		wantAltCase string
		wantNomn    bool
	}{
		{"бада", "gent", "nomn", true},
		{"баде", "loct", "loct", false},
	} {
		info := lem.Analyze(tc.form)
		if !info.IsHomonym {
			t.Errorf("Analyze(%q): expected IsHomonym=true, got %+v", tc.form, info)
		}
		if info.HasNomnNoun != tc.wantNomn {
			t.Errorf("Analyze(%q).HasNomnNoun = %v, want %v", tc.form, info.HasNomnNoun, tc.wantNomn)
		}
		hasMasc, hasFemn := false, false
		for _, c := range info.Candidates {
			if c.Lemma == "бад" && c.POS == "NOUN" && c.Gender == "masc" && slices.Contains(c.Cases, tc.wantBadCase) {
				hasMasc = true
			}
			if c.Lemma == "бада" && c.POS == "NOUN" && c.Gender == "femn" && slices.Contains(c.Cases, tc.wantAltCase) {
				hasFemn = true
			}
		}
		if !hasMasc || !hasFemn {
			t.Errorf("Analyze(%q).Candidates = %+v, want both бад(masc,%s) and бада(femn,%s)", tc.form, info.Candidates, tc.wantBadCase, tc.wantAltCase)
		}
	}
	if !lem.PrepGoverns("в", "баде") || !lem.PrepGoverns("к", "баде") {
		t.Errorf("PrepGoverns for баде failed: в=%v, к=%v", lem.PrepGoverns("в", "баде"), lem.PrepGoverns("к", "баде"))
	}

	// 3. Previously closed feedback words stay green (regression guard)
	for _, w := range []string{
		"фитинговых", "задвоить", "акционный", "ритейлеры", "даркстор",
		"стриминговых", "вентзазор", "рассинхронизация", "предзаполненный",
		"фьючерса", "нит",
	} {
		info := lem.Analyze(w)
		if !info.InVocab || !info.Known || info.POS == "" {
			t.Errorf("Analyze(%q) regression: %+v", w, info)
		}
	}

	// 4. General-language abbreviations: verify exact gender, number, Pltm, Candidates, and AgreeAdjective
	abbrCases := []struct {
		word      string
		gender    string
		number    string
		pltm      bool
		agreeWord string
		agreeOK   bool
	}{
		// Masculine
		{"двс", "masc", "both", false, "новый", true},
		{"впн", "masc", "both", false, "новый", true},
		{"дпк", "masc", "both", false, "новый", true},
		{"пва", "masc", "both", false, "новый", true},
		{"огэ", "masc", "both", false, "новый", true},
		{"гур", "masc", "both", false, "новый", true},
		{"пэт", "masc", "both", false, "новый", true},
		{"грм", "masc", "both", false, "новый", true},
		{"авр", "masc", "both", false, "новый", true},
		{"эбу", "masc", "both", false, "новый", true},
		{"гвл", "masc", "both", false, "новый", true},
		{"гкл", "masc", "both", false, "новый", true},
		{"птс", "masc", "both", false, "новый", true},
		{"эур", "masc", "both", false, "новый", true},
		{"ггц", "masc", "both", false, "новый", true},
		{"мгц", "masc", "both", false, "новый", true},
		{"мач", "masc", "both", false, "новый", true},
		{"ппр", "masc", "both", false, "новый", true},
		{"ппу", "masc", "both", false, "новый", true},
		{"пвз", "masc", "both", false, "новый", true},
		{"дцп", "masc", "sing", false, "новый", true},
		{"мкд", "masc", "both", false, "новый", true},
		{"кср", "masc", "both", false, "новый", true},
		{"дхо", "masc", "both", false, "новый", true},
		// Feminine
		{"гбц", "femn", "both", false, "новая", true},
		{"двп", "femn", "both", false, "новая", true},
		{"шим", "femn", "both", false, "новая", true},
		{"сдо", "femn", "both", false, "новая", true},
		{"мрт", "femn", "both", false, "новая", true},
		{"впр", "femn", "both", false, "новая", true},
		{"атм", "femn", "both", false, "новая", true},
		{"гис", "femn", "both", false, "новая", true},
		{"цсп", "femn", "both", false, "новая", true},
		{"скс", "femn", "both", false, "новая", true},
		{"птф", "femn", "both", false, "новая", true},
		// Neuter
		{"снт", "neut", "both", false, "новое", true},
		{"чпу", "neut", "both", false, "новое", true},
		{"гбо", "neut", "both", false, "новое", true},
		{"доу", "neut", "both", false, "новое", true},
		{"гвс", "neut", "sing", false, "новое", true},
		{"узо", "neut", "both", false, "новое", true},
		// Pluralia tantum
		{"пуэ", "", "plur", true, "новые", true},
		{"гдз", "", "plur", true, "новые", true},
		{"ттх", "", "plur", true, "новые", true},
		{"овз", "", "plur", true, "новые", true},
		{"мгн", "", "plur", true, "новые", true},
		// Ambiguous gender across common expansions -> no fabricated gender, AgreeAdjective returns false
		{"смд", "", "both", false, "новый", false},
		{"ппс", "", "both", false, "новый", false},
		{"зип", "", "both", false, "новый", false},
		{"тгк", "", "both", false, "новый", false},
		{"усб", "", "both", false, "новый", false},
	}
	if len(abbrCases) != 51 {
		t.Fatalf("expected 51 abbreviation test cases, got %d", len(abbrCases))
	}
	for _, tc := range abbrCases {
		info := lem.Analyze(tc.word)
		if !info.InVocab || !info.Known || info.POS != "NOUN" || !info.Fixd || info.Lemma != tc.word {
			t.Errorf("Analyze(%q) = %+v, want InVocab/Known NOUN Fixd", tc.word, info)
			continue
		}
		if info.Gender != tc.gender || info.Number != tc.number || info.Pltm != tc.pltm {
			t.Errorf("Analyze(%q) = (gender=%q, number=%q, pltm=%v), want (%q, %q, %v)",
				tc.word, info.Gender, info.Number, info.Pltm, tc.gender, tc.number, tc.pltm)
		}
		if len(info.Candidates) == 0 || info.Candidates[0].Gender != tc.gender {
			t.Errorf("Analyze(%q).Candidates = %+v, want primary candidate gender %q", tc.word, info.Candidates, tc.gender)
		}
		// Check AgreeAdjective with both masculine ("новый") and feminine ("новая") inputs:
		// AgreeAdjective returns (form, changed), so unchanged form yields ok=false.
		gram, gramOK := lem.TypeGram(tc.word)
		if gramOK != tc.agreeOK {
			t.Errorf("TypeGram(%q) = (%+v, %v), want ok=%v", tc.word, gram, gramOK, tc.agreeOK)
		}
		gotMasc, chMasc := lem.AgreeAdjective("новый", tc.word)
		wantChMasc := tc.agreeOK && tc.agreeWord != "новый"
		wantFormMasc := "новый"
		if tc.agreeOK {
			wantFormMasc = tc.agreeWord
		}
		if chMasc != wantChMasc || gotMasc != wantFormMasc {
			t.Errorf("AgreeAdjective(новый, %q) = (%q, %v), want (%q, %v)", tc.word, gotMasc, chMasc, wantFormMasc, wantChMasc)
		}
		gotFemn, chFemn := lem.AgreeAdjective("новая", tc.word)
		wantChFemn := tc.agreeOK && tc.agreeWord != "новая"
		wantFormFemn := "новая"
		if tc.agreeOK {
			wantFormFemn = tc.agreeWord
		}
		if chFemn != wantChFemn || gotFemn != wantFormFemn {
			t.Errorf("AgreeAdjective(новая, %q) = (%q, %v), want (%q, %v)", tc.word, gotFemn, chFemn, wantFormFemn, wantChFemn)
		}
	}
	// Explicit singular automotive collocations must stay intact
	if got, ch := lem.AgreeAdjective("левая", "ПТФ"); ch || got != "левая" {
		t.Errorf("AgreeAdjective(левая, ПТФ) = (%q, %v), want (левая, false)", got, ch)
	}
	if got, ch := lem.AgreeAdjective("левый", "ДХО"); ch || got != "левый" {
		t.Errorf("AgreeAdjective(левый, ДХО) = (%q, %v), want (левый, false)", got, ch)
	}
}
