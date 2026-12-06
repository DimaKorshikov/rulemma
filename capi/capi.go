// Package main builds a C-shared library (`librulemma.so` / `librulemma.dylib`) for zero-overhead
// in-process Python (ctypes/cffi), Rust, C/C++, or Node.js bindings.
//
// C-ABI Contract: strictly append-only within the same ABIVersion. Existing exported symbols
// and mode codes (0..4) never change signatures or semantics.
//
// Build:
//
//	go build -buildmode=c-shared -o python/rulemma/librulemma.so ./capi
package main

/*
#include <stdlib.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif
extern void rulemma_free_str(char* p);
#ifdef __cplusplus
}
#endif
*/
import "C"

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
	"unsafe"

	"github.com/DimaKorshikov/rulemma"
)

var (
	handlesMu        sync.RWMutex
	handles          = map[int64]*rulemma.Lemmatizer{}
	nextID           int64
	lastErrMu        sync.Mutex
	lastErr          string
	errInvalidHandle = errors.New("invalid rulemma handle")
)

func setErr(err error) {
	lastErrMu.Lock()
	if err != nil {
		lastErr = err.Error()
	} else {
		lastErr = ""
	}
	lastErrMu.Unlock()
}

func setOutErr(outErr **C.char, err error) {
	setErr(err)
	if outErr != nil {
		if err != nil {
			*outErr = C.CString(err.Error())
		} else {
			*outErr = nil
		}
	}
}

func getLem(h int64) *rulemma.Lemmatizer {
	handlesMu.RLock()
	lem := handles[h]
	handlesMu.RUnlock()
	return lem
}

func parseStopWordsC(stopwordsNewline *C.char) map[string]struct{} {
	if stopwordsNewline == nil {
		return rulemma.DefaultKeyStopWords
	}
	raw := C.GoString(stopwordsNewline)
	if raw == "" {
		return map[string]struct{}{}
	}
	return rulemma.MakeStopWords(strings.Split(raw, "\n"))
}

//export rulemma_abi_version
func rulemma_abi_version() C.int {
	return C.int(rulemma.ABIVersion)
}

//export rulemma_version
func rulemma_version() *C.char {
	return C.CString(rulemma.Version)
}

// rulemma_last_error returns the last error message recorded by the C-ABI.
// Note: the error slot is mutex-protected but process-global; concurrent failing calls
// from multiple threads may overwrite the stored message before another thread reads it.
//
//export rulemma_last_error
func rulemma_last_error() *C.char {
	lastErrMu.Lock()
	s := lastErr
	lastErrMu.Unlock()
	return C.CString(s)
}

// rulemma_free_str is implemented in pure C (capi/free.c) so callers free
// heap-allocated C strings from the library's own CRT without paying a Go CGO
// runtime callback transition on every single call.

func parseHex4(s string) (uint16, bool) {
	if len(s) < 4 {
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

// hasLoneJSONSurrogate reports whether raw JSON text contains an unpaired UTF-16 surrogate
// escape (\uD800..\uDFFF) inside a JSON string literal.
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

func parseOverridesPathsC(overridesSpec *C.char) ([]string, error) {
	if overridesSpec == nil {
		return nil, nil
	}
	raw := C.GoString(overridesSpec)
	if raw == "" {
		return nil, nil
	}
	if !utf8.ValidString(raw) {
		return nil, errors.New("invalid UTF-8 in overrides paths")
	}
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "[") {
		if hasLoneJSONSurrogate(trimmed) {
			return nil, errors.New("lone UTF-16 surrogate in overrides paths JSON")
		}
		dec := json.NewDecoder(bytes.NewReader([]byte(trimmed)))
		var rawElems []json.RawMessage
		if err := dec.Decode(&rawElems); err != nil {
			return nil, fmt.Errorf("invalid overrides paths JSON array: %w", err)
		}
		var trailing any
		if err := dec.Decode(&trailing); err != io.EOF {
			return nil, errors.New("unexpected trailing data in overrides paths JSON")
		}
		paths := make([]string, 0, len(rawElems))
		for i, elem := range rawElems {
			b := bytes.TrimSpace(elem)
			if len(b) == 0 || b[0] != '"' {
				return nil, fmt.Errorf("overrides paths[%d] must be a JSON string", i)
			}
			var p string
			if err := json.Unmarshal(b, &p); err != nil {
				return nil, fmt.Errorf("invalid overrides paths[%d]: %w", i, err)
			}
			if !utf8.ValidString(p) || strings.IndexByte(p, 0) >= 0 {
				return nil, fmt.Errorf("overrides paths[%d] contains invalid UTF-8 or NUL byte", i)
			}
			if p != "" {
				paths = append(paths, p)
			}
		}
		return paths, nil
	}
	var paths []string
	for _, line := range strings.Split(raw, "\n") {
		if line != "" {
			paths = append(paths, line)
		}
	}
	return paths, nil
}

func parseOverridesJSONC(raw string) (map[string]string, error) {
	if !utf8.ValidString(raw) {
		return nil, errors.New("invalid UTF-8 in overrides JSON")
	}
	if hasLoneJSONSurrogate(raw) {
		return nil, errors.New("lone UTF-16 surrogate in overrides JSON")
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed[0] != '{' {
		return nil, errors.New("overrides JSON must be an object mapping strings to strings")
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(trimmed)))
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("invalid overrides JSON: %w", err)
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("overrides JSON must be an object mapping strings to strings")
	}
	out := make(map[string]string)
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("invalid overrides JSON key: %w", err)
		}
		k, ok := kTok.(string)
		if !ok {
			return nil, errors.New("override key must be a JSON string")
		}
		vTok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("invalid override value for %q: %w", k, err)
		}
		v, ok := vTok.(string)
		if !ok {
			return nil, fmt.Errorf("override value for %q must be a JSON string", k)
		}
		if !utf8.ValidString(k) || strings.IndexByte(k, 0) >= 0 {
			return nil, errors.New("override key contains invalid UTF-8 or NUL byte")
		}
		if !utf8.ValidString(v) || strings.IndexByte(v, 0) >= 0 {
			return nil, fmt.Errorf("override value for %q contains invalid UTF-8 or NUL byte", k)
		}
		if prev, dup := out[k]; dup && prev != v {
			return nil, fmt.Errorf("duplicate override key %q with conflicting values", k)
		}
		out[k] = v
	}
	endTok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("invalid overrides JSON closing brace: %w", err)
	}
	if d, ok := endTok.(json.Delim); !ok || d != '}' {
		return nil, errors.New("expected closing brace in overrides JSON")
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("unexpected trailing data in overrides JSON")
	}
	return out, nil
}

