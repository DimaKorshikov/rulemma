import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import zlib from "node:zlib";

import { ALL_TABLES, CORE_TABLES, createRuLemma } from "../dist/index.mjs";
import { createRuLemma as createRuLemmaBrowser } from "../dist/browser.mjs";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const JS_DIR = path.resolve(__dirname, "..");
const REPO_ROOT = path.resolve(JS_DIR, "..");
const require = createRequire(import.meta.url);

function loadTsv(relPath) {
  const txt = fs.readFileSync(path.join(REPO_ROOT, relPath), "utf8");
  return txt
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter((l) => l && !l.startsWith("#"))
    .map((l) => l.split("\t"));
}

test("100% parity on golden_lemmas.tsv and golden_modern_ru.tsv", async () => {
  const lem = await createRuLemma();
  try {
    const goldenLemmas = loadTsv("tests/golden/golden_lemmas.tsv");
    assert.ok(goldenLemmas.length > 900, `expected >900 golden lemmas, got ${goldenLemmas.length}`);
    for (const [word, expected] of goldenLemmas) {
      assert.equal(lem.word(word), expected, `golden_lemmas mismatch for ${word}`);
    }

    const goldenModern = loadTsv("tests/golden/golden_modern_ru.tsv");
    assert.ok(goldenModern.length > 350, `expected >350 modern lemmas, got ${goldenModern.length}`);
    for (const [word, expected] of goldenModern) {
      assert.equal(lem.word(word), expected, `golden_modern_ru mismatch for ${word}`);
    }
  } finally {
    lem.close();
  }
});

test("100% parity on golden_ecommerce.tsv and golden_contrastive_pairs.tsv", async () => {
  const lem = await createRuLemma();
  try {
    const ecomRows = loadTsv("tests/golden/golden_ecommerce.tsv");
    for (const row of ecomRows) {
      const [kind, inputA, inputB, expected] = row;
      if (kind === "lemmatize") {
        assert.equal(lem.lemmatize(inputA), expected, `lemmatize: ${inputA}`);
      } else if (kind === "lemma_key") {
        assert.equal(lem.lemmaKey(inputA), expected, `lemma_key: ${inputA}`);
      } else if (kind === "semantic_key") {
        assert.equal(lem.semanticKey(inputA), expected, `semantic_key: ${inputA}`);
      } else if (kind === "semantic_key_eq") {
        assert.equal(lem.semanticKey(inputA), lem.semanticKey(inputB), `eq: ${inputA} vs ${inputB}`);
      } else if (kind === "semantic_key_neq") {
        assert.notEqual(lem.semanticKey(inputA), lem.semanticKey(inputB), `neq: ${inputA} vs ${inputB}`);
      } else if (kind === "agree_adjective") {
        assert.equal(lem.agreeAdjective(inputA, inputB).result, expected, `agree_adj: ${inputA} + ${inputB}`);
      }
    }

    // Verify golden_contrastive_pairs.tsv with the same strict criteria as tests/test_python.py
    const contrastiveRows = loadTsv("tests/golden/golden_contrastive_pairs.tsv");
    const equivPairs = contrastiveRows.filter((r) => r[0] === "equiv");
    const diffPairs = contrastiveRows.filter((r) => r[0] === "diff");
    assert.equal(equivPairs.length, 25, `expected 25 equiv pairs, got ${equivPairs.length}`);
    assert.equal(diffPairs.length, 25, `expected 25 diff pairs, got ${diffPairs.length}`);

    const techOpts = { semantic: true, profile: "technical", splitHyphens: true, compactCodes: true };
    const bindOpts = { ...techOpts, preservePrepBindings: true };
    const strictOpts = { ...bindOpts, bindPurposePrep: true };
    const tpTech = equivPairs.filter(([, , a, b]) => lem.key(a, techOpts) === lem.key(b, techOpts)).length;
    const fpSem = diffPairs.filter(([, , a, b]) => lem.semanticKey(a) === lem.semanticKey(b)).length;
    const fpBind = diffPairs.filter(([, , a, b]) => lem.key(a, bindOpts) === lem.key(b, bindOpts)).length;
    const fpStrict = diffPairs.filter(([, , a, b]) => lem.key(a, strictOpts) === lem.key(b, strictOpts)).length;
    assert.ok(tpTech >= 20, `expected >=20 contrastive equiv matches, got ${tpTech}`);
    assert.ok(fpBind < fpSem, `expected preservePrepBindings to reduce FP (${fpBind} < ${fpSem})`);
    assert.ok(fpStrict < fpBind, `expected bindPurposePrep to reduce FP further (${fpStrict} < ${fpBind})`);
    assert.ok(fpStrict <= 8, `expected <=8 strict FP, got ${fpStrict}`);
    assert.notEqual(
      lem.key("зеркальный пластик", { keepWords: ["пластик"] }),
      lem.key("пластиковое зеркало", { keepWords: ["пластик"] })
    );

    // Technical profile, batches, and contrastive checks
    assert.equal(
      lem.key("двигатель 3000об", { profile: "technical", semantic: true }),
      lem.key("двигатель 3000 об", { profile: "technical", semantic: true })
    );
    assert.equal(
      lem.key("блок питания 24в 2а", { profile: "technical", semantic: true }),
      lem.key("блок питания 24 в 2 а", { profile: "technical", semantic: true })
    );
    assert.notEqual(
      lem.key("кофе без сахара с молоком", { profile: "technical", preservePrepBindings: true }),
      lem.key("кофе с сахаром без молока", { profile: "technical", preservePrepBindings: true })
    );
    assert.notEqual(
      lem.key("пластиковые окна", { profile: "technical", bindPurposePrep: true }),
      lem.key("пластик для окон", { profile: "technical", bindPurposePrep: true })
    );
  } finally {
    lem.close();
  }
});

test("full API coverage: morphology, inflection, agreement, batches, homoglyphs, SEO", async () => {
  const lem = await createRuLemma();
  try {
    // Word lookup & known batch
    const lk = lem.lookupWord("кроссовками");
    assert.equal(lk.lemma, "кроссовок");
    assert.equal(lk.source, "dict");
    assert.equal(lem.isKnown("кроссовками"), true);
    assert.equal(lem.isKnown("абвгдейка123"), false);
    assert.deepEqual(lem.isKnownBatch(["кроссовками", "абвгдейка123", "столы"]), [true, false, true]);

    // Homoglyphs
    assert.equal(lem.normalizeHomoglyphs("cм 50"), "см 50");
    assert.deepEqual(lem.normalizeHomoglyphsBatch(["cм", "кaбель"]), ["см", "кабель"]);

    // Batch lemmatize, keysBatch, lemmatizeAll
    const qs = ["зимние куртки женские", "купить деревянный стол"];
    assert.deepEqual(lem.lemmatizeBatch(qs), ["зимний куртка женский", "купить деревянный стол"]);
    assert.deepEqual(lem.keysBatch(qs, { semantic: true, profile: "default" }), [
      "женщина зима куртка",
      "дерево стол",
    ]);
    assert.deepEqual(lem.keysBatch(qs, { semantic: false, profile: "default" }), [
      "женский зимний куртка",
      "деревянный стол",
    ]);
    const all3 = lem.lemmatizeAll(qs);
    assert.equal(all3.length, 2);
    assert.deepEqual(all3[1], ["купить деревянный стол", "деревянный стол", "дерево стол"]);

    // Tokenize technical
    const toks = lem.tokenizeTechnical("кабель 3х2,5 мм 12 В");
    assert.ok(toks.some((t) => t.text === "3x2.5" && t.is_tech));
    assert.ok(toks.some((t) => t.text === "в" && t.is_tech));

    // Analyze, candidates, prepGoverns
    const info = lem.analyze("пил");
    assert.equal(info.known, true);
    assert.equal(info.is_homonym, true);
    assert.ok(lem.wordCandidates("пил").length >= 2);
    assert.equal(lem.prepGoverns("без", "сахара"), true);
    assert.equal(lem.prepGoverns("без", "сахаром"), false);

    // Inflect, InflectAdj, InflectPhrase, AllForms, AgreeNumber, AgreeAdjective, TypeGram, Preposition, SEO
    assert.equal(lem.inflect("машина", "gent").result, "машины");
    assert.equal(lem.inflectAdj("синий", "gent", "femn", "sing").result, "синей");
    assert.equal(lem.inflectPhrase("подставка для турки", "accs").result, "подставку для турки");
    assert.equal(lem.inflectPhrase("цветы поштучно", "accs").result, "цветы поштучно");
    assert.equal(lem.inflectPhrase("лава-лампа", "accs").result, "лава-лампу");
    assert.equal(lem.inflect("шуруповёрт", "gent", "plur").result, "шуруповёртов");
    assert.equal(lem.inflect("флягодержатель", "gent", "plur").result, "флягодержателей");
    assert.equal(lem.inflectPhrase("авто палатка", "gent", "plur").result, "авто палаток");
    assert.equal(lem.lemmatize("нож из нержавеющей стали"), "нож из нержавеющий сталь");
    assert.equal(lem.semanticKey("кухонный нож стальной"), lem.semanticKey("нож для кухни из стали"));
    assert.equal(lem.word("стали"), "стать");
    assert.ok(lem.allForms("дом").includes("домов"));
    assert.equal(lem.agreeNumber(5, "cd-проигрыватель"), "5 cd-проигрывателей");
    assert.equal(lem.agreeNumber(2, "фитнес-браслет"), "2 фитнес-браслета");
    assert.equal(lem.agreeNumber(3, "биоурна"), "3 биоурны");
    assert.equal(lem.agreeAdjective("оцинкованный", "Маркер-краска").result, "оцинкованный");
    assert.equal(lem.agreeAdjective("черный", "Нож-шинковка").result, "чёрный");
    assert.deepEqual(lem.typeGram("кофемашина"), { gender: "femn", number: "sing", ok: true });
    assert.equal(lem.preposition("в", "вторник"), "во");
    const seo = lem.buildSeoName("Сумка кожаная", "Сумка", ["синий", "женский", "кожаный"], 100);
    assert.equal(seo.seo_name, "Сумка кожаная, синяя, женская");
    assert.equal(seo.added, 2);
    assert.equal(seo.agreed, 2);
  } finally {
    lem.close();
  }
});

