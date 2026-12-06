#!/usr/bin/env python3
"""Reproducible runtime benchmark for Go stdlib, CLI `tsv`, and Python CGO v0.7+ batch methods.

Writes benchmarks/results_extra.json so pipeline SVG cards, README.md, and tools/release_check.py
use live measured metrics strictly matching the current version in version.go (no hardcoded constants).
"""
from __future__ import annotations

import gzip
import json
import os
import re
import shutil
import statistics
import subprocess
import sys
import tempfile
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
GO_BIN = os.environ.get("GO") or shutil.which("go") or "go"
OUT_PATH = ROOT / "benchmarks" / "results_extra.json"


def read_version() -> str:
    txt = (ROOT / "version.go").read_text(encoding="utf-8")
    m = re.search(r'Version\s*=\s*"([^"]+)"', txt)
    if not m:
        raise RuntimeError("Cannot read Version from version.go")
    return m.group(1)


def bench_go_stdlib() -> dict:
    prog = r'''package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/DimaKorshikov/rulemma"
)

func rssMB() float64 {
	if b, err := os.ReadFile("/proc/self/status"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "VmRSS:") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					var kb float64
					fmt.Sscanf(fields[1], "%f", &kb)
					return kb / 1024.0
				}
			}
		}
	}
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err == nil {
		return float64(ru.Maxrss) / 1024.0
	}
	return 0
}

func main() {
	t0 := time.Now()
	lem, err := rulemma.Load("data")
	if err != nil {
		panic(err)
	}
	loadMS := float64(time.Since(t0).Microseconds()) / 1000.0
	runtime.GC()
	rss := rssMB()

	q := "зимние кроссовки найк для бега 42 размер"
	br := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		var sink string
		for i := 0; i < b.N; i++ {
			sink = lem.LemmaKey(q)
		}
		_ = sink
	})
	nsPerOp := float64(br.T.Nanoseconds()) / float64(br.N)
	fmt.Printf("%.1f %.1f %.2f %d %d\n", loadMS, rss, nsPerOp/1000.0, br.AllocedBytesPerOp(), br.AllocsPerOp())
}
'''
    with tempfile.TemporaryDirectory(prefix="rulemma-gobench-") as td:
        src = Path(td) / "main.go"
        src.write_text(prog, encoding="utf-8")
        bin_path = Path(td) / "gobench"
        subprocess.run([GO_BIN, "build", "-o", str(bin_path), str(src)], cwd=ROOT, check=True)
        loads, rsss, uss = [], [], []
        bytes_op = allocs_op = 0
        for _ in range(3):
            out = subprocess.check_output([str(bin_path)], cwd=ROOT, text=True).strip()
            lm, rs, us, bo, ao = out.split()
            loads.append(float(lm))
            rsss.append(float(rs))
            uss.append(float(us))
            bytes_op, allocs_op = int(bo), int(ao)
    return {
        "load_ms": round(statistics.median(loads), 1),
        "load_rss_mb": round(statistics.median(rsss), 1),
        "lemma_key_us": round(statistics.median(uss), 1),
        "lemma_key_bytes_per_op": bytes_op,
        "lemma_key_allocs_per_op": allocs_op,
        "runs": 3,
    }


def bench_cli_tsv(rows: int = 500_000, workers: int | None = None) -> dict:
    if workers is None:
        workers = os.cpu_count() or 4
    sample = [
        "зимние кроссовки найк для бега",
        "труба из нержавеющей стали 25 мм",
        "продувочный пистолет с комплектом сопел",
        "беспроводная блютуз колонка с микрофоном",
        "шуруповерт аккумуляторный 18в 2ач кейс",
    ]
    with tempfile.TemporaryDirectory(prefix="rulemma-clibench-") as td:
        # Always compile CLI from the current working tree so benchmarks never measure a stale binary.
        cli = Path(td) / "rulemma"
        subprocess.run([GO_BIN, "build", "-o", str(cli), "./cmd/rulemma"], cwd=ROOT, check=True)
        inp = Path(td) / "in.tsv"
        outp = Path(td) / "out.tsv"
        with inp.open("w", encoding="utf-8") as fh:
            for i in range(rows):
                fh.write(f"{i}\t{sample[i % len(sample)]}\n")
        times = []
        for _ in range(3):
            t0 = time.perf_counter()
            subprocess.run(
                [
                    str(cli),
                    "tsv",
                    "-in",
                    str(inp),
                    "-out",
                    str(outp),
                    "-col",
                    "1",
                    "-mode",
                    "semkey",
                    "-workers",
                    str(workers),
                    "-data",
                    str(ROOT / "data"),
                ],
                cwd=ROOT,
                check=True,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
            )
            times.append(time.perf_counter() - t0)
        med_s = statistics.median(times)
        qps = int(round(rows / med_s))
    return {
        "rows": rows,
        "workers": workers,
        "mode": "semkey",
        "median_s": round(med_s, 3),
        "qps": qps,
        "runs": 3,
    }


def bench_python_cgo_batches(n_tokens: int = 1000, runs: int = 10) -> dict:
    sys.path.insert(0, str(ROOT / "python"))
    from rulemma import RuLemma  # noqa: E402

    tokens: list[str] = []
    with gzip.open(ROOT / "data" / "morph.tsv.gz", "rt", encoding="utf-8") as fh:
        for line in fh:
            if not line or line.startswith("#"):
                continue
            w = line.split("\t", 1)[0].strip()
            if w:
                tokens.append(w)
                if len(tokens) >= n_tokens:
                    break

    lem = RuLemma(data_dir=str(ROOT / "data"))
    # Warm up lazy tables once before timing
    lem.analyze_batch(tokens[:10])
    lem.word_candidates_batch(tokens[:10])
    lem.adj_to_noun_batch(tokens[:10])

    def measure(single_fn, batch_fn) -> dict:
        s_times, b_times = [], []
        for _ in range(runs):
            t0 = time.perf_counter()
            for tok in tokens:
                single_fn(tok)
            s_times.append((time.perf_counter() - t0) * 1000.0)
            t1 = time.perf_counter()
            batch_fn(tokens)
            b_times.append((time.perf_counter() - t1) * 1000.0)
        s_ms = statistics.median(s_times)
        b_ms = statistics.median(b_times)
        return {
            "single_ms": round(s_ms, 2),
            "batch_ms": round(b_ms, 2),
            "speedup": round(s_ms / b_ms, 1),
        }

    return {
        "unique_tokens": len(tokens),
        "runs": runs,
        "analyze_batch": measure(lem.analyze, lem.analyze_batch),
        "word_candidates_batch": measure(lem.word_candidates, lem.word_candidates_batch),
        "adj_to_noun_batch": measure(lem.adj_to_noun, lem.adj_to_noun_batch),
    }


def main() -> int:
    ver = read_version()
    data = {
        "rulemma_version": ver,
        "go_stdlib": bench_go_stdlib(),
        "cli_tsv": bench_cli_tsv(),
        "python_cgo_batch": bench_python_cgo_batches(),
    }
    OUT_PATH.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(data, ensure_ascii=False, indent=2))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
