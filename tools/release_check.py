"""Pre-release consistency & open-source hygiene check for rulemma.

Zero external dependencies (Python stdlib only). Checks:
1. Single-source version/ABI/schema consistency across Go, Python, JS, conda-forge, manifest, README, CHANGELOG.
2. Dictionary manifest checksums and entry counts (via tools/update_manifest.py).
3. Synchronization of dictionary counts and size in README.md and js/README.md.
4. Synchronization of Python & Node.js/WASM benchmarks (benchmarks/results.json, benchmarks/results_js.json,
   benchmarks/RESULTS.md and README.md — including collapsed <details> tables).
5. Strict synchronization of ALL 6 SVG infographics in assets/ (benchmark, pipeline, version-evolution; Light & Dark)
   with current version, manifest counts, benchmark metrics and benchmarks/render_charts.py output.
6. Detection of stale past-version mentions in active README / RESULTS / js/README / SVG sections.
7. Keep a Changelog structure (dated release header + comparison link).
8. Repository hygiene (no tracked binaries, build artifacts, secrets, or local absolute paths).
"""
from __future__ import annotations

import argparse
import gzip
import json
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "tools"))
import update_manifest  # noqa: E402


def fmt_int(n: int) -> str:
    return f"{n:,}".replace(",", " ")


def parse_semver(v: str) -> tuple[int, int, int]:
    m = re.fullmatch(r"(\d+)\.(\d+)\.(\d+)", v.strip())
    if not m:
        raise ValueError(f"Invalid SemVer: {v!r}")
    return int(m.group(1)), int(m.group(2)), int(m.group(3))


def check_versions(errors: list[str]) -> tuple[str, int, int]:
    version_go = (ROOT / "version.go").read_text(encoding="utf-8")
    m_ver = re.search(r'Version\s*=\s*"([^"]+)"', version_go)
    m_abi = re.search(r"ABIVersion\s*=\s*(\d+)", version_go)
    m_schema = re.search(r"DictSchemaVersion\s*=\s*(\d+)", version_go)
    if not (m_ver and m_abi and m_schema):
        errors.append("version.go: missing Version / ABIVersion / DictSchemaVersion")
        return "", 0, 0
    go_ver = m_ver.group(1)
    go_abi = int(m_abi.group(1))
    go_schema = int(m_schema.group(1))

    pyproject = (ROOT / "pyproject.toml").read_text(encoding="utf-8")
    m_pyp = re.search(r'(?m)^version\s*=\s*"([^"]+)"', pyproject)
    pyp_ver = m_pyp.group(1) if m_pyp else ""
    if pyp_ver != go_ver:
        errors.append(f"Version mismatch: version.go={go_ver!r} != pyproject.toml={pyp_ver!r}")

    py_init = (ROOT / "python/rulemma/__init__.py").read_text(encoding="utf-8")
    m_init = re.search(r'(?m)^__version__\s*=\s*"([^"]+)"', py_init)
    init_ver = m_init.group(1) if m_init else ""
    if init_ver != go_ver:
        errors.append(f"Version mismatch: version.go={go_ver!r} != python/rulemma/__init__.py={init_ver!r}")

    js_pkg_path = ROOT / "js/package.json"
    if js_pkg_path.is_file():
        js_ver = str(json.loads(js_pkg_path.read_text(encoding="utf-8")).get("version", ""))
        if js_ver != go_ver:
            errors.append(f"Version mismatch: version.go={go_ver!r} != js/package.json={js_ver!r}")

    conda_recipe = ROOT / "packaging/conda-forge/recipe.yaml"
    if conda_recipe.is_file():
        m_conda = re.search(r'(?m)^\s*version:\s*"([^"]+)"', conda_recipe.read_text(encoding="utf-8"))
        conda_ver = m_conda.group(1) if m_conda else ""
        if conda_ver != go_ver:
            errors.append(f"Version mismatch: version.go={go_ver!r} != packaging/conda-forge/recipe.yaml={conda_ver!r}")

    manifest = json.loads((ROOT / "data/manifest.json").read_text(encoding="utf-8"))
    if manifest.get("schema_version") != go_schema:
        errors.append(
            f"Schema mismatch: version.go={go_schema} != data/manifest.json={manifest.get('schema_version')}"
        )
    min_ver = str(manifest.get("engine_min_version", ""))
    try:
        if parse_semver(min_ver) > parse_semver(go_ver):
            errors.append(f"manifest.json engine_min_version={min_ver} > version.go={go_ver}")
    except ValueError as e:
        errors.append(f"manifest.json engine_min_version error: {e}")

    readme = (ROOT / "README.md").read_text(encoding="utf-8")
    if f"rulemma {go_ver}" not in readme:
        errors.append(f"README.md does not mention current version 'rulemma {go_ver}'")
    if f"# native {go_ver} {go_abi}" not in readme:
        errors.append(f"README.md Python quickstart comment missing '# native {go_ver} {go_abi}'")

    return go_ver, go_abi, go_schema


