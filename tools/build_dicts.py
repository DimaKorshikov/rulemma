"""Build clean, compact open-source dictionaries (.tsv.gz) for rulemma.

Inputs:
- raw_dicts/lemmas.json, adj_forms.json, types.json
- Optional --extra-words-tsv (frequency-ordered Russian words to enrich dictionary coverage,
  only plain Cyrillic/hyphen words — zero proprietary IDs or URLs)
- data/overrides.tsv (highest-priority human-editable overrides)

Applies principled linguistic fixes over pymorphy3 / OpenCorpora:
1. OOV hallucination guard: never turn unknown words into fake VERB/INFN/GRND/ADJS,
   fake Name/Surn/Geox, fake feminine genitive plural (+а/+я/+ин), or -и -> -ь.
2. Short-token & OpenCorpora artifact guards (v0.2.2):
   - Exhaustive allowlist for 2-letter Russian grammar forms (protects см, ок, ср, вв, ам, ат, ив, etc.);
   - Guard against fake Name plur,gent (+а/+я, e.g. шакл->шакла, лайн->лайна, айс->айса, лит->лита)
     and short Infr plur,gent (обж->обжа).
3. Known-word disambiguation: prefer inanimate NOUN,sing,nomn over Surn/Name/Geox,
   rare imperative VERB/GRND/ADJS, or low-margin genitive collisions while preserving
   real inflections (комаров->комар, зубов->зуб, газа->газ, белые->белый).
4. Full adjectival participles (PRTF, v0.2.2): map full participles to their masculine singular
   nominative adjectival form (увлажняющая->увлажняющий, утепленные->утепленный, встроенная->встроенный,
   оцинкованные->оцинкованный) instead of verb infinitives, and enrich adj_forms.tsv.gz with their
   masc/femn/neut/plur agreement paradigms while leaving verbs, PRTS, GRND, and nouns intact.
5. Adjective normalization & human overrides from data/overrides.tsv always win last.

Outputs in data/:
- data/lemmas.tsv.gz
- data/adj_forms.tsv.gz
- data/types.tsv.gz
- data/morph.tsv.gz        (v0.3: compact 32-bit grammatical tag bitmask per known wordform)
- data/alt_lemmas.tsv.gz   (v0.3: alternative (lemma, POS, cases) parses for homonymous forms)
- data/paradigms.tsv.gz    (v0.3: deduplicated suffix inflection paradigms for NOUN & ADJF/PRTF)
- data/build_report.json
"""
from __future__ import annotations

import argparse
import gzip
import json
import re
import sys
import time
from collections import Counter, defaultdict
from pathlib import Path

import pymorphy3

sys.path.insert(0, str(Path(__file__).resolve().parent))
import modern_ru_lexicon as modern_lex

ROOT = Path(__file__).resolve().parents[1]
RAW_DIR = ROOT / "raw_dicts"
DATA_DIR = ROOT / "data"

CYR_WORD_RE = re.compile(r"^[а-яё]{2,40}(?:-[а-яё]{2,25})?$")
CYR_OVERRIDE_RE = re.compile(r"^[а-яё]{1,40}(?:-[а-яё]{1,25})?$")
CONSONANTS = set("бвгджзйклмнпрстфхцчшщ")
VOWELS = set("аеёиоуыэюя")

# Exhaustive Russian 2-letter inflected grammar forms that legitimately map to another lemma.
# Any other 2-letter Cyrillic token (units, abbreviations, short words like см, ок, ср, вв, ам, ат, ив)
# stays untouched instead of triggering archaic OpenCorpora plur,gent or verb entries.
TWO_LETTER_GRAMMAR_ALLOW: dict[str, str] = {
    "во": "в",
    "со": "с",
    "ко": "к",
    "об": "о",
    "ее": "она",
    "её": "она",
    "ей": "она",
    "ею": "она",
    "им": "они",
    "их": "они",
    "та": "тот",
    "те": "тот",
    "ту": "тот",
    "ел": "есть",
    "ем": "есть",
    "чо": "что",
    "чё": "что",
    "шо": "что",
    "юн": "юный",
    "гг": "год",
}

REQUIRED_ADJ_FORMS: dict[str, str] = {
    "оцинкованный||plur": "оцинкованные",
    "орнаментированный||plur": "орнаментированные",
    "встраиваемый||plur": "встраиваемые",
    "оксидированный||plur": "оксидированные",
    "самолигирующий|masc|sing": "самолигирующий",
    "самолигирующий|femn|sing": "самолигирующая",
    "самолигирующий|neut|sing": "самолигирующее",
    "самолигирующий||plur": "самолигирующие",
}

# Normative stressed -ой adjectives that OpenCorpora / raw adj_forms default to archaic/homonymous -ый.
PREFER_OY_ADJS: dict[str, str] = {
    "беспроводный": "беспроводной",
    "складный": "складной",
    "переносный": "переносной",
    "навесный": "навесной",
    "запасный": "запасной",
    "накладный": "накладной",
    "заливный": "заливной",
    "разливный": "разливной",
    "отварный": "отварной",
    "духовый": "духовой",
    "роговый": "роговой",
    "крюковый": "крюковой",
    "моховый": "моховой",
    "козловый": "козловой",
    "дневный": "дневной",
    "губный": "губной",
}

# Common Russian base lemmas missing from raw product-only dumps so dictionary-verified
# suffix fallback can inflect all their oblique forms cleanly without bloating RAM.
CORE_EXTRA_WORDS: tuple[str, ...] = (
    "трудоустройство", "последующий", "утильсбор", "растаможка", "дальнейший",
    "оквэд", "высокооплачиваемый", "пошлина", "ввоз", "таможенный",
    "многодетный", "логист", "консультационный", "тестировщик", "автоаукцион",
    "сотрясение", "втроем", "ноотропный", "подливка", "панировочный",
    "шлепанец", "учредительный", "самолигирующий", "перекрашивать",
    "чешка", "колготки", "санки", "хлопья", "чипсы", "джоггер",
    "кофемашина", "мфу",
    # v0.4.2: Core SI / IT measurement units (CLDR Russian coverage)
    "миллисекунда", "микросекунда", "наносекунда",
    "килобайт", "мегабайт", "терабайт", "петабайт",
    "килобит", "мегабит", "терабит",
    "килогерц", "мегагерц", "гигагерц",
    "килокалория", "килоджоуль", "электронвольт",
    "дециметр", "нанометр", "пикометр",
    "микрограмм", "дальтон",
    "гигаватт", "мегаватт", "милливатт",
    "миллибар", "гектопаскаль", "килопаскаль", "мегапаскаль",
    "мегалитр", "гектолитр", "децилитр", "сантилитр", "бушель",
    "стерадиан", "беккерель", "зиверт", "вебер", "фарад", "тесла", "грей",
    # v0.4.2: General Russian words & verbs guarding against suffix-fallback false positives
    "деньги", "денег", "деньгам", "деньгами", "деньгах",
    "счастье", "счастья", "счастью", "счастьем",
    "азы", "якобы", "крайне", "вправе", "полтора", "полутора", "погибла", "самих",
    "горком", "отчим", "каление", "шалава", "асана", "мнемоника",
    "бабенка", "деревянка", "карга", "трефа", "парафраза", "абелия", "дина",
    "берите", "делайте", "кладем", "делим", "крутим", "наполним",
    "видите", "видим", "посмотрим", "посмотрите", "покажу", "расскажу",
    "начнем", "получилось", "получается", "допустим", "подписывайтесь",
    "нажимаем", "попробуем", "ставим",
    "поэтому", "соответственно", "кстати", "немножко", "собственно", "вполне", "причем", "ведь",
    "нашли", "пришли", "зашли", "пошли", "ушли", "вышли", "сошли", "нашла", "нашло",
    # v0.5.0: general Russian forms
    "перечень", "перечней",
    # v0.5.3: curated eval-corpus general-language words & forms
    "диспансеризация", "диспансеризации", "диспансеризацию", "диспансеризацией",
    "черкассы", "черкасс", "черкассам", "черкассами", "черкассах",
    "рыл", "орал",
    "абонирование", "абонировании", "абортарий", "абортарии", "абинский", "абинской",
    # v0.6.2: classic Russian е/ё verb homographs guaranteed in morph.tsv.gz
    "передохнем", "передохнете", "передохнешь", "передохнет", "узнаете",
    # v0.6.3: oblique plural forms of пара/пар, business/tech/education lexicon, unit forms, and core news/general verbs
    "парам", "парами", "парах",
    "фьючерс", "фьючерса", "фьючерсу", "фьючерсом", "фьючерсе", "фьючерсы", "фьючерсов",
    "фильтруемость", "фильтруемости",
    "воспитательный", "преподавательский", "аттестационный", "профориентационный",
    "налогоплательщик",
    "нита", "ниты", "нитов",
    "наперерез",
    "оспорить", "оспаривать", "подешеветь", "подорожать",
    "вложить", "доехать", "основать", "отозвать", "переделывать",
    "праздновать", "рвануть", "скакнуть", "покупаю", "достаю", "жарю",
    # v0.6.5: preserve nominative profession noun alongside гальваника
    "гальваник",
    # v0.7.0: frequent general-language participle/adverb/numeral forms from live feedback
    "произошедший", "произошедшего", "произошедшему", "произошедшим", "произошедшем",
    "произошедшая", "произошедшей", "произошедшую", "произошедшее",
    "произошедшие", "произошедших", "произошедшими",
    "вничью",
    "двести", "двухсот", "двумстам", "двумястами", "двухстах",
)

# Common Russian product types missing or lacking gender/number in raw types.json.
REQUIRED_TYPES: dict[str, tuple[str, str]] = {
    "кофемашина": ("femn", "sing"),
    "мфу": ("neut", "sing"),
    "машина": ("femn", "sing"),
    "стиральная машина": ("femn", "sing"),
    "посудомоечная машина": ("femn", "sing"),
    "сушильная машина": ("femn", "sing"),
    "швейная машина": ("femn", "sing"),
    "брекеты": ("", "plur"),
    "духи": ("", "plur"),
    "трусы": ("", "plur"),
    "носки": ("", "plur"),
    "колготки": ("", "plur"),
    "очки": ("", "plur"),
    "часы": ("", "plur"),
    "весы": ("", "plur"),
    "наушники": ("", "plur"),
    "щипцы": ("", "plur"),
    "бокорезы": ("", "plur"),
    "ходунки": ("", "plur"),
    "сланцы": ("", "plur"),
    "берцы": ("", "plur"),
    "угги": ("", "plur"),
    "лосины": ("", "plur"),
    "тайтсы": ("", "plur"),
    "дин-рейка": ("femn", "sing"),
    "втирка": ("femn", "sing"),
    "худи": ("neut", "sing"),
}

# Major Russian hyphenated cities & compound toponyms (all standard oblique cases) so Word()
# resolves them before splitting on '-' and never inflects indeclinable parts like "-на-дону".
COMPOUND_TOPONYM_FORMS: dict[str, str] = {
    # Ростов-на-Дону
    "ростов-на-дону": "ростов-на-дону",
    "ростова-на-дону": "ростов-на-дону",
    "ростову-на-дону": "ростов-на-дону",
    "ростовом-на-дону": "ростов-на-дону",
    "ростове-на-дону": "ростов-на-дону",
    # Комсомольск-на-Амуре
    "комсомольск-на-амуре": "комсомольск-на-амуре",
    "комсомольска-на-амуре": "комсомольск-на-амуре",
    "комсомольску-на-амуре": "комсомольск-на-амуре",
    "комсомольском-на-амуре": "комсомольск-на-амуре",
    "комсомольске-на-амуре": "комсомольск-на-амуре",
    # Южно-Сахалинск
    "южно-сахалинск": "южно-сахалинск",
    "южно-сахалинска": "южно-сахалинск",
    "южно-сахалинску": "южно-сахалинск",
    "южно-сахалинском": "южно-сахалинск",
    "южно-сахалинске": "южно-сахалинск",
    # Йошкар-Ола
    "йошкар-ола": "йошкар-ола",
    "йошкар-олы": "йошкар-ола",
    "йошкар-оле": "йошкар-ола",
    "йошкар-олу": "йошкар-ола",
    "йошкар-олой": "йошкар-ола",
    "йошкар-олою": "йошкар-ола",
    # Санкт-Петербург
    "санкт-петербург": "санкт-петербург",
    "санкт-петербурга": "санкт-петербург",
    "санкт-петербургу": "санкт-петербург",
    "санкт-петербургом": "санкт-петербург",
    "санкт-петербурге": "санкт-петербург",
    # Улан-Удэ
    "улан-удэ": "улан-удэ",
    # Орехово-Зуево
    "орехово-зуево": "орехово-зуево",
    "орехово-зуева": "орехово-зуево",
    "орехово-зуеву": "орехово-зуево",
    "орехово-зуевом": "орехово-зуево",
    "орехово-зуеве": "орехово-зуево",
    # Петропавловск-Камчатский
    "петропавловск-камчатский": "петропавловск-камчатский",
    "петропавловска-камчатского": "петропавловск-камчатский",
    "петропавловску-камчатскому": "петропавловск-камчатский",
    "петропавловском-камчатским": "петропавловск-камчатский",
    "петропавловске-камчатском": "петропавловск-камчатский",
    # Каменск-Уральский
    "каменск-уральский": "каменск-уральский",
    "каменска-уральского": "каменск-уральский",
    "каменску-уральскому": "каменск-уральский",
    "каменском-уральским": "каменск-уральский",
    "каменске-уральском": "каменск-уральский",
    # Каменск-Шахтинский
    "каменск-шахтинский": "каменск-шахтинский",
    "каменска-шахтинского": "каменск-шахтинский",
    "каменску-шахтинскому": "каменск-шахтинский",
    "каменском-шахтинским": "каменск-шахтинский",
    "каменске-шахтинском": "каменск-шахтинский",
    # Ленинск-Кузнецкий
    "ленинск-кузнецкий": "ленинск-кузнецкий",
    "ленинска-кузнецкого": "ленинск-кузнецкий",
    "ленинску-кузнецкому": "ленинск-кузнецкий",
    "ленинском-кузнецким": "ленинск-кузнецкий",
    "ленинске-кузнецком": "ленинск-кузнецкий",
    # Кирово-Чепецк
    "кирово-чепецк": "кирово-чепецк",
    "кирово-чепецка": "кирово-чепецк",
    "кирово-чепецку": "кирово-чепецк",
    "кирово-чепецком": "кирово-чепецк",
    "кирово-чепецке": "кирово-чепецк",
    # Переславль-Залесский
    "переславль-залесский": "переславль-залесский",
    "переславля-залесского": "переславль-залесский",
    "переславлю-залесскому": "переславль-залесский",
    "переславлем-залесским": "переславль-залесский",
    "переславле-залесском": "переславль-залесский",
    # Ханты-Мансийск
    "ханты-мансийск": "ханты-мансийск",
    "ханты-мансийска": "ханты-мансийск",
    "ханты-мансийску": "ханты-мансийск",
    "ханты-мансийском": "ханты-мансийск",
    "ханты-мансийске": "ханты-мансийск",
    # Горно-Алтайск
    "горно-алтайск": "горно-алтайск",
    "горно-алтайска": "горно-алтайск",
    "горно-алтайску": "горно-алтайск",
    "горно-алтайском": "горно-алтайск",
    "горно-алтайске": "горно-алтайск",
    # Наро-Фоминск
    "наро-фоминск": "наро-фоминск",
    "наро-фоминска": "наро-фоминск",
    "наро-фоминску": "наро-фоминск",
    "наро-фоминском": "наро-фоминск",
    "наро-фоминске": "наро-фоминск",
    # Славянск-на-Кубани
    "славянск-на-кубани": "славянск-на-кубани",
    "славянска-на-кубани": "славянск-на-кубани",
    "славянску-на-кубани": "славянск-на-кубани",
    "славянском-на-кубани": "славянск-на-кубани",
    "славянске-на-кубани": "славянск-на-кубани",
    # Гусь-Хрустальный
    "гусь-хрустальный": "гусь-хрустальный",
    "гуся-хрустального": "гусь-хрустальный",
    "гусю-хрустальному": "гусь-хрустальный",
    "гусем-хрустальным": "гусь-хрустальный",
    "гусе-хрустальном": "гусь-хрустальный",
    # Усть-Илимск
    "усть-илимск": "усть-илимск",
    "усть-илимска": "усть-илимск",
    "усть-илимску": "усть-илимск",
    "усть-илимском": "усть-илимск",
    "усть-илимске": "усть-илимск",
    # Соль-Илецк
    "соль-илецк": "соль-илецк",
    "соль-илецка": "соль-илецк",
    "соль-илецку": "соль-илецк",
    "соль-илецком": "соль-илецк",
    "соль-илецке": "соль-илецк",
    # Нарьян-Мар
    "нарьян-мар": "нарьян-мар",
    "нарьян-мара": "нарьян-мар",
    "нарьян-мару": "нарьян-мар",
    "нарьян-маром": "нарьян-мар",
    "нарьян-маре": "нарьян-мар",
    # Николаевск-на-Амуре
    "николаевск-на-амуре": "николаевск-на-амуре",
    "николаевска-на-амуре": "николаевск-на-амуре",
    "николаевску-на-амуре": "николаевск-на-амуре",
    "николаевском-на-амуре": "николаевск-на-амуре",
    "николаевске-на-амуре": "николаевск-на-амуре",
    # Камень-на-Оби
    "камень-на-оби": "камень-на-оби",
    "камня-на-оби": "камень-на-оби",
    "камню-на-оби": "камень-на-оби",
    "камнем-на-оби": "камень-на-оби",
    "камне-на-оби": "камень-на-оби",
    # Усть-Катав
    "усть-катав": "усть-катав",
    "усть-катава": "усть-катав",
    "усть-катаву": "усть-катав",
    "усть-катавом": "усть-катав",
    "усть-катаве": "усть-катав",
    # Усть-Кут
    "усть-кут": "усть-кут",
    "усть-кута": "усть-кут",
    "усть-куту": "усть-кут",
    "усть-кутом": "усть-кут",
    "усть-куте": "усть-кут",
    # Усть-Лабинск
    "усть-лабинск": "усть-лабинск",
    "усть-лабинска": "усть-лабинск",
    "усть-лабинску": "усть-лабинск",
    "усть-лабинском": "усть-лабинск",
    "усть-лабинске": "усть-лабинск",
    # Усть-Джегута
    "усть-джегута": "усть-джегута",
    "усть-джегуты": "усть-джегута",
    "усть-джегуте": "усть-джегута",
    "усть-джегуту": "усть-джегута",
    "усть-джегутой": "усть-джегута",
    # Гаврилов-Ям
    "гаврилов-ям": "гаврилов-ям",
    "гаврилов-яма": "гаврилов-ям",
    "гаврилов-яму": "гаврилов-ям",
    "гаврилов-ямом": "гаврилов-ям",
    "гаврилов-яме": "гаврилов-ям",
    # Южно-Сухокумск
    "южно-сухокумск": "южно-сухокумск",
    "южно-сухокумска": "южно-сухокумск",
    "южно-сухокумску": "южно-сухокумск",
    "южно-сухокумском": "южно-сухокумск",
    "южно-сухокумске": "южно-сухокумск",
    # Александровск-Сахалинский
    "александровск-сахалинский": "александровск-сахалинский",
    "александровска-сахалинского": "александровск-сахалинский",
    "александровску-сахалинскому": "александровск-сахалинский",
    "александровском-сахалинским": "александровск-сахалинский",
    "александровске-сахалинском": "александровск-сахалинский",
    # Петровск-Забайкальский
    "петровск-забайкальский": "петровск-забайкальский",
    "петровска-забайкальского": "петровск-забайкальский",
    "петровску-забайкальскому": "петровск-забайкальский",
    "петровском-забайкальским": "петровск-забайкальский",
    "петровске-забайкальском": "петровск-забайкальский",
    # Анжеро-Судженск
    "анжеро-судженск": "анжеро-судженск",
    "анжеро-судженска": "анжеро-судженск",
    "анжеро-судженску": "анжеро-судженск",
    "анжеро-судженском": "анжеро-судженск",
    "анжеро-судженске": "анжеро-судженск",
    # Железногорск-Илимский
    "железногорск-илимский": "железногорск-илимский",
    "железногорска-илимского": "железногорск-илимский",
    "железногорску-илимскому": "железногорск-илимский",
    "железногорском-илимским": "железногорск-илимский",
    "железногорске-илимском": "железногорск-илимский",
    # Спас-Деменск
    "спас-деменск": "спас-деменск",
    "спас-деменска": "спас-деменск",
    "спас-деменску": "спас-деменск",
    "спас-деменском": "спас-деменск",
    "спас-деменске": "спас-деменск",
    # Спас-Клепики
    "спас-клепики": "спас-клепики",
    "спас-клепиков": "спас-клепики",
    "спас-клепикам": "спас-клепики",
    "спас-клепиками": "спас-клепики",
    "спас-клепиках": "спас-клепики",
    # Северо-Курильск
    "северо-курильск": "северо-курильск",
    "северо-курильска": "северо-курильск",
    "северо-курильску": "северо-курильск",
    "северо-курильском": "северо-курильск",
    "северо-курильске": "северо-курильск",
    # v0.4.2: Major Russian & world hyphenated cities audited against news geography
    # Усть-Луга
    "усть-луга": "усть-луга",
    "усть-луги": "усть-луга",
    "усть-луге": "усть-луга",
    "усть-лугу": "усть-луга",
    "усть-лугой": "усть-луга",
    # Усолье-Сибирское
    "усолье-сибирское": "усолье-сибирское",
    "усолья-сибирского": "усолье-сибирское",
    "усолью-сибирскому": "усолье-сибирское",
    "усольем-сибирским": "усолье-сибирское",
    "усолье-сибирском": "усолье-сибирское",
    # Южно-Курильск
    "южно-курильск": "южно-курильск",
    "южно-курильска": "южно-курильск",
    "южно-курильску": "южно-курильск",
    "южно-курильском": "южно-курильск",
    "южно-курильске": "южно-курильск",
    # Ново-Огарево
    "ново-огарево": "ново-огарево",
    "ново-огарева": "ново-огарево",
    "ново-огареву": "ново-огарево",
    "ново-огаревом": "ново-огарево",
    "ново-огареве": "ново-огарево",
    # Ново-Переделкино
    "ново-переделкино": "ново-переделкино",
    "ново-переделкина": "ново-переделкино",
    "ново-переделкину": "ново-переделкино",
    "ново-переделкином": "ново-переделкино",
    "ново-переделкине": "ново-переделкино",
    # Мари-Турек
    "мари-турек": "мари-турек",
    "мари-турека": "мари-турек",
    "мари-туреку": "мари-турек",
    "мари-туреком": "мари-турек",
    "мари-туреке": "мари-турек",
    # Тарко-Сале (indeclinable)
    "тарко-сале": "тарко-сале",
    # Сан-Паулу (indeclinable)
    "сан-паулу": "сан-паулу",
    # Сен-Тропе (indeclinable)
    "сен-тропе": "сен-тропе",
    # Санта-Фе (indeclinable)
    "санта-фе": "санта-фе",
    # Нови-Сад
    "нови-сад": "нови-сад",
    "нови-сада": "нови-сад",
    "нови-саду": "нови-сад",
    "нови-садом": "нови-сад",
    "нови-саде": "нови-сад",
    # Франкфурт-на-Майне
    "франкфурт-на-майне": "франкфурт-на-майне",
    "франкфурта-на-майне": "франкфурт-на-майне",
    "франкфурту-на-майне": "франкфурт-на-майне",
    "франкфуртом-на-майне": "франкфурт-на-майне",
    "франкфурте-на-майне": "франкфурт-на-майне",
    # Дар-эс-Салам
    "дар-эс-салам": "дар-эс-салам",
    "дар-эс-салама": "дар-эс-салам",
    "дар-эс-саламу": "дар-эс-салам",
    "дар-эс-саламом": "дар-эс-салам",
    "дар-эс-саламе": "дар-эс-салам",
    # Санта-Барбара
    "санта-барбара": "санта-барбара",
    "санта-барбары": "санта-барбара",
    "санта-барбаре": "санта-барбара",
    "санта-барбару": "санта-барбара",
    "санта-барбарой": "санта-барбара",
    # Санта-Крус
    "санта-крус": "санта-крус",
    "санта-круса": "санта-крус",
    "санта-крусу": "санта-крус",
    "санта-крусом": "санта-крус",
    "санта-крусе": "санта-крус",
    # Шарм-эш-Шейх
    "шарм-эш-шейх": "шарм-эш-шейх",
    "шарм-эш-шейха": "шарм-эш-шейх",
    "шарм-эш-шейху": "шарм-эш-шейх",
    "шарм-эш-шейхом": "шарм-эш-шейх",
    "шарм-эш-шейхе": "шарм-эш-шейх",
}

