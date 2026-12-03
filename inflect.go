package rulemma

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Paradigm word flags (must match tools/build_dicts.py).
const (
	pfKindMask uint16 = 0x3
	pfKindNoun uint16 = 1
	pfKindAdj  uint16 = 2

	pfGenderShift        = 2
	pfGenderMask  uint16 = 0x3 << pfGenderShift

	pfAnim uint16 = 1 << 4
	pfInan uint16 = 1 << 5
	pfPltm uint16 = 1 << 6
	pfSgtm uint16 = 1 << 7
	pfFixd  uint16 = 1 << 8
	pfSubx  uint16 = 1 << 9
	pfYoAlt uint16 = 1 << 10 // paradigm alternates ё <-> е across forms (exact slot bitmasks stored in Y rows)
)

func applyYoMask(orig, inflected string, yoMask uint32) string {
	if !strings.ContainsAny(orig, "ёЁ") || yoMask == 0 {
		return matchCasing(orig, inflected)
	}
	runes := []rune(inflected)
	changed := false
	for i := range runes {
		if i < 32 && (yoMask&(1<<uint(i))) != 0 && runes[i] == 'е' {
			runes[i] = 'ё'
			changed = true
		}
	}
	if changed {
		inflected = string(runes)
	}
	return matchCasing(orig, inflected)
}

type paradigmDef struct {
	kind    byte // 'N' (12 slots) or 'A' (26 slots)
	strip   uint8
	endings []string
}

type paradigmRef struct {
	pid   uint16
	flags uint16
}

type paradigmStore struct {
	defs    []paradigmDef
	words   *compactU32Map
	yoSlots map[string][12]uint32 // exact per-slot rune bitmasks of 'ё' for alternating noun paradigms (Y rows)
}

func packParadigmRef(pid, flags uint16) uint32 {
	return uint32(pid) | (uint32(flags) << 16)
}

func unpackParadigmRef(v uint32) paradigmRef {
	return paradigmRef{
		pid:   uint16(v & 0xFFFF),
		flags: uint16(v >> 16),
	}
}

func (ps *paradigmStore) getWord(lemma string) (paradigmRef, bool) {
	if ps == nil || ps.words == nil {
		return paradigmRef{}, false
	}
	v, ok := ps.words.Get(lemma)
	if !ok {
		return paradigmRef{}, false
	}
	return unpackParadigmRef(v), true
}

func (l *Lemmatizer) getParadigmStore() *paradigmStore {
	if l == nil || l.shared == nil {
		return nil
	}
	l.ensureParadigms()
	return l.shared.paradigmStore.Load()
}