def check_manifest_and_readme_counts(errors: list[str], *, require_wasm: bool = False) -> None:
    data_dir = ROOT / "data"
    manifest_path = data_dir / "manifest.json"
    existing = json.loads(manifest_path.read_text(encoding="utf-8"))
    computed = update_manifest.build_manifest(
        data_dir,
        dict_version=existing.get("dict_version", update_manifest.DEFAULT_DICT_VERSION),
        engine_min_version=existing.get("engine_min_version", update_manifest.DEFAULT_ENGINE_MIN_VERSION),
    )
    if existing.get("dict_version") != update_manifest.DEFAULT_DICT_VERSION:
        errors.append(
            f"data/manifest.json dict_version={existing.get('dict_version')!r} != "
            f"tools/update_manifest.py DEFAULT_DICT_VERSION={update_manifest.DEFAULT_DICT_VERSION!r}"
        )
    for field in ("schema_version", "files", "counts", "sha256"):
        if existing.get(field) != computed.get(field):
            errors.append(f"data/manifest.json mismatch in '{field}' (run python3 tools/update_manifest.py)")

    readme = (ROOT / "README.md").read_text(encoding="utf-8")
    for key, val in computed["counts"].items():
        formatted = fmt_int(val)
        if formatted not in readme:
            errors.append(f"README.md missing manifest count {key}={formatted}")
    # Also ensure the lead architecture summary paragraph ("Внутри ядра — ...") exists and stays in sync
    # with manifest counts, paradigm lemma count (W rows), and Python batch speedup range in results_extra.json.
    lead_match = re.search(r"^Внутри ядра — .+$", readme, re.MULTILINE)
    if not lead_match:
        errors.append("README.md missing lead architecture paragraph ('Внутри ядра — ...')")
    else:
        lead = lead_match.group(0)
        for key in ("lemmas", "adj_forms", "adj_noun", "overrides", "morph", "alt_lemmas", "paradigms"):
            formatted = fmt_int(computed["counts"][key])
            if formatted not in lead:
                errors.append(f"README.md lead paragraph ('Внутри ядра — ...') out of sync for {key}: expected '{formatted}'")
        paradigm_lemmas = 0
        with gzip.open(data_dir / "paradigms.tsv.gz", "rt", encoding="utf-8") as pf:
            for line in pf:
                if line.startswith("W\t"):
                    paradigm_lemmas += 1
        fmt_pl = fmt_int(paradigm_lemmas)
        if fmt_pl not in lead:
            errors.append(f"README.md lead paragraph out of sync for paradigm lemma count: expected '{fmt_pl}'")
        extra_path = ROOT / "benchmarks" / "results_extra.json"
        if extra_path.exists():
            extra = json.loads(extra_path.read_text(encoding="utf-8"))
            batch = extra.get("python_cgo_batch", {})
            speeds = [
                float(batch[k]["speedup"])
                for k in ("analyze_batch", "word_candidates_batch", "adj_to_noun_batch")
                if k in batch and "speedup" in batch[k]
            ]
            if speeds:
                lo, hi = min(speeds), max(speeds)
                if f"{lo:.1f}–{hi:.1f}" not in lead:
                    errors.append(f"README.md lead paragraph out of sync for Python speedup range: expected '{lo:.1f}–{hi:.1f}'")

    # Verify WASM size snippet & summary in README.md against built bin/wasm/*.wasm using the same gzip -9 as Makefile.
    wasm_dir = ROOT / "bin" / "wasm"
    measured_gz: dict[str, str] = {}
    for prof in ("thin", "core", "full"):
        wp = wasm_dir / f"rulemma-{prof}.wasm"
        if not wp.exists():
            continue
        raw_len = wp.stat().st_size
        raw_mb = f"{raw_len / 1048576:.2f}"
        gz_proc = subprocess.run(["gzip", "-c", "-9", str(wp)], capture_output=True, check=False)
        gz_len = len(gz_proc.stdout) if gz_proc.returncode == 0 else len(gzip.compress(wp.read_bytes(), compresslevel=9))
        gz_mb = f"{gz_len / 1048576:.2f}"
        measured_gz[prof] = gz_mb
        m_line = re.search(rf"bin/wasm/rulemma-{prof}\.wasm\s+raw=\s*([0-9.]+)\s*MB\s+gzip-9=\s*([0-9.]+)\s*MB", readme)
        if not m_line:
            errors.append(f"README.md missing WASM size line for rulemma-{prof}.wasm")
        elif m_line.group(1) != raw_mb or m_line.group(2) != gz_mb:
            errors.append(
                f"README.md rulemma-{prof}.wasm size mismatch: got raw={m_line.group(1)} gzip-9={m_line.group(2)}, "
                f"expected raw={raw_mb} gzip-9={gz_mb}"
            )
    if len(measured_gz) == 3:
        want_triplet = f"thin {measured_gz['thin']} МБ / core {measured_gz['core']} МБ / full {measured_gz['full']} МБ"
        if readme.count(want_triplet) < 2:
            errors.append(f"README.md WASM triplet summary/tree out of sync: expected '{want_triplet}' at least twice")
    elif measured_gz or require_wasm:
        missing = sorted({"thin", "core", "full"} - set(measured_gz))
        errors.append(f"Incomplete bin/wasm/ build: missing profiles {missing} (run make build-wasm)")

    total_bytes = sum((data_dir / fname).stat().st_size for fname in computed["files"].values())
    size_mib = f"{total_bytes / (1024 * 1024):.1f} МБ"
    size_mb = f"{total_bytes / 1_000_000:.1f} МБ"
    if size_mib not in readme and size_mb not in readme:
        errors.append(
            f"README.md missing actual data/ total size ({size_mib} MiB / {size_mb} MB; {total_bytes} bytes)"
        )