//export rulemma_load
func rulemma_load(dataDir *C.char, overridesPath *C.char) C.int64_t {
	dir := C.GoString(dataDir)
	ov := ""
	if overridesPath != nil {
		ov = C.GoString(overridesPath)
	}
	lem, err := rulemma.LoadWithOptions(dir, rulemma.Options{ExtraOverridesPath: ov})
	if err != nil {
		setErr(err)
		return 0
	}
	setErr(nil)
	id := atomic.AddInt64(&nextID, 1)
	handlesMu.Lock()
	handles[id] = lem
	handlesMu.Unlock()
	return C.int64_t(id)
}

//export rulemma_load_ex
func rulemma_load_ex(dataDir *C.char, overridesSpec *C.char) C.int64_t {
	dir := C.GoString(dataDir)
	paths, err := parseOverridesPathsC(overridesSpec)
	if err != nil {
		setErr(err)
		return 0
	}
	lem, err := rulemma.LoadWithOverrides(dir, paths...)
	if err != nil {
		setErr(err)
		return 0
	}
	setErr(nil)
	id := atomic.AddInt64(&nextID, 1)
	handlesMu.Lock()
	handles[id] = lem
	handlesMu.Unlock()
	return C.int64_t(id)
}

//export rulemma_with_overrides
func rulemma_with_overrides(h C.int64_t, overridesSpec *C.char) C.int64_t {
	lem := getLem(int64(h))
	if lem == nil {
		setErr(errInvalidHandle)
		return 0
	}
	paths, err := parseOverridesPathsC(overridesSpec)
	if err != nil {
		setErr(err)
		return 0
	}
	child, err := lem.WithOverrides(paths...)
	if err != nil {
		setErr(err)
		return 0
	}
	setErr(nil)
	id := atomic.AddInt64(&nextID, 1)
	handlesMu.Lock()
	handles[id] = child
	handlesMu.Unlock()
	return C.int64_t(id)
}

//export rulemma_with_overrides_json
func rulemma_with_overrides_json(h C.int64_t, entriesJSON *C.char) C.int64_t {
	return rulemma_with_overrides_json_err(h, entriesJSON, nil)
}

// rulemma_load_ex2 is the thread-safe error-reporting variant of rulemma_load_ex:
// when outErr != nil, any error string is written to *outErr and must be freed via rulemma_free_str.
//
//export rulemma_load_ex2
func rulemma_load_ex2(dataDir *C.char, overridesSpec *C.char, outErr **C.char) C.int64_t {
	if dataDir == nil {
		setOutErr(outErr, errors.New("dataDir must not be NULL"))
		return 0
	}
	dir := C.GoString(dataDir)
	paths, err := parseOverridesPathsC(overridesSpec)
	if err != nil {
		setOutErr(outErr, err)
		return 0
	}
	lem, err := rulemma.LoadWithOverrides(dir, paths...)
	if err != nil {
		setOutErr(outErr, err)
		return 0
	}
	setOutErr(outErr, nil)
	id := atomic.AddInt64(&nextID, 1)
	handlesMu.Lock()
	handles[id] = lem
	handlesMu.Unlock()
	return C.int64_t(id)
}