test("bit-exact VersionInfo & Fingerprint parity with Go CLI", async () => {
  const cliBin = path.join(REPO_ROOT, "bin", "rulemma");
  if (!fs.existsSync(cliBin)) {
    return; // skipped only when CLI binary hasn't been built separately
  }
  const cliInfo = JSON.parse(
    execFileSync(cliBin, ["info", "--data", path.join(REPO_ROOT, "data"), "--json", "--no-preload"], {
      encoding: "utf8",
    })
  );
  const cliTechInfo = JSON.parse(
    execFileSync(
      cliBin,
      [
        "info",
        "--data",
        path.join(REPO_ROOT, "data"),
        "--json",
        "--no-preload",
        "--opts-json",
        JSON.stringify({
          semantic: true,
          profile: "technical",
          normalize_homoglyphs: true,
          split_number_unit: true,
          compact_codes: true,
        }),
      ],
      { encoding: "utf8" }
    )
  );

  const lem = await createRuLemma();
  try {
    const vi = lem.versionInfo();
    const cliVi = cliInfo.version_info;
    assert.equal(vi.version, cliVi.version);
    assert.equal(vi.abi_version, cliVi.abi_version);
    assert.equal(vi.dict_version, cliVi.dict_version);
    assert.equal(vi.dict_sha256, cliVi.dict_sha256);
    assert.equal(vi.overrides_sha256, cliVi.overrides_sha256);
    assert.equal(lem.fingerprint(), cliInfo.fingerprint);
    assert.equal(
      lem.fingerprint({ semantic: true, profile: "technical", compactCodes: true }),
      cliTechInfo.fingerprint
    );
  } finally {
    lem.close();
  }
});

test("multi-instance handles, zero-copy withOverrides (map, TSV, gzip), and close isolation", async () => {
  const [a, b] = await Promise.all([createRuLemma(), createRuLemma({ overrides: { битой: "бита" } })]);
  assert.notEqual(a.word("битой"), b.word("битой"));
  assert.equal(b.word("битой"), "бита");

  const c = a.withOverrides({ "супербренд": "супербренд", "квазитокен": "квазилемма" });
  const tsvBytes = Buffer.from("# comment\nтестбренд\tтестбренд\n", "utf8");
  const gzBytes = zlib.gzipSync(Buffer.from("гзбренд\tгзбренд\n", "utf8"));
  const d = c.withOverrides([tsvBytes, gzBytes]);

  assert.equal(a.word("квазитокен"), "квазитокен");
  assert.equal(c.word("квазитокен"), "квазилемма");
  assert.equal(d.word("тестбренд"), "тестбренд");
  assert.equal(d.word("гзбренд"), "гзбренд");
  assert.notEqual(a.fingerprint(), c.fingerprint());
  assert.notEqual(c.fingerprint(), d.fingerprint());

  // Closing child does not affect parent or siblings
  d.close();
  assert.equal(d.closed, true);
  assert.throws(() => d.word("дом"), /closed/i);
  d.close(); // idempotent

  assert.equal(c.word("квазитокен"), "квазилемма");
  assert.equal(a.word("кроссовками"), "кроссовок");
  c.close();
  b.close();
  a.close();
});

test("lazy table loading (tables: 'core' -> loadTable)", async () => {
  const lem = await createRuLemma({ tables: "core" });
  try {
    assert.equal(lem.word("кроссовками"), "кроссовок");
    assert.equal(lem.stats().ParadigmWords, 0);
    const morphBytes = fs.readFileSync(path.join(JS_DIR, "data", "morph.tsv.gz"));
    const altBytes = fs.readFileSync(path.join(JS_DIR, "data", "alt_lemmas.tsv.gz"));
    const parBytes = fs.readFileSync(path.join(JS_DIR, "data", "paradigms.tsv.gz"));
    lem.loadTable("morph.tsv.gz", morphBytes);
    lem.loadTable("alt_lemmas.tsv.gz", altBytes);
    const st = lem.loadTable("paradigms.tsv.gz", parBytes);
    assert.ok(st.ParadigmWords > 40000);
    assert.equal(lem.inflect("машина", "gent").result, "машины");
  } finally {
    lem.close();
  }
});

test("CommonJS require() + ESM simultaneous isolation (no dual-package clobbering) & browser entrypoint", async () => {
  const cjs = require("../dist/index.cjs");
  const lemEsm = await createRuLemma({ overrides: { стол: "шкаф" } });
  const lemCjs = await cjs.createRuLemma({ overrides: { стол: "тумба" } });
  try {
    assert.equal(lemEsm.word("стол"), "шкаф");
    assert.equal(lemCjs.word("стол"), "тумба");
    assert.equal(lemCjs.word("коуши"), "коуш");
    assert.equal(lemCjs.semanticKey("купить деревянный стол"), "дерево тумба");
    // Closing CJS instance must keep ESM instance alive and intact
    lemCjs.close();
    assert.equal(lemEsm.word("стол"), "шкаф");
  } finally {
    lemCjs.close();
    lemEsm.close();
  }

  // Exercise browser entrypoint with explicit byte buffers (no fetch needed)
  const wasmBytes = fs.readFileSync(path.join(JS_DIR, "wasm", "rulemma-thin.wasm"));
  const files = {};
  for (const name of CORE_TABLES) {
    files[name] = fs.readFileSync(path.join(JS_DIR, "data", name));
  }
  const lemBrowser = await createRuLemmaBrowser({ wasm: wasmBytes, files });
  try {
    assert.equal(lemBrowser.word("левел"), "левел");
    assert.equal(ALL_TABLES.length, 9);
  } finally {
    lemBrowser.close();
  }
});