def check_benchmarks_sync(version: str, errors: list[str]) -> None:
    res_path = ROOT / "benchmarks/results.json"
    if not res_path.exists():
        errors.append("benchmarks/results.json not found")
        return
    data = json.loads(res_path.read_text(encoding="utf-8"))
    models = {m["key"]: m for m in data.get("models", [])}
    readme = (ROOT / "README.md").read_text(encoding="utf-8")
    results_md = (ROOT / "benchmarks/RESULTS.md").read_text(encoding="utf-8")

    ru = models.get("rulemma")
    if not ru:
        errors.append("benchmarks/results.json missing 'rulemma' model entry")
        return
    if version and f"rulemma {version}" not in ru.get("model", ""):
        errors.append(
            f"benchmarks/results.json model label {ru.get('model')!r} does not match current version {version!r}"
        )

    # Check key numbers in README.md (table + prose notes)
    expected_in_readme = [
        ("rulemma batch_qps", f"{fmt_int(ru['batch_qps'])} запр/с"),
        ("rulemma single_us", f"{ru['single_us']:.1f} мкс"),
        ("rulemma load_rss_mb", f"{ru['load_rss_mb']:.1f} МБ"),
        ("rulemma peak_rss_mb", f"{ru['peak_rss_mb']:.1f} МБ"),
    ]
    for key, label in [
        ("pymorphy3_cached", "pymorphy3 cached"),
        ("pymorphy3_uncached", "pymorphy3 uncached"),
        ("simplemma", "simplemma"),
    ]:
        m = models.get(key)
        if m:
            expected_in_readme.append((f"{label} single_us", f"{m['single_us']:.1f} мкс"))
            expected_in_readme.append((f"{label} batch_qps", f"{fmt_int(m['batch_qps'])} запр/с"))

    for name, needle in expected_in_readme:
        if needle not in readme:
            errors.append(f"README.md out of sync with benchmarks/results.json ({name}: expected {needle!r})")

    # Specifically verify prose numbers in "Открытые оговорки" match table/results.json
    notes_marker = "## Открытые оговорки по методике замера"
    if notes_marker in readme:
        notes_sec = readme.split(notes_marker, 1)[1].split("\n## ", 1)[0]
        checks = [
            ("simplemma single_us in notes", f"{models['simplemma']['single_us']:.1f} мкс"),
            ("pymorphy3_cached single_us in notes", f"{models['pymorphy3_cached']['single_us']:.1f} мкс"),
            ("rulemma single_us in notes", f"{ru['single_us']:.1f} мкс"),
            ("pymorphy3_cached batch_qps in notes", f"{fmt_int(models['pymorphy3_cached']['batch_qps'])} запр/с"),
            ("pymorphy3_uncached batch_qps in notes", f"{fmt_int(models['pymorphy3_uncached']['batch_qps'])} запр/с"),
        ]
        for name, needle in checks:
            if needle not in notes_sec:
                errors.append(f"README.md methodology notes out of sync ({name}: expected {needle!r})")

    # Check RESULTS.md matches current version and has no stale rulemma X.Y.Z
    if version and f"rulemma](../README.md) {version}" not in results_md:
        errors.append(f"benchmarks/RESULTS.md does not list current version 'rulemma {version}'")
    for m in re.finditer(r"rulemma(?:\]\([^)]+\))?\s+(\d+\.\d+\.\d+)", results_md):
        if m.group(1) != version:
            errors.append(
                f"benchmarks/RESULTS.md contains stale version {m.group(1)!r} (expected {version!r})"
            )


