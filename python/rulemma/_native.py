"""Low-level ctypes binding to the Go C-shared library (`librulemma.so` / `.dylib` / `.dll`)."""
from __future__ import annotations

import ctypes
import json
import os
import platform
from pathlib import Path
from typing import Any, Iterable, Sequence

EXPECTED_ABI_VERSION = 1

# Track PID where the Go CGO shared library was first loaded in this process tree.
# Go's runtime spawns background threads on library init; calling into Go after os.fork()
# in a child process can deadlock. Track _LOADED_PID to fail fast with a clear error and
# prevent __del__/close() from deadlocking on child exit.
_LOADED_PID: int | None = None

_SOURCE_NAMES = {
    0: "oov",
    1: "dict",
    2: "override",
    3: "rule",
}


def check_fork_safety(*, allow_skip: bool = False) -> bool:
    """Verify current PID matches the PID that loaded librulemma (guards against os.fork() after load).

    Returns True when safe to call CGO. When called in a forked child after parent load:
    - if allow_skip=True (used in close()/__del__), returns False without entering Go;
    - otherwise raises RuntimeError advising multiprocessing 'spawn' or loading after fork.
    """
    if _LOADED_PID is not None and os.getpid() != _LOADED_PID:
        if allow_skip:
            return False
        raise RuntimeError(
            f"rulemma native library was loaded in parent PID {_LOADED_PID} before os.fork() "
            f"(current PID {os.getpid()}). Calling Go CGO after fork() can deadlock; "
            "use multiprocessing.get_context('spawn') or initialize RuLemma() only after fork()."
        )
    return True


def _lib_filename() -> str:
    s = platform.system()
    if s == "Darwin":
        return "librulemma.dylib"
    if s == "Windows":
        return "rulemma.dll"
    return "librulemma.so"


def find_shared_library(explicit: str | Path | None = None) -> Path | None:
    if explicit is not None:
        p = Path(explicit)
        return p if p.exists() else None
    fname = _lib_filename()
    pkg_dir = Path(__file__).resolve().parent
    repo_root = pkg_dir.parents[1]
    for cand in (pkg_dir / fname, repo_root / "bin" / fname, repo_root / fname):
        if cand.exists():
            return cand
    return None


def _encode_stopwords(stopwords: Iterable[str] | None) -> bytes | None:
    if stopwords is None:
        return None
    words = [str(w).strip() for w in stopwords if str(w).strip()]
    _reject_nul(*words)
    return "\n".join(words).encode("utf-8")


def _reject_nul(*values: str) -> None:
    """Reject embedded NUL bytes before crossing C-ABI v1 NUL-terminated char* boundaries."""
    for v in values:
        if "\x00" in v:
            raise ValueError("rulemma C-ABI string arguments must not contain NUL bytes")


