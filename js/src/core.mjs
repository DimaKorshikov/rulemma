/**
 * Core platform-neutral WebAssembly client for rulemma (browsers, Web Workers, Node.js, Deno, Bun).
 * Zero Node-specific imports so browser bundlers (Vite, esbuild, Webpack) require zero polyfills.
 */

export const CORE_TABLES = Object.freeze([
  "lemmas.tsv.gz",
  "adj_forms.tsv.gz",
  "types.tsv.gz",
  "adj_noun.tsv.gz",
  "overrides.tsv",
  "manifest.json",
]);

export const LAZY_TABLES = Object.freeze([
  "morph.tsv.gz",
  "alt_lemmas.tsv.gz",
  "paradigms.tsv.gz",
]);

export const ALL_TABLES = Object.freeze([...CORE_TABLES, ...LAZY_TABLES]);

// Realm-wide runtime registry shared across ESM, CommonJS, and browser entrypoints
// so dual-package imports never boot a second Go WASM instance and clobber handles.
const RUNTIME_KEY = Symbol.for("rulemma.wasm.runtime.v1");

function assertNotDetachedBuffer(buf, label) {
  if (!buf) return;
  if (buf.detached === true) {
    throw new TypeError(`${label} uses a detached ArrayBuffer`);
  }
  if (buf instanceof ArrayBuffer) {
    try {
      // ES2015+ spec: ArrayBuffer.prototype.slice always throws TypeError on detached buffers,
      // even on engines (e.g. Node.js 18) where ArrayBuffer.prototype.detached does not exist.
      ArrayBuffer.prototype.slice.call(buf, 0, 0);
    } catch {
      throw new TypeError(`${label} uses a detached ArrayBuffer`);
    }
  }
}

function toUint8Array(input, label) {
  if (input instanceof Uint8Array) {
    assertNotDetachedBuffer(input.buffer, label);
    return input;
  }
  if (input instanceof ArrayBuffer) {
    assertNotDetachedBuffer(input, label);
    try {
      return new Uint8Array(input);
    } catch (err) {
      throw new TypeError(`${label} could not be read as Uint8Array: ${err?.message ?? err}`);
    }
  }
  if (ArrayBuffer.isView(input)) {
    // DataView.prototype.buffer never throws on detached buffers; validate buffer BEFORE reading byteOffset/byteLength.
    assertNotDetachedBuffer(input.buffer, label);
    try {
      return new Uint8Array(input.buffer, input.byteOffset, input.byteLength);
    } catch (err) {
      throw new TypeError(`${label} could not be read as Uint8Array: ${err?.message ?? err}`);
    }
  }
  throw new TypeError(`${label} must be a Uint8Array, ArrayBuffer, or ArrayBufferView`);
}

function unwrapResp(rawJson, opName) {
  let parsed;
  try {
    parsed = JSON.parse(rawJson);
  } catch (err) {
    throw new Error(`rulemma WASM ${opName}: malformed JSON response: ${err?.message ?? err}`);
  }
  if (!parsed || !parsed.ok) {
    throw new Error(`rulemma WASM ${opName}: ${parsed?.error || "unknown error"}`);
  }
  return parsed.data;
}

/**
 * Boot the Go WASM runtime once per JS realm (process or Web Worker), shared across ESM and CJS.
 * @param {() => Promise<Uint8Array | ArrayBuffer>} loadWasmBytes
 * @param {() => Promise<void>} [ensureGoGlobal]
 */