def check_js_benchmark_sync(version: str, errors: list[str]) -> None:
    """Verify Node.js/WASM benchmark results_js.json and README.md Node.js table match current version."""
    js_res_path = ROOT / "benchmarks/results_js.json"
    if not js_res_path.is_file():
        errors.append(
            "benchmarks/results_js.json not found "
            "(run: make build-npm && NODE_PATH=$PWD/tmp/js-bench-env/node_modules node benchmarks/bench_js.mjs --save)"
        )
        return
    data = json.loads(js_res_path.read_text(encoding="utf-8"))
    if version and data.get("rulemma_version") != version:
        errors.append(
            f"benchmarks/results_js.json rulemma_version={data.get('rulemma_version')!r} != {version!r} "
            "(rerun benchmarks/bench_js.mjs --save on current release)"
        )
    models = data.get("models") or []
    ru = next((m for m in models if str(m.get("model", "")).startswith("rulemma ")), None)
    if not ru:
        errors.append("benchmarks/results_js.json missing 'rulemma' model entry")
        return
    if version and f"rulemma {version}" not in str(ru.get("model", "")):
        errors.append(
            f"benchmarks/results_js.json model label {ru.get('model')!r} does not match current version {version!r}"
        )

    js_wasm_path = ROOT / "js/wasm/rulemma-thin.wasm"
    if js_wasm_path.is_file() and "wasm_thin_raw_mb" in data:
        actual_mb = round(js_wasm_path.stat().st_size / (1024 * 1024), 2)
        recorded_mb = round(float(data["wasm_thin_raw_mb"]), 2)
        if actual_mb != recorded_mb:
            errors.append(
                f"benchmarks/results_js.json wasm_thin_raw_mb={recorded_mb:.2f} != js/wasm/rulemma-thin.wasm ({actual_mb:.2f} MiB) "
                "(rerun bench_js.mjs --save after make build-npm)"
            )

    readme = (ROOT / "README.md").read_text(encoding="utf-8")
    js_marker = "<summary>Сравнение в Node.js 22"
    if js_marker not in readme:
        errors.append("README.md missing Node.js 22 comparison section")
        return
    js_sec = readme.split(js_marker, 1)[1].split("</details>", 1)[0]
    expected_header = f"**rulemma {version}** (Go WASM, MIT)"
    if expected_header not in js_sec:
        errors.append(
            f"README.md Node.js 22 table missing current version row {expected_header!r}"
        )
    for m in models:
        name = str(m.get("model", ""))
        qps_str = f"{fmt_int(int(m['batch_qps']))} запр/с"
        us_str = f"{float(m['single_us']):.1f} мкс"
        if qps_str not in js_sec:
            errors.append(f"README.md Node.js table out of sync for {name!r}: expected {qps_str!r}")
        if us_str not in js_sec:
            errors.append(f"README.md Node.js table out of sync for {name!r}: expected {us_str!r}")


