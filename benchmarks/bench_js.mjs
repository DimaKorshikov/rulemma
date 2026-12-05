#!/usr/bin/env node
/**
 * Reproducible Node.js benchmark comparing `rulemma` (Go WASM) against Russian JS NLP competitors
 * (`az`, `natural`) on open benchmarks:
 *   - benchmarks/gold_general_ru.tsv
 *   - benchmarks/gold_ecommerce_ru.tsv (first 120 curated rows)
 *   - tests/golden/golden_modern_ru.tsv
 *   - single-query latency (2,000 queries) and 20,000-query batch throughput
 *
 * Install optional competitors in a scratch directory (or set NODE_PATH):
 *   mkdir -p tmp/js-bench-env && (cd tmp/js-bench-env && npm init -y && npm i az natural)
 *   NODE_PATH=$PWD/tmp/js-bench-env/node_modules node benchmarks/bench_js.mjs
 */
import fs from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";
import zlib from "node:zlib";

import { createRuLemma } from "../js/dist/index.mjs";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = path.resolve(__dirname, "..");
const require = createRequire(import.meta.url);

function normE(s) {
  return String(s || "").trim().toLowerCase().replace(/ё/g, "е");
}

function loadPairs(relPath, limit = Infinity) {
  const txt = fs.readFileSync(path.join(REPO_ROOT, relPath), "utf8");
  const out = [];
  for (const raw of txt.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line || line.startsWith("#")) continue;
    const cols = line.split("\t");
    if (cols.length < 2) continue;
    out.push([cols[0].trim(), normE(cols[1])]);
    if (out.length >= limit) break;
  }
  return out;
}

function buildQueries(ecomPairs, count) {
  const words = ecomPairs.map(([w]) => w);
  const queries = [];
  for (let i = 0; i < count; i++) {
    const a = words[i % words.length];
    const b = words[(i * 7 + 13) % words.length];
    const c = words[(i * 13 + 29) % words.length];
    queries.push(`купить ${a} ${b} ${c}`);
  }
  return queries;
}

function evalAcc(pairs, fn) {
  let ok = 0;
  for (const [w, gold] of pairs) {
    if (normE(fn(w)) === gold) ok++;
  }
  return Number(((100 * ok) / Math.max(1, pairs.length)).toFixed(1));
}

function rssMB() {
  return Number((process.memoryUsage().rss / (1024 * 1024)).toFixed(1));
}

function tryRequire(name) {
  try {
    return require(name);
  } catch {
    return null;
  }
}

async function benchRulemma(gen, eco, mod, queries2k, queries20k) {
  const t0 = performance.now();
  const lem = await createRuLemma();
  const loadMs = Number((performance.now() - t0).toFixed(1));
  const loadRss = rssMB();

  const genAcc = evalAcc(gen, (w) => lem.word(w));
  const ecoAcc = evalAcc(eco, (w) => lem.word(w));
  const modAcc = evalAcc(mod, (w) => lem.word(w));

  // Warmup
  for (let i = 0; i < 100; i++) lem.lemmatize(queries2k[i]);

  const ts0 = performance.now();
  for (const q of queries2k) lem.lemmatize(q);
  const singleUs = Number((((performance.now() - ts0) * 1000) / queries2k.length).toFixed(1));

  const tb0 = performance.now();
  lem.lemmatizeBatch(queries20k);
  const batchQps = Math.round(queries20k.length / ((performance.now() - tb0) / 1000));

  const tk0 = performance.now();
  lem.keysBatch(queries20k, { semantic: true, profile: "default" });
  const semkeyQps = Math.round(queries20k.length / ((performance.now() - tk0) / 1000));

  const peakRss = rssMB();
  const ver = lem.version();
  lem.close();
  return {
    model: `rulemma ${ver} (Go WASM)`,
    load_ms: loadMs,
    load_rss_mb: loadRss,
    after_batch_rss_mb: peakRss,
    general_acc: genAcc,
    ecom_acc: ecoAcc,
    modern_acc: modAcc,
    single_us: singleUs,
    batch_qps: batchQps,
    semkey_qps: semkeyQps,
    notes: "Лемматизация + ключи + морфология + склонение, 0 зависимостей",
  };
}

async function benchAz(gen, eco, mod, queries2k, queries20k) {
  const Az = tryRequire("az");
  if (!Az) return null;
  const azDictDir = path.join(path.dirname(require.resolve("az/package.json")), "dicts");
  const t0 = performance.now();
  await new Promise((resolve) => Az.Morph.init(azDictDir, resolve));
  const loadMs = Number((performance.now() - t0).toFixed(1));
  const loadRss = rssMB();

  const azWord = (w) => {
    const res = Az.Morph(w);
    return res && res.length > 0 ? res[0].normalize().word : w;
  };
  const azLem = (q) => q.split(/\s+/).map(azWord).join(" ");

  const genAcc = evalAcc(gen, azWord);
  const ecoAcc = evalAcc(eco, azWord);
  const modAcc = evalAcc(mod, azWord);

  for (let i = 0; i < 100; i++) azLem(queries2k[i]);
  const ts0 = performance.now();
  for (const q of queries2k) azLem(q);
  const singleUs = Number((((performance.now() - ts0) * 1000) / queries2k.length).toFixed(1));

  const tb0 = performance.now();
  for (const q of queries20k) azLem(q);
  const batchQps = Math.round(queries20k.length / ((performance.now() - tb0) / 1000));

  return {
    model: "az.js (OpenCorpora ~2015)",
    load_ms: loadMs,
    load_rss_mb: loadRss,
    after_batch_rss_mb: rssMB(),
    general_acc: genAcc,
    ecom_acc: ecoAcc,
    modern_acc: modAcc,
    single_us: singleUs,
    batch_qps: batchQps,
    semkey_qps: null,
    notes: "Только морфология OpenCorpora ~2015, без ключей/склонения фраз",
  };
}

