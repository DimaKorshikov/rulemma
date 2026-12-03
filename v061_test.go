package rulemma

import (
	"testing"
)

func TestV061ProductiveInflectionAndYo(t *testing.T) {
	lem, err := Load("data")
	if err != nil {
		t.Fatalf("Load(data): %v", err)
	}

	// 1. Real-world catalog nouns previously uninflected (gent, plur & oblique cases) + ё preservation.
	inflectCases := []struct {
		word   string
		cas    string
		num    string
		want   string
		wantOK bool
	}{
		{"шуруповерт", "gent", "plur", "шуруповертов", true},
		{"шуруповёрт", "gent", "plur", "шуруповёртов", true},
		{"шуруповёрт", "gent", "sing", "шуруповёрта", true},
		{"отвёртка", "gent", "plur", "отвёрток", true},
		{"Ёршик", "gent", "plur", "Ёршиков", true},
		{"ковёр", "gent", "plur", "ковров", true},
		{"отпариватель", "gent", "plur", "отпаривателей", true},
		{"шлифмашина", "gent", "plur", "шлифмашин", true},
		{"шашлычница", "gent", "plur", "шашлычниц", true},
		{"бокорезы", "gent", "plur", "бокорезов", true},
		{"материнка", "gent", "plur", "материнок", true},
		{"флягодержатель", "gent", "plur", "флягодержателей", true},
		{"гофролист", "gent", "plur", "гофролистов", true},
		{"скобоудалитель", "gent", "plur", "скобоудалителей", true},
		{"рашгард", "gent", "plur", "рашгардов", true},
		{"плейсмат", "gent", "plur", "плейсматов", true},
		{"грипса", "gent", "plur", "грипс", true},
		{"грипсы", "gent", "plur", "грипс", true},
		{"типса", "gent", "plur", "типс", true},
		{"типсы", "gent", "plur", "типс", true},
		{"пиньята", "gent", "plur", "пиньят", true},
		{"пиньяты", "gent", "plur", "пиньят", true},
		{"теплопушка", "gent", "plur", "теплопушек", true},
		{"термоголовка", "gent", "plur", "термоголовок", true},
		{"паетки", "gent", "plur", "паеток", true},
		{"подсачек", "gent", "plur", "подсачков", true},
		{"сухпаек", "gent", "plur", "сухпайков", true},
		{"грызунок", "gent", "plur", "грызунков", true},
		{"билинзы", "gent", "plur", "билинз", true},
		{"рольставни", "gent", "plur", "рольставней", true},
		{"соленья", "gent", "plur", "солений", true},
		{"дарсонваль", "gent", "plur", "дарсонвалей", true},
		{"настолки", "gent", "plur", "настолок", true},
		{"бак", "gent", "plur", "баков", true},
		{"гидробак", "gent", "plur", "гидробаков", true},
		{"автозапчасти", "gent", "plur", "автозапчастей", true},
		{"мезонити", "gent", "plur", "мезонитей", true},
		{"мобиль", "gent", "plur", "мобилей", true},
		{"дискошар", "gent", "plur", "дискошаров", true},
		{"агроволокно", "gent", "plur", "агроволокон", true},
		{"пулелейка", "gent", "plur", "пулелеек", true},
		{"бронеплита", "gent", "plur", "бронеплит", true},
		{"формикарий", "gent", "plur", "формикариев", true},
		{"сухпай", "gent", "plur", "сухпаев", true},
		{"сталька", "gent", "plur", "сталек", true},
		{"воздушка", "gent", "plur", "воздушек", true},
		{"омывайка", "gent", "plur", "омываек", true},
		{"адаптогены", "gent", "plur", "адаптогенов", true},
		{"аквашузы", "gent", "plur", "аквашузов", true},
		{"хондропротекторы", "gent", "plur", "хондропротекторов", true},
		// Multi-hyphen hybrid technical compounds
		{"wi-fi-адаптер", "gent", "plur", "wi-fi-адаптеров", true},
		{"blu-ray-плеер", "gent", "plur", "blu-ray-плееров", true},
		{"usb-флеш-накопитель", "gent", "plur", "usb-флеш-накопителей", true},
		// Alternation ё <-> е across slots: drop ё on non-ё slots while preserving stressed ё on ё slots
		{"звёзды", "nomn", "sing", "звезда", true},
		{"звёзды", "nomn", "plur", "звёзды", true},
		{"звёзды", "datv", "plur", "звёздам", true},
		{"сёстры", "nomn", "sing", "сестра", true},
		{"сёстры", "datv", "plur", "сёстрам", true},
		{"сёстры", "gent", "plur", "сестёр", true},
		{"сестёр", "datv", "plur", "сёстрам", true},
		{"сестёр", "nomn", "sing", "сестра", true},
		{"жильё", "ablt", "sing", "жильём", true},
		{"жильё", "loct", "sing", "жилье", true},
		{"колёса", "nomn", "sing", "колесо", true},
		{"колёса", "ablt", "plur", "колёсами", true},
		{"минивёдра", "datv", "plur", "минивёдрам", true},
		{"минивёдра", "nomn", "sing", "миниведро", true},
		{"автоколёса", "ablt", "plur", "автоколёсами", true},
		{"автоколёса", "nomn", "sing", "автоколесо", true},
		{"слёзы", "gent", "plur", "слёз", true},
		{"слёзы", "datv", "plur", "слезам", true},
		{"слёзы", "nomn", "sing", "слеза", true},
		{"котёнок", "gent", "sing", "котёнка", true},
		{"котёнок", "nomn", "plur", "котята", true},
		{"зёрна", "nomn", "sing", "зерно", true},
		{"ёж", "ablt", "sing", "ежом", true},
		{"ёж", "nomn", "sing", "ёж", true},
		{"ковёр", "nomn", "sing", "ковёр", true},
		{"чёрный", "gent", "plur", "чёрных", true},
		// Guards: OOV verbs & short participles must not be inflected as masculine nouns (P1-3)
		{"вайбкодер", "gent", "plur", "вайбкодеров", true},
		{"вайбкодер", "accs", "sing", "вайбкодера", true},
		{"вайбкодер", "accs", "plur", "вайбкодеров", true},
		{"шифранул", "gent", "plur", "шифранул", false},
		{"задеплоил", "gent", "plur", "задеплоил", false},
		{"зарефакторен", "gent", "plur", "зарефакторен", false},
		{"морозит", "gent", "plur", "морозит", false},
		// Guards: acronyms & indeclinable loanwords stay intact
		{"авдт", "gent", "plur", "авдт", false},
		{"ГРПШ", "gent", "plur", "ГРПШ", false},
		{"ТНВД", "gent", "plur", "ТНВД", false},
		{"бсаа", "gent", "plur", "бсаа", false},
		{"тофу", "gent", "plur", "тофу", false},
		{"маршмеллоу", "gent", "plur", "маршмеллоу", true},
		{"киноа", "gent", "plur", "киноа", true},
		{"васаби", "gent", "plur", "васаби", true},
		{"смарт", "gent", "plur", "смарт", false},
		{"получат", "gent", "plur", "получат", false},
		{"полутора", "gent", "plur", "полутора", false},
	}
	for _, tc := range inflectCases {
		got, ok := lem.Inflect(tc.word, tc.cas, tc.num)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("Inflect(%q, %q, %q) = (%q, %v), want (%q, %v)",
				tc.word, tc.cas, tc.num, got, ok, tc.want, tc.wantOK)
		}
	}

	// 2. Phrases: Fixd analytical prefixes, productive heads, adjectives & numeral agreement.
	phraseCases := []struct {
		phrase string
		cas    string
		num    string
		want   string
		wantOK bool
	}{
		{"авто палатка", "gent", "plur", "авто палаток", true},
		{"авто ключ", "gent", "plur", "авто ключей", true},
		{"авто одеяло", "gent", "plur", "авто одеял", true},
		{"аудио кабель", "gent", "plur", "аудио кабелей", true},
		{"видео карта", "gent", "plur", "видео карт", true},
		{"bluetooth аудио адаптер", "gent", "plur", "bluetooth аудио адаптеров", true},
		{"эко кожа", "gent", "sing", "эко кожи", true},
		{"смарт тв приставка", "gent", "plur", "смарт тв приставок", true},
		{"лайт стик", "gent", "plur", "лайт стиков", true},
		{"гелевые типсы", "gent", "plur", "гелевых типс", true},
		{"беспроводной шуруповёрт", "gent", "plur", "беспроводных шуруповёртов", true},
		{"угловая шлифмашина", "gent", "plur", "угловых шлифмашин", true},
		{"2026г шуруповерт", "gent", "plur", "2026г шуруповертов", true},
		{"бак для бани", "gent", "plur", "баков для бани", true},
		{"новый вайбкодер", "accs", "sing", "нового вайбкодера", true},
		{"новый вайбкодер", "accs", "plur", "новых вайбкодеров", true},
		{"новый энкодер", "accs", "sing", "новый энкодер", true},
		{"новый кибержурналист", "accs", "sing", "нового кибержурналиста", true},
		{"новый кибержурналист", "accs", "plur", "новых кибержурналистов", true},
		{"новый сопоручитель", "accs", "sing", "нового сопоручителя", true},
		{"новый сопоручитель", "accs", "plur", "новых сопоручителей", true},
		{"новый госпредставитель", "accs", "sing", "нового госпредставителя", true},
		{"новый госпредставитель", "accs", "plur", "новых госпредставителей", true},
		{"новый отпариватель", "accs", "sing", "новый отпариватель", true},
		{"новый отпариватель", "accs", "plur", "новые отпариватели", true},
		{"новые госчиновники", "accs", "plur", "новых госчиновников", true},
		{"новые госчиновники", "accs", "sing", "нового госчиновника", true},
		{"новые партработники", "accs", "plur", "новых партработников", true},
		{"новые партработники", "accs", "sing", "нового партработника", true},
		{"новые госполиклиники", "accs", "sing", "новую госполиклинику", true},
		{"новые госполиклиники", "gent", "plur", "новых госполиклиник", true},
		{"новые госфабрики", "accs", "sing", "новую госфабрику", true},
		{"новые госфабрики", "gent", "plur", "новых госфабрик", true},
		{"новые минитрусики", "accs", "sing", "новые минитрусики", true},
		{"новая соучредительница", "accs", "plur", "новых соучредительниц", true},
		{"новая шашлычница", "accs", "plur", "новые шашлычницы", true},
		{"беспроводной шуруповерт", "accs", "sing", "беспроводной шуруповерт", true},
		// Guard: genuine Fixd heads stay intact
		{"авто с пробегом", "gent", "plur", "авто с пробегом", true},
		{"акб пылесоса", "gent", "plur", "акб пылесоса", true},
		{"usb флеш", "gent", "plur", "usb флеш", false},
	}
	for _, tc := range phraseCases {
		got, ok := lem.InflectPhrase(tc.phrase, tc.cas, tc.num)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("InflectPhrase(%q, %q, %q) = (%q, %v), want (%q, %v)",
				tc.phrase, tc.cas, tc.num, got, ok, tc.want, tc.wantOK)
		}
	}

	if got := lem.AgreeNumber(5, "угловая шлифмашина"); got != "5 угловых шлифмашин" {
		t.Errorf("AgreeNumber(5, угловая шлифмашина) = %q, want %q", got, "5 угловых шлифмашин")
	}
	if got := lem.AgreeNumber(2, "беспроводной шуруповёрт"); got != "2 беспроводных шуруповёрта" {
		t.Errorf("AgreeNumber(2, беспроводной шуруповёрт) = %q, want %q", got, "2 беспроводных шуруповёрта")
	}
	if got := lem.AgreeNumber(5, "зарефакторен"); got != "5 зарефакторен" {
		t.Errorf("AgreeNumber(5, зарефакторен) = %q, want %q", got, "5 зарефакторен")
	}

	// P0 regression: adversarial user overrides mapping singular -> plural must never recurse infinitely.
	advOv, err := lem.WithOverridesMap(map[string]string{
		"москитка": "москитки",
		"пиньята":  "пиньяты",
		"обручалка": "обручалки",
	})
	if err != nil {
		t.Fatalf("WithOverridesMap(adversarial): %v", err)
	}
	for _, w := range []string{"москитки", "пиньяты", "обручалки"} {
		_, _ = advOv.Inflect(w, "gent", "plur")
		_ = advOv.AllForms(w)
	}

	// P2-1 regression: AllForms and Analyze parity for multi-hyphen & productive OOV nouns.
	hasForm := func(forms []string, want string) bool {
		for _, f := range forms {
			if f == want {
				return true
			}
		}
		return false
	}
	if !hasForm(lem.AllForms("wi-fi-адаптер"), "wi-fi-адаптеров") {
		t.Errorf("AllForms(wi-fi-адаптер) missing wi-fi-адаптеров: %v", lem.AllForms("wi-fi-адаптер"))
	}
	if !hasForm(lem.AllForms("диван-кровать"), "диванов-кроватей") {
		t.Errorf("AllForms(диван-кровать) missing диванов-кроватей: %v", lem.AllForms("диван-кровать"))
	}
	if !hasForm(lem.AllForms("кресло-кровать"), "кресел-кроватей") {
		t.Errorf("AllForms(кресло-кровать) missing кресел-кроватей: %v", lem.AllForms("кресло-кровать"))
	}
	if !hasForm(lem.AllForms("вайбкодер"), "вайбкодеров") {
		t.Errorf("AllForms(вайбкодер) missing вайбкодеров: %v", lem.AllForms("вайбкодер"))
	}
	if an := lem.Analyze("вайбкодер"); an.POS != "NOUN" || an.Gender != "masc" || an.Animacy != "anim" {
		t.Errorf("Analyze(вайбкодер) = %+v, want POS=NOUN Gender=masc Animacy=anim", an)
	}
	if an := lem.Analyze("энкодер"); an.POS != "NOUN" || an.Gender != "masc" || an.Animacy != "inan" {
		t.Errorf("Analyze(энкодер) = %+v, want POS=NOUN Gender=masc Animacy=inan", an)
	}
	if an := lem.Analyze("кибержурналист"); an.POS != "NOUN" || an.Gender != "masc" || an.Animacy != "anim" {
		t.Errorf("Analyze(кибержурналист) = %+v, want POS=NOUN Gender=masc Animacy=anim", an)
	}
	if an := lem.Analyze("сопоручитель"); an.POS != "NOUN" || an.Gender != "masc" || an.Animacy != "anim" {
		t.Errorf("Analyze(сопоручитель) = %+v, want POS=NOUN Gender=masc Animacy=anim", an)
	}
	if an := lem.Analyze("госпредставитель"); an.POS != "NOUN" || an.Gender != "masc" || an.Animacy != "anim" {
		t.Errorf("Analyze(госпредставитель) = %+v, want POS=NOUN Gender=masc Animacy=anim", an)
	}
	if an := lem.Analyze("отпариватель"); an.POS != "NOUN" || an.Gender != "masc" || an.Animacy != "inan" {
		t.Errorf("Analyze(отпариватель) = %+v, want POS=NOUN Gender=masc Animacy=inan", an)
	}
	if an := lem.Analyze("госчиновники"); an.POS != "NOUN" || an.Animacy != "anim" {
		t.Errorf("Analyze(госчиновники) = %+v, want POS=NOUN Animacy=anim", an)
	}
	if an := lem.Analyze("соучредительница"); an.POS != "NOUN" || an.Gender != "femn" || an.Animacy != "anim" {
		t.Errorf("Analyze(соучредительница) = %+v, want POS=NOUN Gender=femn Animacy=anim", an)
	}
	if an := lem.Analyze("wi-fi-адаптер"); an.POS != "NOUN" || an.Gender != "masc" {
		t.Errorf("Analyze(wi-fi-адаптер) = %+v, want POS=NOUN Gender=masc", an)
	}
	if an := lem.Analyze("шифранул"); an.POS != "" {
		t.Errorf("Analyze(шифранул) = %+v, want empty POS", an)
	}
}

