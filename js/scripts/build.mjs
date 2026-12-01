#!/usr/bin/env node
/**
 * Zero-dependency build script for the `rulemma` npm package (`js/`).
 *
 * Produces:
 *   - js/wasm/rulemma-thin.wasm  (compiled from ./cmd/rulemma-wasm)
 *   - js/wasm/wasm_exec.js       (copied from matching $GOROOT)
 *   - js/wasm/package.json       ({"type":"commonjs"} so Node.js 18+ can require() wasm_exec.js)
 *   - js/data/*                  (9 open-source dictionary tables from ../data/)
 *   - js/LICENSE & js/THIRD_PARTY_LICENSES
 *   - js/dist/{core.mjs, index.mjs, browser.mjs, index.cjs, index.d.ts, index.d.mts, browser.d.mts, index.d.cts}
 */
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const JS_DIR = path.resolve(__dirname, "..");
const REPO_ROOT = path.resolve(JS_DIR, "..");
const WASM_DIR = path.join(JS_DIR, "wasm");
const DATA_DST = path.join(JS_DIR, "data");
const DIST_DIR = path.join(JS_DIR, "dist");
const SRC_DIR = path.join(JS_DIR, "src");

const REQUIRED_DATA_FILES = [
  "lemmas.tsv.gz",
  "adj_forms.tsv.gz",
  "types.tsv.gz",
  "adj_noun.tsv.gz",
  "morph.tsv.gz",
  "alt_lemmas.tsv.gz",
  "paradigms.tsv.gz",
  "overrides.tsv",
  "manifest.json",
];

function findGo() {
  if (process.env.GO && fs.existsSync(process.env.GO)) {
    return process.env.GO;
  }
  const localGo = path.join(process.env.HOME || "", ".local", "bin", "go");
  if (fs.existsSync(localGo)) {
    return localGo;
  }
  return "go";
}

function buildWasm(goBin) {
  fs.mkdirSync(WASM_DIR, { recursive: true });
  const goroot = execFileSync(goBin, ["env", "GOROOT"], { encoding: "utf8" }).trim();
  const candidates = [
    path.join(goroot, "lib", "wasm", "wasm_exec.js"),
    path.join(goroot, "misc", "wasm", "wasm_exec.js"),
  ];
  const wasmExecSrc = candidates.find((p) => fs.existsSync(p));
  if (!wasmExecSrc) {
    throw new Error(`Could not find wasm_exec.js under GOROOT=${goroot}`);
  }
  fs.copyFileSync(wasmExecSrc, path.join(WASM_DIR, "wasm_exec.js"));
  // Mark wasm/ as CommonJS so require("./wasm/wasm_exec.js") works on Node.js 18 without ERR_REQUIRE_ESM.
  fs.writeFileSync(path.join(WASM_DIR, "package.json"), '{\n  "type": "commonjs"\n}\n', "utf8");

  const outWasm = path.join(WASM_DIR, "rulemma-thin.wasm");
  execFileSync(
    goBin,
    ["build", "-buildvcs=false", "-trimpath", "-ldflags=-s -w", "-o", outWasm, "./cmd/rulemma-wasm"],
    {
      cwd: REPO_ROOT,
      env: { ...process.env, GOOS: "js", GOARCH: "wasm" },
      stdio: "inherit",
    }
  );
  const sizeMB = (fs.statSync(outWasm).size / (1024 * 1024)).toFixed(2);
  console.log(`[js/build] Built wasm/rulemma-thin.wasm (${sizeMB} MB) + wasm_exec.js (GOROOT=${goroot})`);
}

function copyDataAndLicenses() {
  fs.mkdirSync(DATA_DST, { recursive: true });
  for (const name of REQUIRED_DATA_FILES) {
    const src = path.join(REPO_ROOT, "data", name);
    if (!fs.existsSync(src)) {
      throw new Error(`Missing required dictionary file: ${src}`);
    }
    fs.copyFileSync(src, path.join(DATA_DST, name));
  }
  for (const lic of ["LICENSE", "THIRD_PARTY_LICENSES"]) {
    const src = path.join(REPO_ROOT, lic);
    if (!fs.existsSync(src)) {
      throw new Error(`Missing required license file: ${src}`);
    }
    fs.copyFileSync(src, path.join(JS_DIR, lic));
  }
  console.log(`[js/build] Copied ${REQUIRED_DATA_FILES.length} dictionary files + LICENSE + THIRD_PARTY_LICENSES`);
}