test("audit P0/P1 regressions: detached ArrayBuffer survival, TS parity, bad option rejection", async () => {
  const lem = await createRuLemma();
  try {
    // P1-5: wordCandidates("") returns empty array [], never null
    assert.deepEqual(lem.wordCandidates(""), []);
    // P1-5: key(..., { profile: "default" }) keeps Python parity (splitNumberUnit=true, normalizeHomoglyphs=true)
    assert.equal(lem.key("кабель 5см", { profile: "default" }), "5 кабель см");

    // P0-3 & Pass2 P1-1: detached ArrayBuffer / Uint8Array / DataView must not crash WASM or wipe tables,
    // even on JS engines without ArrayBuffer.prototype.detached (e.g. Node.js 18).
    lem.analyze("стол");
    const morphBefore = lem.stats().Morph;
    assert.ok(morphBefore > 100000, `expected loaded morph table, got ${morphBefore}`);

    const ab1 = new ArrayBuffer(16);
    const u8View = new Uint8Array(ab1);
    structuredClone(ab1, { transfer: [ab1] });
    assert.throws(() => lem.loadTable("morph.tsv.gz", ab1), /detached/i);

    const ab2 = new ArrayBuffer(16);
    const dvView = new DataView(ab2);
    structuredClone(ab2, { transfer: [ab2] });

    // Direct raw WASM bridge call with a real LIVE handle (not a stale id!) must return ok:false without throwing or wiping morph
    const rawFiles = {};
    for (const name of [...CORE_TABLES, "morph.tsv.gz"]) {
      rawFiles[name] = new Uint8Array(fs.readFileSync(path.join(JS_DIR, "data", name)));
    }
    const createdRaw = JSON.parse(globalThis.rulemmaCreate(rawFiles));
    assert.equal(createdRaw.ok, true);
    const liveHandle = createdRaw.data.handle;
    assert.ok(Number.isInteger(liveHandle) && liveHandle > 0);
    // Warm up morph on raw handle and check its count
    JSON.parse(globalThis.rulemmaCallH(liveHandle, "analyze", "стол"));
    const rawMorphBefore = JSON.parse(globalThis.rulemmaCallH(liveHandle, "stats", "")).data.Morph;
    assert.ok(rawMorphBefore > 100000);

    const detachedDesc = Object.getOwnPropertyDescriptor(ArrayBuffer.prototype, "detached");
    try {
      if (detachedDesc && detachedDesc.configurable) {
        delete ArrayBuffer.prototype.detached;
      }
      // JS wrapper must reject detached Uint8Array & DataView even without ArrayBuffer.prototype.detached
      assert.throws(() => lem.loadTable("morph.tsv", u8View), /detached/i);
      assert.throws(() => lem.loadTable("morph.tsv", dvView), /detached/i);

      // Direct raw WASM bridge calls with LIVE handle must return ok:false without throwing or wiping morph
      const rawU8Resp = JSON.parse(globalThis.rulemmaLoadTableH(liveHandle, "morph.tsv", u8View));
      assert.equal(rawU8Resp.ok, false);
      assert.doesNotMatch(rawU8Resp.error || "", /invalid handle/i);

      const rawDvResp = JSON.parse(globalThis.rulemmaLoadTableH(liveHandle, "morph.tsv", dvView));
      assert.equal(rawDvResp.ok, false);
      assert.doesNotMatch(rawDvResp.error || "", /invalid handle/i);
    } finally {
      if (detachedDesc && detachedDesc.configurable) {
        Object.defineProperty(ArrayBuffer.prototype, "detached", detachedDesc);
      }
      const rawMorphAfter = JSON.parse(globalThis.rulemmaCallH(liveHandle, "stats", "")).data.Morph;
      globalThis.rulemmaFree(liveHandle);
      assert.equal(rawMorphAfter, rawMorphBefore);
    }
    // Morph table must remain intact and WASM runtime alive
    assert.equal(lem.stats().Morph, morphBefore);
    assert.equal(lem.word("кроссовками"), "кроссовок");

    // Pass2 P1-6: HTTP(S) dataBaseUrl with query params must preserve pathname AND query string (ESM, CJS, Browser)
    const cjs = require("../dist/index.cjs");
    const origFetch = globalThis.fetch;
    const requestedUrls = [];
    globalThis.fetch = async (url) => {
      const s = url instanceof URL ? url.href : String(url);
      requestedUrls.push(s);
      const parsed = new URL(s);
      const fname = path.basename(parsed.pathname);
      const localPath = fname.endsWith(".wasm")
        ? path.join(JS_DIR, "wasm", fname)
        : path.join(JS_DIR, "data", fname);
      const bytes = fs.readFileSync(localPath);
      return { ok: true, status: 200, arrayBuffer: async () => bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength) };
    };
    try {
      const lemUrl = await createRuLemma({
        tables: "core",
        dataBaseUrl: new URL("https://testing.invalid/dict?token=sample"),
      });
      lemUrl.close();
      assert.ok(
        requestedUrls.includes("https://testing.invalid/dict/lemmas.tsv.gz?token=sample"),
        `expected ESM /dict/lemmas.tsv.gz?token=sample in ${JSON.stringify(requestedUrls)}`
      );

      requestedUrls.length = 0;
      const lemCjsUrl = await cjs.createRuLemma({
        tables: "core",
        dataBaseUrl: new URL("https://testing.invalid/dict?token=sample"),
      });
      lemCjsUrl.close();
      assert.ok(
        requestedUrls.includes("https://testing.invalid/dict/lemmas.tsv.gz?token=sample"),
        `expected CJS /dict/lemmas.tsv.gz?token=sample in ${JSON.stringify(requestedUrls)}`
      );

      requestedUrls.length = 0;
      const lemBrowserUrl = await createRuLemmaBrowser({
        wasmUrl: "https://testing.invalid/wasm/rulemma-thin.wasm?token=sample",
        dataBaseUrl: "https://testing.invalid/dict?token=sample",
        tables: "core",
      });
      lemBrowserUrl.close();
      assert.ok(
        requestedUrls.includes("https://testing.invalid/dict/lemmas.tsv.gz?token=sample"),
        `expected browser /dict/lemmas.tsv.gz?token=sample in ${JSON.stringify(requestedUrls)}`
      );
    } finally {
      globalThis.fetch = origFetch;
    }

    // P1-6: invalid options fail cleanly without unhandled rejections
    let unhandled = 0;
    const onUnhandled = () => {
      unhandled++;
    };
    process.on("unhandledRejection", onUnhandled);
    try {
      await assert.rejects(() => createRuLemmaBrowser({}), /wasmUrl|dataBaseUrl/i);
      await assert.rejects(() => createRuLemma({ tables: 123 }), /tables must be/i);
      await new Promise((r) => setTimeout(r, 20));
      assert.equal(unhandled, 0, "expected zero unhandled rejections on invalid options");
    } finally {
      process.off("unhandledRejection", onUnhandled);
    }
  } finally {
    lem.close();
  }
});

test("backward-compatible legacy global singleton API", async () => {
  const files = {};
  for (const name of CORE_TABLES) {
    files[name] = new Uint8Array(fs.readFileSync(path.join(JS_DIR, "data", name)));
  }
  const initResp = JSON.parse(globalThis.rulemmaInit(files));
  assert.equal(initResp.ok, true);
  const wResp = JSON.parse(globalThis.rulemmaCall("word", "кроссовками"));
  assert.equal(wResp.ok, true);
  assert.equal(wResp.data.lemma, "кроссовок");
  const parBytes = new Uint8Array(fs.readFileSync(path.join(JS_DIR, "data", "paradigms.tsv.gz")));
  const ltResp = JSON.parse(globalThis.rulemmaLoadTable("paradigms.tsv.gz", parBytes));
  assert.equal(ltResp.ok, true);
  const infResp = JSON.parse(globalThis.rulemmaCall("inflect_phrase", "подставка для турки\taccs"));
  assert.equal(infResp.ok, true);
  assert.equal(infResp.data.result, "подставку для турки");
});