export async function bootWasmRuntime(loadWasmBytes, ensureGoGlobal) {
  const existing = globalThis[RUNTIME_KEY];
  if (existing && !existing.exited) {
    return existing.promise;
  }

  const state = { exited: false, promise: null };
  globalThis[RUNTIME_KEY] = state;

  state.promise = (async () => {
    if (ensureGoGlobal) {
      await ensureGoGlobal();
    }
    const GoCtor = globalThis.Go;
    if (typeof GoCtor !== "function") {
      throw new Error(
        "globalThis.Go is not defined. Load rulemma/wasm_exec.js before calling createRuLemma() in a browser/Web Worker."
      );
    }
    const rawWasm = await loadWasmBytes();
    const wasmBytes = toUint8Array(rawWasm, "wasm");
    const go = new GoCtor();
    const { instance } = await WebAssembly.instantiate(wasmBytes, go.importObject);

    // go.run() blocks in Go's `select {}` and registers global rulemma* functions synchronously on startup.
    // On ANY exit (resolve or reject), mark this runtime state exited and clear the singleton slot
    // so stale instances cannot reuse handle IDs from a future restart.
    const exitPromise = go.run(instance);
    exitPromise.then(
      () => {
        state.exited = true;
        if (globalThis[RUNTIME_KEY] === state) {
          delete globalThis[RUNTIME_KEY];
        }
      },
      () => {
        state.exited = true;
        if (globalThis[RUNTIME_KEY] === state) {
          delete globalThis[RUNTIME_KEY];
        }
      }
    );

    const fnVersion = globalThis.rulemmaVersion;
    const fnCreate = globalThis.rulemmaCreate;
    const fnFree = globalThis.rulemmaFree;
    const fnLoadTable = globalThis.rulemmaLoadTableH;
    const fnWithOverridesMap = globalThis.rulemmaWithOverridesMapH;
    const fnWithOverridesBytes = globalThis.rulemmaWithOverridesBytesH;
    const fnCall = globalThis.rulemmaCallH;

    if (typeof fnCreate !== "function" || typeof fnCall !== "function") {
      throw new Error("rulemma WASM binary did not register v0.6 handle API (rulemmaCreate/rulemmaCallH)");
    }

    return {
      state,
      version: () => String(fnVersion()),
      create: (files, optsJson) =>
        unwrapResp(optsJson ? fnCreate(files, optsJson) : fnCreate(files), "create"),
      free: (handle) => unwrapResp(fnFree(handle), "free"),
      loadTable: (handle, name, bytes) =>
        unwrapResp(fnLoadTable(handle, name, toUint8Array(bytes, "bytes")), "loadTable"),
      withOverridesMap: (handle, entriesJson) =>
        unwrapResp(fnWithOverridesMap(handle, entriesJson), "withOverridesMap"),
      withOverridesBytes: (handle, blobs) =>
        unwrapResp(fnWithOverridesBytes(handle, blobs), "withOverridesBytes"),
      call: (handle, method, payload = "") =>
        unwrapResp(fnCall(handle, method, payload), method),
    };
  })().catch((err) => {
    state.exited = true;
    if (globalThis[RUNTIME_KEY] === state) {
      delete globalThis[RUNTIME_KEY];
    }
    throw err;
  });

  return state.promise;
}

/**
 * Normalize camelCase or snake_case JS KeyOptions into Go's exact wasmKeyOptionsJSON schema.
 */
