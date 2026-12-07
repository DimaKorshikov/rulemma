export type KeyProfile = "default" | "technical";
export type TablePreset = "core" | "full";
export type CoreTableName =
  | "lemmas.tsv.gz"
  | "adj_forms.tsv.gz"
  | "types.tsv.gz"
  | "adj_noun.tsv.gz"
  | "overrides.tsv"
  | "manifest.json";
export type LazyTableName = "morph.tsv.gz" | "alt_lemmas.tsv.gz" | "paradigms.tsv.gz";
export type TableName = CoreTableName | LazyTableName;
export type ByteInput = Uint8Array | ArrayBuffer | ArrayBufferView;

export type GrammaticalCase = "nomn" | "gent" | "datv" | "accs" | "ablt" | "loct";
export type GrammaticalNumber = "sing" | "plur" | "";
export type Gender = "masc" | "femn" | "neut" | "";

export interface TokenizerOptions {
  normalizeHomoglyphs?: boolean;
  normalize_homoglyphs?: boolean;
  splitHyphens?: boolean;
  split_hyphens?: boolean;
  splitNumberUnit?: boolean;
  split_number_unit?: boolean;
  compactCodes?: boolean;
  compact_codes?: boolean;
}

export interface KeyOptions extends TokenizerOptions {
  semantic?: boolean;
  profile?: KeyProfile;
  stopwords?: Iterable<string>;
  stop_words?: Iterable<string>;
  preservePrepBindings?: boolean;
  preserve_prep_bindings?: boolean;
  bindPurposePrep?: boolean;
  bind_purpose_prep?: boolean;
  keepWords?: Iterable<string>;
  keep_words?: Iterable<string>;
  excludeAdjToNoun?: Iterable<string>;
  exclude_adj_to_noun?: Iterable<string>;
}

export interface CreateRuLemmaOptions {
  /** Path, URL, or raw bytes of rulemma-thin.wasm (optional in Node.js; defaults to bundled WASM). */
  wasm?: ByteInput | string | URL;
  /** URL of rulemma-thin.wasm (browser convenience alias for wasm). */
  wasmUrl?: string | URL;
  /** Custom path to Go's wasm_exec.js (Node.js only; defaults to bundled wasm/wasm_exec.js). */
  wasmExecPath?: string;
  /** Local directory path or HTTP base URL containing data/*.tsv.gz files. */
  dataDir?: string | URL;
  /** HTTP base URL containing data/*.tsv.gz files (browser convenience alias for dataDir). */
  dataBaseUrl?: string | URL;
  /** Explicit map of filename -> raw bytes (bypasses filesystem and fetch). */
  files?: Record<string, ByteInput>;
  /** Which dictionary tables to load initially ("full" by default in Node.js, "core" in browsers). */
  tables?: TablePreset | readonly TableName[];
  /** Custom overrides layered zero-copy over base dictionaries ({ word: lemma } map or TSV/TSV.GZ bytes). */
  overrides?: Record<string, string> | ByteInput | readonly ByteInput[];
  /** Eagerly unpack morph/alt_lemmas/paradigms tables during initialization instead of lazily on first use. */
  preloadAll?: boolean;
  /** Disable heuristic suffix fallback for unseen Cyrillic OOV words. */
  disableSuffixFallback?: boolean;
}

export interface LemmatizerStats {
  Lemmas: number;
  Types: number;
  AdjForms: number;
  AdjNoun: number;
  Overrides: number;
  Morph: number;
  AltLemmas: number;
  Paradigms: number;
  ParadigmWords: number;
}

export interface VersionInfo {
  version: string;
  abi_version: number;
  dict_version: string;
  dict_schema_version: number;
  dict_sha256: string;
  overrides_paths: string[];
  overrides_sha256: string;
  overrides_count: number;
  suffix_fallback: boolean;
}

export interface DictManifest {
  schema_version: number;
  dict_version: string;
  engine_min_version: string;
  files: Record<string, string>;
  counts: Record<string, number>;
  sha256: Record<string, string>;
}

export interface WordLookup {
  lemma: string;
  source: "override" | "dict" | "rule" | "oov" | string;
}

export interface TechToken {
  text: string;
  is_tech: boolean;
  is_num: boolean;
}