func TestV061PrepositionDisambiguation(t *testing.T) {
	lem, err := Load("data")
	if err != nil {
		t.Fatalf("Load(data): %v", err)
	}

	// Standalone words keep their primary OpenCorpora lemma.
	if got := lem.Word("стали"); got != "стать" {
		t.Errorf("Word(стали) = %q, want стать", got)
	}
	if got := lem.Word("пил"); got != "пить" {
		t.Errorf("Word(пил) = %q, want пить", got)
	}
	if got := lem.Word("другом"); got != "друг" {
		t.Errorf("Word(другом) = %q, want друг", got)
	}

	// Phrase-level preposition disambiguation (and false-positive guards).
	lemCases := []struct {
		text string
		want string
	}{
		{"нож из стали", "нож из сталь"},
		{"нож из нержавеющей стали", "нож из нержавеющий сталь"},
		{"кастрюля из легированной пищевой стали", "кастрюля из легированный пищевой сталь"},
		{"сверло по стали", "сверло по сталь"},
		{"краска для стали", "краска для сталь"},
		{"углерод в стали", "углерод в сталь"},
		{"они стали строить дом", "они стать строить дом"},
		{"в прошлом стали продавать", "в прошлый стать продавать"},
		{"в стране стали делать", "в страна стать делать"},
		{"для детей стали делать", "для ребенок стать делать"},
		{"с женой стали строить", "с жена стать строить"},
		// P1-2 clause-boundary guards: determiners & substantivized modifiers before verb+infinitive
		{"для всех начал действовать закон", "для весь начать действовать закон"},
		{"для взрослых начал действовать закон", "для взрослый начать действовать закон"},
		{"для взрослых начал работу клуб", "для взрослый начать работа клуб"},
		{"для новых начал", "для новый начало"},
		{"с одной стали брать плату", "с один стать брать плата"},
		{"в ванной стали менять плитку", "в ванная стать менять плитка"},
		{"в детской стали печь пироги", "в детский стать печь пирог"},
		{"из операционной стали вывозить больных", "из операционный стать вывозить больной"},
		{"из стали делать ножи", "из сталь делать нож"},
		{"из нержавеющей стали делать ножи", "из нержавеющий сталь делать нож"},
		{"печь из жаростойкой стали купить", "печь из жаростойкий сталь купить"},
		{"чехол для цепных пил купить", "чехол для цепной пила купить"},
		{"в легированной стали есть хром", "в легированный сталь есть хром"},
		{"угольник для торцевых пил", "угольник для торцевой пила"},
		{"он пил воду", "он пить вода"},
		{"гильзы для медных жил", "гильза для медный жила"},
		{"он жил в москве", "он жить в москва"},
		{"зенкер для седел клапанов", "зенкер для седло клапан"},
		{"он быстро седел", "он быстро седеть"},
		{"комплект для сменных сопел", "комплект для сменный сопло"},
		{"мебельный щит из ели", "мебельный щит из ель"},
		{"дети ели кашу", "ребенок есть каша"},
		{"уключины для весел", "уключина для весло"},
		{"станок для гибки шин", "станок для гибка шина"},
		{"насадка для запила плитки", "насадка для запил плитка"},
		{"пластина для отрезки", "пластина для отрезка"},
		{"отрезки трубы", "отрезок труба"},
		{"лоток для проводки кабеля", "лоток для проводка кабель"},
		{"в другом регионе", "в другой регион"},
		{"с другом в кино", "с друг в кино"},
		{"в сыром помещении", "в сырой помещение"},
		{"пицца с сыром", "пицца с сыр"},
		{"иглы для сапожного шила", "игла для сапожный шило"},
		{"она шила платье", "она шить платье"},
		{"средство от поросли вишни", "средство от поросль вишня"},
		{"раствор из гашеной извести", "раствор из гашеный известь"},
	}
	for _, tc := range lemCases {
		if got := lem.LemmatizeString(tc.text); got != tc.want {
			t.Errorf("LemmatizeString(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}

	// SemanticKey, LemmaKey, LemmatizeAll, KeyWithOptions parity.
	kAdj := lem.SemanticKey("кухонный нож стальной")
	kPrep := lem.SemanticKey("нож для кухни из стали")
	if kAdj != kPrep || kPrep != "кухня нож сталь" {
		t.Errorf("SemanticKey steel mismatch: adj=%q prep=%q, want 'кухня нож сталь'", kAdj, kPrep)
	}
	if got := lem.SemanticKey("нож из нержавеющей стали"); got != "нержавеющий нож сталь" {
		t.Errorf("SemanticKey(нож из нержавеющей стали) = %q, want 'нержавеющий нож сталь'", got)
	}
	lTxt, lKey, sKey := lem.LemmatizeAll("нож из нержавеющей стали")
	if lTxt != "нож из нержавеющий сталь" || lKey != "нержавеющий нож сталь" || sKey != "нержавеющий нож сталь" {
		t.Errorf("LemmatizeAll(нож из нержавеющей стали) = (%q, %q, %q)", lTxt, lKey, sKey)
	}
	techKey := lem.KeyWithOptions("лоток для проводки кабеля 20мм", KeyOptions{
		Semantic:        true,
		Profile:         "technical",
		BindPurposePrep: true,
	})
	if techKey != "20 для_проводка кабель лоток мм" {
		t.Errorf("KeyWithOptions(лоток для проводки кабеля 20мм) = %q, want '20 для_проводка кабель лоток мм'", techKey)
	}
	if got := lem.KeyWithOptions("для всех начал действовать закон", KeyOptions{Profile: "technical"}); got != "весь действовать закон начать" {
		t.Errorf("KeyWithOptions(для всех начал действовать закон) = %q, want 'весь действовать закон начать'", got)
	}
	if got := lem.KeyWithOptions("с одной стали брать плату", KeyOptions{Profile: "technical"}); got != "брать один плата стать" {
		t.Errorf("KeyWithOptions(с одной стали брать плату) = %q, want 'брать один плата стать'", got)
	}
	if got := lem.KeyWithOptions("из операционной стали вывозить больных", KeyOptions{Profile: "technical"}); got != "больной вывозить операционный стать" {
		t.Errorf("KeyWithOptions(из операционной стали вывозить больных) = %q, want 'больной вывозить операционный стать'", got)
	}
	if got := lem.KeyWithOptions("для взрослых начал работу клуб", KeyOptions{Profile: "technical"}); got != "взрослый клуб начать работа" {
		t.Errorf("KeyWithOptions(для взрослых начал работу клуб) = %q, want 'взрослый клуб начать работа'", got)
	}
	if got := lem.KeyWithOptions("в детской стали печь пироги", KeyOptions{Profile: "technical"}); got != "детский печь пирог стать" {
		t.Errorf("KeyWithOptions(в детской стали печь пироги) = %q, want 'детский печь пирог стать'", got)
	}
	if got := lem.KeyWithOptions("чехол для цепных пил купить", KeyOptions{Profile: "technical"}); got != "пила цепной чехол" {
		t.Errorf("KeyWithOptions(чехол для цепных пил купить) = %q, want 'пила цепной чехол'", got)
	}
	if got := lem.KeyWithOptions("печь из жаростойкой стали купить", KeyOptions{Profile: "technical"}); got != "жаростойкий печь сталь" {
		t.Errorf("KeyWithOptions(печь из жаростойкой стали купить) = %q, want 'жаростойкий печь сталь'", got)
	}

	// User overlay overrides must still take precedence over preposition rules.
	ov, err := lem.WithOverridesMap(map[string]string{"дали": "дали"})
	if err != nil {
		t.Fatalf("WithOverridesMap: %v", err)
	}
	if got := ov.LemmatizeString("краска в дали"); got != "краска в дали" {
		t.Errorf("overlay LemmatizeString(краска в дали) = %q, want 'краска в дали'", got)
	}

	// Verify preposition disambiguation does NOT eagerly load lazy morph/alt_lemmas tables.
	if st := lem.Stats(); st.Morph != 0 || st.AltLemmas != 0 {
		t.Errorf("preposition disambiguation triggered lazy morph load: Morph=%d AltLemmas=%d", st.Morph, st.AltLemmas)
	}
}

func TestV061InboxAndTypesFixes(t *testing.T) {
	lem, err := Load("data")
	if err != nil {
		t.Fatalf("Load(data): %v", err)
	}

	wordCases := []struct {
		in   string
		want string
	}{
		{"буры", "бур"},
		{"кольев", "кол"},
		{"толстого", "толстый"},
		{"толстом", "толстый"},
		{"шале", "шале"},
		{"хамам", "хамам"},
		{"мшу", "мшу"},
		{"пито", "пито"},
		{"гибка", "гибка"},
		{"шестерней", "шестерня"},
		{"коптильней", "коптильня"},
		{"квасцов", "квасцы"},
		{"пантов", "панты"},
		{"сотов", "соты"},
		{"чабань", "чабань"},
		{"грипса", "грипса"},
		{"грипсы", "грипса"},
		{"грипсов", "грипса"},
		{"типса", "типса"},
		{"типсы", "типса"},
		{"типсов", "типса"},
		{"слопсы", "слопсы"},
		{"пиньята", "пиньята"},
		{"теплопушка", "теплопушка"},
		{"термоголовка", "термоголовка"},
		{"электровелика", "электровелика"},
	}
	for _, tc := range wordCases {
		if got := lem.Word(tc.in); got != tc.want {
			t.Errorf("Word(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	agreeCases := []struct {
		adj  string
		typ  string
		want string
	}{
		{"красный", "шлифмашина", "красная"},
		{"красный", "рашгард", "красный"},
		{"красный", "носок", "красный"},
		{"красный", "бандана", "красная"},
		{"красный", "бокорезы", "красные"},
		{"красный", "кнопки", "красные"},
		{"новый", "бигуди", "новые"},
		{"двусторонняя", "скотч", "двусторонний"},
		{"двусторонняя", "скотчи", "двусторонние"},
	}
	for _, tc := range agreeCases {
		got, _ := lem.AgreeAdjective(tc.adj, tc.typ)
		if got != tc.want {
			t.Errorf("AgreeAdjective(%q, %q) = %q, want %q", tc.adj, tc.typ, got, tc.want)
		}
	}
}
