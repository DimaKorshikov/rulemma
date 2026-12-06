"""High-level Python interface to rulemma (in-process Go C-shared library + CLI streaming fallback).

Single calls execute directly in-process via Go `librulemma.so` (zero subprocess spawn).
Batch calls (`lemmatize_batch`, `lemma_keys`, `semantic_keys`) execute in parallel Go goroutines,
bypassing Python's GIL for high-throughput query and catalog processing.
"""
from __future__ import annotations

import contextlib
from collections import deque
import hashlib
import json
import math
import os
import re
import shutil
import subprocess
import tempfile
from pathlib import Path
from typing import Any, Iterable, Mapping, Sequence

from ._native import NativeLib, find_shared_library

# Neutral Russian prepositions & conjunctions only (no commercial terms, no negations like "без"/"не").
GENERAL_STOP_WORDS: frozenset[str] = frozenset({
    "в", "во", "на", "для", "и", "с", "со", "по",
    "из", "от", "до", "под", "к", "у", "о",
    "об", "а", "или",
})

# E-commerce stop-word profile: service prepositions + commercial intent noise.
# Negation markers ("без", "не", "нет") are intentionally excluded so opposite meanings
# ("шоколад без сахара" vs "шоколад с сахаром") never collide.
ECOMMERCE_STOP_WORDS: frozenset[str] = GENERAL_STOP_WORDS | frozenset({
    "купить", "цена", "цены", "недорого", "дешево", "интернет", "магазин",
})

DEFAULT_STOP_WORDS: frozenset[str] = ECOMMERCE_STOP_WORDS

_TOKEN_RE = re.compile(r"[a-zа-яё0-9]+(?:-[a-zа-яё0-9]+)*", re.IGNORECASE)
# Explicit case ranges (no re.IGNORECASE) to match Go isCyrLetter/isLatLetter/ASCII-digit exactly (excluding İ, K, etc.).
_WORD_SPAN_RE = re.compile(r"[a-zA-Zа-яА-ЯёЁ0-9]+")

_CYR_TO_LAT_HOMO = str.maketrans(
    "аАвВсСеЕнНкКмМоОрРтТхХуУ",
    "aAbBcCeEhHkKmMoOpPtTxXyY",
)
_LAT_TO_CYR_HOMO = str.maketrans(
    "aAcCeEkKmMoOpPtTxXyYhHbB",
    "аАсСеЕкКмМоОрРтТхХуУнНвВ",
)
_CYR_HOMO_SET = set("аАвВсСеЕнНкКмМоОрРтТхХуУ")
_LAT_HOMO_SET = set("aAcCeEkKmMoOpPtTxXyYhHbB")
# Visually similar homoglyphs in their current letter case (lowercase в/н/м/т and b/h/m/t are distinct anchors).
_VIS_CYR_HOMO_SET = frozenset("аАеЕкКоОрРсСуУхХВНМТ")
_VIS_LAT_HOMO_SET = frozenset("aAeEkKoOpPcCyYxXBHMT")
_CYR_TO_LAT_MAP = dict(zip("аАвВсСеЕнНкКмМоОрРтТхХуУ", "aAbBcCeEhHkKmMoOpPtTxXyY"))
_LAT_TO_CYR_MAP = dict(zip("aAcCeEkKmMoOpPtTxXyYhHbB", "аАсСеЕкКмМоОрРтТхХуУнНвВ"))


def _is_cyr(ch: str) -> bool:
    return ("а" <= ch <= "я") or ("А" <= ch <= "Я") or ch in ("ё", "Ё")


def _is_lat(ch: str) -> bool:
    return ("a" <= ch <= "z") or ("A" <= ch <= "Z")


_ROMAN_NUMERALS_UPPER = frozenset({
    "I", "II", "III", "IV", "V",
    "VI", "VII", "VIII", "IX", "X",
    "XI", "XII", "XIII", "XIV", "XV",
    "XVI", "XVII", "XVIII", "XIX", "XX",
})


def _is_lower_cyr(ch: str) -> bool:
    return ("а" <= ch <= "я") or ch == "ё"


def _is_roman_cyr_subindex(tok: str) -> bool:
    return len(tok) >= 2 and _is_lower_cyr(tok[-1]) and tok[:-1] in _ROMAN_NUMERALS_UPPER


def _fix_token_homoglyphs(tok: str) -> str:
    if _is_roman_cyr_subindex(tok):
        return tok
    has_cyr = has_lat = False
    uniq_cyr = uniq_lat = total_cyr = total_lat = 0
    for ch in tok:
        if _is_cyr(ch):
            has_cyr = True
            total_cyr += 1
            if ch not in _VIS_CYR_HOMO_SET:
                uniq_cyr += 1
        elif _is_lat(ch):
            has_lat = True
            total_lat += 1
            if ch not in _VIS_LAT_HOMO_SET:
                uniq_lat += 1
    if not (has_cyr and has_lat):
        return tok
    if uniq_cyr > 0 and uniq_lat > 0:
        chars = list(tok)
        n = len(chars)
        # Build script runs once in O(N), then merge via doubly-linked list + FIFO worklist in O(N).
        starts: list[int] = []
        ends: list[int] = []
        scs: list[int] = []
        all_homos: list[bool] = []
        has_uniqs: list[bool] = []
        i = 0
        while i < n:
            ch = chars[i]
            sc = 1 if _is_cyr(ch) else (2 if _is_lat(ch) else 0)
            j = i + 1
            while j < n:
                ch2 = chars[j]
                sc2 = 1 if _is_cyr(ch2) else (2 if _is_lat(ch2) else 0)
                if sc2 != sc:
                    break
                j += 1
            all_homo = sc in (1, 2)
            has_uniq = False
            if all_homo:
                vis_set = _VIS_CYR_HOMO_SET if sc == 1 else _VIS_LAT_HOMO_SET
                for k in range(i, j):
                    if chars[k] not in vis_set:
                        all_homo = False
                        has_uniq = True
            starts.append(i)
            ends.append(j)
            scs.append(sc)
            all_homos.append(all_homo)
            has_uniqs.append(has_uniq)
            i = j

        m = len(starts)
        prev_idx = [r - 1 for r in range(m)]
        next_idx = [r + 1 if r + 1 < m else -1 for r in range(m)]
        dead = [False] * m

        def _can_flip(r: int) -> bool:
            if r < 0 or r >= m or dead[r]:
                return False
            sc = scs[r]
            if sc not in (1, 2) or not all_homos[r]:
                return False
            li = prev_idx[r]
            ri = next_idx[r]
            if li < 0 or ri < 0:
                return False
            st, en = starts[r], ends[r]
            if (chars[st - 1].islower() and chars[st].isupper()) or (
                chars[en - 1].islower() and chars[en].isupper()
            ):
                return False
            opp = 2 if sc == 1 else 1
            if scs[li] != opp or scs[ri] != opp:
                return False
            return has_uniqs[li] or has_uniqs[ri]

        queue: deque[int] = deque(r for r in range(1, m - 1) if _can_flip(r))
        any_changed = False
        while queue:
            r = queue.popleft()
            if not _can_flip(r):
                continue
            sc = scs[r]
            cmap = _CYR_TO_LAT_MAP if sc == 1 else _LAT_TO_CYR_MAP
            for k in range(starts[r], ends[r]):
                chars[k] = cmap[chars[k]]
            any_changed = True

            li = prev_idx[r]
            ri = next_idx[r]
            nxt = next_idx[ri]
            ends[li] = ends[ri]
            has_uniqs[li] = has_uniqs[li] or has_uniqs[ri]
            all_homos[li] = False
            next_idx[li] = nxt
            if nxt >= 0:
                prev_idx[nxt] = li
            dead[r] = True
            dead[ri] = True

            if prev_idx[li] >= 0 and _can_flip(prev_idx[li]):
                queue.append(prev_idx[li])
            if nxt >= 0 and _can_flip(nxt):
                queue.append(nxt)
        return "".join(chars) if any_changed else tok
    if uniq_lat > uniq_cyr:
        to_lat = True
    elif uniq_cyr > uniq_lat:
        to_lat = False
    else:
        to_lat = total_lat > total_cyr
    return tok.translate(_CYR_TO_LAT_HOMO if to_lat else _LAT_TO_CYR_HOMO)