export interface Candidate {
  lemma: string;
  pos: string;
  cases?: string[];
  gender?: string;
  number?: string;
}

export interface WordInfo {
  word: string;
  lemma: string;
  source: string;
  in_vocab?: boolean;
  known: boolean;
  inferred?: boolean;
  pos: string;
  gender?: string;
  number?: string;
  cases?: string[];
  animacy?: string;
  pltm?: boolean;
  sgtm?: boolean;
  fixd?: boolean;
  has_noun?: boolean;
  has_nomn_noun?: boolean;
  has_yo?: boolean;
  yo_ambiguous?: boolean;
  is_homonym?: boolean;
  candidates?: Candidate[];
}

export interface InflectOptions {
  lemma?: string;
  gender?: Gender;
}

export interface InflectResult {
  result: string;
  changed: boolean;
}

export interface TypeGramResult {
  gender: Gender;
  number: GrammaticalNumber;
  ok: boolean;
}

export interface SeoNameResult {
  seo_name: string;
  added: number;
  agreed: number;
}

export declare const CORE_TABLES: readonly CoreTableName[];
export declare const LAZY_TABLES: readonly LazyTableName[];
export declare const ALL_TABLES: readonly TableName[];

export interface AdjToNounResult {
  noun: string;
  matched: boolean;
}

export declare class RuLemma {
  readonly closed: boolean;
  version(): string;
  stats(): LemmatizerStats;
  versionInfo(): VersionInfo;
  manifest(): DictManifest | null;
  fingerprint(options?: KeyOptions): string;
  loadTable(name: TableName, bytes: ByteInput): LemmatizerStats;
  loadTableFromUrl(name: TableName, url: string | URL): Promise<LemmatizerStats>;
  withOverrides(overrides: Record<string, string> | ByteInput | readonly ByteInput[]): RuLemma;
  lookupWord(word: string): WordLookup;
  word(word: string): string;
  isKnown(word: string): boolean;
  isKnownBatch(words: Iterable<string>): boolean[];
  normalizeHomoglyphs(text: string): string;
  normalizeHomoglyphsBatch(texts: Iterable<string>): string[];
  lemmatize(text: string): string;
  lemmatizeBatch(texts: Iterable<string>): string[];
  lemmaKey(text: string, options?: KeyOptions): string;
  semanticKey(text: string, options?: KeyOptions): string;
  key(text: string, options?: KeyOptions): string;
  keysBatch(texts: Iterable<string>, options?: KeyOptions): string[];
  lemmatizeAll(texts: Iterable<string>, options?: KeyOptions): Array<[string, string, string]>;
  tokenizeTechnical(text: string, options?: TokenizerOptions): TechToken[];
  analyze(word: string): WordInfo;
  analyzeBatch(words: Iterable<string>): WordInfo[];
  wordCandidates(word: string): Candidate[];
  wordCandidatesBatch(words: Iterable<string>): Candidate[][];
  adjToNoun(word: string): AdjToNounResult;
  adjToNounBatch(words: Iterable<string>): AdjToNounResult[];
  prepGoverns(prep: string, nextWord: string): boolean;
  inflect(
    word: string,
    targetCase: GrammaticalCase,
    targetNumber?: GrammaticalNumber | InflectOptions,
    options?: InflectOptions
  ): InflectResult;
  inflectAdj(
    adj: string,
    targetCase: GrammaticalCase,
    gender: Gender,
    number: "sing" | "plur",
    animate?: boolean
  ): InflectResult;
  inflectPhrase(
    phrase: string,
    targetCase: GrammaticalCase,
    targetNumber?: GrammaticalNumber | InflectOptions,
    options?: InflectOptions
  ): InflectResult;
  allForms(word: string): string[];
  agreeNumber(n: number, phrase: string, options?: InflectOptions): string;
  agreeAdjective(adj: string, productType: string): InflectResult;
  typeGram(typeName: string): TypeGramResult;
  preposition(prep: string, nextWord: string): string;
  buildSeoName(baseName: string, productType: string, keywords: Iterable<string>, maxLen?: number): SeoNameResult;
  close(): void;
}

export declare function createRuLemma(options?: CreateRuLemmaOptions): Promise<RuLemma>;