test("v0.6.2 homonym disambiguation, analyze flags (in_vocab/has_yo/yo_ambiguous), and modern lexicon", async () => {
  const lem = await createRuLemma({ tables: "full" });
  try {
    assert.equal(lem.agreeNumber(55, "пар"), "55 пар");
    assert.equal(lem.agreeNumber(55, "водяной пар"), "55 водяных паров");
    assert.equal(lem.agreeNumber(55, "пар", { lemma: "пар" }), "55 паров");
    assert.equal(lem.agreeNumber(55, "пар", { gender: "masc" }), "55 паров");
    assert.equal(lem.agreeNumber(2, "пар", { lemma: "пара" }), "2 пары");
    assert.equal(lem.agreeNumber(2, "новых пар", { gender: "femn" }), "2 новые пары");

    assert.deepEqual(lem.inflect("пар", "gent", "plur", { lemma: "пара" }), { result: "пар", changed: true });
    assert.deepEqual(lem.inflect("пар", "gent", { gender: "femn" }), { result: "пар", changed: true });
    assert.deepEqual(lem.inflect("грейс", "gent", "sing", { gender: "femn" }), { result: "грейс", changed: true });
    assert.deepEqual(lem.inflect("стол", "gent", { lemma: "кошка" }), { result: "стол", changed: false });
    assert.deepEqual(lem.inflect("киловатт-час", "gent", "sing", { gender: "masc" }), {
      result: "киловатт-часа",
      changed: true,
    });
    assert.deepEqual(lem.inflect("USB-кабель", "gent", "sing", { gender: "masc" }), {
      result: "USB-кабеля",
      changed: true,
    });
    assert.deepEqual(lem.inflect("сплит-система", "gent", "sing", { gender: "femn" }), {
      result: "сплит-системы",
      changed: true,
    });
    assert.deepEqual(lem.inflect("USB-кабелей", "datv", { lemma: "USB-кабель" }), {
      result: "USB-кабелям",
      changed: true,
    });
    assert.deepEqual(lem.inflect("киловатт-часов", "datv", { lemma: "киловатт-час" }), {
      result: "киловатт-часам",
      changed: true,
    });
    assert.deepEqual(lem.inflectPhrase("новый пар", "accs", "sing", { gender: "femn" }), {
      result: "новую пару",
      changed: true,
    });
    assert.deepEqual(lem.inflectPhrase("яркая красная", "gent", { lemma: "красный" }), {
      result: "яркая красная",
      changed: false,
    });
    assert.deepEqual(lem.inflectPhrase("новый стол", "gent", { lemma: "зззххх" }), {
      result: "новый стол",
      changed: false,
    });
    assert.equal(lem.agreeNumber(5, "новый стол", { lemma: "кошка" }), "5 новый стол");
    assert.equal(lem.agreeNumber(5, "киловатт-час", { gender: "masc" }), "5 киловатт-часов");

    const dongle = lem.analyze("донгл");
    assert.equal(dongle.in_vocab, true);
    assert.equal(dongle.known, true);
    assert.equal(dongle.pos, "NOUN");
    assert.equal(dongle.gender, "masc");

    const grace = lem.analyze("грейс");
    assert.equal(grace.in_vocab, true);
    assert.equal(grace.known, true);
    assert.equal(grace.pos, "NOUN");
    assert.equal(grace.gender, "masc");
    assert.equal(grace.is_homonym, true);
    assert.ok(grace.candidates.some((c) => c.lemma === "грейс" && c.gender === "masc"));
    assert.ok(grace.candidates.some((c) => c.lemma === "грейс" && c.gender === "femn"));

    const slozh = lem.analyze("сложенный");
    assert.equal(slozh.has_yo, true);
    assert.equal(slozh.yo_ambiguous, true);

    const chetv = lem.analyze("четвертую");
    assert.equal(chetv.has_yo, true);
    assert.equal(chetv.yo_ambiguous, true);

    const miniMel = lem.analyze("мини-мел");
    assert.equal(Boolean(miniMel.has_yo), false);
    assert.equal(Boolean(miniMel.yo_ambiguous), false);

    const elka = lem.analyze("елка");
    assert.equal(elka.has_yo, true);
    assert.equal(Boolean(elka.yo_ambiguous), false);

    assert.equal(lem.word("ритейлеры"), "ритейлер");
    assert.equal(lem.word("ретейлеры"), "ретейлер");
    assert.equal(lem.word("фитинговых"), "фитинговый");
    assert.equal(lem.word("задвоился"), "задвоиться");
  } finally {
    lem.close();
  }
});

test("v0.6.3 verb morphology, reverse paradigm lookup, counting units, and hybrid homoglyphs", async () => {
  const lem = await createRuLemma({ tables: "full" });
  try {
    assert.equal(lem.analyze("оспорить").pos, "INFN");
    assert.equal(lem.analyze("стоило").pos, "VERB");
    assert.equal(lem.analyze("встала").pos, "VERB");
    assert.equal(lem.analyze("подешевела").pos, "VERB");
    assert.notEqual(lem.analyze("задеплоила").pos, "NOUN");
    assert.equal(lem.analyze("задеплоиться").pos, "INFN");
    assert.equal(lem.analyze("пофиксилась").pos, "VERB");
    assert.equal(lem.analyze("биокапсула").pos, "NOUN");
    assert.equal(lem.analyze("мини-метла").pos, "NOUN");

    const parakh = lem.analyze("парах");
    assert.equal(parakh.in_vocab, true);
    assert.equal(parakh.is_homonym, true);
    assert.ok(parakh.candidates.some((c) => c.lemma === "пара" && c.gender === "femn"));
    assert.ok(parakh.candidates.some((c) => c.lemma === "пар" && c.gender === "masc"));

    const avataru = lem.analyze("аватару");
    assert.ok(avataru.candidates.some((c) => c.lemma === "аватар" && c.gender === "masc"));
    assert.ok(avataru.candidates.some((c) => c.lemma === "аватара" && c.gender === "femn"));

    const rev = lem.analyze("тестировщика");
    assert.equal(rev.known, true);
    assert.equal(rev.lemma, "тестировщик");
    assert.equal(rev.gender, "masc");
    assert.equal(lem.agreeNumber(5, "мэру"), "5 мэров");

    const papah = lem.analyze("папах");
    assert.equal(papah.is_homonym, true);
    assert.ok(papah.candidates.some((c) => c.lemma === "папа" && c.gender === "masc"));
    assert.ok(papah.candidates.some((c) => c.lemma === "папаха" && c.gender === "femn"));
    assert.deepEqual(lem.inflect("папах", "nomn", "sing"), { result: "папах", changed: false });
    assert.deepEqual(lem.inflect("папах", "nomn", "sing", { lemma: "папаха" }), { result: "папаха", changed: true });

    const pech = lem.analyze("печений");
    assert.equal(pech.is_homonym, true);
    assert.ok(pech.candidates.some((c) => c.lemma === "печение"));
    assert.ok(pech.candidates.some((c) => c.lemma === "печенье"));
    assert.deepEqual(lem.inflect("сушей", "gent", "plur"), { result: "сушей", changed: false });
    assert.deepEqual(lem.inflect("сушей", "datv", "sing", { gender: "masc" }), { result: "сушей", changed: false });
    assert.deepEqual(lem.inflect("сушей", "datv", "sing", { lemma: "сушей", gender: "masc" }), { result: "сушей", changed: false });
    assert.deepEqual(lem.inflect("медей", "datv", "sing", { gender: "masc" }), { result: "медей", changed: false });
    assert.deepEqual(lem.inflect("медей", "datv", "sing", { lemma: "медей", gender: "masc" }), { result: "медей", changed: false });

    const kalam = lem.analyze("калам");
    assert.equal(kalam.is_homonym, true);
    assert.ok(kalam.candidates.some((c) => c.lemma === "кал"));
    assert.ok(kalam.candidates.some((c) => c.lemma === "калам"));
    assert.deepEqual(lem.inflect("калам", "datv", "sing"), { result: "калам", changed: false });
    assert.deepEqual(lem.inflect("калам", "datv", "sing", { lemma: "калам" }), { result: "каламу", changed: true });
    assert.deepEqual(lem.inflectPhrase("древний калам", "datv", "sing"), { result: "древний калам", changed: false });
    assert.deepEqual(lem.inflectPhrase("древний калам", "datv", "sing", { lemma: "калам" }), { result: "древнему каламу", changed: true });
    assert.equal(lem.agreeNumber(5, "древний калам"), "5 древний калам");
    assert.equal(lem.agreeNumber(5, "древний калам", { lemma: "калам" }), "5 древних каламов");
    assert.deepEqual(lem.inflect("сушей", "nomn", "sing", { gender: "femn" }), { result: "сушей", changed: false });
    assert.deepEqual(lem.inflectPhrase("новые сушей", "nomn", "sing", { gender: "femn" }), { result: "новые сушей", changed: false });
    assert.deepEqual(lem.inflect("калам", "datv", "sing", { gender: "masc" }), { result: "калам", changed: false });
    assert.deepEqual(lem.inflect("бриджей", "datv", "sing", { gender: "masc" }), { result: "бриджу", changed: true });

    assert.equal(lem.agreeNumber(32, "фьючерс"), "32 фьючерса");
    assert.equal(lem.agreeNumber(32, "фьючерса"), "32 фьючерса");
    assert.equal(lem.agreeNumber(140, "нит"), "140 нит");
    assert.equal(lem.agreeNumber(5, "бит"), "5 бит");
    assert.equal(lem.agreeNumber(24, "бит"), "24 бита");
    assert.equal(lem.analyze("фильтруемость").in_vocab, true);
    assert.equal(lem.lemmatize("план воспитательной работы школы фгос"), "план воспитательный работа школа фгос");

    assert.equal(lem.normalizeHomoglyphs("MusikФет"), "MusikФет");
    assert.equal(lem.normalizeHomoglyphs("БрянскToday"), "БрянскToday");
    assert.equal(lem.normalizeHomoglyphs("iconрадио"), "iconрадио");
    assert.equal(lem.normalizeHomoglyphs("WiFiроутер"), "WiFiроутер");
    assert.equal(lem.normalizeHomoglyphs("ательеprogoroduhta"), "ательеprogoroduhta");
    assert.equal(lem.normalizeHomoglyphs("БрянcкToday"), "БрянскToday");
    assert.equal(lem.normalizeHomoglyphs("БрянскTоday"), "БрянскToday");
    assert.equal(lem.normalizeHomoglyphs("БрянcоcкToday"), "БрянсоскToday");
    assert.equal(lem.normalizeHomoglyphs("ноутбуk"), "ноутбук");
    assert.equal(lem.normalizeHomoglyphs("ноутбуk\u0130day"), "ноутбук\u0130day");
    assert.equal(lem.normalizeHomoglyphs("intеl"), "intel");
  } finally {
    lem.close();
  }
});

