/**
 * Browser / Web Worker entry point for rulemma (zero Node.js imports).
 */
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

async function fetchBytes(url, label) {
  const res = await fetch(url);
  if (!res.ok) {
    throw new Error(`Failed to fetch ${label} from ${url}: HTTP ${res.status}`);
  }
  return new Uint8Array(await res.arrayBuffer());
}

function joinUrl(base, name) {
  if (base instanceof URL) {
    const u = new URL(base.href);
    const basePath = u.pathname.endsWith("/") ? u.pathname : u.pathname + "/";
    u.pathname = basePath + encodeURIComponent(name);
    u.hash = "";
    return u.href;
  }
  const s = String(base);
  if (/^https?:\/\//i.test(s)) {
    const u = new URL(s);
    const basePath = u.pathname.endsWith("/") ? u.pathname : u.pathname + "/";
    u.pathname = basePath + encodeURIComponent(name);
    u.hash = "";
    return u.href;
  }
  const hashIdx = s.indexOf("#");
  const noHash = hashIdx >= 0 ? s.slice(0, hashIdx) : s;
  const qIdx = noHash.indexOf("?");
  const rawPath = qIdx >= 0 ? noHash.slice(0, qIdx) : noHash;
  const rawQuery = qIdx >= 0 ? noHash.slice(qIdx) : "";
  const joinedPath = (rawPath.endsWith("/") ? rawPath : rawPath + "/") + encodeURIComponent(name);
  return joinedPath + rawQuery;
}

/**
 * Create a RuLemma instance in a browser or Web Worker.
 *
 * Requires `wasm_exec.js` to be loaded beforehand (providing `globalThis.Go`)
 * and `wasmUrl` + `dataBaseUrl` (or explicit `wasm` / `files` byte buffers).
 */
export async function createRuLemma(options = {}) {
  // Validate all arguments synchronously before launching async WASM boot or fetch
  // so invalid options never leave an unhandled Promise rejection.
  const hasRawWasm =
    options.wasm instanceof Uint8Array ||
    options.wasm instanceof ArrayBuffer ||
    ArrayBuffer.isView(options.wasm);
  const wasmUrl = options.wasmUrl ?? (!hasRawWasm ? options.wasm : undefined);
  if (!hasRawWasm && !wasmUrl) {
    throw new Error(
      "In browser environments, pass { wasmUrl, dataBaseUrl } or explicit { wasm, files } byte buffers to createRuLemma()."
    );
  }

  let tableNames = null;
  let baseUrl = null;
  if (!options.files) {
    baseUrl = options.dataBaseUrl ?? options.dataDir;
    if (!baseUrl) {
      throw new Error("In browser environments, pass dataBaseUrl (or explicit files) to createRuLemma().");
    }
    tableNames = resolveTableList(options.tables, "core");
  }

  const loadWasm = async () => (hasRawWasm ? options.wasm : fetchBytes(wasmUrl, "rulemma-thin.wasm"));

  const filesPromise = options.files
    ? Promise.resolve(options.files)
    : Promise.all(
        tableNames.map(async (name) => [name, await fetchBytes(joinUrl(baseUrl, name), name)])
      ).then((entries) => Object.fromEntries(entries));

  const [bridge, files] = await Promise.all([bootWasmRuntime(loadWasm), filesPromise]);
  return applyCreateOptionsAndOverrides(bridge, files, options);
}