func loadParadigmsFS(fsys fs.FS) (*paradigmStore, string, string, error) {
	name := firstExistingFS(fsys, "paradigms.tsv.gz", "paradigms.tsv")
	if name == "" {
		return nil, "", "", nil
	}
	rc, finalize, err := openHashedMaybeGzipFS(fsys, name)
	if err != nil {
		return nil, "", "", fmt.Errorf("open %s: %w", name, err)
	}
	defer rc.Close()

	// Index 0 is reserved for Fixd / indeclinable words.
	defs := make([]paradigmDef, 1, 400)
	words := newCompactU32Map(46000, 820*1024)
	yoSlots := make(map[string][12]uint32, 512)

	sc := bufio.NewScanner(rc)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := trimCR(sc.Bytes())
		if len(line) < 3 || line[0] == '#' {
			continue
		}
		switch line[0] {
		case 'P':
			// P\t<pid>\t<kind>\t<strip>\t<endings_csv>
			parts := strings.SplitN(string(line), "\t", 5)
			if len(parts) != 5 {
				continue
			}
			pid, err1 := strconv.Atoi(parts[1])
			strip, err2 := strconv.Atoi(parts[3])
			if err1 != nil || err2 != nil || pid <= 0 || len(parts[2]) == 0 {
				continue
			}
			if pid >= len(defs) {
				grown := make([]paradigmDef, pid+1)
				copy(grown, defs)
				defs = grown
			}
			defs[pid] = paradigmDef{
				kind:    parts[2][0],
				strip:   uint8(strip),
				endings: strings.Split(parts[4], ","),
			}
		case 'W':
			// W\t<lemma>\t<pid>\t<flags_hex>
			if line[1] != '\t' {
				continue
			}
			rest := line[2:]
			t1 := bytes.IndexByte(rest, '\t')
			if t1 <= 0 || t1+1 >= len(rest) {
				continue
			}
			lemma := rest[:t1]
			rest2 := rest[t1+1:]
			t2 := bytes.IndexByte(rest2, '\t')
			if t2 <= 0 || t2+1 >= len(rest2) {
				continue
			}
			pid, ok1 := parseDecUint16Bytes(rest2[:t2])
			fl32, ok2 := parseHexUint32Bytes(rest2[t2+1:])
			if !ok1 || !ok2 || fl32 > 0xFFFF {
				continue
			}
			words.putBytes(lemma, packParadigmRef(pid, uint16(fl32)))
		case 'Y':
			// Y\t<lemma>\t<hex0>,<hex1>,...,<hex11> (exact per-slot 'ё' rune bitmasks for alternating nouns)
			if line[1] != '\t' {
				continue
			}
			rest := line[2:]
			t1 := bytes.IndexByte(rest, '\t')
			if t1 <= 0 || t1+1 >= len(rest) {
				continue
			}
			lemma := string(rest[:t1])
			csv := rest[t1+1:]
			var masks [12]uint32
			slot := 0
			okRow := true
			for start := 0; slot < 12; slot++ {
				comma := bytes.IndexByte(csv[start:], ',')
				var seg []byte
				if comma < 0 {
					seg = csv[start:]
				} else {
					seg = csv[start : start+comma]
				}
				v, okV := parseHexUint32Bytes(seg)
				if !okV {
					okRow = false
					break
				}
				masks[slot] = v
				if comma < 0 {
					slot++
					break
				}
				start += comma + 1
			}
			if okRow && slot == 12 {
				yoSlots[lemma] = masks
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, "", "", fmt.Errorf("scan %s: %w", name, err)
	}
	sumHex, err := finalize()
	if err != nil {
		return nil, "", "", fmt.Errorf("hash %s: %w", name, err)
	}
	words.freeze()
	return &paradigmStore{defs: defs, words: words, yoSlots: yoSlots}, name, sumHex, nil
}

func parseCaseIndex(c string) (int, bool) {
	switch strings.ToLower(strings.TrimSpace(c)) {
	case "nomn", "nom", "и", "им", "именительный":
		return 0, true
	case "gent", "gen", "gen2", "р", "род", "родительный":
		return 1, true
	case "datv", "dat", "д", "дат", "дательный":
		return 2, true
	case "accs", "acc", "в", "вин", "винительный":
		return 3, true
	case "ablt", "abl", "ins", "inst", "т", "тв", "творительный":
		return 4, true
	case "loct", "loc", "loc2", "pre", "prep", "п", "пр", "предложный":
		return 5, true
	default:
		return -1, false
	}
}

func parseNumberNorm(n string) string {
	switch strings.ToLower(strings.TrimSpace(n)) {
	case "sing", "sg", "ед":
		return "sing"
	case "plur", "pl", "мн":
		return "plur"
	default:
		return ""
	}
}

func parseGenderNorm(g string) string {
	switch strings.ToLower(strings.TrimSpace(g)) {
	case "masc", "m", "м", "муж":
		return "masc"
	case "femn", "f", "ж", "жен":
		return "femn"
	case "neut", "n", "с", "ср", "сред":
		return "neut"
	default:
		return ""
	}
}

func applyParadigmSlot(lemma string, def paradigmDef, slot int) (string, bool) {
	if slot < 0 || slot >= len(def.endings) {
		return "", false
	}
	ending := def.endings[slot]
	if ending == "-" {
		return "", false
	}
	runes := []rune(lemma)
	strip := int(def.strip)
	if strip > len(runes) {
		return "", false
	}
	return string(runes[:len(runes)-strip]) + ending, true
}

func matchCasing(orig, inflected string) string {
	if orig == "" || inflected == "" {
		return inflected
	}
	origRunes := []rune(orig)
	allUpper := true
	hasLetter := false
	for _, r := range origRunes {
		if unicode.IsLetter(r) {
			hasLetter = true
			if !unicode.IsUpper(r) {
				allUpper = false
				break
			}
		}
	}
	if hasLetter && allUpper && len(origRunes) > 1 {
		return strings.ToUpper(inflected)
	}
	if unicode.IsUpper(origRunes[0]) {
		infRunes := []rune(inflected)
		infRunes[0] = unicode.ToUpper(infRunes[0])
		return string(infRunes)
	}
	return inflected
}

func isPureCyrillicWord(s string) bool {
	if s == "" {
		return false
	}
	hasCyr := false
	for _, r := range s {
		if isCyrLetter(r) {
			hasCyr = true
		} else if r == '-' {
			continue
		} else {
			return false
		}
	}
	return hasCyr
}

// invariableHyphenPrefixes are first parts of hyphenated Russian compound nouns that stay
// uninflected while the right noun inflects (e.g. сплит-системы->сплит-система, мини-пилы->мини-пила).
var invariableHyphenPrefixes = map[string]struct{}{
	"сплит": {}, "мини": {}, "макси": {}, "смарт": {}, "интернет": {}, "онлайн": {}, "офлайн": {}, "оффлайн": {},
	"бизнес": {}, "видео": {}, "аудио": {}, "авто": {}, "эко": {}, "био": {}, "электро": {}, "турбо": {},
	"термо": {}, "гидро": {}, "вибро": {}, "пневмо": {}, "микро": {}, "нано": {}, "макро": {}, "моно": {},
	"поли": {}, "фото": {}, "радио": {}, "теле": {}, "кино": {}, "мото": {}, "вело": {}, "авиа": {}, "аэро": {},
	"аква": {}, "гео": {}, "нео": {}, "евро": {}, "экспресс": {}, "мастер": {}, "пресс": {}, "веб": {},
	"топ": {}, "супер": {}, "мега": {}, "гипер": {}, "ультра": {}, "мульти": {}, "лазер": {}, "флеш": {},
	"кросс": {}, "стрит": {}, "лайт": {}, "фаст": {}, "хот": {}, "колд": {}, "арт": {}, "спа": {},
	"гриль": {}, "бар": {}, "кофе": {}, "чай": {}, "блок": {}, "тест": {}, "чек": {}, "прайс": {},
	"бренд": {}, "старт": {}, "стоп": {}, "проф": {}, "спец": {}, "гос": {}, "глав": {}, "зам": {},
	"ген": {}, "нац": {}, "соц": {}, "орг": {}, "фин": {}, "юр": {}, "физ": {}, "мат": {}, "хим": {},
	"мех": {}, "пром": {}, "мед": {}, "вет": {}, "зоо": {}, "тех": {}, "крем": {}, "гель": {},
	"шампунь": {}, "спрей": {}, "маска": {}, "бальзам": {}, "лосьон": {}, "вице": {}, "экс": {}, "штаб": {},
	"южно": {}, "северно": {}, "восточно": {}, "западно": {}, "ново": {}, "старо": {}, "усть": {},
	"тонно": {}, "машино": {}, "человеко": {}, "пассажиро": {}, "грузо": {},
	"фитнес": {}, "лава": {}, "сюрприз": {}, "спорт": {}, "офис": {}, "бьюти": {}, "фэшн": {},
	"кибер": {}, "робо": {}, "лайф": {}, "стрим": {}, "гейм": {}, "премиум": {}, "люкс": {},
	"комфорт": {}, "эконом": {}, "элит": {}, "беби": {}, "бэби": {}, "бонус": {}, "экстра": {},
	"тренд": {}, "тв": {}, "сд": {}, "двд": {},
	"жар": {}, "чудо": {}, "горе": {}, "дизель": {}, "вакуум": {}, "штрих": {},
}

// invariableHyphenPairs lists lexicalized compound nouns where an otherwise declinable
// first noun ("царь", "кран", "бой") stays invariable only with specific right nouns
// (e.g. "царь-пушка", "царь-колокол", "кран-балка", "кран-букса", "бой-баба"),
// keeping dual inflection for productive appositions like "царь-освободитель",
// "кран-манипулятор", and "бой-реванш".
var invariableHyphenPairs = map[string]map[string]struct{}{
	"царь": {
		"пушка": {}, "колокол": {}, "рыба": {}, "девица": {}, "трава": {},
		"птица": {}, "зверь": {}, "дерево": {}, "ягода": {}, "дом": {}, "книга": {}, "град": {},
	},
	"кран": {
		"балка": {}, "букса": {},
	},
	"бой": {
		"баба": {},
	},
}

// compoundNounPrefixes are productive Russian/international prefixes that attach directly to a
// dictionary Russian noun (without hyphen) and preserve the right root's inflection paradigm
// (e.g. "биоурна" -> "био"+"урна", "фотобокс" -> "фото"+"бокс", "аромабудильник" -> "арома"+"будильник").
var compoundNounPrefixes = []string{
	"металло", "электро", "дерево", "стекло", "мульти", "ультра", "фрукто",
	"кинезио", "распред", "гастро", "кардио", "керамо", "кабель",
	"гидро", "термо", "вибро", "пневмо", "турбо", "микро", "макро", "супер",
	"гипер", "радио", "видео", "аудио", "арома", "смарт", "орехо", "овоще",
	"кибер", "крипто", "нейро", "медиа", "мета", "псевдо", "квази", "интер", "транс", "контр",
	"хлебо", "тепло", "свето", "звуко", "снего", "масло", "бензо",
	"броне", "гофро", "пьезо", "кварц", "гермо", "гипсо", "селфи",
	"фото", "авто", "мини", "макси", "нано", "моно", "поли", "теле", "кино",
	"мото", "вело", "авиа", "аэро", "аква", "евро", "мега", "спец", "проф",
	"парт", "глав", "вице", "пост",
	"само", "полу", "мясо", "сыро", "яйце", "соко", "кофе", "водо", "газо",
	"пыле", "пено", "агро", "анти", "фито", "мезо", "шлиф", "роль", "домо", "блок", "джиг",
	"био", "эко", "гео", "нео", "зоо", "мед", "вет", "тех", "веб", "диф", "фум",
	"гос", "обл", "гор", "рай", "зам", "суб", "экс", "дез", "со",
}

// invariableHyphenUnitLeft / invariableHyphenUnitRight identify compound SI / technical
// measurement units whose first noun component stays uninflected only when paired with a
// measurement unit right component (e.g. "киловатт-час", "ньютон-метр", "фунт-сила", "ампер-час"),
// avoiding false hits on ordinary compound nouns such as "человек-паук".
var invariableHyphenUnitLeft = map[string]struct{}{
	"киловатт": {}, "ватт": {}, "мегаватт": {}, "гигаватт": {}, "милливатт": {},
	"ампер": {}, "миллиампер": {}, "вольт": {}, "киловольт": {}, "ньютон": {}, "фунт": {},
	"килограмм": {}, "грамм": {}, "тонна": {}, "метр": {}, "сантиметр": {}, "миллиметр": {},
	"литр": {}, "джоуль": {}, "паскаль": {}, "кельвин": {},
}

var invariableHyphenUnitRight = map[string]struct{}{
	"час": {}, "метр": {}, "сила": {}, "фут": {}, "ампер": {}, "вольт": {},
	"секунда": {}, "минута": {}, "день": {}, "год": {}, "километр": {}, "ватт": {},
}

func isInvariableHyphenFirstPart(lLow, rLm string) bool {
	if !isPureCyrillicWord(lLow) {
		return true
	}
	if _, ok := invariableHyphenPrefixes[lLow]; ok {
		return true
	}
	if rights, ok := invariableHyphenPairs[lLow]; ok {
		if _, okR := rights[rLm]; okR {
			return true
		}
	}
	if _, okL := invariableHyphenUnitLeft[lLow]; okL {
		if _, okR := invariableHyphenUnitRight[rLm]; okR {
			return true
		}
	}
	return false
}

// isAlnumHyphenCyrillic matches hybrid technical compounds with a Latin/alphanumeric prefix
// (optionally multi-hyphen like "wi-fi-адаптер", "blu-ray-плеер", "usb-флеш-накопитель")
// and a pure-Cyrillic right noun component (e.g. "cd-проигрыватель", "3d-принтер", "usb-кабель", "sim-карта").
func isAlnumHyphenCyrillic(s string) bool {
	idx := strings.LastIndexByte(s, '-')
	if idx < 2 || idx+1 >= len(s) {
		return false
	}
	left, right := s[:idx], s[idx+1:]
	if utf8.RuneCountInString(right) < 2 || !isPureCyrillicWord(right) || strings.ContainsRune(right, '-') {
		return false
	}
	if strings.HasPrefix(left, "-") || strings.HasSuffix(left, "-") || strings.Contains(left, "--") {
		return false
	}
	parts := strings.Split(left, "-")
	hasAlnum := false
	for i, part := range parts {
		if part == "" {
			return false
		}
		partAlnum := true
		for _, r := range part {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				hasAlnum = true
			} else {
				partAlnum = false
				break
			}
		}
		if partAlnum {
			continue
		}
		// Allow an invariable Cyrillic prefix segment after a Latin/alnum segment (e.g. "usb-флеш-накопитель").
		if i > 0 && hasAlnum {
			if _, ok := invariableHyphenPrefixes[normYo(strings.ToLower(part))]; ok {
				continue
			}
		}
		return false
	}
	return hasAlnum
}