// rulemma_with_overrides_err is the thread-safe error-reporting variant of rulemma_with_overrides.
//
//export rulemma_with_overrides_err
func rulemma_with_overrides_err(h C.int64_t, overridesSpec *C.char, outErr **C.char) C.int64_t {
	lem := getLem(int64(h))
	if lem == nil {
		setOutErr(outErr, errInvalidHandle)
		return 0
	}
	paths, err := parseOverridesPathsC(overridesSpec)
	if err != nil {
		setOutErr(outErr, err)
		return 0
	}
	child, err := lem.WithOverrides(paths...)
	if err != nil {
		setOutErr(outErr, err)
		return 0
	}
	setOutErr(outErr, nil)
	id := atomic.AddInt64(&nextID, 1)
	handlesMu.Lock()
	handles[id] = child
	handlesMu.Unlock()
	return C.int64_t(id)
}

// rulemma_with_overrides_json_err is the thread-safe error-reporting variant of rulemma_with_overrides_json.
//
//export rulemma_with_overrides_json_err
func rulemma_with_overrides_json_err(h C.int64_t, entriesJSON *C.char, outErr **C.char) C.int64_t {
	lem := getLem(int64(h))
	if lem == nil {
		setOutErr(outErr, errInvalidHandle)
		return 0
	}
	var entries map[string]string
	if entriesJSON != nil {
		var err error
		entries, err = parseOverridesJSONC(C.GoString(entriesJSON))
		if err != nil {
			setOutErr(outErr, err)
			return 0
		}
	}
	child, err := lem.WithOverridesMap(entries)
	if err != nil {
		setOutErr(outErr, err)
		return 0
	}
	setOutErr(outErr, nil)
	id := atomic.AddInt64(&nextID, 1)
	handlesMu.Lock()
	handles[id] = child
	handlesMu.Unlock()
	return C.int64_t(id)
}

//export rulemma_free
func rulemma_free(h C.int64_t) {
	handlesMu.Lock()
	delete(handles, int64(h))
	handlesMu.Unlock()
}

//export rulemma_stats
func rulemma_stats(h C.int64_t, outLemmas, outTypes, outAdjForms, outAdjNoun, outOverrides *C.int64_t) C.int {
	lem := getLem(int64(h))
	if lem == nil {
		return 0
	}
	st := lem.Stats()
	if outLemmas != nil {
		*outLemmas = C.int64_t(st.Lemmas)
	}
	if outTypes != nil {
		*outTypes = C.int64_t(st.Types)
	}
	if outAdjForms != nil {
		*outAdjForms = C.int64_t(st.AdjForms)
	}
	if outAdjNoun != nil {
		*outAdjNoun = C.int64_t(st.AdjNoun)
	}
	if outOverrides != nil {
		*outOverrides = C.int64_t(st.Overrides)
	}
	return 1
}

//export rulemma_normalize_phrase
func rulemma_normalize_phrase(text *C.char, keepYo C.int) *C.char {
	if text == nil {
		return C.CString("")
	}
	return C.CString(rulemma.NormalizePhrase(C.GoString(text), keepYo != 0))
}

//export rulemma_word
func rulemma_word(h C.int64_t, word *C.char) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	return C.CString(lem.Word(C.GoString(word)))
}

// rulemma_lookup_word returns the lemma and writes provenance code to outSource:
// 0 = oov, 1 = dict, 2 = override, 3 = rule.
//
//export rulemma_lookup_word
func rulemma_lookup_word(h C.int64_t, word *C.char, outSource *C.int) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	res, src := lem.LookupWord(C.GoString(word))
	if outSource != nil {
		switch src {
		case rulemma.SourceDict:
			*outSource = 1
		case rulemma.SourceOverride:
			*outSource = 2
		case rulemma.SourceRule:
			*outSource = 3
		default:
			*outSource = 0
		}
	}
	return C.CString(res)
}

//export rulemma_dict_version
func rulemma_dict_version(h C.int64_t) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	if m := lem.Manifest(); m != nil {
		return C.CString(m.DictVersion)
	}
	return C.CString("")
}

//export rulemma_lemmatize
func rulemma_lemmatize(h C.int64_t, text *C.char) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	return C.CString(lem.LemmatizeString(C.GoString(text)))
}

//export rulemma_lemma_key
func rulemma_lemma_key(h C.int64_t, text *C.char) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	return C.CString(lem.LemmaKey(C.GoString(text)))
}

//export rulemma_lemma_key_stop
func rulemma_lemma_key_stop(h C.int64_t, text *C.char, stopwordsNewline *C.char) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	stop := parseStopWordsC(stopwordsNewline)
	return C.CString(lem.LemmaKeyWithStop(C.GoString(text), stop))
}

//export rulemma_semantic_key
func rulemma_semantic_key(h C.int64_t, text *C.char) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	return C.CString(lem.SemanticKey(C.GoString(text)))
}

//export rulemma_semantic_key_stop
func rulemma_semantic_key_stop(h C.int64_t, text *C.char, stopwordsNewline *C.char) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	stop := parseStopWordsC(stopwordsNewline)
	return C.CString(lem.SemanticKeyWithStop(C.GoString(text), stop))
}

