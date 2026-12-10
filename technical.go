package rulemma

import (
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// TokenizerOptions configures optional v0.3 technical & e-commerce tokenization behavior.
// Zero value preserves conservative defaults; use TechnicalTokenizerOptions() for the full technical profile.
type TokenizerOptions struct {
	// NormalizeHomoglyphs fixes mixed Cyrillic+Latin lookalike letters inside a single token
	// (e.g. "cм" -> "см", "рrо" -> "pro", "intеl" -> "intel", "аsus" -> "asus").
	NormalizeHomoglyphs bool
	// SplitHyphens splits purely alphabetic hyphenated words ("онлайн-курсы" -> "онлайн", "курсы")
	// while keeping numeric ranges ("10-20") and model codes intact.
	SplitHyphens bool
	// SplitNumberUnit splits attached number+unit pairs ("5мм" -> "5", "мм"; "12в" -> "12", "в")
	// without breaking alphanumeric model codes like "3d", "4k", "5g", "55c6k".
	SplitNumberUnit bool
	// CompactCodes merges letter-digit model code tokens separated by hyphen or space
	// (e.g. "p-6000" / "p 6000" -> "p6000", "мб-23" / "мб 23" -> "мб23", "ecam 220" -> "ecam220").
	CompactCodes bool
}

// TechnicalTokenizerOptions returns the standard v0.3 technical e-commerce tokenizer options.
func TechnicalTokenizerOptions() TokenizerOptions {
	return TokenizerOptions{
		NormalizeHomoglyphs: true,
		SplitNumberUnit:     true,
	}
}

// KeyOptions configures Lemmatizer.KeyWithOptions (v0.3 opt-in profiles; default LemmaKey/SemanticKey stay unchanged).
type KeyOptions struct {
	// Semantic folds relational adjectives to nouns via adj_noun (false = lemma_key, true = semantic_key).
	Semantic bool
	// Profile selects a named tokenization/key preset: "" or "default" (legacy v0.2 behavior) | "technical".
	Profile string
	// StopWords overrides DefaultKeyStopWords when non-nil (empty map disables stop-word removal).
	StopWords map[string]struct{}
	// Tokenizer enables fine-grained tokenization flags when Profile == "technical" (or any flag is set).
	Tokenizer TokenizerOptions
	// PreservePrepBindings binds negation/range prepositions ("без", "не", "кроме", "против")
	// to their following lemma before sorting ("без сахара с молоком" -> "без_сахар молоко" != "без_молоко сахар").
	PreservePrepBindings bool
	// BindPurposePrep additionally binds purpose/style prepositions ("для", "под") to their following noun
	// ("пластик для окон" -> "для_окно пластик" != "пластиковые окна" -> "окно пластик";
	//  "цепочка под золото" -> "под_золото цепочка" != "золотая цепочка" -> "золото цепочка").
	BindPurposePrep bool
	// KeepWords prevents adj->noun folding for listed canonical lemmas (protects head nouns such as "пластик").
	KeepWords map[string]struct{}
	// ExcludeAdjToNoun disables adj->noun folding for specific adjective lemmas.
	ExcludeAdjToNoun map[string]struct{}
}

// TechToken represents a single token produced by TokenizeTechnical.
type TechToken struct {
	Text           string // normalized token text (lowercased, ё->е, decimal ','->'.', dim '×'->'x')
	Orig           string // original surface substring before lowercasing
	IsTech         bool   // true for atomic technical tokens (decimals, dims, slash abbrs, plus tokens, contextual units)
	IsNum          bool   // true when token carries a numeric value (int, decimal, range, dim, num_slash)
	afterClauseSep   bool
	prevGapOnlySpace bool
	prevAdjacent     bool
	fromSplitHyphen  bool
}

var (
	cyrToLatHomoglyph = map[rune]rune{
		'а': 'a', 'А': 'A',
		'в': 'b', 'В': 'B',
		'с': 'c', 'С': 'C',
		'е': 'e', 'Е': 'E',
		'н': 'h', 'Н': 'H',
		'к': 'k', 'К': 'K',
		'м': 'm', 'М': 'M',
		'о': 'o', 'О': 'O',
		'р': 'p', 'Р': 'P',
		'т': 't', 'Т': 'T',
		'х': 'x', 'Х': 'X',
		'у': 'y', 'У': 'Y',
	}
	latToCyrHomoglyph = map[rune]rune{
		'a': 'а', 'A': 'А',
		'c': 'с', 'C': 'С',
		'e': 'е', 'E': 'Е',
		'k': 'к', 'K': 'К',
		'm': 'м', 'M': 'М',
		'o': 'о', 'O': 'О',
		'p': 'р', 'P': 'Р',
		't': 'т', 'T': 'Т',
		'x': 'х', 'X': 'Х',
		'y': 'у', 'Y': 'У',
		'h': 'н', 'H': 'Н',
		'b': 'в', 'B': 'В',
	}
)

func isCyrLetter(r rune) bool {
	return (r >= 'а' && r <= 'я') || (r >= 'А' && r <= 'Я') || r == 'ё' || r == 'Ё'
}

func isLatLetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

var romanNumeralsUpper = map[string]struct{}{
	"I": {}, "II": {}, "III": {}, "IV": {}, "V": {},
	"VI": {}, "VII": {}, "VIII": {}, "IX": {}, "X": {},
	"XI": {}, "XII": {}, "XIII": {}, "XIV": {}, "XV": {},
	"XVI": {}, "XVII": {}, "XVIII": {}, "XIX": {}, "XX": {},
}

func isLowerCyrLetter(r rune) bool {
	return (r >= 'а' && r <= 'я') || r == 'ё'
}

// isRomanCyrSubindex reports whether tok is a standard Russian GOST/SanPiN designation
// consisting of an uppercase Roman numeral (I..XX) followed by a single lowercase Cyrillic
// subindex letter (e.g. "Iа", "Iб", "IIа", "IIб", "IIIа", "IVа").
// Such tokens intentionally mix Latin Roman digits with Cyrillic letters and must not be rewritten.
func isRomanCyrSubindex(tok string) bool {
	lastRune, sz := utf8.DecodeLastRuneInString(tok)
	if sz <= 0 || len(tok) <= sz || !isLowerCyrLetter(lastRune) {
		return false
	}
	_, ok := romanNumeralsUpper[tok[:len(tok)-sz]]
	return ok
}

// isVisualCyrHomoglyph / isVisualLatHomoglyph match letters that look visually similar in their
// current letter case (lowercase в/н/м/т and b/h/m/t are visually distinct and serve as
// reliable script anchors for hybrid tokens such as "WiFiроутер", "МocкваToday", and "cм",
// while к/k remain homoglyphs so real typos like "ноутбуk" and "kнига" are repaired).
func isVisualCyrHomoglyph(r rune) bool {
	switch r {
	case 'а', 'А', 'е', 'Е', 'к', 'К', 'о', 'О', 'р', 'Р', 'с', 'С', 'у', 'У', 'х', 'Х',
		'В', 'Н', 'М', 'Т':
		return true
	}
	return false
}

func isVisualLatHomoglyph(r rune) bool {
	switch r {
	case 'a', 'A', 'e', 'E', 'k', 'K', 'o', 'O', 'p', 'P', 'c', 'C', 'y', 'Y', 'x', 'X',
		'B', 'H', 'M', 'T':
		return true
	}
	return false
}

// normalizeTokenHomoglyphs fixes mixed Cyrillic+Latin homoglyph characters inside a single word token.
// Pure Cyrillic, pure Latin, and Roman-numeral + Cyrillic subindex designations ("Iа", "IIа") are returned unchanged.
// Intentional multi-script hybrid brands/titles containing visually distinct letters of BOTH scripts
// (e.g. "MusikФет", "БрянскToday", "iconрадио", "СберBank", "WiFiроутер") keep their intact segments untouched
// and idempotently repair only visual-homoglyph runs strictly embedded inside a surrounding anchored segment.
func normalizeTokenHomoglyphs(tok string) string {
	if isRomanCyrSubindex(tok) {
		return tok
	}
	var hasCyr, hasLat bool
	var uniqCyr, uniqLat int
	var totalCyr, totalLat int
	for _, r := range tok {
		if isCyrLetter(r) {
			hasCyr = true
			totalCyr++
			if !isVisualCyrHomoglyph(r) {
				uniqCyr++
			}
		} else if isLatLetter(r) {
			hasLat = true
			totalLat++
			if !isVisualLatHomoglyph(r) {
				uniqLat++
			}
		}
	}
	if !hasCyr || !hasLat {
		return tok
	}

	// If both scripts have visually distinct letters (e.g. "БрянскToday", "MusikФет", "iconрадио", "WiFiроутер"),
	// converting the entire token to one script cannot eliminate mixed script and would corrupt the intact
	// minority segment ("БрянскТоdау", "MusikФet", "iсоnрадио", "WiFipoytep").
	// Use a linear O(N) doubly-linked list of script runs with a FIFO worklist: convert a visual-homoglyph run
	// strictly surrounded by the opposite script only when at least one adjacent opposite-script run contains a
	// visually distinct anchor letter (never across a CamelCase segment boundary). Each merge eliminates 2 runs
	// and converts each rune at most once, guaranteeing O(N) time and strict idempotency.
	if uniqCyr > 0 && uniqLat > 0 {
		runes := []rune(tok)
		n := len(runes)
		const (
			scriptOther uint8 = 0
			scriptCyr   uint8 = 1
			scriptLat   uint8 = 2
		)
		type scriptRun struct {
			start   int
			end     int
			sc      uint8
			allHomo bool
			hasUniq bool
			prev    int
			next    int
			dead    bool
		}
		runs := make([]scriptRun, 0, 8)
		for i := 0; i < n; {
			var sc uint8
			if isCyrLetter(runes[i]) {
				sc = scriptCyr
			} else if isLatLetter(runes[i]) {
				sc = scriptLat
			}
			j := i + 1
			for j < n {
				var sc2 uint8
				if isCyrLetter(runes[j]) {
					sc2 = scriptCyr
				} else if isLatLetter(runes[j]) {
					sc2 = scriptLat
				}
				if sc2 != sc {
					break
				}
				j++
			}
			allHomo := sc == scriptCyr || sc == scriptLat
			hasUniq := false
			if allHomo {
				for k := i; k < j; k++ {
					if sc == scriptCyr {
						if !isVisualCyrHomoglyph(runes[k]) {
							allHomo = false
							hasUniq = true
						}
					} else {
						if !isVisualLatHomoglyph(runes[k]) {
							allHomo = false
							hasUniq = true
						}
					}
				}
			}
			idx := len(runs)
			runs = append(runs, scriptRun{
				start:   i,
				end:     j,
				sc:      sc,
				allHomo: allHomo,
				hasUniq: hasUniq,
				prev:    idx - 1,
				next:    idx + 1,
			})
			i = j
		}
		if len(runs) > 0 {
			runs[len(runs)-1].next = -1
		}

		canFlip := func(r int) bool {
			if r < 0 || r >= len(runs) || runs[r].dead {
				return false
			}
			cur := runs[r]
			if (cur.sc != scriptCyr && cur.sc != scriptLat) || !cur.allHomo {
				return false
			}
			if cur.prev < 0 || cur.next < 0 {
				return false
			}
			// Never fold across a CamelCase segment boundary (e.g. 'T' in "БрянскTоday" or 'к' before "Today").
			if (unicode.IsLower(runes[cur.start-1]) && unicode.IsUpper(runes[cur.start])) ||
				(unicode.IsLower(runes[cur.end-1]) && unicode.IsUpper(runes[cur.end])) {
				return false
			}
			opp := scriptLat
			if cur.sc == scriptLat {
				opp = scriptCyr
			}
			left, right := runs[cur.prev], runs[cur.next]
			if left.sc != opp || right.sc != opp {
				return false
			}
			return left.hasUniq || right.hasUniq
		}

		queue := make([]int, 0, len(runs))
		for r := 1; r+1 < len(runs); r++ {
			if canFlip(r) {
				queue = append(queue, r)
			}
		}

		anyChanged := false
		for head := 0; head < len(queue); head++ {
			r := queue[head]
			if !canFlip(r) {
				continue
			}
			cur := &runs[r]
			for k := cur.start; k < cur.end; k++ {
				if cur.sc == scriptCyr {
					runes[k] = cyrToLatHomoglyph[runes[k]]
				} else {
					runes[k] = latToCyrHomoglyph[runes[k]]
				}
			}
			anyChanged = true

			// Merge L + r + R into L in O(1) and enqueue only the newly exposed neighbors of L.
			lIdx := cur.prev
			rIdx := cur.next
			nextAfter := runs[rIdx].next
			runs[lIdx].end = runs[rIdx].end
			runs[lIdx].hasUniq = runs[lIdx].hasUniq || runs[rIdx].hasUniq
			runs[lIdx].allHomo = false
			runs[lIdx].next = nextAfter
			if nextAfter >= 0 {
				runs[nextAfter].prev = lIdx
			}
			cur.dead = true
			runs[rIdx].dead = true

			if runs[lIdx].prev >= 0 && canFlip(runs[lIdx].prev) {
				queue = append(queue, runs[lIdx].prev)
			}
			if nextAfter >= 0 && canFlip(nextAfter) {
				queue = append(queue, nextAfter)
			}
		}
		if !anyChanged {
			return tok
		}
		return string(runes)
	}

	// Decide dominant script: unique non-homoglyph letters win; tie-break by count (prefer Cyrillic for RU units like "cм").
	toLat := false
	if uniqLat > uniqCyr {
		toLat = true
	} else if uniqCyr > uniqLat {
		toLat = false
	} else {
		// All letters are homoglyphs (e.g. "cм" has lat 'c' + cyr 'м', "рrо" has uniqLat 'r' handled above)
		// Check known Russian 2-letter units/words first: "cм"/"см", "мaч", etc.
		toLat = totalLat > totalCyr
	}

	var b strings.Builder
	b.Grow(len(tok))
	for _, r := range tok {
		if toLat {
			if rep, ok := cyrToLatHomoglyph[r]; ok {
				b.WriteRune(rep)
				continue
			}
		} else {
			if rep, ok := latToCyrHomoglyph[r]; ok {
				b.WriteRune(rep)
				continue
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

// NormalizeHomoglyphs repairs mixed Cyrillic+Latin homoglyph characters inside individual tokens
// while preserving whitespace, punctuation, and pure-script tokens untouched.
// Examples: "cм" -> "см", "рrо" -> "pro", "intеl" -> "intel", "аsus" -> "asus", "sоny" -> "sony".
func NormalizeHomoglyphs(text string) string {
	if text == "" {
		return ""
	}
	var out strings.Builder
	out.Grow(len(text))
	var cur strings.Builder

	flush := func() {
		if cur.Len() == 0 {
			return
		}
		out.WriteString(normalizeTokenHomoglyphs(cur.String()))
		cur.Reset()
	}

	for _, r := range text {
		if isCyrLetter(r) || isLatLetter(r) || (r >= '0' && r <= '9') {
			cur.WriteRune(r)
		} else {
			flush()
			out.WriteRune(r)
		}
	}
	flush()
	return out.String()
}

// NormalizeHomoglyphsBatch applies NormalizeHomoglyphs to every string in texts using a worker pool
// when workers > 1 and the batch is large enough. Always returns a slice of len(texts).
func NormalizeHomoglyphsBatch(texts []string, workers int) []string {
	n := len(texts)
	if n == 0 {
		return nil
	}
	out := make([]string, n)
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	if workers < 1 {
		workers = 1
	}
	if workers == 1 || n < 512 {
		for i, t := range texts {
			out[i] = NormalizeHomoglyphs(t)
		}
		return out
	}
	if workers > n {
		workers = n
	}
	var wg sync.WaitGroup
	chunk := (n + workers - 1) / workers
	for w := 0; w < workers; w++ {
		start := w * chunk
		if start >= n {
			break
		}
		end := start + chunk
		if end > n {
			end = n
		}
		wg.Add(1)
		go func(s, e int) {
			defer wg.Done()
			for i := s; i < e; i++ {
				out[i] = NormalizeHomoglyphs(texts[i])
			}
		}(start, end)
	}
	wg.Wait()
	return out
}

func isUnicodeDash(r rune) bool {
	return (r >= '\u2010' && r <= '\u2015') || r == '\u2212' || r == '\uFE58' || r == '\uFE63' || r == '\uFF0D'
}

// normalizeUnicodeDashes converts Unicode hyphen/dash/minus variants (U+2010..U+2015, U+2212,
// U+FE58, U+FE63, U+FF0D) to ASCII '-' without allocating on ASCII-only inputs.
func normalizeUnicodeDashes(s string) string {
	hasDash := false
	for _, r := range s {
		if isUnicodeDash(r) {
			hasDash = true
			break
		}
	}
	if !hasDash {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if isUnicodeDash(r) {
			b.WriteByte('-')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Precompiled technical token scanners (compiled once at init, 0 external deps).
var (
	// Direct match patterns (no lookbehind needed in Go RE2; boundaries handled by scanner loop).
	reSlashAbbr      = regexp.MustCompile(`(?i)^(?:б\s*/\s*у|в\s*/\s*ч|ж\s*/\s*д|х\s*/\s*б|б\s*/\s*н)(?:$|[^a-zа-яё0-9])`)
	reDottedBU       = regexp.MustCompile(`(?i)^(?:б\.у\.?|б\.\s+у\.)(?:$|[^a-zа-яё0-9])`)
	reAmpEntityBrand = regexp.MustCompile(`(?i)^[a-z]{1,3}&amp;[a-z]{1,3}(?:$|[^a-zа-яё0-9&=])`)
	reAmpBrand       = regexp.MustCompile(`(?i)^[a-z]{1,3}&[a-z]{1,3}(?:$|[^a-zа-яё0-9&=])`)
	reDottedUni = regexp.MustCompile(`(?i)^(?:л\.\s*с\.?|кв\.\s*м\.?|куб\.\s*м\.?|[mм]\.2)(?:$|[^a-zа-яё0-9])`)
	reSlashUni  = regexp.MustCompile(`(?i)^(?:об/мин|км/ч|м/с|мг/мл|кг/см2?|л/мин|л/ч|вт/ч|квт/ч)(?:$|[^a-zа-яё0-9])`)
	reDim       = regexp.MustCompile(`(?i)^\d+(?:[.,]\d+)?(?:\s*[xх×*]\s*\d+(?:[.,]\d+)?)+`)
	reNumSlash  = regexp.MustCompile(`^\d+(?:[.,]\d+)?(?:/\d+(?:[.,]\d+)?)+`)
	reNumRange  = regexp.MustCompile(`^\d+(?:[.,]\d+)?(?:\s*[–—-]\s*\d+(?:[.,]\d+)?)+`)
	reDecimal   = regexp.MustCompile(`^\d+(?:[.,]\d+)+`)
	rePlusTok   = regexp.MustCompile(`(?i)^[a-zа-яё0-9]+\+{1,3}`)
	reSpace     = regexp.MustCompile(`\s+`)

	attachedUnits = map[string]struct{}{
		"мм": {}, "см": {}, "дм": {}, "м": {}, "км": {},
		"м2": {}, "м3": {}, "см2": {}, "см3": {},
		"мг": {}, "г": {}, "гр": {}, "кг": {},
		"мл": {}, "л": {},
		"шт": {}, "об": {}, "мин": {}, "сек": {},
		"вт": {}, "квт": {}, "в": {}, "а": {}, "ма": {}, "ач": {}, "мач": {},
		"ом": {}, "ком": {}, "мом": {}, "мкф": {}, "нф": {}, "пф": {},
		"гц": {}, "кгц": {}, "мгц": {}, "ггц": {},
		"кб": {}, "мб": {}, "гб": {}, "тб": {},
		"кбит": {}, "мбит": {}, "гбит": {},
		"бар": {}, "атм": {}, "кпа": {}, "мпа": {}, "лм": {}, "втч": {}, "квтч": {}, "ккал": {},
		"mm": {}, "cm": {}, "kg": {}, "ml": {}, "v": {}, "w": {}, "kb": {}, "mb": {}, "gb": {}, "tb": {}, "hz": {}, "mah": {},
	}

	// Full Russian inflected forms of common measurement units (populated once in init() from unitSpecs)
	// so CompactCodes, electricalFollowUnits, and canonKeyUnitAfterNum share one complete paradigm source.
	fullUnitWords = map[string]struct{}{}

	// Narrow allowlist of unambiguous hardware/model revision suffixes joined by CompactCodes
	// after an integer code (>= 2 digits) or Latin alpha+digit model token ("7600 XT" -> "7600xt",
	// "rtx 4060 ti" -> "rtx4060ti"), avoiding apparel sizes (xl/xs), brands (lg/hp), and standards (tv/hd).
	modelCodeSuffixes = map[string]struct{}{
		"xt": {}, "xtx": {}, "ti": {}, "gt": {}, "gtx": {}, "gs": {}, "gx": {},
		"oc": {}, "se": {}, "fe": {}, "hx": {}, "hs": {}, "hq": {}, "kf": {}, "ks": {},
	}

	unambiguousShortUnits = map[string]struct{}{
		"л": {}, "г": {}, "м": {}, "ч": {}, "v": {}, "w": {}, "l": {}, "g": {}, "m": {},
		"вт": {}, "квт": {}, "ма": {}, "ач": {}, "мач": {}, "гц": {}, "мкф": {},
	}
	ambiguousShortUnits = map[string]struct{}{
		"в": {}, "а": {}, "об": {},
	}
	// Electrical units that legitimately pair with a preceding "в"/"а" measurement
	// (e.g. "24 в 2 а", "12 в 50 вт", "12 в 7 ач"), unlike general counters ("3 в 1 шт").
	// Full Russian inflected forms of electrical units are added from unitSpecs in init().
	electricalFollowUnits = map[string]struct{}{
		"а": {}, "ма": {}, "ач": {}, "мач": {}, "вт": {}, "квт": {}, "в": {},
		"гц": {}, "ом": {}, "ком": {}, "мкф": {},
	}
	boundPrepositions = map[string]struct{}{
		"от": {}, "до": {},
	}
	// Context-canonical measurement units folded in KeyWithOptions strictly after a numeric token
	// without an intervening punctuation separator ("256 gb" -> "256 гб", "1 литр" -> "1 л", "16 ампер" -> "16 а").
	// Full Russian inflected forms of литр* and ампер* are added from unitSpecs in init().
	canonKeyUnitAfterNum = map[string]string{
		"kb": "кб", "mb": "мб", "gb": "гб", "tb": "тб",
	}
	// Single-source paradigm specs for Russian measurement units populated in init().
	unitMascHardEndings = []string{"", "а", "у", "ом", "е", "ы", "ов", "ам", "ами", "ах"}
	unitMascTsEndings   = []string{"", "а", "у", "ем", "е", "ы", "ев", "ам", "ами", "ах"}
	unitFemnKaEndings   = []string{"а", "и", "", "у", "ой", "ою", "е", "ам", "ами", "ах"}
	fullUnitSpecs       = []struct {
		stem       string
		endings    []string
		canon      string
		electrical bool
	}{
		{"литр", unitMascHardEndings, "л", false},
		{"миллилитр", unitMascHardEndings, "", false},
		{"грамм", unitMascHardEndings, "", false},
		{"килограмм", unitMascHardEndings, "", false},
		{"миллиграмм", unitMascHardEndings, "", false},
		{"метр", unitMascHardEndings, "", false},
		{"сантиметр", unitMascHardEndings, "", false},
		{"миллиметр", unitMascHardEndings, "", false},
		{"километр", unitMascHardEndings, "", false},
		{"ватт", unitMascHardEndings, "", true},
		{"киловатт", unitMascHardEndings, "", true},
		{"вольт", unitMascHardEndings, "", true},
		{"ампер", unitMascHardEndings, "а", true},
		{"герц", unitMascTsEndings, "", true},
		{"килогерц", unitMascTsEndings, "", true},
		{"мегагерц", unitMascTsEndings, "", true},
		{"гигагерц", unitMascTsEndings, "", true},
		{"штук", unitFemnKaEndings, "", false},
		{"килобайт", unitMascHardEndings, "", false},
		{"мегабайт", unitMascHardEndings, "", false},
		{"гигабайт", unitMascHardEndings, "", false},
		{"терабайт", unitMascHardEndings, "", false},
		{"дюйм", unitMascHardEndings, "", false},
	}
	// Guards preventing space-separated "б у" from collapsing to "б/у" when "б" is the conditional
	// particle "бы" ("если б у меня", "хотя б у него") or a letter designation ("класс б у школы").
	buPrevGuardWords = map[string]struct{}{
		"если": {}, "хотя": {}, "хоть": {}, "что": {}, "чтобы": {}, "как": {},
		"когда": {}, "где": {}, "куда": {}, "кто": {}, "чем": {}, "да": {},
		"уж": {}, "вряд": {}, "едва": {}, "лишь": {}, "только": {}, "не": {},
		"ни": {}, "вот": {}, "тут": {}, "там": {}, "он": {}, "она": {}, "оно": {},
		"они": {}, "я": {}, "мы": {}, "ты": {}, "вы": {}, "все": {}, "это": {},
		"то": {}, "так": {}, "еще": {}, "тоже": {}, "также": {}, "мог": {},
		"могла": {}, "могли": {}, "было": {}, "хорошо": {}, "ладно": {}, "лучше": {},
		"надо": {}, "нужно": {}, "можно": {}, "стоило": {},
		"класс": {}, "корпус": {}, "литера": {}, "секция": {}, "группа": {},
		"подъезд": {}, "блок": {}, "вариант": {}, "пункт": {}, "витамин": {},
		"категория": {}, "серия": {}, "план": {}, "тип": {}, "размер": {}, "а": {},
		"дом": {}, "строение": {}, "квартира": {}, "офис": {}, "кабинет": {},
		"зал": {}, "ряд": {}, "сектор": {}, "здание": {},
	}
	buAddrAnchors = map[string]struct{}{
		"дом": {}, "корпус": {}, "строение": {}, "литера": {}, "подъезд": {},
		"офис": {}, "квартира": {}, "кабинет": {}, "участок": {}, "гараж": {},
		"бокс": {}, "д": {}, "к": {}, "стр": {},
	}
	buNextPronounGuard = map[string]struct{}{
		"меня": {}, "тебя": {}, "него": {}, "нее": {}, "них": {}, "нас": {},
		"вас": {}, "кого": {}, "себя": {}, "этого": {}, "того": {}, "моей": {},
		"моего": {}, "нашего": {}, "вашего": {}, "своего": {}, "всех": {},
		"каждого": {}, "другого": {},
	}
	buPastVerbNounExceptions = map[string]struct{}{
		"пила": {}, "бензопила": {}, "электропила": {}, "мотопила": {},
		"зеркало": {}, "покрывало": {}, "одеяло": {}, "мыло": {}, "сверло": {},
		"кресло": {}, "масло": {}, "седло": {}, "стекло": {}, "шило": {},
		"жало": {}, "правило": {}, "точило": {}, "чучело": {},
		"стол": {}, "стул": {}, "чехол": {}, "котел": {}, "пенал": {},
		"канал": {}, "сигнал": {}, "журнал": {}, "металл": {}, "самосвал": {},
		"подвал": {}, "штурвал": {}, "мангал": {}, "материал": {}, "портал": {},
		"квартал": {}, "бокал": {}, "вокал": {}, "овал": {}, "финал": {},
		"оригинал": {}, "терминал": {}, "номинал": {}, "персонал": {}, "арсенал": {},
		"филиал": {}, "сериал": {}, "идеал": {}, "причал": {}, "накал": {},
		"оскал": {}, "кинжал": {}, "футбол": {}, "акрил": {}, "винил": {},
		"крокодил": {}, "тротил": {}, "тагил": {}, "туфли": {}, "гусли": {},
		"ясли": {}, "бахилы": {}, "чернила": {}, "беспредел": {}, "отдел": {},
		"раздел": {}, "предел": {}, "прицел": {}, "факел": {}, "ангел": {},
		"козел": {}, "узел": {}, "осел": {}, "орел": {}, "аул": {}, "баул": {},
		"караул": {}, "мотострел": {}, "прострел": {}, "дизель": {}, "стиль": {},
	}
	unitFollowOK = map[string]struct{}{
		"и": {}, "или": {}, "а": {}, "с": {}, "со": {}, "для": {}, "на": {}, "по": {},
		"из": {}, "от": {}, "до": {}, "под": {}, "к": {}, "у": {}, "о": {}, "об": {},
		"без": {}, "не": {}, "купить": {}, "цена": {}, "цены": {}, "недорого": {}, "дешево": {},
		"фото": {}, "отзывы": {}, "отзыв": {}, "вольт": {}, "ампер": {}, "ватт": {}, "мин": {},
		"гц": {}, "ма": {}, "ач": {}, "мач": {}, "аккумулятор": {}, "блок": {}, "питание": {},
		"зарядка": {}, "адаптер": {}, "двигатель": {}, "насос": {}, "лента": {}, "лампа": {},
	}

	negationBindPreps = map[string]struct{}{
		"без": {}, "не": {}, "кроме": {}, "против": {},
	}

	// Anchors after which a single-letter specifier ("витамин с", "витамин а", "класс а", "категория в",
	// "серия с", "usb c", "type c") is preserved as a technical token even in lowercase queries.
	cyrDesignatorAnchors = map[string]struct{}{
		"витамин": {}, "витамины": {}, "витамина": {}, "витамином": {}, "витамине": {}, "витаминов": {},
		"класс": {}, "класса": {}, "классе": {}, "классу": {}, "классом": {}, "классы": {},
		"категория": {}, "категории": {}, "категорию": {}, "категорией": {},
		"группа": {}, "группы": {}, "группе": {}, "группу": {}, "группой": {},
		"серия": {}, "серии": {}, "серию": {}, "серией": {},
		"тип": {}, "типа": {}, "типу": {}, "типом": {}, "типе": {},
		"размер": {}, "размера": {}, "размере": {}, "размеры": {},
		"сорт": {}, "сорта": {}, "резус": {}, "грейд": {}, "марка": {}, "марки": {},
		"уровень": {}, "уровня": {}, "формат": {}, "формата": {},
		"разъем": {}, "разъема": {}, "порт": {}, "порта": {}, "гнездо": {}, "штекер": {},
		"гост": {}, "снип": {},
	}
	latDesignatorAnchors = map[string]struct{}{
		"usb": {}, "type": {}, "hdmi": {}, "displayport": {}, "pci": {}, "sata": {},
		"din": {}, "ral": {}, "iso": {}, "class": {}, "grade": {}, "series": {}, "size": {}, "vitamin": {},
	}
	// Tokens that safely follow lowercase ambiguous single-letter specifiers "с" / "в"
	// (e.g. "витамин с для лица", "витамин с купить", "витамин с шипучие", "категория в права")
	// while NOT matching prepositional phrases like "витамины с цинком", "витамины в капсулах", "класс в школе".
	afterSpecWordOK = map[string]struct{}{
		"для": {}, "от": {}, "на": {}, "по": {}, "из": {}, "при": {}, "без": {}, "в": {}, "и": {}, "или": {},
		"купить": {}, "цена": {}, "цены": {}, "отзывы": {}, "отзыв": {}, "инструкция": {},
		"польза": {}, "норма": {}, "дефицит": {}, "дозировка": {}, "курс": {}, "аналоги": {},
		"таблетки": {}, "таблетках": {}, "капсулы": {}, "капсулах": {}, "ампулы": {}, "ампулах": {},
		"сыворотка": {}, "крем": {}, "маска": {}, "тоник": {}, "гель": {}, "комплекс": {}, "порошок": {},
		"шипучий": {}, "шипучие": {}, "шипучих": {}, "детский": {}, "детские": {}, "жидкий": {},
		"липосомальный": {}, "аскорбиновая": {}, "права": {}, "автошкола": {}, "энергопотребления": {},
		"энергоэффективности": {}, "энергосбережения": {}, "кабель": {}, "провод": {}, "разъем": {}, "адаптер": {},
	}
)

func normalizeDottedUnit(s string) string {
	c := strings.TrimRight(reSpace.ReplaceAllString(s, ""), ".")
	switch c {
	case "л.с":
		return "л.с."
	case "кв.м":
		return "кв.м"
	case "куб.м":
		return "куб.м"
	case "m.2", "м.2":
		return "m.2"
	default:
		return c
	}
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isAllAlpha(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !isCyrLetter(r) && !isLatLetter(r) {
			return false
		}
	}
	return true
}

func splitNumUnit(tok string) (num, unit string, ok bool) {
	// Match leading digits (optionally with decimal dot) followed by known unit letters.
	i := 0
	for i < len(tok) && ((tok[i] >= '0' && tok[i] <= '9') || tok[i] == '.') {
		i++
	}
	if i == 0 || i == len(tok) {
		return "", "", false
	}
	numPart := tok[:i]
	unitPart := tok[i:]
	if strings.HasPrefix(numPart, ".") || strings.HasSuffix(numPart, ".") {
		return "", "", false
	}
	if _, known := attachedUnits[unitPart]; known {
		return numPart, unitPart, true
	}
	return "", "", false
}

// isAlphaPrefixForCode reports whether s is a short alphanumeric model prefix like "p", "мб", "ecam", "wh", "rx", "rtx".
func isModelCodePrefix(s string) bool {
	if !isAllAlpha(s) {
		return false
	}
	n := utf8.RuneCountInString(s)
	if n == 0 || n > 5 {
		return false
	}
	// Never merge Russian common short words/prepositions with digits ("в 2025", "на 100", "до 50", "от 3", "по 2", "с 10", "за 5", "из 2").
	if _, stop := GeneralKeyStopWords[s]; stop {
		return false
	}
	if s == "без" || s == "не" || s == "за" || s == "при" || s == "над" || s == "про" || s == "раз" || s == "год" || s == "лет" || s == "шт" {
		return false
	}
	// Single Latin/Cyrillic model prefix (p-6000, мб-23) or Latin code prefix (ecam 220, wh-1000x)
	if !hasCyrillic(s) {
		return n >= 1 && n <= 5
	}
	// For Cyrillic: only 1-2 letter technical prefixes like "мб", "т", "к" (not regular words like "цена", "дом")
	return n <= 2
}

func startsWithDigit(s string) bool {
	return len(s) > 0 && s[0] >= '0' && s[0] <= '9'
}

func endsWithASCIIDigit(s string) bool {
	return len(s) > 0 && s[len(s)-1] >= '0' && s[len(s)-1] <= '9'
}

// splitNInOne splits compact Cyrillic "Nв1" markers (2в1..24в1) into numeric prefix N so
// "3в1" matches "3 в 1" when SplitNumberUnit is enabled without affecting codes like "100в1".
func splitNInOne(tok string) (num string, ok bool) {
	const tail = "в1"
	if !strings.HasSuffix(tok, tail) {
		return "", false
	}
	numPart := tok[:len(tok)-len(tail)]
	if len(numPart) == 0 || len(numPart) > 2 || numPart[0] == '0' || !isAllDigits(numPart) {
		return "", false
	}
	val := int(numPart[0] - '0')
	if len(numPart) == 2 {
		val = val*10 + int(numPart[1]-'0')
	}
	if val < 2 || val > 24 {
		return "", false
	}
	return numPart, true
}

func isModelCodeSuffix(s string) bool {
	_, ok := modelCodeSuffixes[s]
	return ok
}

// isLatAlphaDigitCode reports whether s consists of 1..5 lowercase ASCII letters followed by >= 2 ASCII digits
// (e.g. "rx7600", "rtx4060", "s24").
func isLatAlphaDigitCode(s string) bool {
	i := 0
	for i < len(s) && s[i] >= 'a' && s[i] <= 'z' {
		i++
	}
	if i == 0 || i > 5 || len(s)-i < 2 {
		return false
	}
	for ; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isCompactSuffixBase(it rawTechItem) bool {
	if it.isDecimal {
		return false
	}
	switch it.kind {
	case "tech_num":
		return len(it.norm) >= 2 && isAllDigits(it.norm)
	case "tech":
		return it.isCompactCode && endsWithASCIIDigit(it.norm)
	case "word":
		return isLatAlphaDigitCode(it.norm)
	default:
		return false
	}
}

// isUnitToken reports whether s is a measurement unit that may follow a number ("л", "литров", "кг", "мм", "вт", "шт", "дюйм", "в").
func init() {
	for _, spec := range fullUnitSpecs {
		for _, end := range spec.endings {
			form := spec.stem + end
			fullUnitWords[form] = struct{}{}
			if spec.canon != "" {
				canonKeyUnitAfterNum[form] = spec.canon
			}
			if spec.electrical {
				electricalFollowUnits[form] = struct{}{}
			}
		}
	}
}

func isUnitToken(s string) bool {
	if _, ok := attachedUnits[s]; ok {
		return true
	}
	if _, ok := unambiguousShortUnits[s]; ok {
		return true
	}
	if _, ok := ambiguousShortUnits[s]; ok {
		return true
	}
	if _, ok := fullUnitWords[s]; ok {
		return true
	}
	switch s {
	case "шт", "л.с.", "кв.м", "куб.м", "об/мин", "км/ч":
		return true
	}
	return false
}

func unitBoundToPrev(it rawTechItem) bool {
	return !it.afterClauseSep && (it.prevGapOnlySpace || it.prevAdjacent)
}

type rawTechItem struct {
	norm             string
	orig             string
	kind             string // "tech", "tech_num", "word"
	isDecimal        bool
	isCompactCode    bool
	forceNonUnit     bool
	afterClauseSep   bool
	prevGapOnlySpace bool
	prevAdjacent     bool
	fromSplitHyphen  bool
}

// TokenizeTechnical splits text into tokens preserving technical e-commerce tokens:
// decimals ("2,6" -> "2.6"), dimensions ("100×100" -> "100x100"), slash markers ("б/у", "8/256"),
// dotted/slashed units ("л.с.", "m.2", "об/мин"), plus tokens ("18+", "c++", "pro+"),
// attached number+unit ("5мм" -> "5", "мм"), and contextual unit "В"/"А" after numbers
// ("12 В" / "3,3 В" preserved as unit, while "3 в 1" and "42 в москве" treat "в" as preposition).
func TokenizeTechnical(text string, opts TokenizerOptions) []TechToken {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	src := normalizeUnicodeDashes(text)
	if opts.NormalizeHomoglyphs {
		src = NormalizeHomoglyphs(src)
	}

	// Detect ALL-CAPS input so uppercase "В" is only treated as case-hint in mixed-case strings.
	var totalLetters, upperLetters int
	for _, r := range src {
		if unicode.IsLetter(r) {
			totalLetters++
			if unicode.IsUpper(r) {
				upperLetters++
			}
		}
	}
	isAllCaps := totalLetters > 3 && upperLetters == totalLetters

	var raw []rawTechItem
	n := len(src)
	i := 0
	pendingClauseSep := false
	gapLen := 0
	gapOnlySpace := false
	hasPrevTok := false
	for i < n {
		r, sz := utf8.DecodeRuneInString(src[i:])
		if !isWordRune(r) {
			if r == ',' || r == ';' {
				pendingClauseSep = true
			}
			isHSpace := r == ' ' || r == '\t' || r == '\u00a0'
			if gapLen == 0 {
				gapOnlySpace = isHSpace
			} else if !isHSpace {
				gapOnlySpace = false
			}
			gapLen += sz
			i += sz
			continue
		}
		clauseSep := pendingClauseSep
		prevSpace := hasPrevTok && gapLen > 0 && gapOnlySpace
		prevAdj := hasPrevTok && gapLen == 0
		pendingClauseSep = false
		gapLen = 0
		gapOnlySpace = false
		hasPrevTok = true
		rest := src[i:]

		// 1. Slash abbreviations: б/у, в/ч, ж/д, х/б, б/н
		if loc := reSlashAbbr.FindStringIndex(rest); loc != nil {
			end := loc[1]
			// Trim trailing non-word boundary char captured by pattern
			sub := rest[:end]
			for len(sub) > 0 {
				lr, lsz := utf8.DecodeLastRuneInString(sub)
				if !isWordRune(lr) && lr != '/' {
					sub = sub[:len(sub)-lsz]
				} else {
					break
				}
			}
			low := normYo(strings.ToLower(sub))
			norm := strings.ReplaceAll(reSpace.ReplaceAllString(low, ""), " ", "")
			raw = append(raw, rawTechItem{norm: norm, orig: sub, kind: "tech", afterClauseSep: clauseSep})
			i += len(sub)
			continue
		}

		// 1b. Dotted used-condition abbreviation: "б.у.", "б.у", "б. у." -> canonical "б/у"
		if loc := reDottedBU.FindStringIndex(rest); loc != nil {
			sub := rest[:loc[1]]
			for len(sub) > 0 {
				lr, lsz := utf8.DecodeLastRuneInString(sub)
				if !isWordRune(lr) && lr != '.' {
					sub = sub[:len(sub)-lsz]
				} else {
					break
				}
			}
			raw = append(raw, rawTechItem{norm: "б/у", orig: sub, kind: "tech", afterClauseSep: clauseSep})
			i += len(sub)
			continue
		}

		// 1c. Short Latin ampersand brands/abbreviations: h&m, H&amp;M, m&m, d&g, c&a, at&t, b&w, r&b
		// (skip URL query pairs like "foo=a&b=2", chains like "a&b&c" / "h&amp;m&amp;s", and stray HTML entities like "x&lt;y").
		if (i == 0 || (src[i-1] != '=' && src[i-1] != '&')) &&
			!(i >= 5 && strings.EqualFold(src[i-5:i], "&amp;")) &&
			isLatLetter(r) {
			if loc := reAmpEntityBrand.FindStringIndex(rest); loc != nil {
				sub := rest[:loc[1]]
				for len(sub) > 0 {
					lr, lsz := utf8.DecodeLastRuneInString(sub)
					if !isLatLetter(lr) {
						sub = sub[:len(sub)-lsz]
					} else {
						break
					}
				}
				norm := strings.Replace(strings.ToLower(sub), "&amp;", "&", 1)
				raw = append(raw, rawTechItem{norm: norm, orig: sub, kind: "tech", afterClauseSep: clauseSep})
				i += len(sub)
				continue
			}
			if loc := reAmpBrand.FindStringIndex(rest); loc != nil {
				sub := rest[:loc[1]]
				for len(sub) > 0 {
					lr, lsz := utf8.DecodeLastRuneInString(sub)
					if !isLatLetter(lr) {
						sub = sub[:len(sub)-lsz]
					} else {
						break
					}
				}
				ampIdx := strings.IndexByte(sub, '&')
				isEntity := ampIdx >= 0 && len(sub)-ampIdx-1 >= 2 && len(rest) > len(sub) && rest[len(sub)] == ';'
				if !isEntity {
					raw = append(raw, rawTechItem{norm: strings.ToLower(sub), orig: sub, kind: "tech", afterClauseSep: clauseSep})
					i += len(sub)
					continue
				}
			}
		}

		// 2. Dotted units: л.с., кв.м, куб.м, m.2
		if loc := reDottedUni.FindStringIndex(rest); loc != nil {
			sub := rest[:loc[1]]
			for len(sub) > 0 {
				lr, lsz := utf8.DecodeLastRuneInString(sub)
				if !isWordRune(lr) && lr != '.' {
					sub = sub[:len(sub)-lsz]
				} else {
					break
				}
			}
			norm := normalizeDottedUnit(normYo(strings.ToLower(sub)))
			raw = append(raw, rawTechItem{norm: norm, orig: sub, kind: "tech", afterClauseSep: clauseSep, prevGapOnlySpace: prevSpace})
			i += len(sub)
			continue
		}

		// 3. Slashed units: об/мин, км/ч, м/с, мг/мл, кг/см2, л/мин, вт/ч, квт/ч
		if loc := reSlashUni.FindStringIndex(rest); loc != nil {
			sub := rest[:loc[1]]
			for len(sub) > 0 {
				lr, lsz := utf8.DecodeLastRuneInString(sub)
				if !isWordRune(lr) && lr != '/' {
					sub = sub[:len(sub)-lsz]
				} else {
					break
				}
			}
			norm := normYo(strings.ToLower(sub))
			raw = append(raw, rawTechItem{norm: norm, orig: sub, kind: "tech", afterClauseSep: clauseSep, prevGapOnlySpace: prevSpace})
			i += len(sub)
			continue
		}

		// Numeric-prefixed technical tokens
		if r >= '0' && r <= '9' {
			// 4. Dimensions: 100×100, 100 x 100, 500×500×500
			if loc := reDim.FindStringIndex(rest); loc != nil {
				sub := rest[:loc[1]]
				// Ensure we don't cut into a trailing letter of a word unless it's a known unit or boundary
				nextOK := len(sub) == len(rest)
				if !nextOK {
					nr, _ := utf8.DecodeRuneInString(rest[len(sub):])
					if !isWordRune(nr) {
						nextOK = true
					} else if opts.SplitNumberUnit {
						// Check if attached suffix is a unit (e.g. 100x100см)
						rem := rest[len(sub):]
						j := 0
						for j < len(rem) {
							rr, rsz := utf8.DecodeRuneInString(rem[j:])
							if !isWordRune(rr) {
								break
							}
							j += rsz
						}
						if _, ok := attachedUnits[normYo(strings.ToLower(rem[:j]))]; ok {
							nextOK = true
						}
					}
				}
				if nextOK {
					low := strings.ReplaceAll(strings.ToLower(sub), ",", ".")
					norm := strings.NewReplacer(" ", "", "х", "x", "×", "x", "*", "x").Replace(low)
					raw = append(raw, rawTechItem{norm: norm, orig: sub, kind: "tech_num", isDecimal: true, afterClauseSep: clauseSep, prevGapOnlySpace: prevSpace})
					i += len(sub)
					continue
				}
			}

			// 5. Numeric slash: 8/256, 12/512, 205/55, and attached unit 8/256гб -> "8/256", "гб"
			if loc := reNumSlash.FindStringIndex(rest); loc != nil {
				sub := rest[:loc[1]]
				nextOK := len(sub) == len(rest)
				if !nextOK {
					nr := firstRune(rest[len(sub):])
					if !isWordRune(nr) {
						nextOK = true
					} else if opts.SplitNumberUnit {
						rem := rest[len(sub):]
						j := 0
						for j < len(rem) {
							rr, rsz := utf8.DecodeRuneInString(rem[j:])
							if !isWordRune(rr) {
								break
							}
							j += rsz
						}
						if _, ok := attachedUnits[normYo(strings.ToLower(rem[:j]))]; ok {
							nextOK = true
						}
					}
				}
				if nextOK {
					norm := strings.ReplaceAll(sub, ",", ".")
					raw = append(raw, rawTechItem{norm: norm, orig: sub, kind: "tech_num", isDecimal: true, afterClauseSep: clauseSep, prevGapOnlySpace: prevSpace})
					i += len(sub)
					continue
				}
			}

			// 6. Numeric range: 10–20, 10-20
			if loc := reNumRange.FindStringIndex(rest); loc != nil {
				sub := rest[:loc[1]]
				nextOK := len(sub) == len(rest)
				if !nextOK {
					nr := firstRune(rest[len(sub):])
					if !isWordRune(nr) {
						nextOK = true
					} else if opts.SplitNumberUnit {
						rem := rest[len(sub):]
						j := 0
						for j < len(rem) {
							rr, rsz := utf8.DecodeRuneInString(rem[j:])
							if !isWordRune(rr) {
								break
							}
							j += rsz
						}
						if _, ok := attachedUnits[normYo(strings.ToLower(rem[:j]))]; ok {
							nextOK = true
						}
					}
				}
				if nextOK {
					low := strings.ReplaceAll(sub, ",", ".")
					norm := strings.NewReplacer(" ", "", "–", "-", "—", "-").Replace(low)
					raw = append(raw, rawTechItem{norm: norm, orig: sub, kind: "tech_num", isDecimal: true, afterClauseSep: clauseSep, prevGapOnlySpace: prevSpace})
					i += len(sub)
					continue
				}
			}

			// 7. Decimal: 2,6 -> 2.6, 0.5 -> 0.5, 3,3 -> 3.3
			if loc := reDecimal.FindStringIndex(rest); loc != nil {
				sub := rest[:loc[1]]
				nextOK := len(sub) == len(rest)
				if !nextOK {
					nr := firstRune(rest[len(sub):])
					if !isWordRune(nr) && nr != '.' && nr != ',' {
						nextOK = true
					} else if opts.SplitNumberUnit {
						rem := rest[len(sub):]
						j := 0
						for j < len(rem) {
							rr, rsz := utf8.DecodeRuneInString(rem[j:])
							if !isWordRune(rr) {
								break
							}
							j += rsz
						}
						if _, ok := attachedUnits[normYo(strings.ToLower(rem[:j]))]; ok {
							nextOK = true
						}
					}
				}
				if nextOK {
					norm := strings.ReplaceAll(sub, ",", ".")
					raw = append(raw, rawTechItem{norm: norm, orig: sub, kind: "tech_num", isDecimal: true, afterClauseSep: clauseSep, prevGapOnlySpace: prevSpace})
					i += len(sub)
					continue
				}
			}
		}

		// 8. Plus-suffixed tokens: 18+, c++, pro+, s24+
		if loc := rePlusTok.FindStringIndex(rest); loc != nil {
			sub := rest[:loc[1]]
			if len(sub) == len(rest) || (!isWordRune(firstRune(rest[len(sub):])) && rest[len(sub)] != '+') {
				raw = append(raw, rawTechItem{norm: normYo(strings.ToLower(sub)), orig: sub, kind: "tech", afterClauseSep: clauseSep, prevGapOnlySpace: prevSpace})
				i += len(sub)
				continue
			}
		}

		// 9. Standard word / hyphenated token
		j := 0
		prevHyphen := false
		for j < len(rest) {
			rr, rsz := utf8.DecodeRuneInString(rest[j:])
			if isWordRune(rr) {
				j += rsz
				prevHyphen = false
			} else if rr == '-' && j > 0 && !prevHyphen {
				// Peek next rune: only include internal hyphen when followed by a word rune
				if j+rsz < len(rest) && isWordRune(firstRune(rest[j+rsz:])) {
					j += rsz
					prevHyphen = true
				} else {
					break
				}
			} else {
				break
			}
		}
		sub := strings.TrimRight(rest[:j], "-")
		if sub == "" {
			i += sz
			continue
		}
		low := normYo(strings.ToLower(sub))
		i += len(sub)

		// Optional SplitNumberUnit ("5мм" -> "5", "мм"; "12в" -> "12", "в"; "3в1" -> "3", "в", "1")
		if opts.SplitNumberUnit && !strings.ContainsRune(low, '-') {
			if numPart, unitPart, ok := splitNumUnit(low); ok {
				raw = append(raw, rawTechItem{norm: numPart, orig: sub[:len(numPart)], kind: "tech_num", isDecimal: strings.ContainsRune(numPart, '.'), afterClauseSep: clauseSep, prevGapOnlySpace: prevSpace, prevAdjacent: prevAdj})
				raw = append(raw, rawTechItem{norm: unitPart, orig: sub[len(numPart):], kind: "tech", prevAdjacent: true})
				continue
			}
			if numPart, ok := splitNInOne(low); ok {
				_, vsz := utf8.DecodeRuneInString(sub[len(numPart):])
				raw = append(raw, rawTechItem{norm: numPart, orig: sub[:len(numPart)], kind: "tech_num", afterClauseSep: clauseSep, prevGapOnlySpace: prevSpace, prevAdjacent: prevAdj})
				raw = append(raw, rawTechItem{norm: "в", orig: sub[len(numPart) : len(numPart)+vsz], kind: "word", forceNonUnit: true, prevAdjacent: true})
				raw = append(raw, rawTechItem{norm: "1", orig: sub[len(numPart)+vsz:], kind: "tech_num", prevAdjacent: true})
				continue
			}
		}

		// Optional CompactCodes for hyphenated model codes ("p-6000" -> "p6000", "мб-23" -> "мб23", "7600-xt" -> "7600xt", "rx-7600-xt" -> "rx7600xt")
		if opts.CompactCodes && strings.ContainsRune(low, '-') {
			parts := strings.Split(low, "-")
			if (len(parts) == 2 && (isModelCodePrefix(parts[0]) && startsWithDigit(parts[1]) ||
				((len(parts[0]) >= 2 && isAllDigits(parts[0])) || isLatAlphaDigitCode(parts[0])) && isModelCodeSuffix(parts[1]))) ||
				(len(parts) == 3 && isModelCodePrefix(parts[0]) && len(parts[1]) >= 2 && isAllDigits(parts[1]) && isModelCodeSuffix(parts[2])) {
				raw = append(raw, rawTechItem{norm: strings.Join(parts, ""), orig: sub, kind: "tech", isCompactCode: true, afterClauseSep: clauseSep, prevGapOnlySpace: prevSpace})
				continue
			}
		}

		// Optional SplitHyphens for alphabetic hyphenated words ("онлайн-курсы" -> "онлайн", "курсы")
		if opts.SplitHyphens && strings.ContainsRune(low, '-') {
			parts := strings.Split(low, "-")
			origParts := strings.Split(sub, "-")
			allAlpha := true
			for _, p := range parts {
				if !isAllAlpha(p) {
					allAlpha = false
					break
				}
			}
			if allAlpha {
				firstPart := true
				for idx, p := range parts {
					if p == "" {
						continue
					}
					op := p
					if idx < len(origParts) {
						op = origParts[idx]
					}
					raw = append(raw, rawTechItem{
						norm:             p,
						orig:             op,
						kind:             "word",
						afterClauseSep:   firstPart && clauseSep,
						prevGapOnlySpace: firstPart && prevSpace,
						fromSplitHyphen:  !firstPart,
					})
					firstPart = false
				}
				continue
			}
		}

		if isAllDigits(low) {
			raw = append(raw, rawTechItem{norm: low, orig: sub, kind: "tech_num", afterClauseSep: clauseSep, prevGapOnlySpace: prevSpace})
		} else {
			raw = append(raw, rawTechItem{norm: low, orig: sub, kind: "word", afterClauseSep: clauseSep, prevGapOnlySpace: prevSpace, prevAdjacent: prevAdj})
		}
	}

	// Normalize space-separated "б у" -> canonical "б/у" (guarded against conditional particle "б" = "бы"
	// like "если б у меня", letter indices like "класс б у школы", and addresses like "дом 5 б у метро").
	if len(raw) >= 2 {
		hasSpaceBU := false
		for k := 0; k+1 < len(raw); k++ {
			if raw[k].kind == "word" && raw[k].norm == "б" && raw[k+1].kind == "word" && raw[k+1].norm == "у" && !raw[k+1].afterClauseSep && raw[k+1].prevGapOnlySpace {
				hasSpaceBU = true
				break
			}
		}
		if hasSpaceBU {
			mergedBU := make([]rawTechItem, 0, len(raw))
			for k := 0; k < len(raw); k++ {
				if raw[k].kind == "word" && raw[k].norm == "б" && k+1 < len(raw) &&
					raw[k+1].kind == "word" && raw[k+1].norm == "у" && !raw[k+1].afterClauseSep && raw[k+1].prevGapOnlySpace {
					blocked := false
					if !isAllCaps && k > 0 && raw[k].orig != strings.ToLower(raw[k].orig) && raw[k+1].orig == strings.ToLower(raw[k+1].orig) {
						blocked = true
					}
					if !blocked && k > 0 && !raw[k].afterClauseSep {
						if _, g := buPrevGuardWords[raw[k-1].norm]; g {
							blocked = true
						} else if k >= 2 && raw[k-1].kind == "tech_num" && !raw[k-1].afterClauseSep {
							if _, a := buAddrAnchors[raw[k-2].norm]; a {
								blocked = true
							}
						}
					}
					if !blocked && k+2 < len(raw) && !raw[k+2].afterClauseSep {
						if _, g := buNextPronounGuard[raw[k+2].norm]; g {
							blocked = true
						} else if k > 0 && !raw[k].afterClauseSep && raw[k-1].kind == "word" && looksLikePastVerbBeforeBU(raw[k-1].norm) {
							blocked = true
						}
					}
					if !blocked {
						mergedBU = append(mergedBU, rawTechItem{
							norm:           "б/у",
							orig:           raw[k].orig + " " + raw[k+1].orig,
							kind:           "tech",
							afterClauseSep: raw[k].afterClauseSep,
						})
						k++
						continue
					}
				}
				mergedBU = append(mergedBU, raw[k])
			}
			raw = mergedBU
		}
	}

	// Second pass: optional CompactCodes for space-separated model codes ("p 6000" -> "p6000", "мб 23" -> "мб23", "ecam 220" -> "ecam220").
	// Never merge when the number is followed by a unit ("qrevo 5 л" keeps "5 л" as a volume, not a model code "qrevo5"),
	// EXCEPT when a single-letter unit token after a short (1..3 rune) series prefix itself immediately starts the next
	// model-code segment (e.g. "реле ел 12 м 15" -> "ел12 м15", "реле ел 12 м 15 400в" -> "ел12 м15 400 в"), whereas:
	//   - "кабель пв 12 м 220 в" keeps "12 м" and "220 в" (unit after second number);
	//   - "qrevo 5 л 2 фильтра" keeps "5 л" and "2 фильтра" (counted noun after second number);
	//   - "кабель пв 12 м 2 жилы" keeps "12 м" and "2 жилы" (counted noun after second number).
	// Also, once a unit token remains attached to an unmerged preceding tech_num ("5 л", "12 м"),
	// it MUST NOT merge rightward with a following number ("л 2" -> "л2", "м 2" -> "м2").
	var startsNextModelCode func(pos int) bool
	startsNextModelCode = func(pos int) bool {
		if pos+1 >= len(raw) {
			return false
		}
		if raw[pos].afterClauseSep || raw[pos+1].afterClauseSep || !raw[pos].prevGapOnlySpace || !raw[pos+1].prevGapOnlySpace {
			return false
		}
		if raw[pos].kind != "word" || utf8.RuneCountInString(raw[pos].norm) != 1 || !isModelCodePrefix(raw[pos].norm) {
			return false
		}
		if raw[pos+1].isDecimal || !(raw[pos+1].kind == "tech_num" || (raw[pos+1].kind == "word" && startsWithDigit(raw[pos+1].norm))) {
			return false
		}
		if pos+2 < len(raw) {
			nxt := raw[pos+2]
			if unitBoundToPrev(nxt) && isUnitToken(nxt.norm) {
				return false
			}
			// If the second number is immediately followed by a regular word ("2 фильтра", "2 жилы",
			// "2 белых жилы"), treat it as a counted noun phrase rather than a series modifier,
			// unless that word itself opens another chained model-code segment ("ел 12 м 15 к 3").
			if !nxt.afterClauseSep && nxt.prevGapOnlySpace && nxt.kind == "word" && !startsWithDigit(nxt.norm) && !startsNextModelCode(pos+2) {
				return false
			}
		}
		return true
	}
	if opts.CompactCodes && len(raw) >= 2 {
		merged := make([]rawTechItem, 0, len(raw))
		for k := 0; k < len(raw); k++ {
			// A unit token already serving an unmerged numeric quantity on the left ("5 л", "12 м")
			// cannot be hijacked as a model-code prefix for a following number ("2 фильтра", "2 жилы").
			attachedUnit := len(merged) > 0 && merged[len(merged)-1].kind == "tech_num" &&
				unitBoundToPrev(raw[k]) && isUnitToken(raw[k].norm)
			if !attachedUnit && k+1 < len(raw) && !raw[k+1].afterClauseSep && raw[k+1].prevGapOnlySpace && raw[k].kind == "word" && isModelCodePrefix(raw[k].norm) &&
				(raw[k+1].kind == "tech_num" ||
					(raw[k+1].kind == "word" && startsWithDigit(raw[k+1].norm)) ||
					(raw[k+1].kind == "tech" && raw[k+1].isCompactCode && startsWithDigit(raw[k+1].norm))) &&
				!raw[k+1].isDecimal &&
				!(k+2 < len(raw) && unitBoundToPrev(raw[k+2]) && isUnitToken(raw[k+2].norm) &&
					!(utf8.RuneCountInString(raw[k].norm) <= 3 && startsNextModelCode(k+2))) {
				merged = append(merged, rawTechItem{
					norm:             raw[k].norm + raw[k+1].norm,
					orig:             raw[k].orig + " " + raw[k+1].orig,
					kind:             "tech",
					isCompactCode:    true,
					afterClauseSep:   raw[k].afterClauseSep,
					prevGapOnlySpace: raw[k].prevGapOnlySpace,
				})
				k++
				continue
			}
			merged = append(merged, raw[k])
		}
		// Attach trailing unambiguous hardware revision suffixes ("7600 xt" -> "7600xt", "rtx 4060 ti" -> "rtx4060ti").
		// Suffixes that already opened a following code ("7600 xt 500" -> "7600", "xt500") have kind "tech" and stay separate.
		if len(merged) >= 2 {
			withSuffix := make([]rawTechItem, 0, len(merged))
			for _, it := range merged {
				if len(withSuffix) > 0 && it.kind == "word" && !it.afterClauseSep && it.prevGapOnlySpace &&
					isModelCodeSuffix(it.norm) && isCompactSuffixBase(withSuffix[len(withSuffix)-1]) {
					prev := &withSuffix[len(withSuffix)-1]
					prev.norm += it.norm
					prev.orig += " " + it.orig
					prev.kind = "tech"
					prev.isCompactCode = true
					continue
				}
				withSuffix = append(withSuffix, it)
			}
			merged = withSuffix
		}
		raw = merged
	}

	// Precompute contextual unit flags for ambiguous short units ("в"/"а"/"об") in a single
	// right-to-left O(n) pass so lookahead uses the exact same classification decision as the
	// token itself (preventing both "12 а 2 в школе" mismatches and quadratic rescans).
	ambUnit := make([]bool, len(raw))
	isConfirmedElec := func(pos int) bool {
		if pos <= 0 || pos >= len(raw) || raw[pos-1].kind != "tech_num" {
			return false
		}
		tok := raw[pos]
		if tok.afterClauseSep {
			return false
		}
		if _, ok := electricalFollowUnits[tok.norm]; !ok {
			return false
		}
		if tok.kind == "tech" {
			return true
		}
		if _, isAmb := ambiguousShortUnits[tok.norm]; isAmb {
			return ambUnit[pos]
		}
		return true
	}
	for idx := len(raw) - 1; idx >= 0; idx-- {
		it := raw[idx]
		if it.kind != "word" || it.forceNonUnit || idx == 0 || raw[idx-1].kind != "tech_num" {
			continue
		}
		if _, isAmb := ambiguousShortUnits[it.norm]; !isAmb {
			continue
		}
		prev := &raw[idx-1]
		var nxt *rawTechItem
		if idx+1 < len(raw) {
			nxt = &raw[idx+1]
		}
		nxtHasElecUnit := isConfirmedElec(idx + 2)
		isOrigUpper := !isAllCaps && it.orig != strings.ToLower(it.orig)
		isCommaConjunction := it.afterClauseSep && !isOrigUpper && (it.norm == "а" || it.norm == "в")
		isPrepositionPattern := isCommaConjunction || ((it.norm == "в" || (it.norm == "а" && !isOrigUpper)) &&
			nxt != nil && nxt.kind == "tech_num" && len(nxt.norm) <= 2 && !nxtHasElecUnit)
		ambUnit[idx] = !isPrepositionPattern && (isOrigUpper ||
			prev.isDecimal ||
			nxt == nil ||
			nxt.kind == "tech" ||
			nxt.kind == "tech_num" ||
			func() bool { _, ok := unitFollowOK[nxt.norm]; return ok }())
	}

	// Third pass: contextual unit classification ("12 В" / "3,3 В" vs "3 в 1" vs "42 в москве")
	out := make([]TechToken, 0, len(raw))
	for idx, it := range raw {
		if it.kind == "tech" || it.kind == "tech_num" {
			out = append(out, TechToken{Text: it.norm, Orig: it.orig, IsTech: true, IsNum: it.kind == "tech_num", afterClauseSep: it.afterClauseSep, prevGapOnlySpace: it.prevGapOnlySpace, prevAdjacent: it.prevAdjacent})
			continue
		}

		var prev, nxt *rawTechItem
		if idx > 0 {
			prev = &raw[idx-1]
		}
		if idx+1 < len(raw) {
			nxt = &raw[idx+1]
		}

		// Range boundary preposition before number ("до 50 см" != "от 50 см" != "50 см")
		if _, isBound := boundPrepositions[it.norm]; isBound && nxt != nil && nxt.kind == "tech_num" && !nxt.afterClauseSep {
			out = append(out, TechToken{Text: it.norm, Orig: it.orig, IsTech: true, afterClauseSep: it.afterClauseSep, prevGapOnlySpace: it.prevGapOnlySpace})
			continue
		}

		// Unambiguous units after number ("5 л", "100 г", "2 м", "48 вт", "7 ач")
		if _, isU := unambiguousShortUnits[it.norm]; isU && !it.afterClauseSep && prev != nil && prev.kind == "tech_num" {
			out = append(out, TechToken{Text: it.norm, Orig: it.orig, IsTech: true, afterClauseSep: it.afterClauseSep, prevGapOnlySpace: it.prevGapOnlySpace})
			continue
		}

		// Ambiguous short units "в"/"а"/"об" after number (classified above in O(n) right-to-left pass).
		if _, isAmb := ambiguousShortUnits[it.norm]; isAmb && prev != nil && prev.kind == "tech_num" {
			out = append(out, TechToken{Text: it.norm, Orig: it.orig, IsTech: ambUnit[idx], afterClauseSep: it.afterClauseSep, prevGapOnlySpace: it.prevGapOnlySpace})
			continue
		}

		// Single-letter class/vitamin/connector designation not at position 0:
		// 1) Mixed-case uppercase letter ("Витамин С", "Класс А")
		// 2) Lowercase letter immediately after a known anchor ("витамин а", "витамин с", "витамин с 1000",
		//    "класс а", "категория в", "usb c", "type c") while protecting prepositional phrases like
		//    "витамины с цинком", "витамины в капсулах", "класс в школе".
		if utf8.RuneCountInString(it.norm) == 1 && isAllAlpha(it.norm) && idx > 0 {
			isMixedUpper := !isAllCaps && it.orig != strings.ToLower(it.orig)
			_, isCyrAnchor := cyrDesignatorAnchors[prev.norm]
			_, isLatAnchor := latDesignatorAnchors[prev.norm]
			specOK := isMixedUpper
			if !specOK && (isCyrAnchor || isLatAnchor) {
				if it.norm == "с" || it.norm == "в" {
					// Ambiguous Cyrillic prepositions "с"/"в" require boundary, number/tech token,
					// or non-governed specifier follower (not "витамины с цинком" / "класс в школе").
					if nxt == nil || nxt.kind == "tech_num" || nxt.kind == "tech" {
						specOK = true
					} else if _, ok := afterSpecWordOK[nxt.norm]; ok {
						// Guard "витамины в капсулах" / "витамины в таблетках": "в" + locative plural is a preposition!
						if !(it.norm == "в" && (nxt.norm == "капсулах" || nxt.norm == "таблетках" || nxt.norm == "ампулах")) {
							specOK = true
						}
					}
				} else {
					specOK = true
				}
			}
			if specOK {
				tokText := it.norm
				// Unify Latin lookalike single-letter specifiers after Cyrillic anchors ("витамин C" == "витамин с",
				// "витамин A" == "витамин а", "класс A" == "класс а") while keeping Latin anchors ("usb c") Latin.
				if opts.NormalizeHomoglyphs && isCyrAnchor {
					if r0, _ := utf8.DecodeRuneInString(tokText); isLatLetter(r0) {
						if rep, ok := latToCyrHomoglyph[r0]; ok {
							tokText = string(rep)
						}
					}
				}
				out = append(out, TechToken{Text: tokText, Orig: it.orig, IsTech: true, afterClauseSep: it.afterClauseSep, prevGapOnlySpace: it.prevGapOnlySpace})
				continue
			}
		}

		out = append(out, TechToken{Text: it.norm, Orig: it.orig, IsTech: false, afterClauseSep: it.afterClauseSep, prevGapOnlySpace: it.prevGapOnlySpace, prevAdjacent: it.prevAdjacent, fromSplitHyphen: it.fromSplitHyphen})
	}
	return out
}

func looksLikePastVerbBeforeBU(w string) bool {
	if _, isNoun := buPastVerbNounExceptions[w]; isNoun {
		return false
	}
	n := utf8.RuneCountInString(w)
	if n < 4 {
		return false
	}
	for _, suf := range []string{"лся", "лась", "лось", "лись"} {
		if strings.HasSuffix(w, suf) {
			return true
		}
	}
	if n >= 5 {
		if looksLikePastFemVerb(w) {
			return true
		}
		for _, suf := range []string{
			"али", "ели", "или", "ыли", "ули", "яли",
			"ало", "ело", "ило", "ыло", "уло", "яло",
			"шли", "зли", "сли", "рли", "гли", "кли", "бли", "пли", "вли", "тли", "мли",
			"ил", "ел", "ул", "ыл", "ял",
			"зал", "сал", "тал", "дал", "жал", "чал", "шал", "щал", "бал", "пал", "мал", "рал", "кал", "гал", "хал",
			"знал", "шел", "мог",
		} {
			if strings.HasSuffix(w, suf) {
				return true
			}
		}
	}
	switch w {
	case "был", "была", "были", "дал", "дала", "дали", "взял", "знал", "ждал", "звал", "брал", "спал", "стал", "смог", "пел", "пил", "лил", "бил", "жил", "мыл", "рыл", "сел", "лег", "съел":
		return true
	}
	return false
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

// LemmatizeWithOptions lemmatizes text using TokenizeTechnical with the given TokenizerOptions,
// preserving atomic technical tokens (decimals like "185.1", dimensions "100x100", "б/у", "m.2", "18+").
func (l *Lemmatizer) LemmatizeWithOptions(text string, opts TokenizerOptions) string {
	toks := TokenizeTechnical(text, opts)
	return l.lemmatizeTechTokens(toks)
}

func normalizeKeyProfile(profile string) string {
	if strings.EqualFold(strings.TrimSpace(profile), "technical") {
		return "technical"
	}
	return "default"
}

func (l *Lemmatizer) resolveTechTokens(text string, opts KeyOptions) ([]TechToken, bool) {
	isTech := normalizeKeyProfile(opts.Profile) == "technical"
	useTech := isTech ||
		opts.Tokenizer.NormalizeHomoglyphs ||
		opts.Tokenizer.SplitHyphens ||
		opts.Tokenizer.SplitNumberUnit ||
		opts.Tokenizer.CompactCodes
	if !useTech {
		return nil, false
	}
	tokOpts := opts.Tokenizer
	if isTech {
		if !opts.Tokenizer.NormalizeHomoglyphs {
			tokOpts.NormalizeHomoglyphs = true
		}
		if !opts.Tokenizer.SplitNumberUnit {
			tokOpts.SplitNumberUnit = true
		}
	}
	return TokenizeTechnical(text, tokOpts), true
}

func (l *Lemmatizer) lemmatizeTechTokens(toks []TechToken) string {
	if len(toks) == 0 {
		return ""
	}
	out := make([]string, 0, len(toks))
	for i, tk := range toks {
		if tk.Text == "" {
			continue
		}
		if tk.IsTech {
			out = append(out, tk.Text)
			continue
		}
		if lm := l.wordInTechTokens(toks, i); lm != "" {
			out = append(out, lm)
		}
	}
	return strings.Join(out, " ")
}

// LemmatizeAllWithOptions returns (lemmatized_text, lemma_key, semantic_key) using opt-in v0.3 key options
// (technical profile, preposition bindings, keep_words, compact_codes...). When Profile == "technical" or any
// tokenizer option is enabled, lemmatized_text preserves atomic technical tokens (e.g. "185.1", "б/у", "100x100")
// consistently with lemma_key and semantic_key. With zero-value options it is equivalent to LemmatizeAllWithStop.
func (l *Lemmatizer) LemmatizeAllWithOptions(text string, opts KeyOptions) (lemText, lemmaKey, semanticKey string) {
	if !keyOptionsActive(opts) {
		stop := opts.StopWords
		if stop == nil {
			stop = DefaultKeyStopWords
		}
		return l.LemmatizeAllWithStop(text, stop)
	}
	stop := opts.StopWords
	if stop == nil {
		stop = DefaultKeyStopWords
	}
	toks, useTech := l.resolveTechTokens(text, opts)
	if !useTech {
		plain, seps, spaces := tokenizeWithSepAndSpace(text)
		toks = make([]TechToken, len(plain))
		for i, t := range plain {
			toks[i] = TechToken{Text: t, Orig: t, afterClauseSep: seps != nil && seps[i], prevGapOnlySpace: spaces == nil || spaces[i]}
		}
	}
	if len(toks) == 0 {
		return "", "", ""
	}
	lemText = l.lemmatizeTechTokens(toks)
	o1 := opts
	o1.Semantic = false
	o2 := opts
	o2.Semantic = true
	return lemText, l.keyFromTokens(toks, o1, stop), l.keyFromTokens(toks, o2, stop)
}

func keyOptionsActive(opts KeyOptions) bool {
	return normalizeKeyProfile(opts.Profile) == "technical" ||
		opts.Tokenizer.NormalizeHomoglyphs ||
		opts.Tokenizer.SplitHyphens ||
		opts.Tokenizer.SplitNumberUnit ||
		opts.Tokenizer.CompactCodes ||
		opts.PreservePrepBindings || opts.BindPurposePrep ||
		len(opts.KeepWords) > 0 || len(opts.ExcludeAdjToNoun) > 0
}

// KeyWithOptions builds a canonical sorted, deduplicated lemma or semantic key using opt-in v0.3 profiles.
// When opts.Profile == "" or "default" and no v0.3 flags are enabled, it delegates directly to
// LemmaKeyWithStop / SemanticKeyWithStop for 100% backward compatibility with v0.2 keys.
func (l *Lemmatizer) KeyWithOptions(text string, opts KeyOptions) string {
	stop := opts.StopWords
	if stop == nil {
		stop = DefaultKeyStopWords
	}

	toks, useTech := l.resolveTechTokens(text, opts)
	hasKeyMods := opts.PreservePrepBindings || opts.BindPurposePrep ||
		len(opts.KeepWords) > 0 || len(opts.ExcludeAdjToNoun) > 0

	if !useTech && !hasKeyMods {
		if opts.Semantic {
			return l.SemanticKeyWithStop(text, stop)
		}
		return l.LemmaKeyWithStop(text, stop)
	}

	if !useTech {
		plain, seps, spaces := tokenizeWithSepAndSpace(text)
		toks = make([]TechToken, len(plain))
		for i, t := range plain {
			toks[i] = TechToken{Text: t, Orig: t, afterClauseSep: seps != nil && seps[i], prevGapOnlySpace: spaces == nil || spaces[i]}
		}
	}
	if len(toks) == 0 {
		return ""
	}
	return l.keyFromTokens(toks, opts, stop)
}

func (l *Lemmatizer) keyFromTokens(toks []TechToken, opts KeyOptions, stop map[string]struct{}) string {
	// Build canonical terms with optional preposition bindings & head/adj guards.
	seen := make(map[string]struct{}, len(toks))
	keys := make([]string, 0, len(toks))
	pendingPrep := ""

	addKey := func(k string) {
		if k == "" {
			return
		}
		if _, dup := seen[k]; !dup {
			seen[k] = struct{}{}
			keys = append(keys, k)
		}
	}

	for i, tk := range toks {
		if tk.afterClauseSep && pendingPrep != "" {
			addKey(pendingPrep)
			pendingPrep = ""
		}
		t := tk.Text
		if t == "" {
			continue
		}

		// Symmetric post-number unit folding (covers attached IsTech "256gb", decimal-attached "16.5gb",
		// and horizontally spaced "256 GB" / "2 литра" / "16 ампер", never crossing "." or "/").
		// Evaluates KeepWords across raw form, lemma, and canonical unit before StopWords.
		if i > 0 && toks[i-1].IsNum && !tk.afterClauseSep && (tk.prevGapOnlySpace || tk.prevAdjacent) {
			if canon, ok := canonKeyUnitAfterNum[t]; ok {
				lmUnit := t
				if !tk.IsTech {
					if wlm := l.wordInTechTokens(toks, i); wlm != "" {
						lmUnit = wlm
					}
				}
				_, keepRawU := opts.KeepWords[t]
				_, keepLmU := opts.KeepWords[lmUnit]
				_, keepCanonU := opts.KeepWords[canon]
				emitUnit := ""
				switch {
				case keepRawU:
					emitUnit = lmUnit
					if tk.IsTech {
						emitUnit = t
					}
				case keepLmU:
					emitUnit = lmUnit
				case keepCanonU:
					emitUnit = canon
				default:
					_, stopRawU := stop[t]
					_, stopLmU := stop[lmUnit]
					_, isAmbUnit := ambiguousShortUnits[canon]
					_, stopCanonU := stop[canon]
					if isAmbUnit {
						// Match tk.IsTech semantics for ambiguous short units ("16 А" is never dropped by
						// the conjunction "а" in Default/General/Ecommerce stop-word sets); callers can still
						// suppress folding via StopWords on the full word/lemma ("ампер").
						stopCanonU = false
					}
					if !stopRawU && !stopLmU && !stopCanonU {
						emitUnit = canon
					}
				}
				if emitUnit != "" {
					if pendingPrep != "" {
						addKey(pendingPrep + "_" + emitUnit)
						pendingPrep = ""
					} else {
						addKey(emitUnit)
					}
				}
				continue
			}
		}

		// Technical atomic tokens (decimals, dims, б/у, 12 В, m.2, c++, 18+) are NEVER dropped by default
		// stop words and never distorted by lemmatization or adj_to_noun.
		// However, when a caller explicitly passes custom opts.StopWords containing a numeric token
		// (e.g. stopwords={"2026"} to strip year markers), respect it unless protected in opts.KeepWords.
		if tk.IsTech {
			if tk.IsNum && opts.StopWords != nil {
				_, keepTech := opts.KeepWords[t]
				if !keepTech {
					if _, dropNum := opts.StopWords[t]; dropNum {
						continue
					}
				}
			}
			if pendingPrep != "" {
				addKey(pendingPrep + "_" + t)
				pendingPrep = ""
			} else {
				addKey(t)
			}
			continue
		}

		// Check if token starts a bound preposition phrase ("без сахара", "для окон", "под золото")
		if opts.PreservePrepBindings {
			if _, isNeg := negationBindPreps[t]; isNeg {
				if pendingPrep != "" {
					addKey(pendingPrep)
				}
				pendingPrep = t
				continue
			}
		}
		if opts.BindPurposePrep && (t == "для" || t == "под") {
			if pendingPrep != "" {
				addKey(pendingPrep)
			}
			pendingPrep = t
			continue
		}

		// KeepWords always win over stop words (custom or default): "класс а" with keep_words={"а"} -> "а класс".
		_, keepRaw := opts.KeepWords[t]
		if !keepRaw {
			if tn := normYo(t); tn != t {
				_, keepRaw = opts.KeepWords[tn]
			}
		}

		// Stop-word check (raw form)
		if !keepRaw {
			if _, skip := stop[t]; skip {
				continue
			}
			if tn := normYo(t); tn != t {
				if _, skip := stop[tn]; skip {
					continue
				}
			}
		}

		lm := l.wordInTechTokens(toks, i)
		if lm == "" {
			continue
		}
		_, keepLm := opts.KeepWords[lm]
		if !keepRaw && !keepLm {
			if _, skip := stop[lm]; skip {
				continue
			}
		}

		// Optional relational adj -> noun folding with KeepWords / ExcludeAdjToNoun guards
		if opts.Semantic {
			skipFold := false
			if _, ex := opts.ExcludeAdjToNoun[lm]; ex {
				skipFold = true
			}
			if !skipFold {
				if noun, ok := l.lookupAdjToNoun(lm); ok {
					// If target noun OR source lemma is protected in KeepWords, do not collapse head/modifier
					if _, keepSrc := opts.KeepWords[lm]; keepSrc {
						skipFold = true
					} else if _, keepDst := opts.KeepWords[noun]; keepDst {
						skipFold = true
					}
					if !skipFold {
						lm = noun
					}
				}
			}
		}

		if pendingPrep != "" {
			addKey(pendingPrep + "_" + lm)
			pendingPrep = ""
		} else {
			addKey(lm)
		}
	}

	if pendingPrep != "" {
		addKey(pendingPrep)
	}

	sort.Strings(keys)
	return strings.Join(keys, " ")
}