func (l *Lemmatizer) splitCompoundPrefixNoun(low string, ps *paradigmStore) (prefix, tail string, ref paradigmRef, ok bool) {
	if strings.ContainsRune(low, '-') {
		return "", "", paradigmRef{}, false
	}
	// Never hijack a known non-noun word from the dictionary (e.g. verb "получат", numeral "полутора").
	if bits, has := l.lookupMorphBits(low); has {
		pos := bits & morphPOSMask
		if pos != 0 && pos != 1 && bits&morphFlagHasNoun == 0 {
			return "", "", paradigmRef{}, false
		}
	}
	known := l.IsKnown(low)
	lm := ""
	if known {
		lm = l.Word(low)
		if lm != low {
			if lBits, hasL := l.lookupMorphBits(lm); hasL {
				lPos := lBits & morphPOSMask
				if lPos != 0 && lPos != 1 && lBits&morphFlagHasNoun == 0 {
					return "", "", paradigmRef{}, false
				}
			}
		}
	}
	for _, pref := range compoundNounPrefixes {
		if strings.HasPrefix(low, pref) && len(low) > len(pref) {
			tailPart := low[len(pref):]
			minTail := 3
			if utf8.RuneCountInString(pref) <= 2 {
				minTail = 5
			}
			if utf8.RuneCountInString(tailPart) < minTail {
				continue
			}
			// Require the tail itself to be a dictionary-attested noun form (prevents random verb/numeral tail hits).
			if !l.IsKnown(tailPart) {
				continue
			}
			if tBits, hasT := l.lookupMorphBits(tailPart); hasT {
				if (tBits&morphPOSMask) != 1 && (tBits&morphFlagHasNoun) == 0 {
					continue
				}
			}
			tLm := l.Word(tailPart)
			// For dictionary-known compounds (e.g. "аромадиффузоров"->"аромадиффузор",
			// "бензогенератора"->"бензогенератор"), require lemma consistency with prefix+tailLemma;
			// this lets inflected dictionary compounds decline while blocking unrelated words like
			// "получат"->"получить" or "полутора"->"полтора".
			if known && lm != pref+tLm {
				continue
			}
			if tRef, found := ps.getWord(tLm); found && tRef.flags&pfKindMask == pfKindNoun {
				return pref, tailPart, tRef, true
			}
		}
	}
	return "", "", paradigmRef{}, false
}

func splitTwoPartHyphenNoun(word string) (left, right string, ok bool) {
	cnt := strings.Count(word, "-")
	if cnt == 0 {
		return "", "", false
	}
	var idx int
	if cnt == 1 {
		idx = strings.IndexByte(word, '-')
	} else {
		// Support multi-hyphen hybrid technical compounds ("wi-fi-адаптер", "blu-ray-плеер",
		// "usb-флеш-накопитель") and chained invariable Cyrillic prefixes ("мини-сплит-система").
		idx = strings.LastIndexByte(word, '-')
		if idx < 2 || idx+1 >= len(word) {
			return "", "", false
		}
		if !isAlnumHyphenCyrillic(word) {
			segs := strings.Split(word[:idx], "-")
			for _, seg := range segs {
				if _, inv := invariableHyphenPrefixes[normYo(strings.ToLower(seg))]; !inv {
					return "", "", false
				}
			}
		}
	}
	left, right = word[:idx], word[idx+1:]
	if utf8.RuneCountInString(left) < 2 || utf8.RuneCountInString(right) < 2 {
		return "", "", false
	}
	lLow := normYo(strings.ToLower(left))
	// Never inflect hyphenated adverbs ("по-моему", "во-первых", "кое-кто")
	if lLow == "по" || lLow == "во" || lLow == "кое" {
		return "", "", false
	}
	return left, right, true
}

func (l *Lemmatizer) resolveRightNounMeta(orig, low string, ps *paradigmStore) (paradigmRef, bool) {
	rLm := l.Word(low)
	if rRef, rFound := ps.getWord(rLm); rFound && rRef.flags&pfKindMask == pfKindNoun {
		return rRef, true
	}
	if _, _, cRef, ok := l.splitCompoundPrefixNoun(low, ps); ok {
		return cRef, true
	}
	if _, _, iRef, ok := l.splitInterfixCompoundNoun(low, ps); ok {
		return iRef, true
	}
	if pm, ok := l.inferProductiveNoun(orig, low); ok {
		return pm.ref, true
	}
	return paradigmRef{}, false
}

func (l *Lemmatizer) hyphenatedNounMeta(low string, ps *paradigmStore) (paradigmRef, bool) {
	left, right, ok := splitTwoPartHyphenNoun(low)
	if !ok {
		return paradigmRef{}, false
	}
	rLm := l.Word(right)
	rRef, rFound := l.resolveRightNounMeta(right, right, ps)
	if !rFound || rRef.flags&pfKindMask != pfKindNoun {
		return paradigmRef{}, false
	}
	if strings.ContainsRune(left, '-') || isInvariableHyphenFirstPart(left, rLm) {
		return rRef, true
	}
	lLm := l.Word(left)
	lRef, lFound := ps.getWord(lLm)
	if lFound && lRef.flags&pfKindMask == pfKindNoun && lRef.flags&pfFixd == 0 {
		// Both parts are declinable nouns (робот-пылесос, кресло-качалка, диван-кровать):
		// head grammatical gender comes from the left noun unless left is frozen singular before plural right.
		if left == lLm {
			if rBits, hasR := l.morphBits(right); hasR && int((rBits&morphNumberMask)>>morphNumberShift) == 2 {
				return rRef, true
			}
		}
		return lRef, true
	}
	return rRef, true
}