//export rulemma_adj_to_noun
func rulemma_adj_to_noun(h C.int64_t, word *C.char, outMatched *C.int) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	res, ok := lem.AdjToNoun(C.GoString(word))
	if outMatched != nil {
		if ok {
			*outMatched = 1
		} else {
			*outMatched = 0
		}
	}
	return C.CString(res)
}

//export rulemma_agree_adjective
func rulemma_agree_adjective(h C.int64_t, adj *C.char, productType *C.char, outChanged *C.int) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	res, changed := lem.AgreeAdjective(C.GoString(adj), C.GoString(productType))
	if outChanged != nil {
		if changed {
			*outChanged = 1
		} else {
			*outChanged = 0
		}
	}
	return C.CString(res)
}

//export rulemma_build_seo_name
func rulemma_build_seo_name(h C.int64_t, baseName *C.char, productType *C.char, keywordsPipe *C.char, maxLen C.int, outAdded *C.int, outAgreed *C.int) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	var kws []string
	if keywordsPipe != nil {
		raw := C.GoString(keywordsPipe)
		if raw != "" {
			kws = strings.Split(raw, "\n")
		}
	}
	seo, added, agreed := lem.BuildSEOName(C.GoString(baseName), C.GoString(productType), kws, int(maxLen))
	if outAdded != nil {
		*outAdded = C.int(added)
	}
	if outAgreed != nil {
		*outAgreed = C.int(agreed)
	}
	return C.CString(seo)
}

func runBatch(lem *rulemma.Lemmatizer, payload *C.char, payloadLen C.int, mode C.int, stop map[string]struct{}, workers C.int, outLen *C.int) *C.char {
	if payloadLen <= 0 || payload == nil {
		if outLen != nil {
			*outLen = 0
		}
		return C.CString("")
	}

	raw := C.GoStringN(payload, payloadLen)
	lines := strings.Split(raw, "\n")
	n := len(lines)
	out := make([]string, n)

	w := int(workers)
	if w <= 0 {
		w = runtime.NumCPU()
	}
	if n < 512 {
		w = 1
	} else if w > n {
		w = n
	}

	m := int(mode)
	apply := func(s string) string {
		switch m {
		case 1:
			return lem.LemmaKeyWithStop(s, stop)
		case 2:
			return lem.SemanticKeyWithStop(s, stop)
		case 3:
			txt, key, _ := lem.LemmatizeAllWithStop(s, stop)
			return txt + "\t" + key
		case 4:
			txt, key, sem := lem.LemmatizeAllWithStop(s, stop)
			return txt + "\t" + key + "\t" + sem
		case 5:
			return rulemma.NormalizePhrase(s, false)
		case 6:
			return rulemma.NormalizePhrase(s, true)
		default:
			return lem.LemmatizeString(s)
		}
	}

	if w == 1 {
		for i, s := range lines {
			out[i] = apply(s)
		}
	} else {
		chunk := (n + w - 1) / w
		var wg sync.WaitGroup
		for wi := 0; wi < w; wi++ {
			start := wi * chunk
			if start >= n {
				break
			}
			end := start + chunk
			if end > n {
				end = n
			}
			wg.Add(1)
			go func(a, b int) {
				defer wg.Done()
				for i := a; i < b; i++ {
					out[i] = apply(lines[i])
				}
			}(start, end)
		}
		wg.Wait()
	}

	joined := strings.Join(out, "\n")
	if outLen != nil {
		*outLen = C.int(len(joined))
	}
	return C.CString(joined)
}

// rulemma_batch processes newline-separated UTF-8 texts across parallel Go goroutines (bypassing Python GIL!).
// mode: 0 = lemmatize text, 1 = lemma_key, 2 = semantic_key, 3 = text\tkey, 4 = text\tkey\tsemkey,
// 5 = normalize_phrase (ё->е), 6 = normalize_phrase (keep ё).
//
//export rulemma_batch
func rulemma_batch(h C.int64_t, payload *C.char, payloadLen C.int, mode C.int, workers C.int, outLen *C.int) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	return runBatch(lem, payload, payloadLen, mode, rulemma.DefaultKeyStopWords, workers, outLen)
}

// rulemma_batch_stop is the custom stop-words variant of rulemma_batch.
// stopwordsNewline: NULL uses DefaultKeyStopWords, "" uses an empty stop set,
// otherwise newline-separated stop words.
//
//export rulemma_batch_stop
func rulemma_batch_stop(h C.int64_t, payload *C.char, payloadLen C.int, mode C.int, stopwordsNewline *C.char, workers C.int, outLen *C.int) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	stop := parseStopWordsC(stopwordsNewline)
	return runBatch(lem, payload, payloadLen, mode, stop, workers, outLen)
}

