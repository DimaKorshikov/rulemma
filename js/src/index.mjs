/**
 * Node.js 18+ ESM entry point for rulemma (loads bundled WASM and dictionaries automatically).
 */
import { webcrypto } from "node:crypto";
import fs from "node:fs/promises";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

import {
  ALL_TABLES,
  CORE_TABLES,
  LAZY_TABLES,
  RuLemma,
  applyCreateOptionsAndOverrides,
  bootWasmRuntime,
  resolveTableList,
} from "./core.mjs";

export { ALL_TABLES, CORE_TABLES, LAZY_TABLES, RuLemma };

const __dirname = path.dirname(fileURLToPath(import.meta.url));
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
      if (!res.ok) throw new Error(`Failed to fetch ${label} from ${target}: HTTP ${res.status}`);
      return new Uint8Array(await res.arrayBuffer());
    }
    throw new Error(`Unsupported URL protocol for ${label}: ${target.protocol}`);
  }
  const str = String(target);
  if (/^https?:\/\//i.test(str)) {
    const res = await fetch(str);
    if (!res.ok) throw new Error(`Failed to fetch ${label} from ${str}: HTTP ${res.status}`);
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
    throw new Error(`Unsupported dataBaseUrl/dataDir URL protocol: ${baseDir.protocol}`);
  }
  const str = String(baseDir);
  if (/^https?:\/\//i.test(str)) {
    return joinHttpUrl(str, name).href;
  }
  return path.join(str, name);
}

/**
 * Create a RuLemma instance in Node.js 18+.
 * Loads bundled `wasm/rulemma-thin.wasm` and `data/*` locally with zero network requests.
 */
export async function createRuLemma(options = {}) {
  const defaultWasmPath = path.join(PKG_ROOT, "wasm", "rulemma-thin.wasm");
  const defaultWasmExecPath = path.join(PKG_ROOT, "wasm", "wasm_exec.js");
  const defaultDataDir = path.join(PKG_ROOT, "data");

  // Validate options before starting async WASM boot so bad arguments never leave unhandled rejections.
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
    const req = createRequire(import.meta.url);
    const execPath = options.wasmExecPath ? String(options.wasmExecPath) : defaultWasmExecPath;
    req(execPath);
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
