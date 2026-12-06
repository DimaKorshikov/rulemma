//go:build js && wasm

// WebAssembly entry point for rulemma (Node.js 18+, modern browsers, Web Workers).
//
// Supports three build profiles with zero code changes:
//  1. Thin WASM (default, ~1.1 MB gzip): no embedded dictionaries; JS runtime loads
//     only the needed data/*.tsv.gz files and initializes instances via rulemmaCreate / rulemmaLoadTableH.
//  2. Core embedded (`-tags wasm_embed,rulemma_core`, ~2.3 MB gzip): embeds core tables.
//  3. Full embedded (`-tags wasm_embed`, ~3.8 MB gzip): embeds all 8 tables.
//
// Exposes both:
//   - Multi-instance handle API (v0.6.0+): rulemmaCreate, rulemmaFree, rulemmaLoadTableH,
//     rulemmaWithOverridesMapH, rulemmaWithOverridesBytesH, rulemmaCallH
//   - Backward-compatible global singleton API (v0.4+): rulemmaVersion, rulemmaInit,
//     rulemmaLoadTable, rulemmaCall
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"syscall/js"
	"unicode/utf8"

	"github.com/DimaKorshikov/rulemma"
)

func isStrictStringArrayBatchMethod(method string) bool {
	return method == "analyze_batch" || method == "word_candidates_batch" || method == "adj_to_noun_batch"
}

func jsStringHasLoneSurrogate(v js.Value) bool {
	strProto := js.Global().Get("String").Get("prototype")
	if fn := strProto.Get("isWellFormed"); fn.Type() == js.TypeFunction {
		return !fn.Call("call", v).Bool()
	}
	charCodeAt := strProto.Get("charCodeAt")
	n := js.Global().Get("Object").Invoke(v).Length()
	for i := 0; i < n; i++ {
		c := charCodeAt.Call("call", v, i).Int()
		if c >= 0xD800 && c <= 0xDBFF {
			if i+1 < n {
				nxt := charCodeAt.Call("call", v, i+1).Int()
				if nxt >= 0xDC00 && nxt <= 0xDFFF {
					i++
					continue
				}
			}
			return true
		}
		if c >= 0xDC00 && c <= 0xDFFF {
			return true
		}
	}
	return false
}

func parseHex4(s string) (uint16, bool) {
	if len(s) != 4 {
		return 0, false
	}
	var v uint16
	for i := 0; i < 4; i++ {
		c := s[i]
		var d uint16
		switch {
		case c >= '0' && c <= '9':
			d = uint16(c - '0')
		case c >= 'a' && c <= 'f':
			d = uint16(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = uint16(c-'A') + 10
		default:
			return 0, false
		}
		v = (v << 4) | d
	}
	return v, true
}

func hasLoneJSONSurrogate(s string) bool {
	inStr := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !inStr {
			if c == '"' {
				inStr = true
			}
			continue
		}
		if c == '"' {
			inStr = false
			continue
		}
		if c == '\\' {
			if i+1 >= len(s) {
				return false
			}
			if s[i+1] == 'u' && i+6 <= len(s) {
				code, ok := parseHex4(s[i+2 : i+6])
				if ok {
					if code >= 0xD800 && code <= 0xDBFF {
						if i+12 <= len(s) && s[i+6] == '\\' && s[i+7] == 'u' {
							low, ok2 := parseHex4(s[i+8 : i+12])
							if ok2 && low >= 0xDC00 && low <= 0xDFFF {
								i += 11
								continue
							}
						}
						return true
					}
					if code >= 0xDC00 && code <= 0xDFFF {
						return true
					}
					i += 5
					continue
				}
			}
			i++
		}
	}
	return false
}