def check_svg_charts_sync(version: str, errors: list[str]) -> None:
    """Verify all 6 SVG infographics in assets/ reflect current version, manifest and benchmarks
    and match deterministic output of benchmarks/render_charts.py."""
    assets_dir = ROOT / "assets"
    expected_svgs = (
        "benchmark-light.svg",
        "benchmark-dark.svg",
        "pipeline-light.svg",
        "pipeline-dark.svg",
        "version-evolution-light.svg",
        "version-evolution-dark.svg",
    )
    for fname in expected_svgs:
        if not (assets_dir / fname).is_file():
            errors.append(f"Missing SVG infographic: assets/{fname} (run 'make charts')")

    # 1. Exact deterministic match with benchmarks/render_charts.py
    bench_dir = str(ROOT / "benchmarks")
    if bench_dir not in sys.path:
        sys.path.insert(0, bench_dir)
    try:
        import render_charts  # noqa: E402

        ctx = render_charts.load_context()
        generated = {}
        for theme_name, palette in render_charts.THEMES.items():
            generated[f"version-evolution-{theme_name}.svg"] = render_charts.render_version_evolution(
                theme_name, palette, ctx
            )
            generated[f"benchmark-{theme_name}.svg"] = render_charts.render_benchmark(
                theme_name, palette, ctx
            )
            generated[f"pipeline-{theme_name}.svg"] = render_charts.render_pipeline(
                theme_name, palette, ctx
            )
        for fname, expected_content in generated.items():
            path = assets_dir / fname
            if path.is_file() and path.read_text(encoding="utf-8") != expected_content:
                errors.append(
                    f"assets/{fname} is out of date with version.go/manifest/benchmarks (run 'make charts')"
                )
    except Exception as exc:
        errors.append(f"Failed to verify SVG charts via benchmarks/render_charts.py: {exc}")

    # 2. Explicit version, stale-version & independent source-metric guards on SVG contents
    vtag = f"v{version}"
    raw_results = json.loads((ROOT / "benchmarks/results.json").read_text(encoding="utf-8"))
    raw_ru = next((m for m in raw_results.get("models", []) if m.get("key") == "rulemma"), {})
    raw_scale = raw_results.get("rulemma_scale") or []
    ind_peak_qps = max(
        [int(raw_ru.get("batch_qps", 0)), int(raw_ru.get("semkey_qps", 0))]
        + [int(r.get("lemmatize_qps", 0)) for r in raw_scale]
        + [int(r.get("semkey_qps", 0)) for r in raw_scale]
    )
    ind_peak_label = f"до {int(round(ind_peak_qps / 1000.0))}k запр/с"
    extra_path = ROOT / "benchmarks/results_extra.json"
    raw_extra = json.loads(extra_path.read_text(encoding="utf-8")) if extra_path.is_file() else {}
    raw_js_path = ROOT / "benchmarks/results_js.json"
    raw_js = json.loads(raw_js_path.read_text(encoding="utf-8")) if raw_js_path.is_file() else {}
    for theme in ("light", "dark"):
        bench_svg_path = assets_dir / f"benchmark-{theme}.svg"
        if bench_svg_path.is_file():
            txt = bench_svg_path.read_text(encoding="utf-8")
            if f"rulemma {version}" not in txt:
                errors.append(f"assets/benchmark-{theme}.svg missing current version 'rulemma {version}'")
            if raw_ru and f"{fmt_int(int(raw_ru['batch_qps']))} /с" not in txt:
                errors.append(f"assets/benchmark-{theme}.svg missing batch_qps {fmt_int(int(raw_ru['batch_qps']))}")
            for m in re.finditer(r"rulemma\s+v?(\d+\.\d+\.\d+)", txt):
                if m.group(1) != version:
                    errors.append(
                        f"assets/benchmark-{theme}.svg contains stale version {m.group(0)!r} (expected {version!r})"
                    )

        pipe_svg_path = assets_dir / f"pipeline-{theme}.svg"
        if pipe_svg_path.is_file():
            txt = pipe_svg_path.read_text(encoding="utf-8")
            if f"rulemma {vtag}" not in txt:
                errors.append(f"assets/pipeline-{theme}.svg missing current version 'rulemma {vtag}'")
            if ind_peak_qps and ind_peak_label not in txt:
                errors.append(f"assets/pipeline-{theme}.svg missing independent peak metric {ind_peak_label!r}")
            go_std = raw_extra.get("go_stdlib") or {}
            if go_std:
                go_snip = f"{float(go_std['load_ms']):.0f} мс старт · {float(go_std['load_rss_mb']):.1f} МБ RSS · {float(go_std['lemma_key_us']):.1f} мкс/запр"
                if go_snip not in txt:
                    errors.append(f"assets/pipeline-{theme}.svg missing Go metric {go_snip!r} from results_extra.json")
            cli_tsv = raw_extra.get("cli_tsv") or {}
            if cli_tsv:
                cq = int(cli_tsv["qps"])
                cl = f"{cq / 1_000_000:.2f}M/с" if cq >= 1_000_000 else f"{int(round(cq / 1000.0))}k/с"
                if f"TSV {cl}" not in txt:
                    errors.append(f"assets/pipeline-{theme}.svg missing CLI metric 'TSV {cl}' from results_extra.json")
            if raw_js.get("wasm_thin_gzip_mb") is not None:
                ws = f"WASM {float(raw_js['wasm_thin_gzip_mb']):.2f} МБ gzip"
                if ws not in txt:
                    errors.append(f"assets/pipeline-{theme}.svg missing {ws!r} from results_js.json")
            for m in re.finditer(r"rulemma\s+v?(\d+\.\d+\.\d+)", txt):
                if m.group(1) != version:
                    errors.append(
                        f"assets/pipeline-{theme}.svg contains stale version {m.group(0)!r} (expected {version!r})"
                    )

        evo_svg_path = assets_dir / f"version-evolution-{theme}.svg"
        if evo_svg_path.is_file():
            txt = evo_svg_path.read_text(encoding="utf-8")
            if f"v0.2.0 → {vtag}" not in txt:
                errors.append(
                    f"assets/version-evolution-{theme}.svg does not reach current version 'v0.2.0 → {vtag}'"
                )
            if ind_peak_qps and ind_peak_label not in txt:
                errors.append(f"assets/version-evolution-{theme}.svg missing independent peak metric {ind_peak_label!r}")


