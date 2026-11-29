"""Example 14: Choosing the right key mode — candidate recall vs false merges on 50 contrastive pairs.

Demonstrates the practical trade-off between rulemma normalization modes on 25 equivalent
query pairs and 25 minimal-edit pairs with different meanings (negation/prepositions,
purpose vs material, technical decimals/dimensions, and directional word order).
"""
from __future__ import annotations

from pathlib import Path
from typing import Callable

from rulemma import RuLemma

PAIRS_PATH = Path(__file__).resolve().parents[2] / "tests" / "golden" / "golden_contrastive_pairs.tsv"


def load_pairs(path: Path) -> list[tuple[str, str, str, str]]:
    rows: list[tuple[str, str, str, str]] = []
    for line in path.read_text(encoding="utf-8").splitlines():
        s = line.strip()
        if not s or s.startswith("#"):
            continue
        label, category, a, b = s.split("\t")[:4]
        rows.append((label, category, a, b))
    return rows


def main() -> None:
    pairs = load_pairs(PAIRS_PATH)
    equiv = [p for p in pairs if p[0] == "equiv"]
    diff = [p for p in pairs if p[0] == "diff"]
    assert len(equiv) == 25 and len(diff) == 25, f"expected 25+25 pairs, got {len(equiv)}+{len(diff)}"

    with RuLemma() as lem:
        modes: list[tuple[str, str, Callable[[str], str]]] = [
            ("normalize_phrase", "Точный кэш / дедуп строк", lambda s: lem.normalize_phrase(s)),
            ("lemmatize", "Полнотекст / сохранение порядка", lambda s: lem.lemmatize(s)),
            ("lemma_key", "Базовый поиск кандидатов", lambda s: lem.lemma_key(s)),
            ("semantic_key", "Широкий recall (adj -> noun)", lambda s: lem.semantic_key(s)),
            (
                "tech_semkey",
                "Технический e-commerce recall",
                lambda s: lem.key(s, semantic=True, profile="technical", split_hyphens=True, compact_codes=True),
            ),
            (
                "tech_bind_preps",
                "Защита отрицаний/предлогов (без для_)",
                lambda s: lem.key(
                    s,
                    semantic=True,
                    profile="technical",
                    split_hyphens=True,
                    compact_codes=True,
                    preserve_prep_bindings=True,
                ),
            ),
            (
                "tech_strict",
                "Макс. защита (+привязка для_X)",
                lambda s: lem.key(
                    s,
                    semantic=True,
                    profile="technical",
                    split_hyphens=True,
                    compact_codes=True,
                    preserve_prep_bindings=True,
                    bind_purpose_prep=True,
                ),
            ),
        ]

        print(f"{'Режим':<18} | {'Верные склейки':<16} | {'Ложные склейки':<16} | Назначение")
        print("-" * 92)
        stats: dict[str, tuple[int, int]] = {}
        for name, purpose, fn in modes:
            tp = sum(1 for _, _, a, b in equiv if fn(a) == fn(b))
            fp = sum(1 for _, _, a, b in diff if fn(a) == fn(b))
            stats[name] = (tp, fp)
            print(f"{name:<18} | {tp:2d}/25 ({tp * 4:3d}%)    | {fp:2d}/25 ({fp * 4:3d}%)    | {purpose}")

        # Verify expected safety/recall monotonicity across modes:
        # tech_bind_preps cuts negation FP while keeping high recall; tech_strict cuts purpose-vs-material FP too.
        assert stats["tech_semkey"][0] >= 20, "tech_semkey should achieve high recall on equivalent pairs"
        assert stats["tech_bind_preps"][1] < stats["tech_semkey"][1], "preserve_prep_bindings must cut negation FP"
        assert stats["tech_strict"][1] < stats["tech_bind_preps"][1], "bind_purpose_prep must cut purpose/material FP"
        assert stats["tech_strict"][1] <= 8, f"unexpectedly high FP in tech_strict: {stats['tech_strict'][1]}"

        # Show what even tech_strict cannot separate (bag-of-words directional pairs):
        remaining_fp = [
            (cat, a, b)
            for _, cat, a, b in diff
            if modes[-1][2](a) == modes[-1][2](b)
        ]
        print("\nГраница мешка слов (оставшиеся коллизии в tech_strict — требуют порядка слов / lemmatize):")
        for cat, a, b in remaining_fp:
            print(f"  [{cat}] {a!r}  vs  {b!r}")


if __name__ == "__main__":
    main()