func (l *Lemmatizer) inflectHyphenated(trimmed, targetCase, targetNumber string, ps *paradigmStore) (string, bool) {
	left, right, ok := splitTwoPartHyphenNoun(trimmed)
	if !ok {
		return trimmed, false
	}
	lLow := normYo(strings.ToLower(left))
	rLow := normYo(strings.ToLower(right))
	rLm := l.Word(rLow)
	rRef, rFound := l.resolveRightNounMeta(right, rLow, ps)
	if !rFound || rRef.flags&pfKindMask != pfKindNoun {
		return trimmed, false
	}
	rInf, rOK := l.Inflect(right, targetCase, targetNumber)
	if !rOK {
		return trimmed, false
	}
	// Decide whether left part also inflects or stays invariable
	inflectLeft := false
	if !strings.ContainsRune(lLow, '-') && !isInvariableHyphenFirstPart(lLow, rLm) {
		lLm := l.Word(lLow)
		if lRef, lFound := ps.getWord(lLm); lFound && lRef.flags&pfKindMask == pfKindNoun && lRef.flags&pfFixd == 0 {
			// If left is bare singular lemma while right is explicitly plural (e.g. "флеш-карты"), keep left invariable
			leftFrozenSing := false
			if lLow == lLm {
				if rBits, hasR := l.morphBits(rLow); hasR && int((rBits&morphNumberMask)>>morphNumberShift) == 2 {
					leftFrozenSing = true
				}
			}
			if !leftFrozenSing {
				inflectLeft = true
			}
		}
	}
	if inflectLeft {
		if lInf, lOK := l.Inflect(left, targetCase, targetNumber); lOK {
			return lInf + "-" + rInf, true
		}
	}
	return left + "-" + rInf, true
}

// Inflect inflects a single Russian noun or adjective/participle to targetCase
// ("nomn", "gent", "datv", "accs", "ablt", "loct") and optional targetNumber ("sing", "plur", or "" to preserve).
// Indeclinable (Fixd), pluralia tantum (Pltm), singularia tantum (Sgtm), Latin tokens, and SKU codes are protected.
func (l *Lemmatizer) Inflect(word, targetCase, targetNumber string) (string, bool) {
	trimmed := strings.TrimSpace(word)
	if trimmed == "" || (!isPureCyrillicWord(trimmed) && !isAlnumHyphenCyrillic(trimmed)) {
		return trimmed, false
	}
	ps := l.getParadigmStore()
	if ps == nil || ps.words.Len() == 0 {
		return trimmed, false
	}
	caseIdx, ok := parseCaseIndex(targetCase)
	if !ok {
		return trimmed, false
	}
	numWant := parseNumberNorm(targetNumber)
	low := normYo(strings.ToLower(trimmed))
	lm := l.Word(low)

	ref, found := ps.getWord(lm)
	if !found && strings.ContainsRune(trimmed, '-') {
		return l.inflectHyphenated(trimmed, targetCase, targetNumber, ps)
	}
	if !found {
		if pref, tail, _, okC := l.splitCompoundPrefixNoun(low, ps); okC {
			tRunes := []rune(trimmed)
			pLen := utf8.RuneCountInString(pref)
			if pLen > 0 && pLen < len(tRunes) {
				origPref := string(tRunes[:pLen])
				origTail := string(tRunes[pLen:])
				if tInf, tOK := l.Inflect(origTail, targetCase, targetNumber); tOK {
					return origPref + tInf, true
				}
			} else if tInf, tOK := l.Inflect(tail, targetCase, targetNumber); tOK {
				return matchCasing(trimmed, pref+tInf), true
			}
		}
		if pref, tail, _, okI := l.splitInterfixCompoundNoun(low, ps); okI {
			tRunes := []rune(trimmed)
			pLen := utf8.RuneCountInString(pref)
			if pLen > 0 && pLen < len(tRunes) {
				origPref := string(tRunes[:pLen])
				origTail := string(tRunes[pLen:])
				if tInf, tOK := l.Inflect(origTail, targetCase, targetNumber); tOK {
					return origPref + tInf, true
				}
			} else if tInf, tOK := l.Inflect(tail, targetCase, targetNumber); tOK {
				return matchCasing(trimmed, pref+tInf), true
			}
		}
		if pm, okP := l.inferProductiveNoun(trimmed, low); okP {
			if res, okS := applyProductiveNounSlot(pm, caseIdx, numWant); okS {
				return matchCasingAndYo(trimmed, res), true
			}
		}
		return trimmed, false
	}
	if ref.flags&pfFixd != 0 {
		return trimmed, true
	}
	if int(ref.pid) >= len(ps.defs) || ref.pid == 0 {
		return trimmed, false
	}
	def := ps.defs[ref.pid]

	if def.kind == 'N' {
		effNum := numWant
		if ref.flags&pfPltm != 0 {
			effNum = "plur"
		} else if effNum == "" {
			// Preserve input word's number when unspecified
			if bits, has := l.morphBits(low); has {
				nCode := int((bits & morphNumberMask) >> morphNumberShift)
				if nCode == 2 { // plur
					effNum = "plur"
				} else {
					effNum = "sing"
				}
			} else {
				effNum = "sing"
			}
		}

		// Preserve suppletive/irregular inanimate plural nominative forms in accusative
		// (e.g. "цветы" -> accs "цветы", not "цветки" from paradigm of "цветок").
		if caseIdx == 3 && effNum == "plur" && ref.flags&pfAnim == 0 && (numWant == "" || numWant == "plur") {
			if bits, has := l.morphBits(low); has {
				nCode := int((bits & morphNumberMask) >> morphNumberShift)
				cases6 := uint8((bits & morphCasesMask) >> morphCasesShift)
				if nCode == 2 && cases6&caseBitNomn != 0 {
					return trimmed, true
				}
			}
		}

		slot := caseIdx
		if effNum == "plur" {
			slot = 6 + caseIdx
		}
		res, ok := applyParadigmSlot(lm, def, slot)
		if !ok && effNum == "plur" && ref.flags&pfSgtm != 0 {
			// Guard Sgtm: fall back to singular case form
			slot = caseIdx
			res, ok = applyParadigmSlot(lm, def, slot)
		}
		if !ok {
			return trimmed, false
		}
		if ym, hasYM := ps.yoSlots[lm]; hasYM && slot >= 0 && slot < len(ym) {
			return applyYoMask(trimmed, res, ym[slot]), true
		}
		if ref.flags&pfYoAlt != 0 && res != low {
			return matchCasing(trimmed, res), true
		}
		return matchCasingAndYo(trimmed, res), true
	}

	if def.kind == 'A' {
		// Detect input gender/number when unspecified
		gender := "masc"
		effNum := numWant
		if bits, has := l.morphBits(low); has {
			gIdx := int((bits & morphGenderMask) >> morphGenderShift)
			if gIdx > 0 && gIdx < len(genderNames) {
				gender = genderNames[gIdx]
			}
			if effNum == "" {
				nIdx := int((bits & morphNumberMask) >> morphNumberShift)
				if nIdx == 2 {
					effNum = "plur"
				} else {
					effNum = "sing"
				}
			}
		}
		if effNum == "" {
			effNum = "sing"
		}
		anim := (gender == "masc" || effNum == "plur") && ref.flags&pfSubx != 0 && ref.flags&pfAnim != 0
		return l.InflectAdj(trimmed, targetCase, gender, effNum, anim)
	}
	return trimmed, false
}