export function serializeKeyOptions(options = {}, defaults = {}) {
  const opts = options || {};
  const semantic =
    opts.semantic !== undefined ? Boolean(opts.semantic) : Boolean(defaults.semantic ?? false);
  const rawProfile = opts.profile !== undefined ? String(opts.profile) : String(defaults.profile ?? "default");
  const profile = rawProfile.trim().toLowerCase() || "default";
  const isTech = profile === "technical";

  const pickBool = (camel, snake, fallback) => {
    if (opts[camel] !== undefined) return Boolean(opts[camel]);
    if (opts[snake] !== undefined) return Boolean(opts[snake]);
    return fallback;
  };
  const pickList = (camel, snake) => {
    const v = opts[camel] !== undefined ? opts[camel] : opts[snake];
    if (v === undefined || v === null) return undefined;
    return Array.from(v, (x) => String(x).trim()).filter(Boolean);
  };

  const defaultNormHomoglyphs =
    defaults.normalizeHomoglyphs !== undefined ? Boolean(defaults.normalizeHomoglyphs) : isTech;
  const defaultSplitNumUnit =
    defaults.splitNumberUnit !== undefined ? Boolean(defaults.splitNumberUnit) : isTech;

  const stopwords = pickList("stopwords", "stop_words");
  const keepWords = pickList("keepWords", "keep_words") ?? [];
  const excludeAdjToNoun = pickList("excludeAdjToNoun", "exclude_adj_to_noun") ?? [];

  return {
    semantic,
    profile,
    has_stopwords: stopwords !== undefined,
    stopwords: stopwords ?? [],
    normalize_homoglyphs: pickBool("normalizeHomoglyphs", "normalize_homoglyphs", defaultNormHomoglyphs),
    split_hyphens: pickBool("splitHyphens", "split_hyphens", false),
    split_number_unit: pickBool("splitNumberUnit", "split_number_unit", defaultSplitNumUnit),
    compact_codes: pickBool("compactCodes", "compact_codes", false),
    preserve_prep_bindings: pickBool("preservePrepBindings", "preserve_prep_bindings", false),
    bind_purpose_prep: pickBool("bindPurposePrep", "bind_purpose_prep", false),
    keep_words: keepWords,
    exclude_adj_to_noun: excludeAdjToNoun,
  };
}

export class RuLemma {
  #bridge;
  #handle;
  #closed = false;

  constructor(bridge, handle) {
    this.#bridge = bridge;
    this.#handle = handle;
  }