def check_extra_benchmark_sync(version: str, errors: list[str]) -> None:
    """Verify benchmarks/results_extra.json exists, matches version, and its speedups match README.md."""
    p = ROOT / "benchmarks/results_extra.json"
    if not p.is_file():
        errors.append("Missing benchmarks/results_extra.json (run 'python3 benchmarks/bench_extra.py')")
        return
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
    except Exception as exc:
        errors.append(f"Invalid benchmarks/results_extra.json: {exc}")
        return
    if data.get("rulemma_version") != version:
        errors.append(
            f"benchmarks/results_extra.json has rulemma_version={data.get('rulemma_version')!r}, expected {version!r}"
        )
    readme = (ROOT / "README.md").read_text(encoding="utf-8")
    py_batch = data.get("python_cgo_batch") or {}
    for method in ("analyze_batch", "word_candidates_batch", "adj_to_noun_batch"):
        row = py_batch.get(method)
        if not isinstance(row, dict) or "speedup" not in row:
            errors.append(f"benchmarks/results_extra.json missing python_cgo_batch.{method}")
            continue
        sp = f"{float(row['speedup']):.1f}×"
        if sp not in readme:
            errors.append(f"README.md missing measured {method} speedup {sp!r} from benchmarks/results_extra.json")


def check_stale_version_mentions(version: str, errors: list[str]) -> None:
    """Catch forgotten old version numbers in README.md and js/README.md active sections."""
    readme = (ROOT / "README.md").read_text(encoding="utf-8")
    # Every 'rulemma X.Y.Z' in README.md refers to the current release (historical entries use 'v0.2.0' etc.)
    for m in re.finditer(r"\brulemma\s+(\d+\.\d+\.\d+)\b", readme):
        if m.group(1) != version:
            errors.append(
                f"README.md contains stale version reference {m.group(0)!r} (expected 'rulemma {version}')"
            )
    # Release badge and evolution heading must point to current version
    if f"release-v{version}-" not in readme:
        errors.append(f"README.md release badge missing 'release-v{version}-'")
    if f"Динамика версий (v0.2.0 → v{version})" not in readme:
        errors.append(f"README.md evolution heading missing 'Динамика версий (v0.2.0 → v{version})'")
    # Release-pinned asset URLs so historical PyPI pages keep exact version infographics
    for m in re.finditer(r"https://raw\.githubusercontent\.com/DimaKorshikov/rulemma/([^/]+)/assets/([A-Za-z0-9_.-]+\.svg)", readme):
        ref, fname = m.group(1), m.group(2)
        if ref != f"v{version}":
            errors.append(
                f"README.md pins assets/{fname} to ref {ref!r} instead of release tag 'v{version}'"
            )

    js_readme_path = ROOT / "js/README.md"
    if js_readme_path.is_file():
        js_readme = js_readme_path.read_text(encoding="utf-8")
        for m in re.finditer(r"\b(?:rulemma\s+|npm-v)v?(\d+\.\d+\.\d+)\b", js_readme):
            if m.group(1) != version:
                errors.append(
                    f"js/README.md contains stale version reference {m.group(0)!r} (expected {version!r})"
                )