function buildDist() {
  fs.mkdirSync(DIST_DIR, { recursive: true });
  for (const f of ["core.mjs", "index.mjs", "browser.mjs", "index.d.ts"]) {
    fs.copyFileSync(path.join(SRC_DIR, f), path.join(DIST_DIR, f));
  }
  // Emit dual ESM/CJS TypeScript declaration files for strict NodeNext resolution
  const dtsPath = path.join(SRC_DIR, "index.d.ts");
  for (const alias of ["index.d.mts", "browser.d.mts", "index.d.cts"]) {
    fs.copyFileSync(dtsPath, path.join(DIST_DIR, alias));
  }

  // Generate clean CommonJS bundle (`dist/index.cjs`) directly from core.mjs without external bundlers.
  const coreSrc = fs.readFileSync(path.join(SRC_DIR, "core.mjs"), "utf8");
  const coreBody = coreSrc
    .replace(/^export const /gm, "const ")
    .replace(/^export async function /gm, "async function ")
    .replace(/^export function /gm, "function ")
    .replace(/^export class /gm, "class ");

  const cjsBundle = `"use strict";
const { webcrypto } = require("node:crypto");
const fs = require("node:fs/promises");
const path = require("node:path");
const { fileURLToPath } = require("node:url");

${coreBody}

const PKG_ROOT = path.resolve(__dirname, "..");

async function readLocalOrUrlBytes(target, label) {
  if (target instanceof Uint8Array || target instanceof ArrayBuffer || ArrayBuffer.isView(target)) {
    return target;
  }
  if (target instanceof URL) {
    if (target.protocol === "file:") {
      return new Uint8Array(await fs.readFile(target));
    }
    if (target.protocol === "http:" || target.protocol === "https:") {
      const res = await fetch(target);
      if (!res.ok) throw new Error(\`Failed to fetch \${label} from \${target}: HTTP \${res.status}\`);
      return new Uint8Array(await res.arrayBuffer());
    }
    throw new Error(\`Unsupported URL protocol for \${label}: \${target.protocol}\`);
  }
  const str = String(target);
  if (/^https?:\\/\\//i.test(str)) {
    const res = await fetch(str);
    if (!res.ok) throw new Error(\`Failed to fetch \${label} from \${str}: HTTP \${res.status}\`);
    return new Uint8Array(await res.arrayBuffer());
  }
  return new Uint8Array(await fs.readFile(str));
}

function joinHttpUrl(base, name) {
  const u = base instanceof URL ? new URL(base.href) : new URL(String(base));
  const basePath = u.pathname.endsWith("/") ? u.pathname : u.pathname + "/";
  u.pathname = basePath + encodeURIComponent(name);
  u.hash = "";
  return u;
}

function resolveDataTarget(baseDir, name) {
  if (baseDir instanceof URL) {
    if (baseDir.protocol === "http:" || baseDir.protocol === "https:") {
      return joinHttpUrl(baseDir, name);
    }
    if (baseDir.protocol === "file:") {
      return path.join(fileURLToPath(baseDir), name);
    }
    throw new Error(\`Unsupported dataBaseUrl/dataDir URL protocol: \${baseDir.protocol}\`);
  }
  const str = String(baseDir);
  if (/^https?:\\/\\//i.test(str)) {
    return joinHttpUrl(str, name).href;
  }
  return path.join(str, name);
}

async function createRuLemma(options = {}) {
  const defaultWasmPath = path.join(PKG_ROOT, "wasm", "rulemma-thin.wasm");
  const defaultWasmExecPath = path.join(PKG_ROOT, "wasm", "wasm_exec.js");
  const defaultDataDir = path.join(PKG_ROOT, "data");

  let tableTargets = null;
  if (!options.files) {
    const tableNames = resolveTableList(options.tables, "full");
    const baseDir = options.dataBaseUrl ?? options.dataDir ?? defaultDataDir;
    tableTargets = tableNames.map((name) => [name, resolveDataTarget(baseDir, name)]);
  }

  const ensureGo = async () => {
    if (!globalThis.crypto) {
      globalThis.crypto = webcrypto;
    }
    if (typeof globalThis.Go === "function") return;
    const execPath = options.wasmExecPath ? String(options.wasmExecPath) : defaultWasmExecPath;
    require(execPath);
  };

  const loadWasm = async () => {
    const target = options.wasm ?? options.wasmUrl ?? defaultWasmPath;
    return readLocalOrUrlBytes(target, "rulemma-thin.wasm");
  };

  const filesPromise = options.files
    ? Promise.resolve(options.files)
    : Promise.all(
        tableTargets.map(async ([name, src]) => [name, await readLocalOrUrlBytes(src, name)])
      ).then((entries) => Object.fromEntries(entries));

  const [bridge, files] = await Promise.all([bootWasmRuntime(loadWasm, ensureGo), filesPromise]);
  return applyCreateOptionsAndOverrides(bridge, files, options);
}

module.exports = {
  CORE_TABLES,
  LAZY_TABLES,
  ALL_TABLES,
  RuLemma,
  createRuLemma,
};
`;

  fs.writeFileSync(path.join(DIST_DIR, "index.cjs"), cjsBundle, "utf8");
  console.log("[js/build] Built dist/{core.mjs, index.mjs, browser.mjs, index.cjs, index.d.ts, *.d.mts/*.d.cts}");
}

function main() {
  const goBin = findGo();
  buildWasm(goBin);
  copyDataAndLicenses();
  buildDist();
}

main();