// InflectAdj inflects a Russian adjective or full participle to the specified case, gender, number, and animacy.
func (l *Lemmatizer) InflectAdj(adj, targetCase, gender, number string, animate bool) (string, bool) {
	trimmed := strings.TrimSpace(adj)
	if trimmed == "" || !isPureCyrillicWord(trimmed) {
		return trimmed, false
	}
	ps := l.getParadigmStore()
	if ps == nil || ps.words.Len() == 0 {
		return trimmed, false
	}
	caseIdx, ok := parseCaseIndex(targetCase)
	if !ok {
		return trimmed, false
	}
	low := normYo(strings.ToLower(trimmed))
	lm := l.Word(low)

	ref, found := ps.getWord(lm)
	if !found || ref.flags&pfKindMask != pfKindAdj {
		return trimmed, false
	}
	if ref.flags&pfFixd != 0 {
		return trimmed, true
	}
	if int(ref.pid) >= len(ps.defs) || ref.pid == 0 {
		return trimmed, false
	}
	def := ps.defs[ref.pid]
	if def.kind != 'A' {
		return trimmed, false
	}

	num := parseNumberNorm(number)
	if num == "" {
		num = "sing"
	}
	gen := parseGenderNorm(gender)
	if gen == "" {
		gen = "masc"
	}

	var slot int
	if num == "plur" {
		if caseIdx == 3 && animate && len(def.endings) > 25 {
			slot = 25
		} else {
			slot = 18 + caseIdx
		}
	} else {
		switch gen {
		case "femn":
			slot = 6 + caseIdx
		case "neut":
			slot = 12 + caseIdx
		default: // masc
			if caseIdx == 3 && animate && len(def.endings) > 24 {
				slot = 24
			} else {
				slot = caseIdx
			}
		}
	}

	res, ok := applyParadigmSlot(lm, def, slot)
	if !ok {
		return trimmed, false
	}
	if ref.flags&pfYoAlt != 0 && res != low {
		return matchCasing(trimmed, res), true
	}
	return matchCasingAndYo(trimmed, res), true
}

// phraseTailStopPreps marks prepositions that begin an uninflected modifier tail
// (e.g. "чехол для телефона" -> "чехла для телефона", "крем от морщин" -> "крема от морщин").
var phraseTailStopPreps = map[string]struct{}{
	"для": {}, "в": {}, "во": {}, "на": {}, "с": {}, "со": {}, "из": {}, "от": {},
	"до": {}, "по": {}, "без": {}, "к": {}, "ко": {}, "о": {}, "об": {}, "при": {},
	"под": {}, "над": {}, "за": {}, "у": {}, "через": {}, "между": {}, "про": {},
	"против": {}, "после": {}, "около": {},
}

type phraseTokMeta struct {
	orig         string
	low          string
	lemma        string
	compoundTail string // right noun form when resolved via splitCompoundPrefixNoun / splitInterfixCompoundNoun
	ref          paradigmRef
	hasP         bool
	isAdj        bool
	isN          bool
	isSubxMod    bool // feminine/neuter substantivized noun acting as adjective before a nominative head noun
	prodIsPl     bool // productive OOV noun detected in plural surface form
}

// analyzePhraseSpan identifies the active Russian noun-phrase span ([Adj/Part*] + HeadNoun + [post-Adj*])
// stopping before prepositional tails, dependent second nouns, and trailing brands/SKU codes.
func (l *Lemmatizer) analyzePhraseSpan(fields []string, ps *paradigmStore) (metas []phraseTokMeta, headIdx int, activeEnd int) {
	metas = make([]phraseTokMeta, len(fields))
	headIdx = -1
	activeEnd = len(fields)
	lastSubxAdjIdx := -1
	hasNonCyr := false

	for i, f := range fields {
		low := normYo(strings.ToLower(f))
		if i > 0 {
			if _, isPrep := phraseTailStopPreps[low]; isPrep {
				activeEnd = i
				break
			}
		}
		if !isPureCyrillicWord(f) && !isAlnumHyphenCyrillic(f) {
			if headIdx >= 0 {
				activeEnd = i
				break
			}
			// Leading or embedded non-Cyrillic brand/code before noun (e.g. "Nike зимние кроссовки", "черный 3D принтер")
			hasNonCyr = true
			metas[i] = phraseTokMeta{orig: f, low: low}
			continue
		}
		lm := l.Word(low)
		ref, hasP := ps.getWord(lm)
		if !hasP && strings.ContainsRune(low, '-') {
			if href, ok := l.hyphenatedNounMeta(low, ps); ok {
				ref = href
				hasP = true
			}
		}
		compoundTail := ""
		prodIsPl := false
		if !hasP {
			if _, tail, cref, ok := l.splitCompoundPrefixNoun(low, ps); ok {
				ref = cref
				hasP = true
				compoundTail = tail
			}
		}
		if !hasP {
			if _, tail, iref, ok := l.splitInterfixCompoundNoun(low, ps); ok {
				ref = iref
				hasP = true
				compoundTail = tail
			}
		}
		if !hasP {
			if pm, ok := l.inferProductiveNoun(f, low); ok {
				ref = pm.ref
				hasP = true
				prodIsPl = pm.isPl
			}
		}
		m := phraseTokMeta{
			orig:         f,
			low:          low,
			lemma:        lm,
			compoundTail: compoundTail,
			ref:          ref,
			hasP:         hasP,
			isAdj:        hasP && (ref.flags&pfKindMask == pfKindAdj),
			isN:          hasP && (ref.flags&pfKindMask == pfKindNoun),
			prodIsPl:     prodIsPl,
		}
		metas[i] = m

		if m.isAdj && m.ref.flags&pfSubx != 0 {
			// Only candidate as masculine substantivized head when input form is not explicitly femn/neut
			// (prevents "рабочая" / "взрослая" / "красная BMW" from flipping to masculine).
			isMascOrPlur := true
			if bits, ok := l.morphBits(m.low); ok {
				gIdx := int((bits & morphGenderMask) >> morphGenderShift)
				if gIdx == 2 || gIdx == 3 { // femn or neut
					isMascOrPlur = false
				}
			}
			if isMascOrPlur {
				lastSubxAdjIdx = i
			}
		}

		if headIdx < 0 && m.isN {
			headIdx = i
		} else if headIdx >= 0 && m.isN {
			prev := metas[headIdx]
			prevGen := prev.ref.flags & pfGenderMask
			curGen := m.ref.flags & pfGenderMask
			// Case 0: indeclinable analytical prefix-word ("авто палатка", "аудио кабель",
			// "видео карта", "эко кожа", "барбекю комплекс") before a nominative head noun.
			if prev.ref.flags&pfFixd != 0 {
				if _, isMod := invariableAnalyticalModifiers[prev.low]; isMod {
					if m.ref.flags&pfFixd != 0 {
						if _, isMod2 := invariableAnalyticalModifiers[m.low]; isMod2 {
							metas[headIdx].isN = false
							headIdx = i
							continue
						}
					} else {
						isNomn := m.low == m.lemma || m.prodIsPl
						if !isNomn {
							if mBits, ok := l.morphBits(m.low); ok {
								mCases := uint8((mBits & morphCasesMask) >> morphCasesShift)
								isNomn = mCases&caseBitNomn != 0
							}
						}
						if isNomn {
							metas[headIdx].isN = false
							headIdx = i
							continue
						}
					}
				}
			}
			// Case 1: substantivized femn/neut adjective stored as NOUN before a matching nominative noun
			// ("ванная комната", "ванные комнаты", "столовая ложка", "мороженое мясо").
			// Strictly require number agreement so dependent gent,sing nouns ("набережная реки",
			// "столовая школы", "будущее государства") stay uninflected tails!
			if prev.ref.flags&pfSubx != 0 && m.ref.flags&pfSubx == 0 && prevGen != 0 && prevGen == curGen {
				prevNum := 1
				if pBits, ok := l.morphBits(prev.low); ok {
					prevNum = int((pBits & morphNumberMask) >> morphNumberShift)
				}
				if prevNum == 2 {
					if mBits, ok := l.morphBits(m.low); ok {
						mNum := int((mBits & morphNumberMask) >> morphNumberShift)
						mCases := uint8((mBits & morphCasesMask) >> morphCasesShift)
						if (mNum == 2 || mNum == 3) && mCases&caseBitNomn != 0 {
							metas[headIdx].isSubxMod = true
							metas[headIdx].isN = false
							headIdx = i
							continue
						}
					}
				} else if m.low == m.lemma {
					metas[headIdx].isSubxMod = true
					metas[headIdx].isN = false
					headIdx = i
					continue
				}
			}
			// Case 2: postposed substantivized femn/neut adjective after head noun ("комната ванная", "комнаты ванные").
			// Strictly require nominative + number match so dependent genitive plurals ("лечение животных",
			// "уборка ванных") remain uninflected tails!
			if prev.ref.flags&pfSubx == 0 && m.ref.flags&pfSubx != 0 && prevGen != 0 && prevGen == curGen {
				pNum := 0
				if pBits, ok2 := l.morphBits(prev.low); ok2 {
					pNum = int((pBits & morphNumberMask) >> morphNumberShift)
				}
				if m.low == m.lemma && pNum != 2 {
					metas[i].isSubxMod = true
					metas[i].isN = false
					continue
				}
				if mBits, ok := l.morphBits(m.low); ok {
					mNum := int((mBits & morphNumberMask) >> morphNumberShift)
					mCases := uint8((mBits & morphCasesMask) >> morphCasesShift)
					if mNum == 2 && mCases&caseBitNomn != 0 && (pNum == 2 || pNum == 3) {
						metas[i].isSubxMod = true
						metas[i].isN = false
						continue
					}
				}
			}
			// A second noun after head noun (e.g. "фильтр воды", "ремонт телефонов", "набережная реки") starts dependent tail.
			activeEnd = i
			break
		} else if headIdx >= 0 && m.isAdj {
			// Postposed adjective after head noun ("ножницы портновские", "комнаты ванные") must agree
			// in number and case with head; oblique substantivized forms ("уборка ванных",
			// "обучение взрослых", "набор рабочих", "осмотр больного") start a dependent tail.
			if mBits, ok := l.morphBits(m.low); ok {
				mNum := int((mBits & morphNumberMask) >> morphNumberShift)
				mCases := uint8((mBits & morphCasesMask) >> morphCasesShift)
				prev := metas[headIdx]
				pBits, hasPBits := l.morphBits(prev.low)
				pNum := 0
				var pCases uint8
				if hasPBits {
					pNum = int((pBits & morphNumberMask) >> morphNumberShift)
					pCases = uint8((pBits & morphCasesMask) >> morphCasesShift)
				}
				if pNum != 0 && mNum != 0 && pNum != 3 && mNum != 3 && pNum != mNum {
					activeEnd = i
					break
				}
				if mCases != 0 && mCases&caseBitNomn == 0 {
					if prev.low == prev.lemma || !hasPBits || pCases&mCases == 0 || (pNum == 3 && mNum == 2) {
						activeEnd = i
						break
					}
				}
			}
		}
	}

	// If no pure noun was found and the active span has no non-Cyrillic brand tokens,
	// fall back to a masculine substantivized adjective as head (e.g. "рабочий", "молодой ученый", "старший рабочий").
	if headIdx < 0 && lastSubxAdjIdx >= 0 && !hasNonCyr {
		headIdx = lastSubxAdjIdx
	}
	return metas, headIdx, activeEnd
}