def check_changelog(version: str, errors: list[str]) -> None:
    cl = (ROOT / "CHANGELOG.md").read_text(encoding="utf-8")
    if not re.search(rf"(?m)^## \[{re.escape(version)}\] - \d{{4}}-\d{{2}}-\d{{2}}\s*$", cl):
        errors.append(f"CHANGELOG.md missing dated heading '## [{version}] - YYYY-MM-DD'")
    if not re.search(rf"(?m)^\[{re.escape(version)}\]:\s+https://", cl):
        errors.append(f"CHANGELOG.md missing Keep a Changelog reference link '[{version}]: https://...'")


def check_repo_hygiene(errors: list[str]) -> None:
    try:
        out = subprocess.check_output(["git", "ls-files"], cwd=ROOT, text=True)
        files = [line.strip() for line in out.splitlines() if line.strip()]
    except Exception:
        return

    forbidden_prefixes = (
        "private/", "raw_dicts/", "bin/", "build/", "dist/", "python/rulemma/data/",
        "js/wasm/", "js/data/", "js/dist/", "js/node_modules/",
    )
    forbidden_names = {"AGENTS.md", "CLAUDE.md", "GEMINI.md"}
    forbidden_suffixes = (".so", ".dylib", ".dll", ".pyc", ".egg-info", ".wasm", ".tgz")
    path_leak_re = re.compile(r"(/home/[a-zA-Z0-9._-]+/|/Users/[a-zA-Z0-9._-]+/|C:\\Users\\)")

    for req_file in ("LICENSE", "THIRD_PARTY_LICENSES", "MANIFEST.in"):
        if not (ROOT / req_file).is_file():
            errors.append(f"Missing required distribution file: {req_file}")

    for rel in files:
        p = ROOT / rel
        if rel.startswith(forbidden_prefixes) or p.name in forbidden_names or rel.endswith(forbidden_suffixes):
            errors.append(f"Forbidden file tracked in git: {rel}")
            continue
        if rel == "tools/release_check.py" or rel.endswith((".gz", ".png", ".jpg", ".wasm")):
            continue
        if not p.is_file():
            continue
        try:
            text = p.read_text(encoding="utf-8")
        except UnicodeDecodeError:
            continue
        m = path_leak_re.search(text)
        if m:
            errors.append(f"Local absolute path leak in {rel}: {m.group(0)!r}")