// decodeStrictStringArrayJSON mirrors C-ABI decodeStringArrayJSONC: requires strictly valid UTF-8,
// rejects lone UTF-16 surrogates, non-JSON whitespace (e.g. '\v'), non-array / null payloads,
// non-string elements, embedded NUL bytes, and trailing tokens.
func decodeStrictStringArrayJSON(payload, fnName string) ([]string, error) {
	if !utf8.ValidString(payload) {
		return nil, fmt.Errorf("%s: invalid UTF-8", fnName)
	}
	if hasLoneJSONSurrogate(payload) {
		return nil, fmt.Errorf("%s: lone UTF-16 surrogate in JSON", fnName)
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(payload)))
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("%s json: %w", fnName, err)
	}
	if d, ok := tok.(json.Delim); !ok || d != '[' {
		return nil, fmt.Errorf("%s: payload must be a JSON array of strings", fnName)
	}
	out := make([]string, 0, 16)
	for dec.More() {
		vTok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("%s json: %w", fnName, err)
		}
		s, ok := vTok.(string)
		if !ok {
			return nil, fmt.Errorf("%s: element %d must be a JSON string", fnName, len(out))
		}
		if !utf8.ValidString(s) || strings.IndexByte(s, 0) >= 0 {
			return nil, fmt.Errorf("%s: element %d contains invalid UTF-8 or NUL byte", fnName, len(out))
		}
		out = append(out, s)
	}
	endTok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("%s json: %w", fnName, err)
	}
	if d, ok := endTok.(json.Delim); !ok || d != ']' {
		return nil, fmt.Errorf("%s: expected closing bracket", fnName)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return nil, fmt.Errorf("%s: unexpected trailing data in JSON", fnName)
	}
	return out, nil
}

var (
	mu         sync.Mutex
	defaultLem *rulemma.Lemmatizer
	handles    = make(map[int]*rulemma.Lemmatizer)
	nextHandle = 1
)

func registerHandle(l *rulemma.Lemmatizer) int {
	mu.Lock()
	defer mu.Unlock()
	h := nextHandle
	nextHandle++
	handles[h] = l
	return h
}

func getHandle(h int) *rulemma.Lemmatizer {
	mu.Lock()
	defer mu.Unlock()
	return handles[h]
}

func freeHandle(h int) bool {
	mu.Lock()
	defer mu.Unlock()
	if _, ok := handles[h]; !ok {
		return false
	}
	delete(handles, h)
	return true
}

func jsonResp(ok bool, data any, errMsg string) string {
	type resp struct {
		OK    bool   `json:"ok"`
		Data  any    `json:"data,omitempty"`
		Error string `json:"error,omitempty"`
	}
	b, err := json.Marshal(resp{OK: ok, Data: data, Error: errMsg})
	if err != nil {
		fallback, _ := json.Marshal(resp{OK: false, Error: "marshal response: " + err.Error()})
		return string(fallback)
	}
	return string(b)
}

func safeJSFunc(fn func(this js.Value, args []js.Value) any) js.Func {
	return js.FuncOf(func(this js.Value, args []js.Value) (ret any) {
		defer func() {
			if r := recover(); r != nil {
				ret = jsonResp(false, nil, fmt.Sprintf("wasm runtime error: %v", r))
			}
		}()
		return fn(this, args)
	})
}

func jsBytes(v js.Value) (out []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			out = nil
			err = fmt.Errorf("invalid binary buffer: %v", r)
		}
	}()
	if v.IsUndefined() || v.IsNull() || v.Type() != js.TypeObject {
		return nil, fmt.Errorf("expected Uint8Array or ArrayBuffer")
	}
	u8Ctor := js.Global().Get("Uint8Array")
	abCtor := js.Global().Get("ArrayBuffer")
	dvCtor := js.Global().Get("DataView")
	if v.InstanceOf(abCtor) {
		if v.Get("detached").Type() == js.TypeBoolean && v.Get("detached").Bool() {
			return nil, fmt.Errorf("detached ArrayBuffer")
		}
		if v.Get("byteLength").Int() == 0 {
			return []byte{}, nil
		}
		v = u8Ctor.New(v)
	} else if !v.InstanceOf(u8Ctor) {
		if abCtor.Call("isView", v).Bool() {
			// DataView.prototype.buffer and ArrayBuffer.prototype.byteLength never throw on detached buffers.
			// Check detached and zero-length backing buffer BEFORE touching v.byteOffset/v.byteLength,
			// because DataView getters throw a JS TypeError on detached buffers (even when .detached is absent).
			bufProp := v.Get("buffer")
			if bufProp.Get("detached").Type() == js.TypeBoolean && bufProp.Get("detached").Bool() {
				return nil, fmt.Errorf("detached ArrayBufferView")
			}
			if bufProp.Get("byteLength").Int() == 0 {
				if dvCtor.Truthy() && v.InstanceOf(dvCtor) {
					return nil, fmt.Errorf("empty or detached DataView")
				}
				return []byte{}, nil
			}
			v = u8Ctor.New(bufProp, v.Get("byteOffset"), v.Get("byteLength"))
		} else {
			return nil, fmt.Errorf("expected Uint8Array, Buffer, or ArrayBuffer")
		}
	} else {
		bufProp := v.Get("buffer")
		if bufProp.Get("detached").Type() == js.TypeBoolean && bufProp.Get("detached").Bool() {
			return nil, fmt.Errorf("detached Uint8Array")
		}
		if bufProp.Get("byteLength").Int() == 0 {
			return []byte{}, nil
		}
	}
	n := v.Get("byteLength").Int()
	if n < 0 {
		return nil, fmt.Errorf("invalid byteLength: %d", n)
	}
	buf := make([]byte, n)
	if n > 0 {
		js.CopyBytesToGo(buf, v)
	}
	return buf, nil
}