COMMON_VERB_ALLOW = {
    "купить", "покупать", "заказать", "выбрать", "смотреть", "посмотреть", "скачать",
    "установить", "подключить", "настроить", "починить", "заменить", "снять", "надеть",
    "продать", "сдать", "открыть", "закрыть", "включить", "выключить", "помыть", "стирать",
    "сушить", "гладить", "варить", "жарить", "печь", "резать", "пилить", "сверлить",
    "красить", "клеить", "шить", "вязать", "читать", "писать", "играть", "бегать", "носить",
    "лечить", "мазать", "пить", "есть", "спать", "гулять", "ехать", "лететь", "плыть",
    "сравнить", "проверить", "узнать", "найти", "подобрать", "рассчитать", "подарить",
    "работает", "работать", "включается", "включаться", "заряжается", "заряжаться",
}


def norm_yo(s: str) -> str:
    return s.replace("ё", "е").replace("Ё", "Е")


def is_in_opencorpora(parse) -> bool:
    """True ONLY when every method in the parse stack is a real dictionary lookup (never UnknownPrefix/FakeDictionary)."""
    return bool(parse.methods_stack) and all(
        m[0].__class__.__name__ in ("DictionaryAnalyzer", "KnownPrefixAnalyzer")
        for m in parse.methods_stack
    )


def has_pure_dict_parse(parse) -> bool:
    return bool(parse.methods_stack) and all(
        m[0].__class__.__name__ == "DictionaryAnalyzer" for m in parse.methods_stack
    )


def load_overrides(path: Path) -> dict[str, str]:
    ov: dict[str, str] = {}
    if not path.exists():
        return ov
    for line in path.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        parts = line.split("\t")
        if len(parts) >= 2:
            w = parts[0].strip().lower()
            l = norm_yo(parts[1].strip().lower())
            if w and l:
                ov[w] = l
                wn = norm_yo(w)
                if wn != w:
                    ov[wn] = l
    return ov


def collect_prtf_adj_forms(parse, lemma_norm: str, extra_adj_forms: dict[str, str]) -> None:
    """Populate masc/femn/neut/plur agreement forms for an adjectival participle (PRTF)."""
    specs = (
        ("masc|sing", {"masc", "sing", "nomn"}),
        ("femn|sing", {"femn", "sing", "nomn"}),
        ("neut|sing", {"neut", "sing", "nomn"}),
        ("|plur", {"plur", "nomn"}),
    )
    for suffix, grams in specs:
        key = f"{lemma_norm}|{suffix}"
        if key in extra_adj_forms:
            continue
        inf = parse.inflect(grams)
        if inf and inf.word:
            extra_adj_forms[key] = inf.word.lower()