def normalize_homoglyphs(text: str) -> str:
    """Repair mixed Cyrillic+Latin lookalike characters inside individual tokens.

    Pure Cyrillic and pure Latin tokens remain untouched.
    Examples: 'cм' -> 'см', 'рrо' -> 'pro', 'intеl' -> 'intel', 'аsus' -> 'asus', 'sоny' -> 'sony'.
    """
    if not text:
        return ""
    return _WORD_SPAN_RE.sub(lambda m: _fix_token_homoglyphs(m.group(0)), text)


def pluralize_form(n: int | float, one: str, two: str, five: str) -> str:
    """Select the Russian noun form agreeing with numeric quantity n (e.g. 1/2/5/11/21/1.5)."""
    a = abs(float(n))
    if abs(a - math.trunc(a)) > 1e-9:
        return two
    iv = int(round(a))
    if 11 <= (iv % 100) <= 14:
        return five
    rem = iv % 10
    if rem == 1:
        return one
    if 2 <= rem <= 4:
        return two
    return five


_RUS_CONSONANTS = frozenset("бвгджзйклмнпрстфхцчшщ")


def _match_casing(orig: str, inflected: str) -> str:
    if not orig or not inflected:
        return inflected
    if len(orig) > 1 and orig.isupper():
        return inflected.upper()
    if orig[0].isupper():
        return inflected[0].upper() + inflected[1:]
    return inflected


def preposition(prep: str, next_word: str) -> str:
    """Select the natural Russian phonetic allomorph of a preposition (в/во, с/со, к/ко, о/об/обо)."""
    p = prep.strip()
    nw = next_word.strip().lower().replace("ё", "е")
    if not p or not nw:
        return p
    p_low = p.lower().replace("ё", "е")
    r0 = nw[0]
    r1 = nw[1] if len(nw) > 1 else ""
    chosen = p_low
    if p_low in ("в", "во"):
        chosen = "в"
        if (
            (r0 in ("в", "ф") and r1 in _RUS_CONSONANTS)
            or nw.startswith(("вс", "мног"))
            or nw in ("сне", "дворе", "льду", "рту", "время", "лбу", "мгле", "мрак", "мраке")
        ):
            chosen = "во"
    elif p_low in ("с", "со"):
        chosen = "с"
        if (
            (r0 in ("с", "з", "ш", "ж", "щ") and r1 in _RUS_CONSONANTS)
            or nw.startswith(("вс", "мн", "дн", "льн", "лб", "рт", "рж"))
            or nw in ("сна", "сном")
        ):
            chosen = "со"
    elif p_low in ("к", "ко"):
        chosen = "к"
        if (r0 == "к" and r1 in _RUS_CONSONANTS) or nw.startswith("вс") or nw in ("мне", "дню", "дну", "сну", "лбу", "рту"):
            chosen = "ко"
    elif p_low in ("о", "об", "обо"):
        chosen = "о"
        if nw in ("мне", "всем", "всех", "всей", "всему", "всего"):
            chosen = "обо"
        elif r0 in ("а", "и", "о", "у", "э"):
            chosen = "об"
    return _match_casing(p, chosen)


_SEMVER_RE = re.compile(
    r"^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)"
    r"(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?"
    r"(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$",
    re.ASCII,
)


def _parse_semver(v: str) -> tuple[int, int, int, tuple[tuple[int, int | str], ...] | None]:
    """Parse SemVer 2.0 version string (including optional pre-release & build metadata)."""
    m = _SEMVER_RE.fullmatch(v.strip())
    if not m:
        raise ValueError(f"Invalid semantic version: {v!r}")
    major, minor, patch = int(m.group(1)), int(m.group(2)), int(m.group(3))
    pre_raw = m.group(4)
    if pre_raw is None:
        return (major, minor, patch, None)
    parts: list[tuple[int, int | str]] = []
    for ident in pre_raw.split("."):
        if ident.isascii() and ident.isdigit():
            if len(ident) > 1 and ident.startswith("0"):
                raise ValueError(f"Invalid SemVer pre-release numeric identifier with leading zero: {v!r}")
            parts.append((0, int(ident)))
        else:
            parts.append((1, ident))
    return (major, minor, patch, tuple(parts))


def _semver_lt(a: str, b: str) -> bool:
    """Return True if SemVer 2.0 string a < b (pre-release < release, build metadata ignored)."""
    ma, mia, pa, pra = _parse_semver(a)
    mb, mib, pb, prb = _parse_semver(b)
    if (ma, mia, pa) != (mb, mib, pb):
        return (ma, mia, pa) < (mb, mib, pb)
    if pra is None and prb is None:
        return False
    if pra is None:
        return False
    if prb is None:
        return True
    return pra < prb


def _parse_dict_version(v: str) -> tuple[int, ...]:
    s = v.strip()
    if not re.fullmatch(r"[0-9]+(?:\.[0-9]+)*", s, re.ASCII):
        raise ValueError(f"Invalid dictionary version: {v!r}")
    return tuple(int(p) for p in s.split("."))


def _file_sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def normalize_homoglyphs_batch(texts: Iterable[str]) -> list[str]:
    """Pure-Python convenience wrapper for batch homoglyph normalization.

    For high-throughput parallel Go processing (20M+ queries), prefer `lem.normalize_homoglyphs_batch(texts)`.
    """
    return [normalize_homoglyphs(t) for t in texts]


def normalize_phrase(text: str, *, keep_yo: bool = False) -> str:
    """Normalize a Russian/e-commerce phrase identically to Go `rulemma.NormalizePhrase`.

    Lowercases, strips punctuation and repeated whitespace while preserving Cyrillic,
    Latin, digits, and internal hyphens. Normalizes 'ё' -> 'е' unless keep_yo=True.
    """
    toks = _TOKEN_RE.findall(text.lower())
    if not toks:
        return ""
    res = " ".join(toks)
    return res if keep_yo else res.replace("ё", "е")


def _find_data_dir(explicit: str | Path | None = None) -> Path:
    if explicit is not None:
        return Path(explicit)
    if env := os.environ.get("RULEMMA_DATA"):
        return Path(env)
    pkg_dir = Path(__file__).resolve().parent
    for cand in (pkg_dir / "data", pkg_dir.parents[1] / "data", Path("data")):
        if (cand / "lemmas.tsv.gz").exists() or (cand / "lemmas.tsv").exists():
            return cand
    return pkg_dir.parents[1] / "data"


def _normalize_overrides_arg(overrides: str | Path | Sequence[str | Path] | None) -> tuple[str, ...]:
    if overrides is None:
        return ()
    if isinstance(overrides, (str, Path)):
        s = os.fspath(overrides)
        return (s,) if s else ()
    out: list[str] = []
    for item in overrides:
        s = os.fspath(item)
        if s:
            out.append(s)
    return tuple(out)