type cKeyOptionsJSON struct {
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

func decodeKeyOptionsC(optsJSON *C.char) rulemma.KeyOptions {
	if optsJSON == nil {
		return rulemma.KeyOptions{}
	}
	raw := C.GoString(optsJSON)
	if raw == "" {
		return rulemma.KeyOptions{}
	}
	var cfg cKeyOptionsJSON
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return rulemma.KeyOptions{}
	}
	opts := rulemma.KeyOptions{
		Semantic: cfg.Semantic,
		Profile:  cfg.Profile,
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
		opts.StopWords = rulemma.MakeStopWords(cfg.StopWords)
	}
	if len(cfg.KeepWords) > 0 {
		opts.KeepWords = rulemma.MakeStopWords(cfg.KeepWords)
	}
	if len(cfg.ExcludeAdjToNoun) > 0 {
		opts.ExcludeAdjToNoun = rulemma.MakeStopWords(cfg.ExcludeAdjToNoun)
	}
	return opts
}

//export rulemma_normalize_homoglyphs
func rulemma_normalize_homoglyphs(text *C.char) *C.char {
	if text == nil {
		return C.CString("")
	}
	return C.CString(rulemma.NormalizeHomoglyphs(C.GoString(text)))
}

//export rulemma_tokenize_tech
func rulemma_tokenize_tech(text *C.char, optsJSON *C.char) *C.char {
	if text == nil {
		return C.CString("[]")
	}
	var topts rulemma.TokenizerOptions
	if optsJSON != nil {
		raw := C.GoString(optsJSON)
		if raw != "" {
			var cfg cKeyOptionsJSON
			if json.Unmarshal([]byte(raw), &cfg) == nil {
				topts = rulemma.TokenizerOptions{
					NormalizeHomoglyphs: cfg.NormalizeHomoglyphs,
					SplitHyphens:        cfg.SplitHyphens,
					SplitNumberUnit:     cfg.SplitNumberUnit,
					CompactCodes:        cfg.CompactCodes,
				}
			}
		}
	}
	toks := rulemma.TokenizeTechnical(C.GoString(text), topts)
	type tokOut struct {
		Text   string `json:"text"`
		IsTech bool   `json:"is_tech"`
		IsNum  bool   `json:"is_num"`
	}
	res := make([]tokOut, len(toks))
	for i, tk := range toks {
		res[i] = tokOut{Text: tk.Text, IsTech: tk.IsTech, IsNum: tk.IsNum}
	}
	b, _ := json.Marshal(res)
	return C.CString(string(b))
}

//export rulemma_key_ex
func rulemma_key_ex(h C.int64_t, text *C.char, optsJSON *C.char) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	opts := decodeKeyOptionsC(optsJSON)
	return C.CString(lem.KeyWithOptions(C.GoString(text), opts))
}

//export rulemma_batch_ex
func rulemma_batch_ex(h C.int64_t, payload *C.char, payloadLen C.int, optsJSON *C.char, workers C.int, outLen *C.int) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	opts := decodeKeyOptionsC(optsJSON)
	return runBatchFn(payload, payloadLen, workers, outLen, func(s string) string {
		return lem.KeyWithOptions(s, opts)
	})
}

// rulemma_batch_all_ex returns "lemmatized_text\tlemma_key\tsemantic_key" per line using KeyOptions JSON
// (one-pass lemmatize_all with the v0.3 technical profile and key options).
//
//export rulemma_batch_all_ex
func rulemma_batch_all_ex(h C.int64_t, payload *C.char, payloadLen C.int, optsJSON *C.char, workers C.int, outLen *C.int) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	opts := decodeKeyOptionsC(optsJSON)
	return runBatchFn(payload, payloadLen, workers, outLen, func(s string) string {
		txt, key, sem := lem.LemmatizeAllWithOptions(s, opts)
		return txt + "\t" + key + "\t" + sem
	})
}

func runBatchFn(payload *C.char, payloadLen C.int, workers C.int, outLen *C.int, apply func(string) string) *C.char {
	if payloadLen <= 0 || payload == nil {
		if outLen != nil {
			*outLen = 0
		}
		return C.CString("")
	}
	raw := C.GoStringN(payload, payloadLen)
	lines := strings.Split(raw, "\n")
	n := len(lines)
	out := make([]string, n)

	w := int(workers)
	if w <= 0 {
		w = runtime.NumCPU()
	}
	if n < 512 {
		w = 1
	} else if w > n {
		w = n
	}

	if w == 1 {
		for i, s := range lines {
			out[i] = apply(s)
		}
	} else {
		chunk := (n + w - 1) / w
		var wg sync.WaitGroup
		for wi := 0; wi < w; wi++ {
			start := wi * chunk
			if start >= n {
				break
			}
			end := start + chunk
			if end > n {
				end = n
			}
			wg.Add(1)
			go func(a, b int) {
				defer wg.Done()
				for i := a; i < b; i++ {
					out[i] = apply(lines[i])
				}
			}(start, end)
		}
		wg.Wait()
	}

	joined := strings.Join(out, "\n")
	if outLen != nil {
		*outLen = C.int(len(joined))
	}
	return C.CString(joined)
}