type wasmKeyOptionsJSON struct {
	Semantic             bool     `json:"semantic"`
	Profile              string   `json:"profile"`
	StopWords            []string `json:"stopwords"`
	HasStopWords         bool     `json:"has_stopwords"`
	NormalizeHomoglyphs  bool     `json:"normalize_homoglyphs"`
	SplitHyphens         bool     `json:"split_hyphens"`
	SplitNumberUnit      bool     `json:"split_number_unit"`
	CompactCodes         bool     `json:"compact_codes"`
	PreservePrepBindings bool     `json:"preserve_prep_bindings"`
	BindPurposePrep      bool     `json:"bind_purpose_prep"`
	KeepWords            []string `json:"keep_words"`
	ExcludeAdjToNoun     []string `json:"exclude_adj_to_noun"`
}

func (cfg *wasmKeyOptionsJSON) toKeyOptions() (rulemma.KeyOptions, error) {
	if cfg == nil {
		return rulemma.KeyOptions{}, nil
	}
	prof := strings.ToLower(strings.TrimSpace(cfg.Profile))
	if prof != "" && prof != "default" && prof != "technical" {
		return rulemma.KeyOptions{}, fmt.Errorf("unsupported profile %q (expected \"default\" or \"technical\")", cfg.Profile)
	}
	opts := rulemma.KeyOptions{
		Semantic: cfg.Semantic,
		Profile:  prof,
		Tokenizer: rulemma.TokenizerOptions{
			NormalizeHomoglyphs: cfg.NormalizeHomoglyphs,
			SplitHyphens:        cfg.SplitHyphens,
			SplitNumberUnit:     cfg.SplitNumberUnit,
			CompactCodes:        cfg.CompactCodes,
		},
		PreservePrepBindings: cfg.PreservePrepBindings,
		BindPurposePrep:      cfg.BindPurposePrep,
	}
	if cfg.HasStopWords {
		sw := rulemma.MakeStopWords(cfg.StopWords)
		if sw == nil {
			sw = map[string]struct{}{}
		}
		opts.StopWords = sw
	}
	if len(cfg.KeepWords) > 0 {
		opts.KeepWords = rulemma.MakeStopWords(cfg.KeepWords)
	}
	if len(cfg.ExcludeAdjToNoun) > 0 {
		opts.ExcludeAdjToNoun = rulemma.MakeStopWords(cfg.ExcludeAdjToNoun)
	}
	return opts, nil
}