def smart_lemmatize(
    word: str,
    morph: pymorphy3.MorphAnalyzer,
    adj_form_to_lemmas: dict[str, set[str]],
    extra_adj_forms: dict[str, str],
    stats: Counter,
) -> str:
    w = word.lower()
    wn = norm_yo(w)

    # Rule 0: Single-letter & 2-letter allowlist guard
    if len(wn) == 1:
        stats["guard_1_char"] += 1
        return wn
    if len(wn) == 2:
        if w in TWO_LETTER_GRAMMAR_ALLOW:
            stats["allow_2_char"] += 1
            return TWO_LETTER_GRAMMAR_ALLOW[w]
        stats["guard_2_char"] += 1
        return wn

    # Rule 3: Adjective forms from curated adj_forms.json ONLY when word actually parses as ADJF/PRTF
    # and is NOT primarily a common nominative inanimate noun (prevents сад->садов, град->градов, запад->западов, мороженое->мороженый!)
    adj_cands = adj_form_to_lemmas.get(w) or adj_form_to_lemmas.get(wn)
    parses = morph.parse(w)
    if adj_cands and parses:
        top0 = parses[0]
        is_common_noun = (
            has_pure_dict_parse(top0)
            and top0.tag.POS == "NOUN"
            and "inan" in top0.tag
            and "nomn" in top0.tag
            and not any(g in top0.tag for g in ("Surn", "Name", "Patr", "Geox"))
            and top0.score >= 0.35
        )
        if not is_common_noun:
            for p in parses:
                if p.tag.POS in ("ADJF", "PRTF") and p.score >= 0.08:
                    nf = norm_yo(p.normal_form)
                    if nf in adj_cands:
                        stats["rule_adj_form"] += 1
                        return nf
                    if p.tag.POS == "PRTF":
                        inf = p.inflect({"masc", "sing", "nomn"})
                        if inf and norm_yo(inf.word) in adj_cands:
                            stats["rule_adj_form"] += 1
                            return norm_yo(inf.word)

    if not parses:
        return wn

    top = parses[0]
    top_nf = norm_yo(top.normal_form)
    top_known = is_in_opencorpora(top)

    # Rule 4 (v0.2.2): Full adjectival participles (PRTF) -> masculine singular nominative form
    # (e.g. увлажняющая->увлажняющий, утепленные->утепленный, встроенная->встроенный, оцинкованные->оцинкованный).
    # Leaves verbs (VERB/INFN), short participles (PRTS), gerunds (GRND), and common nouns untouched.
    if top_known and top.tag.POS == "PRTF":
        has_strong_noun = any(
            is_in_opencorpora(p)
            and p.tag.POS == "NOUN"
            and "nomn" in p.tag
            and not any(g in p.tag for g in ("Surn", "Name", "Patr", "Geox"))
            and p.score >= 0.25
            for p in parses
        )
        if not has_strong_noun:
            inf = top.inflect({"masc", "sing", "nomn"})
            if inf and inf.word:
                prtf_lemma = norm_yo(inf.word.lower())
                collect_prtf_adj_forms(top, prtf_lemma, extra_adj_forms)
                stats["fix_prtf_to_adj"] += 1
                return prtf_lemma

    # If top parse already equals word, keep it — EXCEPT when top is a tied Surn (-ов/-ев)
    # colliding with a real common NOUN genitive plural (e.g. рубцов->рубец, усов->ус, горшков->горшок, рогов->рог).
    if top_nf == wn and not (top_known and "Surn" in top.tag and top.score <= 0.55):
        stats["identity"] += 1
        return wn

    # Rule 0.9 (v0.4.4): Guard against pymorphy3 prefix-analyzer suppletive-tail hallucinations
    # (both UnknownPrefixAnalyzer and KnownPrefixAnalyzer, e.g. микролет->микрогод, флет->фгод,
    # таблет->табгод, аутлет->аутгод, жиллет->жилгод, шевролет->шеврогод, фиолет->фиогод,
    # нашелучше->нашехороший, бессел->бессесть, панела->панесть). Never affects pure DictionaryAnalyzer words.
    if not has_pure_dict_parse(top):
        for sw, sl in (
            ("лет", "год"),
            ("лучше", "хороший"),
            ("хуже", "плохой"),
            ("людей", "человек"),
            ("людьми", "человек"),
            ("людям", "человек"),
            ("людях", "человек"),
            ("детей", "ребенок"),
            ("детям", "ребенок"),
            ("детьми", "ребенок"),
            ("детях", "ребенок"),
            ("меньше", "маленький"),
            ("больше", "большой"),
            ("велика", "большой"),
            ("сел", "сесть"),
            ("ела", "есть"),
        ):
            min_pref = 1 if sw == "лет" else 2
            if len(wn) >= len(sw) + min_pref and wn.endswith(sw) and top_nf.endswith(sl):
                if wn[:-len(sw)] == top_nf[:-len(sl)]:
                    stats["fix_oov_suppletive_tail"] += 1
                    return wn
        # v0.5.0: Also catch oblique plural/case forms of *-лет words hallucinated as *-год
        # (e.g. пеллетах->пелгод, каллетах->калгод, роллетами->ролгод).
        if len(top_nf) >= 4 and top_nf.endswith("год") and wn.startswith(top_nf[:-3] + "лет"):
            stats["fix_oov_suppletive_tail"] += 1
            return wn
        # v0.5.0: Guard against fake feminine Name (-а) hallucinated on non-dictionary -овой/-евой/-ной adjectives
        # (e.g. семенной->семенна, нитевой->нитева, ветвевой->ветвева, липоевой->липоева, койевой->койева).
        if (
            wn.endswith(("овой", "евой", "ной"))
            and len(wn) >= 6
            and top_nf == wn[:-2] + "а"
            and "Name" in top.tag
        ):
            stats["fix_oov_fake_femn_name"] += 1
            return wn

    # Rule 1: OOV Predictor Guards (not pure DictionaryAnalyzer / KnownPrefixAnalyzer!)
    if not top_known:
        # 1a. Archaic pre-1918 feminine plural -ыя/-ия hallucination for -ый/-ий adjectives
        if wn.endswith(("ый", "ий", "ой")) and top_nf.endswith(("ыя", "ия")):
            stats["fix_oov_archaic_adj"] += 1
            return wn
        if wn.endswith(("ые", "ие")) and top_nf.endswith(("ыя", "ия")):
            stats["fix_oov_archaic_adj"] += 1
            return wn[:-2] + ("ый" if wn.endswith("ые") else "ий")

        # 1b. Never hallucinate verbs/participles/short-adjs/gerunds for unknown words
        if top.tag.POS in ("VERB", "INFN", "GRND", "PRTF", "PRTS", "ADJS"):
            stats["fix_oov_verb_adjs"] += 1
            return wn

        # 1c. Never hallucinate fake Name/Surn/Patr/Geox nominative/genitive shifts
        if any(g in top.tag for g in ("Name", "Surn", "Patr", "Geox")):
            if top_nf == wn + "а" or top_nf == wn + "я" or (wn.endswith("а") and top_nf == wn[:-1]):
                stats["fix_oov_propn"] += 1
                return wn

        # 1d. Never hallucinate genitive plural adding -а/-я/-о/-ин, fleeting-vowel femn -а, -и -> -ь, or stripping -а
        if "gent" in top.tag or "plur" in top.tag:
            if wn[-1] in (CONSONANTS | {"ь"}) and (
                top_nf == wn + "а"
                or top_nf == wn + "я"
                or top_nf == wn + "о"
                or top_nf == wn + "ин"
                or ("femn" in top.tag and top_nf.endswith(("а", "я")) and len(wn) >= 4)
            ):
                stats["fix_oov_fake_femn_gent"] += 1
                return wn
            if wn[-1] in ("о", "у", "э", "ю"):
                stats["fix_oov_indecl"] += 1
                return wn
            if wn.endswith("и") and top_nf.endswith("ь"):
                stats["fix_oov_indecl"] += 1
                return wn
            if wn.endswith("а") and len(wn) >= 4 and top_nf == wn[:-1]:
                stats["fix_oov_strip_a"] += 1
                return wn

        # 1e. OOV ending in -о/-у/-э/-ю should stay as-is; also block +о on any consonant-final OOV
        if wn[-1] in ("о", "у", "э", "ю"):
            stats["fix_oov_indecl"] += 1
            return wn
        if top_nf == wn + "о" and wn[-1] in (CONSONANTS | {"ь"}):
            stats["fix_oov_fake_add_o"] += 1
            return wn

        # 1f. Preserve OOV -ье spellings (бюстье, картье, гарнье, котосчастье) instead of archaic -ие
        if wn.endswith("ье") and top_nf == wn[:-2] + "ие":
            stats["fix_oov_nye_spelling"] += 1
            return wn

        # 1g. Guard against fake -я -> -й (азийская->азийскай, юнландия->юнландий, карнавалия->карнавалий)
        if wn.endswith(("ская", "цкая")) and top_nf == wn[:-1] + "й":
            stats["fix_oov_ya_to_y"] += 1
            return wn[:-2] + "ий"
        if wn.endswith(("ия", "ея", "ая", "оя", "уя")) and top_nf == wn[:-1] + "й":
            stats["fix_oov_ya_to_y"] += 1
            return wn

        # 1h. Guard against fake consonant+и -> -я (айвори->айворя, тиксфли->тиксфля, активити->активитя),
        #     while keeping productive -ии -> -ия (алоказии->алоказия, альстремерии->альстремерия).
        if wn.endswith("и") and not wn.endswith("ии") and top_nf == wn[:-1] + "я":
            stats["fix_oov_i_to_ya"] += 1
            return wn

        # 1i. v0.6.1: Guard against OOV hallucinations *-псы/*-пса/*-псов -> *-пес
        #     (грипса/грипсы->грипес, типса/типсы->типес, дропсах->дропес, клипсов->клипес)
        #     and *-ята -> *-енок (пиньята->пиньенок, арабьята->арабьенок).
        if (
            top_nf.endswith("пес")
            and top_nf not in ("пес", "лопес")
            and not top_nf.endswith(("герпес", "робопес"))
            and wn.startswith(top_nf[:-3] + "пс")
        ):
            stats["fix_oov_psy_yata"] += 1
            return wn
        if wn.endswith("ята") and top_nf.endswith("енок") and wn[:-3] == top_nf[:-4]:
            stats["fix_oov_psy_yata"] += 1
            return wn

        # 1i. Guard against fake instrumental -ом stripping on compound -дом/-лом/-ком/-пром/-дром/-атом/-хром/-стром
        #     (агродом->агрод, аллергодом->аллергод, вилсаком->вилсак, гайколом->гайкол, бергстром->бергстр).
        if wn.endswith(("дом", "лом", "ком", "пром", "дром", "атом", "хром", "стром")) and top_nf == wn[:-2]:
            if not any(is_in_opencorpora(p) for p in morph.parse(top_nf)):
                stats["fix_oov_compound_om"] += 1
                return wn

        # 1j (v0.5.0). Never truncate a 4+-letter OOV word to a <=2-letter invented stem
        #     (e.g. сеам->се, теам->те, ноах->но, мпом->мп, фгом->фг).
        if len(wn) >= 4 and len(top_nf) <= 2:
            stats["fix_oov_short_trunc"] += 1
            return wn

        stats["oov_regular_inflect"] += 1
        return top_nf

    # Rule 2: Known OpenCorpora Word Disambiguation
    # 2.0a (v0.2.2): Guard against fake given-name plur,gent (+а/+я) & short Name oblique collisions
    # (e.g. шакл->шакла, лайн->лайна, айс->айса, лит->лита, рип->рипа, тай->тая, изи->изя, абрамов->абрам).
    if "Name" in top.tag and (
        ("plur" in top.tag and "gent" in top.tag)
        or (len(wn) <= 3 and "nomn" not in top.tag)
    ):
        alt_inan = [
            p for p in parses
            if is_in_opencorpora(p)
            and p.tag.POS == "NOUN"
            and "inan" in p.tag
            and not any(g in p.tag for g in ("Name", "Surn", "Patr", "Geox"))
            and p.score >= 0.15
        ]
        stats["fix_known_name_plur_gent"] += 1
        if alt_inan:
            alt_nfs = [norm_yo(p.normal_form) for p in alt_inan]
            if wn in alt_nfs:
                return wn
            if top_nf in alt_nfs:
                return top_nf
            cand = alt_nfs[0]
            if cand not in (wn + "ы", wn + "и", wn + "а", wn + "я"):
                return cand
        return wn

    # 2.0b (v0.2.2): Short colloquial/archaic Infr plur,gent (e.g. обж->обжа, сот->сотня)
    if len(wn) <= 3 and "Infr" in top.tag and "plur" in top.tag and "gent" in top.tag:
        stats["fix_known_short_infr"] += 1
        return wn

    # 2.0c (v0.5.0): Colloquial/archaic V-ej comparative (перечней->перечный) loses to real NOUN,inan,plur,gent (перечень)
    if top.tag.POS == "COMP" and "V-ej" in top.tag:
        alt_noun = [
            p for p in parses
            if has_pure_dict_parse(p)
            and p.tag.POS == "NOUN"
            and "inan" in p.tag
            and "plur" in p.tag
            and "gent" in p.tag
            and p.score >= 0.35
        ]
        if alt_noun:
            stats["fix_comp_vej_vs_noun"] += 1
            return norm_yo(alt_noun[0].normal_form)

    # Keep high-confidence full adjectives as adjectives (детская->детский, красная->красный)
    if top.tag.POS == "ADJF" and top.score >= 0.35:
        stats["known_adj"] += 1
        return top_nf

    # Check if word itself has a clean inanimate NOUN,sing,nomn dictionary parse
    nom_inan = [
        p for p in parses
        if is_in_opencorpora(p)
        and p.tag.POS == "NOUN"
        and "inan" in p.tag
        and "sing" in p.tag
        and "nomn" in p.tag
        and not any(g in p.tag for g in ("Surn", "Name", "Patr", "Geox"))
        and norm_yo(p.normal_form) == wn
    ]
    if nom_inan:
        best_nom = nom_inan[0]
        # 2a. Inanimate nominative noun beats Surn/Name/Patr/Geox (майка->майк, планка->планк, астра->астр, туя->туй)
        if any(g in top.tag for g in ("Surn", "Name", "Patr", "Geox")) and best_nom.score >= 0.05:
            stats["fix_known_vs_propn"] += 1
            return wn
        # 2b. Inanimate nominative noun beats rare VERB/GRND/ADJS/NPRO (спрей->спреть, петля->петлить, поло->полый, сип->сипнуть)
        if top.tag.POS in ("VERB", "GRND", "ADJS", "NPRO") and wn not in COMMON_VERB_ALLOW and best_nom.score >= 0.05:
            stats["fix_known_vs_verb_adjs"] += 1
            return wn
        # 2c. Inanimate nominative noun beats genitive collision when nomn has solid probability (математика, кружка, гарнитур, душ, калина)
        if "gent" in top.tag and best_nom.score >= 0.12 and top.score <= 0.75:
            if not (top.score >= 0.65 and "masc" in top.tag and "inan" in top.tag and "sing" in top.tag):
                stats["fix_known_vs_gent"] += 1
                return wn

    # Preserve -ье spelling variants for both nominative and oblique forms when -ье is attested in OpenCorpora
    # (печенье/печенья, варенье/варенья/вареньем, счастье/счастья/счастью, веселья, воскресеньем, сиденье, платье)
    if wn.endswith(("нье", "тье", "лье", "дье", "вье", "жье", "чье")) and top_nf == wn[:-2] + "ие":
        stats["fix_nye_spelling"] += 1
        return wn
    if top_nf.endswith("ие") and len(top_nf) >= 5 and wn.startswith(top_nf[:-2] + "ь"):
        alt_ye = top_nf[:-2] + "ье"
        if any(is_in_opencorpora(p) and p.tag.POS == "NOUN" for p in morph.parse(alt_ye)):
            stats["fix_nye_spelling"] += 1
            return alt_ye

    # 2g (v0.4.2): Prefer indicative VERB over tied imperative VERB (нашли->найти not наслать,
    # пришли->прийти not прислать, зашли->зайти not заслать, пошли->пойти not послать).
    if top.tag.POS == "VERB" and "impr" in top.tag:
        indc_verbs = [
            p for p in parses
            if is_in_opencorpora(p)
            and p.tag.POS == "VERB"
            and "indc" in p.tag
            and p.score >= top.score * 0.85
        ]
        if indc_verbs:
            stats["fix_known_impr_vs_indc"] += 1
            return norm_yo(indc_verbs[0].normal_form)

    # Rules 2d / 2e / 2f (v0.2.2, ANY word length): oblique/plural common NOUN vs ADJS, VERB(impr)/GRND, and PropN
    common_nouns = [
        p for p in parses
        if is_in_opencorpora(p)
        and p.tag.POS == "NOUN"
        and not any(g in p.tag for g in ("Name", "Surn", "Patr", "Geox", "Infr", "Arch"))
        and norm_yo(p.normal_form) != top_nf
    ]
    if common_nouns:
        bn = common_nouns[0]
        bn_nf = norm_yo(bn.normal_form)
        # 2d. Short adjective ADJS vs common NOUN at tied/near-tied score
        # (e.g. ковров->ковер, шлангов->шланг, румяна->румяна, саженцев->саженец, тортов->торт, чаем->чай, мяты->мята)
        if top.tag.POS == "ADJS" and bn.score >= top.score * 0.85:
            if not ("Pltm" in bn.tag and bn_nf != wn):
                stats["fix_known_adjs_vs_noun"] += 1
                return bn_nf
        # 2e. Rare imperative VERB or gerund GRND vs common NOUN at tied/near-tied score
        # (e.g. мочи->моча, сколов->скол, голубей->голубь, лишая->лишай, тли->тля, вшей->вошь, щелочи->щелочь, слесарь->слесарь)
        if (
            ((top.tag.POS == "VERB" and "impr" in top.tag) or top.tag.POS == "GRND")
            and wn not in COMMON_VERB_ALLOW
            and bn.score >= top.score * 0.85
        ):
            stats["fix_known_impr_grnd_vs_noun"] += 1
            return bn_nf
        # 2f. Oblique Name/Surn/Patr/Geox (never Fixd) or tied Surn(-ов/-ев) vs common NOUN
        # (e.g. саморезы->саморез, цветами->цвет, альфу->альфа, турбину->турбина, свинины->свинина,
        #  рубцов->рубец, горшков->горшок, ульи->улей, газе->газ, косу->коса, пиле->пила, тую->туя)
        if (
            any(g in top.tag for g in ("Name", "Surn", "Patr", "Geox"))
            and "Fixd" not in top.tag
            and bn.score >= top.score * 0.85
        ):
            is_oblique_propn = (top_nf != wn)
            is_tied_surn = ("Surn" in top.tag and top_nf == wn and top.score <= 0.55)
            if (is_oblique_propn or is_tied_surn) and not ("Pltm" in bn.tag and bn_nf != wn):
                stats["fix_known_propn_vs_noun"] += 1
                return bn_nf

    stats["known_default"] += 1
    return top_nf


def write_tsv_gz(path: Path, rows: list[tuple[str, ...]]) -> None:
    with gzip.open(path, "wt", encoding="utf-8", compresslevel=6) as f:
        for row in rows:
            f.write("\t".join(row) + "\n")


def clean_types_keys(raw_types: dict) -> list[str]:
    return [norm_yo(str(k).lower()) for k in raw_types if k] + list(REQUIRED_TYPES)


# --- v0.3 Compact Morphology (morph.tsv.gz + alt_lemmas.tsv.gz) & Paradigms (paradigms.tsv.gz) ---

POS_CODES: dict[str, int] = {
    "": 0,
    "NOUN": 1, "ADJF": 2, "ADJS": 3, "COMP": 4,
    "VERB": 5, "INFN": 6, "PRTF": 7, "PRTS": 8, "GRND": 9,
    "NUMR": 10, "ADVB": 11, "NPRO": 12, "PRED": 13,
    "PREP": 14, "CONJ": 15, "PRCL": 16, "INTJ": 17,
}
GENDER_CODES: dict[str, int] = {"": 0, "masc": 1, "femn": 2, "neut": 3}
NUMBER_CODES: dict[str, int] = {"": 0, "sing": 1, "plur": 2, "both": 3}

CASE_ORDER: tuple[str, ...] = ("nomn", "gent", "datv", "accs", "ablt", "loct")
CASE_BIT_OFFSET = 9
CASE_MASK_ALL = 0x3F  # 6 cases
CASE_TO_6BIT: dict[str, int] = {
    "nomn": 1 << 0,
    "gent": 1 << 1, "gen2": 1 << 1,
    "datv": 1 << 2,
    "accs": 1 << 3,
    "ablt": 1 << 4,
    "loct": 1 << 5, "loc2": 1 << 5,
}
GOVERNED_POS_SET: frozenset[str] = frozenset({"NOUN", "ADJF", "NPRO", "PRTF", "NUMR"})

FLAG_ANIM          = 1 << 15
FLAG_INAN          = 1 << 16
FLAG_PLTM          = 1 << 17
FLAG_SGTM          = 1 << 18
FLAG_FIXD          = 1 << 19
FLAG_HAS_NOUN      = 1 << 20
FLAG_HAS_ADJ       = 1 << 21
FLAG_HAS_VERB      = 1 << 22
FLAG_HAS_GOVERNED  = 1 << 23
FLAG_HAS_NOMN_NOUN = 1 << 24
FLAG_HAS_PROPN     = 1 << 25
FLAG_YO_AMBIG      = 1 << 26
FLAG_HAS_YO        = 1 << 27

# Lemmas overridden by modern_ru_lexicon whose real OpenCorpora homonyms (e.g. femn Name "Грейс",
# "Вагин", "гальваник", "кракелюра", "мур"/"мурома") must be preserved in alt_lemmas.tsv.gz
# across ALL of their forced wordforms automatically (prevents manual form-list drift).
MODERN_PRESERVE_OC_ALT_LEMMAS: frozenset[str] = frozenset({
    "грейс",
    "вагина",
    "гальваника",
    "кракелюр",
    "муром",
    "никах",
})

# Forms where an explicit secondary candidate (lemma, POS, gender, case_mask6) must be exposed
# in alt_lemmas.tsv.gz (e.g. feminine proper noun "Бада" alongside "БАД", or gen pl of "вагина" alongside "Вагин").
MODERN_EXPLICIT_ALT_CANDS: dict[str, tuple[tuple[str, str, str, int], ...]] = {
    "бада": (("бада", "NOUN", "femn", CASE_TO_6BIT["nomn"]),),
    "баде": (("бада", "NOUN", "femn", CASE_TO_6BIT["datv"] | CASE_TO_6BIT["loct"]),),
    "вагин": (("вагина", "NOUN", "femn", CASE_TO_6BIT["gent"]),),
}

# Strict pluralia tantum nouns (no valid singular form) so Inflect/AgreeNumber always guard Pltm.
STRICT_PLTM_LEMMAS: frozenset[str] = frozenset({
    "ножницы", "духи", "брекеты", "колготки", "трусы", "щипцы", "бокорезы",
    "ходунки", "сливки", "санки", "хлопья", "чипсы", "очки", "часы", "весы",
    "брюки", "джинсы", "шорты", "плоскогубцы", "пассатижи", "кусачки",
    "грабли", "вилы", "ворота", "деньги", "сутки", "обои", "шахматы",
    "шашки", "качели", "перила", "чернила", "дрожжи", "макароны",
    "консервы", "переговоры", "финансы", "каникулы", "сумерки", "хлопоты",
    "сланцы", "берцы", "угги", "лосины", "тайтсы", "азы",
    "трусики", "легинсы", "леггинсы", "беруши",
})

# Explicit 12-slot noun paradigms (sing nomn..loct, plur nomn..loct) for standard SI/IT units
# that are missing from OpenCorpora or shadowed by archaic/surname homonyms (тесло, фарада, Грей).
EXTRA_NOUN_PARADIGMS: dict[str, tuple[str, tuple[str, ...]]] = {
    "петабайт": ("masc", (
        "петабайт", "петабайта", "петабайту", "петабайт", "петабайтом", "петабайте",
        "петабайты", "петабайт", "петабайтам", "петабайты", "петабайтами", "петабайтах",
    )),
    "электронвольт": ("masc", (
        "электронвольт", "электронвольта", "электронвольту", "электронвольт", "электронвольтом", "электронвольте",
        "электронвольты", "электронвольт", "электронвольтам", "электронвольты", "электронвольтами", "электронвольтах",
    )),
    "зиверт": ("masc", (
        "зиверт", "зиверта", "зиверту", "зиверт", "зивертом", "зиверте",
        "зиверты", "зиверт", "зивертам", "зиверты", "зивертами", "зивертах",
    )),
    "вебер": ("masc", (
        "вебер", "вебера", "веберу", "вебер", "вебером", "вебере",
        "веберы", "веберов", "веберам", "веберы", "веберами", "веберах",
    )),
    "дальтон": ("masc", (
        "дальтон", "дальтона", "дальтону", "дальтон", "дальтоном", "дальтоне",
        "дальтоны", "дальтонов", "дальтонам", "дальтоны", "дальтонами", "дальтонах",
    )),
    "тесла": ("femn", (
        "тесла", "теслы", "тесле", "теслу", "теслой", "тесле",
        "теслы", "тесл", "теслам", "теслы", "теслами", "теслах",
    )),
    "фарад": ("masc", (
        "фарад", "фарада", "фараду", "фарад", "фарадом", "фараде",
        "фарады", "фарад", "фарадам", "фарады", "фарадами", "фарадах",
    )),
    "грей": ("masc", (
        "грей", "грея", "грею", "грей", "греем", "грее",
        "греи", "греев", "греям", "греи", "греями", "греях",
    )),
    "пикометр": ("masc", (
        "пикометр", "пикометра", "пикометру", "пикометр", "пикометром", "пикометре",
        "пикометры", "пикометров", "пикометрам", "пикометры", "пикометрами", "пикометрах",
    )),
}

# One-letter Russian service words guaranteed to carry accurate POS in morph.tsv.gz.
SINGLE_LETTER_WORDS: tuple[str, ...] = ("в", "с", "к", "о", "у", "а", "и", "я")

# Paradigm word flags (uint16)
PF_NOUN = 1
PF_ADJ  = 2
PF_ANIM = 1 << 4
PF_INAN = 1 << 5
PF_PLTM = 1 << 6
PF_SGTM = 1 << 7
PF_FIXD = 1 << 8
PF_SUBX   = 1 << 9   # substantivized adjective (can act as modifier before a noun or as standalone noun)
PF_YO_ALT = 1 << 10  # paradigm alternates ё <-> е across slots (exact slot bitmasks stored in Y rows)


def _prtf_masc_lemma(parse) -> str:
    inf = parse.inflect({"masc", "sing", "nomn"})
    if inf and inf.word:
        return norm_yo(inf.word.lower())
    return norm_yo(parse.normal_form.lower())


