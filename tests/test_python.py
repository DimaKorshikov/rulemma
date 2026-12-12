"""Unit and golden regression tests for the rulemma Python package (native CGO & CLI fallback)."""
from __future__ import annotations

import os
import subprocess
import sys
import tempfile
import time
import unittest
from pathlib import Path

from rulemma import (
    DEFAULT_STOP_WORDS,
    ECOMMERCE_STOP_WORDS,
    GENERAL_STOP_WORDS,
    RuLemma,
    __version__,
    normalize_homoglyphs,
    normalize_phrase,
    pluralize_form,
    preposition,
)

ROOT = Path(__file__).resolve().parents[1]
GOLDEN_DIR = ROOT / "tests" / "golden"


class TestRuLemmaPython(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.lem = RuLemma(workers=4)

    @classmethod
    def tearDownClass(cls) -> None:
        cls.lem.close()

    def test_backend_version_and_abi(self) -> None:
        self.assertEqual(self.lem.backend, "native")
        self.assertEqual(__version__, "0.8.5")
        self.assertEqual(self.lem.abi_version, 1)
        self.assertEqual(self.lem.library_version, __version__)
        st = self.lem.stats()
        self.assertGreaterEqual(st["lemmas"], 150_000)
        self.assertGreaterEqual(st["adj_noun"], 3_500)
        self.assertGreaterEqual(st["overrides"], 300)

    def test_single_word_and_v021_fixes(self) -> None:
        cases = {
            "кроссовки": "кроссовок",
            "спрей": "спрей",
            "сяоми": "сяоми",
            "хуавей": "хуавей",
            "хонор": "хонор",
            "кофемашина": "кофемашина",
            "кружка": "кружка",
            "сад": "сад",
            "сады": "сад",
            "авент": "авент",
            "шиммер": "шиммер",
            "энзим": "энзим",
            "флок": "флок",
            "муссовый": "муссовый",
            "мороженое": "мороженое",
            "бодиметрии": "бодиметрия",
            "комаров": "комар",
            "роботов-пылесосов": "робот-пылесос",
            # v0.2.1 fixes
            "отпариватели": "отпариватель",
            "дочерей": "дочь",
            "воробьев": "воробей",
            "автодорог": "автодорога",
            "большие": "большой",
            "см": "см",
            "мм": "мм",
            "кг": "кг",
            "квт": "квт",
            "мл": "мл",
            "шт": "шт",
            "е": "е",
            "д": "д",
            "т": "т",
            "мелки": "мелок",
            "полка": "полка",
            "оцинкованные": "оцинкованный",
            "встраиваемые": "встраиваемый",
            "развивающие": "развивающий",
            "плавающие": "плавающий",
            "обслуживаемые": "обслуживаемый",
            "орнаментированные": "орнаментированный",
            "оксидированные": "оксидированный",
        }
        for w, want in cases.items():
            self.assertEqual(self.lem.word(w), want, f"word({w!r})")

    def test_normalize_phrase(self) -> None:
        raw = "  Купить   Чёрные  кроссовки, 42 см! "
        self.assertEqual(normalize_phrase(raw), "купить черные кроссовки 42 см")
        self.assertEqual(normalize_phrase(raw, keep_yo=True), "купить чёрные кроссовки 42 см")
        self.assertEqual(self.lem.normalize_phrase(raw), "купить черные кроссовки 42 см")
        self.assertEqual(self.lem.normalize_phrase(raw, keep_yo=True), "купить чёрные кроссовки 42 см")
        self.assertEqual(
            self.lem.normalize_batch([raw, "Ёлка-иголка (180 см)"]),
            ["купить черные кроссовки 42 см", "елка-иголка 180 см"],
        )
        self.assertEqual(
            self.lem.normalize_batch([raw, "Ёлка-иголка (180 см)"], keep_yo=True),
            ["купить чёрные кроссовки 42 см", "ёлка-иголка 180 см"],
        )

    def test_lemma_key_semantic_key_and_custom_stopwords(self) -> None:
        self.assertEqual(
            self.lem.lemma_key("Купить зимние кроссовки Найк"),
            self.lem.lemma_key("кроссовки найки зимний"),
        )
        # Custom stopwords (single + batch + empty stop set)
        self.assertIn("купить", DEFAULT_STOP_WORDS)
        self.assertEqual(
            self.lem.lemma_key("Купить кроссовки в Москве", stopwords={"в", "москва"}),
            "кроссовок купить",
        )
        self.assertEqual(
            self.lem.lemma_key("Купить в Москве", stopwords=[]),
            "в купить москва",
        )
        self.assertEqual(
            self.lem.semantic_key("Купить зимние кроссовки в Москве", stopwords={"в", "москва"}),
            "зима кроссовок купить",
        )
        batch = ["Купить зимние кроссовки в Москве", "Кроссовки на зиму в Москве"]
        self.assertEqual(
            self.lem.lemma_keys(batch, stopwords={"в", "москва"}),
            ["зимний кроссовок купить", "зима кроссовок на"],
        )
        self.assertEqual(
            self.lem.semantic_keys(batch, stopwords={"в", "на", "москва", "купить"}),
            ["зима кроссовок", "зима кроссовок"],
        )
        pairs = self.lem.lemmatize_and_keys(batch, stopwords={"в", "москва"})
        self.assertEqual(pairs[0][1], "зимний кроссовок купить")

    def test_cli_fallback_custom_stopwords_and_tsv(self) -> None:
        with RuLemma(workers=2, prefer_native=False) as cli_lem:
            self.assertEqual(cli_lem.backend, "cli")
            self.assertEqual(
                cli_lem.lemma_key("Купить кроссовки в Москве", stopwords={"в", "москва"}),
                "кроссовок купить",
            )
            self.assertEqual(
                cli_lem.lemma_key("Купить в Москве", stopwords=[]),
                "в купить москва",
            )
            self.assertEqual(
                cli_lem.semantic_key("зимние кроссовки", stopwords=set()),
                "зима кроссовок",
            )

            with tempfile.TemporaryDirectory() as td:
                in_p = Path(td) / "in.tsv"
                out_p = Path(td) / "out.tsv"
                in_p.write_text("query\tcnt\nзимние кроссовки в Москве\t10\n", encoding="utf-8")
                cli_lem.lemmatize_tsv(in_p, out_p, col=0, mode="all", header=True, stopwords="в,москва")
                lines = out_p.read_text(encoding="utf-8").splitlines()
                self.assertEqual(lines[0], "query\tcnt\tlemma_text\tlemma_key\tsemantic_key")
                self.assertTrue(lines[1].endswith("\tзимний кроссовок\tзима кроссовок"))

    def test_adj_to_noun_and_seo_name(self) -> None:
        noun, ok = self.lem.adj_to_noun("зимние")
        self.assertTrue(ok)
        self.assertEqual(noun, "зима")

        agreed, changed = self.lem.agree_adjective("синие", "Сумка")
        self.assertTrue(changed)
        self.assertEqual(agreed, "синяя")

        agreed_p, changed_p = self.lem.agree_adjective("оцинкованные", "Ведро")
        self.assertTrue(changed_p)
        self.assertEqual(agreed_p, "оцинкованное")

        seo, added, n_agreed = self.lem.build_seo_name("Сумка кожаная", "Сумка", ["кожаный", "синие", "женские"], 100)
        self.assertEqual(added, 2)
        self.assertGreaterEqual(n_agreed, 2)
        self.assertIn("синяя", seo)
        self.assertIn("женская", seo)

    def test_golden_lemmas(self) -> None:
        path = GOLDEN_DIR / "golden_lemmas.tsv"
        count = 0
        for line in path.read_text(encoding="utf-8").splitlines():
            s = line.strip()
            if not s or s.startswith("#"):
                continue
            word, want = s.split("\t")[:2]
            count += 1
            self.assertEqual(self.lem.word(word), want, f"golden_lemmas: {word!r}")
        self.assertGreaterEqual(count, 500)

    def test_golden_ecommerce(self) -> None:
        path = GOLDEN_DIR / "golden_ecommerce.tsv"
        count = 0
        for line in path.read_text(encoding="utf-8").splitlines():
            s = line.strip()
            if not s or s.startswith("#"):
                continue
            kind, arg1, arg2, want = s.split("\t")[:4]
            count += 1
            if kind == "lemma_key":
                self.assertEqual(self.lem.lemma_key(arg1), want, f"lemma_key({arg1!r})")
            elif kind == "semantic_key_eq":
                self.assertEqual(self.lem.semantic_key(arg1), want, f"semantic_key({arg1!r})")
                self.assertEqual(self.lem.semantic_key(arg2), want, f"semantic_key({arg2!r})")
            elif kind == "semantic_key_neq":
                self.assertNotEqual(self.lem.semantic_key(arg1), self.lem.semantic_key(arg2), f"neq({arg1!r}, {arg2!r})")
            elif kind == "agree_adjective":
                got, _ = self.lem.agree_adjective(arg1, arg2)
                self.assertEqual(got, want, f"agree_adjective({arg1!r}, {arg2!r})")
            elif kind == "build_seo_name":
                base, ptype, maxlen = arg1.split("|")
                kws = arg2.split("|")
                got, _, _ = self.lem.build_seo_name(base, ptype, kws, int(maxlen))
                self.assertEqual(got, want, f"build_seo_name({base!r}, {ptype!r})")
        self.assertGreaterEqual(count, 100)

    def test_v023_api_and_profiles(self) -> None:
        # Parity between Go Tokenize and Python regex on consecutive hyphens
        self.assertEqual(normalize_phrase("a--b foo---bar"), "a b foo bar")
        self.assertEqual(self.lem.normalize_phrase("a--b foo---bar"), "a b foo bar")

        # Stop-word profiles & negation safety
        self.assertNotIn("без", DEFAULT_STOP_WORDS)
        self.assertNotIn("без", GENERAL_STOP_WORDS)
        self.assertNotIn("магазин", GENERAL_STOP_WORDS)
        self.assertIn("магазин", ECOMMERCE_STOP_WORDS)
        self.assertEqual(
            self.lem.semantic_key("оквэд для цветочного магазина", stopwords=GENERAL_STOP_WORDS),
            "магазин оквэд цветок",
        )
        self.assertNotEqual(
            self.lem.semantic_key("шоколад без сахара"),
            self.lem.semantic_key("шоколад с сахаром"),
        )

        # lookup_word & is_known
        self.assertEqual(self.lem.lookup_word("духи"), ("духи", "override"))
        self.assertEqual(self.lem.lookup_word("кроссовки"), ("кроссовок", "dict"))
        self.assertEqual(self.lem.lookup_word("приоритетного"), ("приоритетный", "rule"))
        self.assertEqual(self.lem.lookup_word("abrakadabra123"), ("abrakadabra123", "oov"))
        self.assertTrue(self.lem.is_known("кроссовки"))
        self.assertFalse(self.lem.is_known("приоритетного"))

        # lemmatize_all parity (native vs CLI, default & custom stopwords)
        items = ["зимние ботинки найк", "шоколад без сахара", ""]
        all_native = self.lem.lemmatize_all(items)
        self.assertEqual(len(all_native), 3)
        self.assertEqual(all_native[0], ("зимний ботинок найк", "ботинок зимний найк", "ботинок зима найк"))
        self.assertEqual(all_native[1], ("шоколад без сахар", "без сахар шоколад", "без сахар шоколад"))
        self.assertEqual(all_native[2], ("", "", ""))
        all_gen = self.lem.lemmatize_all(["оквэд для цветочного магазина"], stopwords=GENERAL_STOP_WORDS)
        self.assertEqual(all_gen[0][2], "магазин оквэд цветок")
        with RuLemma(prefer_native=False) as cli_lem:
            self.assertEqual(cli_lem.lemmatize_all(items), all_native)
            self.assertEqual(
                cli_lem.lemmatize_all(["оквэд для цветочного магазина"], stopwords=GENERAL_STOP_WORDS),
                all_gen,
            )

        # dict_version, manifest, version_info, min_version, strict_version
        self.assertTrue(self.lem.dict_version)
        self.assertIsInstance(self.lem.manifest, dict)
        vi = self.lem.version_info()
        self.assertEqual(vi["package_version"], __version__)
        self.assertEqual(vi["library_version"], __version__)
        self.assertEqual(vi["dict_version"], self.lem.dict_version)
        with RuLemma(min_version=__version__, strict_version=True) as checked:
            self.assertEqual(checked.library_version, __version__)
        with self.assertRaises(RuntimeError):
            RuLemma(min_version="9.9.9")

    def test_v030a_technical_profile_and_bindings(self) -> None:
        # Homoglyph repair (pure-Python & native Go parity)
        for raw, want in [
            ("cм", "см"),
            ("рrо", "pro"),
            ("intеl", "intel"),
            ("аsus", "asus"),
            ("sоny", "sony"),
            ("ryzеn", "ryzen"),
        ]:
            self.assertEqual(normalize_homoglyphs(raw), want)
            self.assertEqual(self.lem.normalize_homoglyphs(raw), want)

        # Critical technical non-collisions
        for a, b in [
            ("бензопила 2,6 л.с.", "бензопила 6,2 л.с."),
            ("плитка 100×100 см", "плитка 100 см"),
            ("коробка 500×500 мм", "коробка 500×500×500 мм"),
            ("блок питания 3,3 В", "блок питания 3 В"),
            ("зарядка 12 В", "зарядка 3 в 1"),
            ("зимние ботинки б/у", "зимние ботинки"),
            ("игры 18+", "игры 18"),
            ("книга c++", "книга c"),
            ("телефон 8/256", "телефон 8/128"),
        ]:
            self.assertNotEqual(
                self.lem.semantic_key(a, profile="technical"),
                self.lem.semantic_key(b, profile="technical"),
                f"technical collision: {a!r} vs {b!r}",
            )

        # Normalized technical equivalences
        for a, b in [
            ("термос 0,5 л", "термос 0.5 л"),
            ("винт 5 мм", "винт 5мм"),
            ("ssd m.2", "ssd м.2"),
            ("плитка 100×100 см", "плитка 100 x 100 cм"),
            ("велосипед б/у", "велосипед б / у"),
        ]:
            self.assertEqual(
                self.lem.semantic_key(a, profile="technical"),
                self.lem.semantic_key(b, profile="technical"),
                f"technical equivalence failed: {a!r} vs {b!r}",
            )

        # Preposition bindings, purpose bindings, keep_words, split_hyphens, compact_codes
        self.assertNotEqual(
            self.lem.key("кофе без сахара с молоком", preserve_prep_bindings=True),
            self.lem.key("кофе с сахаром без молока", preserve_prep_bindings=True),
        )
        self.assertNotEqual(
            self.lem.key("пластиковые окна", bind_purpose_prep=True),
            self.lem.key("пластик для окон", bind_purpose_prep=True),
        )
        self.assertNotEqual(
            self.lem.key("зеркальный пластик", keep_words={"пластик"}),
            self.lem.key("пластиковое зеркало", keep_words={"пластик"}),
        )
        self.assertEqual(
            self.lem.key("онлайн-курсы python", split_hyphens=True),
            self.lem.key("онлайн курсы python", split_hyphens=True),
        )
        self.assertEqual(
            self.lem.key("кроссовки nike p-6000", compact_codes=True),
            self.lem.key("кроссовки nike p 6000", compact_codes=True),
        )
        self.assertEqual(
            self.lem.key("кофемашина delonghi ecam 220", compact_codes=True),
            self.lem.key("кофемашина delonghi ecam220", compact_codes=True),
        )

        # tokenize_technical
        toks = self.lem.tokenize_technical("зимние ботинки б/у 100×100 см 12 В")
        texts = [t["text"] for t in toks]
        self.assertIn("б/у", texts)
        self.assertIn("100x100", texts)
        self.assertIn("12", texts)
        self.assertIn("в", texts)
        self.assertTrue(any(t["text"] == "в" and t["is_tech"] for t in toks))

        # Native batch vs CLI fallback parity for v0.3 technical profile & flags
        samples = [
            "бензопила 2,6 л.с.",
            "зимние ботинки б/у",
            "кофе без сахара с молоком",
            "пластик для окон",
            "винт 5мм",
        ]
        nat = self.lem.keys_batch(samples, preserve_prep_bindings=True, bind_purpose_prep=True)
        with RuLemma(workers=2, prefer_native=False) as cli_lem:
            cli = cli_lem.keys_batch(samples, preserve_prep_bindings=True, bind_purpose_prep=True)
            self.assertEqual(cli, nat)

    @unittest.skipUnless(hasattr(os, "fork"), "os.fork() unavailable on this platform")
    def test_v030a_fork_safety_contract(self) -> None:
        env = dict(os.environ)
        env["PYTHONPATH"] = str(ROOT / "python")

        # Case 1: RuLemma() loaded in parent -> fork -> child call raises RuntimeError and child exits cleanly (no deadlock)
        script_after_load = (
            "import os, sys\n"
            "from rulemma import RuLemma\n"
            "lem = RuLemma(workers=2)\n"
            "assert lem.word('кроссовки') == 'кроссовок'\n"
            "pid = os.fork()\n"
            "if pid == 0:\n"
            "    try:\n"
            "        lem.word('кроссовки')\n"
            "        os._exit(2)\n"
            "    except RuntimeError as e:\n"
            "        assert 'fork' in str(e).lower()\n"
            "        lem.close()\n"
            "        os._exit(0)\n"
            "_, status = os.waitpid(pid, 0)\n"
            "lem.close()\n"
            "sys.exit(os.waitstatus_to_exitcode(status))\n"
        )
        proc1 = subprocess.run([sys.executable, "-c", script_after_load], env=env, timeout=10, capture_output=True, text=True)
        self.assertEqual(proc1.returncode, 0, f"fork-after-load failed: {proc1.stderr}")

        # Case 2: import rulemma in parent, load RuLemma ONLY in child -> works cleanly
        script_before_load = (
            "import os, sys\n"
            "from rulemma import RuLemma\n"
            "pid = os.fork()\n"
            "if pid == 0:\n"
            "    with RuLemma(workers=2) as lem:\n"
            "        assert lem.word('кроссовки') == 'кроссовок'\n"
            "    os._exit(0)\n"
            "_, status = os.waitpid(pid, 0)\n"
            "sys.exit(os.waitstatus_to_exitcode(status))\n"
        )
        proc2 = subprocess.run([sys.executable, "-c", script_before_load], env=env, timeout=10, capture_output=True, text=True)
        self.assertEqual(proc2.returncode, 0, f"fork-before-load failed: {proc2.stderr}")

        # Case 3: multiprocessing 'spawn' works cleanly even after parent loaded RuLemma
        script_spawn = (
            "import multiprocessing as mp\n"
            "from rulemma import RuLemma\n"
            "def worker(q):\n"
            "    with RuLemma(workers=2) as lem:\n"
            "        q.put(lem.word('кроссовки'))\n"
            "if __name__ == '__main__':\n"
            "    with RuLemma(workers=2) as parent:\n"
            "        assert parent.word('кроссовки') == 'кроссовок'\n"
            "        ctx = mp.get_context('spawn')\n"
            "        q = ctx.Queue()\n"
            "        p = ctx.Process(target=worker, args=(q,))\n"
            "        p.start()\n"
            "        val = q.get(timeout=8)\n"
            "        p.join(timeout=8)\n"
            "        assert p.exitcode == 0 and val == 'кроссовок', (p.exitcode, val)\n"
        )
        with tempfile.TemporaryDirectory() as td:
            sp = Path(td) / "spawn_test.py"
            sp.write_text(script_spawn, encoding="utf-8")
            proc3 = subprocess.run([sys.executable, str(sp)], env=env, timeout=15, capture_output=True, text=True)
        self.assertEqual(proc3.returncode, 0, f"spawn failed: {proc3.stderr}")

    def test_v030b_morphology_and_prep_governs(self) -> None:
        pil = self.lem.analyze("пил")
        self.assertTrue(pil["known"])
        self.assertTrue(pil.get("is_homonym"))
        self.assertTrue(pil.get("has_noun"))
        cands = {(c["lemma"], c["pos"]) for c in self.lem.word_candidates("пил")}
        self.assertIn(("пила", "NOUN"), cands)
        self.assertIn(("пить", "VERB"), cands)

        self.assertTrue(self.lem.prep_governs("с", "цинком"))
        self.assertTrue(self.lem.prep_governs("к", "применению"))
        self.assertTrue(self.lem.prep_governs("в", "москве"))
        self.assertFalse(self.lem.prep_governs("с", "1000"))
        self.assertFalse(self.lem.prep_governs("к", "для"))
        self.assertFalse(self.lem.prep_governs("в", "д"))

        sc = self.lem.analyze("ножницы")
        self.assertTrue(sc.get("pltm"))
        self.assertEqual(sc["pos"], "NOUN")

    def test_v030c_inflection_and_agreement(self) -> None:
        self.assertEqual(self.lem.inflect("машина", "accs", "sing"), ("машину", True))
        self.assertEqual(self.lem.inflect("ножницы", "datv", "sing"), ("ножницам", True))
        self.assertEqual(self.lem.inflect("пальто", "loct", "sing"), ("пальто", True))
        self.assertEqual(self.lem.inflect("LG", "gent"), ("LG", False))

        self.assertEqual(
            self.lem.inflect_phrase("стиральная машина LG F2V5", "accs"),
            ("стиральную машину LG F2V5", True),
        )
        self.assertEqual(
            self.lem.inflect_phrase("Краснодарский край", "loct"),
            ("Краснодарском крае", True),
        )
        self.assertEqual(
            self.lem.inflect_phrase("зимние кроссовки Nike Air", "gent"),
            ("зимних кроссовок Nike Air", True),
        )
        self.assertEqual(
            self.lem.inflect_phrase("чехол для телефона", "gent"),
            ("чехла для телефона", True),
        )

        forms = self.lem.all_forms("сумка")
        self.assertIn("сумок", forms)
        self.assertIn("сумкой", forms)

        self.assertEqual(self.lem.agree_number(1, "товар"), "1 товар")
        self.assertEqual(self.lem.agree_number(2, "товар"), "2 товара")
        self.assertEqual(self.lem.agree_number(5, "товар"), "5 товаров")
        self.assertEqual(self.lem.agree_number(11, "товар"), "11 товаров")
        self.assertEqual(self.lem.agree_number(21, "товар"), "21 товар")
        self.assertEqual(self.lem.agree_number(1.5, "товар"), "1.5 товара")
        self.assertEqual(pluralize_form(21, "товар", "товара", "товаров"), "товар")

        for p, nw, want in [
            ("в", "вторник", "во"),
            ("с", "скидкой", "со"),
            ("к", "всем", "ко"),
            ("о", "акциях", "об"),
            ("о", "яблоках", "о"),
            ("о", "всем", "обо"),
        ]:
            self.assertEqual(preposition(p, nw), want)
            self.assertEqual(self.lem.preposition(p, nw), want)

    def test_v031_inbox_fixes_and_inferred_morph(self) -> None:
        # Dictionary / adj_noun fixes
        self.assertEqual(self.lem.word("креслах"), "кресло")
        self.assertEqual(self.lem.word("картхолдеру"), "картхолдер")
        self.assertEqual(self.lem.word("ледобуре"), "ледобур")
        self.assertEqual(self.lem.word("метл"), "метл")
        self.assertEqual(self.lem.word("тайтсов"), "тайтсы")
        self.assertEqual(self.lem.adj_to_noun("жёлтый"), ("желтый", False))
        self.assertEqual(self.lem.adj_to_noun("фиолетовый"), ("фиолетовый", False))
        self.assertEqual(self.lem.semantic_key("жёлтый"), "желтый")

        # Function word "это" & inferred morphology on OOV forms
        eto = self.lem.analyze("это")
        self.assertEqual(eto["lemma"], "это")
        self.assertIn(eto["pos"], ("PRCL", "NPRO"))
        for prep, word in [
            ("с", "дипломом"),
            ("с", "высшим"),
            ("с", "выдачей"),
            ("с", "академических"),
            ("с", "господдержкой"),
            ("к", "фритюрнице"),
        ]:
            self.assertTrue(self.lem.prep_governs(prep, word), f"prep_governs({prep!r}, {word!r})")
        self.assertFalse(self.lem.prep_governs("к", "дипломом"))
        dip = self.lem.analyze("дипломом")
        self.assertTrue(dip["known"] and dip.get("inferred"))

        # compact_codes unit guard & keep_words priority over custom stopwords
        self.assertEqual(
            self.lem.key("робот-пылесос roborock qrevo 5 л", compact_codes=True),
            self.lem.key("робот-пылесос roborock qrevo на 5 л", compact_codes=True),
        )
        self.assertEqual(
            self.lem.key("класс а", profile="technical", stopwords={"а", "в"}, keep_words=("а",)),
            "а класс",
        )

        # One-pass lemmatize_all with v0.3 technical profile & key options (native vs CLI parity)
        samples = [
            "робот-пылесос roborock qrevo 5 л",
            "зимние ботинки б/у",
            "кофе без сахара с молоком",
        ]
        res_nat = self.lem.lemmatize_all(
            samples, profile="technical", compact_codes=True, preserve_prep_bindings=True
        )
        self.assertEqual(res_nat[0][1], "5 qrevo roborock л робот-пылесос")
        self.assertEqual(res_nat[1], ("зимний ботинок б/у", "б/у ботинок зимний", "б/у ботинок зима"))
        self.assertEqual(res_nat[2][2], "без_сахар кофе молоко")
        with RuLemma(workers=2, prefer_native=False) as cli_lem:
            res_cli = cli_lem.lemmatize_all(
                samples, profile="technical", compact_codes=True, preserve_prep_bindings=True
            )
            self.assertEqual(res_cli, res_nat)

    def test_v041_inflect_agree_technical_homoglyphs_and_dict(self) -> None:
        # 1. Dual-POS substantivizable adjectives (-ый/-ий/-ой) + feminine/neuter PF_SUBX modifiers
        for phrase, case, want in [
            ("рабочий день", "gent", "рабочего дня"),
            ("рабочий день", "accs", "рабочий день"),
            ("рабочая неделя", "gent", "рабочей недели"),
            ("угловая полка", "gent", "угловой полки"),
            ("пожарная сигнализация", "gent", "пожарной сигнализации"),
            ("назальный раствор", "gent", "назального раствора"),
            ("щелевая насадка", "gent", "щелевой насадки"),
            ("рулевая рейка", "gent", "рулевой рейки"),
            ("старший специалист", "gent", "старшего специалиста"),
            ("ванная комната", "gent", "ванной комнаты"),
            ("столовая ложка", "gent", "столовой ложки"),
            ("мороженое мясо", "gent", "мороженого мяса"),
            ("набережная реки", "loct", "набережной реки"),
            ("уборка ванных", "ablt", "уборкой ванных"),
        ]:
            self.assertEqual(self.lem.inflect_phrase(phrase, case), (want, True), f"inflect_phrase({phrase!r}, {case!r})")

        # 2. Suppletive counting forms & multi-word ADJF+NOUN agreement
        for n, phrase, want in [
            (1, "год", "1 год"),
            (3, "год", "3 года"),
            (18, "год", "18 лет"),
            (40, "год", "40 лет"),
            (1.5, "год", "1.5 года"),
            (5, "человек", "5 человек"),
            (215, "человек", "215 человек"),
            (3, "молодой человек", "3 молодых человека"),
            (5, "молодой человек", "5 молодых людей"),
            (3, "рабочий день", "3 рабочих дня"),
            (5, "рабочий день", "5 рабочих дней"),
            (14, "календарный день", "14 календарных дней"),
            (90, "календарный день", "90 календарных дней"),
            (3, "федеральный закон", "3 федеральных закона"),
            (11, "федеральный закон", "11 федеральных законов"),
            (1, "трудовой функция", "1 трудовая функция"),
            (3, "трудовой функция", "3 трудовые функции"),
            (8, "трудовой функция", "8 трудовых функций"),
            (18, "академический час", "18 академических часов"),
            (4, "типовой программа", "4 типовые программы"),
            (28, "учебный час", "28 учебных часов"),
            (14, "кредитный организация", "14 кредитных организаций"),
            (6, "государственный реестр", "6 государственных реестров"),
            (12, "календарный месяц", "12 календарных месяцев"),
            (32, "страховой тариф", "32 страховых тарифа"),
            (30, "пенсионный коэффициент", "30 пенсионных коэффициентов"),
            (6, "черный билет", "6 черных билетов"),
            (2, "повторный исследование", "2 повторных исследования"),
            (5, "классический этап", "5 классических этапов"),
            (8, "сидячий место", "8 сидячих мест"),
            (2, "актуальный фотография", "2 актуальные фотографии"),
            (5, "учебный год", "5 учебных лет"),
            (3, "рабочий", "3 рабочих"),
            (3, "ванная комната", "3 ванные комнаты"),
            (5, "столовая ложка", "5 столовых ложек"),
        ]:
            self.assertEqual(self.lem.agree_number(n, phrase), want, f"agree_number({n!r}, {phrase!r})")

        # 3. Technical lemmatize_all preserves decimal numbers in lemmatized column (native vs CLI parity)
        tech_samples = ["ст 185.1 тк рф", "ст 72.1 тк рф", "бензопила 2,6 л.с."]
        nat_res = self.lem.lemmatize_all(tech_samples, profile="technical")
        self.assertEqual(nat_res[0], ("ст 185.1 тк рф", "185.1 рф ст тк", "185.1 рф ст тк"))
        self.assertEqual(nat_res[1], ("ст 72.1 тк рф", "72.1 рф ст тк", "72.1 рф ст тк"))
        self.assertEqual(nat_res[2][0], "бензопила 2.6 л.с.")
        with RuLemma(workers=2, prefer_native=False) as cli_lem:
            self.assertEqual(cli_lem.lemmatize_all(tech_samples, profile="technical"), nat_res)

        # 4. Homoglyphs preserve Roman numeral + Cyrillic subindex (GOST/SanPiN) in native and pure-Python
        for raw, want in [
            ("Iа", "Iа"),
            ("IIа", "IIа"),
            ("IIа, IIб, Iа, Iб", "IIа, IIб, Iа, Iб"),
            ("IIIа, IVа, Vа", "IIIа, IVа, Vа"),
            ("Intеl 5cм", "Intel 5см"),
        ]:
            self.assertEqual(self.lem.normalize_homoglyphs(raw), want)
            self.assertEqual(normalize_homoglyphs(raw), want)

        # 5. Dictionary fixes: OOV fake feminine Name & hyphenated Russian cities
        self.assertEqual(self.lem.word("ретиноиды"), "ретиноид")
        self.assertEqual(self.lem.word("ретиноидами"), "ретиноид")
        self.assertEqual(self.lem.word("антациды"), "антацид")
        self.assertEqual(self.lem.word("варисторы"), "варистор")
        self.assertEqual(self.lem.word("мультистайлеры"), "мультистайлер")
        self.assertEqual(self.lem.word("нарьян-мар"), "нарьян-мар")
        self.assertEqual(self.lem.word("нарьян-маре"), "нарьян-мар")
        self.assertEqual(self.lem.word("николаевске-на-амуре"), "николаевск-на-амуре")
        self.assertEqual(self.lem.word("камне-на-оби"), "камень-на-оби")
        self.assertEqual(self.lem.word("усть-катаве"), "усть-катав")

    def test_v042_audit_fixes_and_contrastive_pairs(self) -> None:
        # 1. Hyphenated adverbs & linking -о/-е prefixoids + fallbackSuffix guards
        for w, want in [
            ("во-первых", "во-первых"),
            ("во-вторых", "во-вторых"),
            ("в-третьих", "в-третьих"),
            ("по-моему", "по-моему"),
            ("по-другому", "по-другому"),
            ("по-разному", "по-разному"),
            ("по-любому", "по-любому"),
            ("по-русски", "по-русски"),
            ("южно-курильск", "южно-курильск"),
            ("южно-корейский", "южно-корейский"),
            ("южно-корейского", "южно-корейский"),
            ("ново-александровск", "ново-александровск"),
            ("ново-огарево", "ново-огарево"),
            ("красно-белые", "красно-белый"),
            ("кисло-сладкие", "кисло-сладкий"),
            ("деньги", "деньги"),
            ("денег", "деньги"),
            ("счастья", "счастье"),
            ("варенья", "варенье"),
            ("веселья", "веселье"),
            ("воскресеньем", "воскресенье"),
            ("бюстье", "бюстье"),
            ("нашли", "найти"),
            ("пришли", "прийти"),
            ("зашли", "зайти"),
            ("пошли", "пойти"),
            ("якобы", "якобы"),
            ("крайне", "крайне"),
            ("вправе", "вправе"),
            ("полутора", "полтора"),
            ("погибла", "погибнуть"),
            ("берите", "брать"),
            ("делайте", "делать"),
            ("кладем", "класть"),
            ("делим", "делимый"),
            ("крутим", "крутить"),
            ("наполним", "наполнить"),
            ("автобаферы", "автобафер"),
            ("аквашузы", "аквашуз"),
            ("гейнеры", "гейнер"),
            ("гидролаты", "гидролат"),
            ("гриндерсы", "гриндерс"),
            ("агродом", "агродом"),
            ("авторханов", "авторханов"),
            ("усть-луга", "усть-луга"),
            ("сан-паулу", "сан-паулу"),
            ("усолье-сибирское", "усолье-сибирское"),
            ("нови-сад", "нови-сад"),
            ("франкфурт-на-майне", "франкфурт-на-майне"),
            ("дар-эс-салам", "дар-эс-салам"),
        ]:
            self.assertEqual(self.lem.word(w), want, f"v042 word({w!r})")

        # 2. CLDR 49 SI/IT units, counting genitive plural & hyphenated units
        for n, unit, want in [
            (2, "мегабайт", "2 мегабайта"),
            (5, "мегабайт", "5 мегабайт"),
            (5, "терабайт", "5 терабайт"),
            (2, "петабайт", "2 петабайта"),
            (5, "петабайт", "5 петабайт"),
            (2, "миллисекунда", "2 миллисекунды"),
            (5, "миллисекунда", "5 миллисекунд"),
            (5, "гигагерц", "5 гигагерц"),
            (5, "килопаскаль", "5 килопаскалей"),
            (5, "радиан", "5 радиан"),
            (5, "карат", "5 карат"),
            (5, "люмен", "5 люмен"),
            (5, "сименс", "5 сименс"),
            (5, "миллиграмм", "5 миллиграмм"),
            (2, "пикометр", "2 пикометра"),
            (5, "пикометр", "5 пикометров"),
            (1, "тесла", "1 тесла"),
            (2, "тесла", "2 теслы"),
            (5, "тесла", "5 тесл"),
            (1, "фарад", "1 фарад"),
            (2, "фарад", "2 фарада"),
            (5, "фарад", "5 фарад"),
            (5, "грей", "5 греев"),
            (2, "киловатт-час", "2 киловатт-часа"),
            (5, "киловатт-час", "5 киловатт-часов"),
            (2, "ньютон-метр", "2 ньютон-метра"),
            (5, "ньютон-метр", "5 ньютон-метров"),
            (5, "фунт-сила", "5 фунт-сил"),
            (2, "килограмм-сила", "2 килограмм-силы"),
        ]:
            self.assertEqual(self.lem.agree_number(n, unit), want, f"agree_number({n}, {unit!r})")

        # 3. UniMorph agreed inflection fixes
        for word, case, want in [
            ("горком", "gent", "горкома"),
            ("отчим", "datv", "отчиму"),
            ("каление", "gent", "каления"),
            ("деньги", "gent", "денег"),
            ("азы", "gent", "азов"),
            ("мнемоника", "datv", "мнемонике"),
            ("парафраза", "gent", "парафразы"),
        ]:
            self.assertEqual(self.lem.inflect(word, case), (want, True), f"inflect({word!r}, {case!r})")

        # 4. 50 contrastive pairs golden check
        pairs_path = GOLDEN_DIR / "golden_contrastive_pairs.tsv"
        equiv, diff = [], []
        for line in pairs_path.read_text(encoding="utf-8").splitlines():
            s = line.strip()
            if not s or s.startswith("#"):
                continue
            label, _cat, a, b = s.split("\t")[:4]
            (equiv if label == "equiv" else diff).append((a, b))
        self.assertEqual(len(equiv), 25)
        self.assertEqual(len(diff), 25)

        fp_sem = sum(1 for a, b in diff if self.lem.semantic_key(a) == self.lem.semantic_key(b))
        fp_bind = sum(
            1
            for a, b in diff
            if self.lem.key(a, semantic=True, profile="technical", split_hyphens=True, compact_codes=True, preserve_prep_bindings=True)
            == self.lem.key(b, semantic=True, profile="technical", split_hyphens=True, compact_codes=True, preserve_prep_bindings=True)
        )
        fp_strict = sum(
            1
            for a, b in diff
            if self.lem.key(a, semantic=True, profile="technical", split_hyphens=True, compact_codes=True, preserve_prep_bindings=True, bind_purpose_prep=True)
            == self.lem.key(b, semantic=True, profile="technical", split_hyphens=True, compact_codes=True, preserve_prep_bindings=True, bind_purpose_prep=True)
        )
        tp_tech = sum(
            1
            for a, b in equiv
            if self.lem.key(a, semantic=True, profile="technical", split_hyphens=True, compact_codes=True)
            == self.lem.key(b, semantic=True, profile="technical", split_hyphens=True, compact_codes=True)
        )
        self.assertGreaterEqual(tp_tech, 20)
        self.assertLess(fp_bind, fp_sem)
        self.assertLess(fp_strict, fp_bind)
        self.assertLessEqual(fp_strict, 8)

    def test_v043_modern_russian_and_golden(self) -> None:
        # 1. Open golden set: Modern Russian (2018-2026) + contrastive homonym guards
        modern_path = GOLDEN_DIR / "golden_modern_ru.tsv"
        rows = []
        for line in modern_path.read_text(encoding="utf-8").splitlines():
            s = line.strip()
            if not s or s.startswith("#"):
                continue
            parts = s.split("\t")
            if len(parts) >= 2:
                rows.append((parts[0], parts[1]))
        self.assertGreaterEqual(len(rows), 350)
        for word, want in rows:
            self.assertEqual(self.lem.word(word), want, f"golden_modern_ru word({word!r})")

        # 2. Morphology & PrepGoverns on modern Russian forms
        self.assertEqual(self.lem.analyze("вайбовая")["pos"], "ADJF")
        self.assertEqual(self.lem.analyze("вайбовая")["gender"], "femn")
        self.assertEqual(self.lem.analyze("видосов")["pos"], "NOUN")
        self.assertEqual(self.lem.analyze("видосов")["number"], "plur")
        self.assertEqual(self.lem.analyze("рофлит")["pos"], "VERB")
        self.assertEqual(self.lem.analyze("вуаля")["pos"], "INTJ")
        self.assertTrue(self.lem.prep_governs("в", "подкасте"))
        self.assertTrue(self.lem.prep_governs("с", "кринжом"))
        self.assertTrue(self.lem.prep_governs("без", "вайба"))

        # 3. Inflection, phrase inflection, number & adjective agreement on modern Russian
        for word, case, want in [
            ("кринж", "ablt", "кринжом"),
            ("физлицо", "ablt", "физлицом"),
            ("нейросеть", "gent", "нейросети"),
            ("маркетплейс", "loct", "маркетплейсе"),
            ("скуф", "gent", "скуфа"),
        ]:
            self.assertEqual(self.lem.inflect(word, case), (want, True), f"inflect({word!r}, {case!r})")

        for phrase, case, want in [
            ("вайбовый подкаст", "loct", "вайбовом подкасте"),
            ("кринжовый видос", "ablt", "кринжовым видосом"),
            ("генеративная нейросеть", "gent", "генеративной нейросети"),
            ("крупный маркетплейс", "loct", "крупном маркетплейсе"),
        ]:
            self.assertEqual(self.lem.inflect_phrase(phrase, case), (want, True), f"inflect_phrase({phrase!r}, {case!r})")

        for n, phrase, want in [
            (2, "видос", "2 видоса"),
            (5, "видос", "5 видосов"),
            (3, "вайбовый стрим", "3 вайбовых стрима"),
            (5, "вайбовый стрим", "5 вайбовых стримов"),
            (2, "кринжовая история", "2 кринжовые истории"),
            (5, "нейросеть", "5 нейросетей"),
            (5, "промпт", "5 промптов"),
        ]:
            self.assertEqual(self.lem.agree_number(n, phrase), want, f"agree_number({n}, {phrase!r})")

        self.assertEqual(self.lem.agree_adjective("цельнозерновой", "мука"), ("цельнозерновая", True))
        self.assertEqual(self.lem.agree_adjective("вайбовый", "сумка"), ("вайбовая", True))

    def test_v044_systemic_fixes_and_with_overrides(self) -> None:
        # 1. Systemic suppletive-tail & adj-vs-surname fixes + general-language overrides
        for word, want in [
            ("таблет", "таблет"),
            ("аутлет", "аутлет"),
            ("жиллет", "жиллет"),
            ("шевролет", "шевролет"),
            ("фиолет", "фиолет"),
            ("микролет", "микролет"),
            ("флет", "флет"),
            ("нашелучше", "нашелучше"),
            ("бессел", "бессел"),
            ("панела", "панела"),
            ("духовой", "духовой"),
            ("пылевым", "пылевой"),
            ("световым", "световой"),
            ("черновым", "черновой"),
            ("гиалуроновой", "гиалуроновый"),
            ("галогеновым", "галогеновый"),
            ("неодимовым", "неодимовый"),
            ("флизелиновой", "флизелиновый"),
            ("каменевой", "каменев"),
            ("вороновой", "воронов"),
            ("пеллет", "пеллета"),
            ("пеллеты", "пеллета"),
            ("островом", "остров"),
            ("мышью", "мышь"),
            ("проводами", "провод"),
            ("акустику", "акустика"),
            ("витой", "витой"),
            ("вело", "вело"),
            ("нем", "он"),
            ("отчего", "отчего"),
            ("пайки", "пайка"),
            ("сопле", "сопло"),
            ("приму", "принять"),
            ("телеком", "телеком"),
            ("мультикам", "мультикам"),
            ("дорогой", "дорогой"),
            ("данные", "данные"),
            ("сели", "сесть"),
            ("пробой", "пробой"),
        ]:
            self.assertEqual(self.lem.word(word), want, f"v044 word({word!r})")

        # 2. General-language technical abbreviations in morph.tsv.gz
        for abbr in ("пвх", "мдф", "дсп", "осб", "ибп", "юсб", "вэд", "абс", "пду", "экг", "боке", "екб"):
            info = self.lem.analyze(abbr)
            self.assertTrue(info["known"], f"analyze({abbr!r}) should be known")
            self.assertEqual(info["pos"], "NOUN", f"analyze({abbr!r}) pos")
            self.assertTrue(info["fixd"], f"analyze({abbr!r}) fixd")

        # 3. Technical slash + attached units ("8/256гб" == "8/256 гб", "4шт", "1м2", "40а")
        self.assertEqual(
            [t["text"] for t in self.lem.tokenize_technical("смартфон 8/256гб 4шт 1м2 40а")],
            ["смартфон", "8/256", "гб", "4", "шт", "1", "м2", "40", "а"],
        )
        self.assertEqual(
            self.lem.key("смартфон 8/256гб", profile="technical"),
            self.lem.key("смартфон 8/256 гб", profile="technical"),
        )

        # 4. Zero-copy with_overrides / with_overrides_map, multi-file, TSV layer preservation & strict validation
        with tempfile.TemporaryDirectory() as tmp:
            ov1 = Path(tmp) / "ov1.tsv"
            ov2 = Path(tmp) / " ov2 space.tsv "
            ov_lat_yo = Path(tmp) / "ov_lat_yo.tsv"
            ov1.write_text("блуди\tблуди\nтестбренд\tслой1\nмышь\tслой1\n", encoding="utf-8")
            ov2.write_text("тестбренд\tслой2\nдолби\tдолби\n", encoding="utf-8")
            ov_lat_yo.write_text("abc\txyz\nелки\tновая\n", encoding="utf-8")

            # Both unpacked (*paths) and sequence ([p1, p2]) forms must work
            for child in (self.lem.with_overrides(ov1, ov2), self.lem.with_overrides([ov1, ov2])):
                with child:
                    self.assertEqual(child.lookup_word("блуди"), ("блуди", "override"))
                    self.assertEqual(child.word("тестбренд"), "слой2")
                    self.assertEqual(child.word("долби"), "долби")

            # Mixed file -> map -> file chain must preserve exact order in BOTH native API and lemmatize_tsv()
            with self.lem.with_overrides(ov1) as l1:
                with l1.with_overrides_map({"мышь": "изкарты", "тестбренд": "изкарты", "микробренд": "микробренд"}) as l2:
                    with l2.with_overrides(ov2) as l3:
                        self.assertEqual(l3.word("мышь"), "изкарты")
                        self.assertEqual(l3.word("тестбренд"), "слой2")
                        self.assertEqual(l3.word("микробренд"), "микробренд")
                        self.assertEqual(l3.word("блуди"), "блуди")
                        self.assertEqual(l3.word("долби"), "долби")

                        in_tsv = Path(tmp) / "in.tsv"
                        out_tsv = Path(tmp) / "out.tsv"
                        in_tsv.write_text("query\nмышь тестбренд микробренд блуди долби\n", encoding="utf-8")
                        l3.lemmatize_tsv(in_tsv, out_tsv, col=0, mode="text", header=True)
                        rows = out_tsv.read_text(encoding="utf-8").splitlines()
                        self.assertEqual(rows[1].split("\t")[1], "изкарты слой2 микробренд блуди долби")

            # Parent handle remains completely unaffected after closing child handles
            self.assertNotEqual(self.lem.word("блуди"), "блуди")

            # Identical Latin & ё/е precedence between RuLemma(overrides=...) and base.with_overrides(...)
            with RuLemma(overrides=ov_lat_yo) as loaded, self.lem.with_overrides(ov_lat_yo) as layered:
                for tok, want in [("abc", ("xyz", "override")), ("ёлки", ("новая", "override")), ("елки", ("новая", "override"))]:
                    self.assertEqual(loaded.lookup_word(tok), want)
                    self.assertEqual(layered.lookup_word(tok), want)

            with RuLemma(overrides=[ov1, ov2]) as multi:
                self.assertEqual(multi.word("блуди"), "блуди")
                self.assertEqual(multi.word("тестбренд"), "слой2")
                self.assertEqual(multi.word("долби"), "долби")

            # Closed native instance must raise RuntimeError on with_overrides / with_overrides_map
            closed_inst = RuLemma()
            closed_inst.close()
            with self.assertRaises(RuntimeError):
                closed_inst.with_overrides([])
            with self.assertRaises(RuntimeError):
                closed_inst.with_overrides_map({"а": "б"})

            # Strict validation: conflicting normalized keys, non-str values, NUL bytes, bad C-ABI JSON/UTF-8
            with self.assertRaises(RuntimeError):
                self.lem.with_overrides_map({"ТЕСТ": "один", "тест": "два"})
            with self.assertRaises(TypeError):
                self.lem.with_overrides_map({"а": None})  # type: ignore[dict-item]
            with self.assertRaises(ValueError):
                self.lem.with_overrides_map({"а": "один\x00два"})

            # Direct C-ABI rejection of null value, duplicate null+str, lone surrogate, invalid UTF-8, whitespace/empty, array, trailing tokens
            native_lib = self.lem._native._lib
            for bad_payload in (
                b'{"a": null}',
                b'{"x":null,"x":"ok"}',
                b'{"x":"\\ud800"}',
                b'{"x":"\\udc00"}',
                b'{"a": "\xff"}',
                b' ',
                b'',
                b'null',
                b'["a"]',
                b'{"a": "b"}{}',
            ):
                h = int(native_lib.rulemma_with_overrides_json(self.lem._handle, bad_payload))
                self.assertEqual(h, 0, f"C-ABI must reject bad JSON payload {bad_payload!r}")

            # Leading JSON whitespace before '[' in rulemma_with_overrides must be recognized as JSON array
            h_ws = int(native_lib.rulemma_with_overrides(self.lem._handle, b' []'))
            self.assertNotEqual(h_ws, 0, "C-ABI must accept JSON array with leading whitespace")
            native_lib.rulemma_free(h_ws)

    def test_v050_stability_fingerprint_and_consumer_fixes(self) -> None:
        from concurrent.futures import ThreadPoolExecutor
        from rulemma.client import _parse_dict_version, _parse_semver, _semver_lt

        # 1. Portable C-string freeing (no libc CDLL(None).free) & thread-safe error exports
        self.assertFalse(hasattr(self.lem._native, "_libc_free"))
        self.assertTrue(self.lem._native._has_load_ex2)
        self.assertTrue(self.lem._native._has_v05_meta)

        # 2. Strict SemVer 2.0 (with pre-release) & constructor contract validation
        self.assertTrue(_semver_lt("0.5.0-rc.1", "0.5.0"))
        self.assertTrue(_semver_lt("0.5.0-alpha.1", "0.5.0-beta.1"))
        self.assertFalse(_semver_lt("0.5.0", "0.5.0-rc.1"))
        self.assertFalse(_semver_lt("0.5.0+build.1", "0.5.0+build.2"))

        with RuLemma(
            min_version="0.5.0-rc.1",
            strict_version=True,
            min_dict_version="2026.12.1",
            require_native=True,
            expected_abi=1,
            require_manifest=True,
        ) as strict_lem:
            vi = strict_lem.version_info()
            self.assertEqual(vi["package_version"], "0.8.5")
            self.assertEqual(vi["library_version"], "0.8.5")
            self.assertEqual(vi["abi_version"], 1)
            self.assertEqual(len(vi["dict_sha256"]), 64)
            self.assertEqual(len(vi["overrides_sha256"]), 64)
            self.assertEqual(len(vi["lib_sha256"]), 64)
            self.assertEqual(vi["overrides_paths"], [])
            self.assertTrue(vi["lib_path"])

        with self.assertRaises(RuntimeError):
            RuLemma(min_dict_version="2099.1.1")
        with self.assertRaises(RuntimeError):
            RuLemma(expected_abi=99)
        with self.assertRaises(RuntimeError):
            RuLemma(prefer_native=False, require_native=True)

        # 3. Deterministic fingerprint across layers and options
        fp_def = self.lem.fingerprint()
        fp_tech1 = self.lem.fingerprint(profile="technical")
        fp_tech2 = self.lem.fingerprint(profile="technical", normalize_homoglyphs=True, split_number_unit=True)
        self.assertEqual(len(fp_def), 64)
        self.assertEqual(fp_tech1, fp_tech2)
        self.assertNotEqual(fp_def, fp_tech1)

        with tempfile.TemporaryDirectory() as tmp:
            ov_path = Path(tmp) / "extra.tsv"
            ov_path.write_text("брендик\tбрендик\n", encoding="utf-8")
            with self.lem.with_overrides(ov_path) as c1, self.lem.with_overrides_map({"брендик": "брендик"}) as c2:
                vi1 = c1.version_info()
                vi2 = c2.version_info()
                self.assertEqual(vi1["overrides_paths"], [str(ov_path)])
                self.assertEqual(vi1["overrides_sha256"], vi2["overrides_sha256"])
                self.assertNotEqual(vi1["overrides_sha256"], self.lem.version_info()["overrides_sha256"])
                self.assertEqual(c1.fingerprint(profile="technical"), c2.fingerprint(profile="technical"))
                self.assertNotEqual(c1.fingerprint(profile="technical"), fp_tech1)

        # 4. Consumer-reported dictionary, technical & inflection fixes
        self.assertEqual(self.lem.word("пеллетах"), "пеллета")
        self.assertEqual(self.lem.word("половой"), "половой")
        self.assertEqual(self.lem.word("семенной"), "семенной")
        self.assertEqual(self.lem.word("перечней"), "перечень")
        self.assertEqual(self.lem.word("излив"), "излив")
        self.assertEqual(self.lem.word("перекрашиваем"), "перекрашивать")
        self.assertEqual(self.lem.word("хорека"), "хорека")
        self.assertEqual(self.lem.word("сеам"), "сеам")
        self.assertEqual(self.lem.adj_to_noun("материнский"), ("материнский", False))
        self.assertEqual(self.lem.agree_adjective("мужской", "Парка"), ("мужская", True))
        self.assertEqual(self.lem.inflect_phrase("роботы-пылесосы Roborock", "nomn", "sing"), ("робот-пылесос Roborock", True))
        self.assertEqual(self.lem.inflect_phrase("сплит-системы Haier", "nomn", "sing"), ("сплит-система Haier", True))
        self.assertEqual(self.lem.inflect_phrase("кофемашины DeLonghi", "nomn", "sing"), ("кофемашина DeLonghi", True))

        # Technical dashes, lowercase specifiers, custom year stopwords
        self.assertEqual(
            self.lem.key("робот\u2013пылесос p\u20146000", semantic=True, profile="technical", compact_codes=True),
            self.lem.key("робот-пылесос p-6000", semantic=True, profile="technical", compact_codes=True),
        )
        self.assertEqual(self.lem.key("витамин с", semantic=True, profile="technical"), "витамин с")
        self.assertEqual(self.lem.key("витамин C", semantic=True, profile="technical"), "витамин с")
        self.assertEqual(self.lem.key("витамин с 1000", semantic=True, profile="technical"), "1000 витамин с")
        self.assertEqual(self.lem.key("витамины с цинком", semantic=True, profile="technical"), "витамин цинк")
        self.assertEqual(
            self.lem.key("рейтинг кресел для дома 2026", semantic=True, profile="technical", stopwords={"2026", "рейтинг", "для"}),
            "дом кресло",
        )

        # 5. Batch homoglyphs & dictionary inspection APIs
        homos = self.lem.normalize_homoglyphs_batch(["рrо 10 cм", "intеl соrе"] * 300)
        self.assertEqual(len(homos), 600)
        self.assertEqual(homos[0], "pro 10 см")
        self.assertEqual(homos[1], "intel core")

        adjs = self.lem.noun_to_adjs("зимы")
        self.assertIn("зимний", adjs)
        pairs = self.lem.adj_noun_pairs()
        self.assertEqual(pairs.get("зимний"), "зима")
        self.assertNotIn("материнский", pairs)
        self.assertEqual(self.lem.is_known_batch(["зимние", "пвх", "абракадабра12345"]), [True, True, False])

        # 6. ThreadPoolExecutor concurrent safety
        def _worker(i: int) -> str:
            return self.lem.key(f"витамин с {i} робот\u2013пылесос", semantic=True, profile="technical")

        with ThreadPoolExecutor(max_workers=8) as pool:
            res = list(pool.map(_worker, range(200)))
        self.assertEqual(len(res), 200)
        self.assertEqual(res[100], "100 витамин робот-пылесос с")

        # 7. Release-audit regression checks (P1-1, P1-3, P1-4, P1-5, P2-3)
        # P1-1: collision-free Fingerprint + whitespace Profile parity
        self.assertNotEqual(
            self.lem.fingerprint(stopwords=["чай", "сок"]),
            self.lem.fingerprint(stopwords=["сок,чай"]),
        )
        self.assertNotEqual(
            self.lem.fingerprint(stopwords=None),
            self.lem.fingerprint(stopwords=["<default>"]),
        )
        self.assertNotEqual(
            self.lem.fingerprint(stopwords=None),
            self.lem.fingerprint(stopwords=[]),
        )
        self.assertEqual(
            self.lem.fingerprint(profile=" technical "),
            self.lem.fingerprint(profile="technical"),
        )
        self.assertEqual(
            self.lem.key("витамин с 1000", semantic=True, profile=" technical "),
            self.lem.key("витамин с 1000", semantic=True, profile="technical"),
        )

        # P1-3: 1-to-1 batch parity with single-item calls (empty strings and embedded newlines)
        self.assertEqual(self.lem.is_known_batch([]), [])
        self.assertEqual(self.lem.is_known_batch([""]), [False])
        self.assertEqual(self.lem.is_known_batch(["", "кофемашина", "я\nты"]), [False, True, False])
        self.assertEqual(self.lem.normalize_homoglyphs_batch([]), [])
        self.assertEqual(self.lem.normalize_homoglyphs_batch([""]), [""])
        self.assertEqual(
            self.lem.normalize_homoglyphs_batch(["я\nты", "Кабель 5cм", ""]),
            ["я\nты", "Кабель 5см", ""],
        )

        # P1-4: CLI fallback parity for version validation and arbitrary-option fingerprint()
        with RuLemma(prefer_native=False, min_version="0.5.0", strict_version=True, min_dict_version="2026.12.1") as cli_lem:
            self.assertEqual(cli_lem.backend, "cli")
            self.assertEqual(cli_lem.library_version, "0.8.5")
            self.assertEqual(cli_lem.version_info()["dict_sha256"], self.lem.version_info()["dict_sha256"])
            self.assertEqual(cli_lem.version_info()["overrides_sha256"], self.lem.version_info()["overrides_sha256"])
            self.assertEqual(cli_lem.fingerprint(), self.lem.fingerprint())
            self.assertEqual(
                cli_lem.fingerprint(
                    semantic=True,
                    profile="technical",
                    stopwords=["чай", "сок"],
                    keep_words=["пластик"],
                    preserve_prep_bindings=True,
                ),
                self.lem.fingerprint(
                    semantic=True,
                    profile="technical",
                    stopwords=["чай", "сок"],
                    keep_words=["пластик"],
                    preserve_prep_bindings=True,
                ),
            )
        with self.assertRaises(RuntimeError):
            RuLemma(prefer_native=False, min_version="9.9.9")
        # Pass 2/3 regression (P1-4): CLI backend must surface load errors immediately,
        # even when the missing filename itself contains 'flag provided but not defined'
        for bad_ov in (
            "/nonexistent/rulemma_missing_overrides.tsv",
            "/nonexistent/flag provided but not defined.tsv",
        ):
            with self.assertRaises(RuntimeError) as ctx_err:
                RuLemma(
                    prefer_native=False,
                    overrides=bad_ov,
                    strict_version=True,
                    require_manifest=True,
                )
            self.assertIn(bad_ov, str(ctx_err.exception))

        # P1-5: compound noun inflection preserves ordinary nouns while protecting SI units
        self.assertEqual(self.lem.inflect("человек-паук", "gent", "sing"), ("человека-паука", True))
        self.assertEqual(self.lem.agree_number(2, "киловатт-час"), "2 киловатт-часа")
        self.assertEqual(self.lem.agree_number(5, "ньютон-метр"), "5 ньютон-метров")

        # P2-3: ASCII-only digits in SemVer & dict_version parsers
        with self.assertRaises(ValueError):
            _parse_semver("1\u0662.0.0")
        with self.assertRaises(ValueError):
            _parse_dict_version("2026.\u0661\u0662.1")

    def test_v061_inflect_and_prep_disambig(self) -> None:
        # Productive OOV inflection, ё preservation, Fixd analytical prefixes & multi-hyphen hybrids
        self.assertEqual(self.lem.inflect("шуруповерт", "gent", "plur"), ("шуруповертов", True))
        self.assertEqual(self.lem.inflect("шуруповёрт", "gent", "plur"), ("шуруповёртов", True))
        self.assertEqual(self.lem.inflect("отпариватель", "gent", "plur"), ("отпаривателей", True))
        self.assertEqual(self.lem.inflect("шлифмашина", "gent", "plur"), ("шлифмашин", True))
        self.assertEqual(self.lem.inflect("шашлычница", "gent", "plur"), ("шашлычниц", True))
        self.assertEqual(self.lem.inflect("бокорезы", "gent", "plur"), ("бокорезов", True))
        self.assertEqual(self.lem.inflect("материнка", "gent", "plur"), ("материнок", True))
        self.assertEqual(self.lem.inflect("флягодержатель", "gent", "plur"), ("флягодержателей", True))
        self.assertEqual(self.lem.inflect("гофролист", "gent", "plur"), ("гофролистов", True))
        self.assertEqual(self.lem.inflect("скобоудалитель", "gent", "plur"), ("скобоудалителей", True))
        self.assertEqual(self.lem.inflect("рашгард", "gent", "plur"), ("рашгардов", True))
        self.assertEqual(self.lem.inflect("плейсмат", "gent", "plur"), ("плейсматов", True))
        self.assertEqual(self.lem.inflect("wi-fi-адаптер", "gent", "plur"), ("wi-fi-адаптеров", True))
        self.assertEqual(self.lem.inflect("blu-ray-плеер", "gent", "plur"), ("blu-ray-плееров", True))
        self.assertEqual(self.lem.inflect_phrase("авто палатка", "gent", "plur"), ("авто палаток", True))
        self.assertEqual(self.lem.inflect_phrase("бак для бани", "gent", "plur"), ("баков для бани", True))
        self.assertEqual(self.lem.inflect_phrase("беспроводной шуруповёрт", "gent", "plur"), ("беспроводных шуруповёртов", True))
        self.assertEqual(self.lem.inflect_phrase("гелевые типсы", "gent", "plur"), ("гелевых типс", True))
        self.assertEqual(self.lem.inflect("грипса", "gent", "plur"), ("грипс", True))

        # Audit regressions: slot-exact ё alternation, OOV verb/participle guards, animacy, бигуди, AllForms/Analyze parity
        self.assertEqual(self.lem.inflect("звёзды", "nomn", "sing"), ("звезда", True))
        self.assertEqual(self.lem.inflect("звёзды", "datv", "plur"), ("звёздам", True))
        self.assertEqual(self.lem.inflect("сёстры", "nomn", "sing"), ("сестра", True))
        self.assertEqual(self.lem.inflect("сёстры", "gent", "plur"), ("сестёр", True))
        self.assertEqual(self.lem.inflect("сестёр", "datv", "plur"), ("сёстрам", True))
        self.assertEqual(self.lem.inflect("жильё", "ablt", "sing"), ("жильём", True))
        self.assertEqual(self.lem.inflect("жильё", "loct", "sing"), ("жилье", True))
        self.assertEqual(self.lem.inflect("колёса", "nomn", "sing"), ("колесо", True))
        self.assertEqual(self.lem.inflect("колёса", "ablt", "plur"), ("колёсами", True))
        self.assertEqual(self.lem.inflect("минивёдра", "datv", "plur"), ("минивёдрам", True))
        self.assertEqual(self.lem.inflect("минивёдра", "nomn", "sing"), ("миниведро", True))
        self.assertEqual(self.lem.inflect("автоколёса", "ablt", "plur"), ("автоколёсами", True))
        self.assertEqual(self.lem.inflect("ёж", "ablt", "sing"), ("ежом", True))
        self.assertEqual(self.lem.inflect("шифранул", "gent", "plur"), ("шифранул", False))
        self.assertEqual(self.lem.inflect("зарефакторен", "gent", "plur"), ("зарефакторен", False))
        self.assertEqual(self.lem.agree_number(5, "зарефакторен"), "5 зарефакторен")
        self.assertEqual(self.lem.inflect_phrase("новый вайбкодер", "accs", "sing"), ("нового вайбкодера", True))
        self.assertEqual(self.lem.inflect_phrase("новый энкодер", "accs", "sing"), ("новый энкодер", True))
        self.assertEqual(self.lem.inflect_phrase("новый кибержурналист", "accs", "sing"), ("нового кибержурналиста", True))
        self.assertEqual(self.lem.inflect_phrase("новый сопоручитель", "accs", "sing"), ("нового сопоручителя", True))
        self.assertEqual(self.lem.inflect_phrase("новый сопоручитель", "accs", "plur"), ("новых сопоручителей", True))
        self.assertEqual(self.lem.inflect_phrase("новый госпредставитель", "accs", "sing"), ("нового госпредставителя", True))
        self.assertEqual(self.lem.inflect_phrase("новый отпариватель", "accs", "sing"), ("новый отпариватель", True))
        self.assertEqual(self.lem.inflect_phrase("новые госчиновники", "accs", "plur"), ("новых госчиновников", True))
        self.assertEqual(self.lem.inflect_phrase("новые госчиновники", "accs", "sing"), ("нового госчиновника", True))
        self.assertEqual(self.lem.inflect_phrase("новые партработники", "accs", "plur"), ("новых партработников", True))
        self.assertEqual(self.lem.inflect_phrase("новые партработники", "accs", "sing"), ("нового партработника", True))
        self.assertEqual(self.lem.inflect_phrase("новые госполиклиники", "accs", "sing"), ("новую госполиклинику", True))
        self.assertEqual(self.lem.inflect_phrase("новые госфабрики", "accs", "sing"), ("новую госфабрику", True))
        self.assertEqual(self.lem.inflect_phrase("новые минитрусики", "accs", "sing"), ("новые минитрусики", True))
        self.assertEqual(self.lem.inflect_phrase("новая соучредительница", "accs", "plur"), ("новых соучредительниц", True))
        self.assertEqual(self.lem.agree_adjective("новый", "бигуди"), ("новые", True))
        self.assertIn("wi-fi-адаптеров", self.lem.all_forms("wi-fi-адаптер"))
        self.assertIn("диванов-кроватей", self.lem.all_forms("диван-кровать"))
        self.assertIn("кресел-кроватей", self.lem.all_forms("кресло-кровать"))
        self.assertIn("вайбкодеров", self.lem.all_forms("вайбкодер"))
        self.assertEqual(self.lem.word("слопсы"), "слопсы")

        # Phrase-level preposition disambiguation (preserving standalone Word("стали") == "стать")
        self.assertEqual(self.lem.word("стали"), "стать")
        self.assertEqual(self.lem.lemmatize("нож из нержавеющей стали"), "нож из нержавеющий сталь")
        self.assertEqual(self.lem.semantic_key("кухонный нож стальной"), self.lem.semantic_key("нож для кухни из стали"))
        self.assertEqual(self.lem.lemmatize("угольник для торцевых пил"), "угольник для торцевой пила")
        self.assertEqual(self.lem.lemmatize("зенкер для седел клапанов"), "зенкер для седло клапан")
        self.assertEqual(self.lem.lemmatize("лоток для проводки кабеля"), "лоток для проводка кабель")
        self.assertEqual(self.lem.lemmatize("в другом регионе"), "в другой регион")
        self.assertEqual(self.lem.lemmatize("с другом в кино"), "с друг в кино")
        self.assertEqual(self.lem.lemmatize("в прошлом стали продавать"), "в прошлый стать продавать")
        self.assertEqual(self.lem.lemmatize("для детей стали делать"), "для ребенок стать делать")
        self.assertEqual(self.lem.lemmatize("для всех начал действовать закон"), "для весь начать действовать закон")
        self.assertEqual(self.lem.lemmatize("для взрослых начал работу клуб"), "для взрослый начать работа клуб")
        self.assertEqual(self.lem.lemmatize("для новых начал"), "для новый начало")
        self.assertEqual(self.lem.lemmatize("с одной стали брать плату"), "с один стать брать плата")
        self.assertEqual(self.lem.lemmatize("из операционной стали вывозить больных"), "из операционный стать вывозить больной")
        self.assertEqual(self.lem.lemmatize("в детской стали печь пироги"), "в детский стать печь пирог")
        self.assertEqual(self.lem.lemmatize("из нержавеющей стали делать ножи"), "из нержавеющий сталь делать нож")
        self.assertEqual(self.lem.lemmatize("печь из жаростойкой стали купить"), "печь из жаростойкий сталь купить")
        self.assertEqual(self.lem.lemmatize("чехол для цепных пил купить"), "чехол для цепной пила купить")

    def test_v062_homonyms_analyze_and_modern_lexicon(self) -> None:
        # 1. Default 55 пар counting homonym + explicit lemma/gender disambiguation across C-ABI
        self.assertEqual(self.lem.agree_number(55, "пар"), "55 пар")
        self.assertEqual(self.lem.agree_number(55, "новых пар"), "55 новых пар")
        self.assertEqual(self.lem.agree_number(55, "пар обуви"), "55 пар обуви")
        self.assertEqual(self.lem.agree_number(55, "водяной пар"), "55 водяных паров")
        self.assertEqual(self.lem.agree_number(55, "пар", lemma="пар"), "55 паров")
        self.assertEqual(self.lem.agree_number(55, "пар", gender="masc"), "55 паров")
        self.assertEqual(self.lem.agree_number(55, "пар", lemma="пара"), "55 пар")
        self.assertEqual(self.lem.agree_number(55, "пар", gender="femn"), "55 пар")
        self.assertEqual(self.lem.agree_number(2, "пар", lemma="пара"), "2 пары")
        self.assertEqual(self.lem.agree_number(2, "новых пар", gender="femn"), "2 новые пары")
        self.assertEqual(self.lem.agree_number(55, "душ", gender="femn"), "55 душ")
        self.assertEqual(self.lem.agree_number(5, "аналитик"), "5 аналитиков")

        self.assertEqual(self.lem.inflect("пар", "gent", "plur"), ("паров", True))
        self.assertEqual(self.lem.inflect("пар", "gent", "plur", lemma="пара"), ("пар", True))
        self.assertEqual(self.lem.inflect("пар", "gent", "plur", gender="femn"), ("пар", True))
        self.assertEqual(self.lem.inflect("пар", "nomn", "sing", gender="femn"), ("пара", True))
        self.assertEqual(self.lem.inflect("пар", "gent", "plur", lemma="пар", gender="femn"), ("пар", False))
        self.assertEqual(self.lem.inflect("грейс", "gent", "sing"), ("грейса", True))
        self.assertEqual(self.lem.inflect("грейс", "gent", "sing", gender="femn"), ("грейс", True))
        self.assertEqual(self.lem.inflect_phrase("новые пар", "gent", "plur", lemma="пара"), ("новых пар", True))
        self.assertEqual(self.lem.inflect_phrase("новый пар", "accs", "sing", gender="femn"), ("новую пару", True))

        # Audit regressions P1-1, P1-2, P1-4, P1-5, P2-1
        self.assertEqual(self.lem.inflect("стол", "gent", lemma="кошка"), ("стол", False))
        self.assertEqual(self.lem.agree_number(5, "новый стол", lemma="кошка"), "5 новый стол")
        self.assertEqual(self.lem.inflect_phrase("новый стол", "gent", lemma="зззххх"), ("новый стол", False))
        self.assertEqual(self.lem.inflect("киловатт-час", "gent", "sing", gender="masc"), ("киловатт-часа", True))
        self.assertEqual(self.lem.inflect("киловатт-час", "gent", "sing", gender="femn"), ("киловатт-час", False))
        self.assertEqual(self.lem.inflect("USB-кабель", "gent", "sing", gender="masc"), ("USB-кабеля", True))
        self.assertEqual(self.lem.inflect("сплит-система", "gent", "sing", gender="femn"), ("сплит-системы", True))
        self.assertEqual(self.lem.inflect("квазидонгл", "gent", "sing", gender="masc"), ("квазидонгла", True))
        self.assertEqual(self.lem.inflect("USB-кабелей", "datv", lemma="USB-кабель"), ("USB-кабелям", True))
        self.assertEqual(self.lem.inflect("киловатт-часов", "datv", lemma="киловатт-час"), ("киловатт-часам", True))
        self.assertEqual(self.lem.inflect("квазидонглов", "datv", lemma="квазидонгл"), ("квазидонглам", True))
        self.assertEqual(self.lem.inflect_phrase("яркая красная", "gent", lemma="красный"), ("яркая красная", False))
        self.assertEqual(self.lem.agree_number(5, "киловатт-час", gender="masc"), "5 киловатт-часов")

        # P1-5: NUL bytes in C-ABI scalar string arguments must be rejected, never silently truncated
        for bad_call in (
            lambda: self.lem.inflect("пар\x00XYZ", "gent", "plur", lemma="пара"),
            lambda: self.lem.inflect("пар\x00XYZ", "gent", "plur"),
            lambda: self.lem.inflect_phrase("пар\x00XYZ", "gent", "plur", lemma="пара"),
            lambda: self.lem.agree_number(55, "пар\x00XYZ", lemma="пара"),
            lambda: self.lem.analyze("пар\x00XYZ"),
            lambda: self.lem.word("пар\x00XYZ"),
            lambda: self.lem.lookup_word("пар\x00XYZ"),
            lambda: self.lem.lemmatize("пар\x00XYZ"),
            lambda: self.lem.lemma_key("пар\x00XYZ"),
            lambda: self.lem.semantic_key("пар\x00XYZ"),
            lambda: self.lem.agree_adjective("новый\x00XYZ", "кошка"),
            lambda: self.lem.adj_to_noun("зимний\x00XYZ"),
            lambda: self.lem.prep_governs("с\x00", "цинком"),
            lambda: self.lem.preposition("с\x00", "скидкой"),
            lambda: self.lem.noun_to_adjs("зима\x00"),
            lambda: self.lem.normalize_phrase("тест\x00XYZ"),
            lambda: self.lem.normalize_homoglyphs("тест\x00XYZ"),
            lambda: self.lem.build_seo_name("Сумка\x00", "Сумка", ["синий"]),
            lambda: RuLemma(data_dir="data\x00suffix", require_native=True),
        ):
            with self.assertRaises(ValueError):
                bad_call()

        # P2-1: closed handle raises RuntimeError (not AttributeError) and resets outOK + last_error in C-ABI
        closed_lem = RuLemma()
        closed_lem.close()
        with self.assertRaises(RuntimeError):
            closed_lem.inflect("пар", "gent", "plur", lemma="пара")
        with self.assertRaises(RuntimeError):
            closed_lem.agree_number(55, "пар", lemma="пара")

        import ctypes
        native_lib = self.lem._native._lib
        ok_flag = ctypes.c_int(37)
        ptr_bad_json = native_lib.rulemma_inflect_ex(self.lem._handle, b"par", b"gent", b"", b"{", ctypes.byref(ok_flag))
        self.assertFalse(ptr_bad_json)
        self.assertEqual(ok_flag.value, 0)
        ok_flag = ctypes.c_int(37)
        ptr_bad_handle = native_lib.rulemma_inflect_ex(0, b"par", b"gent", b"", b"{}", ctypes.byref(ok_flag))
        self.assertFalse(ptr_bad_handle)
        self.assertEqual(ok_flag.value, 0)
        self.assertIn("handle", self.lem._native._last_error())

        # 2. Analyze: in_vocab, донгл, грейс (masc + femn homonym), has_yo / yo_ambiguous
        dongle = self.lem.analyze("донгл")
        self.assertTrue(dongle.get("in_vocab"))
        self.assertTrue(dongle["known"])
        self.assertEqual(dongle["source"], "dict")
        self.assertEqual(dongle["pos"], "NOUN")
        self.assertEqual(dongle["gender"], "masc")

        grace = self.lem.analyze("грейс")
        self.assertTrue(grace.get("in_vocab"))
        self.assertTrue(grace["known"])
        self.assertEqual(grace["pos"], "NOUN")
        self.assertEqual(grace["gender"], "masc")
        self.assertFalse(grace.get("fixd", False))
        self.assertTrue(grace.get("is_homonym"))
        cand_genders = {(c["lemma"], c["pos"], c.get("gender", "")) for c in grace.get("candidates", [])}
        self.assertIn(("грейс", "NOUN", "masc"), cand_genders)
        self.assertIn(("грейс", "NOUN", "femn"), cand_genders)

        for amb in ("сложенный", "сложенным", "четвертую", "беленного", "небо", "все", "мел", "совершенный", "передохнем"):
            info = self.lem.analyze(amb)
            self.assertTrue(info.get("has_yo"), f"{amb} must set has_yo=True")
            self.assertTrue(info.get("yo_ambiguous"), f"{amb} must set yo_ambiguous=True")
        for unamb in ("елка", "ежик", "щетка", "черный", "черному", "желтый", "самолет"):
            info = self.lem.analyze(unamb)
            self.assertTrue(info.get("has_yo"), f"{unamb} must set has_yo=True")
            self.assertFalse(info.get("yo_ambiguous", False), f"{unamb} must keep yo_ambiguous=False")
        for no_yo in ("дом", "мини-мел"):
            info = self.lem.analyze(no_yo)
            self.assertFalse(info.get("has_yo", False), f"{no_yo} must keep has_yo=False")
            self.assertFalse(info.get("yo_ambiguous", False), f"{no_yo} must keep yo_ambiguous=False")

        # 3. Verified modern general-language lexemes
        for form, lemma, pos in (
            ("ритейлеры", "ритейлер", "NOUN"),
            ("ретейлеры", "ретейлер", "NOUN"),
            ("дарксторов", "даркстор", "NOUN"),
            ("вентзазора", "вентзазор", "NOUN"),
            ("рассинхронизации", "рассинхронизация", "NOUN"),
            ("фитинговых", "фитинговый", "ADJF"),
            ("акционных", "акционный", "ADJF"),
            ("стриминговых", "стриминговый", "ADJF"),
            ("предзаполненных", "предзаполненный", "PRTF"),
            ("задвоить", "задвоить", "INFN"),
            ("задвоили", "задвоить", "VERB"),
            ("задвоился", "задвоиться", "VERB"),
            ("задвоились", "задвоиться", "VERB"),
            ("задвоенных", "задвоенный", "PRTF"),
        ):
            info = self.lem.analyze(form)
            self.assertTrue(info.get("in_vocab"), f"{form} in_vocab")
            self.assertTrue(info["known"], f"{form} known")
            self.assertEqual(info["lemma"], lemma, f"{form} lemma")
            self.assertEqual(info["pos"], pos, f"{form} pos")

    def test_v063_feedback_fixes(self) -> None:
        # 1. Core verbs & past-tense guard (no false NOUN inference on verbs)
        for form, lemma, pos in (
            ("оспорить", "оспорить", "INFN"),
            ("стоило", "стоить", "VERB"),
            ("унесли", "унести", "VERB"),
            ("встала", "встать", "VERB"),
            ("подешевела", "подешеветь", "VERB"),
            ("подешевел", "подешеветь", "VERB"),
            ("вывела", "вывести", "VERB"),
            ("подошла", "подойти", "VERB"),
            ("закрыла", "закрыть", "VERB"),
            ("снизила", "снизить", "VERB"),
            ("повысила", "повысить", "VERB"),
            ("наперерез", "наперерез", "ADVB"),
        ):
            info = self.lem.analyze(form)
            self.assertTrue(info.get("in_vocab"), f"{form} in_vocab")
            self.assertEqual(info["lemma"], lemma, f"{form} lemma")
            self.assertEqual(info["pos"], pos, f"{form} pos")

        for oov_verb in ("задеплоила", "пофиксила", "заскринила", "отрефакторила", "задеплоил"):
            info = self.lem.analyze(oov_verb)
            self.assertNotEqual(info.get("pos"), "NOUN", f"{oov_verb} must not be NOUN")

        for comp in ("биокапсула", "мини-метла"):
            cinfo = self.lem.analyze(comp)
            self.assertTrue(cinfo["known"], f"{comp} known")
            self.assertEqual(cinfo["pos"], "NOUN", f"{comp} pos")

        self.assertEqual(self.lem.analyze("задеплоиться")["pos"], "INFN")
        self.assertEqual(self.lem.analyze("пофиксилась")["pos"], "VERB")
        self.assertEqual(self.lem.analyze("задеплоившись")["pos"], "GRND")

        # 2. Reverse paradigm, exact #G candidate genders & oblique plural парах/парам/парами homonym
        parakh = self.lem.analyze("парах")
        self.assertTrue(parakh.get("in_vocab"))
        self.assertTrue(parakh.get("is_homonym"))
        cands = {(c["lemma"], c["pos"], c.get("gender", "")) for c in parakh.get("candidates", [])}
        self.assertIn(("пара", "NOUN", "femn"), cands)
        self.assertIn(("пар", "NOUN", "masc"), cands)

        avataru = self.lem.analyze("аватару")
        av_cands = {(c["lemma"], c["pos"], c.get("gender", "")) for c in avataru.get("candidates", [])}
        self.assertIn(("аватар", "NOUN", "masc"), av_cands)
        self.assertIn(("аватара", "NOUN", "femn"), av_cands)

        rev = self.lem.analyze("тестировщика")
        self.assertTrue(rev["known"])
        self.assertEqual(rev["lemma"], "тестировщик")
        self.assertEqual(rev["pos"], "NOUN")
        self.assertEqual(rev["gender"], "masc")
        self.assertIn("gent", rev.get("cases", []))

        self.assertEqual(self.lem.inflect("мэру", "nomn", "sing"), ("мэр", True))
        self.assertEqual(self.lem.agree_number(5, "мэру"), "5 мэров")
        self.assertEqual(self.lem.agree_number(2, "напоминаний"), "2 напоминания")

        # Full reverse paradigm recall on zero-ending & -ий/-ье OOV homonyms + ambiguous guard
        papah = self.lem.analyze("папах")
        self.assertTrue(papah.get("is_homonym"))
        papah_cands = {(c["lemma"], c.get("gender", "")) for c in papah.get("candidates", [])}
        self.assertIn(("папа", "masc"), papah_cands)
        self.assertIn(("папаха", "femn"), papah_cands)
        self.assertEqual(self.lem.inflect("папах", "nomn", "sing"), ("папах", False))
        self.assertEqual(self.lem.inflect("папах", "nomn", "sing", lemma="папаха"), ("папаха", True))
        self.assertEqual(self.lem.inflect("папах", "nomn", "sing", gender="femn"), ("папаха", True))

        pech = self.lem.analyze("печений")
        self.assertTrue(pech.get("is_homonym"))
        pech_lemmas = {c["lemma"] for c in pech.get("candidates", [])}
        self.assertIn("печение", pech_lemmas)
        self.assertIn("печенье", pech_lemmas)
        self.assertEqual(self.lem.inflect("печений", "nomn", "sing"), ("печений", False))
        self.assertEqual(self.lem.inflect("печений", "nomn", "sing", lemma="печенье"), ("печенье", True))

        self.assertEqual(self.lem.inflect("сушей", "gent", "plur"), ("сушей", False))
        self.assertEqual(self.lem.inflect("бриджей", "gent", "plur"), ("бриджей", False))
        self.assertEqual(self.lem.inflect("сушей", "nomn", "sing", lemma="суша"), ("суша", True))
        self.assertEqual(self.lem.inflect("сушей", "datv", "sing", gender="masc"), ("сушей", False))
        self.assertEqual(self.lem.inflect("сушей", "datv", "sing", lemma="сушей", gender="masc"), ("сушей", False))
        self.assertEqual(self.lem.inflect("сушей", "datv", "sing", lemma="сушей"), ("сушей", False))
        self.assertEqual(self.lem.inflect("медей", "datv", "sing", gender="masc"), ("медей", False))
        self.assertEqual(self.lem.inflect("медей", "datv", "sing", lemma="медей", gender="masc"), ("медей", False))
        self.assertEqual(self.lem.inflect("мэру", "datv", "sing", gender="femn"), ("мэру", False))

        kalam = self.lem.analyze("калам")
        self.assertTrue(kalam.get("is_homonym"))
        self.assertEqual({c["lemma"] for c in kalam.get("candidates", [])}, {"кал", "калам"})
        self.assertEqual(self.lem.inflect("калам", "datv", "sing"), ("калам", False))
        self.assertEqual(self.lem.inflect("калам", "datv", "sing", lemma="калам"), ("каламу", True))
        self.assertEqual(self.lem.inflect("калам", "nomn", "sing", lemma="кал"), ("кал", True))
        self.assertEqual(self.lem.inflect_phrase("древний калам", "datv", "sing"), ("древний калам", False))
        self.assertEqual(self.lem.inflect_phrase("древний калам", "datv", "sing", lemma="калам"), ("древнему каламу", True))
        self.assertEqual(self.lem.inflect_phrase("новые папах", "nomn", "sing", gender="femn"), ("новая папаха", True))
        self.assertEqual(self.lem.agree_number(5, "древний калам"), "5 древний калам")
        self.assertEqual(self.lem.agree_number(5, "древний калам", lemma="калам"), "5 древних каламов")
        # Same-gender OOV homonyms must still reject Gender-only disambiguation
        self.assertEqual(self.lem.inflect("сушей", "nomn", "sing", gender="femn"), ("сушей", False))
        self.assertEqual(self.lem.inflect_phrase("новые сушей", "nomn", "sing", gender="femn"), ("новые сушей", False))
        self.assertEqual(self.lem.agree_number(5, "новые сушей", gender="femn"), "5 новые сушей")
        self.assertEqual(self.lem.inflect("калам", "datv", "sing", gender="masc"), ("калам", False))
        self.assertEqual(self.lem.inflect_phrase("древний калам", "datv", "sing", gender="masc"), ("древний калам", False))
        self.assertEqual(self.lem.inflect("печений", "nomn", "sing", gender="neut"), ("печений", False))
        self.assertEqual(self.lem.inflect("бриджей", "datv", "sing", gender="masc"), ("бриджу", True))

        tax = self.lem.analyze("налогоплательщика")
        self.assertEqual(tax["lemma"], "налогоплательщик")
        self.assertEqual(tax["gender"], "masc")

        # 3. Counting units & modern business/tech/education terms
        for n, phrase, want in (
            (32, "фьючерс", "32 фьючерса"),
            (32, "фьючерса", "32 фьючерса"),
            (5, "фьючерс", "5 фьючерсов"),
            (140, "нит", "140 нит"),
            (140, "нитов", "140 нит"),
            (2, "нит", "2 нита"),
            (5, "бит", "5 бит"),
            (24, "бит", "24 бита"),
            (24, "бита", "24 биты"),
            (42, "суток", "42 суток"),
        ):
            self.assertEqual(self.lem.agree_number(n, phrase), want, f"agree_number({n}, {phrase!r})")
        self.assertTrue(self.lem.analyze("фильтруемость").get("in_vocab"))
        self.assertEqual(
            self.lem.lemmatize("план воспитательной работы школы фгос"),
            "план воспитательный работа школа фгос",
        )

        # 4. Hybrid multi-script tokens in normalize_homoglyphs: full parity across standalone & native single/batch + idempotency
        from rulemma import normalize_homoglyphs as py_norm_homo, normalize_homoglyphs_batch as py_norm_homo_batch

        homo_cases = [
            ("MusikФет", "MusikФет"),
            ("БрянскToday", "БрянскToday"),
            ("iconрадио", "iconрадио"),
            ("СберBank", "СберBank"),
            ("WiFiроутер", "WiFiроутер"),
            ("ательеprogoroduhta", "ательеprogoroduhta"),
            ("делалаprogoroduhta", "делалаprogoroduhta"),
            ("шикомprogoroduhta", "шикомprogoroduhta"),
            ("японцевprogoroduhta", "японцевprogoroduhta"),
            ("БрянcкToday", "БрянскToday"),
            ("БрянскTоday", "БрянскToday"),
            ("СберBаnk", "СберBank"),
            ("MusikФeт", "MusikФет"),
            ("icоnрадио", "iconрадио"),
            ("МocкваToday", "МоскваToday"),
            ("БрянcоcкToday", "БрянсоскToday"),
            ("ноутбуk", "ноутбук"),
            ("kнига", "книга"),
            ("ноутбуk\u0130day", "ноутбук\u0130day"),
            ("ноутбуk\u212aday", "ноутбук\u212aday"),
            ("cм", "см"),
            ("intеl", "intel"),
        ]
        inputs = [src for src, _ in homo_cases]
        wants = [want for _, want in homo_cases]
        for src, want in homo_cases:
            self.assertEqual(self.lem.normalize_homoglyphs(src), want, f"native single({src!r})")
            self.assertEqual(py_norm_homo(src), want, f"py single({src!r})")
            self.assertEqual(self.lem.normalize_homoglyphs(want), want, f"native idempotent({src!r})")
            self.assertEqual(py_norm_homo(want), want, f"py idempotent({src!r})")
        self.assertEqual(self.lem.normalize_homoglyphs_batch(inputs), wants)
        self.assertEqual(py_norm_homo_batch(inputs), wants)

        # Linear O(N) runtime + Go/Python parity on adversarial long alternating mixed-script token
        long_tok = "б" + ("cо" * 800) + "d"
        t0 = time.perf_counter()
        py_long = py_norm_homo(long_tok)
        dt_py = time.perf_counter() - t0
        go_long = self.lem.normalize_homoglyphs(long_tok)
        self.assertEqual(py_long, go_long)
        self.assertEqual(py_norm_homo(py_long), py_long)
        self.assertLess(dt_py, 0.1, f"standalone Python normalize_homoglyphs took {dt_py:.3f}s on 1602-char token")

    def test_v064_feedback_and_abbreviations(self) -> None:
        # 1. Blocked adj_noun semantic drift pairs
        self.assertEqual(self.lem.adj_to_noun("балтийский"), ("балтийский", False))
        self.assertEqual(self.lem.adj_to_noun("жидкий"), ("жидкий", False))
        k1 = self.lem.key("пиво балтика", semantic=True, profile="technical", compact_codes=True)
        k2 = self.lem.key("балтийское пиво", semantic=True, profile="technical", compact_codes=True)
        self.assertEqual(k1, "балтика пиво")
        self.assertEqual(k2, "балтийский пиво")
        self.assertNotEqual(k1, k2)
        self.assertEqual(self.lem.key("жидкий акрил", semantic=True, profile="technical"), "акрил жидкий")

        # 2. Modern general-language nouns (ревью, превью, бад) & adverb (небыстро)
        for word in ("ревью", "превью"):
            info = self.lem.analyze(word)
            self.assertTrue(info.get("in_vocab"))
            self.assertTrue(info.get("known"))
            self.assertEqual(info.get("pos"), "NOUN")
            self.assertEqual(info.get("gender"), "neut")
            self.assertTrue(info.get("fixd"))
            self.assertEqual(self.lem.inflect(word, "gent"), (word, True))
            self.assertEqual(self.lem.inflect_phrase(f"подробное {word}", "gent"), (f"подробного {word}", True))
            self.assertEqual(self.lem.agree_number(5, word), f"5 {word}")

        adv = self.lem.analyze("небыстро")
        self.assertTrue(adv.get("in_vocab"))
        self.assertTrue(adv.get("known"))
        self.assertEqual(adv.get("pos"), "ADVB")
        self.assertEqual(adv.get("lemma"), "небыстро")
        self.assertTrue(adv.get("is_homonym"))
        adv_cands = {(c["lemma"], c["pos"]) for c in adv.get("candidates", [])}
        self.assertIn(("небыстро", "ADVB"), adv_cands)
        self.assertIn(("небыстрый", "ADJS"), adv_cands)

        for form in ("бад", "бада", "бадов", "бады", "бадами"):
            info = self.lem.analyze(form)
            self.assertTrue(info.get("in_vocab"))
            self.assertTrue(info.get("known"))
            self.assertEqual(info.get("pos"), "NOUN")
            self.assertEqual(info.get("gender"), "masc")
            self.assertEqual(info.get("lemma"), "бад")
        self.assertEqual(self.lem.agree_number(5, "бад"), "5 бадов")
        self.assertEqual(self.lem.agree_adjective("новая", "бад"), ("новый", True))
        self.assertEqual(self.lem.agree_adjective("новый", "бад"), ("новый", False))

        # Secondary feminine toponym candidate "бада" preserved on overlapping forms бада/баде
        for form, want_alt_case, want_nomn in (("бада", "nomn", True), ("баде", "loct", False)):
            info = self.lem.analyze(form)
            self.assertTrue(info.get("is_homonym"), form)
            self.assertEqual(bool(info.get("has_nomn_noun")), want_nomn, form)
            cands = info.get("candidates", [])
            self.assertTrue(any(c["lemma"] == "бад" and c.get("gender") == "masc" for c in cands), form)
            self.assertTrue(
                any(c["lemma"] == "бада" and c.get("gender") == "femn" and want_alt_case in c.get("cases", []) for c in cands),
                form,
            )

        # 3. General-language invariable technical/official abbreviations: exact gender, number & agreement
        for ab, want_gen, want_num, agree_in, want_agree in (
            ("двс", "masc", "both", "новая", ("новый", True)),
            ("пвз", "masc", "both", "новая", ("новый", True)),
            ("впн", "masc", "both", "новая", ("новый", True)),
            ("огэ", "masc", "both", "новая", ("новый", True)),
            ("дхо", "masc", "both", "левая", ("левый", True)),
            ("гбц", "femn", "both", "новый", ("новая", True)),
            ("мрт", "femn", "both", "новый", ("новая", True)),
            ("двп", "femn", "both", "новый", ("новая", True)),
            ("птф", "femn", "both", "левый", ("левая", True)),
            ("узо", "neut", "both", "новый", ("новое", True)),
            ("снт", "neut", "both", "новый", ("новое", True)),
            ("чпу", "neut", "both", "новый", ("новое", True)),
            ("ттх", "", "plur", "новый", ("новые", True)),
            ("пуэ", "", "plur", "новый", ("новые", True)),
            ("гдз", "", "plur", "новый", ("новые", True)),
            ("ппс", "", "both", "новый", ("новый", False)),
            ("тгк", "", "both", "новый", ("новый", False)),
            ("смд", "", "both", "новая", ("новая", False)),
            ("зип", "", "both", "новая", ("новая", False)),
        ):
            info = self.lem.analyze(ab)
            self.assertTrue(info.get("in_vocab"), ab)
            self.assertTrue(info.get("known"), ab)
            self.assertEqual(info.get("pos"), "NOUN", ab)
            self.assertTrue(info.get("fixd"), ab)
            self.assertEqual(info.get("gender", ""), want_gen, ab)
            self.assertEqual(info.get("number", ""), want_num, ab)
            self.assertEqual(self.lem.agree_adjective(agree_in, ab), want_agree, ab)
            if want_gen == "masc":
                self.assertEqual(self.lem.agree_adjective("новый", ab), ("новый", False), ab)
        self.assertEqual(self.lem.agree_adjective("левая", "ПТФ"), ("левая", False))
        self.assertEqual(self.lem.agree_adjective("левый", "ДХО"), ("левый", False))

    def test_v065_adj_noun_audit_and_general_lexicon(self) -> None:
        # Blocked false collisions in adj_noun
        for adj in (
            "душевный", "сорочий", "стрелковый", "окский",
            "борисовский", "демидовский", "львовский", "максимовский",
            "обуховский", "третьяковский", "федотовский", "юсуповский",
            "семенной", "разливной",
        ):
            self.assertEqual(self.lem.adj_to_noun(adj), (adj, False), adj)
        self.assertNotEqual(
            self.lem.semantic_key("душевный подарок"),
            self.lem.semantic_key("подарок для душа"),
        )
        self.assertNotEqual(
            self.lem.semantic_key("семенной картофель"),
            self.lem.semantic_key("семена картофеля"),
        )
        self.assertNotEqual(
            self.lem.semantic_key("разливное пиво"),
            self.lem.semantic_key("разлив пива"),
        )
        # Fixed distorted targets & new curated relational pairs
        for adj, want in (
            ("паровой", "пар"),
            ("денежный", "деньги"),
            ("вагинальный", "вагина"),
            ("гальванический", "гальваника"),
            ("кракелюрный", "кракелюр"),
            ("бойловый", "бойл"),
            ("крестильный", "крестины"),
            ("муромский", "муром"),
            ("паллетный", "паллет"),
            ("аминокислотный", "аминокислота"),
            ("гвоздевой", "гвоздь"),
            ("нитевой", "нить"),
            ("ульевой", "улей"),
            ("каретный", "карета"),
            ("планетный", "планета"),
        ):
            self.assertEqual(self.lem.adj_to_noun(adj), (want, True), adj)
            self.assertEqual(self.lem.word(want), want, want)
        self.assertEqual(
            self.lem.semantic_key("паровая швабра"),
            self.lem.semantic_key("швабра пар"),
        )
        self.assertNotEqual(
            self.lem.semantic_key("паровая швабра"),
            self.lem.semantic_key("пара швабр"),
        )
        # General-language OpenCorpora fixes + modern declinable nouns/adjs
        for form, want in (
            ("вагина", "вагина"),
            ("вагину", "вагина"),
            ("гальваника", "гальваника"),
            ("гальваники", "гальваника"),
            ("кракелюр", "кракелюр"),
            ("кракелюра", "кракелюр"),
            ("муром", "муром"),
            ("муроме", "муром"),
            ("видяхи", "видяха"),
            ("лыжероллеров", "лыжероллер"),
            ("эспадрильи", "эспадрилья"),
            ("эспадрилий", "эспадрилья"),
            ("ошиповкой", "ошиповка"),
            ("ошиповок", "ошиповка"),
            ("аудиобара", "аудиобар"),
            ("аэрогрильницы", "аэрогрильница"),
            ("бумагоуничтожителя", "бумагоуничтожитель"),
            ("термовентиляторы", "термовентилятор"),
            ("велосиденьем", "велосиденье"),
            ("антипробуксовочные", "антипробуксовочный"),
            ("мусоросжигательного", "мусоросжигательный"),
        ):
            self.assertEqual(self.lem.word(form), want, form)
        self.assertEqual(self.lem.agree_number(5, "видяха"), "5 видях")
        self.assertEqual(self.lem.agree_number(5, "лыжероллер"), "5 лыжероллеров")
        self.assertEqual(self.lem.agree_number(5, "ошиповка"), "5 ошиповок")
        self.assertFalse(self.lem.analyze("аудиобар").get("is_homonym", False))
        self.assertEqual(
            self.lem.inflect("гальванику", "nomn", "sing", lemma="гальваник", gender="masc"),
            ("гальваник", True),
        )

    def test_v066_hyphenated_codes_and_feedback_lexicon(self) -> None:
        for code in ("ел-11м-15", "ту-154", "те-100", "та-20", "ем-5", "100-ту", "виз-15"):
            self.assertEqual(self.lem.word(code), code, code)
        self.assertEqual(self.lem.lemmatize("реле контроля фаз ЕЛ-11М-15"), "реле контроль фаза ел-11м-15")
        self.assertEqual(self.lem.word("3-комнатной"), "3-комнатный")
        self.assertEqual(self.lem.word("5-литровые"), "5-литровый")
        self.assertEqual(self.lem.word("дома-2"), "дом-2")
        for form, want in (
            ("штабелера", "штабелер"),
            ("штабелеры", "штабелер"),
            ("штабелере", "штабелер"),
            ("ортониксии", "ортониксия"),
            ("ортониксией", "ортониксия"),
            ("никах", "никах"),
            ("никаха", "никах"),
            ("никахе", "никах"),
            ("ник", "ник"),
            ("пейнтбольная", "пейнтбольный"),
            ("пейнтбольного", "пейнтбольный"),
            ("страйкбольного", "страйкбольный"),
            ("орбибольная", "орбибольный"),
            ("уходовая", "уходовый"),
            ("уходовые", "уходовый"),
            ("йогуртовая", "йогуртовый"),
            ("эластановая", "эластановый"),
            ("легкосплавная", "легкосплавный"),
            ("бэушные", "бэушный"),
            ("придверная", "придверный"),
            ("трехцветная", "трехцветный"),
            ("нюдовое", "нюдовый"),
            ("денимовое", "денимовый"),
            ("термоклеевая", "термоклеевой"),
            ("тяжелобольных", "тяжелобольной"),
        ):
            self.assertEqual(self.lem.word(form), want, form)
        self.assertEqual(self.lem.agree_number(5, "штабелер"), "5 штабелеров")
        self.assertEqual(self.lem.agree_number(5, "никах"), "5 никахов")
        self.assertEqual(
            self.lem.inflect("никах", "nomn", "sing", lemma="ник", gender="masc"),
            ("ник", True),
        )
        self.assertEqual(self.lem.agree_adjective("пейнтбольный", "маска"), ("пейнтбольная", True))
        self.assertEqual(self.lem.lookup_word("денимовый"), ("денимовый", "dict"))
        for inf in (
            "намотать", "перемотать", "отмотать", "переснимать", "отсоединить",
            "полистать", "недостать", "присесть", "подсесть", "пересесть",
            "переклеить", "прикрутить", "зачистить", "прогреть",
            "сплести", "заплести", "довезти", "разжечь", "сберечь",
        ):
            info = self.lem.analyze(inf)
            self.assertTrue(info["known"], inf)
            self.assertFalse(info.get("inferred", False), inf)
            self.assertEqual(info["pos"], "INFN", inf)
            self.assertEqual(info.get("cases", []), [], inf)
            self.assertFalse(info.get("has_noun", False), inf)
            self.assertEqual(self.lem.inflect(inf, "gent", "sing"), (inf, False), inf)
            self.assertFalse(self.lem.prep_governs("о", inf), inf)
        for non_inf in (
            "срасти", "разрасти", "провозвести", "предвести", "предвозвести", "сгусти", "загусти",
            "пажить", "сыромять", "хохлать", "скопыть", "исполать", "заметь", "пометь", "ничуть", "подстать", "совести",
        ):
            self.assertNotEqual(self.lem.analyze(non_inf).get("pos"), "INFN", non_inf)
        for noun, loct in (
            ("стеклонить", "стеклонити"),
            ("электросеть", "электросети"),
            ("фотопечать", "фотопечати"),
            ("видеопамять", "видеопамяти"),
            ("автокровать", "автокровати"),
            ("электропечь", "электропечи"),
            ("износостойкость", "износостойкости"),
        ):
            info = self.lem.analyze(noun)
            self.assertEqual(info["pos"], "NOUN", noun)
            self.assertEqual(info["gender"], "femn", noun)
            self.assertEqual(self.lem.inflect(noun, "loct", "sing"), (loct, True), noun)
            self.assertTrue(self.lem.prep_governs("о", loct), loct)

    def test_v070_batch_methods_and_dict_fixes(self) -> None:
        # 1. Single-CGO batch methods: exact 1-to-1 parity with single-word methods
        words = ["", "пил", "зимние", "стали", "гастроемкости", "выпасти", "zzz_unknown_token", "малярный", "пар", "пил"]
        self.assertEqual(self.lem.analyze_batch([]), [])
        self.assertEqual(self.lem.word_candidates_batch([]), [])
        self.assertEqual(self.lem.adj_to_noun_batch([]), [])

        # Accept arbitrary iterables (generator)
        ab = self.lem.analyze_batch(w for w in words)
        cb = self.lem.word_candidates_batch(w for w in words)
        nb = self.lem.adj_to_noun_batch(w for w in words)
        self.assertEqual(len(ab), len(words))
        self.assertEqual(len(cb), len(words))
        self.assertEqual(len(nb), len(words))
        for i, w in enumerate(words):
            self.assertEqual(ab[i], self.lem.analyze(w), f"analyze_batch[{i}]({w!r})")
            self.assertEqual(cb[i], self.lem.word_candidates(w), f"word_candidates_batch[{i}]({w!r})")
            self.assertEqual(nb[i], self.lem.adj_to_noun(w), f"adj_to_noun_batch[{i}]({w!r})")

        # NUL rejection & direct C-ABI invalid payload rejection
        for fn in (self.lem.analyze_batch, self.lem.word_candidates_batch, self.lem.adj_to_noun_batch):
            with self.assertRaises(ValueError):
                fn(["ок", "bad\x00word"])

        import ctypes
        native_lib = self.lem._native._lib
        out_len = ctypes.c_int(0)
        for c_fn in (
            native_lib.rulemma_analyze_batch,
            native_lib.rulemma_word_candidates_batch,
            native_lib.rulemma_adj_to_noun_batch,
        ):
            # Invalid/closed handle
            self.assertIsNone(c_fn(0, b'["a"]', 5, ctypes.byref(out_len)))
            self.assertEqual(out_len.value, 0)
            for bad in (b"null", b"{}", b"[1]", b"[null]", b'["\\ud800"]', b'["\xff"]', b'["a"][]', b'["a\\u0000b"]'):
                self.assertIsNone(c_fn(self.lem._handle, bad, len(bad), ctypes.byref(out_len)), f"must reject {bad!r}")

        # 2. Types fallback indirect case masks (no longer forced to nomn sing)
        self.assertTrue(self.lem.prep_governs("о", "гастроемкости"))
        self.assertTrue(self.lem.prep_governs("для", "гастроемкости"))
        self.assertTrue(self.lem.prep_governs("с", "алкотестером"))
        self.assertFalse(self.lem.analyze("алкотестером").get("has_nomn_noun", False))
        self.assertTrue(self.lem.prep_governs("в", "алькантаре"))
        self.assertTrue(self.lem.prep_governs("с", "берушами"))
        self.assertTrue(self.lem.prep_governs("для", "беговела"))
        self.assertTrue(self.lem.prep_governs("для", "подсачка"))
        self.assertTrue(self.lem.prep_governs("для", "подступенка"))
        self.assertEqual(self.lem.analyze("антикражные")["pos"], "ADJF")
        self.assertTrue(self.lem.prep_governs("для", "сверел"))
        self.assertEqual(self.lem.analyze("втирки")["gender"], "femn")

        # 3. Unambiguous OpenCorpora -и infinitives guarded from fallbackSuffix
        for inf in ("выпасти", "запасти", "упасти", "попасти", "нейти"):
            self.assertEqual(self.lem.lookup_word(inf), (inf, "dict"), inf)
            self.assertEqual(self.lem.analyze(inf)["pos"], "INFN", inf)

        # 4. General-language forms & abbreviations
        self.assertEqual(self.lem.analyze("вничью")["pos"], "ADVB")
        self.assertEqual(self.lem.word("двухсот"), "двести")
        self.assertEqual(self.lem.analyze("двухсот")["pos"], "NUMR")
        self.assertEqual(self.lem.word("произошедшего"), "произошедший")
        self.assertEqual(self.lem.analyze("произошедшего")["pos"], "PRTF")
        self.assertEqual(self.lem.analyze("цум")["pos"], "NOUN")
        self.assertEqual(self.lem.analyze("цум")["gender"], "masc")
        self.assertEqual(self.lem.word("цуме"), "цум")
        self.assertTrue(self.lem.analyze("крс")["fixd"])
        self.assertTrue(self.lem.analyze("мма")["fixd"])

        # 5. adj_noun semantic drift & multi-segment compact_codes
        self.assertEqual(self.lem.adj_to_noun("малярный"), ("малярный", False))
        self.assertNotEqual(self.lem.semantic_key("малярный скотч"), self.lem.semantic_key("скотч для маляра"))
        self.assertEqual(self.lem.key("реле ел 12 м 15", profile="technical", compact_codes=True), "ел12 м15 реле")
        self.assertEqual(self.lem.key("кабель пв 12 м 220 в", profile="technical", compact_codes=True), "12 220 в кабель м пв")

        # 6. Preposed noun modifiers in inflect_phrase + bare steel & gen-plur governor disambiguation
        self.assertEqual(self.lem.inflect_phrase("блютуз колонка", case="nomn", number="plur"), ("блютуз колонки", True))
        self.assertEqual(self.lem.inflect_phrase("степ платформа", case="nomn", number="plur"), ("степ платформы", True))
        self.assertEqual(self.lem.inflect_phrase("блютуз-колонка", case="nomn", number="plur"), ("блютуз-колонки", True))
        self.assertEqual(self.lem.inflect_phrase("офис компании", case="nomn", number="plur"), ("офисы компании", True))
        self.assertEqual(self.lem.lemmatize("нержавеющей стали"), "нержавеющий сталь")
        self.assertEqual(self.lem.lemmatize("стали"), "стать")
        self.assertEqual(self.lem.lemmatize("продувочный пистолет с комплектом сопел"), "продувочный пистолет с комплект сопло")
        self.assertEqual(self.lem.lemmatize("он тихо сопел во сне"), "он тихо сопеть в сон")
        self.assertEqual(self.lem.lemmatize("после промывки пил воду"), "после промывка пить вода")
        self.assertEqual(self.lem.lemmatize("он после каждой такой промывки пил воду"), "он после каждый такой промывка пить вода")
        self.assertEqual(self.lem.lemmatize("после промывки сопел двигатель заработал"), "после промывка сопло двигатель заработать")
        self.assertEqual(self.lem.lemmatize("пара пил по дереву"), "пара пила по дерево")
        self.assertEqual(self.lem.lemmatize("он пару пил"), "он пара пить")
        self.assertEqual(self.lem.lemmatize("он без пары жил много лет"), "он без пара жить много год")
        self.assertEqual(self.lem.key("qrevo 5 л 2 фильтра", profile="technical", compact_codes=True), "2 5 qrevo л фильтр")
        self.assertEqual(self.lem.key("кабель пв 12 м 2 жилы", profile="technical", compact_codes=True), "12 2 жила кабель м пв")
        self.assertEqual(self.lem.agree_number(5, "штрих картины"), "5 штрихов картины")
        self.assertEqual(self.lem.agree_number(5, "селфи девушки"), "5 селфи девушки")

        # 7. Strict batch validation parity (native + fallback + C-ABI non-JSON whitespace)
        native = self.lem._native
        assert native is not None
        for use_v07 in (True, False):
            prev_flag = native._has_v07_batch
            native._has_v07_batch = use_v07
            try:
                for fn in (self.lem.analyze_batch, self.lem.word_candidates_batch, self.lem.adj_to_noun_batch):
                    self.assertEqual(fn(w for w in []), [])
                    with self.assertRaises(TypeError):
                        fn([None])  # type: ignore[list-item]
                    with self.assertRaises(TypeError):
                        fn([123])  # type: ignore[list-item]
                    with self.assertRaises(TypeError):
                        fn("слово")
                    with self.assertRaises(TypeError):
                        fn(None)  # type: ignore[arg-type]
                    with self.assertRaises(ValueError):
                        fn(["a\x00b"])
                    with self.assertRaises(UnicodeEncodeError):
                        fn(["\ud800"])
            finally:
                native._has_v07_batch = prev_flag

        # Direct C-ABI: reject empty 0-byte payload (matches WASM) and vertical tab '\x0b', accept '[]'
        import ctypes as _ct
        out_len = _ct.c_int(99)
        for sym in (
            native._lib.rulemma_analyze_batch,
            native._lib.rulemma_word_candidates_batch,
            native._lib.rulemma_adj_to_noun_batch,
        ):
            for bad_raw in (b"", b"\x0b[]"):
                out_len.value = 99
                ptr = sym(self.lem._handle, bad_raw, len(bad_raw), _ct.byref(out_len))
                self.assertFalse(ptr)
                self.assertEqual(out_len.value, 0)
            out_len.value = 0
            ok_ptr = sym(self.lem._handle, b"[]", 2, _ct.byref(out_len))
            self.assertTrue(ok_ptr)
            self.assertEqual(native._take_bytes_n(ok_ptr, int(out_len.value)), "[]")

    def test_v080_candidate_number_inflect_and_technical(self) -> None:
        info = self.lem.analyze("добавок")
        self.assertEqual(info["lemma"], "добавка")
        self.assertTrue(info["known"])
        cands = {(c["lemma"], c.get("gender", ""), c.get("number", "")) for c in info.get("candidates", [])}
        self.assertIn(("добавка", "femn", "plur"), cands)
        self.assertIn(("добавок", "masc", "sing"), cands)

        self.assertEqual(self.lem.agree_number(40, "добавок"), "40 добавок")
        self.assertEqual(self.lem.agree_number(40, "рядом"), "40 рядом")
        self.assertEqual(self.lem.agree_number(40, "утром"), "40 утром")
        self.assertEqual(self.lem.agree_number(40, "стал"), "40 стал")
        self.assertEqual(self.lem.inflect_phrase("компьютерный корпус", "nomn", "plur"), ("компьютерные корпуса", True))

        self.assertEqual(self.lem.word("биотин"), "биотин")
        self.assertEqual(self.lem.word("пребиотики"), "пребиотик")
        self.assertEqual(self.lem.word("пробиотики"), "пробиотик")
        self.assertEqual(self.lem.word("топики"), "топик")
        self.assertEqual(self.lem.word("мармеладыч"), "мармеладыч")
        self.assertEqual(self.lem.word("держу"), "держать")
        self.assertEqual(self.lem.word("молчу"), "молчать")
        self.assertEqual(self.lem.word("анимаций"), "анимация")
        self.assertEqual(self.lem.word("запеканий"), "запекание")
        self.assertEqual(self.lem.word("слёживания"), "слеживание")

        self.assertEqual(self.lem.lemma_key("интернет роутер"), "интернет роутер")
        self.assertEqual(self.lem.key("H&M джинсы"), "h&m джинсы")
        self.assertEqual(self.lem.key("айфон 15 б/у"), "15 айфон б/у")
        self.assertEqual(self.lem.key("айфон 15 б у"), "15 айфон б/у")
        self.assertEqual(self.lem.key("айфон 15 б.у."), "15 айфон б/у")
        self.assertEqual(self.lem.key("iphone 15 256 гб"), self.lem.key("iphone 15 256 gb"))
        self.assertEqual(self.lem.key("термос 1 л"), self.lem.key("термос 1 литр"))
        self.assertNotEqual(
            self.lem.key("золотая цепочка", bind_purpose_prep=True),
            self.lem.key("цепочка под золото", bind_purpose_prep=True),
        )
        self.assertEqual(self.lem.lemmatize("паста том ям"), "паста том ям")
        self.assertEqual(self.lem.lemmatize("в том числе"), "в тот число")
        self.assertEqual(self.lem.lemmatize("может ли повести блок"), "мочь ли повести блок")
        self.assertEqual(self.lem.lemmatize("начало повести было скучным"), "начало повесть быть скучный")
        self.assertEqual(self.lem.lemmatize("может, повести из сборника лучше"), "мочь повесть из сборник хороший")
        self.assertEqual(self.lem.lemmatize("в том, ямы ли это"), "в тот яма ли это")
        self.assertEqual(self.lem.key("H&amp;M джинсы"), "h&m джинсы")
        self.assertEqual(self.lem.key("2 литра", stopwords=["литр"]), "2")
        self.assertEqual(self.lem.key("2 литра", keep_words=["литр"]), "2 литр")
        self.assertEqual(self.lem.key("фильтр под, золото", bind_purpose_prep=True), "золото под фильтр")
        self.assertEqual(self.lem.inflect("стал", "gent", "plur", gender="femn"), ("стал", False))
        self.assertEqual(self.lem.inflect("стал", "gent", "plur", lemma="стать"), ("стал", False))
        ag = {(c["lemma"], c.get("number", "")) for c in self.lem.word_candidates("агнес")}
        self.assertIn(("агнес", "sing"), ag)
        self.assertIn(("агнеса", "plur"), ag)
        self.assertNotIn("б/у", [t["text"] for t in self.lem.tokenize_technical("попросил б у врача")])
        # Round 2 audit regressions (R2-2, R2-5..R2-10)
        self.assertEqual(self.lem.agree_number(2, "жила", lemma="жила"), "2 жилы")
        self.assertEqual(self.lem.agree_number(2, "став", lemma="став"), "2 става")
        self.assertEqual(self.lem.agree_number(2, "став", lemma="стать"), "2 став")
        self.assertEqual(self.lem.key("256gb", stopwords=["гб"]), "256")
        self.assertEqual(self.lem.key("256 GB", stopwords=["гб"]), "256")
        self.assertEqual(self.lem.key("256gb", stopwords=["gb"], keep_words=["гб"]), "256 гб")
        self.assertEqual(self.lem.key("256 GB", stopwords=["gb"], keep_words=["гб"]), "256 гб")
        self.assertNotIn("под_2x3", self.lem.key("фильтр под; 2х3", bind_purpose_prep=True))
        self.assertNotIn("б/у", [t["text"] for t in self.lem.tokenize_technical("спросил б. У врача")])
        self.assertNotIn("б/у", [t["text"] for t in self.lem.tokenize_technical("узнал б у врача")])
        self.assertNotIn("m&s", [t["text"] for t in self.lem.tokenize_technical("h&amp;m&amp;s")])
        self.assertEqual(self.lem.lemmatize("он мог повести детей"), "он мочь повести ребенок")

    def test_v081_feedback_fixes(self) -> None:
        # Short adjectives (ADJS) and non-noun inflection guard
        an_pl = self.lem.analyze("активны")
        self.assertEqual(an_pl["lemma"], "активный")
        self.assertEqual(an_pl["pos"], "ADJS")
        self.assertEqual(an_pl["number"], "plur")
        self.assertTrue(an_pl["known"] and an_pl["in_vocab"])

        an_sg = self.lem.analyze("активен")
        self.assertEqual(an_sg["lemma"], "активный")
        self.assertEqual(an_sg["pos"], "ADJS")
        self.assertEqual(an_sg["gender"], "masc")
        self.assertEqual(an_sg["number"], "sing")

        self.assertEqual(self.lem.agree_number(112, "активны"), "112 активны")
        self.assertEqual(self.lem.inflect("активны", "gent", "plur"), ("активны", False))
        self.assertNotEqual(self.lem.word("абсолютна"), "абсолютно")
        self.assertFalse(self.lem.analyze("основаны").get("pos") == "NOUN")

        # 1st/2nd person -овать verbs and -ую -> -ой NOUN guard
        self.assertEqual(self.lem.word("пробую"), "пробовать")
        self.assertEqual(self.lem.lemmatize("купил диагностический сканер пробую прошить"), "купить диагностический сканер пробовать прошить")
        self.assertNotEqual(self.lem.word("покую"), "покой")
        self.assertEqual(self.lem.word("пищевую"), "пищевой")
        self.assertEqual(self.lem.word("гнедую"), "гнедой")
        self.assertTrue(self.lem.analyze("гнедую")["in_vocab"])
        self.assertFalse(self.lem.analyze("делихую").get("in_vocab", False))
        self.assertFalse(self.lem.analyze("дерябую").get("in_vocab", False))
        self.assertFalse(self.lem.analyze("безпроводную").get("in_vocab", False))
        self.assertEqual(self.lem.word("затяжную"), "затяжной")
        self.assertEqual(self.lem.word("камешкова"), "камешково")
        self.assertEqual(self.lem.word("девяноста"), "девяносто")
        self.assertNotEqual(self.lem.word("быстра"), "быстро")

        # Fixd abbreviation FakeDictionary artifact guard
        self.assertEqual(self.lem.word("пвам"), "пвам")
        self.assertEqual(self.lem.lemmatize("провод автомобильный пвам"), "провод автомобильный пвам")

        # Cosmetic noun "мист" full masc paradigm
        an_m = self.lem.analyze("мистов")
        self.assertEqual(an_m["lemma"], "мист")
        self.assertEqual(an_m["pos"], "NOUN")
        self.assertEqual(an_m["gender"], "masc")
        self.assertEqual(an_m["number"], "plur")
        self.assertTrue(an_m["known"] and an_m["in_vocab"])
        self.assertEqual(self.lem.agree_number(5, "мист"), "5 мистов")

        # Indefinite pronouns (-то, -нибудь, -либо, кое-)
        for w, want in [
            ("какие-то", "какой-то"),
            ("какое-то", "какой-то"),
            ("какого-то", "какой-то"),
            ("чем-то", "что-то"),
            ("какие-нибудь", "какой-нибудь"),
            ("кого-либо", "кто-либо"),
            ("кое-какие", "кое-какой"),
        ]:
            an = self.lem.analyze(w)
            self.assertEqual(an["lemma"], want, w)
            self.assertTrue(an["known"] and an["in_vocab"], w)

    def test_v082_feedback_and_guards(self) -> None:
        # Full inanimate noun paradigms (флизелин, трансформер, botanical femn nouns)
        for w, want, gen in [
            ("флизелине", "флизелин", "masc"),
            ("флизелина", "флизелин", "masc"),
            ("флизелину", "флизелин", "masc"),
            ("трансформере", "трансформер", "masc"),
            ("трансформерами", "трансформер", "masc"),
            ("буддлеи", "буддлея", "femn"),
            ("катальпы", "катальпа", "femn"),
            ("кордилины", "кордилина", "femn"),
            ("пилеи", "пилея", "femn"),
            ("хойи", "хойя", "femn"),
        ]:
            an = self.lem.analyze(w)
            self.assertEqual(an["lemma"], want, w)
            self.assertEqual(an["pos"], "NOUN", w)
            self.assertEqual(an["gender"], gen, w)
            self.assertTrue(an["known"] and an["in_vocab"], w)
        self.assertEqual(self.lem.lemmatize("обои черные винил на флизелине"), "обои черный винил на флизелин")
        self.assertEqual(self.lem.word("хой"), "хой")
        self.assertEqual(self.lem.agree_number(5, "хойя"), "5 хой")

        # Systemic OOV feminine plural fixes
        for w, want in [
            ("фунчозы", "фунчоза"),
            ("фитостены", "фитостена"),
            ("приспособы", "приспособа"),
            ("кран-буксы", "кран-букса"),
            ("астильбы", "астильба"),
            ("диффенбахии", "диффенбахия"),
            ("стевии", "стевия"),
            ("тилапии", "тилапия"),
            ("калатеи", "калатея"),
            ("эхинацеи", "эхинацея"),
        ]:
            self.assertEqual(self.lem.word(w), want, w)

        # фата vs archaic фат (keeping alt candidate фат and standalone фат)
        for w in ("фаты", "фату", "фате", "фатам", "фатами", "фатах"):
            an = self.lem.analyze(w)
            self.assertEqual(an["lemma"], "фата", w)
            self.assertEqual(an["gender"], "femn", w)
        self.assertEqual(self.lem.word("фат"), "фат")
        self.assertIn("фат", [c["lemma"] for c in self.lem.analyze("фаты")["candidates"]])

        # Completed past short passive participles and core OpenCorpora lexicon
        for w, want, pos in [
            ("оснащена", "оснастить", "PRTS"),
            ("оснащено", "оснастить", "PRTS"),
            ("интегрирован", "интегрировать", "PRTS"),
            ("интегрирована", "интегрировать", "PRTS"),
            ("интегрировано", "интегрировать", "PRTS"),
            ("заодно", "заодно", "ADVB"),
            ("нововведений", "нововведение", "NOUN"),
            ("подхватили", "подхватить", "VERB"),
        ]:
            an = self.lem.analyze(w)
            self.assertEqual(an["lemma"], want, w)
            self.assertEqual(an["pos"], pos, w)
            self.assertTrue(an["known"] and an["in_vocab"], w)

        # Interfix compound guard on OOV feminine short passive participles
        for w in ("оптимизирована", "реализована", "модернизирована", "автоматизирована"):
            self.assertNotEqual(self.lem.analyze(w)["pos"], "NOUN", w)

        # Audit P1-1: ambiguous PRTS/ADJS homographs remain excluded from supplement_prts_past_forms
        self.assertNotEqual(self.lem.word("намерено"), "намерить")
        self.assertNotEqual(self.lem.word("обязано"), "обязать")
        self.assertNotEqual(self.lem.word("избран"), "избрать")
        self.assertNotEqual(self.lem.word("положены"), "положить")
        self.assertNotEqual(self.lem.word("принята"), "принять")

        # Audit P1-2: feminine lemma/gender/agree consistency
        for sg, pl, ag in (
            ("кран-букса", "кран-буксы", "5 кран-букс"),
            ("приспособа", "приспособы", "5 приспособ"),
            ("калимба", "калимбы", "5 калимб"),
            ("дицентра", "дицентры", "5 дицентр"),
            ("королла", "короллы", "5 королл"),
            ("амла", "амлы", "5 амл"),
            ("вейгела", "вейгелы", "5 вейгел"),
            ("рокла", "роклы", "5 рокл"),
            ("мория", "мории", "5 морий"),
            ("икея", "икеи", "5 икей"),
            ("калатея", "калатеи", "5 калатей"),
            ("эхинацея", "эхинацеи", "5 эхинацей"),
            ("питахайя", "питахайи", "5 питахай"),
            ("немофила", "немофилы", "5 немофил"),
            ("хамонера", "хамонеры", "5 хамонер"),
            ("цефалофора", "цефалофоры", "5 цефалофор"),
        ):
            for form in (sg, pl):
                an = self.lem.analyze(form)
                self.assertEqual(an["lemma"], sg, form)
                self.assertEqual(an["pos"], "NOUN", form)
                self.assertEqual(an["gender"], "femn", form)
                self.assertFalse(an.get("sgtm", False), form)
                self.assertEqual(self.lem.agree_number(5, form), ag, form)

    def test_v083_feedback_and_technical_keys(self) -> None:
        self.assertEqual(
            self.lem.lemmatize("средства для ухода за флисовой одеждой"),
            "средство для уход за флисовый одежда",
        )
        an_fl = self.lem.analyze("флисовой")
        self.assertEqual((an_fl["lemma"], an_fl["pos"], an_fl["known"]), ("флисовый", "ADJF", True))
        self.assertEqual(self.lem.agree_adjective("флисовый", "одежда"), ("флисовая", True))
        an_loc = self.lem.analyze("локально")
        self.assertEqual((an_loc["lemma"], an_loc["pos"], an_loc["known"]), ("локально", "ADVB", True))
        for w, want in (
            ("вареной", "вареный"),
            ("однотонной", "однотонный"),
            ("линзованной", "линзованный"),
            ("фундуковой", "фундуковый"),
            ("шампаневой", "шампаневый"),
            ("дыневой", "дыневый"),
            ("безремневой", "безремневый"),
            ("феруловой", "феруловый"),
            ("головой", "голова"),
            ("катаной", "катана"),
            ("чусовой", "чусовая"),
        ):
            self.assertEqual(self.lem.word(w), want, w)

        self.assertEqual(
            self.lem.lemmatize("подобрать краску для автомобиля по вин коду"),
            "подобрать краска для автомобиль по вин код",
        )
        self.assertEqual(self.lem.lemmatize("подбор по вин-коду"), "подбор по вин-код")
        self.assertEqual(self.lem.lemmatize("пробить по вин номеру"), "пробить по вин номер")
        self.assertEqual(self.lem.lemmatize("магазин вин"), "магазин вино")
        self.assertEqual(self.lem.lemmatize("красных вин, код 123"), "красный вино код 123")

        opts = dict(semantic=False, profile="technical", compact_codes=True, normalize_homoglyphs=True)
        for a, b, want in (
            ("Водонагреватели DEXP 80 литров", "Водонагреватель DEXP 80 л", "80 dexp водонагреватель л"),
            ("Розетка 16 ампер", "Розетки 16 А", "16 а розетка"),
            ("Аккумуляторные болгарки 21V", "Болгарка аккумуляторная 21 V", "21 v аккумуляторный болгарка"),
            ("Стульчики для кормления 3в1", "Стульчик 3 в 1 для кормления", "1 3 кормление стульчик"),
            ("7600XT видеокарта", "Видеокарты 7600 XT", "7600xt видеокарта"),
            ("rtx 4060 ti", "rtx 4060ti", "rtx4060ti"),
        ):
            self.assertEqual(self.lem.key(a, **opts), want, a)
            self.assertEqual(self.lem.key(b, **opts), want, b)

    def test_v084_neut_adj_idempotency_and_core_lexicon(self) -> None:
        self.assertEqual(
            self.lem.lemmatize("подушки кузова уаз буханка старого образца"),
            "подушка кузов уаз буханка старый образец",
        )
        self.assertEqual(
            self.lem.lemmatize("срок годности пластыря кордового холодного"),
            "срок годность пластырь кордовый холодный",
        )
        for w, want, alt in (
            ("старого", "старый", "старое"),
            ("холодного", "холодный", "холодное"),
            ("основном", "основной", "основное"),
        ):
            an = self.lem.analyze(w)
            self.assertEqual((an["lemma"], an["pos"], an["known"], an["in_vocab"]), (want, "ADJF", True, True), w)
            self.assertTrue(any(c["lemma"] == alt for c in an.get("candidates", [])), (w, an))
            self.assertEqual(self.lem.word(want), want, w)
        for w, want in (
            ("горячего", "горячий"),
            ("наружного", "наружный"),
            ("прошлого", "прошлый"),
            ("прочего", "прочий"),
            ("прошедшем", "прошедший"),
            ("сладкого", "сладкий"),
            ("среднего", "средний"),
            ("частного", "частный"),
            ("чужого", "чужой"),
            ("аргановым", "аргановый"),
            ("тефлоновым", "тефлоновый"),
            ("основная", "основной"),
            ("основный", "основной"),
            ("основного", "основной"),
            ("мороженого", "мороженое"),
            ("пирожного", "пирожное"),
            ("животного", "животное"),
            ("насекомого", "насекомое"),
            ("шампанского", "шампанское"),
            ("спиртного", "спиртное"),
            ("будущего", "будущее"),
            ("целого", "целое"),
            ("отрадном", "отрадное"),
            ("раменском", "раменское"),
        ):
            self.assertEqual(self.lem.word(w), want, w)
        an_mal = self.lem.analyze("малого")
        self.assertEqual((an_mal["lemma"], an_mal["pos"]), ("малый", "ADJF"))
        mal_cands = {(c["lemma"], c["pos"]) for c in an_mal.get("candidates", [])}
        self.assertTrue({("малый", "NOUN"), ("малое", "NOUN")}.issubset(mal_cands), an_mal)
        an_osn = self.lem.analyze("основный")
        self.assertEqual((an_osn["lemma"], an_osn["pos"], an_osn["source"], an_osn["in_vocab"]), ("основной", "ADJF", "dict", True))
        self.assertEqual(self.lem.inflect("основная", "datv", "sing", lemma="основный"), ("основной", True))
        for w in ("третьему", "третьими"):
            an = self.lem.analyze(w)
            self.assertEqual(
                (an["lemma"], an["pos"], an["source"], an["known"], an["in_vocab"]),
                ("третий", "ADJF", "dict", True, True),
                w,
            )
        for w in (
            "прогоняю", "прогоняешь", "прогоняет", "прогоняем", "прогоняете", "прогоняют",
            "прогонял", "прогоняла", "прогоняло", "прогоняли",
        ):
            an = self.lem.analyze(w)
            self.assertEqual(
                (an["lemma"], an["pos"], an["source"], an["known"], an["in_vocab"]),
                ("прогонять", "VERB", "dict", True, True),
                w,
            )

    def test_v085_oov_unknown_prefix_ii_fallback_yama_and_likhva(self) -> None:
        for w, want in (
            ("аглаонемы", "аглаонема"),
            ("алиссума", "алиссум"),
            ("алиссумы", "алиссум"),
            ("иксии", "иксия"),
            ("иксию", "иксия"),
            ("иксией", "иксия"),
            ("курии", "курия"),
            ("лории", "лория"),
            ("турии", "турия"),
            ("андрии", "андрий"),
            ("чарушина", "чарушин"),
            ("сутеева", "сутеев"),
            ("толкина", "толкин"),
            ("обручёва", "обручев"),
            ("шепелёва", "шепелев"),
            ("щёголева", "щеголев"),
            ("дамплинги", "дамплинг"),
            ("спининги", "спининг"),
            ("шинопроводов", "шинопровод"),
            ("ямахи", "ямаха"),
            ("шейвера", "шейвер"),
            ("шейверы", "шейвер"),
            ("эублефара", "эублефар"),
            ("эублефары", "эублефар"),
            ("глиттера", "глиттер"),
            ("глиттеры", "глиттер"),
            ("клампа", "кламп"),
            ("клампы", "кламп"),
            ("долмы", "долма"),
            ("теслы", "тесла"),
            ("амадина", "амадина"),
            ("аскона", "аскона"),
            ("мандала", "мандала"),
            ("робуста", "робуста"),
            ("прессформа", "прессформа"),
            ("мосавтошина", "мосавтошина"),
            ("ям", "яма"),
            ("ямах", "яма"),
            ("ямами", "яма"),
            ("ямам", "яма"),
            ("том-ямом", "том-ям"),
            ("том-ямы", "том-ям"),
            ("том-ямов", "том-ям"),
        ):
            got = self.lem.word(w)
            self.assertEqual(got, want, w)
            self.assertEqual(self.lem.word(got), got, f"idempotency {w} -> {got}")
        self.assertEqual(
            self.lem.lemma_key("Каустическая сода для выгребных ям"),
            self.lem.lemma_key("Каустическая сода для выгребной ямы"),
        )
        self.assertEqual(
            self.lem.lemma_key("Книги Чарушина для детей"),
            self.lem.lemma_key("Книги для детей Чарушин"),
        )
        self.assertEqual(self.lem.lemmatize("паста том ям"), "паста том ям")
        self.assertEqual(self.lem.lemmatize("суп том-ям"), "суп том-ям")
        self.assertEqual(self.lem.lemmatize("в том, ям много"), "в тот яма много")
        self.assertEqual(self.lem.lemmatize("в том. Ям много"), "в тот яма много")
        an_ty = self.lem.analyze("том-ям")
        self.assertEqual((an_ty["lemma"], an_ty["pos"], an_ty["gender"], an_ty["number"]), ("том-ям", "NOUN", "masc", "sing"))
        self.assertEqual(self.lem.inflect("том-ям", "gent", "sing"), ("том-яма", True))
        self.assertEqual(self.lem.inflect("том-ям", "ablt", "sing"), ("том-ямом", True))
        self.assertEqual(self.lem.agree_number(5, "том-ям"), "5 том-ямов")
        an_likh = self.lem.analyze("лихвой")
        self.assertEqual(
            (an_likh["lemma"], an_likh["pos"], an_likh["source"], an_likh["known"], an_likh["in_vocab"]),
            ("лихва", "NOUN", "dict", True, True),
        )
        # Parity & Fingerprint purity between RuLemma(overrides=...) [ExtraOverridesPath] and with_overrides(...) on том-ямы
        base_fp = self.lem.fingerprint(semantic=True)
        with tempfile.TemporaryDirectory() as td:
            ov_path = Path(td) / "yamy.tsv"
            ov_path.write_text("ямы\tсупы\n", encoding="utf-8")
            with RuLemma(overrides=ov_path) as by_opt, self.lem.with_overrides(ov_path) as by_layer:
                self.assertEqual(by_opt.word("ямы"), "супы")
                self.assertEqual(by_opt.word("том-ямы"), "том-супы")
                self.assertEqual(by_layer.word("том-ямы"), "том-супы")
                self.assertEqual(by_opt.fingerprint(semantic=True), by_layer.fingerprint(semantic=True))
                self.assertNotEqual(by_opt.fingerprint(semantic=True), base_fp)
            with self.lem.with_overrides_map({"ямы": "яма"}) as noop:
                self.assertEqual(noop.word("том-ямы"), "том-ям")
                self.assertEqual(noop.fingerprint(semantic=True), base_fp)
            with self.lem.with_overrides_map({"ям": "яма"}) as disable_ty:
                self.assertEqual(disable_ty.word("том-ямы"), "том-яма")
                self.assertNotEqual(disable_ty.fingerprint(semantic=True), base_fp)

    def test_batch_and_latency(self) -> None:
        batch = ["зимние кроссовки найк", "кроссовки на зиму найк", "спрей от комаров детский", "кофемашина хуавей"] * 2500
        t0 = time.perf_counter()
        keys = self.lem.semantic_keys(batch)
        dt = time.perf_counter() - t0
        self.assertEqual(len(keys), len(batch))
        self.assertEqual(keys[0], keys[1])
        self.assertLess(dt, 1.0, f"10k native batch took too long: {dt:.3f}s")


if __name__ == "__main__":
    unittest.main()