//export rulemma_analyze
func rulemma_analyze(h C.int64_t, word *C.char) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	info := lem.Analyze(C.GoString(word))
	b, _ := json.Marshal(info)
	return C.CString(string(b))
}

//export rulemma_prep_governs
func rulemma_prep_governs(h C.int64_t, prep *C.char, nextWord *C.char) C.int {
	lem := getLem(int64(h))
	if lem == nil {
		return 0
	}
	if lem.PrepGoverns(C.GoString(prep), C.GoString(nextWord)) {
		return 1
	}
	return 0
}

//export rulemma_inflect
func rulemma_inflect(h C.int64_t, word *C.char, targetCase *C.char, targetNumber *C.char, outOK *C.int) *C.char {
	if outOK != nil {
		*outOK = 0
	}
	lem := getLem(int64(h))
	if lem == nil {
		setErr(fmt.Errorf("invalid or closed rulemma handle"))
		return nil
	}
	num := ""
	if targetNumber != nil {
		num = C.GoString(targetNumber)
	}
	res, ok := lem.Inflect(C.GoString(word), C.GoString(targetCase), num)
	if outOK != nil {
		if ok {
			*outOK = 1
		} else {
			*outOK = 0
		}
	}
	return C.CString(res)
}

//export rulemma_inflect_adj
func rulemma_inflect_adj(h C.int64_t, adj *C.char, targetCase *C.char, gender *C.char, number *C.char, animate C.int, outOK *C.int) *C.char {
	if outOK != nil {
		*outOK = 0
	}
	lem := getLem(int64(h))
	if lem == nil {
		setErr(fmt.Errorf("invalid or closed rulemma handle"))
		return nil
	}
	res, ok := lem.InflectAdj(C.GoString(adj), C.GoString(targetCase), C.GoString(gender), C.GoString(number), animate != 0)
	if outOK != nil {
		if ok {
			*outOK = 1
		} else {
			*outOK = 0
		}
	}
	return C.CString(res)
}

//export rulemma_inflect_phrase
func rulemma_inflect_phrase(h C.int64_t, phrase *C.char, targetCase *C.char, targetNumber *C.char, outOK *C.int) *C.char {
	if outOK != nil {
		*outOK = 0
	}
	lem := getLem(int64(h))
	if lem == nil {
		setErr(fmt.Errorf("invalid or closed rulemma handle"))
		return nil
	}
	num := ""
	if targetNumber != nil {
		num = C.GoString(targetNumber)
	}
	res, ok := lem.InflectPhrase(C.GoString(phrase), C.GoString(targetCase), num)
	if outOK != nil {
		if ok {
			*outOK = 1
		} else {
			*outOK = 0
		}
	}
	return C.CString(res)
}

//export rulemma_all_forms
func rulemma_all_forms(h C.int64_t, word *C.char) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		setErr(fmt.Errorf("invalid or closed rulemma handle"))
		return nil
	}
	forms := lem.AllForms(C.GoString(word))
	if forms == nil {
		forms = []string{}
	}
	b, _ := json.Marshal(forms)
	return C.CString(string(b))
}

//export rulemma_agree_number
func rulemma_agree_number(h C.int64_t, n C.double, word *C.char) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		setErr(fmt.Errorf("invalid or closed rulemma handle"))
		return nil
	}
	return C.CString(lem.AgreeNumber(float64(n), C.GoString(word)))
}

//export rulemma_preposition
func rulemma_preposition(prep *C.char, nextWord *C.char) *C.char {
	if prep == nil {
		return C.CString("")
	}
	nw := ""
	if nextWord != nil {
		nw = C.GoString(nextWord)
	}
	return C.CString(rulemma.Preposition(C.GoString(prep), nw))
}

//export rulemma_version_info_json
func rulemma_version_info_json(h C.int64_t) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	b, _ := json.Marshal(lem.VersionInfo())
	return C.CString(string(b))
}

//export rulemma_fingerprint
func rulemma_fingerprint(h C.int64_t, optsJSON *C.char) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	opts := decodeKeyOptionsC(optsJSON)
	return C.CString(lem.Fingerprint(opts))
}

// rulemma_normalize_homoglyphs_batch takes a UTF-8 JSON array of strings (preserving
// embedded newlines, empty strings, and 1-to-1 length), normalizes mixed-script homoglyphs
// in parallel, and returns a UTF-8 JSON array of normalized strings.
//
//export rulemma_normalize_homoglyphs_batch
func rulemma_normalize_homoglyphs_batch(payload *C.char, payloadLen C.int, workers C.int, outLen *C.int) *C.char {
	if payloadLen <= 0 || payload == nil {
		b := []byte("[]")
		if outLen != nil {
			*outLen = C.int(len(b))
		}
		return C.CString(string(b))
	}
	raw := C.GoBytes(unsafe.Pointer(payload), payloadLen)
	var items []string
	if err := json.Unmarshal(raw, &items); err != nil {
		setErr(fmt.Errorf("normalize_homoglyphs_batch json: %w", err))
		if outLen != nil {
			*outLen = 0
		}
		return nil
	}
	out := rulemma.NormalizeHomoglyphsBatch(items, int(workers))
	if out == nil {
		out = []string{}
	}
	b, err := json.Marshal(out)
	if err != nil {
		setErr(err)
		if outLen != nil {
			*outLen = 0
		}
		return nil
	}
	if outLen != nil {
		*outLen = C.int(len(b))
	}
	return C.CString(string(b))
}

