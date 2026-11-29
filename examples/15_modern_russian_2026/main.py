"""Пример 15: Живой современный русский язык 2018–2026 в rulemma (v0.4.3).

Показывает работу встроенного слоя современной русской лексики (сленг, видео/стриминг,
ИИ/IT, медиа и повседневная речь, отсутствующие в OpenCorpora ~2015 года) во всех
подсистемах: лемматизация, дедупликация, морфоанализ, склонение фраз и согласование
с числительными.
"""
from __future__ import annotations

import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "python"))

from rulemma import RuLemma


def main() -> None:
    with RuLemma() as lem:
        print("=== 1. Лемматизация современной лексики (2018–2026) ===")
        samples = [
            "вайбовые видосы про нейросети и промпты",
            "стример рофлил и чилил с комьюнити",
            "задеплоили фичи и пофиксили баги в пайплайне",
            "селлер на маркетплейсе с кэшбэком и промокодами",
            "износостойкость ламината и парфюмированная термопаста",
        ]
        for text in samples:
            print(f"  {text}")
            print(f"    -> {lem.lemmatize(text)}")
            print(f"    key: {lem.lemma_key(text)}")

        print("\n=== 2. Морфоанализ и управление предлогов ===")
        for word in ("вайбовая", "видосов", "рофлит", "кринжом", "нейросетей", "вуаля"):
            info = lem.analyze(word)
            print(
                f"  {word:12s} -> lemma={info['lemma']:12s} pos={info.get('pos', '-'):4s} "
                f"gender={info.get('gender', '-'):4s} number={info.get('number', '-'):4s} cases={info.get('cases', [])}"
            )

        print("\n=== 3. Склонение фраз и согласование с числами ===")
        for phrase, case in (
            ("вайбовый подкаст", "loct"),
            ("кринжовый видос", "ablt"),
            ("генеративная нейросеть", "gent"),
            ("крупный маркетплейс", "loct"),
        ):
            inflected, ok = lem.inflect_phrase(phrase, case)
            print(f"  {phrase:24s} [{case}] -> {inflected} (ok={ok})")

        for n, phrase in (
            (2, "видос"),
            (5, "видос"),
            (3, "вайбовый стрим"),
            (5, "вайбовый стрим"),
            (2, "кринжовая история"),
            (5, "нейросеть"),
            (5, "промпт"),
        ):
            print(f"  {n:2d} + {phrase:20s} -> {lem.agree_number(n, phrase)}")


if __name__ == "__main__":
    main()