test("v0.6.4 adj_noun drift fixes, modern nouns/adverb, and technical abbreviations", async () => {
  const lem = await createRuLemma({ tables: "full" });
  try {
    assert.equal(lem.semanticKey("балтийское пиво"), "балтийский пиво");
    assert.equal(lem.semanticKey("жидкий акрил"), "акрил жидкий");
    const k1 = lem.key("пиво балтика", { semantic: true, profile: "technical", compactCodes: true });
    const k2 = lem.key("балтийское пиво", { semantic: true, profile: "technical", compactCodes: true });
    assert.equal(k1, "балтика пиво");
    assert.equal(k2, "балтийский пиво");
    assert.notEqual(k1, k2);
    assert.equal(lem.key("жидкий акрил", { semantic: true, profile: "technical" }), "акрил жидкий");

    for (const w of ["ревью", "превью"]) {
      const info = lem.analyze(w);
      assert.equal(info.in_vocab, true);
      assert.equal(info.known, true);
      assert.equal(info.pos, "NOUN");
      assert.equal(info.gender, "neut");
      assert.equal(info.fixd, true);
      assert.deepEqual(lem.inflect(w, "gent", "sing"), { result: w, changed: true });
      assert.equal(lem.agreeNumber(5, w), `5 ${w}`);
    }

    const adv = lem.analyze("небыстро");
    assert.equal(adv.in_vocab, true);
    assert.equal(adv.known, true);
    assert.equal(adv.pos, "ADVB");
    assert.equal(adv.is_homonym, true);
    assert.ok(adv.candidates.some((c) => c.lemma === "небыстро" && c.pos === "ADVB"));
    assert.ok(adv.candidates.some((c) => c.lemma === "небыстрый" && c.pos === "ADJS"));

    assert.equal(lem.word("бадов"), "бад");
    assert.equal(lem.analyze("бады").gender, "masc");
    assert.equal(lem.agreeNumber(5, "бад"), "5 бадов");
    const bada = lem.analyze("бада");
    assert.equal(bada.lemma, "бад");
    assert.equal(bada.is_homonym, true);
    assert.equal(bada.has_nomn_noun, true);
    const bade = lem.analyze("баде");
    assert.equal(bade.lemma, "бад");
    assert.equal(bade.is_homonym, true);
    assert.equal(Boolean(bade.has_nomn_noun), false);
    assert.ok(bade.candidates.some((c) => c.lemma === "бад" && c.gender === "masc"));
    assert.ok(bade.candidates.some((c) => c.lemma === "бада" && c.gender === "femn"));

    for (const [ab, gender, number, adjIn, agreed, agreedOk] of [
      ["двс", "masc", "both", "новая", "новый", true],
      ["пвз", "masc", "both", "новая", "новый", true],
      ["дхо", "masc", "both", "левая", "левый", true],
      ["гбц", "femn", "both", "новый", "новая", true],
      ["мрт", "femn", "both", "новый", "новая", true],
      ["птф", "femn", "both", "левый", "левая", true],
      ["узо", "neut", "both", "новый", "новое", true],
      ["снт", "neut", "both", "новый", "новое", true],
      ["ттх", undefined, "plur", "новый", "новые", true],
      ["пуэ", undefined, "plur", "новый", "новые", true],
      ["ппс", undefined, "both", "новый", "новый", false],
      ["тгк", undefined, "both", "новая", "новая", false],
    ]) {
      const info = lem.analyze(ab);
      assert.equal(info.in_vocab, true, ab);
      assert.equal(info.known, true, ab);
      assert.equal(info.pos, "NOUN", ab);
      assert.equal(info.fixd, true, ab);
      assert.equal(info.gender, gender, ab);
      assert.equal(info.number, number, ab);
      assert.deepEqual(lem.agreeAdjective(adjIn, ab), { result: agreed, changed: agreedOk }, ab);
      if (gender === "masc") {
        assert.deepEqual(lem.agreeAdjective("новый", ab), { result: "новый", changed: false }, ab);
      }
    }
    assert.deepEqual(lem.agreeAdjective("левая", "ПТФ"), { result: "левая", changed: false });
    assert.deepEqual(lem.agreeAdjective("левый", "ДХО"), { result: "левый", changed: false });
  } finally {
    lem.close();
  }
});

test("v0.6.5 adj_noun audit fixes and general-language declension", async () => {
  const lem = await createRuLemma({ tables: "full" });
  try {
    assert.notEqual(lem.semanticKey("душевный подарок"), lem.semanticKey("подарок для душа"));
    assert.notEqual(lem.semanticKey("семенной картофель"), lem.semanticKey("семена картофеля"));
    assert.notEqual(lem.semanticKey("разливное пиво"), lem.semanticKey("разлив пива"));
    assert.equal(lem.semanticKey("паровая швабра"), lem.semanticKey("швабра пар"));
    assert.notEqual(lem.semanticKey("паровая швабра"), lem.semanticKey("пара швабр"));
    assert.equal(lem.semanticKey("паллетный стеллаж"), lem.semanticKey("стеллаж для паллет"));
    assert.equal(lem.word("вагина"), "вагина");
    assert.equal(lem.word("гальваника"), "гальваника");
    assert.equal(lem.word("кракелюр"), "кракелюр");
    assert.equal(lem.word("муром"), "муром");
    assert.equal(lem.word("видяхи"), "видяха");
    assert.equal(lem.word("лыжероллеров"), "лыжероллер");
    assert.equal(lem.word("эспадрильи"), "эспадрилья");
    assert.equal(lem.word("ошиповкой"), "ошиповка");
    assert.equal(lem.word("антипробуксовочные"), "антипробуксовочный");
    assert.equal(lem.agreeNumber(5, "видяха"), "5 видях");
    assert.equal(lem.agreeNumber(5, "лыжероллер"), "5 лыжероллеров");
    assert.equal(lem.agreeNumber(5, "ошиповка"), "5 ошиповок");
    assert.equal(Boolean(lem.analyze("аудиобар").is_homonym), false);
  } finally {
    lem.close();
  }
});