func dispatchCall(l *rulemma.Lemmatizer, method, payload string) string {
	switch method {
	case "stats":
		return jsonResp(true, l.Stats(), "")
	case "version_info":
		return jsonResp(true, l.VersionInfo(), "")
	case "manifest":
		return jsonResp(true, l.Manifest(), "")
	case "fingerprint":
		var cfg wasmKeyOptionsJSON
		if strings.TrimSpace(payload) != "" {
			if err := json.Unmarshal([]byte(payload), &cfg); err != nil {
				return jsonResp(false, nil, "invalid options JSON: "+err.Error())
			}
		}
		opts, err := cfg.toKeyOptions()
		if err != nil {
			return jsonResp(false, nil, err.Error())
		}
		return jsonResp(true, l.Fingerprint(opts), "")
	case "word":
		w, src := l.LookupWord(payload)
		return jsonResp(true, map[string]string{"lemma": w, "source": src}, "")
	case "is_known":
		return jsonResp(true, l.IsKnown(payload), "")
	case "is_known_batch":
		var words []string
		if err := json.Unmarshal([]byte(payload), &words); err != nil {
			return jsonResp(false, nil, "invalid JSON array: "+err.Error())
		}
		res := make([]bool, len(words))
		for i, w := range words {
			res[i] = l.IsKnown(w)
		}
		return jsonResp(true, res, "")
	case "normalize_homoglyphs":
		return jsonResp(true, rulemma.NormalizeHomoglyphs(payload), "")
	case "normalize_homoglyphs_batch":
		var texts []string
		if err := json.Unmarshal([]byte(payload), &texts); err != nil {
			return jsonResp(false, nil, "invalid JSON array: "+err.Error())
		}
		res := make([]string, len(texts))
		for i, t := range texts {
			res[i] = rulemma.NormalizeHomoglyphs(t)
		}
		return jsonResp(true, res, "")
	case "lemmatize":
		return jsonResp(true, l.LemmatizeString(payload), "")
	case "lemmatize_batch":
		var texts []string
		if err := json.Unmarshal([]byte(payload), &texts); err != nil {
			return jsonResp(false, nil, "invalid JSON array: "+err.Error())
		}
		res := make([]string, len(texts))
		for i, t := range texts {
			res[i] = l.LemmatizeString(t)
		}
		return jsonResp(true, res, "")
	case "lemma_key":
		return jsonResp(true, l.LemmaKey(payload), "")
	case "semantic_key":
		return jsonResp(true, l.SemanticKey(payload), "")
	case "key":
		var req struct {
			Text    string              `json:"text"`
			Options *wasmKeyOptionsJSON `json:"options"`
		}
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return jsonResp(false, nil, "invalid JSON: "+err.Error())
		}
		opts, err := req.Options.toKeyOptions()
		if err != nil {
			return jsonResp(false, nil, err.Error())
		}
		return jsonResp(true, l.KeyWithOptions(req.Text, opts), "")
	case "keys_batch":
		var req struct {
			Texts   []string            `json:"texts"`
			Options *wasmKeyOptionsJSON `json:"options"`
		}
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return jsonResp(false, nil, "invalid JSON: "+err.Error())
		}
		opts, err := req.Options.toKeyOptions()
		if err != nil {
			return jsonResp(false, nil, err.Error())
		}
		res := make([]string, len(req.Texts))
		for i, t := range req.Texts {
			res[i] = l.KeyWithOptions(t, opts)
		}
		return jsonResp(true, res, "")
	case "lemmatize_all":
		var req struct {
			Texts   []string            `json:"texts"`
			Options *wasmKeyOptionsJSON `json:"options"`
		}
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return jsonResp(false, nil, "invalid JSON: "+err.Error())
		}
		opts, err := req.Options.toKeyOptions()
		if err != nil {
			return jsonResp(false, nil, err.Error())
		}
		res := make([][3]string, len(req.Texts))
		for i, t := range req.Texts {
			lem, lk, sk := l.LemmatizeAllWithOptions(t, opts)
			res[i] = [3]string{lem, lk, sk}
		}
		return jsonResp(true, res, "")
	case "tokenize_technical":
		var req struct {
			Text    string              `json:"text"`
			Options *wasmKeyOptionsJSON `json:"options"`
		}
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return jsonResp(false, nil, "invalid JSON: "+err.Error())
		}
		topts := rulemma.TechnicalTokenizerOptions()
		if req.Options != nil {
			topts = rulemma.TokenizerOptions{
				NormalizeHomoglyphs: req.Options.NormalizeHomoglyphs,
				SplitHyphens:        req.Options.SplitHyphens,
				SplitNumberUnit:     req.Options.SplitNumberUnit,
				CompactCodes:        req.Options.CompactCodes,
			}
		}
		toks := rulemma.TokenizeTechnical(req.Text, topts)
		type tokOut struct {
			Text   string `json:"text"`
			IsTech bool   `json:"is_tech"`
			IsNum  bool   `json:"is_num"`
		}
		out := make([]tokOut, len(toks))
		for i, tk := range toks {
			out[i] = tokOut{Text: tk.Text, IsTech: tk.IsTech, IsNum: tk.IsNum}
		}
		return jsonResp(true, out, "")
	case "analyze":
		return jsonResp(true, l.Analyze(payload), "")
	case "analyze_batch":
		words, err := decodeStrictStringArrayJSON(payload, "analyze_batch")
		if err != nil {
			return jsonResp(false, nil, err.Error())
		}
		return jsonResp(true, l.AnalyzeBatch(words), "")
	case "word_candidates":
		cands := l.WordCandidates(payload)
		if cands == nil {
			cands = []rulemma.Candidate{}
		}
		return jsonResp(true, cands, "")
	case "word_candidates_batch":
		words, err := decodeStrictStringArrayJSON(payload, "word_candidates_batch")
		if err != nil {
			return jsonResp(false, nil, err.Error())
		}
		return jsonResp(true, l.WordCandidatesBatch(words), "")
	case "adj_to_noun":
		noun, matched := l.AdjToNoun(payload)
		return jsonResp(true, rulemma.AdjToNounResult{Noun: noun, Matched: matched}, "")
	case "adj_to_noun_batch":
		words, err := decodeStrictStringArrayJSON(payload, "adj_to_noun_batch")
		if err != nil {
			return jsonResp(false, nil, err.Error())
		}
		return jsonResp(true, l.AdjToNounBatch(words), "")
	case "prep_governs":
		var req struct {
			Prep     string `json:"prep"`
			NextWord string `json:"next_word"`
		}
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return jsonResp(false, nil, "invalid JSON: "+err.Error())
		}
		return jsonResp(true, l.PrepGoverns(req.Prep, req.NextWord), "")
	case "inflect":
		var req struct {
			Word   string `json:"word"`
			Case   string `json:"case"`
			Number string `json:"number"`
			Lemma  string `json:"lemma"`
			Gender string `json:"gender"`
		}
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return jsonResp(false, nil, "invalid JSON: "+err.Error())
		}
		res, ok := l.InflectWithOptions(req.Word, req.Case, req.Number, rulemma.InflectOptions{
			Lemma:  req.Lemma,
			Gender: req.Gender,
		})
		return jsonResp(true, map[string]any{"result": res, "changed": ok}, "")
	case "inflect_adj":
		var req struct {
			Adj     string `json:"adj"`
			Case    string `json:"case"`
			Gender  string `json:"gender"`
			Number  string `json:"number"`
			Animate bool   `json:"animate"`
		}
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return jsonResp(false, nil, "invalid JSON: "+err.Error())
		}
		res, ok := l.InflectAdj(req.Adj, req.Case, req.Gender, req.Number, req.Animate)
		return jsonResp(true, map[string]any{"result": res, "changed": ok}, "")
	case "inflect_phrase":
		if strings.HasPrefix(strings.TrimSpace(payload), "{") {
			var req struct {
				Phrase string `json:"phrase"`
				Case   string `json:"case"`
				Number string `json:"number"`
				Lemma  string `json:"lemma"`
				Gender string `json:"gender"`
			}
			if err := json.Unmarshal([]byte(payload), &req); err != nil {
				return jsonResp(false, nil, "invalid JSON: "+err.Error())
			}
			res, ok := l.InflectPhraseWithOptions(req.Phrase, req.Case, req.Number, rulemma.InflectOptions{
				Lemma:  req.Lemma,
				Gender: req.Gender,
			})
			return jsonResp(true, map[string]any{"result": res, "changed": ok}, "")
		}
		// Legacy tab-delimited format: "phrase\tcase[\tnumber]"
		parts := strings.SplitN(payload, "\t", 3)
		if len(parts) < 2 {
			return jsonResp(false, nil, "expected JSON or phrase\\tcase[\\tnumber]")
		}
		num := ""
		if len(parts) == 3 {
			num = parts[2]
		}
		res, ok := l.InflectPhrase(parts[0], parts[1], num)
		return jsonResp(true, map[string]any{"result": res, "changed": ok}, "")
	case "all_forms":
		forms := l.AllForms(payload)
		if forms == nil {
			forms = []string{}
		}
		return jsonResp(true, forms, "")
	case "agree_number":
		var req struct {
			N      float64 `json:"n"`
			Phrase string  `json:"phrase"`
			Lemma  string  `json:"lemma"`
			Gender string  `json:"gender"`
		}
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return jsonResp(false, nil, "invalid JSON: "+err.Error())
		}
		return jsonResp(true, l.AgreeNumberWithOptions(req.N, req.Phrase, rulemma.InflectOptions{
			Lemma:  req.Lemma,
			Gender: req.Gender,
		}), "")
	case "agree_adjective":
		var req struct {
			Adj         string `json:"adj"`
			ProductType string `json:"product_type"`
		}
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return jsonResp(false, nil, "invalid JSON: "+err.Error())
		}
		res, ok := l.AgreeAdjective(req.Adj, req.ProductType)
		return jsonResp(true, map[string]any{"result": res, "changed": ok}, "")
	case "type_gram":
		g, ok := l.TypeGram(payload)
		return jsonResp(true, map[string]any{"gender": g.Gender, "number": g.Number, "ok": ok}, "")
	case "preposition":
		var req struct {
			Prep     string `json:"prep"`
			NextWord string `json:"next_word"`
		}
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return jsonResp(false, nil, "invalid JSON: "+err.Error())
		}
		return jsonResp(true, rulemma.Preposition(req.Prep, req.NextWord), "")
	case "build_seo_name":
		var req struct {
			BaseName    string   `json:"base_name"`
			ProductType string   `json:"product_type"`
			Keywords    []string `json:"keywords"`
			MaxLen      int      `json:"max_len"`
		}
		if err := json.Unmarshal([]byte(payload), &req); err != nil {
			return jsonResp(false, nil, "invalid JSON: "+err.Error())
		}
		seo, added, agreed := l.BuildSEOName(req.BaseName, req.ProductType, req.Keywords, req.MaxLen)
		return jsonResp(true, map[string]any{"seo_name": seo, "added": added, "agreed": agreed}, "")
	default:
		return jsonResp(false, nil, "unknown method: "+method)
	}
}