// InflectPhrase inflects a short Russian noun phrase ([Adj/Part*] + Noun [+ brand/SKU / prep tail])
// into targetCase and optional targetNumber ("sing", "plur", or "" to preserve head noun's number).
// Brands, Latin words, numeric SKU codes, prepositional tails, and dependent genitive nouns stay intact.
//
// Examples:
//   - InflectPhrase("стиральная машина LG F2V5", "accs", "") -> "стиральную машину LG F2V5"
//   - InflectPhrase("Краснодарский край", "loct", "")        -> "Краснодарском крае"
//   - InflectPhrase("зимние кроссовки Nike Air", "gent", "") -> "зимних кроссовок Nike Air"
//   - InflectPhrase("ножницы портновские", "datv", "")       -> "ножницам портновским"
//   - InflectPhrase("чехол для телефона", "gent", "")        -> "чехла для телефона"
//   - InflectPhrase("рабочий день", "gent", "")              -> "рабочего дня"
func (l *Lemmatizer) InflectPhrase(phrase, targetCase, targetNumber string) (string, bool) {
	fields := strings.Fields(phrase)
	if len(fields) == 0 {
		return "", false
	}
	if len(fields) == 1 {
		return l.Inflect(fields[0], targetCase, targetNumber)
	}
	if _, ok := parseCaseIndex(targetCase); !ok {
		return phrase, false
	}
	ps := l.getParadigmStore()
	if ps == nil || ps.words.Len() == 0 {
		return phrase, false
	}

	metas, headIdx, activeEnd := l.analyzePhraseSpan(fields, ps)

	if headIdx < 0 {
		// No head noun found: try inflecting pure Cyrillic adjectives/words before tail.
		changed := false
		out := make([]string, len(fields))
		copy(out, fields)
		for i := 0; i < activeEnd; i++ {
			if !metas[i].hasP {
				continue
			}
			if metas[i].isAdj {
				gender := "masc"
				effNum := parseNumberNorm(targetNumber)
				if bits, has := l.morphBits(metas[i].low); has {
					gIdx := int((bits & morphGenderMask) >> morphGenderShift)
					if gIdx > 0 && gIdx < len(genderNames) {
						gender = genderNames[gIdx]
					}
					if effNum == "" {
						if int((bits&morphNumberMask)>>morphNumberShift) == 2 {
							effNum = "plur"
						} else {
							effNum = "sing"
						}
					}
				}
				if effNum == "" {
					effNum = "sing"
				}
				if inf, ok := l.InflectAdj(fields[i], targetCase, gender, effNum, false); ok {
					out[i] = inf
					changed = true
				}
			} else if inf, ok := l.Inflect(fields[i], targetCase, targetNumber); ok {
				out[i] = inf
				changed = true
			}
		}
		return strings.Join(out, " "), changed
	}

	head := metas[headIdx]
	// Determine effective number, gender, and animacy from head noun.
	effNum := parseNumberNorm(targetNumber)
	if head.ref.flags&pfPltm != 0 {
		effNum = "plur"
	} else if effNum == "" {
		if head.prodIsPl {
			effNum = "plur"
		} else {
			morphLookup := head.low
			if head.compoundTail != "" {
				morphLookup = head.compoundTail
			}
			bits, has := l.morphBits(morphLookup)
			if !has && strings.ContainsRune(morphLookup, '-') {
				if idx := strings.LastIndexByte(morphLookup, '-'); idx >= 0 && idx+1 < len(morphLookup) {
					bits, has = l.morphBits(morphLookup[idx+1:])
				}
			}
			if has {
				nCode := int((bits & morphNumberMask) >> morphNumberShift)
				if nCode == 2 {
					effNum = "plur"
				} else if nCode == 3 {
					// Ambiguous head form (e.g. "комнаты", "машины": gent,sing == nomn,plur):
					// disambiguate using an unambiguous plural modifier ("ванные комнаты", "новые машины").
					effNum = "sing"
					for i := 0; i < activeEnd; i++ {
						if i != headIdx && (metas[i].isAdj || metas[i].isSubxMod) {
							if mb, ok := l.morphBits(metas[i].low); ok && int((mb&morphNumberMask)>>morphNumberShift) == 2 {
								effNum = "plur"
								break
							}
						}
					}
				} else {
					effNum = "sing"
				}
			} else {
				effNum = "sing"
			}
		}
	}
	if head.ref.flags&pfSgtm != 0 && effNum == "plur" {
		effNum = "sing"
	}

	gIdx := int((head.ref.flags & pfGenderMask) >> pfGenderShift)
	headGender := ""
	if gIdx > 0 && gIdx < len(genderNames) {
		headGender = genderNames[gIdx]
	}
	headAnim := head.ref.flags&pfAnim != 0

	out := make([]string, len(fields))
	copy(out, fields)
	anyOK := false

	if head.isAdj {
		if infHead, ok := l.InflectAdj(head.orig, targetCase, headGender, effNum, headAnim); ok {
			out[headIdx] = infHead
			anyOK = true
		}
	} else if infHead, ok := l.Inflect(head.orig, targetCase, effNum); ok {
		out[headIdx] = infHead
		anyOK = true
	}

	for i := 0; i < activeEnd; i++ {
		if i == headIdx {
			continue
		}
		if metas[i].isAdj {
			if infAdj, ok := l.InflectAdj(metas[i].orig, targetCase, headGender, effNum, headAnim); ok {
				out[i] = infAdj
				anyOK = true
			}
		} else if metas[i].isSubxMod {
			if infMod, ok := l.Inflect(metas[i].orig, targetCase, effNum); ok {
				out[i] = infMod
				anyOK = true
			}
		}
	}

	return strings.Join(out, " "), anyOK
}