test("v0.6.6 hyphenated alphanumeric code guard and feedback lexicon", async () => {
  const lem = await createRuLemma({ tables: "full" });
  try {
    for (const code of ["ел-11м-15", "ту-154", "те-100", "та-20", "ем-5", "100-ту"]) {
      assert.equal(lem.word(code), code, code);
    }
    assert.equal(lem.lemmatize("реле контроля фаз ЕЛ-11М-15"), "реле контроль фаза ел-11м-15");
    assert.equal(lem.word("3-комнатной"), "3-комнатный");
    assert.equal(lem.word("5-литровые"), "5-литровый");
    assert.equal(lem.word("штабелеры"), "штабелер");
    assert.equal(lem.word("штабелера"), "штабелер");
    assert.equal(lem.word("ортониксии"), "ортониксия");
    assert.equal(lem.word("никах"), "никах");
    assert.equal(lem.word("никаха"), "никах");
    assert.equal(lem.analyze("никах").is_homonym, true);
    assert.equal(lem.agreeNumber(5, "штабелер"), "5 штабелеров");
    assert.equal(lem.word("пейнтбольная"), "пейнтбольный");
    assert.equal(lem.word("пейнтбольного"), "пейнтбольный");
    assert.equal(lem.word("уходовая"), "уходовый");
    assert.equal(lem.word("йогуртовая"), "йогуртовый");
    assert.equal(lem.word("нюдовое"), "нюдовый");
    assert.equal(lem.word("легкосплавная"), "легкосплавный");
    assert.equal(lem.word("термоклеевая"), "термоклеевой");
    assert.deepEqual(lem.agreeAdjective("пейнтбольный", "маска"), { result: "пейнтбольная", changed: true });
    for (const inf of ["намотать", "перемотать", "переснимать", "отсоединить", "полистать", "недостать", "присесть", "подсесть", "пересесть", "переклеить", "прикрутить", "прогреть", "сплести", "довезти", "сберечь"]) {
      const a = lem.analyze(inf);
      assert.equal(a.known, true, inf);
      assert.equal(Boolean(a.inferred), false, inf);
      assert.equal(a.pos, "INFN", inf);
      assert.equal(Boolean(a.has_noun), false, inf);
      assert.equal(lem.prepGoverns("о", inf), false, inf);
    }
    for (const nonInf of ["срасти", "разрасти", "провозвести", "предвести", "сгусти", "пажить", "сыромять", "хохлать", "скопыть", "исполать", "заметь", "подстать"]) {
      assert.notEqual(lem.analyze(nonInf).pos, "INFN", nonInf);
    }
    assert.equal(lem.analyze("стеклонить").pos, "NOUN");
    assert.equal(lem.analyze("автокровать").pos, "NOUN");
    assert.deepEqual(lem.inflect("электропечь", "loct", "sing"), { result: "электропечи", changed: true });
    assert.equal(lem.prepGoverns("о", "электропечи"), true);
  } finally {
    lem.close();
  }
});

test("v0.7.0 batch morphology/adjToNoun methods and dictionary/compactCodes fixes", async () => {
  const lem = await createRuLemma({ tables: "full" });
  try {
    const words = ["", "пил", "зимние", "стали", "гастроемкости", "выпасти", "zzz_unknown", "малярный"];
    assert.deepEqual(lem.analyzeBatch([]), []);
    assert.deepEqual(lem.wordCandidatesBatch([]), []);
    assert.deepEqual(lem.adjToNounBatch([]), []);

    const ab = lem.analyzeBatch(words);
    const cb = lem.wordCandidatesBatch(words);
    const nb = lem.adjToNounBatch(words);
    assert.equal(ab.length, words.length);
    assert.equal(cb.length, words.length);
    assert.equal(nb.length, words.length);
    for (let i = 0; i < words.length; i++) {
      assert.deepEqual(ab[i], lem.analyze(words[i]), words[i]);
      assert.deepEqual(cb[i], lem.wordCandidates(words[i]), words[i]);
      assert.deepEqual(nb[i], lem.adjToNoun(words[i]), words[i]);
    }

    assert.equal(lem.prepGoverns("о", "гастроемкости"), true);
    assert.equal(lem.prepGoverns("с", "алкотестером"), true);
    assert.equal(lem.prepGoverns("в", "алькантаре"), true);
    assert.equal(lem.analyze("антикражные").pos, "ADJF");

    for (const inf of ["выпасти", "запасти", "упасти", "попасти", "нейти"]) {
      assert.deepEqual(lem.lookupWord(inf), { lemma: inf, source: "dict" }, inf);
      assert.equal(lem.analyze(inf).pos, "INFN", inf);
    }
    assert.equal(lem.analyze("вничью").pos, "ADVB");
    assert.equal(lem.word("двухсот"), "двести");
    assert.equal(lem.word("произошедшего"), "произошедший");
    assert.equal(lem.analyze("цум").gender, "masc");
    assert.equal(lem.analyze("крс").fixd, true);
    assert.equal(lem.analyze("мма").fixd, true);

    assert.deepEqual(lem.adjToNoun("малярный"), { noun: "малярный", matched: false });
    assert.equal(lem.key("реле ел 12 м 15", { semantic: true, profile: "technical", compactCodes: true }), "ел12 м15 реле");
    assert.equal(lem.key("кабель пв 12 м 220 в", { semantic: true, profile: "technical", compactCodes: true }), "12 220 в кабель м пв");

    assert.deepEqual(lem.inflectPhrase("блютуз колонка", "nomn", "plur"), { result: "блютуз колонки", changed: true });
    assert.deepEqual(lem.inflectPhrase("степ платформа", "nomn", "plur"), { result: "степ платформы", changed: true });
    assert.deepEqual(lem.inflectPhrase("офис компании", "nomn", "plur"), { result: "офисы компании", changed: true });
    assert.equal(lem.lemmatize("нержавеющей стали"), "нержавеющий сталь");
    assert.equal(lem.lemmatize("продувочный пистолет с комплектом сопел"), "продувочный пистолет с комплект сопло");
    assert.equal(lem.lemmatize("он тихо сопел во сне"), "он тихо сопеть в сон");
    assert.equal(lem.lemmatize("после промывки пил воду"), "после промывка пить вода");
    assert.equal(lem.lemmatize("он после каждой такой промывки пил воду"), "он после каждый такой промывка пить вода");
    assert.equal(lem.lemmatize("после промывки сопел двигатель заработал"), "после промывка сопло двигатель заработать");
    assert.equal(lem.lemmatize("пара пил по дереву"), "пара пила по дерево");
    assert.equal(lem.lemmatize("он без пары жил много лет"), "он без пара жить много год");
    assert.equal(lem.key("qrevo 5 л 2 фильтра", { semantic: true, profile: "technical", compactCodes: true }), "2 5 qrevo л фильтр");
    assert.equal(lem.key("кабель пв 12 м 2 жилы", { semantic: true, profile: "technical", compactCodes: true }), "12 2 жила кабель м пв");
    assert.equal(lem.agreeNumber(5, "штрих картины"), "5 штрихов картины");
    assert.equal(lem.agreeNumber(5, "селфи девушки"), "5 селфи девушки");

    // Strict input validation in JS wrapper
    for (const fn of [
      (x) => lem.analyzeBatch(x),
      (x) => lem.wordCandidatesBatch(x),
      (x) => lem.adjToNounBatch(x),
    ]) {
      assert.throws(() => fn([null]), TypeError);
      assert.throws(() => fn([123]), TypeError);
      assert.throws(() => fn("слово"), TypeError);
      assert.throws(() => fn(null), TypeError);
      assert.throws(() => fn(["a\0b"]), RangeError);
      assert.throws(() => fn(["\uD800"]), RangeError);
    }

    // Strict input validation in direct WASM bridge rulemmaCallH (using a real LIVE handle)
    const rawFilesV07 = {};
    for (const name of [...CORE_TABLES, "morph.tsv.gz"]) {
      rawFilesV07[name] = new Uint8Array(fs.readFileSync(path.join(JS_DIR, "data", name)));
    }
    const createdV07 = JSON.parse(globalThis.rulemmaCreate(rawFilesV07));
    assert.equal(createdV07.ok, true);
    const liveH = createdV07.data.handle;
    try {
      const okEmpty = JSON.parse(globalThis.rulemmaCallH(liveH, "analyze_batch", "[]"));
      assert.equal(okEmpty.ok, true);
      assert.deepEqual(okEmpty.data, []);

      const badPayloads = [
        null,
        undefined,
        123,
        "",
        "null",
        "[null]",
        "[123]",
        '["\\uD800"]',
        '["\uD800"]',
        '["a\\u0000b"]',
        "\v[]",
        "[][]",
      ];
      for (const method of ["analyze_batch", "word_candidates_batch", "adj_to_noun_batch"]) {
        for (const bad of badPayloads) {
          const resp = JSON.parse(globalThis.rulemmaCallH(liveH, method, bad));
          assert.equal(resp.ok, false, `${method} must reject ${JSON.stringify(bad)}`);
          assert.ok(!String(resp.error).includes("invalid handle"), `${method} hit invalid handle`);
        }
      }
    } finally {
      globalThis.rulemmaFree(liveH);
    }
  } finally {
    lem.close();
  }
});