  #ensureOpen() {
    if (this.#closed) {
      throw new Error("RuLemma instance is closed");
    }
    if (this.#bridge.state && this.#bridge.state.exited) {
      throw new Error("RuLemma WASM runtime has exited; recreate instance");
    }
    return this.#handle;
  }

  get closed() {
    return this.#closed || Boolean(this.#bridge.state && this.#bridge.state.exited);
  }

  version() {
    this.#ensureOpen();
    return this.#bridge.version();
  }

  stats() {
    return this.#bridge.call(this.#ensureOpen(), "stats");
  }

  versionInfo() {
    return this.#bridge.call(this.#ensureOpen(), "version_info");
  }

  manifest() {
    return this.#bridge.call(this.#ensureOpen(), "manifest");
  }

  fingerprint(options = {}) {
    const hasCustom = options && Object.keys(options).length > 0;
    const payload = hasCustom ? JSON.stringify(serializeKeyOptions(options, { semantic: false, profile: "default" })) : "";
    return this.#bridge.call(this.#ensureOpen(), "fingerprint", payload);
  }

  loadTable(name, bytes) {
    return this.#bridge.loadTable(this.#ensureOpen(), String(name), toUint8Array(bytes, "bytes"));
  }

  async loadTableFromUrl(name, url) {
    const res = await fetch(url);
    if (!res.ok) {
      throw new Error(`Failed to fetch ${name} from ${url}: HTTP ${res.status}`);
    }
    const buf = new Uint8Array(await res.arrayBuffer());
    return this.loadTable(name, buf);
  }

  /**
   * Create a zero-copy layered RuLemma instance sharing base dictionaries with custom overrides.
   * Accepts either a plain map `{ word: lemma }`, a TSV / TSV.GZ Uint8Array, or an array of Uint8Array blobs.
   */
  withOverrides(overrides) {
    const h = this.#ensureOpen();
    if (overrides instanceof Uint8Array || overrides instanceof ArrayBuffer || ArrayBuffer.isView(overrides)) {
      const created = this.#bridge.withOverridesBytes(h, [toUint8Array(overrides, "overrides")]);
      return new RuLemma(this.#bridge, created.handle);
    }
    if (Array.isArray(overrides)) {
      const blobs = overrides.map((b, i) => toUint8Array(b, `overrides[${i}]`));
      const created = this.#bridge.withOverridesBytes(h, blobs);
      return new RuLemma(this.#bridge, created.handle);
    }
    if (overrides && typeof overrides === "object") {
      const entries = {};
      for (const [k, v] of Object.entries(overrides)) {
        entries[String(k)] = String(v);
      }
      const created = this.#bridge.withOverridesMap(h, JSON.stringify(entries));
      return new RuLemma(this.#bridge, created.handle);
    }
    throw new TypeError("overrides must be a { word: lemma } object, Uint8Array, or Uint8Array[]");
  }

  lookupWord(word) {
    return this.#bridge.call(this.#ensureOpen(), "word", String(word));
  }

  word(word) {
    return this.lookupWord(word).lemma;
  }

  isKnown(word) {
    return Boolean(this.#bridge.call(this.#ensureOpen(), "is_known", String(word)));
  }

  isKnownBatch(words) {
    const arr = Array.from(words, (w) => String(w));
    return this.#bridge.call(this.#ensureOpen(), "is_known_batch", JSON.stringify(arr));
  }

  normalizeHomoglyphs(text) {
    return this.#bridge.call(this.#ensureOpen(), "normalize_homoglyphs", String(text));
  }

  normalizeHomoglyphsBatch(texts) {
    const arr = Array.from(texts, (t) => String(t));
    return this.#bridge.call(this.#ensureOpen(), "normalize_homoglyphs_batch", JSON.stringify(arr));
  }

  lemmatize(text) {
    return this.#bridge.call(this.#ensureOpen(), "lemmatize", String(text));
  }

  lemmatizeBatch(texts) {
    const arr = Array.from(texts, (t) => String(t));
    return this.#bridge.call(this.#ensureOpen(), "lemmatize_batch", JSON.stringify(arr));
  }

  lemmaKey(text, options) {
    if (!options || Object.keys(options).length === 0) {
      return this.#bridge.call(this.#ensureOpen(), "lemma_key", String(text));
    }
    const cfg = serializeKeyOptions(options, { semantic: false, profile: "default" });
    cfg.semantic = false;
    return this.#bridge.call(this.#ensureOpen(), "key", JSON.stringify({ text: String(text), options: cfg }));
  }

  semanticKey(text, options) {
    if (!options || Object.keys(options).length === 0) {
      return this.#bridge.call(this.#ensureOpen(), "semantic_key", String(text));
    }
    const cfg = serializeKeyOptions(options, { semantic: true, profile: "default" });
    cfg.semantic = true;
    return this.#bridge.call(this.#ensureOpen(), "key", JSON.stringify({ text: String(text), options: cfg }));
  }

  key(text, options = {}) {
    const cfg = serializeKeyOptions(options, {
      semantic: true,
      profile: "technical",
      normalizeHomoglyphs: true,
      splitNumberUnit: true,
    });
    return this.#bridge.call(this.#ensureOpen(), "key", JSON.stringify({ text: String(text), options: cfg }));
  }

  keysBatch(texts, options = {}) {
    const arr = Array.from(texts, (t) => String(t));
    const cfg = serializeKeyOptions(options, {
      semantic: true,
      profile: "technical",
      normalizeHomoglyphs: true,
      splitNumberUnit: true,
    });
    return this.#bridge.call(this.#ensureOpen(), "keys_batch", JSON.stringify({ texts: arr, options: cfg }));
  }

  lemmatizeAll(texts, options = {}) {
    const arr = Array.from(texts, (t) => String(t));
    const cfg = serializeKeyOptions(options, { semantic: false, profile: "default" });
    return this.#bridge.call(this.#ensureOpen(), "lemmatize_all", JSON.stringify({ texts: arr, options: cfg }));
  }

  tokenizeTechnical(text, options) {
    let cfg = null;
    if (options && Object.keys(options).length > 0) {
      cfg = serializeKeyOptions(options, {
        semantic: false,
        profile: "technical",
        normalizeHomoglyphs: true,
        splitNumberUnit: true,
      });
    }
    return this.#bridge.call(
      this.#ensureOpen(),
      "tokenize_technical",
      JSON.stringify({ text: String(text), options: cfg })
    );
  }

  #prepareStrictStringBatch(words, fnName) {
    if (words == null || typeof words === "string" || typeof words[Symbol.iterator] !== "function") {
      throw new TypeError(`${fnName}: words must be an iterable of strings`);
    }
    const arr = [];
    let idx = 0;
    for (const w of words) {
      if (typeof w !== "string") {
        throw new TypeError(`${fnName}: element ${idx} must be a string`);
      }
      if (w.indexOf("\0") !== -1) {
        throw new RangeError(`${fnName}: element ${idx} must not contain NUL byte`);
      }
      if (typeof w.isWellFormed === "function") {
        if (!w.isWellFormed()) {
          throw new RangeError(`${fnName}: element ${idx} contains lone UTF-16 surrogate`);
        }
      } else {
        for (let i = 0; i < w.length; i++) {
          const code = w.charCodeAt(i);
          if (code >= 0xd800 && code <= 0xdbff) {
            const next = i + 1 < w.length ? w.charCodeAt(i + 1) : 0;
            if (next >= 0xdc00 && next <= 0xdfff) {
              i++;
              continue;
            }
            throw new RangeError(`${fnName}: element ${idx} contains lone UTF-16 surrogate`);
          }
          if (code >= 0xdc00 && code <= 0xdfff) {
            throw new RangeError(`${fnName}: element ${idx} contains lone UTF-16 surrogate`);
          }
        }
      }
      arr.push(w);
      idx++;
    }
    return arr;
  }

  analyze(word) {
    return this.#bridge.call(this.#ensureOpen(), "analyze", String(word));
  }

  analyzeBatch(words) {
    const arr = this.#prepareStrictStringBatch(words, "analyzeBatch");
    return this.#bridge.call(this.#ensureOpen(), "analyze_batch", JSON.stringify(arr));
  }

  wordCandidates(word) {
    const res = this.#bridge.call(this.#ensureOpen(), "word_candidates", String(word));
    return Array.isArray(res) ? res : [];
  }

  wordCandidatesBatch(words) {
    const arr = this.#prepareStrictStringBatch(words, "wordCandidatesBatch");
    const res = this.#bridge.call(this.#ensureOpen(), "word_candidates_batch", JSON.stringify(arr));
    return Array.isArray(res) ? res.map((c) => (Array.isArray(c) ? c : [])) : [];
  }

  adjToNoun(word) {
    return this.#bridge.call(this.#ensureOpen(), "adj_to_noun", String(word));
  }

  adjToNounBatch(words) {
    const arr = this.#prepareStrictStringBatch(words, "adjToNounBatch");
    return this.#bridge.call(this.#ensureOpen(), "adj_to_noun_batch", JSON.stringify(arr));
  }

  prepGoverns(prep, nextWord) {
    return Boolean(
      this.#bridge.call(
        this.#ensureOpen(),
        "prep_governs",
        JSON.stringify({ prep: String(prep), next_word: String(nextWord) })
      )
    );
  }

  inflect(word, targetCase, targetNumber = "", options = undefined) {
    let num = targetNumber;
    let opts = options;
    if (num && typeof num === "object") {
      opts = num;
      num = "";
    }
    const payload = { word: String(word), case: String(targetCase), number: String(num || "") };
    if (opts && typeof opts === "object") {
      if (opts.lemma) payload.lemma = String(opts.lemma);
      if (opts.gender) payload.gender = String(opts.gender);
    }
    return this.#bridge.call(this.#ensureOpen(), "inflect", JSON.stringify(payload));
  }

  inflectAdj(adj, targetCase, gender, number, animate = false) {
    return this.#bridge.call(
      this.#ensureOpen(),
      "inflect_adj",
      JSON.stringify({
        adj: String(adj),
        case: String(targetCase),
        gender: String(gender),
        number: String(number),
        animate: Boolean(animate),
      })
    );
  }

  inflectPhrase(phrase, targetCase, targetNumber = "", options = undefined) {
    let num = targetNumber;
    let opts = options;
    if (num && typeof num === "object") {
      opts = num;
      num = "";
    }
    const payload = { phrase: String(phrase), case: String(targetCase), number: String(num || "") };
    if (opts && typeof opts === "object") {
      if (opts.lemma) payload.lemma = String(opts.lemma);
      if (opts.gender) payload.gender = String(opts.gender);
    }
    return this.#bridge.call(this.#ensureOpen(), "inflect_phrase", JSON.stringify(payload));
  }

  allForms(word) {
    return this.#bridge.call(this.#ensureOpen(), "all_forms", String(word));
  }

  agreeNumber(n, phrase, options = undefined) {
    const payload = { n: Number(n), phrase: String(phrase) };
    if (options && typeof options === "object") {
      if (options.lemma) payload.lemma = String(options.lemma);
      if (options.gender) payload.gender = String(options.gender);
    }
    return this.#bridge.call(this.#ensureOpen(), "agree_number", JSON.stringify(payload));
  }

  agreeAdjective(adj, productType) {
    return this.#bridge.call(
      this.#ensureOpen(),
      "agree_adjective",
      JSON.stringify({ adj: String(adj), product_type: String(productType) })
    );
  }

  typeGram(typeName) {
    return this.#bridge.call(this.#ensureOpen(), "type_gram", String(typeName));
  }

  preposition(prep, nextWord) {
    return this.#bridge.call(
      this.#ensureOpen(),
      "preposition",
      JSON.stringify({ prep: String(prep), next_word: String(nextWord) })
    );
  }

  buildSeoName(baseName, productType, keywords, maxLen = 100) {
    const kws = Array.from(keywords, (k) => String(k));
    return this.#bridge.call(
      this.#ensureOpen(),
      "build_seo_name",
      JSON.stringify({
        base_name: String(baseName),
        product_type: String(productType),
        keywords: kws,
        max_len: Number(maxLen),
      })
    );
  }

  close() {
    if (this.#closed) {
      return;
    }
    this.#closed = true;
    if (this.#bridge.state && this.#bridge.state.exited) {
      return;
    }
    try {
      this.#bridge.free(this.#handle);
    } catch {
      // Ignore already-freed handles during shutdown
    }
  }
}