// AllForms returns all deduplicated inflected wordforms from the paradigm of word (in canonical order).
func (l *Lemmatizer) AllForms(word string) []string {
	trimmed := strings.TrimSpace(word)
	if trimmed == "" || (!isPureCyrillicWord(trimmed) && !isAlnumHyphenCyrillic(trimmed)) {
		return nil
	}
	ps := l.getParadigmStore()
	if ps == nil || ps.words.Len() == 0 {
		return nil
	}
	low := normYo(strings.ToLower(trimmed))
	lm := l.Word(low)
	ref, found := ps.getWord(lm)
	if !found {
		if strings.ContainsRune(low, '-') {
			if _, _, ok := splitTwoPartHyphenNoun(low); ok {
				allCases := [...]string{"nomn", "gent", "datv", "accs", "ablt", "loct"}
				allNums := [...]string{"sing", "plur"}
				seen := make(map[string]struct{}, 12)
				out := make([]string, 0, 12)
				for _, num := range allNums {
					for _, cas := range allCases {
						if form, okH := l.inflectHyphenated(low, cas, num, ps); okH && form != "" {
							if _, dup := seen[form]; !dup {
								seen[form] = struct{}{}
								out = append(out, form)
							}
						}
					}
				}
				if len(out) > 0 {
					return out
				}
			}
		}
		if pref, tail, _, okC := l.splitCompoundPrefixNoun(low, ps); okC {
			if tForms := l.AllForms(tail); len(tForms) > 0 {
				out := make([]string, 0, len(tForms))
				for _, tf := range tForms {
					out = append(out, pref+tf)
				}
				return out
			}
		}
		if pref, tail, _, okI := l.splitInterfixCompoundNoun(low, ps); okI {
			if tForms := l.AllForms(tail); len(tForms) > 0 {
				out := make([]string, 0, len(tForms))
				for _, tf := range tForms {
					out = append(out, pref+tf)
				}
				return out
			}
		}
		if pm, okP := l.inferProductiveNoun(trimmed, low); okP {
			seen := make(map[string]struct{}, len(pm.forms))
			out := make([]string, 0, len(pm.forms))
			for _, f := range pm.forms {
				if f == "" {
					continue
				}
				if _, dup := seen[f]; !dup {
					seen[f] = struct{}{}
					out = append(out, f)
				}
			}
			if len(out) > 0 {
				return out
			}
		}
		return []string{lm}
	}
	if ref.flags&pfFixd != 0 || ref.pid == 0 || int(ref.pid) >= len(ps.defs) {
		return []string{lm}
	}
	def := ps.defs[ref.pid]
	seen := make(map[string]struct{}, len(def.endings))
	out := make([]string, 0, len(def.endings))
	for slot := range def.endings {
		form, ok := applyParadigmSlot(lm, def, slot)
		if !ok || form == "" {
			continue
		}
		if _, dup := seen[form]; !dup {
			seen[form] = struct{}{}
			out = append(out, form)
		}
	}
	return out
}

// PluralizeForm selects the Russian grammatical form matching numeric quantity n:
//   - fractional numbers (e.g. 1.5, 0.5) -> two (genitive singular: "1.5 товара")
//   - n % 100 in 11..14 -> five ("11 товаров")
//   - n % 10 == 1 -> one ("21 товар")
//   - n % 10 in 2..4 -> two ("2 товара")
//   - otherwise -> five ("5 товаров")
func PluralizeForm(n float64, one, two, five string) string {
	abs := math.Abs(n)
	if math.Abs(abs-math.Trunc(abs)) > 1e-9 {
		return two
	}
	iv := int64(math.Round(abs))
	mod100 := iv % 100
	if mod100 >= 11 && mod100 <= 14 {
		return five
	}
	switch iv % 10 {
	case 1:
		return one
	case 2, 3, 4:
		return two
	default:
		return five
	}
}