test("v0.8.0: Candidate.number, non-noun agree guards, technical units & disambig", async () => {
  const lem = await createRuLemma();
  try {
    const info = lem.analyze("добавок");
    assert.equal(info.lemma, "добавка");
    assert.equal(info.known, true);
    const hasFemnPl = info.candidates.some(
      (c) => c.lemma === "добавка" && c.gender === "femn" && c.number === "plur",
    );
    const hasMascSg = info.candidates.some(
      (c) => c.lemma === "добавок" && c.gender === "masc" && c.number === "sing",
    );
    assert.equal(hasFemnPl, true, JSON.stringify(info.candidates));
    assert.equal(hasMascSg, true, JSON.stringify(info.candidates));

    assert.equal(lem.agreeNumber(40, "добавок"), "40 добавок");
    assert.equal(lem.agreeNumber(40, "рядом"), "40 рядом");
    assert.equal(lem.agreeNumber(40, "стал"), "40 стал");
    assert.equal(lem.inflectPhrase("компьютерный корпус", "nomn", "plur").result, "компьютерные корпуса");
    assert.equal(lem.lemmaKey("интернет роутер"), "интернет роутер");
    assert.equal(lem.key("H&M джинсы"), "h&m джинсы");
    assert.equal(lem.key("айфон 15 б у"), "15 айфон б/у");
    assert.equal(lem.key("iphone 15 256 gb"), lem.key("iphone 15 256 гб"));
    assert.equal(lem.key("термос 1 литр"), lem.key("термос 1 л"));
    assert.notEqual(
      lem.key("золотая цепочка", { bindPurposePrep: true }),
      lem.key("цепочка под золото", { bindPurposePrep: true }),
    );
    assert.equal(lem.lemmatize("паста том ям"), "паста том ям");
    assert.equal(lem.lemmatize("может ли повести блок"), "мочь ли повести блок");
    assert.equal(lem.lemmatize("начало повести было скучным"), "начало повесть быть скучный");
    assert.equal(lem.key("H&amp;M джинсы"), "h&m джинсы");
    assert.equal(lem.key("2 литра", { stopwords: ["литр"] }), "2");
    assert.equal(lem.key("2 литра", { keepWords: ["литр"] }), "2 литр");
    assert.equal(lem.key("фильтр под, золото", { bindPurposePrep: true }), "золото под фильтр");
    assert.equal(lem.inflect("стал", "gent", "plur", { gender: "femn" }).changed, false);
    assert.equal(lem.agreeNumber(2, "жила", { lemma: "жила" }), "2 жилы");
    assert.equal(lem.agreeNumber(2, "став", { lemma: "став" }), "2 става");
    assert.equal(lem.agreeNumber(2, "став", { lemma: "стать" }), "2 став");
    assert.equal(lem.key("256gb", { stopwords: ["гб"] }), "256");
    assert.equal(lem.key("256 GB", { stopwords: ["гб"] }), "256");
    assert.equal(lem.key("фильтр под; 2х3", { bindPurposePrep: true }).includes("под_2x3"), false);
    const ag = lem.wordCandidates("агнес");
    assert.equal(ag.some((c) => c.lemma === "агнес" && c.number === "sing"), true, JSON.stringify(ag));
    assert.equal(ag.some((c) => c.lemma === "агнеса" && c.number === "plur"), true, JSON.stringify(ag));
  } finally {
    lem.close();
  }

  // Core-only WASM parity: word("арбитражу") and core+paradigms inflect guard before/after loading morph table
  const coreLem = await createRuLemma({ tables: "core" });
  try {
    assert.equal(coreLem.word("арбитражу"), "арбитраж");
    assert.equal(coreLem.stats().Morph, 0);
    coreLem.loadTable("paradigms.tsv.gz", fs.readFileSync(path.join(JS_DIR, "data", "paradigms.tsv.gz")));
    assert.equal(coreLem.inflect("стал", "gent", "plur", { gender: "femn" }).changed, false);
    assert.equal(coreLem.inflect("машина", "gent").result, "машины");
    coreLem.loadTable("morph.tsv.gz", fs.readFileSync(path.join(JS_DIR, "data", "morph.tsv.gz")));
    assert.equal(coreLem.word("арбитражу"), "арбитраж");
    assert.equal(coreLem.inflect("стал", "gent", "plur", { gender: "femn" }).changed, false);
  } finally {
    coreLem.close();
  }
});

test("v0.8.1: short adjectives, -ую/-а suffix guards, Fixd artifacts, мист & indefinite pronouns", async () => {
  const lem = await createRuLemma();
  try {
    const anPl = lem.analyze("активны");
    assert.equal(anPl.lemma, "активный");
    assert.equal(anPl.pos, "ADJS");
    assert.equal(anPl.number, "plur");
    assert.equal(anPl.known, true);
    assert.equal(anPl.in_vocab, true);
    const anSg = lem.analyze("активен");
    assert.equal(anSg.lemma, "активный");
    assert.equal(anSg.pos, "ADJS");
    assert.equal(anSg.gender, "masc");
    assert.equal(lem.agreeNumber(112, "активны"), "112 активны");
    assert.equal(lem.inflect("основаны", "gent", "plur").changed, false);
    assert.notEqual(lem.word("абсолютна"), "абсолютно");

    assert.equal(lem.word("пробую"), "пробовать");
    assert.notEqual(lem.word("покую"), "покой");
    assert.equal(lem.word("пищевую"), "пищевой");
    assert.equal(lem.word("пвам"), "пвам");

    const anM = lem.analyze("мистов");
    assert.equal(anM.lemma, "мист");
    assert.equal(anM.pos, "NOUN");
    assert.equal(anM.gender, "masc");
    assert.equal(anM.known, true);
    assert.equal(lem.agreeNumber(5, "мист"), "5 мистов");

    for (const [w, want] of [
      ["какие-то", "какой-то"],
      ["какое-то", "какой-то"],
      ["чем-то", "что-то"],
      ["какие-нибудь", "какой-нибудь"],
      ["кого-либо", "кто-либо"],
      ["кое-какие", "кое-какой"],
    ]) {
      const an = lem.analyze(w);
      assert.equal(an.lemma, want, w);
      assert.equal(an.known, true, w);
    }
  } finally {
    lem.close();
  }

  // Audit P1.1 & P1.2: strict Word() invariance before/after loading optional adj_forms.tsv.gz
  // on exact Go rulemma_core table set (lemmas, adj_noun, overrides, manifest — without adj_forms).
  const wasmBytes = fs.readFileSync(path.join(JS_DIR, "wasm", "rulemma-thin.wasm"));
  const minFiles = {};
  for (const name of ["lemmas.tsv.gz", "adj_noun.tsv.gz", "overrides.tsv", "manifest.json"]) {
    minFiles[name] = fs.readFileSync(path.join(JS_DIR, "data", name));
  }
  const minLem = await createRuLemmaBrowser({ wasm: wasmBytes, files: minFiles });
  try {
    const pairs = [
      ["гнедую", "гнедой"],
      ["затяжную", "затяжной"],
      ["быстра", "быстра"],
      ["покую", "покую"],
      ["камешкова", "камешково"],
      ["девяноста", "девяносто"],
    ];
    for (const [w, want] of pairs) {
      assert.equal(minLem.word(w), want, `before adj_forms: ${w}`);
    }
    minLem.loadTable("adj_forms.tsv.gz", fs.readFileSync(path.join(JS_DIR, "data", "adj_forms.tsv.gz")));
    for (const [w, want] of pairs) {
      assert.equal(minLem.word(w), want, `after adj_forms: ${w}`);
    }
  } finally {
    minLem.close();
  }
});