//export rulemma_noun_to_adjs
func rulemma_noun_to_adjs(h C.int64_t, noun *C.char) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	adjs := lem.NounToAdjs(C.GoString(noun))
	if adjs == nil {
		adjs = []string{}
	}
	b, _ := json.Marshal(adjs)
	return C.CString(string(b))
}

//export rulemma_adj_noun_pairs_json
func rulemma_adj_noun_pairs_json(h C.int64_t) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	b, _ := json.Marshal(lem.AdjNounPairs())
	return C.CString(string(b))
}

// rulemma_is_known_batch takes a UTF-8 JSON array of words (preserving empty strings
// and 1-to-1 item count) and returns a byte sequence of '1'/'0' flags of exact length len(words).
//
//export rulemma_is_known_batch
func rulemma_is_known_batch(h C.int64_t, payload *C.char, payloadLen C.int, outLen *C.int) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		return nil
	}
	if payloadLen <= 0 || payload == nil {
		if outLen != nil {
			*outLen = 0
		}
		return C.CString("")
	}
	raw := C.GoBytes(unsafe.Pointer(payload), payloadLen)
	var words []string
	if err := json.Unmarshal(raw, &words); err != nil {
		setErr(fmt.Errorf("is_known_batch json: %w", err))
		if outLen != nil {
			*outLen = 0
		}
		return nil
	}
	known := lem.IsKnownBatch(words)
	buf := make([]byte, len(known))
	for i, ok := range known {
		if ok {
			buf[i] = '1'
		} else {
			buf[i] = '0'
		}
	}
	if outLen != nil {
		*outLen = C.int(len(buf))
	}
	return C.CString(string(buf))
}

func decodeInflectOptionsC(optsJSON *C.char) (rulemma.InflectOptions, error) {
	if optsJSON == nil {
		return rulemma.InflectOptions{}, nil
	}
	raw := strings.TrimSpace(C.GoString(optsJSON))
	if raw == "" {
		return rulemma.InflectOptions{}, nil
	}
	var opts rulemma.InflectOptions
	if err := json.Unmarshal([]byte(raw), &opts); err != nil {
		return rulemma.InflectOptions{}, err
	}
	return opts, nil
}

// C-ABI v1 string arguments (*C.char) are NUL-terminated UTF-8 C strings and cannot carry embedded NUL bytes;
// language bindings must reject embedded NUL bytes before calling into C.
//
//export rulemma_inflect_ex
func rulemma_inflect_ex(h C.int64_t, word *C.char, targetCase *C.char, targetNumber *C.char, optsJSON *C.char, outOK *C.int) *C.char {
	if outOK != nil {
		*outOK = 0
	}
	lem := getLem(int64(h))
	if lem == nil {
		setErr(fmt.Errorf("invalid or closed rulemma handle"))
		return nil
	}
	opts, err := decodeInflectOptionsC(optsJSON)
	if err != nil {
		setErr(fmt.Errorf("inflect_ex opts json: %w", err))
		return nil
	}
	num := ""
	if targetNumber != nil {
		num = C.GoString(targetNumber)
	}
	res, ok := lem.InflectWithOptions(C.GoString(word), C.GoString(targetCase), num, opts)
	if outOK != nil {
		if ok {
			*outOK = 1
		} else {
			*outOK = 0
		}
	}
	return C.CString(res)
}

//export rulemma_inflect_phrase_ex
func rulemma_inflect_phrase_ex(h C.int64_t, phrase *C.char, targetCase *C.char, targetNumber *C.char, optsJSON *C.char, outOK *C.int) *C.char {
	if outOK != nil {
		*outOK = 0
	}
	lem := getLem(int64(h))
	if lem == nil {
		setErr(fmt.Errorf("invalid or closed rulemma handle"))
		return nil
	}
	opts, err := decodeInflectOptionsC(optsJSON)
	if err != nil {
		setErr(fmt.Errorf("inflect_phrase_ex opts json: %w", err))
		return nil
	}
	num := ""
	if targetNumber != nil {
		num = C.GoString(targetNumber)
	}
	res, ok := lem.InflectPhraseWithOptions(C.GoString(phrase), C.GoString(targetCase), num, opts)
	if outOK != nil {
		if ok {
			*outOK = 1
		} else {
			*outOK = 0
		}
	}
	return C.CString(res)
}