class RuLemma:
    """Fast, concurrent Russian & e-commerce lemmatizer backed by Go."""

    def __init__(
        self,
        *,
        data_dir: str | Path | None = None,
        overrides: str | Path | Sequence[str | Path] | None = None,
        workers: int | None = None,
        lib_path: str | Path | None = None,
        binary: str | Path | None = None,
        prefer_native: bool = True,
        min_version: str | None = None,
        strict_version: bool = False,
        min_dict_version: str | None = None,
        require_native: bool = False,
        expected_abi: int | None = None,
        require_manifest: bool = False,
    ) -> None:
        self.data_dir = str(_find_data_dir(data_dir))
        self.overrides_paths: tuple[str, ...] = _normalize_overrides_arg(overrides)
        self.overrides = self.overrides_paths[0] if len(self.overrides_paths) == 1 else ("\n".join(self.overrides_paths) if self.overrides_paths else "")
        self._override_layers: tuple[tuple[str, Any], ...] = tuple(("file", p) for p in self.overrides_paths)
        self.workers = workers or os.cpu_count() or 4

        self._native: NativeLib | None = None
        self._handle: int = 0
        self._closed: bool = False
        self.binary: str | None = None
        self._manifest: dict[str, Any] | None = None
        self._lib_sha256: str | None = None
        self._cli_info: dict[str, Any] | None = None
        self._cli_version: str | None = None

        manifest_path = Path(self.data_dir) / "manifest.json"
        if manifest_path.is_file():
            try:
                self._manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
            except Exception:
                self._manifest = None

        if prefer_native:
            so_path = find_shared_library(lib_path)
            if so_path is not None:
                self._native = NativeLib(so_path)
                self._handle = self._native.load(self.data_dir, self.overrides_paths)

        repo_root = Path(__file__).resolve().parents[2]
        if binary is not None:
            self.binary = str(binary)
        elif (repo_root / "bin" / "rulemma").exists():
            self.binary = str(repo_root / "bin" / "rulemma")
        else:
            self.binary = shutil.which("rulemma")

        if self._native is None and self.binary is None:
            raise FileNotFoundError(
                "Neither librulemma shared library nor rulemma CLI binary found. "
                "Install a prebuilt wheel or build with: make build (requires Go 1.23+)."
            )

        if self._native is None and self.binary is not None:
            self._cli_info, self._cli_version = self._probe_cli_info()

        self._validate_versions(
            min_version=min_version,
            strict_version=strict_version,
            min_dict_version=min_dict_version,
            require_native=require_native,
            expected_abi=expected_abi,
            require_manifest=require_manifest,
        )

    def _probe_cli_info(self, opts: dict[str, Any] | None = None) -> tuple[dict[str, Any] | None, str | None]:
        """Query the active CLI binary for version_info / fingerprint via `rulemma info --json`."""
        if not self.binary:
            return None, None
        cmd = [self.binary, "info", "--data", self.data_dir, "--json", "--no-preload"]
        for ov in self.overrides_paths:
            cmd.extend(["--overrides", ov])
        if opts is not None:
            cmd.extend(["--opts-json", json.dumps(opts, ensure_ascii=False)])
        proc = subprocess.run(cmd, capture_output=True, text=True, check=False)
        if proc.returncode == 0 and proc.stdout.strip():
            try:
                parsed = json.loads(proc.stdout)
                if isinstance(parsed, dict):
                    vi = parsed.get("version_info")
                    ver = str(vi.get("version", "")).strip() if isinstance(vi, dict) else ""
                    return parsed, (ver or None)
            except Exception as exc:
                raise RuntimeError(f"rulemma CLI returned invalid JSON from `info --json`: {exc}") from exc

        stderr_msg = (proc.stderr or proc.stdout or "").strip()
        first_line = stderr_msg.splitlines()[0].strip() if stderr_msg else ""
        unsupported_flag = proc.returncode == 2 and first_line in (
            "flag provided but not defined: -json",
            "flag provided but not defined: -no-preload",
            "flag provided but not defined: -opts-json",
        )
        if opts is not None:
            if unsupported_flag:
                raise RuntimeError(
                    f"Active rulemma CLI binary ({self.binary}) does not support `info --json --opts-json` "
                    "(requires rulemma CLI v0.5.0+)."
                )
            raise RuntimeError(f"rulemma CLI `info --json` failed (exit {proc.returncode}): {stderr_msg}")

        # Fallback to `rulemma version` ONLY for older CLI binaries (< v0.5.0) lacking `--json`/`--no-preload`.
        # Any dictionary/override load error from a modern CLI must surface immediately rather than be hidden.
        if not unsupported_flag:
            raise RuntimeError(f"rulemma CLI failed to load dictionaries/overrides (exit {proc.returncode}): {stderr_msg}")

        proc_v = subprocess.run([self.binary, "version"], capture_output=True, text=True, check=False)
        if proc_v.returncode == 0:
            m = re.search(r"rulemma\s+([0-9]+\.[0-9]+\.[0-9]+[^\s)]*)", proc_v.stdout)
            if m:
                return None, m.group(1)
        return None, None

    def _validate_versions(
        self,
        *,
        min_version: str | None,
        strict_version: bool,
        min_dict_version: str | None = None,
        require_native: bool = False,
        expected_abi: int | None = None,
        require_manifest: bool = False,
    ) -> None:
        from . import __version__ as pkg_version

        if require_native and self._native is None:
            self.close()
            raise RuntimeError(
                "rulemma native backend (librulemma) is required (require_native=True), but only CLI backend was found."
            )
        if expected_abi is not None and self.abi_version != int(expected_abi):
            self.close()
            raise RuntimeError(
                f"rulemma ABI version mismatch: loaded abi_version={self.abi_version}, expected {expected_abi}."
            )
        if require_manifest:
            if not isinstance(self._manifest, dict) or not str(self._manifest.get("dict_version", "")).strip():
                self.close()
                raise RuntimeError(
                    f"Valid data/manifest.json with non-empty dict_version is required ({self.data_dir})."
                )
            if not str(self._manifest.get("engine_min_version", "")).strip():
                self.close()
                raise RuntimeError(
                    f"data/manifest.json is missing required engine_min_version ({self.data_dir})."
                )

        active_version = self._native.version if self._native is not None else self._cli_version
        if self._manifest is not None:
            eng_min = str(self._manifest.get("engine_min_version", "")).strip()
            if eng_min:
                if not active_version:
                    self.close()
                    raise RuntimeError(
                        f"Unable to determine active rulemma backend version to satisfy engine_min_version {eng_min}."
                    )
                if _semver_lt(active_version, eng_min):
                    self.close()
                    raise RuntimeError(
                        f"Loaded rulemma {self.backend} {active_version} is older than manifest engine_min_version "
                        f"{eng_min} ({self.data_dir}). Rebuild with: make build"
                    )
        if strict_version:
            if not active_version or active_version != pkg_version:
                self.close()
                raise RuntimeError(
                    f"Version mismatch: Python package rulemma=={pkg_version} != {self.backend}=={active_version}. "
                    "Rebuild with: make build"
                )
        if min_version is not None:
            if not active_version:
                self.close()
                raise RuntimeError(
                    f"Unable to determine active rulemma {self.backend} version to satisfy min_version={min_version}"
                )
            if _semver_lt(active_version, min_version):
                self.close()
                raise RuntimeError(
                    f"rulemma {self.backend} version {active_version} is lower than required min_version={min_version}"
                )
        if min_dict_version is not None:
            cur_dv = self.dict_version
            if not cur_dv:
                self.close()
                raise RuntimeError(
                    f"Dictionary version is unavailable ({self.data_dir}), cannot satisfy min_dict_version={min_dict_version}"
                )
            if _parse_dict_version(cur_dv) < _parse_dict_version(min_dict_version):
                self.close()
                raise RuntimeError(
                    f"rulemma dict_version {cur_dv} is older than required min_dict_version={min_dict_version}"
                )

    @property
    def backend(self) -> str:
        """Return 'native' (in-process CGO shared lib) or 'cli' (subprocess fallback)."""
        return "native" if self._native is not None else "cli"

    @property
    def abi_version(self) -> int:
        """Return C-ABI version of the loaded native library (0 when using CLI backend)."""
        return self._native.abi_version if self._native is not None else 0

    @property
    def library_version(self) -> str:
        """Return semantic version reported by the active native library or CLI binary."""
        if self._native is not None:
            return self._native.version
        return self._cli_version or "cli"

    @property
    def manifest(self) -> dict[str, Any] | None:
        """Return parsed data/manifest.json dictionary (or None if absent)."""
        return dict(self._manifest) if self._manifest is not None else None

    @property
    def dict_version(self) -> str:
        """Return dictionary version from data/manifest.json (e.g. '2026.12.1')."""
        if self._native is not None:
            dv = self._native.dict_version(self._handle)
            if dv:
                return dv
        elif isinstance(self._cli_info, dict):
            vi = self._cli_info.get("version_info")
            if isinstance(vi, dict) and vi.get("dict_version"):
                return str(vi["dict_version"])
        if self._manifest is not None:
            return str(self._manifest.get("dict_version", ""))
        return ""

    def version_info(self) -> dict[str, Any]:
        """Return combined version, dictionary, and override provenance metadata."""
        from . import __version__ as pkg_version

        go_info: dict[str, Any] = {}
        if self._native is not None and self._handle:
            go_info = self._native.version_info_json(self._handle)
        elif isinstance(self._cli_info, dict) and isinstance(self._cli_info.get("version_info"), dict):
            go_info = dict(self._cli_info["version_info"])

        lib_path_str: str | None = None
        lib_sha: str = ""
        if self._native is not None:
            lib_path_str = str(self._native.path)
            if self._lib_sha256 is None:
                try:
                    self._lib_sha256 = _file_sha256(self._native.path)
                except OSError:
                    self._lib_sha256 = ""
            lib_sha = self._lib_sha256
        elif self.binary:
            lib_path_str = self.binary
            if self._lib_sha256 is None:
                try:
                    self._lib_sha256 = _file_sha256(Path(self.binary))
                except OSError:
                    self._lib_sha256 = ""
            lib_sha = self._lib_sha256

        dict_sha = str(go_info.get("dict_sha256", ""))

        return {
            "package_version": pkg_version,
            "library_version": self.library_version,
            "abi_version": self.abi_version,
            "dict_version": self.dict_version,
            "dict_schema_version": self._manifest.get("schema_version") if self._manifest else go_info.get("dict_schema_version"),
            "dict_sha256": dict_sha,
            "overrides_paths": list(go_info.get("overrides_paths", list(self.overrides_paths))),
            "overrides_sha256": str(go_info.get("overrides_sha256", "")),
            "overrides_count": int(go_info.get("overrides_count", 0)),
            "suffix_fallback": bool(go_info.get("suffix_fallback", True)),
            "lib_path": lib_path_str,
            "lib_sha256": lib_sha,
            "backend": self.backend,
        }

    def fingerprint(
        self,
        *,
        semantic: bool = False,
        profile: str = "default",
        stopwords: Iterable[str] | None = None,
        normalize_homoglyphs: bool = False,
        split_hyphens: bool = False,
        split_number_unit: bool = False,
        compact_codes: bool = False,
        preserve_prep_bindings: bool = False,
        bind_purpose_prep: bool = False,
        keep_words: Iterable[str] | None = None,
        exclude_adj_to_noun: Iterable[str] | None = None,
    ) -> str:
        """Return a deterministic SHA-256 hex fingerprint covering engine version, ABI,
        dictionary table checksums, effective override layers (base + WithOverrides + WithOverridesMap),
        and normalized key options. Matches Go `Lemmatizer.Fingerprint(opts)` bit-for-bit on both
        native and CLI backends.
        """
        opts = self._build_key_opts(
            semantic=semantic,
            profile=profile,
            stopwords=stopwords,
            normalize_homoglyphs=normalize_homoglyphs,
            split_hyphens=split_hyphens,
            split_number_unit=split_number_unit,
            compact_codes=compact_codes,
            preserve_prep_bindings=preserve_prep_bindings,
            bind_purpose_prep=bind_purpose_prep,
            keep_words=keep_words,
            exclude_adj_to_noun=exclude_adj_to_noun,
        )
        if self._native is not None and self._handle:
            return self._native.fingerprint(self._handle, opts)
        if self.binary:
            info, _ = self._probe_cli_info(opts)
            if isinstance(info, dict) and info.get("fingerprint"):
                return str(info["fingerprint"])
        raise RuntimeError("fingerprint() requires native backend or rulemma CLI v0.5.0+")

    def close(self) -> None:
        if self._native is not None and self._handle:
            self._native.free(self._handle)
            self._handle = 0
        self._closed = True

    def __enter__(self) -> "RuLemma":
        return self

    def __exit__(self, *args: object) -> None:
        self.close()

    def __del__(self) -> None:
        try:
            self.close()
        except Exception:
            pass

    def stats(self) -> dict[str, int]:
        if self._native is not None:
            return self._native.stats(self._handle)
        raise RuntimeError("stats() requires native backend (librulemma.so)")

    def with_overrides(self, *overrides: str | Path | Sequence[str | Path]) -> "RuLemma":
        """Return a lightweight zero-copy RuLemma view sharing base dictionary arenas
        with one or more additional TSV/TSV.GZ override files layered on top.

        Accepts either unpacked paths (`base.with_overrides(p1, p2)`) or a single sequence
        (`base.with_overrides([p1, p2])`).
        """
        flat: list[str] = []
        for item in overrides:
            flat.extend(_normalize_overrides_arg(item))
        new_paths = tuple(flat)
        combined = self.overrides_paths + new_paths
        new_layers = self._override_layers + tuple(("file", p) for p in new_paths)
        if self._native is not None:
            if self._closed or not self._handle:
                raise RuntimeError("cannot create overlay from closed RuLemma instance")
            child_handle = self._native.with_overrides(self._handle, new_paths)
            child = self.__class__.__new__(self.__class__)
            child.data_dir = self.data_dir
            child.overrides_paths = combined
            child.overrides = combined[0] if len(combined) == 1 else ("\n".join(combined) if combined else "")
            child._override_layers = new_layers
            child.workers = self.workers
            child._native = self._native
            child._handle = child_handle
            child._closed = False
            child.binary = self.binary
            child._manifest = self._manifest
            child._lib_sha256 = self._lib_sha256
            child._cli_info = None
            child._cli_version = None
            return child
        return RuLemma(
            data_dir=self.data_dir,
            overrides=combined,
            workers=self.workers,
            binary=self.binary,
            prefer_native=False,
        )

    def with_overrides_map(self, entries: Mapping[str, str]) -> "RuLemma":
        """Return a lightweight zero-copy RuLemma view sharing base dictionary arenas
        with an in-memory mapping of word -> lemma overrides layered on top.
        """
        if self._native is None:
            raise RuntimeError("with_overrides_map() requires native backend (librulemma.so)")
        if self._closed or not self._handle:
            raise RuntimeError("cannot create overlay from closed RuLemma instance")
        validated: dict[str, str] = {}
        for k, v in entries.items():
            if not isinstance(k, str) or not isinstance(v, str):
                raise TypeError("override keys and values must be str")
            if "\x00" in k or "\x00" in v:
                raise ValueError("override keys and values must not contain NUL byte")
            validated[k] = v
        child_handle = self._native.with_overrides_map(self._handle, validated)
        child = self.__class__.__new__(self.__class__)
        child.data_dir = self.data_dir
        child.overrides_paths = self.overrides_paths
        child.overrides = self.overrides
        child._override_layers = self._override_layers + (("map", validated),)
        child.workers = self.workers
        child._native = self._native
        child._handle = child_handle
        child._closed = False
        child.binary = self.binary
        child._manifest = self._manifest
        child._lib_sha256 = self._lib_sha256
        child._cli_info = None
        child._cli_version = None
        return child

    @contextlib.contextmanager
    def _materialize_override_paths(self) -> Iterable[list[str]]:
        """Yield ordered TSV override file paths for CLI commands, materializing any
        in-memory `with_overrides_map()` layers into temporary files in exact layer order.
        """
        has_maps = any(kind == "map" for kind, _ in self._override_layers)
        if not has_maps:
            yield [str(val) for _, val in self._override_layers]
            return
        with tempfile.TemporaryDirectory(prefix="rulemma_ov_") as tmpdir:
            paths: list[str] = []
            for idx, (kind, val) in enumerate(self._override_layers):
                if kind == "file":
                    paths.append(str(val))
                else:
                    p = Path(tmpdir) / f"layer_{idx}.tsv"
                    lines: list[str] = []
                    for k in sorted(val):
                        v = val[k]
                        ks = k.strip()
                        vs = v.strip()
                        if not ks or not vs:
                            continue
                        if any(ch in ks or ch in vs for ch in ("\t", "\n", "\r", "\x00")):
                            raise ValueError("in-memory override keys/values for CLI TSV streaming must not contain tabs or newlines")
                        lines.append(f"{ks}\t{vs}\n")
                    p.write_text("".join(lines), encoding="utf-8")
                    paths.append(str(p))
            yield paths

    # --- Single-item microsecond API ---

    def normalize_phrase(self, text: str, *, keep_yo: bool = False) -> str:
        """Normalize a phrase (lowercase, strip punctuation, optionally preserve 'ё')."""
        if self._native is not None and self._native._has_normalize:
            return self._native.normalize_phrase(text, keep_yo=keep_yo)
        return normalize_phrase(text, keep_yo=keep_yo)

    def normalize_homoglyphs(self, text: str) -> str:
        """Repair mixed Cyrillic+Latin homoglyphs inside individual tokens."""
        if self._native is not None and self._native._has_v03_tech:
            return self._native.normalize_homoglyphs(text)
        return normalize_homoglyphs(text)

    def tokenize_technical(
        self,
        text: str,
        *,
        normalize_homoglyphs: bool = True,
        split_hyphens: bool = False,
        split_number_unit: bool = True,
        compact_codes: bool = False,
    ) -> list[dict[str, Any]]:
        """Tokenize text with v0.3 technical e-commerce profile (decimals, dims, б/у, m.2, 18+, 12 В)."""
        if self._native is None or not self._native._has_v03_tech:
            raise RuntimeError("tokenize_technical() requires native backend v0.3+ (rebuild with: make build-lib)")
        opts = {
            "normalize_homoglyphs": bool(normalize_homoglyphs),
            "split_hyphens": bool(split_hyphens),
            "split_number_unit": bool(split_number_unit),
            "compact_codes": bool(compact_codes),
        }
        return self._native.tokenize_tech(text, opts)

    @staticmethod
    def _build_key_opts(
        *,
        semantic: bool,
        profile: str,
        stopwords: Iterable[str] | None,
        normalize_homoglyphs: bool,
        split_hyphens: bool,
        split_number_unit: bool,
        compact_codes: bool,
        preserve_prep_bindings: bool,
        bind_purpose_prep: bool,
        keep_words: Iterable[str] | None,
        exclude_adj_to_noun: Iterable[str] | None,
    ) -> dict[str, Any]:
        opts: dict[str, Any] = {
            "semantic": bool(semantic),
            "profile": profile or "default",
            "has_stopwords": stopwords is not None,
            "stopwords": [str(w).strip() for w in stopwords if str(w).strip()] if stopwords is not None else [],
            "normalize_homoglyphs": bool(normalize_homoglyphs),
            "split_hyphens": bool(split_hyphens),
            "split_number_unit": bool(split_number_unit),
            "compact_codes": bool(compact_codes),
            "preserve_prep_bindings": bool(preserve_prep_bindings),
            "bind_purpose_prep": bool(bind_purpose_prep),
            "keep_words": [str(w).strip() for w in keep_words if str(w).strip()] if keep_words else [],
            "exclude_adj_to_noun": (
                [str(w).strip() for w in exclude_adj_to_noun if str(w).strip()] if exclude_adj_to_noun else []
            ),
        }
        return opts

    def key(
        self,
        text: str,
        *,
        semantic: bool = True,
        profile: str = "technical",
        stopwords: Iterable[str] | None = None,
        normalize_homoglyphs: bool = True,
        split_hyphens: bool = False,
        split_number_unit: bool = True,
        compact_codes: bool = False,
        preserve_prep_bindings: bool = False,
        bind_purpose_prep: bool = False,
        keep_words: Iterable[str] | None = None,
        exclude_adj_to_noun: Iterable[str] | None = None,
    ) -> str:
        """Build a canonical search key with opt-in v0.3 technical tokenizer and preposition-binding options."""
        if self._native is not None and self._native._has_v03_tech:
            opts = self._build_key_opts(
                semantic=semantic,
                profile=profile,
                stopwords=stopwords,
                normalize_homoglyphs=normalize_homoglyphs,
                split_hyphens=split_hyphens,
                split_number_unit=split_number_unit,
                compact_codes=compact_codes,
                preserve_prep_bindings=preserve_prep_bindings,
                bind_purpose_prep=bind_purpose_prep,
                keep_words=keep_words,
                exclude_adj_to_noun=exclude_adj_to_noun,
            )
            return self._native.key_ex(self._handle, text, opts)
        return self.keys_batch(
            [text],
            semantic=semantic,
            profile=profile,
            stopwords=stopwords,
            normalize_homoglyphs=normalize_homoglyphs,
            split_hyphens=split_hyphens,
            split_number_unit=split_number_unit,
            compact_codes=compact_codes,
            preserve_prep_bindings=preserve_prep_bindings,
            bind_purpose_prep=bind_purpose_prep,
            keep_words=keep_words,
            exclude_adj_to_noun=exclude_adj_to_noun,
        )[0]

    def keys_batch(
        self,
        texts: Iterable[str],
        *,
        semantic: bool = True,
        profile: str = "technical",
        stopwords: Iterable[str] | None = None,
        normalize_homoglyphs: bool = True,
        split_hyphens: bool = False,
        split_number_unit: bool = True,
        compact_codes: bool = False,
        preserve_prep_bindings: bool = False,
        bind_purpose_prep: bool = False,
        keep_words: Iterable[str] | None = None,
        exclude_adj_to_noun: Iterable[str] | None = None,
    ) -> list[str]:
        """Build canonical keys for a batch of texts using parallel Go goroutines with v0.3 options."""
        items = list(texts)
        if not items:
            return []
        if self._native is not None and self._native._has_v03_tech:
            opts = self._build_key_opts(
                semantic=semantic,
                profile=profile,
                stopwords=stopwords,
                normalize_homoglyphs=normalize_homoglyphs,
                split_hyphens=split_hyphens,
                split_number_unit=split_number_unit,
                compact_codes=compact_codes,
                preserve_prep_bindings=preserve_prep_bindings,
                bind_purpose_prep=bind_purpose_prep,
                keep_words=keep_words,
                exclude_adj_to_noun=exclude_adj_to_noun,
            )
            return self._native.batch_ex(self._handle, items, opts, workers=self.workers)
        return self._cli_lines(
            items,
            mode="semkey" if semantic else "key",
            stopwords=stopwords,
            profile=profile,
            split_hyphens=split_hyphens,
            compact_codes=compact_codes,
            bind_preps=preserve_prep_bindings,
            bind_purpose=bind_purpose_prep,
            keep_words=keep_words,
            exclude_adj_to_noun=exclude_adj_to_noun,
        )

    def word(self, token: str) -> str:
        """Lemmatize a single token (ё -> е)."""
        if self._native is not None:
            return self._native.word(self._handle, token)
        return self.lemmatize_list([token])[0]

    def lookup_word(self, token: str) -> tuple[str, str]:
        """Lemmatize a single token and return (lemma, source).

        source is one of: 'override', 'dict', 'rule', 'oov'.
        """
        if self._native is not None:
            return self._native.lookup_word(self._handle, token)
        raise RuntimeError("lookup_word() requires native backend (librulemma.so)")

    def is_known(self, token: str) -> bool:
        """Return True when token is directly present in overrides or the base dictionary."""
        _, src = self.lookup_word(token)
        return src in ("override", "dict")

    def is_known_batch(self, words: Iterable[str]) -> list[bool]:
        """Return dictionary/override membership booleans for a batch of tokens."""
        items = list(words)
        if not items:
            return []
        if self._native is not None:
            return self._native.is_known_batch(self._handle, items)
        raise RuntimeError("is_known_batch() requires native backend (librulemma)")

    def normalize_homoglyphs_batch(self, texts: Iterable[str]) -> list[str]:
        """Fix mixed Cyrillic+Latin homoglyphs for a batch of texts in parallel Go goroutines."""
        items = list(texts)
        if not items:
            return []
        if self._native is not None:
            return self._native.normalize_homoglyphs_batch(items, workers=self.workers)
        return [normalize_homoglyphs(t) for t in items]

    def noun_to_adjs(self, noun: str) -> list[str]:
        """Return sorted canonical relational adjectives mapped to noun in adj_noun.tsv.gz."""
        if self._native is not None:
            return self._native.noun_to_adjs(self._handle, noun)
        raise RuntimeError("noun_to_adjs() requires native backend (librulemma)")

    def adj_noun_pairs(self) -> dict[str, str]:
        """Return a copy of the curated relational adjective -> noun mapping (adj_noun.tsv.gz)."""
        if self._native is not None:
            return self._native.adj_noun_pairs(self._handle)
        raise RuntimeError("adj_noun_pairs() requires native backend (librulemma)")

    def lemmatize(self, text: str) -> str:
        """Return space-joined lemmas for a single string, preserving token order."""
        if self._native is not None:
            return self._native.lemmatize(self._handle, text)
        return self.lemmatize_list([text])[0]

    def lemmatize_tokens(self, text: str) -> list[str]:
        """Return list of lemmas for a single string."""
        s = self.lemmatize(text)
        return s.split(" ") if s else []

    def lemma_key(
        self,
        text: str,
        *,
        stopwords: Iterable[str] | None = None,
        profile: str | None = None,
    ) -> str:
        """Return canonical sorted, deduplicated lemma key (excluding default or custom stop words)."""
        if profile and profile != "default":
            return self.key(text, semantic=False, profile=profile, stopwords=stopwords)
        if self._native is not None:
            if stopwords is None:
                return self._native.lemma_key(self._handle, text)
            return self._native.lemma_key_stop(self._handle, text, stopwords)
        return self.lemma_keys([text], stopwords=stopwords)[0]

    def semantic_key(
        self,
        text: str,
        *,
        stopwords: Iterable[str] | None = None,
        profile: str | None = None,
    ) -> str:
        """Return derivational-aware canonical key folding relational adjectives to nouns.

        Example: 'зимние кроссовки найк' == 'кроссовки на зиму найк' -> 'зима кроссовок найк'.
        """
        if profile and profile != "default":
            return self.key(text, semantic=True, profile=profile, stopwords=stopwords)
        if self._native is not None:
            if stopwords is None:
                return self._native.semantic_key(self._handle, text)
            return self._native.semantic_key_stop(self._handle, text, stopwords)
        return self.semantic_keys([text], stopwords=stopwords)[0]

    def adj_to_noun(self, word: str) -> tuple[str, bool]:
        """Map a relational adjective (any form) to its canonical noun, e.g. 'зимние' -> ('зима', True)."""
        if self._native is not None:
            return self._native.adj_to_noun(self._handle, word)
        raise RuntimeError("adj_to_noun() requires native backend (librulemma.so)")

    def adj_to_noun_batch(self, words: Iterable[str]) -> list[tuple[str, bool]]:
        """Map a batch of words through adj_to_noun() in exact 1-to-1 order in a single CGO call."""
        if self._native is not None:
            return self._native.adj_to_noun_batch(self._handle, words)
        raise RuntimeError("adj_to_noun_batch() requires native backend (librulemma)")

    def agree_adjective(self, adj: str, product_type: str) -> tuple[str, bool]:
        """Inflect a Russian adjective to agree in gender/number with product_type."""
        if self._native is not None:
            return self._native.agree_adjective(self._handle, adj, product_type)
        raise RuntimeError("agree_adjective() requires native backend (librulemma.so)")

    def build_seo_name(
        self, base_name: str, product_type: str, keywords: Iterable[str], max_len: int = 100
    ) -> tuple[str, int, int]:
        """Build a deduplicated, grammatically agreed Russian SEO title up to max_len characters."""
        if self._native is not None:
            return self._native.build_seo_name(self._handle, base_name, product_type, list(keywords), max_len)
        raise RuntimeError("build_seo_name() requires native backend (librulemma.so)")

    # --- v0.3 Compact Morphology & Inflection API ---

    def analyze(self, word: str) -> dict[str, Any]:
        """Return compact morphological analysis (POS, gender, number, cases, flags, candidates) for a word."""
        if self._native is not None:
            return self._native.analyze(self._handle, word)
        raise RuntimeError("analyze() requires native backend (librulemma.so)")

    def analyze_batch(self, words: Iterable[str]) -> list[dict[str, Any]]:
        """Return compact morphological analyses for a batch of words in exact 1-to-1 order in a single CGO call."""
        if self._native is not None:
            return self._native.analyze_batch(self._handle, words)
        raise RuntimeError("analyze_batch() requires native backend (librulemma)")

    def word_candidates(self, word: str) -> list[dict[str, Any]]:
        """Return all valid dictionary (lemma, pos, cases) candidates for a word (e.g. 'пил' -> пить/пила)."""
        return list(self.analyze(word).get("candidates") or [])

    def word_candidates_batch(self, words: Iterable[str]) -> list[list[dict[str, Any]]]:
        """Return morphological candidates for a batch of words in exact 1-to-1 order in a single CGO call."""
        if self._native is not None:
            return self._native.word_candidates_batch(self._handle, words)
        raise RuntimeError("word_candidates_batch() requires native backend (librulemma)")

    def prep_governs(self, prep: str, next_word: str) -> bool:
        """Report whether Russian preposition governs next_word (e.g. ('с', 'цинком') -> True, ('с', '1000') -> False)."""
        if self._native is not None:
            return self._native.prep_governs(self._handle, prep, next_word)
        raise RuntimeError("prep_governs() requires native backend (librulemma.so)")

    def inflect(
        self,
        word: str,
        case: str,
        number: str = "",
        *,
        lemma: str = "",
        gender: str = "",
    ) -> tuple[str, bool]:
        """Inflect a single Russian noun or adjective/participle to case ('nomn'|'gent'|'datv'|'accs'|'ablt'|'loct').

        Optional keyword arguments ``lemma`` and ``gender`` ('masc'|'femn'|'neut') disambiguate homonyms
        such as 'пар' (lemma='пара' / gender='femn' vs lemma='пар' / gender='masc').
        Raises ``ValueError`` if any string argument contains an embedded NUL byte.
        """
        if self._native is not None:
            return self._native.inflect(self._handle, word, case, number, lemma=lemma, gender=gender)
        raise RuntimeError("inflect() requires native backend (librulemma.so)")

    def inflect_adj(
        self, adj: str, case: str, gender: str = "masc", number: str = "sing", *, animate: bool = False
    ) -> tuple[str, bool]:
        """Inflect a Russian adjective/participle to the specified case, gender, number, and animacy."""
        if self._native is not None:
            return self._native.inflect_adj(self._handle, adj, case, gender, number, animate=animate)
        raise RuntimeError("inflect_adj() requires native backend (librulemma.so)")

    def inflect_phrase(
        self,
        phrase: str,
        case: str,
        number: str = "",
        *,
        lemma: str = "",
        gender: str = "",
    ) -> tuple[str, bool]:
        """Inflect a short Russian noun phrase preserving brands, SKU codes, and prepositional tails.

        Optional keyword arguments ``lemma`` and ``gender`` disambiguate the head noun of homonymous phrases.
        Raises ``ValueError`` if any string argument contains an embedded NUL byte.
        """
        if self._native is not None:
            return self._native.inflect_phrase(self._handle, phrase, case, number, lemma=lemma, gender=gender)
        raise RuntimeError("inflect_phrase() requires native backend (librulemma.so)")

    def all_forms(self, word: str) -> list[str]:
        """Return all deduplicated inflected forms from the word's paradigm."""
        if self._native is not None:
            return self._native.all_forms(self._handle, word)
        raise RuntimeError("all_forms() requires native backend (librulemma.so)")

    def agree_number(
        self,
        n: int | float,
        word: str,
        *,
        lemma: str = "",
        gender: str = "",
    ) -> str:
        """Format quantity + agreed Russian noun (e.g. agree_number(21, 'товар') -> '21 товар', agree_number(55, 'пар') -> '55 пар').

        Optional keyword arguments ``lemma`` and ``gender`` disambiguate homonyms (e.g. lemma='пар' -> '55 паров',
        gender='femn' -> '2 пары'). Raises ``ValueError`` if any string argument contains an embedded NUL byte.
        """
        if self._native is not None:
            return self._native.agree_number(self._handle, float(n), word, lemma=lemma, gender=gender)
        raise RuntimeError("agree_number() requires native backend (librulemma.so)")

    def preposition(self, prep: str, next_word: str) -> str:
        """Select the natural Russian phonetic allomorph of a preposition (в/во, с/со, к/ко, о/об/обо)."""
        if self._native is not None and self._native._has_v03_inflect:
            return self._native.preposition(prep, next_word)
        return preposition(prep, next_word)

    # --- High-throughput multi-core Go batch API (GIL-free!) ---

    def _cli_lines(
        self,
        texts: list[str],
        mode: str,
        *,
        stopwords: Iterable[str] | None = None,
        keep_yo: bool = False,
        profile: str | None = None,
        split_hyphens: bool = False,
        compact_codes: bool = False,
        bind_preps: bool = False,
        bind_purpose: bool = False,
        keep_words: Iterable[str] | None = None,
        exclude_adj_to_noun: Iterable[str] | None = None,
    ) -> list[str]:
        if not self.binary:
            raise FileNotFoundError("rulemma CLI binary not found")
        if not texts:
            return []
        clean = [str(t).replace("\n", " ").replace("\r", " ") for t in texts]
        payload = ("\n".join(clean) + "\n").encode("utf-8")
        with self._materialize_override_paths() as ov_paths:
            cmd = [self.binary, "lemmatize", "--data", self.data_dir, "--workers", str(self.workers), "--mode", mode]
            for ov_path in ov_paths:
                cmd.extend(["--overrides", ov_path])
            if keep_yo:
                cmd.append("--keep-yo")
            if profile and profile != "default":
                cmd.extend(["--profile", profile])
            if split_hyphens:
                cmd.append("--split-hyphens")
            if compact_codes:
                cmd.append("--compact-codes")
            if bind_preps:
                cmd.append("--bind-preps")
            if bind_purpose:
                cmd.append("--bind-purpose")
            if keep_words:
                kw = ",".join(str(w).strip() for w in keep_words if str(w).strip())
                if kw:
                    cmd.extend(["--keep-words", kw])
            if exclude_adj_to_noun:
                ex = ",".join(str(w).strip() for w in exclude_adj_to_noun if str(w).strip())
                if ex:
                    cmd.extend(["--exclude-adj-to-noun", ex])

            tmp_stop: Path | None = None
            try:
                if stopwords is not None:
                    sw_list = [str(w).strip() for w in stopwords if str(w).strip()]
                    if not sw_list:
                        cmd.extend(["--stopwords", "none"])
                    else:
                        with tempfile.NamedTemporaryFile("w", encoding="utf-8", suffix=".txt", delete=False) as tf:
                            tf.write("\n".join(sw_list) + "\n")
                            tmp_stop = Path(tf.name)
                        cmd.extend(["--stopwords", str(tmp_stop)])
                proc = subprocess.run(cmd, input=payload, capture_output=True, check=True)
            finally:
                if tmp_stop is not None:
                    try:
                        tmp_stop.unlink()
                    except OSError:
                        pass

        out = proc.stdout.decode("utf-8").splitlines()
        if len(out) != len(clean):
            raise RuntimeError(f"rulemma returned {len(out)} lines for {len(clean)} inputs")
        return out

    def normalize_batch(self, texts: Iterable[str], *, keep_yo: bool = False) -> list[str]:
        """Normalize a batch of phrases across parallel Go goroutines."""
        items = list(texts)
        if not items:
            return []
        if self._native is not None and self._native._has_normalize:
            return self._native.batch(self._handle, items, mode=6 if keep_yo else 5, workers=self.workers)
        return [normalize_phrase(s, keep_yo=keep_yo) for s in items]

    def lemmatize_batch(self, texts: Iterable[str]) -> list[str]:
        """Lemmatize a batch of texts across parallel Go goroutines (bypasses Python GIL)."""
        items = list(texts)
        if not items:
            return []
        if self._native is not None:
            return self._native.batch(self._handle, items, mode=0, workers=self.workers)
        return self._cli_lines(items, mode="text")

    # Backward-compatible alias
    lemmatize_list = lemmatize_batch

    def lemma_keys(
        self,
        texts: Iterable[str],
        *,
        stopwords: Iterable[str] | None = None,
        profile: str | None = None,
    ) -> list[str]:
        """Return canonical sorted, deduplicated lemma keys for a batch of texts in parallel Go."""
        if profile and profile != "default":
            return self.keys_batch(texts, semantic=False, profile=profile, stopwords=stopwords)
        items = list(texts)
        if not items:
            return []
        if self._native is not None:
            if stopwords is None:
                return self._native.batch(self._handle, items, mode=1, workers=self.workers)
            return self._native.batch_stop(self._handle, items, mode=1, stopwords=stopwords, workers=self.workers)
        return self._cli_lines(items, mode="key", stopwords=stopwords)

    def semantic_keys(
        self,
        texts: Iterable[str],
        *,
        stopwords: Iterable[str] | None = None,
        profile: str | None = None,
    ) -> list[str]:
        """Return derivational-aware semantic keys (adj->noun folded) for a batch of texts."""
        if profile and profile != "default":
            return self.keys_batch(texts, semantic=True, profile=profile, stopwords=stopwords)
        items = list(texts)
        if not items:
            return []
        if self._native is not None:
            if stopwords is None:
                return self._native.batch(self._handle, items, mode=2, workers=self.workers)
            return self._native.batch_stop(self._handle, items, mode=2, stopwords=stopwords, workers=self.workers)
        return self._cli_lines(items, mode="semkey", stopwords=stopwords)

    def lemmatize_and_keys(
        self, texts: Iterable[str], *, stopwords: Iterable[str] | None = None
    ) -> list[tuple[str, str]]:
        """Return (lemmatized_text, lemma_key) pairs in a single parallel Go pass."""
        items = list(texts)
        if not items:
            return []
        if self._native is not None:
            rows = (
                self._native.batch(self._handle, items, mode=3, workers=self.workers)
                if stopwords is None
                else self._native.batch_stop(self._handle, items, mode=3, stopwords=stopwords, workers=self.workers)
            )
        else:
            rows = self._cli_lines(items, mode="both", stopwords=stopwords)
        out: list[Any] = rows
        for i, r in enumerate(rows):
            if "\t" in r:
                a, b = r.split("\t", 1)
                out[i] = (a, b)
            else:
                out[i] = (r, "")
        return out  # type: ignore[return-value]

    def lemmatize_all(
        self,
        texts: Iterable[str],
        *,
        stopwords: Iterable[str] | None = None,
        profile: str | None = None,
        normalize_homoglyphs: bool = True,
        split_hyphens: bool = False,
        split_number_unit: bool = True,
        compact_codes: bool = False,
        preserve_prep_bindings: bool = False,
        bind_purpose_prep: bool = False,
        keep_words: Iterable[str] | None = None,
        exclude_adj_to_noun: Iterable[str] | None = None,
    ) -> list[tuple[str, str, str]]:
        """Return (lemmatized_text, lemma_key, semantic_key) triples in a single parallel Go pass.

        Without profile/key options the legacy v0.2 keys are returned unchanged. With profile="technical"
        or any key option (compact_codes, preserve_prep_bindings, keep_words, ...) both key columns are built
        with the same options as key()/keys_batch().
        """
        items = list(texts)
        n = len(items)
        if n == 0:
            return []
        use_ex = (bool(profile) and profile != "default") or bool(
            split_hyphens or compact_codes or preserve_prep_bindings or bind_purpose_prep or keep_words or exclude_adj_to_noun
        )
        if use_ex:
            opts = self._build_key_opts(
                semantic=False,
                profile=profile or "default",
                stopwords=stopwords,
                normalize_homoglyphs=normalize_homoglyphs if (profile and profile != "default") else False,
                split_hyphens=split_hyphens,
                split_number_unit=split_number_unit if (profile and profile != "default") else False,
                compact_codes=compact_codes,
                preserve_prep_bindings=preserve_prep_bindings,
                bind_purpose_prep=bind_purpose_prep,
                keep_words=keep_words,
                exclude_adj_to_noun=exclude_adj_to_noun,
            )

        def fetch(chunk: list[str]) -> list[str]:
            if use_ex:
                if self._native is not None and getattr(self._native, "_has_batch_all_ex", False):
                    return self._native.batch_all_ex(self._handle, chunk, opts, workers=self.workers)
                return self._cli_lines(
                    chunk,
                    mode="all",
                    stopwords=stopwords,
                    profile=profile,
                    split_hyphens=split_hyphens,
                    compact_codes=compact_codes,
                    bind_preps=preserve_prep_bindings,
                    bind_purpose=bind_purpose_prep,
                    keep_words=keep_words,
                    exclude_adj_to_noun=exclude_adj_to_noun,
                )
            if self._native is not None:
                return (
                    self._native.batch(self._handle, chunk, mode=4, workers=self.workers)
                    if stopwords is None
                    else self._native.batch_stop(self._handle, chunk, mode=4, stopwords=stopwords, workers=self.workers)
                )
            return self._cli_lines(chunk, mode="all", stopwords=stopwords)

        def to_triple(r: str) -> tuple[str, str, str]:
            parts = r.split("\t")
            if len(parts) >= 3:
                return (parts[0], parts[1], parts[2])
            if len(parts) == 2:
                return (parts[0], parts[1], "")
            return (r, "", "")

        # Process large batches in 50k chunks + in-place tuple conversion to keep peak RAM lower than 3 separate calls.
        chunk_size = 50_000
        if n <= chunk_size:
            out: list[Any] = fetch(items)
            for i, r in enumerate(out):
                out[i] = to_triple(r)
            return out  # type: ignore[return-value]

        result: list[tuple[str, str, str]] = []
        for start in range(0, n, chunk_size):
            rows = fetch(items[start : start + chunk_size])
            result.extend(to_triple(r) for r in rows)
            del rows
        return result

    def lemmatize_tsv(
        self,
        in_path: str | Path,
        out_path: str | Path,
        *,
        col: int = 0,
        mode: str = "both",
        header: bool = True,
        stopwords: str | Path | None = None,
        keep_yo: bool = False,
        profile: str | None = None,
    ) -> str:
        """Stream a large TSV file directly through Go CLI workers (millions of rows/sec)."""
        if not self.binary:
            raise FileNotFoundError("lemmatize_tsv requires the rulemma CLI binary (make build-cli)")
        with self._materialize_override_paths() as ov_paths:
            cmd = [
                self.binary, "tsv",
                "--data", self.data_dir,
                "--workers", str(self.workers),
                "--in", str(in_path),
                "--out", str(out_path),
                "--col", str(col),
                "--mode", mode,
            ]
            for ov_path in ov_paths:
                cmd.extend(["--overrides", ov_path])
            if stopwords is not None:
                cmd.extend(["--stopwords", str(stopwords)])
            if keep_yo:
                cmd.append("--keep-yo")
            if profile and profile != "default":
                cmd.extend(["--profile", profile])
            if header:
                cmd.append("--header")
            proc = subprocess.run(cmd, capture_output=True, text=True, check=True)
            return proc.stderr.strip()
