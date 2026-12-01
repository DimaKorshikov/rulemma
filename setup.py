"""Strict setuptools build hook: builds librulemma via Go into build_lib and bundles data/ + licenses.

Design invariants (v0.5.0):
- Never pollutes the source tree (`python/rulemma/`) during non-editable builds (sdist -> wheel).
- Fails fast with a clear error if Go (or RULEMMA_PREBUILT_LIB), capi/capi.go, required data/ files,
  or license files (LICENSE, THIRD_PARTY_LICENSES) are missing.
- Emits platform-specific `py3-none-<plat>` wheel tags because the ctypes binding is CPython-ABI-independent.
"""
from __future__ import annotations

import os
import platform
import shutil
import subprocess
from pathlib import Path
from setuptools import setup
from setuptools.command.build_py import build_py as _build_py
from setuptools.dist import Distribution

try:
    from setuptools.command.bdist_wheel import bdist_wheel as _bdist_wheel
except ImportError:
    try:
        from wheel.bdist_wheel import bdist_wheel as _bdist_wheel  # type: ignore[no-redef]
    except ImportError:  # pragma: no cover - wheel is optional for sdist-only builds
        _bdist_wheel = None

ROOT = Path(__file__).resolve().parent
PKG_DIR = ROOT / "python" / "rulemma"

REQUIRED_DATA_FILES: tuple[str, ...] = (
    "lemmas.tsv.gz",
    "adj_forms.tsv.gz",
    "types.tsv.gz",
    "adj_noun.tsv.gz",
    "morph.tsv.gz",
    "alt_lemmas.tsv.gz",
    "paradigms.tsv.gz",
    "overrides.tsv",
    "manifest.json",
)

REQUIRED_LICENSE_FILES: tuple[str, ...] = (
    "LICENSE",
    "THIRD_PARTY_LICENSES",
)


def shared_lib_name() -> str:
    sys_name = platform.system()
    if sys_name == "Darwin":
        return "librulemma.dylib"
    if sys_name == "Windows":
        return "rulemma.dll"
    return "librulemma.so"


def build_shared_library(dst_path: Path) -> None:
    """Build or copy the native CGO shared library directly into dst_path."""
    prebuilt = os.environ.get("RULEMMA_PREBUILT_LIB", "").strip()
    if prebuilt:
        src = Path(prebuilt)
        if not src.is_file():
            raise RuntimeError(f"RULEMMA_PREBUILT_LIB does not exist: {src}")
        dst_path.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(src, dst_path)
        return

    capi_src = ROOT / "capi" / "capi.go"
    if not capi_src.is_file():
        raise RuntimeError(
            f"Missing Go C-ABI source {capi_src}. Cannot build native rulemma library."
        )
    go_bin = shutil.which("go")
    if not go_bin:
        raise RuntimeError(
            "Go toolchain (`go` 1.23+) with CGO_ENABLED=1 is required to build rulemma from source. "
            "Install a prebuilt wheel from PyPI or install Go before running pip."
        )

    dst_abs = dst_path.resolve()
    dst_abs.parent.mkdir(parents=True, exist_ok=True)
    ldflags = "-s -w"
    if platform.system() == "Windows":
        # Statically link libgcc so rulemma.dll works on clean Windows machines without MinGW in PATH.
        ldflags = '-s -w -extldflags "-static-libgcc"'

    env = os.environ.copy()
    env.setdefault("CGO_ENABLED", "1")
    subprocess.check_call(
        [
            go_bin,
            "build",
            "-buildvcs=false",
            "-trimpath",
            f"-ldflags={ldflags}",
            "-buildmode=c-shared",
            "-o",
            str(dst_abs),
            "./capi",
        ],
        cwd=str(ROOT),
        env=env,
    )
    hdr = dst_abs.with_suffix(".h")
    if hdr.exists():
        hdr.unlink()
    if not dst_abs.is_file():
        raise RuntimeError(f"Go build completed without producing {dst_abs}")


class build_py(_build_py):
    def run(self) -> None:
        super().run()
        lib_name = shared_lib_name()

        if self.editable_mode:
            target_lib = PKG_DIR / lib_name
            if not target_lib.exists() or os.environ.get("RULEMMA_REBUILD", "") == "1":
                build_shared_library(target_lib)
            return

        pkg_out = Path(self.build_lib) / "rulemma"
        pkg_out.mkdir(parents=True, exist_ok=True)

        # Remove any stale shared libs that might have been copied from source tree
        for stale_name in ("librulemma.so", "librulemma.dylib", "rulemma.dll"):
            stale = pkg_out / stale_name
            if stale.exists():
                stale.unlink()

        build_shared_library(pkg_out / lib_name)

        # Bundle all required dictionary tables (fail fast if any file is missing)
        pkg_data = pkg_out / "data"
        pkg_data.mkdir(parents=True, exist_ok=True)
        missing: list[str] = []
        for fname in REQUIRED_DATA_FILES:
            src = ROOT / "data" / fname
            if not src.is_file():
                missing.append(f"data/{fname}")
            else:
                shutil.copy2(src, pkg_data / fname)

        for fname in REQUIRED_LICENSE_FILES:
            src = ROOT / fname
            if not src.is_file():
                missing.append(fname)
            else:
                shutil.copy2(src, pkg_out / fname)

        if missing:
            raise RuntimeError(
                "Missing required package files during rulemma wheel build: " + ", ".join(missing)
            )


class BinaryDistribution(Distribution):
    """Mark distribution as platform-specific so setuptools installs files into platlib root."""

    def has_ext_modules(self) -> bool:
        return True


cmdclass: dict[str, type] = {"build_py": build_py}
if _bdist_wheel is not None:
    class bdist_wheel(_bdist_wheel):  # type: ignore[misc]
        """Emit a platform-specific wheel tag (e.g. py3-none-manylinux_2_28_x86_64)."""

        def finalize_options(self) -> None:
            super().finalize_options()
            self.root_is_pure = False

        def get_tag(self) -> tuple[str, str, str]:
            _, _, plat = super().get_tag()
            override_plat = os.environ.get("RULEMMA_PLAT_NAME", "").strip()
            if override_plat:
                plat = override_plat
            return "py3", "none", plat

    cmdclass["bdist_wheel"] = bdist_wheel


setup(cmdclass=cmdclass, distclass=BinaryDistribution)