def _parse_cand_lemma(parse) -> str:
    if parse.tag.POS == "PRTF":
        return _prtf_masc_lemma(parse)
    return norm_yo(parse.normal_form.lower())


def _lcp_len(strings: list[str]) -> int:
    if not strings:
        return 0
    s0 = strings[0]
    end = len(s0)
    for s in strings[1:]:
        if len(s) < end:
            end = len(s)
        i = 0
        while i < end and s0[i] == s[i]:
            i += 1
        end = i
        if end == 0:
            return 0
    return end


def build_modern_morph_table() -> tuple[dict[str, int], dict[str, str]]:
    """Build 32-bit morphology bitmasks and form->lemma map for curated modern Russian (2018-2026)."""
    mm: dict[str, int] = {}
    ml: dict[str, str] = {}

    # 1. Invariables (highest priority within modern layer)
    for item in modern_lex.MODERN_INVARIABLES:
        w, pos = item[0], item[1]
        gender = item[2] if len(item) > 2 else ("neut" if pos == "NOUN" else "")
        number = item[3] if len(item) > 3 else ("both" if pos == "NOUN" else "")
        bits = POS_CODES.get(pos, 0)
        if pos == "NOUN":
            g_code = GENDER_CODES.get(gender, 0)
            n_code = NUMBER_CODES.get(number, NUMBER_CODES["both"])
            bits |= (
                (g_code << 5)
                | (n_code << 7)
                | (CASE_MASK_ALL << CASE_BIT_OFFSET)
                | FLAG_INAN
                | FLAG_FIXD
                | FLAG_HAS_NOUN
                | FLAG_HAS_GOVERNED
                | FLAG_HAS_NOMN_NOUN
            )
            if number == "plur":
                bits |= FLAG_PLTM
            elif number == "sing":
                bits |= FLAG_SGTM
        elif pos == "ADJF":
            bits |= (
                (NUMBER_CODES["both"] << 7)
                | (CASE_MASK_ALL << CASE_BIT_OFFSET)
                | FLAG_FIXD
                | FLAG_HAS_ADJ
                | FLAG_HAS_GOVERNED
            )
        mm[w] = bits
        ml[w] = w

    # 2. Modern nouns (12-slot paradigms)
    for spec in modern_lex.MODERN_NOUNS:
        forms = modern_lex.decline_modern_noun(spec)
        skip = set(spec.skip_forms)
        g_code = GENDER_CODES.get(spec.gender, 0)
        base_flags = (FLAG_ANIM if spec.anim else FLAG_INAN) | FLAG_HAS_NOUN | FLAG_HAS_GOVERNED
        if spec.kind == "pltm":
            base_flags |= FLAG_PLTM
        elif spec.kind == "sgtm":
            base_flags |= FLAG_SGTM
        elif spec.kind == "fixd":
            base_flags |= FLAG_FIXD

        per_form: dict[str, tuple[int, bool, bool]] = {}
        for idx, f in enumerate(forms):
            if not f or f in skip:
                continue
            c6 = CASE_MASK_ALL if spec.kind == "fixd" else CASE_TO_6BIT[CASE_ORDER[idx % 6]]
            is_sing = (idx < 6) or (spec.kind == "fixd")
            is_plur = (idx >= 6) or (spec.kind == "fixd")
            prev = per_form.get(f)
            if prev is None:
                per_form[f] = (c6, is_sing, is_plur)
            else:
                per_form[f] = (prev[0] | c6, prev[1] or is_sing, prev[2] or is_plur)

        for f, (c6, has_s, has_p) in per_form.items():
            if f in mm:
                continue
            if has_s and has_p:
                num_code = NUMBER_CODES["both"]
            elif has_p:
                num_code = NUMBER_CODES["plur"]
            else:
                num_code = NUMBER_CODES["sing"]
            flags = base_flags
            if (c6 & CASE_TO_6BIT["nomn"]) or spec.kind == "fixd":
                flags |= FLAG_HAS_NOMN_NOUN
            mm[f] = POS_CODES["NOUN"] | (g_code << 5) | (num_code << 7) | ((c6 & CASE_MASK_ALL) << CASE_BIT_OFFSET) | flags
            ml[f] = spec.lemma

        for ef in spec.extra_forms:
            if ef and ef not in skip and ef not in mm:
                c6 = CASE_TO_6BIT["ablt"]
                mm[ef] = (
                    POS_CODES["NOUN"]
                    | (g_code << 5)
                    | (NUMBER_CODES["sing"] << 7)
                    | (c6 << CASE_BIT_OFFSET)
                    | base_flags
                )
                ml[ef] = spec.lemma

    # 3. Modern adjectives (26-slot paradigms)
    for aspec in modern_lex.MODERN_ADJS:
        forms = modern_lex.decline_modern_adj(aspec.lemma)
        skip = set(aspec.skip_forms)
        # Slot mapping: 0..5 masc sing, 6..11 femn sing, 12..17 neut sing, 18..23 plur, 24 masc sing accs, 25 plur accs
        adj_info: dict[str, tuple[int, set[str], bool, bool]] = {}
        for idx, f in enumerate(forms):
            if not f or f in skip:
                continue
            if idx < 6:
                gen, c6, is_s, is_p = "masc", CASE_TO_6BIT[CASE_ORDER[idx]], True, False
            elif idx < 12:
                gen, c6, is_s, is_p = "femn", CASE_TO_6BIT[CASE_ORDER[idx - 6]], True, False
            elif idx < 18:
                gen, c6, is_s, is_p = "neut", CASE_TO_6BIT[CASE_ORDER[idx - 12]], True, False
            elif idx < 24:
                gen, c6, is_s, is_p = "", CASE_TO_6BIT[CASE_ORDER[idx - 18]], False, True
            elif idx == 24:
                gen, c6, is_s, is_p = "masc", CASE_TO_6BIT["accs"], True, False
            else:
                gen, c6, is_s, is_p = "", CASE_TO_6BIT["accs"], False, True
            prev = adj_info.get(f)
            if prev is None:
                gs = {gen} if gen else set()
                adj_info[f] = (c6, gs, is_s, is_p)
            else:
                if gen:
                    prev[1].add(gen)
                adj_info[f] = (prev[0] | c6, prev[1], prev[2] or is_s, prev[3] or is_p)

        for f, (c6, gs, has_s, has_p) in adj_info.items():
            if f in mm:
                continue
            if has_s and has_p:
                num_code = NUMBER_CODES["both"]
            elif has_p:
                num_code = NUMBER_CODES["plur"]
            else:
                num_code = NUMBER_CODES["sing"]
            if len(gs) == 1 and not has_p:
                g_code = GENDER_CODES[next(iter(gs))]
            elif "masc" in gs and "femn" not in gs and not has_p:
                g_code = GENDER_CODES["masc"]
            else:
                g_code = 0
            mm[f] = (
                POS_CODES["ADJF"]
                | (g_code << 5)
                | (num_code << 7)
                | ((c6 & CASE_MASK_ALL) << CASE_BIT_OFFSET)
                | FLAG_HAS_ADJ
                | FLAG_HAS_GOVERNED
            )
            ml[f] = aspec.lemma

    # 4. Modern verbs
    for vspec in modern_lex.MODERN_VERBS:
        for f in modern_lex.conjugate_modern_verb(vspec):
            if not f or f in mm:
                continue
            pos_c = POS_CODES["INFN"] if f == vspec.lemma else POS_CODES["VERB"]
            mm[f] = pos_c | FLAG_HAS_VERB
            ml[f] = vspec.lemma

    return mm, ml


def _compute_yo_flags(known, has_standard: bool) -> int:
    """Compute dictionary 'ё' flags from OpenCorpora surface spellings for a ё-normalized wordform.

    FLAG_HAS_YO:   at least one valid OpenCorpora spelling contains 'ё' (e.g. ёлка, чёрный, небо/нёбо).
    FLAG_YO_AMBIG: distinct е/ё spellings coexist (e.g. сложенный/сложённый, небо/нёбо, все/всё),
                   signaling that context-free yo-ification is unsafe.
    """
    surf_forms: set[str] = set()
    for p in known:
        is_noisy = any(g in p.tag for g in ("Arch", "Infr", "Slng", "Dist", "Erro"))
        if has_standard and is_noisy and p.score < 0.05:
            continue
        surf_forms.add(p.word.lower())
    if not surf_forms:
        return 0
    yo_forms = [sf for sf in surf_forms if "ё" in sf]
    if not yo_forms:
        return 0
    yo_bits = FLAG_HAS_YO
    if any("ё" not in sf for sf in surf_forms) or len(yo_forms) >= 2:
        yo_bits |= FLAG_YO_AMBIG
    return yo_bits


def _encode_oc_morph_entry(
    w: str,
    lm: str,
    known,
    has_standard: bool,
    yo_flags: int,
) -> tuple[int, str | None, str | None]:
    """Encode a single OpenCorpora-attested wordform into uint32 morph bits, optional alt_lemmas entry, and optional #G genders."""
    # Choose primary parse consistent with rulemma's canonical lemma lm
    # (prefer declinable common noun over Abbr/Fixd homonym such as бак=БАК, мак=МАК, воз=ВОЗ).
    primary = None
    primary_abbr = None
    for p in known:
        if _parse_cand_lemma(p) == lm:
            if p.tag.POS == "NOUN" and ("Abbr" in p.tag or ("Orgn" in p.tag and "Sgtm" in p.tag)):
                if primary_abbr is None:
                    primary_abbr = p
                continue
            primary = p
            break
    if primary is None and primary_abbr is not None:
        primary = primary_abbr
    if primary is None:
        for p in known:
            if p.tag.POS == "NOUN" and "Pltm" in p.tag and norm_yo(p.normal_form) == lm:
                primary = p
                break
    if primary is None:
        primary = known[0]

    pos_str = str(primary.tag.POS or "")
    pos_code = POS_CODES.get(pos_str, 0)
    gen_code = GENDER_CODES.get(str(primary.tag.gender or ""), 0)

    # Detect number across parses matching primary lemma & POS
    nums_seen: set[str] = set()
    for p in known:
        if str(p.tag.POS or "") == pos_str and _parse_cand_lemma(p) == lm:
            if p.tag.number in ("sing", "plur"):
                nums_seen.add(str(p.tag.number))
    if "Fixd" in primary.tag and pos_str in ("NOUN", "ADJF"):
        num_code = NUMBER_CODES["both"]
    elif len(nums_seen) >= 2:
        num_code = NUMBER_CODES["both"]
    elif len(nums_seen) == 1:
        num_code = NUMBER_CODES[next(iter(nums_seen))]
    else:
        num_code = NUMBER_CODES.get(str(primary.tag.number or ""), 0)

    cases6 = 0
    flags = yo_flags
    if "anim" in primary.tag:
        flags |= FLAG_ANIM
    elif "inan" in primary.tag:
        flags |= FLAG_INAN
    if "Pltm" in primary.tag or lm in STRICT_PLTM_LEMMAS:
        flags |= FLAG_PLTM
    if "Sgtm" in primary.tag:
        flags |= FLAG_SGTM
    if "Fixd" in primary.tag:
        flags |= FLAG_FIXD

    # Aggregate POS/case flags, reliable NOUN genders, & homonym candidates across all known dictionary parses
    cand_best: dict[tuple[str, str], tuple[float, int, bool, set[str]]] = {}

    for p in known:
        p_pos = str(p.tag.POS or "")
        if p_pos == "NOUN":
            flags |= FLAG_HAS_NOUN
            if "nomn" in p.tag or "Fixd" in p.tag:
                flags |= FLAG_HAS_NOMN_NOUN
        elif p_pos in ("ADJF", "PRTF", "ADJS"):
            flags |= FLAG_HAS_ADJ
        elif p_pos in ("VERB", "INFN", "GRND", "PRTS"):
            flags |= FLAG_HAS_VERB
        if any(g in p.tag for g in ("Name", "Surn", "Patr", "Geox")):
            flags |= FLAG_HAS_PROPN

        c6 = 0
        if p_pos in GOVERNED_POS_SET:
            flags |= FLAG_HAS_GOVERNED
            if "Fixd" in p.tag:
                c6 = CASE_MASK_ALL
            elif p.tag.case:
                c6 = CASE_TO_6BIT.get(str(p.tag.case), 0)
            cases6 |= c6

        is_noisy = any(g in p.tag for g in ("Arch", "Infr", "Slng", "Dist", "Erro"))
        if has_standard and is_noisy and p.score < 0.05:
            continue
        if not p_pos:
            continue
        c_lem = _parse_cand_lemma(p)
        c_gen = str(p.tag.gender) if (p_pos == "NOUN" and p.tag.gender in ("masc", "femn", "neut")) else ""
        key = (c_lem, p_pos)
        prev = cand_best.get(key)
        if prev is None:
            gset = {c_gen} if c_gen else set()
            cand_best[key] = (float(p.score), c6, is_noisy, gset)
        else:
            if c_gen:
                prev[3].add(c_gen)
            cand_best[key] = (max(prev[0], float(p.score)), prev[1] | c6, prev[2] and is_noisy, prev[3])

    bits = pos_code | (gen_code << 5) | (num_code << 7) | ((cases6 & CASE_MASK_ALL) << CASE_BIT_OFFSET) | flags

    # Ensure primary (lm, pos_str) is represented in candidates
    prim_key = (lm, pos_str) if pos_str else None
    if prim_key and prim_key not in cand_best:
        cand_best[prim_key] = (1.0, cases6, False, set())

    alt_entry: str | None = None
    alt_gender_entry: str | None = None
    # Keep only genuinely homonymous forms (>= 2 distinct (lemma, POS) parses)
    if len(cand_best) >= 2:
        items = sorted(
            cand_best.items(),
            key=lambda kv: (kv[0] != prim_key, -kv[1][0], kv[0][0], kv[0][1]),
        )
        kept = []
        kept_genders = []
        for idx_c, ((c_lem, c_pos), (sc, c6, _, gset)) in enumerate(items):
            if idx_c == 0 or sc >= 0.005 or c_pos == "NOUN":
                kept.append(f"{c_lem}:{c_pos}:{c6:x}")
                kept_genders.append(next(iter(gset)) if (c_pos == "NOUN" and len(gset) == 1) else "")
            if len(kept) >= 5:
                break
        if len(kept) >= 2:
            alt_entry = "|".join(kept)
            if any(kept_genders):
                alt_gender_entry = "|".join(kept_genders)
    return bits, alt_entry, alt_gender_entry


def _decline_type_case_mask(w: str, lm: str, gender: str, number: str) -> tuple[int, str] | None:
    """Compute exact (6-bit case mask, 'sing'|'plur'|'both') for an inflected noun form w of lemma lm
    using modern_ru_lexicon.decline_modern_noun (including fleeting -ок/-ек/-ец stems and pluralia tantum)."""
    wn = norm_yo(w)
    if not lm:
        return None
    specs: list[modern_lex.ModernNounSpec] = []
    if number == "plur" and (not gender or lm.endswith(("ы", "и"))):
        specs.append(modern_lex.ModernNounSpec(lemma=lm, gender="masc", kind="pltm"))
    elif gender in ("masc", "femn", "neut"):
        if gender == "femn" and not lm.endswith(("а", "я", "ь")):
            return None
        if gender == "neut" and not lm.endswith(("о", "е")):
            return None
        if gender == "masc" and lm[-1] in "оеиуюэы":
            return None
        specs.append(modern_lex.ModernNounSpec(lemma=lm, gender=gender, kind="regular"))
        if gender == "masc" and len(lm) >= 5 and lm.endswith(("ок", "ек", "ец")):
            specs.append(
                modern_lex.ModernNounSpec(lemma=lm, gender="masc", kind="regular", fleeting=lm[:-2] + lm[-1])
            )
    else:
        return None

    case_order = ("nomn", "gent", "datv", "accs", "ablt", "loct")
    for spec in specs:
        try:
            forms = modern_lex.decline_modern_noun(spec)
        except Exception:
            continue
        mask = 0
        has_sg = False
        has_pl = False
        for idx, form in enumerate(forms):
            if form and norm_yo(form) == wn:
                mask |= CASE_TO_6BIT[case_order[idx % 6]]
                if idx < 6:
                    has_sg = True
                else:
                    has_pl = True
        if mask == 0:
            if spec.kind == "pltm" and lm.endswith(("ы", "и")):
                st = lm[:-1]
                if wn in (st, st + "ов", st + "ев", st + "ей"):
                    mask = CASE_TO_6BIT["gent"]
                    has_pl = True
            elif spec.gender == "femn" and lm.endswith("ья") and wn == lm[:-2] + "ий":
                mask = CASE_TO_6BIT["gent"]
                has_pl = True
            elif spec.gender == "femn" and lm.endswith("а") and wn == lm[:-1]:
                mask = CASE_TO_6BIT["gent"]
                has_pl = True
            elif spec.gender == "neut" and len(lm) >= 4 and lm.endswith("о") and wn in (
                lm[:-2] + "е" + lm[-2],
                lm[:-2] + "о" + lm[-2],
            ):
                mask = CASE_TO_6BIT["gent"]
                has_pl = True
        if mask:
            num = "both" if (has_sg and has_pl) else ("sing" if has_sg else "plur")
            return mask, num
    return None