func readFilesObject(obj js.Value) (map[string][]byte, error) {
	if obj.IsUndefined() || obj.IsNull() || obj.Type() != js.TypeObject {
		return nil, fmt.Errorf("expected object mapping filename -> Uint8Array")
	}
	keys := js.Global().Get("Object").Call("keys", obj)
	files := make(map[string][]byte, keys.Length())
	for i := 0; i < keys.Length(); i++ {
		k := keys.Index(i).String()
		b, err := jsBytes(obj.Get(k))
		if err != nil {
			return nil, fmt.Errorf("file %q: %w", k, err)
		}
		files[k] = b
	}
	return files, nil
}

func main() {
	if embeddedLem, err := tryLoadEmbedded(); err == nil && embeddedLem != nil {
		mu.Lock()
		defaultLem = embeddedLem
		mu.Unlock()
	}

	js.Global().Set("rulemmaVersion", js.FuncOf(func(this js.Value, args []js.Value) any {
		return rulemma.Version
	}))

	// --- v0.6.0 Multi-instance handle API ---

	// rulemmaCreate(filesObj, optsJSON?) -> { ok, data: { handle, stats } }
	js.Global().Set("rulemmaCreate", safeJSFunc(func(this js.Value, args []js.Value) any {
		var l *rulemma.Lemmatizer
		var err error
		if len(args) == 0 || args[0].IsUndefined() || args[0].IsNull() {
			l, err = tryLoadEmbedded()
			if err != nil {
				return jsonResp(false, nil, err.Error())
			}
			if l == nil {
				return jsonResp(false, nil, "thin WASM build requires files object")
			}
		} else {
			files, ferr := readFilesObject(args[0])
			if ferr != nil {
				return jsonResp(false, nil, ferr.Error())
			}
			var opts rulemma.Options
			if len(args) >= 2 && !args[1].IsUndefined() && !args[1].IsNull() && args[1].Type() == js.TypeString && strings.TrimSpace(args[1].String()) != "" {
				var optCfg struct {
					PreloadAll            bool `json:"preload_all"`
					DisableSuffixFallback bool `json:"disable_suffix_fallback"`
				}
				if uerr := json.Unmarshal([]byte(args[1].String()), &optCfg); uerr != nil {
					return jsonResp(false, nil, "invalid create options JSON: "+uerr.Error())
				}
				opts.PreloadAll = optCfg.PreloadAll
				opts.DisableSuffixFallback = optCfg.DisableSuffixFallback
			}
			if len(files) == 0 {
				l, err = tryLoadEmbedded()
				if err == nil && l == nil {
					return jsonResp(false, nil, "empty files object in thin WASM build")
				}
			} else {
				l, err = rulemma.LoadMemory(files, opts)
			}
			if err != nil {
				return jsonResp(false, nil, err.Error())
			}
		}
		h := registerHandle(l)
		return jsonResp(true, map[string]any{"handle": h, "stats": l.Stats()}, "")
	}))

	// rulemmaFree(handle) -> { ok, data: true }
	js.Global().Set("rulemmaFree", safeJSFunc(func(this js.Value, args []js.Value) any {
		if len(args) < 1 || args[0].Type() != js.TypeNumber {
			return jsonResp(false, nil, "expected numeric handle")
		}
		if !freeHandle(args[0].Int()) {
			return jsonResp(false, nil, "invalid or already freed handle")
		}
		return jsonResp(true, true, "")
	}))

	// rulemmaLoadTableH(handle, name, Uint8Array) -> { ok, data: stats }
	js.Global().Set("rulemmaLoadTableH", safeJSFunc(func(this js.Value, args []js.Value) any {
		if len(args) < 3 || args[0].Type() != js.TypeNumber {
			return jsonResp(false, nil, "expected (handle, name, Uint8Array)")
		}
		l := getHandle(args[0].Int())
		if l == nil {
			return jsonResp(false, nil, "invalid handle")
		}
		b, err := jsBytes(args[2])
		if err != nil {
			return jsonResp(false, nil, err.Error())
		}
		if err := l.LoadTable(args[1].String(), b); err != nil {
			return jsonResp(false, nil, err.Error())
		}
		return jsonResp(true, l.Stats(), "")
	}))

	// rulemmaWithOverridesMapH(handle, entriesJSON) -> { ok, data: { handle, stats } }
	js.Global().Set("rulemmaWithOverridesMapH", safeJSFunc(func(this js.Value, args []js.Value) any {
		if len(args) < 2 || args[0].Type() != js.TypeNumber || args[1].Type() != js.TypeString {
			return jsonResp(false, nil, "expected (handle, entriesJSON)")
		}
		l := getHandle(args[0].Int())
		if l == nil {
			return jsonResp(false, nil, "invalid handle")
		}
		var entries map[string]string
		if err := json.Unmarshal([]byte(args[1].String()), &entries); err != nil {
			return jsonResp(false, nil, "invalid overrides JSON map: "+err.Error())
		}
		layered, err := l.WithOverridesMap(entries)
		if err != nil {
			return jsonResp(false, nil, err.Error())
		}
		h := registerHandle(layered)
		return jsonResp(true, map[string]any{"handle": h, "stats": layered.Stats()}, "")
	}))

	// rulemmaWithOverridesBytesH(handle, [Uint8Array, ...]) -> { ok, data: { handle, stats } }
	js.Global().Set("rulemmaWithOverridesBytesH", safeJSFunc(func(this js.Value, args []js.Value) any {
		if len(args) < 2 || args[0].Type() != js.TypeNumber {
			return jsonResp(false, nil, "expected (handle, Uint8Array | Uint8Array[])")
		}
		l := getHandle(args[0].Int())
		if l == nil {
			return jsonResp(false, nil, "invalid handle")
		}
		var blobs [][]byte
		if js.Global().Get("Array").Call("isArray", args[1]).Bool() {
			n := args[1].Length()
			blobs = make([][]byte, 0, n)
			for i := 0; i < n; i++ {
				b, err := jsBytes(args[1].Index(i))
				if err != nil {
					return jsonResp(false, nil, fmt.Sprintf("blob[%d]: %v", i, err))
				}
				blobs = append(blobs, b)
			}
		} else {
			b, err := jsBytes(args[1])
			if err != nil {
				return jsonResp(false, nil, err.Error())
			}
			blobs = [][]byte{b}
		}
		layered, err := l.WithOverridesBytes(blobs...)
		if err != nil {
			return jsonResp(false, nil, err.Error())
		}
		h := registerHandle(layered)
		return jsonResp(true, map[string]any{"handle": h, "stats": layered.Stats()}, "")
	}))

	// rulemmaCallH(handle, method, payload) -> { ok, data, error }
	js.Global().Set("rulemmaCallH", safeJSFunc(func(this js.Value, args []js.Value) any {
		if len(args) < 2 || args[0].Type() != js.TypeNumber {
			return jsonResp(false, nil, "expected (handle, method[, payload])")
		}
		l := getHandle(args[0].Int())
		if l == nil {
			return jsonResp(false, nil, "invalid handle")
		}
		method := args[1].String()
		if isStrictStringArrayBatchMethod(method) {
			if len(args) < 3 || args[2].Type() != js.TypeString {
				return jsonResp(false, nil, method+": payload must be a JSON array string")
			}
			if jsStringHasLoneSurrogate(args[2]) {
				return jsonResp(false, nil, method+": lone UTF-16 surrogate in JSON")
			}
			return dispatchCall(l, method, args[2].String())
		}
		payload := ""
		if len(args) >= 3 && !args[2].IsUndefined() && !args[2].IsNull() {
			payload = args[2].String()
		}
		return dispatchCall(l, method, payload)
	}))

	// --- Backward-compatible v0.4/v0.5 global singleton API ---

	js.Global().Set("rulemmaInit", safeJSFunc(func(this js.Value, args []js.Value) any {
		if len(args) < 1 {
			return jsonResp(false, nil, "expected object mapping filename -> Uint8Array")
		}
		files, err := readFilesObject(args[0])
		if err != nil {
			return jsonResp(false, nil, err.Error())
		}
		l, err := rulemma.LoadMemory(files, rulemma.Options{})
		if err != nil {
			return jsonResp(false, nil, err.Error())
		}
		mu.Lock()
		defaultLem = l
		mu.Unlock()
		return jsonResp(true, l.Stats(), "")
	}))

	js.Global().Set("rulemmaLoadTable", safeJSFunc(func(this js.Value, args []js.Value) any {
		mu.Lock()
		l := defaultLem
		mu.Unlock()
		if l == nil {
			return jsonResp(false, nil, "not initialized")
		}
		if len(args) < 2 {
			return jsonResp(false, nil, "expected (name, Uint8Array)")
		}
		b, err := jsBytes(args[1])
		if err != nil {
			return jsonResp(false, nil, err.Error())
		}
		if err := l.LoadTable(args[0].String(), b); err != nil {
			return jsonResp(false, nil, err.Error())
		}
		return jsonResp(true, l.Stats(), "")
	}))

	js.Global().Set("rulemmaCall", safeJSFunc(func(this js.Value, args []js.Value) any {
		mu.Lock()
		l := defaultLem
		mu.Unlock()
		if l == nil {
			return jsonResp(false, nil, "not initialized")
		}
		if len(args) < 2 {
			return jsonResp(false, nil, "expected (method, payloadJSON)")
		}
		method := args[0].String()
		if isStrictStringArrayBatchMethod(method) {
			if args[1].Type() != js.TypeString {
				return jsonResp(false, nil, method+": payload must be a JSON array string")
			}
			if jsStringHasLoneSurrogate(args[1]) {
				return jsonResp(false, nil, method+": lone UTF-16 surrogate in JSON")
			}
		}
		return dispatchCall(l, method, args[1].String())
	}))

	select {}
}