if (typeof Symbol !== "undefined" && typeof Symbol.dispose === "symbol") {
  RuLemma.prototype[Symbol.dispose] = RuLemma.prototype.close;
}

export function resolveTableList(tablesOpt, defaultPreset) {
  const val = tablesOpt ?? defaultPreset;
  if (val === "core") return [...CORE_TABLES];
  if (val === "full") return [...ALL_TABLES];
  if (Array.isArray(val)) return val.map((x) => String(x));
  throw new TypeError(`tables must be "core", "full", or string[]`);
}

export function applyCreateOptionsAndOverrides(bridge, files, options = {}) {
  const normalizedFiles = {};
  for (const [k, v] of Object.entries(files)) {
    normalizedFiles[k] = toUint8Array(v, `files[${k}]`);
  }
  const createOpts = {};
  if (options.preloadAll) createOpts.preload_all = true;
  if (options.disableSuffixFallback) createOpts.disable_suffix_fallback = true;
  const optsJson = Object.keys(createOpts).length > 0 ? JSON.stringify(createOpts) : "";
  const created = bridge.create(normalizedFiles, optsJson);
  const base = new RuLemma(bridge, created.handle);
  if (!options.overrides) {
    return base;
  }
  try {
    const layered = base.withOverrides(options.overrides);
    base.close();
    return layered;
  } catch (err) {
    base.close();
    throw err;
  }
}