//export rulemma_agree_number_ex
func rulemma_agree_number_ex(h C.int64_t, n C.double, phrase *C.char, optsJSON *C.char) *C.char {
	lem := getLem(int64(h))
	if lem == nil {
		setErr(fmt.Errorf("invalid or closed rulemma handle"))
		return nil
	}
	opts, err := decodeInflectOptionsC(optsJSON)
	if err != nil {
		setErr(fmt.Errorf("agree_number_ex opts json: %w", err))
		return nil
	}
	return C.CString(lem.AgreeNumberWithOptions(float64(n), C.GoString(phrase), opts))
}

func decodeStringArrayJSONC(payload *C.char, payloadLen C.int, fnName string) ([]string, error) {
	if payloadLen < 0 {
		return nil, fmt.Errorf("%s: negative payload length", fnName)
	}
	if payload == nil || payloadLen == 0 {
		return nil, fmt.Errorf("%s: payload must be a JSON array of strings", fnName)
	}
	raw := C.GoBytes(unsafe.Pointer(payload), payloadLen)
	if !utf8.Valid(raw) {
		return nil, fmt.Errorf("%s: invalid UTF-8", fnName)
	}
	rawStr := string(raw)
	if hasLoneJSONSurrogate(rawStr) {
		return nil, fmt.Errorf("%s: lone UTF-16 surrogate in JSON", fnName)
	}
	// Do NOT call bytes.TrimSpace here: it strips non-JSON ASCII whitespace such as '\v' (0x0b).
	// json.NewDecoder accepts strictly RFC 8259 whitespace (' ', '\t', '\r', '\n').
	dec := json.NewDecoder(bytes.NewReader(raw))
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

func returnJSONBytesC(b []byte, outLen *C.int, fnName string) *C.char {
	if len(b) > math.MaxInt32 {
		if outLen != nil {
			*outLen = 0
		}
		setErr(fmt.Errorf("%s: serialized response size %d exceeds C.int limit", fnName, len(b)))
		return nil
	}
	if outLen != nil {
		*outLen = C.int(len(b))
	}
	return C.CString(string(b))
}

// rulemma_analyze_batch takes a UTF-8 JSON array of words and returns a UTF-8 JSON array of WordInfo
// objects in exact 1-to-1 order in a single CGO call.
//
//export rulemma_analyze_batch
func rulemma_analyze_batch(h C.int64_t, payload *C.char, payloadLen C.int, outLen *C.int) *C.char {
	if outLen != nil {
		*outLen = 0
	}
	lem := getLem(int64(h))
	if lem == nil {
		setErr(fmt.Errorf("invalid or closed rulemma handle"))
		return nil
	}
	words, err := decodeStringArrayJSONC(payload, payloadLen, "analyze_batch")
	if err != nil {
		setErr(err)
		return nil
	}
	res := lem.AnalyzeBatch(words)
	b, err := json.Marshal(res)
	if err != nil {
		setErr(err)
		return nil
	}
	return returnJSONBytesC(b, outLen, "analyze_batch")
}

// rulemma_word_candidates_batch takes a UTF-8 JSON array of words and returns a UTF-8 JSON array
// of candidate arrays in exact 1-to-1 order (empty [] for words with no candidates) in a single CGO call.
//
//export rulemma_word_candidates_batch
func rulemma_word_candidates_batch(h C.int64_t, payload *C.char, payloadLen C.int, outLen *C.int) *C.char {
	if outLen != nil {
		*outLen = 0
	}
	lem := getLem(int64(h))
	if lem == nil {
		setErr(fmt.Errorf("invalid or closed rulemma handle"))
		return nil
	}
	words, err := decodeStringArrayJSONC(payload, payloadLen, "word_candidates_batch")
	if err != nil {
		setErr(err)
		return nil
	}
	res := lem.WordCandidatesBatch(words)
	b, err := json.Marshal(res)
	if err != nil {
		setErr(err)
		return nil
	}
	return returnJSONBytesC(b, outLen, "word_candidates_batch")
}

// rulemma_adj_to_noun_batch takes a UTF-8 JSON array of words and returns a UTF-8 JSON array
// of {"noun":"...","matched":bool} entries in exact 1-to-1 order in a single CGO call.
//
//export rulemma_adj_to_noun_batch
func rulemma_adj_to_noun_batch(h C.int64_t, payload *C.char, payloadLen C.int, outLen *C.int) *C.char {
	if outLen != nil {
		*outLen = 0
	}
	lem := getLem(int64(h))
	if lem == nil {
		setErr(fmt.Errorf("invalid or closed rulemma handle"))
		return nil
	}
	words, err := decodeStringArrayJSONC(payload, payloadLen, "adj_to_noun_batch")
	if err != nil {
		setErr(err)
		return nil
	}
	res := lem.AdjToNounBatch(words)
	b, err := json.Marshal(res)
	if err != nil {
		setErr(err)
		return nil
	}
	return returnJSONBytesC(b, outLen, "adj_to_noun_batch")
}

func main() {}
