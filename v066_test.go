package rulemma_test

import (
	"slices"
	"testing"

	"github.com/DimaKorshikov/rulemma"
)

func TestV066HyphenatedCodesAndFeedbackLexicon(t *testing.T) {
	lem := mustLoadTest(t)

	// 1. Protect short 1..3-char prefix/suffix segments inside hyphenated alphanumeric codes
	for _, code := range []string{
		"ел-11м-15", "ту-154", "те-100", "та-20", "ем-5", "им-12", "ее-10", "об-15", "их-5",
		"100-ту", "220-ем", "15-ел", "виз-15", "дам-10", "ела-5", "бос-2", "дут-12", "хил-3",
		"3-дня", "5-лет",
	} {
		got, src := lem.LookupWord(code)
		if got != code || src != rulemma.SourceOOV {
			t.Errorf("LookupWord(%q) = (%q, %q), want (%q, oov)", code, got, src, code)
		}
	}
	// Whole-token override wins on alphanumeric hyphenated codes, while component-level override
	// on a short 1..3-char segment does not rewrite the code.
	ovWhole, err := lem.WithOverridesMap(map[string]string{"ел-11м-15": "реле-ел11", "ел": "кушать"})
	if err != nil {
		t.Fatalf("WithOverridesMap: %v", err)
	}
	if got, src := ovWhole.LookupWord("ел-11м-15"); got != "реле-ел11" || src != rulemma.SourceOverride {
		t.Errorf("whole override LookupWord(ел-11м-15) = (%q, %q), want (реле-ел11, override)", got, src)
	}
	if got, src := ovWhole.LookupWord("ел-12"); got != "ел-12" || src != rulemma.SourceOOV {
		t.Errorf("component override must not rewrite short digit-code segment: LookupWord(ел-12) = (%q, %q), want (ел-12, oov)", got, src)
	}
	if got := lem.LemmatizeString("реле контроля фаз ЕЛ-11М-15"); got != "реле контроль фаза ел-11м-15" {
		t.Errorf("LemmatizeString(ЕЛ-11М-15) = %q", got)
	}
	if got := lem.KeyWithOptions("реле контроля фаз ЕЛ-11М-15", rulemma.KeyOptions{Semantic: true, Profile: "technical"}); got != "ел-11м-15 контроль реле фаза" {
		t.Errorf("KeyWithOptions(technical, ЕЛ-11М-15) = %q", got)
	}

	// Still lemmatize full inflected words (>=4 runes) attached to numbers via hyphen
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"3-комнатной", "3-комнатный"},
		{"5-литровые", "5-литровый"},
		{"10-летнего", "10-летний"},
		{"2-местную", "2-местный"},
		{"3-фазных", "3-фазный"},
		{"4-тактного", "4-тактный"},
		{"дома-2", "дом-2"},
		{"блока-15", "блок-15"},
		{"айфона-15", "айфон-15"},
		{"усть-катаве", "усть-катав"},
	} {
		if got := lem.Word(tc.in); got != tc.want {
			t.Errorf("Word(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// 2. штабелер: full masculine paradigm (previously distorted to femn штабелера)
	for _, form := range []string{
		"штабелер", "штабелера", "штабелеру", "штабелером", "штабелере",
		"штабелеры", "штабелеров", "штабелерам", "штабелерами", "штабелерах",
	} {
		info := lem.Analyze(form)
		if !info.InVocab || !info.Known || info.POS != "NOUN" || info.Gender != "masc" || info.Lemma != "штабелер" {
			t.Errorf("Analyze(%q) = %+v, want InVocab/Known NOUN masc штабелер", form, info)
		}
		if info.IsHomonym {
			t.Errorf("Analyze(%q): unexpected homonym candidates %+v", form, info.Candidates)
		}
	}
	if got := lem.AgreeNumber(5, "штабелер"); got != "5 штабелеров" {
		t.Errorf("AgreeNumber(5, штабелер) = %q, want %q", got, "5 штабелеров")
	}
	if got, ok := lem.AgreeAdjective("новая", "штабелер"); !ok || got != "новый" {
		t.Errorf("AgreeAdjective(новая, штабелер) = (%q, %v), want (новый, true)", got, ok)
	}

	// 3. ортониксия: feminine sgtm medical/podology noun
	for _, form := range []string{"ортониксия", "ортониксии", "ортониксию", "ортониксией"} {
		info := lem.Analyze(form)
		if !info.InVocab || !info.Known || info.POS != "NOUN" || info.Gender != "femn" || info.Lemma != "ортониксия" {
			t.Errorf("Analyze(%q) = %+v, want InVocab/Known NOUN femn ортониксия", form, info)
		}
	}
	if got := lem.LemmatizeString("круглогубцы для ортониксии"); got != "круглогубцы для ортониксия" {
		t.Errorf("LemmatizeString(круглогубцы для ортониксии) = %q", got)
	}

	// 4. никах: full masculine paradigm with preserved OpenCorpora alternatives (ник masc loct, ника femn loct) on никах
	for _, form := range []string{
		"никах", "никаха", "никаху", "никахом", "никахе",
		"никахи", "никахов", "никахам", "никахами", "никахах",
	} {
		info := lem.Analyze(form)
		if !info.InVocab || !info.Known || info.POS != "NOUN" || info.Gender != "masc" || info.Lemma != "никах" {
			t.Errorf("Analyze(%q) = %+v, want InVocab/Known NOUN masc никах", form, info)
		}
	}
	nik := lem.Analyze("никах")
	if !nik.IsHomonym || !nik.HasNomnNoun {
		t.Errorf("Analyze(никах) = %+v, want IsHomonym=true HasNomnNoun=true", nik)
	}
	if len(nik.Candidates) == 0 || nik.Candidates[0].Lemma != "никах" {
		t.Errorf("Analyze(никах).Candidates[0] = %+v, want primary никах", nik.Candidates)
	}
	hasNik := slices.ContainsFunc(nik.Candidates, func(c rulemma.Candidate) bool {
		return c.Lemma == "ник" && c.POS == "NOUN" && c.Gender == "masc" && slices.Contains(c.Cases, "loct")
	})
	hasNika := slices.ContainsFunc(nik.Candidates, func(c rulemma.Candidate) bool {
		return c.Lemma == "ника" && c.POS == "NOUN" && c.Gender == "femn" && slices.Contains(c.Cases, "loct")
	})
	if !hasNik || !hasNika {
		t.Errorf("Analyze(никах).Candidates = %+v, want both ник(masc,loct) and ника(femn,loct)", nik.Candidates)
	}
	if got, ok := lem.InflectWithOptions("никах", "nomn", "sing", rulemma.InflectOptions{Lemma: "ник", Gender: "masc"}); !ok || got != "ник" {
		t.Errorf("InflectWithOptions(никах, nomn, sing, lemma=ник) = (%q, %v), want (ник, true)", got, ok)
	}
	if got := lem.AgreeNumber(5, "никах"); got != "5 никахов" {
		t.Errorf("AgreeNumber(5, никах) = %q, want %q", got, "5 никахов")
	}
	if got := lem.Word("ник"); got != "ник" {
		t.Errorf("Word(ник) = %q, want ник", got)
	}

	// 5. v0.6.6: OOV adjectives previously hijacked to stressed -ой by pymorphy3 UnknownPrefixAnalyzer
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"пейнтбольная", "пейнтбольный"},
		{"пейнтбольное", "пейнтбольный"},
		{"пейнтбольные", "пейнтбольный"},
		{"пейнтбольного", "пейнтбольный"},
		{"пейнтбольной", "пейнтбольный"},
		{"страйкбольного", "страйкбольный"},
		{"страйкбольную", "страйкбольный"},
		{"орбибольная", "орбибольный"},
		{"орбибольного", "орбибольный"},
		{"уходовая", "уходовый"},
		{"уходовое", "уходовый"},
		{"уходовые", "уходовый"},
		{"уходовой", "уходовый"},
		{"йогуртовая", "йогуртовый"},
		{"йогуртовые", "йогуртовый"},
		{"йогуртовой", "йогуртовый"},
		{"эластановая", "эластановый"},
		{"легкосплавная", "легкосплавный"},
		{"бэушные", "бэушный"},
		{"придверная", "придверный"},
		{"трехцветная", "трехцветный"},
		{"нюдовое", "нюдовый"},
		{"денимовое", "денимовый"},
		{"тафтовое", "тафтовый"},
		{"шипровое", "шипровый"},
		{"спотовые", "спотовый"},
		// Genuine stressed -ой compounds must stay untouched
		{"термоклеевая", "термоклеевой"},
		{"светошумовая", "светошумовой"},
		{"трехскоростная", "трехскоростной"},
		{"укрывное", "укрывной"},
		{"тяжелобольных", "тяжелобольной"},
		{"онкобольных", "онкобольной"},
	} {
		if got := lem.Word(tc.in); got != tc.want {
			t.Errorf("Word(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got, ok := lem.AgreeAdjective("пейнтбольный", "маска"); !ok || got != "пейнтбольная" {
		t.Errorf("AgreeAdjective(пейнтбольный, маска) = (%q, %v), want (пейнтбольная, true)", got, ok)
	}
	if got := lem.LemmatizeString("маска пейнтбольная dye i4"); got != "маска пейнтбольный dye i4" {
		t.Errorf("LemmatizeString(маска пейнтбольная dye i4) = %q", got)
	}
	if got := lem.LemmatizeString("уходовая косметика"); got != "уходовый косметика" {
		t.Errorf("LemmatizeString(уходовая косметика) = %q", got)
	}
	if got, src := lem.LookupWord("денимовое"); got != "денимовый" || src != rulemma.SourceDict {
		t.Errorf("LookupWord(денимовое) = (%q, %q), want (денимовый, dict)", got, src)
	}
	if got, src := lem.LookupWord("денимовый"); got != "денимовый" || src != rulemma.SourceDict {
		t.Errorf("LookupWord(денимовый) = (%q, %q), want (денимовый, dict)", got, src)
	}

	// 6. v0.6.6: Materialized unambiguous OpenCorpora INFN in morph.tsv.gz + unified verb-first order
	// across Analyze, Inflect, and PrepGoverns (covers -ать/-ить/-еть/-сти/-зти/-сть/-чь without runtime prefix guessing).
	for _, inf := range []string{
		"намотать", "перемотать", "отмотать", "размотать", "подмотать",
		"переснимать", "отсоединить", "полистать", "недостать",
		"присесть", "подсесть", "пересесть",
		"переклеить", "отклеить", "перекрасить", "прикрутить", "зачистить",
		"прогреть", "перегореть",
		"сплести", "заплести", "расплести", "довезти", "разжечь", "сберечь", "выстричь",
	} {
		info := lem.Analyze(inf)
		if !info.Known || info.Inferred || info.POS != "INFN" || len(info.Cases) != 0 || info.HasNoun {
			t.Errorf("Analyze(%q) = %+v, want Known=true Inferred=false POS=INFN Cases=[] HasNoun=false", inf, info)
		}
		if got, ok := lem.Inflect(inf, "gent", "sing"); ok || got != inf {
			t.Errorf("Inflect(%q, gent, sing) = (%q, %v), want unchanged (%q, false)", inf, got, ok, inf)
		}
		if lem.PrepGoverns("о", inf) {
			t.Errorf("PrepGoverns(о, %q) = true, want false", inf)
		}
	}
	// Imperatives, unprefixed nouns, interjections, and closed-class non-infinitives must NOT become INFN
	for _, nonInf := range []string{
		"срасти", "разрасти", "провозвести", "предвести", "предвозвести", "сгусти", "загусти",
		"пажить", "сыромять", "хохлать", "скопыть", "исполать",
		"заметь", "пометь", "ничуть", "подстать", "совести", "повести",
	} {
		info := lem.Analyze(nonInf)
		if info.POS == "INFN" {
			t.Errorf("Analyze(%q) unexpectedly classified as INFN: %+v", nonInf, info)
		}
	}
	// True compound & productive nouns on -ть/-чь/-ость/-есть must keep NOUN femn, real inflection, and PrepGoverns
	for _, tc := range []struct {
		nomn string
		loct string
	}{
		{"стеклонить", "стеклонити"},
		{"электросеть", "электросети"},
		{"фотопечать", "фотопечати"},
		{"видеопамять", "видеопамяти"},
		{"автокровать", "автокровати"},
		{"электропечь", "электропечи"},
		{"износостойкость", "износостойкости"},
		{"суперстойкость", "суперстойкости"},
	} {
		info := lem.Analyze(tc.nomn)
		if !info.Known || info.POS != "NOUN" || info.Gender != "femn" {
			t.Errorf("Analyze(%q) = %+v, want Known=true NOUN femn", tc.nomn, info)
		}
		if got, ok := lem.Inflect(tc.nomn, "loct", "sing"); !ok || got != tc.loct {
			t.Errorf("Inflect(%q, loct, sing) = (%q, %v), want (%q, true)", tc.nomn, got, ok, tc.loct)
		}
		if !lem.PrepGoverns("о", tc.loct) {
			t.Errorf("PrepGoverns(о, %q) = false, want true", tc.loct)
		}
	}
}