def _encode_type_fallback_morph(
    w: str,
    lm: str,
    tinfo: tuple[str, str],
    parses: list,
    morph: pymorphy3.MorphAnalyzer,
) -> int | None:
    """Encode morph bitmask for non-OpenCorpora wordforms backed by curated types.tsv.gz.

    Fixes indirect forms (w != lm, e.g. 'гастроемкости', 'алкотестером', 'алькантаре') instead
    of blindly tagging every inflected form of a product type as nominative singular.
    """
    tg, tn = tinfo
    if not tn:
        return None
    wn = norm_yo(w)

    # 1. Substantivized / regular adjectives listed under types (e.g. 'антикражные' -> 'антикражный')
    if wn != lm and lm.endswith(("ый", "ий", "ой")):
        adj_p = [p for p in parses if p.tag.POS == "ADJF" and norm_yo(p.normal_form) == lm]
        if adj_p:
            c6 = 0
            has_sg = False
            has_pl = False
            g_set: set[str] = set()
            for p in adj_p:
                if p.tag.case:
                    c6 |= CASE_TO_6BIT.get(str(p.tag.case), 0)
                if str(p.tag.number or "") == "sing":
                    has_sg = True
                elif str(p.tag.number or "") == "plur":
                    has_pl = True
                if p.tag.gender:
                    g_set.add(str(p.tag.gender))
            if c6:
                g_code = GENDER_CODES.get(next(iter(g_set)), 0) if len(g_set) == 1 and not has_pl else 0
                n_str = "both" if (has_sg and has_pl) else ("plur" if has_pl else "sing")
                return (
                    POS_CODES["ADJF"]
                    | (g_code << 5)
                    | (NUMBER_CODES.get(n_str, 0) << 7)
                    | (c6 << CASE_BIT_OFFSET)
                    | FLAG_HAS_ADJ
                    | FLAG_HAS_GOVERNED
                )

    g_code = GENDER_CODES.get(tg, 0)

    # 2. Base / lemma form (including е/ё spelling variants like 'свёрло' -> 'сверло')
    if wn == lm:
        n_code = NUMBER_CODES.get(tn, 0)
        c6 = CASE_TO_6BIT["nomn"]
        # For inanimate Russian nouns, accusative == nominative for masc consonant/-й/-ь, neut, femn -ь, and plural.
        if (
            tn == "plur"
            or (tg == "masc" and not lm.endswith(("а", "я")))
            or tg == "neut"
            or (tg == "femn" and lm.endswith("ь"))
        ):
            c6 |= CASE_TO_6BIT["accs"]
        is_fixd = any(
            p.tag.POS == "NOUN" and "Fixd" in p.tag and norm_yo(p.normal_form) == lm
            for p in parses
        )
        flags = FLAG_INAN | FLAG_HAS_NOUN | FLAG_HAS_GOVERNED | FLAG_HAS_NOMN_NOUN
        if is_fixd:
            c6 = CASE_MASK_ALL
            flags |= FLAG_FIXD
        if lm in STRICT_PLTM_LEMMAS:
            flags |= FLAG_PLTM
            n_code = NUMBER_CODES["plur"]
        return POS_CODES["NOUN"] | (g_code << 5) | (n_code << 7) | (c6 << CASE_BIT_OFFSET) | flags

    # 3. Inflected indirect form (wn != lm): deterministic noun declension first
    dec = _decline_type_case_mask(wn, lm, tg, tn)
    if dec is None and "-" in wn and "-" in lm:
        wl, wr = wn.rsplit("-", 1)
        ll, lr = lm.rsplit("-", 1)
        if wl == ll or (len(wl) >= 3 and len(ll) >= 3 and wl[:3] == ll[:3]):
            dec = _decline_type_case_mask(wr, lr, tg, tn)
            if dec is None:
                rp = [p for p in morph.parse(wr) if p.tag.POS == "NOUN" and norm_yo(p.normal_form) == lr]
                if rp:
                    rc6 = 0
                    hsg = hpl = False
                    for p in rp:
                        if "Fixd" in p.tag:
                            rc6 = CASE_MASK_ALL
                        elif p.tag.case:
                            rc6 |= CASE_TO_6BIT.get(str(p.tag.case), 0)
                        if str(p.tag.number or "") == "sing":
                            hsg = True
                        elif str(p.tag.number or "") == "plur":
                            hpl = True
                    if rc6:
                        dec = (rc6, "both" if (hsg and hpl) else ("plur" if hpl else "sing"))

    # 4. Fallback to pymorphy3 predicted NOUN parse matching exact lemma & compatible gender
    if dec is None:
        good = [
            p for p in parses
            if p.tag.POS == "NOUN"
            and norm_yo(p.normal_form) == lm
            and (not tg or not p.tag.gender or str(p.tag.gender) == tg)
        ]
        if good:
            c6 = 0
            hsg = hpl = False
            for p in good:
                if "Fixd" in p.tag:
                    c6 = CASE_MASK_ALL
                elif p.tag.case:
                    c6 |= CASE_TO_6BIT.get(str(p.tag.case), 0)
                if str(p.tag.number or "") == "sing":
                    hsg = True
                elif str(p.tag.number or "") == "plur":
                    hpl = True
            if c6:
                dec = (c6, "both" if (hsg and hpl) else ("plur" if hpl else "sing"))

    if dec is None:
        # Unknown/typo indirect form: do not emit a bogus nominative tag; let runtime inference handle it.
        return None

    c6, n_str = dec
    if tn == "plur" or lm in STRICT_PLTM_LEMMAS:
        n_str = "plur"
    n_code = NUMBER_CODES.get(n_str, 0)
    flags = FLAG_INAN | FLAG_HAS_NOUN | FLAG_HAS_GOVERNED
    if c6 & CASE_TO_6BIT["nomn"]:
        flags |= FLAG_HAS_NOMN_NOUN
    if lm in STRICT_PLTM_LEMMAS:
        flags |= FLAG_PLTM
    return POS_CODES["NOUN"] | (g_code << 5) | (n_code << 7) | (c6 << CASE_BIT_OFFSET) | flags


def build_morph_and_alt_lemmas(
    clean_lemmas: dict[str, str],
    clean_types: dict[str, tuple[str, str]],
    morph: pymorphy3.MorphAnalyzer,
) -> tuple[dict[str, int], dict[str, str], dict[str, str]]:
    """Build compact uint32 morphology table, 3-field homonym candidates, and optional #G gender metadata."""
    morph_map: dict[str, int] = {}
    alt_map: dict[str, str] = {}
    alt_gender_map: dict[str, str] = {}
    modern_morph, modern_lemmas_map = build_modern_morph_table()
    modern_noun_forms = {
        form
        for spec in modern_lex.MODERN_NOUNS
        for form in modern_lex.noun_lemma_forms(spec)
    }
    pos_code_to_name = {v: k for k, v in POS_CODES.items()}
    gen_code_to_name = {v: k for k, v in GENDER_CODES.items()}

    all_words = sorted(set(clean_lemmas.keys()) | set(SINGLE_LETTER_WORDS))
    for w in all_words:
        lm = clean_lemmas.get(w, norm_yo(w))
        parses = morph.parse(w)
        known = [p for p in parses if is_in_opencorpora(p)]

        if not known:
            if w in modern_morph:
                bits = modern_morph[w]
                if w in MODERN_EXPLICIT_ALT_CANDS:
                    prim_pos = pos_code_to_name.get(bits & 0x1F, "")
                    prim_gen = gen_code_to_name.get((bits >> 5) & 0x3, "")
                    prim_c6 = (bits >> CASE_BIT_OFFSET) & CASE_MASK_ALL
                    merged_c6 = prim_c6
                    entries = [f"{lm}:{prim_pos}:{prim_c6:x}"]
                    genders = [prim_gen]
                    for c_lem, c_pos, c_gen, c6 in MODERN_EXPLICIT_ALT_CANDS[w]:
                        if c_pos == "NOUN" and (c6 & CASE_TO_6BIT["nomn"]):
                            bits |= FLAG_HAS_NOMN_NOUN
                        if c_pos in GOVERNED_POS_SET:
                            bits |= FLAG_HAS_GOVERNED
                            merged_c6 |= c6
                        bits |= FLAG_HAS_PROPN
                        entries.append(f"{c_lem}:{c_pos}:{c6:x}")
                        genders.append(c_gen)
                    bits = (bits & ~(CASE_MASK_ALL << CASE_BIT_OFFSET)) | ((merged_c6 & CASE_MASK_ALL) << CASE_BIT_OFFSET)
                    alt_map[w] = "|".join(entries[:5])
                    if any(genders[:5]):
                        alt_gender_map[w] = "|".join(genders[:5])
                morph_map[w] = bits
                continue
            # Fallback to curated types.tsv.gz if available (e.g. кофемашина, мфу, гастроемкости)
            tinfo = clean_types.get(w) or clean_types.get(lm)
            if tinfo is not None and tinfo[1]:
                bits = _encode_type_fallback_morph(w, lm, tinfo, parses, morph)
                if bits is not None:
                    morph_map[w] = bits
            continue

        has_standard = any(
            not any(g in p.tag for g in ("Arch", "Infr", "Slng", "Dist", "Erro"))
            for p in known
        )
        yo_flags = _compute_yo_flags(known, has_standard)

        pure_known = [p for p in known if has_pure_dict_parse(p)]

        if w in modern_morph and (
            w in modern_lex.MODERN_OC_FORCE_FORMS
            or (w in modern_noun_forms and lm == modern_lemmas_map.get(w) and not pure_known)
            or (lm == modern_lemmas_map.get(w) and not any(_parse_cand_lemma(p) == lm for p in known))
        ):
            bits = modern_morph[w] | yo_flags
            if w in modern_lex.MODERN_OC_FORCE_FORMS and lm in MODERN_PRESERVE_OC_ALT_LEMMAS and pure_known:
                prim_pos = pos_code_to_name.get(bits & 0x1F, "")
                prim_gen = gen_code_to_name.get((bits >> 5) & 0x3, "")
                prim_c6 = (bits >> CASE_BIT_OFFSET) & CASE_MASK_ALL
                merged_c6 = prim_c6
                oc_cands: dict[tuple[str, str, str], int] = {}
                for p in pure_known:
                    if any(g in p.tag for g in ("Name", "Surn", "Patr", "Geox")):
                        bits |= FLAG_HAS_PROPN
                    p_pos = str(p.tag.POS or "")
                    if not p_pos:
                        continue
                    c6 = 0
                    if p_pos in GOVERNED_POS_SET:
                        bits |= FLAG_HAS_GOVERNED
                        if "Fixd" in p.tag:
                            c6 = CASE_MASK_ALL
                        elif p.tag.case:
                            c6 = CASE_TO_6BIT.get(str(p.tag.case), 0)
                        merged_c6 |= c6
                    if p_pos == "NOUN":
                        bits |= FLAG_HAS_NOUN
                        if c6 & CASE_TO_6BIT["nomn"]:
                            bits |= FLAG_HAS_NOMN_NOUN
                    c_lem = _parse_cand_lemma(p)
                    c_gen = str(p.tag.gender or "")
                    ck = (c_lem, p_pos, c_gen)
                    oc_cands[ck] = oc_cands.get(ck, 0) | c6
                bits = (bits & ~(CASE_MASK_ALL << CASE_BIT_OFFSET)) | ((merged_c6 & CASE_MASK_ALL) << CASE_BIT_OFFSET)
                prim_ck = (lm, prim_pos, prim_gen)
                oc_cands.pop(prim_ck, None)
                if prim_pos and oc_cands:
                    # Keep main entry strictly 3-field (lemma:POS:mask6) for 100% v0.3..v0.6.1 compatibility;
                    # store optional per-candidate genders in a backward-compatible "#G\t<word>\t<g0>|<g1>" line.
                    entries = [f"{lm}:{prim_pos}:{prim_c6:x}"]
                    genders = [prim_gen]
                    for (c_lem, c_pos, c_gen), c6 in sorted(oc_cands.items()):
                        entries.append(f"{c_lem}:{c_pos}:{c6:x}")
                        genders.append(c_gen)
                    alt_map[w] = "|".join(entries[:5])
                    if any(genders[:5]):
                        alt_gender_map[w] = "|".join(genders[:5])
            morph_map[w] = bits
            continue

        bits, alt_entry, alt_gender_entry = _encode_oc_morph_entry(w, lm, known, has_standard, yo_flags)
        if w in MODERN_EXPLICIT_ALT_CANDS:
            prim_pos = pos_code_to_name.get(bits & 0x1F, "")
            prim_gen = gen_code_to_name.get((bits >> 5) & 0x3, "")
            prim_c6 = (bits >> CASE_BIT_OFFSET) & CASE_MASK_ALL
            merged_c6 = prim_c6
            entries = alt_entry.split("|") if alt_entry else ([f"{lm}:{prim_pos}:{prim_c6:x}"] if prim_pos else [])
            genders = alt_gender_entry.split("|") if alt_gender_entry else ([prim_gen] * len(entries))
            for c_lem, c_pos, c_gen, c6 in MODERN_EXPLICIT_ALT_CANDS[w]:
                if c_pos == "NOUN":
                    bits |= FLAG_HAS_NOUN
                    if c6 & CASE_TO_6BIT["nomn"]:
                        bits |= FLAG_HAS_NOMN_NOUN
                if c_pos in GOVERNED_POS_SET:
                    bits |= FLAG_HAS_GOVERNED
                    merged_c6 |= c6
                ent = f"{c_lem}:{c_pos}:{c6:x}"
                if ent not in entries:
                    entries.append(ent)
                    genders.append(c_gen)
            bits = (bits & ~(CASE_MASK_ALL << CASE_BIT_OFFSET)) | ((merged_c6 & CASE_MASK_ALL) << CASE_BIT_OFFSET)
            if len(entries) >= 2:
                alt_entry = "|".join(entries[:5])
                alt_gender_entry = "|".join(genders[:5]) if any(genders[:5]) else ""
        morph_map[w] = bits
        if alt_entry:
            alt_map[w] = alt_entry
            if alt_gender_entry:
                alt_gender_map[w] = alt_gender_entry

    return morph_map, alt_map, alt_gender_map


def supplement_yo_ambig_adj_forms(
    morph_map: dict[str, int],
    alt_map: dict[str, str],
    alt_gender_map: dict[str, str],
    paradigms_list: list[tuple[int, str, int, str]],
    paradigm_words: list[tuple[str, int, int]],
    morph: pymorphy3.MorphAnalyzer,
) -> int:
    """Materialize inflected ADJF/PRTF forms whose OpenCorpora е/ё flags differ from their lemma
    (e.g. 'четвертую' = четвёртую/четвертую, 'беленного', 'сложенным') directly in morph_map
    so paradigm-based morph inference never marks a real е/ё homograph as safe to yo-ify.
    """
    pdefs = {pid: (kind, strip, endings.split(",")) for pid, kind, strip, endings in paradigms_list}
    added = 0
    seen: set[str] = set()
    for lm, pid, wflags in paradigm_words:
        if (wflags & PF_YO_ALT) != 0:
            continue
        lbits = morph_map.get(lm, 0)
        if (lbits & FLAG_HAS_YO) == 0:
            continue
        pdef = pdefs.get(pid)
        if not pdef or pdef[0] != "A":
            continue
        _, strip, ends = pdef
        stem = lm[:-strip] if strip else lm
        lm_yo = lbits & (FLAG_HAS_YO | FLAG_YO_AMBIG)
        for end in ends:
            if not end or end == "-":
                continue
            form = stem + end
            if form in morph_map or form in seen:
                continue
            seen.add(form)
            known = [p for p in morph.parse(form) if is_in_opencorpora(p)]
            if not known:
                continue
            has_standard = any(
                not any(g in p.tag for g in ("Arch", "Infr", "Slng", "Dist", "Erro"))
                for p in known
            )
            yf = _compute_yo_flags(known, has_standard)
            if (yf & FLAG_YO_AMBIG) != 0 or yf != lm_yo:
                bits, alt_entry, alt_gender_entry = _encode_oc_morph_entry(form, lm, known, has_standard, yf)
                morph_map[form] = bits
                if alt_entry and form not in alt_map:
                    alt_map[form] = alt_entry
                    if alt_gender_entry:
                        alt_gender_map[form] = alt_gender_entry
                added += 1
    return added


def supplement_unambig_oc_infinitives(
    morph_map: dict[str, int],
    clean_lemmas: dict[str, str],
    morph: pymorphy3.MorphAnalyzer,
) -> int:
    """Materialize strictly unambiguous pure-OpenCorpora INFN forms (not covered by reflexive
    -ться/-тись/-чься or productive -овать/-евать/-ировать runtime rules) directly in morph_map.
    Guarantees 100% dictionary-verified INFN recognition for Russian infinitives like 'намотать',
    'перемотать', 'сплести', 'присесть', 'полистать', 'недостать', 'переснимать', 'отсоединить'
    with zero false positives on imperatives ('срасти', 'провозвести', 'хохлать') or nouns ('пажить').
    """
    added = 0
    seen: set[str] = set()
    bad_tags = ("Arch", "Infr", "Slng", "Dist", "Erro")
    d = morph.dictionary
    for raw_word, (pid, idx) in d.words.iteritems():
        if "-" in raw_word or len(raw_word) < 4:
            continue
        if not (raw_word.endswith("ть") or raw_word.endswith("ти") or raw_word.endswith("чь")):
            continue
        if raw_word.endswith(("ться", "тись", "чься", "овать", "евать", "ировать")):
            continue
        w = norm_yo(raw_word.lower())
        if w in seen or w in morph_map or not CYR_WORD_RE.fullmatch(w):
            continue
        if clean_lemmas.get(w, w) != w:
            continue
        tag0 = str(d.build_tag_info(pid, idx))
        if not tag0.startswith("INFN") or any(b in tag0 for b in bad_tags):
            continue
        seen.add(w)
        # Verify via full morph.parse(w) (covers both е and ё dictionary spellings) that EVERY
        # pure OpenCorpora dictionary parse of w is INFN with at least one standard parse.
        known = [p for p in morph.parse(w) if has_pure_dict_parse(p)]
        if not known or not all(p.tag.POS == "INFN" for p in known):
            continue
        has_standard = any(not any(b in p.tag for b in bad_tags) for p in known)
        if not has_standard:
            continue
        yf = _compute_yo_flags(known, has_standard)
        morph_map[w] = POS_CODES["INFN"] | FLAG_HAS_VERB | yf
        # Guard unambiguous -и infinitives against runtime fallbackSuffix stripping -и -> -ь/-а/-я/""
        # (e.g. выпасти != выпасть, запасти != запасть, упасти != упасть, попасти != попасть, нейти != нейт).
        if w not in clean_lemmas and len(w) >= 5 and w.endswith("и"):
            stem = w[:-1]
            if stem[-1] not in "аеёиоуыэюя":
                if any(clean_lemmas.get(c) == c for c in (stem + "а", stem + "я", stem + "ь", stem)):
                    clean_lemmas[w] = w
        added += 1
    return added


def _inflect_raw_form(parse, grams: set[str]) -> str:
    try:
        inf = parse.inflect(grams)
    except Exception:
        return ""
    if inf and inf.word:
        return inf.word.lower()
    return ""