class NativeLib:
    """Thin ctypes facade with safe UTF-8 conversion and automatic C-string freeing."""

    def __init__(self, lib_path: Path) -> None:
        global _LOADED_PID
        check_fork_safety()
        self.path = lib_path
        dll_dir_handle = None
        if platform.system() == "Windows" and hasattr(os, "add_dll_directory"):
            try:
                dll_dir_handle = os.add_dll_directory(str(lib_path.resolve().parent))
            except OSError:
                dll_dir_handle = None
        try:
            lib = ctypes.CDLL(str(lib_path))
        finally:
            if dll_dir_handle is not None:
                dll_dir_handle.close()
        if _LOADED_PID is None:
            _LOADED_PID = os.getpid()
        self._lib = lib

        # Always declare restype = c_void_p for heap-allocated *char so ctypes does NOT lose the pointer before free!
        # All C strings allocated inside Go/CGO MUST be freed via rulemma_free_str (portable across Linux/macOS/Windows).
        lib.rulemma_last_error.argtypes = []
        lib.rulemma_last_error.restype = ctypes.c_void_p

        lib.rulemma_free_str.argtypes = [ctypes.c_void_p]
        lib.rulemma_free_str.restype = None

        # Check C-ABI version (added in v0.2.1; tolerate pre-0.2.1 libs gracefully for backward compatibility)
        self.abi_version: int = 0
        self.version: str = "0.2.0"
        if hasattr(lib, "rulemma_abi_version"):
            lib.rulemma_abi_version.argtypes = []
            lib.rulemma_abi_version.restype = ctypes.c_int
            self.abi_version = int(lib.rulemma_abi_version())
            if self.abi_version != EXPECTED_ABI_VERSION:
                raise RuntimeError(
                    f"Incompatible librulemma ABI version {self.abi_version} "
                    f"(expected {EXPECTED_ABI_VERSION}). Rebuild with: make build-lib"
                )
        if hasattr(lib, "rulemma_version"):
            lib.rulemma_version.argtypes = []
            lib.rulemma_version.restype = ctypes.c_void_p
            self.version = self._take_str(lib.rulemma_version())

        lib.rulemma_load.argtypes = [ctypes.c_char_p, ctypes.c_char_p]
        lib.rulemma_load.restype = ctypes.c_int64

        self._has_load_ex = hasattr(lib, "rulemma_load_ex")
        if self._has_load_ex:
            lib.rulemma_load_ex.argtypes = [ctypes.c_char_p, ctypes.c_char_p]
            lib.rulemma_load_ex.restype = ctypes.c_int64

        self._has_with_overrides = hasattr(lib, "rulemma_with_overrides")
        if self._has_with_overrides:
            lib.rulemma_with_overrides.argtypes = [ctypes.c_int64, ctypes.c_char_p]
            lib.rulemma_with_overrides.restype = ctypes.c_int64

        self._has_with_overrides_json = hasattr(lib, "rulemma_with_overrides_json")
        if self._has_with_overrides_json:
            lib.rulemma_with_overrides_json.argtypes = [ctypes.c_int64, ctypes.c_char_p]
            lib.rulemma_with_overrides_json.restype = ctypes.c_int64

        self._has_load_ex2 = hasattr(lib, "rulemma_load_ex2")
        if self._has_load_ex2:
            lib.rulemma_load_ex2.argtypes = [ctypes.c_char_p, ctypes.c_char_p, ctypes.POINTER(ctypes.c_void_p)]
            lib.rulemma_load_ex2.restype = ctypes.c_int64

        self._has_with_overrides_err = hasattr(lib, "rulemma_with_overrides_err")
        if self._has_with_overrides_err:
            lib.rulemma_with_overrides_err.argtypes = [ctypes.c_int64, ctypes.c_char_p, ctypes.POINTER(ctypes.c_void_p)]
            lib.rulemma_with_overrides_err.restype = ctypes.c_int64

        self._has_with_overrides_json_err = hasattr(lib, "rulemma_with_overrides_json_err")
        if self._has_with_overrides_json_err:
            lib.rulemma_with_overrides_json_err.argtypes = [ctypes.c_int64, ctypes.c_char_p, ctypes.POINTER(ctypes.c_void_p)]
            lib.rulemma_with_overrides_json_err.restype = ctypes.c_int64

        self._has_v05_meta = (
            hasattr(lib, "rulemma_version_info_json")
            and hasattr(lib, "rulemma_fingerprint")
            and hasattr(lib, "rulemma_normalize_homoglyphs_batch")
            and hasattr(lib, "rulemma_noun_to_adjs")
            and hasattr(lib, "rulemma_adj_noun_pairs_json")
            and hasattr(lib, "rulemma_is_known_batch")
        )
        if self._has_v05_meta:
            lib.rulemma_version_info_json.argtypes = [ctypes.c_int64]
            lib.rulemma_version_info_json.restype = ctypes.c_void_p

            lib.rulemma_fingerprint.argtypes = [ctypes.c_int64, ctypes.c_char_p]
            lib.rulemma_fingerprint.restype = ctypes.c_void_p

            lib.rulemma_normalize_homoglyphs_batch.argtypes = [
                ctypes.c_char_p,
                ctypes.c_int,
                ctypes.c_int,
                ctypes.POINTER(ctypes.c_int),
            ]
            lib.rulemma_normalize_homoglyphs_batch.restype = ctypes.c_void_p

            lib.rulemma_noun_to_adjs.argtypes = [ctypes.c_int64, ctypes.c_char_p]
            lib.rulemma_noun_to_adjs.restype = ctypes.c_void_p

            lib.rulemma_adj_noun_pairs_json.argtypes = [ctypes.c_int64]
            lib.rulemma_adj_noun_pairs_json.restype = ctypes.c_void_p

            lib.rulemma_is_known_batch.argtypes = [
                ctypes.c_int64,
                ctypes.c_char_p,
                ctypes.c_int,
                ctypes.POINTER(ctypes.c_int),
            ]
            lib.rulemma_is_known_batch.restype = ctypes.c_void_p

        self._has_v07_batch = (
            hasattr(lib, "rulemma_analyze_batch")
            and hasattr(lib, "rulemma_word_candidates_batch")
            and hasattr(lib, "rulemma_adj_to_noun_batch")
        )
        if self._has_v07_batch:
            for fn_name in (
                "rulemma_analyze_batch",
                "rulemma_word_candidates_batch",
                "rulemma_adj_to_noun_batch",
            ):
                fn = getattr(lib, fn_name)
                fn.argtypes = [
                    ctypes.c_int64,
                    ctypes.c_char_p,
                    ctypes.c_int,
                    ctypes.POINTER(ctypes.c_int),
                ]
                fn.restype = ctypes.c_void_p

        lib.rulemma_free.argtypes = [ctypes.c_int64]
        lib.rulemma_free.restype = None

        lib.rulemma_stats.argtypes = [
            ctypes.c_int64,
            ctypes.POINTER(ctypes.c_int64),
            ctypes.POINTER(ctypes.c_int64),
            ctypes.POINTER(ctypes.c_int64),
            ctypes.POINTER(ctypes.c_int64),
            ctypes.POINTER(ctypes.c_int64),
        ]
        lib.rulemma_stats.restype = ctypes.c_int

        for fn_name in ("rulemma_word", "rulemma_lemmatize", "rulemma_lemma_key", "rulemma_semantic_key"):
            fn = getattr(lib, fn_name)
            fn.argtypes = [ctypes.c_int64, ctypes.c_char_p]
            fn.restype = ctypes.c_void_p

        self._has_normalize = hasattr(lib, "rulemma_normalize_phrase")
        if self._has_normalize:
            lib.rulemma_normalize_phrase.argtypes = [ctypes.c_char_p, ctypes.c_int]
            lib.rulemma_normalize_phrase.restype = ctypes.c_void_p

        self._has_lookup_word = hasattr(lib, "rulemma_lookup_word")
        if self._has_lookup_word:
            lib.rulemma_lookup_word.argtypes = [ctypes.c_int64, ctypes.c_char_p, ctypes.POINTER(ctypes.c_int)]
            lib.rulemma_lookup_word.restype = ctypes.c_void_p

        self._has_dict_version = hasattr(lib, "rulemma_dict_version")
        if self._has_dict_version:
            lib.rulemma_dict_version.argtypes = [ctypes.c_int64]
            lib.rulemma_dict_version.restype = ctypes.c_void_p

        self._has_v03_tech = (
            hasattr(lib, "rulemma_normalize_homoglyphs")
            and hasattr(lib, "rulemma_tokenize_tech")
            and hasattr(lib, "rulemma_key_ex")
            and hasattr(lib, "rulemma_batch_ex")
        )
        if self._has_v03_tech:
            lib.rulemma_normalize_homoglyphs.argtypes = [ctypes.c_char_p]
            lib.rulemma_normalize_homoglyphs.restype = ctypes.c_void_p

            lib.rulemma_tokenize_tech.argtypes = [ctypes.c_char_p, ctypes.c_char_p]
            lib.rulemma_tokenize_tech.restype = ctypes.c_void_p

            lib.rulemma_key_ex.argtypes = [ctypes.c_int64, ctypes.c_char_p, ctypes.c_char_p]
            lib.rulemma_key_ex.restype = ctypes.c_void_p

            lib.rulemma_batch_ex.argtypes = [
                ctypes.c_int64,
                ctypes.c_char_p,
                ctypes.c_int,
                ctypes.c_char_p,
                ctypes.c_int,
                ctypes.POINTER(ctypes.c_int),
            ]
            lib.rulemma_batch_ex.restype = ctypes.c_void_p

        self._has_batch_all_ex = hasattr(lib, "rulemma_batch_all_ex")
        if self._has_batch_all_ex:
            lib.rulemma_batch_all_ex.argtypes = [
                ctypes.c_int64,
                ctypes.c_char_p,
                ctypes.c_int,
                ctypes.c_char_p,
                ctypes.c_int,
                ctypes.POINTER(ctypes.c_int),
            ]
            lib.rulemma_batch_all_ex.restype = ctypes.c_void_p

        self._has_v03_morph = (
            hasattr(lib, "rulemma_analyze") and hasattr(lib, "rulemma_prep_governs")
        )
        if self._has_v03_morph:
            lib.rulemma_analyze.argtypes = [ctypes.c_int64, ctypes.c_char_p]
            lib.rulemma_analyze.restype = ctypes.c_void_p

            lib.rulemma_prep_governs.argtypes = [ctypes.c_int64, ctypes.c_char_p, ctypes.c_char_p]
            lib.rulemma_prep_governs.restype = ctypes.c_int

        self._has_v03_inflect = (
            hasattr(lib, "rulemma_inflect")
            and hasattr(lib, "rulemma_inflect_adj")
            and hasattr(lib, "rulemma_inflect_phrase")
            and hasattr(lib, "rulemma_all_forms")
            and hasattr(lib, "rulemma_agree_number")
            and hasattr(lib, "rulemma_preposition")
        )
        if self._has_v03_inflect:
            lib.rulemma_inflect.argtypes = [
                ctypes.c_int64, ctypes.c_char_p, ctypes.c_char_p, ctypes.c_char_p, ctypes.POINTER(ctypes.c_int)
            ]
            lib.rulemma_inflect.restype = ctypes.c_void_p

            lib.rulemma_inflect_adj.argtypes = [
                ctypes.c_int64, ctypes.c_char_p, ctypes.c_char_p, ctypes.c_char_p, ctypes.c_char_p,
                ctypes.c_int, ctypes.POINTER(ctypes.c_int)
            ]
            lib.rulemma_inflect_adj.restype = ctypes.c_void_p

            lib.rulemma_inflect_phrase.argtypes = [
                ctypes.c_int64, ctypes.c_char_p, ctypes.c_char_p, ctypes.c_char_p, ctypes.POINTER(ctypes.c_int)
            ]
            lib.rulemma_inflect_phrase.restype = ctypes.c_void_p

            lib.rulemma_all_forms.argtypes = [ctypes.c_int64, ctypes.c_char_p]
            lib.rulemma_all_forms.restype = ctypes.c_void_p

            lib.rulemma_agree_number.argtypes = [ctypes.c_int64, ctypes.c_double, ctypes.c_char_p]
            lib.rulemma_agree_number.restype = ctypes.c_void_p

            lib.rulemma_preposition.argtypes = [ctypes.c_char_p, ctypes.c_char_p]
            lib.rulemma_preposition.restype = ctypes.c_void_p

        self._has_v062_inflect_ex = (
            hasattr(lib, "rulemma_inflect_ex")
            and hasattr(lib, "rulemma_inflect_phrase_ex")
            and hasattr(lib, "rulemma_agree_number_ex")
        )
        if self._has_v062_inflect_ex:
            lib.rulemma_inflect_ex.argtypes = [
                ctypes.c_int64, ctypes.c_char_p, ctypes.c_char_p, ctypes.c_char_p,
                ctypes.c_char_p, ctypes.POINTER(ctypes.c_int),
            ]
            lib.rulemma_inflect_ex.restype = ctypes.c_void_p

            lib.rulemma_inflect_phrase_ex.argtypes = [
                ctypes.c_int64, ctypes.c_char_p, ctypes.c_char_p, ctypes.c_char_p,
                ctypes.c_char_p, ctypes.POINTER(ctypes.c_int),
            ]
            lib.rulemma_inflect_phrase_ex.restype = ctypes.c_void_p

            lib.rulemma_agree_number_ex.argtypes = [
                ctypes.c_int64, ctypes.c_double, ctypes.c_char_p, ctypes.c_char_p,
            ]
            lib.rulemma_agree_number_ex.restype = ctypes.c_void_p

        self._has_stop_api = (
            hasattr(lib, "rulemma_lemma_key_stop")
            and hasattr(lib, "rulemma_semantic_key_stop")
            and hasattr(lib, "rulemma_batch_stop")
        )
        if self._has_stop_api:
            lib.rulemma_lemma_key_stop.argtypes = [ctypes.c_int64, ctypes.c_char_p, ctypes.c_char_p]
            lib.rulemma_lemma_key_stop.restype = ctypes.c_void_p

            lib.rulemma_semantic_key_stop.argtypes = [ctypes.c_int64, ctypes.c_char_p, ctypes.c_char_p]
            lib.rulemma_semantic_key_stop.restype = ctypes.c_void_p

            lib.rulemma_batch_stop.argtypes = [
                ctypes.c_int64,
                ctypes.c_char_p,
                ctypes.c_int,
                ctypes.c_int,
                ctypes.c_char_p,
                ctypes.c_int,
                ctypes.POINTER(ctypes.c_int),
            ]
            lib.rulemma_batch_stop.restype = ctypes.c_void_p

        lib.rulemma_adj_to_noun.argtypes = [ctypes.c_int64, ctypes.c_char_p, ctypes.POINTER(ctypes.c_int)]
        lib.rulemma_adj_to_noun.restype = ctypes.c_void_p

        lib.rulemma_agree_adjective.argtypes = [
            ctypes.c_int64, ctypes.c_char_p, ctypes.c_char_p, ctypes.POINTER(ctypes.c_int)
        ]
        lib.rulemma_agree_adjective.restype = ctypes.c_void_p

        lib.rulemma_build_seo_name.argtypes = [
            ctypes.c_int64,
            ctypes.c_char_p,
            ctypes.c_char_p,
            ctypes.c_char_p,
            ctypes.c_int,
            ctypes.POINTER(ctypes.c_int),
            ctypes.POINTER(ctypes.c_int),
        ]
        lib.rulemma_build_seo_name.restype = ctypes.c_void_p

        lib.rulemma_batch.argtypes = [
            ctypes.c_int64,
            ctypes.c_char_p,
            ctypes.c_int,
            ctypes.c_int,
            ctypes.c_int,
            ctypes.POINTER(ctypes.c_int),
        ]
        lib.rulemma_batch.restype = ctypes.c_void_p

    def _free_ptr(self, ptr: int) -> None:
        self._lib.rulemma_free_str(ptr)

    def _take_str(self, ptr: int | None) -> str:
        if not ptr:
            return ""
        try:
            raw = ctypes.string_at(ptr)
            return raw.decode("utf-8")
        finally:
            self._free_ptr(ptr)

    def _take_bytes_n(self, ptr: int | None, n: int) -> str:
        if not ptr:
            return ""
        try:
            raw = ctypes.string_at(ptr, n)
            return raw.decode("utf-8")
        finally:
            self._free_ptr(ptr)

    def load(self, data_dir: str, overrides: str | Sequence[str] = "") -> int:
        check_fork_safety()
        data_dir = os.fspath(data_dir)
        _reject_nul(data_dir)
        if isinstance(overrides, (list, tuple)):
            paths = [os.fspath(p) for p in overrides if os.fspath(p)]
        else:
            s = os.fspath(overrides) if overrides else ""
            paths = [s] if s else []
        for p in paths:
            if "\x00" in p:
                raise ValueError("overrides path must not contain NUL byte")
        if self._has_load_ex2:
            ov_b = json.dumps(paths, ensure_ascii=False).encode("utf-8") if paths else None
            err_ptr = ctypes.c_void_p(0)
            h = int(self._lib.rulemma_load_ex2(data_dir.encode("utf-8"), ov_b, ctypes.byref(err_ptr)))
            err = self._take_str(err_ptr.value) if err_ptr.value else ""
            if h == 0:
                raise RuntimeError(f"rulemma_load_ex2 failed ({data_dir}): {err}")
            return h
        if len(paths) > 1:
            if not self._has_load_ex:
                raise RuntimeError("Multiple overrides files require librulemma v0.4.4+ (rebuild with: make build-lib)")
            ov_b = json.dumps(paths, ensure_ascii=False).encode("utf-8")
            h = int(self._lib.rulemma_load_ex(data_dir.encode("utf-8"), ov_b))
            if h == 0:
                err = self._take_str(self._lib.rulemma_last_error())
                raise RuntimeError(f"rulemma_load_ex failed ({data_dir}): {err}")
            return h
        ov_b = paths[0].encode("utf-8") if paths else None
        h = int(self._lib.rulemma_load(data_dir.encode("utf-8"), ov_b))
        if h == 0:
            err = self._take_str(self._lib.rulemma_last_error())
            raise RuntimeError(f"rulemma_load failed ({data_dir}): {err}")
        return h

    def with_overrides(self, handle: int, paths: Sequence[str]) -> int:
        check_fork_safety()
        if not self._has_with_overrides and not self._has_with_overrides_err:
            raise RuntimeError("with_overrides() requires librulemma v0.4.4+ (rebuild with: make build-lib)")
        clean = [os.fspath(p) for p in paths if os.fspath(p)]
        for p in clean:
            if "\x00" in p:
                raise ValueError("overrides path must not contain NUL byte")
        ov_b = json.dumps(clean, ensure_ascii=False).encode("utf-8") if clean else None
        if self._has_with_overrides_err:
            err_ptr = ctypes.c_void_p(0)
            h = int(self._lib.rulemma_with_overrides_err(handle, ov_b, ctypes.byref(err_ptr)))
            err = self._take_str(err_ptr.value) if err_ptr.value else ""
            if h == 0:
                raise RuntimeError(f"rulemma_with_overrides failed: {err}")
            return h
        h = int(self._lib.rulemma_with_overrides(handle, ov_b))
        if h == 0:
            err = self._take_str(self._lib.rulemma_last_error())
            raise RuntimeError(f"rulemma_with_overrides failed: {err}")
        return h

    def with_overrides_map(self, handle: int, entries: dict[str, str]) -> int:
        check_fork_safety()
        if not self._has_with_overrides_json and not self._has_with_overrides_json_err:
            raise RuntimeError("with_overrides_map() requires librulemma v0.4.4+ (rebuild with: make build-lib)")
        validated: dict[str, str] = {}
        for k, v in entries.items():
            if not isinstance(k, str) or not isinstance(v, str):
                raise TypeError("override keys and values must be str")
            if "\x00" in k or "\x00" in v:
                raise ValueError("override keys and values must not contain NUL byte")
            validated[k] = v
        payload = json.dumps(validated, ensure_ascii=False).encode("utf-8")
        if self._has_with_overrides_json_err:
            err_ptr = ctypes.c_void_p(0)
            h = int(self._lib.rulemma_with_overrides_json_err(handle, payload, ctypes.byref(err_ptr)))
            err = self._take_str(err_ptr.value) if err_ptr.value else ""
            if h == 0:
                raise RuntimeError(f"rulemma_with_overrides_json failed: {err}")
            return h
        h = int(self._lib.rulemma_with_overrides_json(handle, payload))
        if h == 0:
            err = self._take_str(self._lib.rulemma_last_error())
            raise RuntimeError(f"rulemma_with_overrides_json failed: {err}")
        return h

    def free(self, handle: int) -> None:
        if handle and check_fork_safety(allow_skip=True):
            self._lib.rulemma_free(handle)

    def stats(self, handle: int) -> dict[str, int]:
        check_fork_safety()
        a, b, c, d, e = (ctypes.c_int64() for _ in range(5))
        ok = self._lib.rulemma_stats(handle, ctypes.byref(a), ctypes.byref(b), ctypes.byref(c), ctypes.byref(d), ctypes.byref(e))
        if not ok:
            raise RuntimeError("invalid rulemma handle")
        return {
            "lemmas": int(a.value),
            "types": int(b.value),
            "adj_forms": int(c.value),
            "adj_noun": int(d.value),
            "overrides": int(e.value),
        }

    def normalize_phrase(self, text: str, *, keep_yo: bool = False) -> str:
        check_fork_safety()
        _reject_nul(text)
        if not self._has_normalize:
            raise RuntimeError("librulemma does not export rulemma_normalize_phrase; rebuild with: make build-lib")
        return self._take_str(self._lib.rulemma_normalize_phrase(text.encode("utf-8"), 1 if keep_yo else 0))

    def normalize_homoglyphs(self, text: str) -> str:
        check_fork_safety()
        _reject_nul(text)
        if not self._has_v03_tech:
            raise RuntimeError("librulemma does not export rulemma_normalize_homoglyphs; rebuild with: make build-lib")
        return self._take_str(self._lib.rulemma_normalize_homoglyphs(text.encode("utf-8")))

    def tokenize_tech(self, text: str, opts: dict[str, Any]) -> list[dict[str, Any]]:
        check_fork_safety()
        _reject_nul(text)
        if not self._has_v03_tech:
            raise RuntimeError("librulemma does not export rulemma_tokenize_tech; rebuild with: make build-lib")
        opts_b = json.dumps(opts, ensure_ascii=False).encode("utf-8")
        raw = self._take_str(self._lib.rulemma_tokenize_tech(text.encode("utf-8"), opts_b))
        return json.loads(raw) if raw else []

    def key_ex(self, handle: int, text: str, opts: dict[str, Any]) -> str:
        check_fork_safety()
        _reject_nul(text)
        if not self._has_v03_tech:
            raise RuntimeError("librulemma does not export rulemma_key_ex; rebuild with: make build-lib")
        opts_b = json.dumps(opts, ensure_ascii=False).encode("utf-8")
        return self._take_str(self._lib.rulemma_key_ex(handle, text.encode("utf-8"), opts_b))

    def batch_ex(self, handle: int, texts: list[str], opts: dict[str, Any], workers: int) -> list[str]:
        check_fork_safety()
        if not texts:
            return []
        if not self._has_v03_tech:
            raise RuntimeError("librulemma does not export rulemma_batch_ex; rebuild with: make build-lib")
        payload = "\n".join(str(t).replace("\n", " ").replace("\r", " ") for t in texts).encode("utf-8")
        opts_b = json.dumps(opts, ensure_ascii=False).encode("utf-8")
        out_len = ctypes.c_int(0)
        ptr = self._lib.rulemma_batch_ex(
            handle, payload, len(payload), opts_b, int(workers), ctypes.byref(out_len)
        )
        joined = self._take_bytes_n(ptr, int(out_len.value))
        return joined.split("\n")

    def batch_all_ex(self, handle: int, texts: list[str], opts: dict[str, Any], workers: int) -> list[str]:
        check_fork_safety()
        if not texts:
            return []
        if not self._has_batch_all_ex:
            raise RuntimeError("librulemma does not export rulemma_batch_all_ex; rebuild with: make build-lib")
        payload = "\n".join(str(t).replace("\n", " ").replace("\r", " ") for t in texts).encode("utf-8")
        opts_b = json.dumps(opts, ensure_ascii=False).encode("utf-8")
        out_len = ctypes.c_int(0)
        ptr = self._lib.rulemma_batch_all_ex(
            handle, payload, len(payload), opts_b, int(workers), ctypes.byref(out_len)
        )
        joined = self._take_bytes_n(ptr, int(out_len.value))
        return joined.split("\n")

    def word(self, handle: int, w: str) -> str:
        check_fork_safety()
        _reject_nul(w)
        return self._take_str(self._lib.rulemma_word(handle, w.encode("utf-8")))

    def lookup_word(self, handle: int, w: str) -> tuple[str, str]:
        check_fork_safety()
        _reject_nul(w)
        if not self._has_lookup_word:
            raise RuntimeError("librulemma does not export rulemma_lookup_word; rebuild with: make build-lib")
        src = ctypes.c_int(0)
        res = self._take_str(self._lib.rulemma_lookup_word(handle, w.encode("utf-8"), ctypes.byref(src)))
        return res, _SOURCE_NAMES.get(int(src.value), "oov")

    def dict_version(self, handle: int) -> str:
        check_fork_safety()
        if not self._has_dict_version:
            return ""
        return self._take_str(self._lib.rulemma_dict_version(handle))

    def lemmatize(self, handle: int, text: str) -> str:
        check_fork_safety()
        _reject_nul(text)
        return self._take_str(self._lib.rulemma_lemmatize(handle, text.encode("utf-8")))

    def lemma_key(self, handle: int, text: str) -> str:
        check_fork_safety()
        _reject_nul(text)
        return self._take_str(self._lib.rulemma_lemma_key(handle, text.encode("utf-8")))

    def lemma_key_stop(self, handle: int, text: str, stopwords: Iterable[str] | None) -> str:
        check_fork_safety()
        _reject_nul(text)
        if stopwords is None:
            return self.lemma_key(handle, text)
        if not self._has_stop_api:
            raise RuntimeError("librulemma does not export rulemma_lemma_key_stop; rebuild with: make build-lib")
        stop_b = _encode_stopwords(stopwords)
        return self._take_str(self._lib.rulemma_lemma_key_stop(handle, text.encode("utf-8"), stop_b))

    def semantic_key(self, handle: int, text: str) -> str:
        check_fork_safety()
        _reject_nul(text)
        return self._take_str(self._lib.rulemma_semantic_key(handle, text.encode("utf-8")))

    def semantic_key_stop(self, handle: int, text: str, stopwords: Iterable[str] | None) -> str:
        check_fork_safety()
        _reject_nul(text)
        if stopwords is None:
            return self.semantic_key(handle, text)
        if not self._has_stop_api:
            raise RuntimeError("librulemma does not export rulemma_semantic_key_stop; rebuild with: make build-lib")
        stop_b = _encode_stopwords(stopwords)
        return self._take_str(self._lib.rulemma_semantic_key_stop(handle, text.encode("utf-8"), stop_b))

    def adj_to_noun(self, handle: int, w: str) -> tuple[str, bool]:
        check_fork_safety()
        _reject_nul(w)
        matched = ctypes.c_int(0)
        res = self._take_str(self._lib.rulemma_adj_to_noun(handle, w.encode("utf-8"), ctypes.byref(matched)))
        return res, bool(matched.value)

    def agree_adjective(self, handle: int, adj: str, product_type: str) -> tuple[str, bool]:
        check_fork_safety()
        _reject_nul(adj, product_type)
        changed = ctypes.c_int(0)
        res = self._take_str(
            self._lib.rulemma_agree_adjective(handle, adj.encode("utf-8"), product_type.encode("utf-8"), ctypes.byref(changed))
        )
        return res, bool(changed.value)

    def build_seo_name(self, handle: int, base_name: str, product_type: str, keywords: list[str], max_len: int = 100) -> tuple[str, int, int]:
        check_fork_safety()
        _reject_nul(base_name, product_type, *keywords)
        added = ctypes.c_int(0)
        agreed = ctypes.c_int(0)
        kw_s = "\n".join(keywords).encode("utf-8")
        res = self._take_str(
            self._lib.rulemma_build_seo_name(
                handle, base_name.encode("utf-8"), product_type.encode("utf-8"), kw_s, int(max_len),
                ctypes.byref(added), ctypes.byref(agreed),
            )
        )
        return res, int(added.value), int(agreed.value)

    def batch(self, handle: int, texts: list[str], mode: int, workers: int) -> list[str]:
        check_fork_safety()
        if not texts:
            return []
        payload = "\n".join(str(t).replace("\n", " ").replace("\r", " ") for t in texts).encode("utf-8")
        out_len = ctypes.c_int(0)
        ptr = self._lib.rulemma_batch(handle, payload, len(payload), int(mode), int(workers), ctypes.byref(out_len))
        joined = self._take_bytes_n(ptr, int(out_len.value))
        return joined.split("\n")

    def batch_stop(
        self,
        handle: int,
        texts: list[str],
        mode: int,
        stopwords: Iterable[str] | None,
        workers: int,
    ) -> list[str]:
        check_fork_safety()
        if stopwords is None:
            return self.batch(handle, texts, mode, workers)
        if not texts:
            return []
        if not self._has_stop_api:
            raise RuntimeError("librulemma does not export rulemma_batch_stop; rebuild with: make build-lib")
        payload = "\n".join(str(t).replace("\n", " ").replace("\r", " ") for t in texts).encode("utf-8")
        stop_b = _encode_stopwords(stopwords)
        out_len = ctypes.c_int(0)
        ptr = self._lib.rulemma_batch_stop(
            handle, payload, len(payload), int(mode), stop_b, int(workers), ctypes.byref(out_len)
        )
        joined = self._take_bytes_n(ptr, int(out_len.value))
        return joined.split("\n")

    def _last_error(self) -> str:
        return self._take_str(self._lib.rulemma_last_error())

    def analyze(self, handle: int, word: str) -> dict[str, Any]:
        check_fork_safety()
        _reject_nul(word)
        if not self._has_v03_morph:
            raise RuntimeError("librulemma does not export rulemma_analyze; rebuild with: make build-lib")
        raw = self._take_str(self._lib.rulemma_analyze(handle, word.encode("utf-8")))
        return json.loads(raw) if raw else {}

    def prep_governs(self, handle: int, prep: str, next_word: str) -> bool:
        check_fork_safety()
        _reject_nul(prep, next_word)
        if not self._has_v03_morph:
            raise RuntimeError("librulemma does not export rulemma_prep_governs; rebuild with: make build-lib")
        return bool(self._lib.rulemma_prep_governs(handle, prep.encode("utf-8"), next_word.encode("utf-8")))

    def inflect(
        self,
        handle: int,
        word: str,
        target_case: str,
        target_number: str = "",
        *,
        lemma: str = "",
        gender: str = "",
    ) -> tuple[str, bool]:
        check_fork_safety()
        _reject_nul(word, target_case, target_number, lemma, gender)
        if lemma or gender:
            if not self._has_v062_inflect_ex:
                raise RuntimeError(
                    "librulemma does not export rulemma_inflect_ex (lemma/gender options require v0.6.2+); rebuild with: make build-lib"
                )
            opts_b = json.dumps({"lemma": lemma, "gender": gender}, ensure_ascii=False).encode("utf-8")
            ok = ctypes.c_int(0)
            ptr = self._lib.rulemma_inflect_ex(
                handle,
                word.encode("utf-8"),
                target_case.encode("utf-8"),
                target_number.encode("utf-8"),
                opts_b,
                ctypes.byref(ok),
            )
            if not ptr:
                raise RuntimeError(self._last_error() or "rulemma_inflect_ex failed")
            return self._take_str(ptr), bool(ok.value)
        if not self._has_v03_inflect:
            raise RuntimeError("librulemma does not export rulemma_inflect; rebuild with: make build-lib")
        ok = ctypes.c_int(0)
        ptr = self._lib.rulemma_inflect(
            handle, word.encode("utf-8"), target_case.encode("utf-8"), target_number.encode("utf-8"), ctypes.byref(ok)
        )
        if not ptr:
            raise RuntimeError(self._last_error() or "rulemma_inflect failed")
        return self._take_str(ptr), bool(ok.value)

    def inflect_adj(
        self, handle: int, adj: str, target_case: str, gender: str, number: str, animate: bool = False
    ) -> tuple[str, bool]:
        check_fork_safety()
        _reject_nul(adj, target_case, gender, number)
        if not self._has_v03_inflect:
            raise RuntimeError("librulemma does not export rulemma_inflect_adj; rebuild with: make build-lib")
        ok = ctypes.c_int(0)
        ptr = self._lib.rulemma_inflect_adj(
            handle,
            adj.encode("utf-8"),
            target_case.encode("utf-8"),
            gender.encode("utf-8"),
            number.encode("utf-8"),
            1 if animate else 0,
            ctypes.byref(ok),
        )
        if not ptr:
            raise RuntimeError(self._last_error() or "rulemma_inflect_adj failed")
        return self._take_str(ptr), bool(ok.value)

    def inflect_phrase(
        self,
        handle: int,
        phrase: str,
        target_case: str,
        target_number: str = "",
        *,
        lemma: str = "",
        gender: str = "",
    ) -> tuple[str, bool]:
        check_fork_safety()
        _reject_nul(phrase, target_case, target_number, lemma, gender)
        if lemma or gender:
            if not self._has_v062_inflect_ex:
                raise RuntimeError(
                    "librulemma does not export rulemma_inflect_phrase_ex (lemma/gender options require v0.6.2+); rebuild with: make build-lib"
                )
            opts_b = json.dumps({"lemma": lemma, "gender": gender}, ensure_ascii=False).encode("utf-8")
            ok = ctypes.c_int(0)
            ptr = self._lib.rulemma_inflect_phrase_ex(
                handle,
                phrase.encode("utf-8"),
                target_case.encode("utf-8"),
                target_number.encode("utf-8"),
                opts_b,
                ctypes.byref(ok),
            )
            if not ptr:
                raise RuntimeError(self._last_error() or "rulemma_inflect_phrase_ex failed")
            return self._take_str(ptr), bool(ok.value)
        if not self._has_v03_inflect:
            raise RuntimeError("librulemma does not export rulemma_inflect_phrase; rebuild with: make build-lib")
        ok = ctypes.c_int(0)
        ptr = self._lib.rulemma_inflect_phrase(
            handle, phrase.encode("utf-8"), target_case.encode("utf-8"), target_number.encode("utf-8"), ctypes.byref(ok)
        )
        if not ptr:
            raise RuntimeError(self._last_error() or "rulemma_inflect_phrase failed")
        return self._take_str(ptr), bool(ok.value)

    def all_forms(self, handle: int, word: str) -> list[str]:
        check_fork_safety()
        _reject_nul(word)
        if not self._has_v03_inflect:
            raise RuntimeError("librulemma does not export rulemma_all_forms; rebuild with: make build-lib")
        ptr = self._lib.rulemma_all_forms(handle, word.encode("utf-8"))
        if not ptr:
            raise RuntimeError(self._last_error() or "rulemma_all_forms failed")
        raw = self._take_str(ptr)
        return json.loads(raw) if raw else []

    def agree_number(
        self,
        handle: int,
        n: float,
        word: str,
        *,
        lemma: str = "",
        gender: str = "",
    ) -> str:
        check_fork_safety()
        _reject_nul(word, lemma, gender)
        if lemma or gender:
            if not self._has_v062_inflect_ex:
                raise RuntimeError(
                    "librulemma does not export rulemma_agree_number_ex (lemma/gender options require v0.6.2+); rebuild with: make build-lib"
                )
            opts_b = json.dumps({"lemma": lemma, "gender": gender}, ensure_ascii=False).encode("utf-8")
            ptr = self._lib.rulemma_agree_number_ex(handle, float(n), word.encode("utf-8"), opts_b)
            if not ptr:
                raise RuntimeError(self._last_error() or "rulemma_agree_number_ex failed")
            return self._take_str(ptr)
        if not self._has_v03_inflect:
            raise RuntimeError("librulemma does not export rulemma_agree_number; rebuild with: make build-lib")
        ptr = self._lib.rulemma_agree_number(handle, float(n), word.encode("utf-8"))
        if not ptr:
            raise RuntimeError(self._last_error() or "rulemma_agree_number failed")
        return self._take_str(ptr)

    def preposition(self, prep: str, next_word: str) -> str:
        check_fork_safety()
        _reject_nul(prep, next_word)
        if not self._has_v03_inflect:
            raise RuntimeError("librulemma does not export rulemma_preposition; rebuild with: make build-lib")
        return self._take_str(self._lib.rulemma_preposition(prep.encode("utf-8"), next_word.encode("utf-8")))

    def version_info_json(self, handle: int) -> dict[str, Any]:
        check_fork_safety()
        if not self._has_v05_meta:
            return {}
        raw = self._take_str(self._lib.rulemma_version_info_json(handle))
        return json.loads(raw) if raw else {}

    def fingerprint(self, handle: int, opts: dict[str, Any]) -> str:
        check_fork_safety()
        if not self._has_v05_meta:
            raise RuntimeError("fingerprint() requires librulemma v0.5.0+ (rebuild with: make build-lib)")
        opts_b = json.dumps(opts, ensure_ascii=False).encode("utf-8")
        return self._take_str(self._lib.rulemma_fingerprint(handle, opts_b))

    def normalize_homoglyphs_batch(self, texts: list[str], workers: int) -> list[str]:
        check_fork_safety()
        if not texts:
            return []
        if not self._has_v05_meta:
            return [self.normalize_homoglyphs(t) for t in texts]
        payload = json.dumps([str(t) for t in texts], ensure_ascii=False).encode("utf-8")
        out_len = ctypes.c_int(0)
        ptr = self._lib.rulemma_normalize_homoglyphs_batch(payload, len(payload), int(workers), ctypes.byref(out_len))
        if not ptr:
            raise RuntimeError(self._last_error() or "rulemma_normalize_homoglyphs_batch failed")
        raw = self._take_bytes_n(ptr, int(out_len.value))
        return json.loads(raw) if raw else []

    def noun_to_adjs(self, handle: int, noun: str) -> list[str]:
        check_fork_safety()
        _reject_nul(noun)
        if not self._has_v05_meta:
            raise RuntimeError("noun_to_adjs() requires librulemma v0.5.0+ (rebuild with: make build-lib)")
        raw = self._take_str(self._lib.rulemma_noun_to_adjs(handle, noun.encode("utf-8")))
        return json.loads(raw) if raw else []

    def adj_noun_pairs(self, handle: int) -> dict[str, str]:
        check_fork_safety()
        if not self._has_v05_meta:
            raise RuntimeError("adj_noun_pairs() requires librulemma v0.5.0+ (rebuild with: make build-lib)")
        raw = self._take_str(self._lib.rulemma_adj_noun_pairs_json(handle))
        return json.loads(raw) if raw else {}

    def is_known_batch(self, handle: int, words: list[str]) -> list[bool]:
        check_fork_safety()
        if not words:
            return []
        if not self._has_v05_meta:
            return [self.lookup_word(handle, w)[1] in ("override", "dict") for w in words]
        payload = json.dumps([str(w) for w in words], ensure_ascii=False).encode("utf-8")
        out_len = ctypes.c_int(0)
        ptr = self._lib.rulemma_is_known_batch(handle, payload, len(payload), ctypes.byref(out_len))
        if not ptr:
            raise RuntimeError(self._last_error() or "rulemma_is_known_batch failed")
        flags = self._take_bytes_n(ptr, int(out_len.value))
        return [ch == "1" for ch in flags]

    @staticmethod
    def _prepare_strict_str_batch(words: Any, fn_name: str) -> list[str]:
        if isinstance(words, (str, bytes, bytearray)):
            raise TypeError(f"{fn_name}: words must be an iterable of str, not {type(words).__name__}")
        try:
            iterator = iter(words)
        except TypeError as exc:
            raise TypeError(f"{fn_name}: words must be an iterable of str, not {type(words).__name__}") from exc
        strs: list[str] = []
        for idx, item in enumerate(iterator):
            if not isinstance(item, str):
                raise TypeError(f"{fn_name}: element {idx} must be str, got {type(item).__name__}")
            if "\x00" in item:
                raise ValueError(f"{fn_name}: element {idx} must not contain NUL byte")
            strs.append(item)
        return strs

    @staticmethod
    def _encode_strict_json_batch(strs: list[str], fn_name: str) -> bytes:
        # Reject lone UTF-16 surrogates identically to single-word UTF-8 encoding.
        payload = json.dumps(strs, ensure_ascii=False).encode("utf-8")
        if len(payload) > 0x7FFFFFFF:
            raise OverflowError(f"{fn_name}: JSON payload size {len(payload)} exceeds C int limit")
        return payload

    def analyze_batch(self, handle: int, words: Any) -> list[dict[str, Any]]:
        check_fork_safety()
        strs = self._prepare_strict_str_batch(words, "analyze_batch")
        if not strs:
            return []
        if not self._has_v07_batch:
            return [self.analyze(handle, w) for w in strs]
        payload = self._encode_strict_json_batch(strs, "analyze_batch")
        out_len = ctypes.c_int(0)
        ptr = self._lib.rulemma_analyze_batch(handle, payload, len(payload), ctypes.byref(out_len))
        if not ptr:
            raise RuntimeError(self._last_error() or "rulemma_analyze_batch failed")
        raw = self._take_bytes_n(ptr, int(out_len.value))
        return json.loads(raw) if raw else []

    def word_candidates_batch(self, handle: int, words: Any) -> list[list[dict[str, Any]]]:
        check_fork_safety()
        strs = self._prepare_strict_str_batch(words, "word_candidates_batch")
        if not strs:
            return []
        if not self._has_v07_batch:
            return [list(self.analyze(handle, w).get("candidates") or []) for w in strs]
        payload = self._encode_strict_json_batch(strs, "word_candidates_batch")
        out_len = ctypes.c_int(0)
        ptr = self._lib.rulemma_word_candidates_batch(handle, payload, len(payload), ctypes.byref(out_len))
        if not ptr:
            raise RuntimeError(self._last_error() or "rulemma_word_candidates_batch failed")
        raw = self._take_bytes_n(ptr, int(out_len.value))
        if not raw:
            return [[] for _ in strs]
        return [list(c) if c else [] for c in json.loads(raw)]

    def adj_to_noun_batch(self, handle: int, words: Any) -> list[tuple[str, bool]]:
        check_fork_safety()
        strs = self._prepare_strict_str_batch(words, "adj_to_noun_batch")
        if not strs:
            return []
        if not self._has_v07_batch:
            return [self.adj_to_noun(handle, w) for w in strs]
        payload = self._encode_strict_json_batch(strs, "adj_to_noun_batch")
        out_len = ctypes.c_int(0)
        ptr = self._lib.rulemma_adj_to_noun_batch(handle, payload, len(payload), ctypes.byref(out_len))
        if not ptr:
            raise RuntimeError(self._last_error() or "rulemma_adj_to_noun_batch failed")
        raw = self._take_bytes_n(ptr, int(out_len.value))
        if not raw:
            return []
        return [(str(item["noun"]), bool(item["matched"])) for item in json.loads(raw)]