test("v0.8.2 feedback fixes, feminine plurals, PRTS completion and interfix guard", async () => {
  const lem = await createRuLemma();
  try {
    for (const [w, want] of [
      ["флизелине", "флизелин"],
      ["трансформере", "трансформер"],
      ["буддлеи", "буддлея"],
      ["катальпы", "катальпа"],
      ["кордилины", "кордилина"],
      ["пилеи", "пилея"],
      ["хойи", "хойя"],
      ["хой", "хой"],
      ["фаты", "фата"],
      ["фату", "фата"],
      ["фате", "фата"],
      ["фат", "фат"],
      ["оснащена", "оснастить"],
      ["интегрирован", "интегрировать"],
      ["интегрирована", "интегрировать"],
      ["заодно", "заодно"],
      ["нововведений", "нововведение"],
      ["подхватили", "подхватить"],
      ["фунчозы", "фунчоза"],
      ["стевии", "стевия"],
      ["калатеи", "калатея"],
    ]) {
      assert.equal(lem.word(w), want, w);
    }
    assert.equal(lem.lemmatize("обои черные винил на флизелине"), "обои черный винил на флизелин");
    assert.notEqual(lem.analyze("оптимизирована").pos, "NOUN");
    assert.notEqual(lem.analyze("реализована").pos, "NOUN");
  } finally {
    lem.close();
  }
});

test("v0.8.3 feedback fixes: флисовой/локально, вин код bigram and technical keys", async () => {
  const lem = await createRuLemma();
  try {
    assert.equal(lem.lemmatize("средства для ухода за флисовой одеждой"), "средство для уход за флисовый одежда");
    assert.equal(lem.word("флисовой"), "флисовый");
    assert.equal(lem.word("вареной"), "вареный");
    assert.equal(lem.word("однотонной"), "однотонный");
    assert.equal(lem.analyze("локально").pos, "ADVB");
    assert.equal(lem.lemmatize("подобрать краску для автомобиля по вин коду"), "подобрать краска для автомобиль по вин код");
    assert.equal(lem.lemmatize("подбор по вин-коду"), "подбор по вин-код");
    assert.equal(lem.lemmatize("магазин вин"), "магазин вино");
    assert.equal(lem.lemmatize("красных вин, код 123"), "красный вино код 123");
    const opts = { semantic: false, profile: "technical", compactCodes: true, normalizeHomoglyphs: true };
    assert.equal(lem.key("Водонагреватели DEXP 80 литров", opts), "80 dexp водонагреватель л");
    assert.equal(lem.key("Водонагреватель DEXP 80 л", opts), "80 dexp водонагреватель л");
    assert.equal(lem.key("Розетка 16 ампер", opts), "16 а розетка");
    assert.equal(lem.key("Розетки 16 А", opts), "16 а розетка");
    assert.equal(lem.key("Аккумуляторные болгарки 21V", opts), "21 v аккумуляторный болгарка");
    assert.equal(lem.key("Болгарка аккумуляторная 21 V", opts), "21 v аккумуляторный болгарка");
    assert.equal(lem.key("Стульчики для кормления 3в1", opts), "1 3 кормление стульчик");
    assert.equal(lem.key("Стульчик 3 в 1 для кормления", opts), "1 3 кормление стульчик");
    assert.equal(lem.key("7600XT видеокарта", opts), "7600xt видеокарта");
    assert.equal(lem.key("Видеокарты 7600 XT", opts), "7600xt видеокарта");
  } finally {
    lem.close();
  }
});

test("v0.8.4 feedback fixes: non-idempotent neuter adjectives, основной, третьему/третьими and прогоняет", async () => {
  const lem = await createRuLemma();
  try {
    assert.equal(lem.lemmatize("подушки кузова уаз буханка старого образца"), "подушка кузов уаз буханка старый образец");
    assert.equal(lem.lemmatize("срок годности пластыря кордового холодного"), "срок годность пластырь кордовый холодный");
    assert.equal(lem.word("горячего"), "горячий");
    assert.equal(lem.word("наружного"), "наружный");
    assert.equal(lem.word("прошлого"), "прошлый");
    assert.equal(lem.word("основном"), "основной");
    assert.equal(lem.word("основная"), "основной");
    assert.equal(lem.word("аргановым"), "аргановый");
    assert.equal(lem.word("тефлоновым"), "тефлоновый");
    assert.equal(lem.word("мороженого"), "мороженое");
    assert.equal(lem.word("животного"), "животное");
    assert.equal(lem.word("отрадном"), "отрадное");
    assert.equal(lem.word("раменском"), "раменское");
    const third = lem.analyze("третьему");
    assert.equal(third.lemma, "третий");
    assert.equal(third.pos, "ADJF");
    assert.equal(third.in_vocab, true);
    const run = lem.analyze("прогоняет");
    assert.equal(run.lemma, "прогонять");
    assert.equal(run.pos, "VERB");
    assert.equal(run.in_vocab, true);
  } finally {
    lem.close();
  }
});

test("v0.8.5 feedback fixes: OOV UnknownPrefix/-ы, -ии/-ией fallback, яма/том ям and лихвой", async () => {
  const lem = await createRuLemma();
  try {
    assert.equal(lem.word("аглаонемы"), "аглаонема");
    assert.equal(lem.word("алиссума"), "алиссум");
    assert.equal(lem.word("алиссумы"), "алиссум");
    assert.equal(lem.word("иксии"), "иксия");
    assert.equal(lem.word("иксию"), "иксия");
    assert.equal(lem.word("иксией"), "иксия");
    assert.equal(lem.word("курии"), "курия");
    assert.equal(lem.word("лории"), "лория");
    assert.equal(lem.word("турии"), "турия");
    assert.equal(lem.word("андрии"), "андрий");
    assert.equal(lem.word("дамплинги"), "дамплинг");
    assert.equal(lem.word("спининги"), "спининг");
    assert.equal(lem.word("шинопроводов"), "шинопровод");
    assert.equal(lem.word("обручёва"), "обручев");
    assert.equal(lem.word("шепелёва"), "шепелев");
    assert.equal(lem.word("щёголева"), "щеголев");
    assert.equal(lem.word("ямахи"), "ямаха");
    assert.equal(lem.word("чарушина"), "чарушин");
    assert.equal(lem.word("шейверы"), "шейвер");
    assert.equal(lem.word("глиттеры"), "глиттер");
    assert.equal(lem.word("аскона"), "аскона");
    assert.equal(lem.word("мандала"), "мандала");
    assert.equal(lem.word("ям"), "яма");
    assert.equal(lem.word("ямах"), "яма");
    assert.equal(lem.word("ямами"), "яма");
    assert.equal(
      lem.lemmaKey("Каустическая сода для выгребных ям"),
      lem.lemmaKey("Каустическая сода для выгребной ямы"),
    );
    assert.equal(lem.lemmatize("паста том ям"), "паста том ям");
    assert.equal(lem.lemmatize("суп том-ям"), "суп том-ям");
    assert.equal(lem.word("том-ямом"), "том-ям");
    assert.equal(lem.word("том-ямы"), "том-ям");
    assert.equal(lem.lemmatize("в том, ям много"), "в тот яма много");
    const ty = lem.analyze("том-ям");
    assert.equal(ty.lemma, "том-ям");
    assert.equal(ty.gender, "masc");
    assert.equal(ty.number, "sing");
    assert.equal(lem.inflect("том-ям", "gent", "sing").result, "том-яма");
    assert.equal(lem.inflect("том-ям", "ablt", "sing").result, "том-ямом");
    assert.equal(lem.agreeNumber(5, "том-ям"), "5 том-ямов");
    const likh = lem.analyze("лихвой");
    assert.equal(likh.lemma, "лихва");
    assert.equal(likh.pos, "NOUN");
    assert.equal(likh.in_vocab, true);
  } finally {
    lem.close();
  }
});