func formatAgreementNumber(n float64) string {
	if math.Abs(n-math.Trunc(n)) <= 1e-9 {
		return strconv.FormatInt(int64(math.Round(n)), 10)
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

func agreementBucket(n float64) string {
	abs := math.Abs(n)
	if math.Abs(abs-math.Trunc(abs)) > 1e-9 {
		return "frac"
	}
	iv := int64(math.Round(abs))
	mod100 := iv % 100
	if mod100 >= 11 && mod100 <= 14 {
		return "five"
	}
	switch iv % 10 {
	case 1:
		return "one"
	case 2, 3, 4:
		return "two"
	default:
		return "five"
	}
}

func (l *Lemmatizer) agreeHeadForm(head phraseTokMeta, headGender, bucket string, hasModifiers bool) string {
	flags := head.ref.flags
	if flags&pfFixd != 0 {
		return head.orig
	}

	var targetCase, targetNum string
	switch bucket {
	case "one":
		if flags&pfPltm != 0 {
			targetCase, targetNum = "nomn", "plur"
		} else {
			targetCase, targetNum = "nomn", "sing"
		}
	case "frac":
		if flags&pfPltm != 0 {
			targetCase, targetNum = "gent", "plur"
		} else {
			targetCase, targetNum = "gent", "sing"
		}
	case "two":
		if flags&pfPltm != 0 {
			targetCase, targetNum = "gent", "plur"
		} else if flags&pfSubx != 0 {
			// Substantivized adjectives take plural agreement with 2..4:
			// femn -> nomn,plur ("2 ванные", "3 столовые"); masc/neut -> gent,plur ("3 рабочих", "2 животных").
			if headGender == "femn" {
				targetCase, targetNum = "nomn", "plur"
			} else {
				targetCase, targetNum = "gent", "plur"
			}
		} else {
			targetCase, targetNum = "gent", "sing"
		}
	default: // "five"
		if flags&pfSgtm != 0 {
			targetCase, targetNum = "gent", "sing"
		} else {
			// Suppletive & zero-ending counting forms for genitive plural after numerals (0, 5..20, 25..30...).
			switch head.lemma {
			case "год":
				return matchCasing(head.orig, "лет")
			case "человек":
				if !hasModifiers {
					return matchCasing(head.orig, "человек")
				}
			case "радиан", "стерадиан", "карат", "люмен", "кулон", "сименс", "зиверт",
				"электронвольт", "миллиграмм", "микрограмм",
				"мегабайт", "терабайт", "килобайт", "петабайт",
				"мегабит", "терабит", "килобит",
				"гигагерц", "мегагерц", "килогерц",
				"гигаватт", "мегаватт", "милливатт", "миллибар":
				return matchCasing(head.orig, head.lemma)
			}
			targetCase, targetNum = "gent", "plur"
		}
	}

	if head.isAdj {
		if inf, ok := l.InflectAdj(head.orig, targetCase, headGender, targetNum, flags&pfAnim != 0); ok && inf != "" {
			return inf
		}
		return head.orig
	}
	if inf, ok := l.Inflect(head.orig, targetCase, targetNum); ok && inf != "" {
		return inf
	}
	return head.orig
}

// AgreeNumber formats a Russian quantity + agreed noun or short noun phrase
// (e.g. "21 товар", "2 товара", "5 товаров", "1.5 товара", "18 лет", "18 человек",
// "3 рабочих дня", "14 календарных дней", "3 трудовые функции", "5 ножниц").
// Handles suppletive counting forms, ADJF+NOUN phrases, Pltm, Sgtm, Fixd, and trailing brands/prepositional tails.
func (l *Lemmatizer) AgreeNumber(n float64, phrase string) string {
	numStr := formatAgreementNumber(n)
	trimmed := strings.TrimSpace(phrase)
	if trimmed == "" {
		return numStr
	}
	ps := l.getParadigmStore()
	if ps == nil || ps.words.Len() == 0 {
		return numStr + " " + trimmed
	}

	fields := strings.Fields(trimmed)
	metas, headIdx, activeEnd := l.analyzePhraseSpan(fields, ps)
	if headIdx < 0 {
		// Support hyphenated compound SI/technical units with an invariable first part
		// (e.g. "киловатт-час" -> "5 киловатт-часов", "ньютон-метр" -> "2 ньютон-метра",
		//  "фунт-сила" -> "5 фунт-сил", "килограмм-сила" -> "2 килограмм-силы").
		if len(fields) == 1 && strings.Count(fields[0], "-") == 1 {
			parts := strings.SplitN(fields[0], "-", 2)
			left, right := parts[0], parts[1]
			if isPureCyrillicWord(left) && isPureCyrillicWord(right) {
				switch normYo(strings.ToLower(left)) {
				case "киловатт", "мегаватт", "гигаватт", "ватт",
					"ампер", "миллиампер", "вольт", "ньютон",
					"фунт", "килограмм", "тонна", "тонно",
					"человеко", "машино", "нормо", "койко", "пассажиро":
					agreedRight := l.AgreeNumber(n, right)
					if idx := strings.IndexByte(agreedRight, ' '); idx >= 0 {
						return numStr + " " + left + "-" + agreedRight[idx+1:]
					}
				}
			}
		}
		return numStr + " " + trimmed
	}

	head := metas[headIdx]
	gIdx := int((head.ref.flags & pfGenderMask) >> pfGenderShift)
	headGender := ""
	if gIdx > 0 && gIdx < len(genderNames) {
		headGender = genderNames[gIdx]
	}
	headAnim := head.ref.flags&pfAnim != 0

	hasModifiers := false
	for i := 0; i < activeEnd; i++ {
		if i != headIdx && (metas[i].isAdj || metas[i].isSubxMod) {
			hasModifiers = true
			break
		}
	}

	bucket := agreementBucket(n)

	out := make([]string, len(fields))
	copy(out, fields)
	out[headIdx] = l.agreeHeadForm(head, headGender, bucket, hasModifiers)

	if hasModifiers {
		var adjCase, adjNum string
		switch bucket {
		case "one":
			if head.ref.flags&pfPltm != 0 {
				adjCase, adjNum = "nomn", "plur"
			} else {
				adjCase, adjNum = "nomn", "sing"
			}
		case "frac":
			if head.ref.flags&pfPltm != 0 {
				adjCase, adjNum = "gent", "plur"
			} else {
				adjCase, adjNum = "gent", "sing"
			}
		case "two":
			if head.ref.flags&pfPltm != 0 {
				adjCase, adjNum = "gent", "plur"
			} else if head.ref.flags&pfSgtm != 0 {
				adjCase, adjNum = "gent", "sing"
			} else if headGender == "femn" {
				adjCase, adjNum = "nomn", "plur"
			} else {
				adjCase, adjNum = "gent", "plur"
			}
		default: // "five"
			if head.ref.flags&pfSgtm != 0 {
				adjCase, adjNum = "gent", "sing"
			} else {
				adjCase, adjNum = "gent", "plur"
			}
		}

		for i := 0; i < activeEnd; i++ {
			if i == headIdx {
				continue
			}
			if metas[i].isAdj {
				if infAdj, ok := l.InflectAdj(metas[i].orig, adjCase, headGender, adjNum, headAnim); ok && infAdj != "" {
					out[i] = infAdj
				}
			} else if metas[i].isSubxMod {
				if infMod, ok := l.Inflect(metas[i].orig, adjCase, adjNum); ok && infMod != "" {
					out[i] = infMod
				}
			}
		}
	}

	return numStr + " " + strings.Join(out, " ")
}

func isRusConsonant(r rune) bool {
	switch r {
	case 'б', 'в', 'г', 'д', 'ж', 'з', 'й', 'к', 'л', 'м', 'н', 'п', 'р', 'с', 'т', 'ф', 'х', 'ц', 'ч', 'ш', 'щ':
		return true
	}
	return false
}

// Preposition selects the natural Russian phonetic allomorph of a preposition ("в/во", "с/со", "к/ко", "о/об/обо")
// for the given nextWord, preserving capitalization of prep.
func Preposition(prep, nextWord string) string {
	p := strings.TrimSpace(prep)
	nw := normYo(strings.ToLower(strings.TrimSpace(nextWord)))
	if p == "" || nw == "" {
		return p
	}
	pLow := normYo(strings.ToLower(p))
	rNext := []rune(nw)
	if len(rNext) == 0 {
		return p
	}
	r0 := rNext[0]
	var r1 rune
	if len(rNext) > 1 {
		r1 = rNext[1]
	}

	chosen := pLow
	switch pLow {
	case "в", "во":
		chosen = "в"
		if ((r0 == 'в' || r0 == 'ф') && isRusConsonant(r1)) ||
			strings.HasPrefix(nw, "вс") || strings.HasPrefix(nw, "мног") ||
			nw == "сне" || nw == "дворе" || nw == "льду" || nw == "рту" ||
			nw == "время" || nw == "лбу" || nw == "мгле" || nw == "мрак" || nw == "мраке" {
			chosen = "во"
		}
	case "с", "со":
		chosen = "с"
		if ((r0 == 'с' || r0 == 'з' || r0 == 'ш' || r0 == 'ж' || r0 == 'щ') && isRusConsonant(r1)) ||
			strings.HasPrefix(nw, "вс") || strings.HasPrefix(nw, "мн") ||
			strings.HasPrefix(nw, "дн") || strings.HasPrefix(nw, "льн") ||
			strings.HasPrefix(nw, "лб") || strings.HasPrefix(nw, "рт") ||
			strings.HasPrefix(nw, "рж") || nw == "сна" || nw == "сном" {
			chosen = "со"
		}
	case "к", "ко":
		chosen = "к"
		if (r0 == 'к' && isRusConsonant(r1)) ||
			strings.HasPrefix(nw, "вс") || nw == "мне" ||
			nw == "дню" || nw == "дну" || nw == "сну" || nw == "лбу" || nw == "рту" {
			chosen = "ко"
		}
	case "о", "об", "обо":
		chosen = "о"
		if nw == "мне" || nw == "всем" || nw == "всех" || nw == "всей" || nw == "всему" || nw == "всего" {
			chosen = "обо"
		} else if r0 == 'а' || r0 == 'и' || r0 == 'о' || r0 == 'у' || r0 == 'э' {
			chosen = "об"
		}
	}
	return matchCasing(p, chosen)
}