async function benchNatural(gen, eco, mod, queries2k, queries20k) {
  const natural = tryRequire("natural");
  if (!natural || !natural.PorterStemmerRu) return null;
  const t0 = performance.now();
  const stemmer = natural.PorterStemmerRu;
  const loadMs = Number((performance.now() - t0).toFixed(1));
  const loadRss = rssMB();

  const stWord = (w) => stemmer.stem(w);
  const stLem = (q) => q.split(/\s+/).map(stWord).join(" ");

  const genAcc = evalAcc(gen, stWord);
  const ecoAcc = evalAcc(eco, stWord);
  const modAcc = evalAcc(mod, stWord);

  const ts0 = performance.now();
  for (const q of queries2k) stLem(q);
  const singleUs = Number((((performance.now() - ts0) * 1000) / queries2k.length).toFixed(1));

  const tb0 = performance.now();
  for (const q of queries20k) stLem(q);
  const batchQps = Math.round(queries20k.length / ((performance.now() - tb0) / 1000));

  return {
    model: "natural (PorterStemmerRu)",
    load_ms: loadMs,
    load_rss_mb: loadRss,
    after_batch_rss_mb: rssMB(),
    general_acc: genAcc,
    ecom_acc: ecoAcc,
    modern_acc: modAcc,
    single_us: singleUs,
    batch_qps: batchQps,
    semkey_qps: null,
    notes: "Стеммер (режет окончания, не возвращает лемму)",
  };
}

async function main() {
  const args = process.argv.slice(2);
  const saveJson = args.includes("--save");
  const posArgs = args.filter((a) => !a.startsWith("--"));
  const worker = posArgs[0] || "all";
  const gen = loadPairs("benchmarks/gold_general_ru.tsv");
  const ecoAll = loadPairs("benchmarks/gold_ecommerce_ru.tsv");
  const eco = ecoAll.slice(0, 120);
  const mod = loadPairs("tests/golden/golden_modern_ru.tsv");
  const queries20k = buildQueries(ecoAll, 20_000);
  const queries2k = queries20k.slice(0, 2_000);

  if (worker === "rulemma") {
    console.log(JSON.stringify(await benchRulemma(gen, eco, mod, queries2k, queries20k)));
    return;
  }
  if (worker === "az") {
    console.log(JSON.stringify(await benchAz(gen, eco, mod, queries2k, queries20k)));
    return;
  }
  if (worker === "natural") {
    console.log(JSON.stringify(await benchNatural(gen, eco, mod, queries2k, queries20k)));
    return;
  }

  // Parent mode: spawn each competitor in its own clean Node.js process for fair RSS isolation
  const { execFileSync } = await import("node:child_process");
  const results = [];
  for (const w of ["rulemma", "az", "natural"]) {
    const out = execFileSync(process.execPath, [fileURLToPath(import.meta.url), w], {
      encoding: "utf8",
      env: process.env,
    }).trim();
    const row = JSON.parse(out);
    if (row) results.push(row);
  }
  if (saveJson) {
    const outPath = path.join(REPO_ROOT, "benchmarks", "results_js.json");
    const wasmPath = path.join(REPO_ROOT, "js", "wasm", "rulemma-thin.wasm");
    let wasmRawMb = null;
    let wasmGzipMb = null;
    if (fs.existsSync(wasmPath)) {
      const buf = fs.readFileSync(wasmPath);
      wasmRawMb = Number((buf.length / (1024 * 1024)).toFixed(2));
      let gzLen;
      try {
        gzLen = execFileSync("gzip", ["-c", "-9", wasmPath], { maxBuffer: 16 * 1024 * 1024 }).length;
      } catch {
        gzLen = zlib.gzipSync(buf, { level: 9 }).length;
      }
      wasmGzipMb = Number((gzLen / (1024 * 1024)).toFixed(2));
    }
    const ruRow = results.find((r) => String(r.model || "").startsWith("rulemma "));
    const mVer = ruRow ? String(ruRow.model).match(/^rulemma\s+(\d+\.\d+\.\d+)/) : null;
    const payload = {
      node_version: process.version,
      rulemma_version: mVer ? mVer[1] : null,
      wasm_thin_raw_mb: wasmRawMb,
      wasm_thin_gzip_mb: wasmGzipMb,
      datasets: {
        general_ru: gen.length,
        ecommerce_ru: eco.length,
        modern_ru: mod.length,
        single_queries: queries2k.length,
        batch_queries: queries20k.length,
      },
      models: results,
    };
    fs.writeFileSync(outPath, JSON.stringify(payload, null, 2) + "\n", "utf8");
  }
  console.log(JSON.stringify(results, null, 2));
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