def check_backlinks_and_platform_docs(version: str, errors: list[str]) -> None:
    """Verify every public README and package manifest has a backlink to https://rulemma.ru/
    and stays synchronized with current version and dictionary counts."""
    manifest = json.loads((ROOT / "data/manifest.json").read_text(encoding="utf-8"))
    counts = manifest.get("counts", {})
    required_backlink_files = (
        "README.md",
        "pyproject.toml",
        "js/README.md",
        "js/package.json",
        "packaging/conda-forge/recipe.yaml",
        "examples/README.md",
        "examples/notebooks/README.md",
    )
    for rel in required_backlink_files:
        p = ROOT / rel
        if not p.is_file():
            continue
        text = p.read_text(encoding="utf-8")
        if "https://rulemma.ru/" not in text:
            errors.append(f"{rel} missing required backlink to 'https://rulemma.ru/'")

    js_readme_path = ROOT / "js/README.md"
    if js_readme_path.is_file():
        js_readme = js_readme_path.read_text(encoding="utf-8")
        if version and f"v{version}" not in js_readme:
            errors.append(f"js/README.md missing current version badge 'v{version}'")
        dict_ver = manifest.get("dict_version", "")
        if dict_ver and dict_ver not in js_readme:
            errors.append(f"js/README.md missing current dict_version {dict_ver!r}")
        for key in ("lemmas", "adj_forms", "morph", "paradigms"):
            if key in counts:
                formatted = fmt_int(counts[key])
                if formatted not in js_readme:
                    errors.append(f"js/README.md missing manifest count {key}={formatted}")


def main() -> int:
    parser = argparse.ArgumentParser(description="Pre-release consistency & open-source hygiene check for rulemma")
    parser.add_argument(
        "--require-wasm",
        action="store_true",
        help="Fail when bin/wasm/rulemma-{thin,core,full}.wasm are absent instead of skipping WASM size verification",
    )
    args = parser.parse_args()

    errors: list[str] = []
    version, abi, schema = check_versions(errors)
    check_manifest_and_readme_counts(errors, require_wasm=args.require_wasm)
    check_backlinks_and_platform_docs(version, errors)
    check_benchmarks_sync(version, errors)
    check_js_benchmark_sync(version, errors)
    check_extra_benchmark_sync(version, errors)
    check_svg_charts_sync(version, errors)
    check_stale_version_mentions(version, errors)
    check_changelog(version, errors)
    check_repo_hygiene(errors)

    if errors:
        print(f"[release-check] FAILED ({len(errors)} issue(s)):", file=sys.stderr)
        for err in errors:
            print(f"  - {err}", file=sys.stderr)
        return 1

    print(
        f"[release-check] OK: version={version}, abi={abi}, dict_schema={schema}, "
        "manifest/README/CHANGELOG/benchmarks(Py+JS)/6-SVGs/backlinks/hygiene verified"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