def _inflect_form(parse, grams: set[str]) -> str:
    return norm_yo(_inflect_raw_form(parse, grams))


def _yo_rune_mask(word: str) -> int:
    mask = 0
    for i, ch in enumerate(word):
        if ch == "ё" and i < 32:
            mask |= 1 << i
    return mask


def build_paradigms(
    clean_lemmas: dict[str, str],
    clean_types: dict[str, tuple[str, str]],
    morph: pymorphy3.MorphAnalyzer,
    extra_lemmas: set[str] | None = None,
) -> tuple[list[tuple[int, str, int, str]], list[tuple[str, int, int]], list[tuple[str, str]]]:
    """Build compact deduplicated suffix inflection paradigms for NOUN and ADJF/PRTF lemmas."""
    cand_lemmas: set[str] = set()
    for lm in clean_lemmas.values():
        if CYR_WORD_RE.fullmatch(lm):
            cand_lemmas.add(lm)
    for t in clean_types:
        if CYR_WORD_RE.fullmatch(t):
            cand_lemmas.add(norm_yo(t))
    if extra_lemmas:
        for lm in extra_lemmas:
            if CYR_WORD_RE.fullmatch(lm):
                cand_lemmas.add(norm_yo(lm))

    paradigm_to_id: dict[tuple[str, int, str], int] = {}
    paradigms_list: list[tuple[int, str, int, str]] = []
    words_list: list[tuple[str, int, int]] = []
    yo_rows: list[tuple[str, str]] = []

    def intern_paradigm(kind: str, strip: int, endings_csv: str) -> int:
        key = (kind, strip, endings_csv)
        pid = paradigm_to_id.get(key)
        if pid is None:
            pid = len(paradigms_list) + 1  # pid 0 is reserved for Fixd / indeclinable
            paradigm_to_id[key] = pid
            paradigms_list.append((pid, kind, strip, endings_csv))
        return pid

    modern_noun_specs = {s.lemma: s for s in modern_lex.MODERN_NOUNS}
    modern_adj_specs = {s.lemma: s for s in modern_lex.MODERN_ADJS}
    modern_force_paradigms = {
        "скуф", "вайб", "рандом", "винда", "спрей", "приграничье", "принт",
        "буст", "гайд", "джун", "чел", "крипта", "ламинат", "оверлок",
        "небулайзер", "райдер", "зум", "гейминг", "ютуб", "кортизол", "опарыш",
        "люксовый", "пудровый", "шаровой", "цельнозерновой", "трендовый",
        "пеллета", "излив", "вырыв", "тэн", "хаб", "кофемашина",
        "каллета", "роллета", "пауч", "коуш", "левел", "хромакей",
        "легинсы", "леггинсы", "трусики", "беруши", "гурме", "тетра",
        "белоснежка", "штангетка", "бутса", "балетка",
        "липоевый", "койевый", "холлофайберовый",
        # v0.6.1
        "хамам", "хаммам", "шале", "чабань", "бокорезы", "грипса", "типса", "гелевый",
        "соленье", "пиньята", "паетка", "пайетка", "дарсонваль", "тремпель",
        "мобиль", "автозапчасть", "мезонить", "дискошар", "антицарапин",
        "гуаша", "киноа", "маршмеллоу", "васаби", "укулеле", "песто", "багги",
        "гриссини", "дзюдоги", "тахини", "фрисби", "маньхуа", "электропиано",
        "шуруповерт", "отпариватель", "шлифмашина", "шашлычница", "материнка",
        "рашгард", "плейсмат", "бандана", "алькантара", "степлер", "праймер",
        "молдинг", "рейлинг", "сайдинг", "диммер", "парктроник", "консилер",
        "ортез", "стайлер", "кляймер", "скиммер", "тажин", "урбеч", "спред",
        "грызунок", "подступенок", "скрадок", "сухпаек", "подсачек", "билинза",
        # v0.6.2
        "донгл", "грейс", "ритейлер", "ретейлер", "даркстор", "вентзазор", "рассинхронизация",
        "фитинговый", "акционный", "стриминговый", "предзаполненный", "задвоенный",
        # v0.6.4
        "ревью", "превью", "бад",
    }
    for lm in modern_noun_specs:
        cand_lemmas.add(lm)
    for lm in modern_adj_specs:
        cand_lemmas.add(lm)

    def add_modern_noun_paradigm(spec: modern_lex.ModernNounSpec) -> None:
        g_code = GENDER_CODES.get(spec.gender, 0)
        wflags = PF_NOUN | (g_code << 2) | (PF_ANIM if spec.anim else PF_INAN)
        if spec.kind == "pltm":
            wflags |= PF_PLTM
        elif spec.kind == "sgtm":
            wflags |= PF_SGTM
        if spec.kind == "fixd":
            wflags |= PF_FIXD
            words_list.append((spec.lemma, 0, wflags))
            return
        forms = modern_lex.decline_modern_noun(spec)
        non_empty = [f for f in forms if f]
        if not non_empty:
            return
        lcp = _lcp_len([spec.lemma] + non_empty)
        strip = len(spec.lemma) - lcp
        endings = [f[lcp:] if f else "-" for f in forms]
        pid = intern_paradigm("N", strip, ",".join(endings))
        words_list.append((spec.lemma, pid, wflags))

    def add_modern_adj_paradigm(aspec: modern_lex.ModernAdjSpec) -> None:
        forms = modern_lex.decline_modern_adj(aspec.lemma)
        lcp = _lcp_len([aspec.lemma] + forms)
        strip = len(aspec.lemma) - lcp
        endings = [f[lcp:] if f else "-" for f in forms]
        pid = intern_paradigm("A", strip, ",".join(endings))
        words_list.append((aspec.lemma, pid, PF_ADJ))

    oy_rev = {v: k for k, v in PREFER_OY_ADJS.items()}

    for lm in sorted(cand_lemmas):
        if lm in EXTRA_NOUN_PARADIGMS:
            gen_str, forms_tuple = EXTRA_NOUN_PARADIGMS[lm]
            g_code = GENDER_CODES.get(gen_str, 0)
            wflags = PF_NOUN | (g_code << 2) | PF_INAN
            forms = list(forms_tuple)
            lcp = _lcp_len([lm] + forms)
            strip = len(lm) - lcp
            endings = [f[lcp:] if f else "-" for f in forms]
            pid = intern_paradigm("N", strip, ",".join(endings))
            words_list.append((lm, pid, wflags))
            continue

        if lm in modern_force_paradigms:
            if lm in modern_noun_specs:
                add_modern_noun_paradigm(modern_noun_specs[lm])
                continue
            if lm in modern_adj_specs:
                add_modern_adj_paradigm(modern_adj_specs[lm])
                continue

        parses = morph.parse(lm)
        known = [p for p in parses if is_in_opencorpora(p)]
        if not known and lm in oy_rev:
            known = [p for p in morph.parse(oy_rev[lm]) if is_in_opencorpora(p)]
        if not known:
            if lm in modern_noun_specs:
                add_modern_noun_paradigm(modern_noun_specs[lm])
                continue
            if lm in modern_adj_specs:
                add_modern_adj_paradigm(modern_adj_specs[lm])
                continue
            # Handle indeclinable known types like мфу
            tinfo = clean_types.get(lm)
            if tinfo is not None and tinfo[1] and lm in ("мфу",):
                g_code = GENDER_CODES.get(tinfo[0], 0)
                wflags = PF_NOUN | (g_code << 2) | PF_INAN | PF_FIXD
                words_list.append((lm, 0, wflags))
            continue

        # Pick best NOUN or ADJF/PRTF canonical parse matching lm
        noun_p = None
        noun_abbr = None
        noun_propn = None
        adj_p = None
        pltm_base_aliases = {"деньги": "деньга", "азы": "аз"}
        for p in known:
            p_pos = str(p.tag.POS or "")
            p_lem = _parse_cand_lemma(p)
            pltm_alias = pltm_base_aliases.get(lm)
            if p_pos == "NOUN" and (
                p_lem == lm
                or (lm in STRICT_PLTM_LEMMAS and norm_yo(p.normal_form) == lm)
                or (pltm_alias is not None and norm_yo(p.normal_form) == pltm_alias)
            ):
                is_propn = any(g in p.tag for g in ("Name", "Surn", "Patr", "Geox"))
                is_abbr_orgn = ("Abbr" in p.tag) or ("Orgn" in p.tag and "Sgtm" in p.tag)
                if not is_propn and not is_abbr_orgn and noun_p is None:
                    noun_p = p
                elif not is_propn and is_abbr_orgn and noun_abbr is None:
                    noun_abbr = p
                elif is_propn and noun_propn is None:
                    noun_propn = p
            elif p_pos in ("ADJF", "PRTF") and (p_lem == lm or (lm in oy_rev and p_lem == oy_rev[lm])):
                if adj_p is None:
                    adj_p = p
        if noun_p is None and noun_abbr is not None:
            noun_p = noun_abbr

        # Prefer full 26-slot adjective paradigm whenever a declinable -ый/-ий/-ой ADJF/PRTF exists alongside
        # a substantivized NOUN (e.g. рабочий, угловой, пожарный, старший, взрослый, ученый, запасной, назальный),
        # tagging PF_SUBX so standalone noun usage ("3 рабочих", "5 взрослых") and noun-phrase agreement
        # ("рабочего дня", "рабочей недели", "угловой полки") both work cleanly.
        # Non-adjectival nouns with indeclinable/possessive ADJF homonyms (бордо, модерн, танин) stay kind='N'.
        chosen = None
        kind = ""
        is_subx = False
        subx_anim = False
        subx_inan = False
        if noun_p is not None and adj_p is not None:
            is_decl_adj = (
                "Fixd" not in adj_p.tag
                and "Poss" not in adj_p.tag
                and lm.endswith(("ый", "ий", "ой"))
            )
            if is_decl_adj:
                chosen, kind = adj_p, "A"
                if known[0].tag.POS == "NOUN":
                    is_subx = True
                    subx_anim = "anim" in noun_p.tag
                    subx_inan = "inan" in noun_p.tag
            elif known[0].tag.POS in ("ADJF", "PRTF") and known[0].score > noun_p.score * 1.2:
                chosen, kind = adj_p, "A"
            else:
                chosen, kind = noun_p, "N"
        elif noun_p is not None:
            chosen, kind = noun_p, "N"
        elif adj_p is not None:
            chosen, kind = adj_p, "A"
        elif noun_propn is not None:
            if lm in modern_noun_specs:
                add_modern_noun_paradigm(modern_noun_specs[lm])
                continue
            chosen, kind = noun_propn, "N"
        else:
            if lm in modern_noun_specs:
                add_modern_noun_paradigm(modern_noun_specs[lm])
                continue
            if lm in modern_adj_specs:
                add_modern_adj_paradigm(modern_adj_specs[lm])
                continue
            continue

        if kind == "N":
            g_code = GENDER_CODES.get(str(chosen.tag.gender or ""), 0)
            wflags = PF_NOUN | (g_code << 2)
            if "anim" in chosen.tag:
                wflags |= PF_ANIM
            else:
                wflags |= PF_INAN
            is_pltm = ("Pltm" in chosen.tag) or (lm in STRICT_PLTM_LEMMAS)
            is_sgtm = ("Sgtm" in chosen.tag) and not is_pltm
            is_fixd = "Fixd" in chosen.tag
            # Tag feminine/neuter substantivized adjectives kept as NOUN lemmas (ванная, столовая, мороженое,
            # животное, пирожное) so InflectPhrase/AgreeNumber can inflect them as modifiers before a matching noun
            # ("ванной комнаты", "3 столовые ложки") and use adjectival plural for standalone 2..4 ("3 ванные").
            if (
                not is_fixd
                and not is_pltm
                and lm.endswith(("ая", "яя", "ое", "ее"))
                and any(
                    p.tag.POS in ("ADJF", "PRTF") and "Fixd" not in p.tag
                    for p in known
                )
            ):
                wflags |= PF_SUBX
            if is_pltm:
                wflags |= PF_PLTM
            if is_sgtm:
                wflags |= PF_SGTM
            if is_fixd:
                wflags |= PF_FIXD
                words_list.append((lm, 0, wflags))
                continue

            raw_forms: list[str] = []
            # 0..5: sing
            for c in CASE_ORDER:
                raw_forms.append("" if is_pltm else _inflect_raw_form(chosen, {"sing", c}))
            # 6..11: plur
            for c in CASE_ORDER:
                raw_forms.append("" if is_sgtm else _inflect_raw_form(chosen, {"plur", c}))

            non_empty_raw = [f for f in raw_forms if f]
            if not non_empty_raw:
                continue
            yo_masks = [_yo_rune_mask(f) for f in raw_forms]
            non_empty_masks = {mk for f, mk in zip(raw_forms, yo_masks) if f}
            if any(yo_masks) and len(non_empty_masks) > 1:
                wflags |= PF_YO_ALT
                yo_rows.append((lm, ",".join(f"{mk:x}" for mk in yo_masks)))
            forms = [norm_yo(f) for f in raw_forms]
            non_empty = [f for f in forms if f]
            lcp = _lcp_len([lm] + non_empty)
            strip = len(lm) - lcp
            endings = [f[lcp:] if f else "-" for f in forms]
            pid = intern_paradigm("N", strip, ",".join(endings))
            words_list.append((lm, pid, wflags))
        else:
            # ADJF / PRTF: 26 slots
            # 0..5: masc,sing (nomn,gent,datv,accs_inan,ablt,loct)
            # 6..11: femn,sing
            # 12..17: neut,sing
            # 18..23: plur (accs_inan)
            # 24: masc,sing,accs,anim
            # 25: plur,accs,anim
            wflags = PF_ADJ
            if is_subx:
                wflags |= PF_SUBX | (GENDER_CODES["masc"] << 2)
                if subx_anim:
                    wflags |= PF_ANIM
                elif subx_inan:
                    wflags |= PF_INAN
            if "Fixd" in chosen.tag:
                wflags |= PF_FIXD
                words_list.append((lm, 0, wflags))
                continue

            raw_forms = []
            for gen in ("masc", "femn", "neut"):
                for c in CASE_ORDER:
                    if gen == "masc" and c == "accs":
                        f = _inflect_raw_form(chosen, {"masc", "sing", "accs", "inan"}) or _inflect_raw_form(chosen, {"masc", "sing", "accs"})
                    else:
                        f = _inflect_raw_form(chosen, {gen, "sing", c})
                    raw_forms.append(f)
            for c in CASE_ORDER:
                if c == "accs":
                    f = _inflect_raw_form(chosen, {"plur", "accs", "inan"}) or _inflect_raw_form(chosen, {"plur", "accs"})
                else:
                    f = _inflect_raw_form(chosen, {"plur", c})
                raw_forms.append(f)
            # Slot 24: masc,sing,accs,anim; Slot 25: plur,accs,anim
            raw_forms.append(_inflect_raw_form(chosen, {"masc", "sing", "accs", "anim"}) or raw_forms[1])
            raw_forms.append(_inflect_raw_form(chosen, {"plur", "accs", "anim"}) or raw_forms[19])
            non_empty_raw = [f for f in raw_forms if f]
            if any("ё" in f for f in non_empty_raw) and any("ё" not in f for f in non_empty_raw):
                wflags |= PF_YO_ALT
            forms = [norm_yo(f) for f in raw_forms]

            if lm in oy_rev:
                forms[0] = lm
                if forms[3] == oy_rev[lm]:
                    forms[3] = lm

            non_empty = [f for f in forms if f]
            if not non_empty:
                continue
            lcp = _lcp_len([lm] + non_empty)
            strip = len(lm) - lcp
            endings = [f[lcp:] if f else "-" for f in forms]
            pid = intern_paradigm("A", strip, ",".join(endings))
            words_list.append((lm, pid, wflags))

    return paradigms_list, words_list, yo_rows


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--extra-words-tsv", type=Path, default=None, help="Optional TSV (word\\tdemand) to expand vocab coverage")
    parser.add_argument("--common-words-tsv", type=Path, default=None, help="Optional TSV of frequent general-Russian OpenCorpora words (strictly verified against OpenCorpora)")
    parser.add_argument("--max-extra", type=int, default=120000)
    parser.add_argument("--max-common", type=int, default=5000)
    args = parser.parse_args()

    t0 = time.monotonic()
    morph = pymorphy3.MorphAnalyzer()

    raw_lemmas: dict[str, str] = json.loads((RAW_DIR / "lemmas.json").read_text(encoding="utf-8"))
    raw_adj: dict[str, str] = json.loads((RAW_DIR / "adj_forms.json").read_text(encoding="utf-8"))
    raw_types: dict[str, dict] = json.loads((RAW_DIR / "types.json").read_text(encoding="utf-8"))
    overrides = load_overrides(DATA_DIR / "overrides.tsv")

    print(f"[build] Loaded raw: lemmas={len(raw_lemmas):,}, adj_forms={len(raw_adj):,}, types={len(raw_types):,}, overrides={len(overrides):,}", flush=True)

    # Normalize adj_forms keys in two passes:
    # Pass 1: exact ё-free keys win; Pass 2: ё-variants & legacy "|plur|plur" fill missing slots only.
    # Also drop legacy verb-infinitive keys (e.g. "увлажнять|masc|sing" -> "увлажняющий") so Rule 4 (PRTF)
    # indexes them cleanly under their adjectival lemma ("увлажняющий|...").
    clean_adj: dict[str, str] = {}
    adj_form_to_lemmas: dict[str, set[str]] = defaultdict(set)
    parsed_adj: list[tuple[bool, str, str, str]] = []
    for k, form in raw_adj.items():
        if not k or not form:
            continue
        parts = k.split("|")
        if len(parts) != 3:
            continue
        orig_base = parts[0].lower()
        fl = form.lower()
        if orig_base.endswith(("ть", "ться")) and fl != orig_base:
            continue
        al = norm_yo(orig_base)
        gender, number = parts[1], parts[2]
        if number == "plur":
            gender = ""
        norm_key = f"{al}|{gender}|{number}"
        is_exact = (orig_base == al) and (parts[1] == gender)
        parsed_adj.append((is_exact, norm_key, al, fl))

    for is_exact, norm_key, al, fl in sorted(parsed_adj, key=lambda x: (not x[0], x[1])):
        if is_exact:
            clean_adj[norm_key] = fl
        else:
            clean_adj.setdefault(norm_key, fl)
        adj_form_to_lemmas[fl].add(al)
        adj_form_to_lemmas[norm_yo(fl)].add(al)

    # Normalize stressed -ой adjectives in adj_forms (беспроводный -> беспроводной, складный -> складной, etc.)
    for old_base, new_base in PREFER_OY_ADJS.items():
        for suffix in ("masc|sing", "femn|sing", "neut|sing", "|plur"):
            old_k = f"{old_base}|{suffix}"
            new_k = f"{new_base}|{suffix}"
            form_val = clean_adj.pop(old_k, None)
            if suffix == "masc|sing":
                clean_adj[new_k] = new_base
                adj_form_to_lemmas[new_base].add(new_base)
            elif form_val is not None:
                clean_adj[new_k] = form_val
                adj_form_to_lemmas[form_val].add(new_base)
                adj_form_to_lemmas[norm_yo(form_val)].add(new_base)
        for fl_key, s in list(adj_form_to_lemmas.items()):
            if old_base in s:
                s.discard(old_base)
                s.add(new_base)

    for k, v in REQUIRED_ADJ_FORMS.items():
        clean_adj.setdefault(k, v)

    # Collect target vocabulary: all Cyrillic words from raw_lemmas + optional extra public Russian words
    vocab: set[str] = set()
    skipped_non_cyr = 0
    for w in raw_lemmas:
        wl = w.strip().lower()
        if CYR_WORD_RE.fullmatch(wl):
            vocab.add(wl)
        else:
            skipped_non_cyr += 1

    extra_added = 0
    if args.extra_words_tsv and args.extra_words_tsv.exists():
        for idx, line in enumerate(args.extra_words_tsv.read_text(encoding="utf-8").splitlines()):
            if idx >= args.max_extra:
                break
            w = line.split("\t")[0].strip().lower()
            if CYR_WORD_RE.fullmatch(w) and w not in vocab:
                vocab.add(w)
                extra_added += 1

    common_added = 0
    if args.common_words_tsv and args.common_words_tsv.exists():
        for line in args.common_words_tsv.read_text(encoding="utf-8").splitlines():
            if common_added >= args.max_common:
                break
            w = line.split("\t")[0].strip().lower()
            if not CYR_WORD_RE.fullmatch(w) or w in vocab:
                continue
            ps = morph.parse(w)
            if ps and is_in_opencorpora(ps[0]) and not any(
                g in ps[0].tag for g in ("Name", "Surn", "Patr", "Geox", "Abbr", "Infr", "Slng", "Arch", "Erro", "Dist")
            ):
                vocab.add(w)
                common_added += 1

    # Always include core Russian base lemmas & override keys (including 1-letter & unit abbreviations)
    for w in CORE_EXTRA_WORDS:
        if CYR_WORD_RE.fullmatch(w):
            vocab.add(w)
    for w in overrides:
        if CYR_OVERRIDE_RE.fullmatch(w):
            vocab.add(w)

    print(f"[build] Clean Cyrillic vocab={len(vocab):,} (extra_added={extra_added:,}, common_added={common_added:,}, skipped_non_cyr={skipped_non_cyr:,})", flush=True)

    stats: Counter = Counter()
    changed_samples: list[tuple[str, str, str]] = []
    clean_lemmas: dict[str, str] = {}
    extra_adj_forms: dict[str, str] = {}

    for i, w in enumerate(sorted(vocab), start=1):
        if i % 100000 == 0:
            print(f"[build] Processed {i:,}/{len(vocab):,} words ({time.monotonic()-t0:.1f}s)...", flush=True)
        if w in overrides:
            new_l = overrides[w]
            stats["override"] += 1
        else:
            new_l = smart_lemmatize(w, morph, adj_form_to_lemmas, extra_adj_forms, stats)
            if new_l in PREFER_OY_ADJS:
                new_l = PREFER_OY_ADJS[new_l]
                stats["fix_prefer_oy_adj"] += 1
        clean_lemmas[w] = new_l
        wn = norm_yo(w)
        if wn != w and wn not in clean_lemmas:
            clean_lemmas[wn] = overrides.get(wn, new_l)

        old_l = raw_lemmas.get(w)
        if old_l is not None and norm_yo(old_l.lower()) != new_l and len(changed_samples) < 200:
            changed_samples.append((w, old_l, new_l))

    # Add protected Russian compound toponym forms (multi-hyphen cities like ростов-на-дону)
    for w, l in COMPOUND_TOPONYM_FORMS.items():
        clean_lemmas[w] = l
        stats["compound_toponym"] += 1

    # v0.3.1: Repair OOV artifacts that poison the dictionary-verified suffix fallback.
    protected = set(overrides) | set(CORE_EXTRA_WORDS) | set(COMPOUND_TOPONYM_FORMS) | set(clean_types_keys(raw_types))
    known_cache: dict[str, bool] = {}

    def oc_known(word: str) -> bool:
        hit = known_cache.get(word)
        if hit is None:
            hit = any(is_in_opencorpora(p) for p in morph.parse(word))
            known_cache[word] = hit
        return hit

    # (a) OOV masculine genitive forms stored as their own lemma (картхолдера -> картхолдер, ледобура -> ледобур):
    #     word is unknown to OpenCorpora, ends with -а, base is a canonical masc nominative non-PropN noun,
    #     and pymorphy recognizes gent-of-base among its parses.
    for w in sorted(clean_lemmas):
        if w in protected or clean_lemmas[w] != w or len(w) < 5 or not w.endswith("а") or "-" in w:
            continue
        base = w[:-1]
        if base[-1] not in CONSONANTS or clean_lemmas.get(base) != base or oc_known(w):
            continue
        pb = morph.parse(base)[0]
        if (
            norm_yo(pb.normal_form) == base
            and pb.tag.POS == "NOUN"
            and "masc" in pb.tag
            and "nomn" in pb.tag
            and not (any(g in pb.tag for g in ("Name", "Surn", "Patr")) and base.endswith(("ов", "ев", "ин", "ын")))
            and (not oc_known(base) or not any(g in pb.tag for g in ("Name", "Patr")))
            and any(norm_yo(p.normal_form) == base and "gent" in p.tag for p in morph.parse(w))
        ):
            # v0.5.0: When base is a real OpenCorpora noun (e.g. хорёк -> gent хорька, NOT хорека),
            # verify that w actually matches its inflected singular genitive (prevents fleeting-vowel
            # collisions like хорека -> хорек).
            if oc_known(base):
                gent_inf = pb.inflect({"gent", "sing"})
                if not gent_inf or norm_yo(gent_inf.word.lower()) != w:
                    continue
            clean_lemmas[w] = base
            stats["fix_oov_masc_gent_self_lemma"] += 1

    # (b) Truncated OOV fragments (кресл, метл, академи, алюмини): the form is unknown to OpenCorpora, but appending
    #     a single vowel/soft sign yields a real dictionary word. Such fragments are dropped instead of being trusted
    #     as canonical lemmas (кресл) or mapped to invented lemmas (метл -> метло).
    fragments: list[str] = []
    for w in sorted(clean_lemmas):
        if w in protected or len(w) < 3 or "-" in w or oc_known(w):
            continue
        lm = clean_lemmas[w]
        if lm != w and oc_known(lm):
            continue
        if any((w + v) in clean_lemmas and oc_known(w + v) for v in ("о", "а", "я", "ы", "и", "ь", "е")):
            fragments.append(w)
    for w in fragments:
        del clean_lemmas[w]
    stats["drop_oov_fragment"] = len(fragments)

    # (c) Repair OOV fake feminine -а hallucinations on plural/oblique forms of attested masculine nouns
    #     (e.g. ретиноиды->ретиноид, автобаферы->автобафер, аквашузы->аквашуз, гейнеры->гейнер,
    #      гидролаты->гидролат, гриндерсы->гриндерс, маффины->маффин): when the predicted feminine -а lemma
    #     is NOT itself attested as a self-lemma in clean_lemmas or OpenCorpora, while base = lm[:-1] IS
    #     an attested masculine lemma (directly or via base+"ов" -> base).
    hard_protected = set(overrides) | set(CORE_EXTRA_WORDS) | set(COMPOUND_TOPONYM_FORMS)
    oov_femn_name_fixed = 0
    for w in sorted(clean_lemmas):
        if w in hard_protected or "-" in w or oc_known(w):
            continue
        lm = clean_lemmas[w]
        if lm == w or not lm.endswith("а") or len(lm) < 5:
            continue
        if clean_lemmas.get(lm) == lm or oc_known(lm):
            continue
        base = lm[:-1]
        if base[-1] not in CONSONANTS or not w.startswith(base):
            continue
        if w[len(base):] not in ("ы", "ами", "ам", "ах", "е", "ом", "у"):
            continue
        if not (clean_lemmas.get(base) == base or clean_lemmas.get(base + "ов") == base):
            continue
        ps = morph.parse(w)
        if ps and not is_in_opencorpora(ps[0]) and "femn" in ps[0].tag and norm_yo(ps[0].normal_form) == lm:
            clean_lemmas[w] = base
            clean_lemmas.setdefault(base, base)
            oov_femn_name_fixed += 1
    stats["fix_oov_fake_femn_name"] = oov_femn_name_fixed

    # (c2) Guard OOV surnames & unattested nouns ending in -ов (абдульманов->абдульман, авторханов->авторхан,
    #      арлазоров->арлазор, батрутдинов->батрутдин): when stripping -ов yields a stem that is neither
    #      known to OpenCorpora nor attested as a self-lemma in clean_lemmas, keep the original token intact.
    oov_unatt_ov_fixed = 0
    for w in sorted(clean_lemmas):
        if w in protected or "-" in w or oc_known(w):
            continue
        lm = clean_lemmas[w]
        if lm != w and w.endswith("ов") and lm == w[:-2]:
            if clean_lemmas.get(lm) != lm and not oc_known(lm):
                clean_lemmas[w] = w
                oov_unatt_ov_fixed += 1
    stats["fix_oov_unattested_ov"] = oov_unatt_ov_fixed

    # (c3) v0.6.1: Guard OOV feminine -ка / -ки words falsely predicted as unattested masculine -ок
    #      (теплопушка->теплопушок, термоголовка->термоголовок, вебка->вебок, паетки->паеток),
    #      while preserving real attested masculine -ок nouns (грызунка->грызунок, гермомешки->гермомешок).
    oov_ka_ok_fixed = 0
    for w in sorted(clean_lemmas):
        if w in hard_protected or "-" in w or len(w) < 5 or oc_known(w):
            continue
        lm = clean_lemmas[w]
        if lm == w or not lm.endswith("ок") or not w.endswith(("ка", "ки")):
            continue
        if w[:-2] != lm[:-2]:
            continue
        if clean_lemmas.get(lm) != lm and not oc_known(lm):
            if w.endswith("ка"):
                clean_lemmas[w] = w
            else:
                fem_sg = w[:-1] + "а"
                clean_lemmas[w] = fem_sg if clean_lemmas.get(fem_sg) == fem_sg else w
            oov_ka_ok_fixed += 1
    stats["fix_oov_unattested_ka_ok"] = oov_ka_ok_fixed

    # (e) v0.4.3: OOV productive -ость/-есть & -тель nouns left as self-lemma by Rule 1d
    #     (износостойкости->износостойкость, кибербезопасности->кибербезопасность,
    #      полотенцесушители->полотенцесушитель, жиросжигатели->жиросжигатель).
    oov_osti_teli_fixed = 0
    for w in sorted(clean_lemmas):
        if w in hard_protected or clean_lemmas[w] != w or "-" in w or oc_known(w):
            continue
        base = ""
        if w.endswith(("ости", "ести")) and len(w) >= 7:
            base = w[:-1] + "ь"
        elif w.endswith(("остью", "естью")) and len(w) >= 8:
            base = w[:-2] + "ь"
        else:
            for suf in ("телями", "телей", "телям", "телях", "телем", "тели", "теля", "телю", "теле"):
                if w.endswith(suf) and len(w) - len(suf) >= 3:
                    cand = w[:-len(suf)] + "тель"
                    if clean_lemmas.get(cand) == cand:
                        base = cand
                        break
        if base and clean_lemmas.get(base) == base:
            clean_lemmas[w] = base
            oov_osti_teli_fixed += 1
    stats["fix_oov_osti_teli"] = oov_osti_teli_fixed

    # (f) v0.4.3: OOV -у after consonant left as self-lemma by Rule 1e when attested base exists
    #     (сидушку->сидушка, изоленту->изолента, термопасту->термопаста, блютузу->блютуз, фаркопу->фаркоп).
    #     Vowel+-у (шоу, эскроу, абрау, арроу) and unattested bases (тофу, тирамису, какаду) stay untouched.
    oov_u_fixed = 0
    for w in sorted(clean_lemmas):
        if w in hard_protected or clean_lemmas[w] != w or len(w) < 5 or "-" in w or not w.endswith("у") or oc_known(w):
            continue
        if w[-2] not in CONSONANTS:
            continue
        cand_a = w[:-1] + "а"
        cand_m = w[:-1]
        if clean_lemmas.get(cand_a) == cand_a:
            clean_lemmas[w] = cand_a
            oov_u_fixed += 1
        elif (
            len(cand_m) >= 5
            and clean_lemmas.get(cand_m) == cand_m
            and any(clean_lemmas.get(cand_m + suf) == cand_m for suf in ("а", "ом", "е", "ов"))
        ):
            clean_lemmas[w] = cand_m
            oov_u_fixed += 1
    stats["fix_oov_consonant_u"] = oov_u_fixed

    # (g) v0.4.3: OOV -нн* adjectival participles left as self-lemma by Rule 1b when -нный exists
    #     (парфюмированная->парфюмированный, анимированные->анимированный, восьмигранная->восьмигранный).
    oov_prtf_nny_fixed = 0
    nny_sufs = ("нными", "нного", "нному", "нная", "нное", "нные", "нной", "нную", "нным", "нных", "нном")
    for w in sorted(clean_lemmas):
        if w in hard_protected or clean_lemmas[w] != w or len(w) < 7 or "-" in w or oc_known(w):
            continue
        for suf in nny_sufs:
            if w.endswith(suf):
                base = w[:-len(suf)] + "нный"
                if len(base) >= 7 and clean_lemmas.get(base) == base:
                    clean_lemmas[w] = base
                    oov_prtf_nny_fixed += 1
                break
    stats["fix_oov_prtf_nny"] = oov_prtf_nny_fixed

    # (g2) v0.4.4: Repair adjectives ending in -овой/-евой/-овым/-евым/-овых/-евых/-овыми/-евыми/-овом/-евом
    #      hijacked by -ов/-ев surnames in OpenCorpora/pymorphy3 (духовой->духов, пылевым->пылев, световым->светов,
    #      черновым->чернов, гиалуроновой->гиалуронов, галогеновым->галогенов, гидрогелевых->гидрогелев,
    #      неодимовым->неодимов, флизелиновой->флизелинов, кевларовой->кевларов, тепловыми->теплов, лавровым->лавров).
    #      Strictly preserves inanimate common nouns ending in -ов/-ев (островом->остров, нагревом->нагрев, кузовом->кузов)
    #      and pure high-frequency Russian surnames without productive adjective use.
    adj_surn_fixed = 0
    adj_surn_endings = (
        "овой", "евой", "овым", "евым", "овых", "евых", "овыми", "евыми",
        "овом", "евом", "овому", "евому", "ового", "евого", "овую", "евую",
        "овая", "евая", "овое", "евое", "овые", "евые",
    )
    adj_surn_protect = frozenset({"платонов", "летов", "лесков", "шведов", "царев"})
    for w in sorted(clean_lemmas):
        if w in hard_protected or "-" in w:
            continue
        lm = clean_lemmas[w]
        if lm == w or lm in adj_surn_protect:
            continue
        for end in adj_surn_endings:
            if w.endswith(end) and len(w) > len(end) + 1:
                stem = w[:-len(end)] + end[:2]
                if lm != stem:
                    break
                ps_stem = morph.parse(stem)
                if any(
                    p.tag.POS == "NOUN"
                    and "inan" in p.tag
                    and "nomn" in p.tag
                    and not any(g in p.tag for g in ("Surn", "Name", "Patr", "Geox"))
                    and p.score >= 0.1
                    for p in ps_stem
                ):
                    break
                valid_cands = (stem + "ый", stem + "ой")
                ps_w = morph.parse(w)
                dict_surn_w = any(has_pure_dict_parse(p) and "Surn" in p.tag for p in ps_w)
                real_adj = ""
                if dict_surn_w:
                    # For real OpenCorpora surnames (e.g. Каменевой, Вороновой, Кореневой, Котовой,
                    # Крыловой, Журавлёвой, Сурковой), ONLY switch to adjective when BOTH:
                    #   1) OpenCorpora itself attests a non-possessive ADJF parse for w matching stem+ый/ой
                    #      (guaranteeing consistent lemma + morph tags), AND
                    #   2) the adjective lemma (or its clear masc/femn/plur/neut form) is actually attested
                    #      in our frequency-filtered clean_lemmas (protecting common surnames whose botanical/
                    #      zoological adjective homonyms like дятловый/чижовый/гребенщиковый are rare).
                    dict_adj_cands = [
                        norm_yo(p.normal_form)
                        for p in ps_w
                        if (
                            has_pure_dict_parse(p)
                            and p.tag.POS == "ADJF"
                            and "Poss" not in p.tag
                            and not any(g in p.tag for g in ("Arch", "Infr", "Slng", "Dist"))
                            and norm_yo(p.normal_form) in valid_cands
                        )
                    ]
                    if dict_adj_cands:
                        for cand in valid_cands:
                            if cand in dict_adj_cands and clean_lemmas.get(cand) == cand:
                                real_adj = cand
                                break
                        if not real_adj:
                            for probe in (stem + "ого", stem + "ая", stem + "ые", stem + "ое"):
                                pl = clean_lemmas.get(probe, "")
                                if pl in dict_adj_cands:
                                    real_adj = pl
                                    break
                else:
                    # For OOV words falsely predicted as surnames (e.g. гиалуроновой, галогеновым,
                    # кевларовой, неодимовым, флизелиновой, стрейчевой, полиэстеровой), require
                    # a non-possessive ADJF parse matching an attested adjective lemma.
                    adj_cands = {
                        norm_yo(p.normal_form)
                        for p in ps_w
                        if p.tag.POS == "ADJF" and "Poss" not in p.tag and norm_yo(p.normal_form) in valid_cands
                    }
                    for cand in valid_cands:
                        if cand in adj_cands and clean_lemmas.get(cand) == cand:
                            real_adj = cand
                            break
                    if not real_adj and adj_cands:
                        for probe in (stem + "ого", stem + "ая", stem + "ые", stem + "ое"):
                            pl = clean_lemmas.get(probe, "")
                            if pl in adj_cands:
                                real_adj = pl
                                break
                if real_adj:
                    real_adj = PREFER_OY_ADJS.get(real_adj, real_adj)
                    clean_lemmas[w] = real_adj
                    adj_surn_fixed += 1
                break
    stats["fix_adj_vs_surname"] = adj_surn_fixed

    # (g3) v0.6.6: Repair OOV adjectives hijacked to stressed -ой by pymorphy3 UnknownPrefixAnalyzer:
    #      1) *-овое / *-евое parsed as NOUN loct of "вой" (нюдовое->нюдовой, денимовое->денимовой,
    #         купровое->купровой, шипровое->шипровой, удовое->удовой, тафтовое->тафтовой);
    #      2) oblique/feminine/plural forms mapped to an unattested -ой lemma (пейнтбольная->пейнтбольной,
    #         орбибольная->орбибольной, легкосплавная->легкосплавной, бэушные->бэушной, спотовые->спотовой)
    #         when the matching -ый lemma is directly attested as a self-lemma in clean_lemmas.
    #      Real -ой compounds (термоклеевая->термоклеевой, светошумовая->светошумовой, укрывное->укрывной,
    #      тяжелобольных->тяжелобольной) remain intact.
    oov_unknown_prefix_oy_fixed = 0
    replaced_oy_lemmas: dict[str, str] = {}
    prefer_oy_vals = set(PREFER_OY_ADJS.values())
    oy_adj_endings = ("ая", "ое", "ые", "ого", "ую", "ых", "ым", "ыми", "ому", "ом")
    for w in sorted(clean_lemmas):
        if w in hard_protected or "-" in w or oc_known(w):
            continue
        lm = clean_lemmas[w]
        if lm == w or not lm.endswith("ой") or len(lm) < 6 or lm in prefer_oy_vals:
            continue
        if not w.endswith(oy_adj_endings):
            continue
        ps = morph.parse(w)
        if not ps or is_in_opencorpora(ps[0]):
            continue
        if not any(u[0].__class__.__name__ == "UnknownPrefixAnalyzer" for u in ps[0].methods_stack):
            continue
        cand_yy = lm[:-2] + "ый"
        if (
            ps[0].tag.POS == "NOUN"
            and "loct" in ps[0].tag
            and lm == w[:-1] + "й"
            and w.endswith(("овое", "евое"))
            and w != "кожевое"
            and len(w) >= 7
        ):
            clean_lemmas[w] = cand_yy
            clean_lemmas.setdefault(cand_yy, cand_yy)
            replaced_oy_lemmas[lm] = cand_yy
            oov_unknown_prefix_oy_fixed += 1
        elif clean_lemmas.get(cand_yy) == cand_yy and lm not in clean_lemmas and not oc_known(lm):
            clean_lemmas[w] = cand_yy
            replaced_oy_lemmas[lm] = cand_yy
            oov_unknown_prefix_oy_fixed += 1
    stats["fix_oov_unknown_prefix_oy"] = oov_unknown_prefix_oy_fixed

    # (h) v0.4.3: Merge curated modern Russian lexicon (2018-2026) across lemmas & adj_forms.
    #     Priority inside modern layer: invariables -> nouns -> adjectives -> verbs.
    #     Never overwrites real OpenCorpora entries except explicit MODERN_OC_FORCE_FORMS.
    modern_claimed: set[str] = set()
    modern_added = 0
    modern_updated = 0

    def register_modern(form: str, lemma: str) -> None:
        nonlocal modern_added, modern_updated
        if not form or form in modern_claimed or form in overrides:
            return
        cur = clean_lemmas.get(form)
        if cur is None:
            clean_lemmas[form] = lemma
            modern_claimed.add(form)
            modern_added += 1
        elif cur == lemma:
            modern_claimed.add(form)
        elif form in modern_lex.MODERN_OC_FORCE_FORMS or not oc_known(form):
            clean_lemmas[form] = lemma
            modern_claimed.add(form)
            modern_updated += 1

    for item in modern_lex.MODERN_INVARIABLES:
        w = item[0]
        register_modern(w, w)
    for spec in modern_lex.MODERN_NOUNS:
        for f in modern_lex.noun_lemma_forms(spec):
            register_modern(f, spec.lemma)
    for aspec in modern_lex.MODERN_ADJS:
        skip = set(aspec.skip_forms)
        a_forms = modern_lex.decline_modern_adj(aspec.lemma)
        for f in a_forms:
            if f and f not in skip:
                register_modern(f, aspec.lemma)
        lm = aspec.lemma
        clean_adj[f"{lm}|masc|sing"] = a_forms[0]
        clean_adj[f"{lm}|femn|sing"] = a_forms[6]
        clean_adj[f"{lm}|neut|sing"] = a_forms[12]
        clean_adj[f"{lm}||plur"] = a_forms[18]
        if lm.endswith("ый"):
            replaced_oy_lemmas[lm[:-2] + "ой"] = lm
    for vspec in modern_lex.MODERN_VERBS:
        for f in sorted(modern_lex.conjugate_modern_verb(vspec)):
            register_modern(f, vspec.lemma)
    stats["modern_ru_added"] = modern_added
    stats["modern_ru_updated"] = modern_updated

    # Prune ghost -ой entries from clean_adj when all their forms were migrated to -ый in (g3)/(h).
    if replaced_oy_lemmas:
        live_lemmas = set(clean_lemmas.values())
        pruned_oy_adj = 0
        for old_oy, new_yy in replaced_oy_lemmas.items():
            if old_oy in live_lemmas or oc_known(old_oy):
                continue
            for suffix in ("masc|sing", "femn|sing", "neut|sing", "|plur"):
                old_k = f"{old_oy}|{suffix}"
                form_val = clean_adj.pop(old_k, None)
                if form_val is not None:
                    pruned_oy_adj += 1
                    new_k = f"{new_yy}|{suffix}"
                    if suffix == "masc|sing":
                        clean_adj.setdefault(new_k, new_yy)
                    else:
                        clean_adj.setdefault(new_k, form_val)
        stats["prune_ghost_oy_adj_forms"] = pruned_oy_adj

    # (d) Ensure every known canonical target lemma (e.g. выдача from выдачи->выдача) is self-present in clean_lemmas
    #     so dictionary-verified suffix fallback & paradigm inference can match its unseen oblique forms (выдачей->выдача).
    added_canon = 0
    for target in sorted(set(clean_lemmas.values())):
        if target not in clean_lemmas and CYR_WORD_RE.fullmatch(target) and oc_known(target):
            clean_lemmas[target] = target
            added_canon += 1
    stats["ensure_canonical_target_lemma"] = added_canon

    # (i) v0.6.3: Materialize strictly unambiguous pure-OpenCorpora past & 3rd-person finite verb forms
    #     for standard INFN lemmas already attested in clean_lemmas (every pure dictionary parse of wf
    #     must be VERB with the exact normalized lemma lm — zero cross-POS or cross-lemma collisions).
    verb_forms_added = 0
    verb_inflect_slots = (
        {"past", "masc", "sing"},
        {"past", "femn", "sing"},
        {"past", "neut", "sing"},
        {"past", "plur"},
        {"3per", "sing", "indc"},
        {"3per", "plur", "indc"},
    )
    bad_verb_tags = ("Infr", "Slng", "Arch", "Dist", "Erro")
    for lm in sorted(set(clean_lemmas.values())):
        if "-" in lm or len(lm) < 4:
            continue
        verb_p = None
        for p in morph.parse(lm):
            if (
                has_pure_dict_parse(p)
                and p.tag.POS == "INFN"
                and norm_yo(p.normal_form) == lm
                and not any(g in p.tag for g in bad_verb_tags)
            ):
                verb_p = p
                break
        if verb_p is None:
            continue
        for grams in verb_inflect_slots:
            inf = verb_p.inflect(grams)
            if not inf or not inf.word:
                continue
            wf = norm_yo(inf.word.lower())
            if len(wf) < 4 or "-" in wf or wf in clean_lemmas or wf in overrides or not CYR_WORD_RE.fullmatch(wf):
                continue
            ps_w = [q for q in morph.parse(wf) if has_pure_dict_parse(q)]
            if not ps_w:
                continue
            if not all(q.tag.POS == "VERB" and norm_yo(q.normal_form) == lm for q in ps_w):
                continue
            clean_lemmas[wf] = lm
            verb_forms_added += 1
    stats["supplement_core_verb_forms"] = verb_forms_added

    # Re-apply overrides last so ё-variants or toponyms can never overwrite an explicit override
    for w, l in overrides.items():
        if CYR_OVERRIDE_RE.fullmatch(w):
            clean_lemmas[w] = l

    # Merge auto-derived PRTF agreement paradigms without overwriting curated adj_forms
    prtf_adj_added = 0
    for k, v in extra_adj_forms.items():
        if k not in clean_adj:
            clean_adj[k] = v
            prtf_adj_added += 1

    # Merge required product types (fills missing or fixes known broken gender/number entries)
    clean_types: dict[str, tuple[str, str]] = {
        k.lower(): (str(v.get("gender") or ""), str(v.get("number") or ""))
        for k, v in raw_types.items()
        if k
    }
    # v0.5.0 / v0.6.1: Fix single-word product types whose raw gender/number came from an oblique homonym
    # or OOV guesser artifact (e.g. парка->masc, носок->femn/plur, душ->femn/plur, шлифмашина->masc/sing,
    # рашгард->femn/plur, бандана->masc/sing, кнопки->femn/sing, автобаферы->femn/sing).
    modern_type_map = {
        s.lemma: ("" if s.kind == "pltm" else s.gender, "plur" if s.kind == "pltm" else "sing")
        for s in modern_lex.MODERN_NOUNS
    }
    types_gender_fixed = 0
    for t_name, (t_gen, t_num) in list(clean_types.items()):
        if " " in t_name or "-" in t_name:
            continue
        tn = norm_yo(t_name)
        if tn in modern_type_map:
            new_gn = modern_type_map[tn]
            if new_gn != (t_gen, t_num) and new_gn[1]:
                clean_types[t_name] = new_gn
                types_gender_fixed += 1
            continue

        dict_parses = [
            p for p in morph.parse(t_name)
            if has_pure_dict_parse(p) and p.tag.POS == "NOUN" and "nomn" in p.tag
        ]
        if dict_parses:
            sing_genders = {
                str(p.tag.gender)
                for p in dict_parses
                if "sing" in p.tag and norm_yo(p.normal_form) == tn and p.tag.gender in ("masc", "femn", "neut")
            }
            has_dict_plur = any("plur" in p.tag for p in dict_parses)
            if len(sing_genders) == 1 and not (t_num == "plur" and has_dict_plur):
                true_g = next(iter(sing_genders))
                if (true_g, "sing") != (t_gen, t_num):
                    clean_types[t_name] = (true_g, "sing")
                    types_gender_fixed += 1
                continue
            if not sing_genders and t_num == "sing" and all("plur" in p.tag for p in dict_parses):
                clean_types[t_name] = ("", "plur")
                types_gender_fixed += 1
                continue
        else:
            # OOV single-word Cyrillic product type with obviously inverted gender/number from raw dump
            if len(tn) >= 4 and CYR_WORD_RE.fullmatch(tn) and any(ch in VOWELS for ch in tn):
                if tn[-1] in CONSONANTS and tn[-1] != "й" and (t_gen == "femn" or t_num == "plur"):
                    clean_types[t_name] = ("masc", "sing")
                    types_gender_fixed += 1
                elif len(tn) >= 5 and tn.endswith("а") and tn[-2] in CONSONANTS and t_gen == "masc" and t_num == "sing":
                    clean_types[t_name] = ("femn", "sing")
                    types_gender_fixed += 1
                elif len(tn) >= 5 and tn.endswith("ы") and tn[-2] in CONSONANTS and t_num == "sing":
                    clean_types[t_name] = ("", "plur")
                    types_gender_fixed += 1
    stats["fix_types_gender"] = types_gender_fixed
    for t_name, (t_gen, t_num) in REQUIRED_TYPES.items():
        clean_types[t_name] = (t_gen, t_num)

    # Build v0.3 compact morphology, homonym candidates, and inflection paradigms
    bad_let_god = [
        (w, l) for w, l in clean_lemmas.items()
        if "лет" in w and "год" in l and w != "лет" and not w.endswith("летие")
    ]
    if bad_let_god:
        raise RuntimeError(f"Broken *лет*->*год* entries detected in clean_lemmas: {bad_let_god[:10]}")

    print("[build] Building v0.3 morph.tsv.gz & alt_lemmas.tsv.gz...", flush=True)
    morph_map, alt_map, alt_gender_map = build_morph_and_alt_lemmas(clean_lemmas, clean_types, morph)
    print(f"[build] morph={len(morph_map):,}, alt_lemmas={len(alt_map):,} ({time.monotonic()-t0:.1f}s)", flush=True)

    preserved_alt_nouns: set[str] = set()
    for w in modern_lex.MODERN_OC_FORCE_FORMS:
        if clean_lemmas.get(w) not in MODERN_PRESERVE_OC_ALT_LEMMAS:
            continue
        ent = alt_map.get(w, "")
        for part in ent.split("|"):
            fields = part.split(":")
            if len(fields) >= 2 and fields[1] == "NOUN" and fields[0]:
                preserved_alt_nouns.add(fields[0])

    print("[build] Building v0.3 paradigms.tsv.gz...", flush=True)
    paradigms_list, paradigm_words, yo_rows = build_paradigms(
        clean_lemmas, clean_types, morph, extra_lemmas=preserved_alt_nouns
    )
    print(f"[build] paradigms={len(paradigms_list):,}, inflectable_lemmas={len(paradigm_words):,}, yo_slot_rows={len(yo_rows):,} ({time.monotonic()-t0:.1f}s)", flush=True)

    yo_suppl = supplement_yo_ambig_adj_forms(morph_map, alt_map, alt_gender_map, paradigms_list, paradigm_words, morph)
    print(f"[build] Supplemented {yo_suppl:,} inflected е/ё homograph forms into morph.tsv.gz (morph={len(morph_map):,}, alt_lemmas={len(alt_map):,})", flush=True)

    infn_suppl = supplement_unambig_oc_infinitives(morph_map, clean_lemmas, morph)
    stats["supplement_unambig_oc_infn"] = infn_suppl
    print(f"[build] Supplemented {infn_suppl:,} unambiguous OpenCorpora INFN forms into morph.tsv.gz (morph={len(morph_map):,})", flush=True)

    # Save compact .tsv.gz files
    DATA_DIR.mkdir(parents=True, exist_ok=True)
    write_tsv_gz(DATA_DIR / "lemmas.tsv.gz", sorted((w, l) for w, l in clean_lemmas.items()))
    write_tsv_gz(DATA_DIR / "adj_forms.tsv.gz", sorted((k, v) for k, v in clean_adj.items()))
    write_tsv_gz(
        DATA_DIR / "types.tsv.gz",
        sorted((k, g, n) for k, (g, n) in clean_types.items()),
    )
    write_tsv_gz(
        DATA_DIR / "morph.tsv.gz",
        sorted((w, f"{bits:x}") for w, bits in morph_map.items()),
    )
    alt_rows: list[tuple[str, ...]] = sorted((w, val) for w, val in alt_map.items())
    alt_rows.extend(("#G", w, gval) for w, gval in sorted(alt_gender_map.items()))
    write_tsv_gz(DATA_DIR / "alt_lemmas.tsv.gz", alt_rows)
    paradigm_rows: list[tuple[str, ...]] = [
        ("P", str(pid), kind, str(strip), endings) for pid, kind, strip, endings in paradigms_list
    ]
    paradigm_rows.extend(
        ("W", lm, str(pid), f"{wflags:x}") for lm, pid, wflags in paradigm_words
    )
    paradigm_rows.extend(
        ("Y", lm, masks_csv) for lm, masks_csv in yo_rows
    )
    write_tsv_gz(DATA_DIR / "paradigms.tsv.gz", paradigm_rows)

    report = {
        "total_lemmas": len(clean_lemmas),
        "total_adj_forms": len(clean_adj),
        "prtf_adj_forms_added": prtf_adj_added,
        "total_types": len(clean_types),
        "total_morph": len(morph_map),
        "total_alt_lemmas": len(alt_map),
        "total_paradigms": len(paradigms_list),
        "total_paradigm_words": len(paradigm_words),
        "overrides_applied": len(overrides),
        "extra_words_added": extra_added,
        "rule_stats": dict(stats),
        "sizes_kb": {
            "lemmas.tsv.gz": round((DATA_DIR / "lemmas.tsv.gz").stat().st_size / 1024, 1),
            "adj_forms.tsv.gz": round((DATA_DIR / "adj_forms.tsv.gz").stat().st_size / 1024, 1),
            "types.tsv.gz": round((DATA_DIR / "types.tsv.gz").stat().st_size / 1024, 1),
            "morph.tsv.gz": round((DATA_DIR / "morph.tsv.gz").stat().st_size / 1024, 1),
            "alt_lemmas.tsv.gz": round((DATA_DIR / "alt_lemmas.tsv.gz").stat().st_size / 1024, 1),
            "paradigms.tsv.gz": round((DATA_DIR / "paradigms.tsv.gz").stat().st_size / 1024, 1),
        },
        "changed_vs_raw_sample": changed_samples[:60],
        "seconds": round(time.monotonic() - t0, 1),
    }
    (DATA_DIR / "build_report.json").write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print("[build] Done!", json.dumps({k: v for k, v in report.items() if k != "changed_vs_raw_sample"}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
