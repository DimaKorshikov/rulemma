"""Curated modern Russian lexicon (2018–2026) and deterministic morphological generator.

Covers everyday modern Russian vocabulary missing from OpenCorpora (~2015 freeze):
internet/social media slang, IT & AI terminology, video/streaming vocabulary,
modern everyday/media nouns, adjectives, verbs, and colloquialisms.

Generates:
- All inflected wordforms -> lemma mappings (lemmas.tsv.gz)
- 32-bit grammatical tag bitmasks (morph.tsv.gz)
- 12-slot NOUN & 26-slot ADJF paradigms (paradigms.tsv.gz)
- Gender/number agreement entries (adj_forms.tsv.gz)

Strictly general-language public Russian vocabulary (MIT, zero proprietary brand lists,
zero raw corpus excerpts).
"""
from __future__ import annotations

from dataclasses import dataclass

VELARS = set("гкх")
SIBILANTS = set("жшчщ")
VELARS_SIB = VELARS | SIBILANTS
VELARS_SIB_TS = VELARS_SIB | {"ц"}
VOWELS = set("аеёиоуыэюя")

CASE_ORDER = ("nomn", "gent", "datv", "accs", "ablt", "loct")


@dataclass(frozen=True)
class ModernNounSpec:
    lemma: str
    gender: str  # "masc" | "femn" | "neut" | "" (pltm)
    anim: bool = False
    kind: str = "auto"  # "auto" | "fixd" | "pltm" | "sgtm"
    fleeting: str = ""  # oblique stem when fleeting vowel drops (e.g. "переходничк" for "переходничок")
    gen_pl: str = ""    # optional explicit genitive plural override
    stressed_ablt: bool = False  # True for -ом/-ой after sibilant/ц (кринжом, физлицом, юрлицом)
    extra_forms: tuple[str, ...] = ()  # colloquial spelling variants mapped to lemma (not replacing paradigm)
    skip_forms: tuple[str, ...] = ()   # forms colliding with stronger general-Russian homonyms
    force: bool = False  # True to override broken/OOV entries (never overrides real OpenCorpora unless listed)


@dataclass(frozen=True)
class ModernAdjSpec:
    lemma: str
    skip_forms: tuple[str, ...] = ()
    force: bool = False


@dataclass(frozen=True)
class ModernVerbSpec:
    lemma: str
    conj: str  # "at" (-ать/-ять -> -аю), "it" (-ить -> -ю/-у/-ит), "ovat" (-овать -> -ую), "evat" (-евать -> -ую), "et" (-еть -> -ею), "nut" (-нуть -> -ну/-нет)
    refl: bool = False
    impr_stem: str = ""
    skip_impr: bool = False
    skip_forms: tuple[str, ...] = ()
    extra_forms: tuple[str, ...] = ()
    force: bool = False


# Forms where OpenCorpora (~2015) has a rare/archaic homonym or wrong parse that
# should yield to the dominant modern Russian word in clean_lemmas.
MODERN_OC_FORCE_FORMS: frozenset[str] = frozenset({
    "скуфа", "скуфы", "скуфу", "скуфом", "скуфе", "скуфов",
    "вайба", "вайбы", "вайбу", "вайбом", "вайбе", "вайбов",
    "рандом", "рандома", "рандому", "рандомом", "рандоме",
    "винда", "винды", "винде", "винду", "виндой",
    "спреем", "спрею", "спрее", "спрея", "спреев",
    "люксовое", "люксовая", "люксовые", "люксовый", "люксового", "люксовых",
    "пудровым", "пудровых", "пудровыми", "пудрового", "пудровой",
    "шаровым", "шаровыми", "шаровых",
    "трендовых", "трендовым", "трендовыми",
    "цельнозерновые", "цельнозерновой", "цельнозерновая", "цельнозерновое",
    "цельнозернового", "цельнозерновых", "цельнозерновым", "цельнозерновыми",
    "гайд", "гайды", "гайда", "гайдов", "джуны", "джунов", "джуна",
    "приграничье", "приграничья", "приграничью", "приграничьем",
    "принтами", "принтов", "принтах", "принтам",
    "опарышей", "опарыша", "опарыши",
    "кортизола", "кортизол",
    "буста", "бусте", "бусту", "бустом",
    "чела", "челу", "челом", "челы", "челов",
    # v0.5.0: dominant technical/general nouns & official abbreviations over rare OC homonyms
    "излив", "излива", "изливу", "изливом", "изливе", "изливы", "изливов",
    "вырыв", "вырыва", "вырыву", "вырывом", "вырыве",
    "пеллета", "пеллеты", "пеллете", "пеллету", "пеллетой", "пеллет", "пеллетам", "пеллетами", "пеллетах",
    "кофемашина", "кофемашины", "кофемашине", "кофемашину", "кофемашиной", "кофемашин", "кофемашинам", "кофемашинами", "кофемашинах",
    "инн",
    # v0.5.3: curated eval-corpus & inbox general-language fixes over OpenCorpora artifacts
    "каллета", "каллеты", "каллете", "каллету", "каллетой", "каллет", "каллетам", "каллетами", "каллетах",
    "роллета", "роллеты", "роллете", "роллету", "роллетой", "роллет", "роллетам", "роллетами", "роллетах",
    "пауч", "пауча", "паучу", "паучем", "пауче", "паучи", "паучей", "паучам", "паучами", "паучах",
    "коуш", "коуша", "коушу", "коушем", "коуше", "коуши", "коушей", "коушам", "коушами", "коушах",
    "левел", "левела", "левелу", "левелом", "левеле", "левелы", "левелов", "левелам", "левелами", "левелах",
    "легинсы", "легинсов", "легинсам", "легинсами", "легинсах",
    "леггинсы", "леггинсов", "леггинсам", "леггинсами", "леггинсах",
    "трусики", "трусиков", "трусикам", "трусиками", "трусиках",
    "беруши", "берушей", "берушам", "берушами", "берушах",
    "хромакей", "хромакея", "хромакею", "хромакеем", "хромакее", "хромакеи", "хромакеев",
    "липоевый", "липоевая", "липоевое", "липоевые", "липоевой", "липоевую", "липоевого", "липоевых",
    "койевый", "койевая", "койевое", "койевые", "койевой", "койевую", "койевого", "койевых",
    "холлофайберовый", "холлофайберовая", "холлофайберовое", "холлофайберовые", "холлофайберовых",
    "гурме", "тетра", "белоснежка", "белоснежки", "белоснежке", "белоснежку", "белоснежкой",
    "штангетка", "штангетки", "штангетке", "штангетку", "штангеткой", "штангеток", "штангеткам", "штангетками", "штангетках",
    "бутса", "бутсы", "бутсе", "бутсу", "бутсой", "бутс", "бутсам", "бутсами", "бутсах",
    "балетка", "балетки", "балетке", "балетку", "балеткой", "балеток", "балеткам", "балетками", "балетках",
    # v0.6.1: everyday/catalog modern nouns & adjectives missing or distorted in OpenCorpora
    "хамам", "хамама", "хамаму", "хамамом", "хамаме", "хамамы", "хамамов",
    "шале",
    "чабань", "чабани", "чабанью", "чабаней", "чабаням", "чабанями", "чабанях",
    "бокорезы", "бокорезов", "бокорезам", "бокорезами", "бокорезах",
    "грипса", "грипсы", "грипсе", "грипсу", "грипсой", "грипс", "грипсам", "грипсами", "грипсах", "грипсов",
    "типса", "типсы", "типсе", "типсу", "типсой", "типс", "типсам", "типсами", "типсах", "типсов",
    "гелевый", "гелевая", "гелевое", "гелевые", "гелевого", "гелевой", "гелевую", "гелевых", "гелевым", "гелевыми", "гелевом",
    "соленье", "соленья", "соленью", "соленьем", "солений", "соленьям", "соленьями", "соленьях",
    "пиньята", "пиньяты", "пиньяте", "пиньяту", "пиньятой", "пиньят", "пиньятам", "пиньятами", "пиньятах",
    "паетка", "паетки", "паетке", "паетку", "паеткой", "паеток", "паеткам", "паетками", "паетках",
    "пайетка", "пайетки", "пайетке", "пайетку", "пайеткой", "пайеток", "пайеткам", "пайетками", "пайетках",
    "дарсонваль", "дарсонваля", "дарсонвалю", "дарсонвалем", "дарсонвале", "дарсонвали", "дарсонвалей",
    "автозапчасть", "автозапчасти", "автозапчастей", "автозапчастям", "автозапчастями", "автозапчастях",
    "мезонить", "мезонити", "мезонитей", "мезонитям", "мезонитями", "мезонитях",
    "мобиль", "мобиля", "мобилю", "мобилем", "мобиле", "мобили", "мобилей",
    "дискошар", "дискошара", "дискошары", "дискошаров",
    "антицарапин", "антицарапина", "антицарапины", "антицарапинов",
    "гуаша", "киноа", "маршмеллоу", "васаби", "укулеле", "песто", "багги", "гриссини", "дзюдоги", "тахини", "фрисби",
    # v0.6.2: modern finance/retail/IT/construction terms (preserve femn Name homonym for грейс in alt_lemmas)
    "грейс", "грейса", "грейсу", "грейсом", "грейсе", "грейсы", "грейсов", "грейсам", "грейсами", "грейсах",
    "ритейлер", "ритейлера", "ритейлеру", "ритейлером", "ритейлере", "ритейлеры", "ритейлеров", "ритейлерам", "ритейлерами", "ритейлерах",
    "ретейлер", "ретейлера", "ретейлеру", "ретейлером", "ретейлере", "ретейлеры", "ретейлеров", "ретейлерам", "ретейлерами", "ретейлерах",
    # v0.6.5: general-language OC homonym/declension fixes (вагина, гальваника, кракелюр, муром, лыжероллер, эспадрилья)
    "вагина", "вагины", "вагине", "вагину", "вагиной", "вагинам", "вагинами", "вагинах",
    "гальваника", "гальваники", "гальванике", "гальванику", "гальваникой",
    "кракелюр", "кракелюра", "кракелюру", "кракелюром", "кракелюре", "кракелюры", "кракелюров", "кракелюрам", "кракелюрами", "кракелюрах",
    "муром", "мурома", "мурому", "муромом", "муроме",
    "лыжероллер", "лыжероллера", "лыжероллеру", "лыжероллером", "лыжероллере", "лыжероллеры", "лыжероллеров", "лыжероллерам", "лыжероллерами", "лыжероллерах",
    "эспадрилья", "эспадрильи", "эспадрилье", "эспадрилью", "эспадрильей", "эспадрилий", "эспадрильям", "эспадрильями", "эспадрильях",
    # v0.6.6: warehouse/medical/cultural general-language declension fixes (штабелер, никах)
    "штабелер", "штабелера", "штабелеру", "штабелером", "штабелере", "штабелеры", "штабелеров", "штабелерам", "штабелерами", "штабелерах",
    "никах", "никаха", "никаху", "никахом", "никахе", "никахи", "никахов", "никахам", "никахами", "никахах",
    # v0.8.0: dominant general-language/catalog forms over rare/prefix-analyzer OpenCorpora artifacts
    "биотин", "биотина", "биотину", "биотином", "биотине",
    "пребиотик", "пребиотика", "пребиотику", "пребиотиком", "пребиотике", "пребиотики", "пребиотиков", "пребиотикам", "пребиотиками", "пребиотиках",
    "пробиотик", "пробиотика", "пробиотику", "пробиотиком", "пробиотике", "пробиотики", "пробиотиков", "пробиотикам", "пробиотиками", "пробиотиках",
    "синбиотик", "синбиотика", "синбиотику", "синбиотиком", "синбиотике", "синбиотики", "синбиотиков", "синбиотикам", "синбиотиками", "синбиотиках",
    "симбиотик", "симбиотика", "симбиотику", "симбиотиком", "симбиотике", "симбиотики", "симбиотиков", "симбиотикам", "симбиотиками", "симбиотиках",
    "постбиотик", "постбиотика", "постбиотику", "постбиотиком", "постбиотике", "постбиотики", "постбиотиков", "постбиотикам", "постбиотиками", "постбиотиках",
    "метабиотик", "метабиотика", "метабиотику", "метабиотиком", "метабиотике", "метабиотики", "метабиотиков", "метабиотикам", "метабиотиками", "метабиотиках",
    "эубиотик", "эубиотика", "эубиотику", "эубиотиком", "эубиотике", "эубиотики", "эубиотиков", "эубиотикам", "эубиотиками", "эубиотиках",
    "психобиотик", "психобиотика", "психобиотику", "психобиотиком", "психобиотике", "психобиотики", "психобиотиков", "психобиотикам", "психобиотиками", "психобиотиках",
    "топик", "топика", "топику", "топиком", "топике", "топики", "топиков", "топикам", "топиками", "топиках",
    "анимаций", "анимациям", "анимациями", "анимациях",
    "запеканий", "запеканиям", "запеканиями", "запеканиях",
    # v0.8.1: cosmetic mist noun (мист, NOUN masc) over rare archaic OC "мистый"/"мистовый"
    "мист", "миста", "мисту", "мистом", "мисте", "мисты", "мистов", "мистам", "мистами", "мистах",
    # v0.8.2: declinable feminine noun калимба (musical instrument) over archaic OC Fixd masc parse
    "калимба",
})


# --- 1. Modern Nouns (internet/slang, IT/AI, media/video, everyday 2018-2026) ---
MODERN_NOUNS: tuple[ModernNounSpec, ...] = (
    # Internet slang, social media & youth speech
    ModernNounSpec("вайб", "masc", force=True),
    ModernNounSpec("кринж", "masc", stressed_ablt=True, extra_forms=("кринжем",), force=True),
    ModernNounSpec("рофл", "masc", force=True),
    ModernNounSpec("имба", "femn", gen_pl="имб", force=True),
    ModernNounSpec("скуф", "masc", anim=True, force=True),
    ModernNounSpec("краш", "masc", anim=True, force=True),
    ModernNounSpec("крашиха", "femn", anim=True, force=True),
    ModernNounSpec("душнила", "femn", anim=True, gen_pl="душнил", force=True),
    ModernNounSpec("токсик", "masc", anim=True, force=True),
    ModernNounSpec("нормис", "masc", anim=True, force=True),
    ModernNounSpec("альтушка", "femn", anim=True, gen_pl="альтушек", force=True),
    ModernNounSpec("зумер", "masc", anim=True, force=True),
    ModernNounSpec("миллениал", "masc", anim=True, force=True),
    ModernNounSpec("бумер", "masc", anim=True, force=True),
    ModernNounSpec("чилл", "masc", kind="sgtm", force=True),
    ModernNounSpec("флекс", "masc", force=True),
    ModernNounSpec("хайп", "masc", force=True),
    ModernNounSpec("хейт", "masc", kind="sgtm", force=True),
    ModernNounSpec("хейтер", "masc", anim=True, force=True),
    ModernNounSpec("абьюз", "masc", kind="sgtm", force=True),
    ModernNounSpec("абьюзер", "masc", anim=True, force=True),
    ModernNounSpec("буллинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("кибербуллинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("газлайтинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("гостинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("сталкинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("канселинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("редфлаг", "masc", force=True),
    ModernNounSpec("гринфлаг", "masc", force=True),
    ModernNounSpec("пранк", "masc", force=True),
    ModernNounSpec("пранкер", "masc", anim=True, force=True),
    ModernNounSpec("скам", "masc", kind="sgtm", force=True),
    ModernNounSpec("скамер", "masc", anim=True, force=True),
    ModernNounSpec("фейк", "masc", force=True),
    ModernNounSpec("дипфейк", "masc", force=True),
    ModernNounSpec("кликбейт", "masc", force=True),
    ModernNounSpec("спойлер", "masc"),
    ModernNounSpec("мем", "masc", force=True),
    ModernNounSpec("мемчик", "masc", force=True),
    ModernNounSpec("мемас", "masc", force=True),
    ModernNounSpec("пруф", "masc", force=True),
    ModernNounSpec("инфа", "femn", kind="sgtm", force=True),
    ModernNounSpec("крипота", "femn", kind="sgtm", force=True),
    ModernNounSpec("годнота", "femn", kind="sgtm", force=True),
    ModernNounSpec("кринжатина", "femn", kind="sgtm", force=True),
    ModernNounSpec("френдзона", "femn", force=True),
    ModernNounSpec("факап", "masc", force=True),
    ModernNounSpec("лайфхак", "masc", force=True),
    ModernNounSpec("лайфхакер", "masc", anim=True, force=True),
    ModernNounSpec("ноунейм", "masc", anim=True, force=True),
    ModernNounSpec("чел", "masc", anim=True, force=True),
    ModernNounSpec("челик", "masc", anim=True, force=True),
    ModernNounSpec("пофигизм", "masc", kind="sgtm", force=True),
    ModernNounSpec("прокрастинация", "femn", kind="sgtm", force=True),
    ModernNounSpec("прокрастинатор", "masc", anim=True, force=True),
    ModernNounSpec("фидбек", "masc", force=True),
    ModernNounSpec("фидбэк", "masc", force=True),
    ModernNounSpec("рандом", "masc", force=True),
    ModernNounSpec("конструктив", "masc", kind="sgtm", force=True),
    ModernNounSpec("копипаста", "femn", force=True),
    ModernNounSpec("оффтоп", "masc", force=True),
    ModernNounSpec("офтоп", "masc", force=True),
    ModernNounSpec("капча", "femn", gen_pl="капч", force=True),
    ModernNounSpec("мерч", "masc", force=True),
    ModernNounSpec("вишлист", "masc", force=True),
    ModernNounSpec("ресток", "masc", force=True),
    ModernNounSpec("оверсайз", "masc", force=True),
    ModernNounSpec("аутфит", "masc", force=True),
    ModernNounSpec("топчик", "masc", force=True),
    ModernNounSpec("челлендж", "masc", force=True),
    ModernNounSpec("челендж", "masc", force=True),
    ModernNounSpec("камбэк", "masc", force=True),
    ModernNounSpec("камбек", "masc", force=True),
    ModernNounSpec("мастхэв", "masc", force=True),
    ModernNounSpec("мастхев", "masc", force=True),
    ModernNounSpec("лайфстайл", "masc", kind="sgtm", force=True),
    ModernNounSpec("вайбкодинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("трендсеттер", "masc", anim=True, force=True),
    ModernNounSpec("ретрит", "masc", force=True),
    ModernNounSpec("детокс", "masc", force=True),
    ModernNounSpec("чекап", "masc", force=True),
    ModernNounSpec("биохакинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("глэмпинг", "masc", force=True),
    ModernNounSpec("глемпинг", "masc", force=True),
    ModernNounSpec("шоурум", "masc", force=True),
    ModernNounSpec("локдаун", "masc", force=True),
    ModernNounSpec("буст", "masc", force=True),

    # Video, streaming, social platforms & blogging
    ModernNounSpec("видос", "masc", force=True),
    ModernNounSpec("видосик", "masc", force=True),
    ModernNounSpec("обзорчик", "masc", force=True),
    ModernNounSpec("стрим", "masc", force=True),
    ModernNounSpec("стример", "masc", anim=True, force=True),
    ModernNounSpec("стримерша", "femn", anim=True, gen_pl="стримерш", force=True),
    ModernNounSpec("блогер", "masc", anim=True),
    ModernNounSpec("блогерша", "femn", anim=True, gen_pl="блогерш", force=True),
    ModernNounSpec("влог", "masc", force=True),
    ModernNounSpec("влогер", "masc", anim=True, force=True),
    ModernNounSpec("подкаст", "masc", force=True),
    ModernNounSpec("подкастер", "masc", anim=True, force=True),
    ModernNounSpec("рилс", "masc", force=True),
    ModernNounSpec("шортс", "masc", force=True),
    ModernNounSpec("сторис", "femn", kind="fixd", force=True),
    ModernNounSpec("инфлюенсер", "masc", anim=True, force=True),
    ModernNounSpec("коллаба", "femn", force=True),
    ModernNounSpec("донат", "masc", force=True),
    ModernNounSpec("донатер", "masc", anim=True, force=True),
    ModernNounSpec("подписон", "masc", force=True),
    ModernNounSpec("лайк", "masc", skip_forms=("лайка",)),
    ModernNounSpec("дизлайк", "masc", force=True),
    ModernNounSpec("репост", "masc", force=True),
    ModernNounSpec("коммент", "masc", force=True),
    ModernNounSpec("комментик", "masc", force=True),
    ModernNounSpec("телеграм", "masc", force=True),
    ModernNounSpec("телега", "femn"),
    ModernNounSpec("ютуб", "masc", force=True),
    ModernNounSpec("ютюб", "masc", force=True),
    ModernNounSpec("ютубчик", "masc", force=True),
    ModernNounSpec("ютубер", "masc", anim=True, force=True),
    ModernNounSpec("рутуб", "masc", force=True),
    ModernNounSpec("тикток", "masc", force=True),
    ModernNounSpec("тиктокер", "masc", anim=True, force=True),
    ModernNounSpec("инста", "femn", kind="sgtm", force=True),
    ModernNounSpec("ватсап", "masc", force=True),
    ModernNounSpec("воцап", "masc", force=True),
    ModernNounSpec("гугл", "masc", force=True),
    ModernNounSpec("голосовуха", "femn", force=True),
    ModernNounSpec("скрин", "masc", force=True),
    ModernNounSpec("скриншот", "masc", force=True),
    ModernNounSpec("аватарка", "femn", gen_pl="аватарок", force=True),
    ModernNounSpec("никнейм", "masc", force=True),
    ModernNounSpec("хэштег", "masc", force=True),
    ModernNounSpec("хештег", "masc", force=True),
    ModernNounSpec("тэг", "masc", force=True),
    ModernNounSpec("тред", "masc", force=True),
    ModernNounSpec("паблик", "masc", force=True),
    ModernNounSpec("чатик", "masc", force=True),
    ModernNounSpec("чатбот", "masc", force=True),
    ModernNounSpec("админ", "masc", anim=True),
    ModernNounSpec("модер", "masc", anim=True, force=True),
    ModernNounSpec("юзер", "masc", anim=True),
    ModernNounSpec("аккаунт", "masc"),
    ModernNounSpec("инфобокс", "masc", force=True),
    ModernNounSpec("инфоцыган", "masc", anim=True, gen_pl="инфоцыган", force=True),
    ModernNounSpec("инфобизнес", "masc", kind="sgtm", force=True),
    ModernNounSpec("нативка", "femn", gen_pl="нативок", force=True),
    ModernNounSpec("распаковочка", "femn", gen_pl="распаковочек", force=True),
    ModernNounSpec("новиночка", "femn", gen_pl="новиночек", force=True),
    ModernNounSpec("фишечка", "femn", gen_pl="фишечек", force=True),
    ModernNounSpec("фича", "femn", gen_pl="фич", force=True),
    ModernNounSpec("проблемка", "femn", gen_pl="проблемок", force=True),
    ModernNounSpec("моментик", "masc", force=True),
    ModernNounSpec("плюсик", "masc", force=True),
    ModernNounSpec("минусик", "masc", force=True),
    ModernNounSpec("эсэмэска", "femn", gen_pl="эсэмэсок", force=True),
    ModernNounSpec("фоточка", "femn", gen_pl="фоточек", force=True),
    ModernNounSpec("меточка", "femn", gen_pl="меточек", force=True),
    ModernNounSpec("настроечка", "femn", gen_pl="настроечек", force=True),
    ModernNounSpec("батареечка", "femn", gen_pl="батареечек", force=True),
    ModernNounSpec("масочка", "femn", gen_pl="масочек", force=True),
    ModernNounSpec("стороночка", "femn", gen_pl="стороночек", force=True),
    ModernNounSpec("размерчик", "masc", force=True),
    ModernNounSpec("дисплейчик", "masc", force=True),
    ModernNounSpec("контентмейкер", "masc", anim=True, force=True),
    ModernNounSpec("таргетолог", "masc", anim=True, force=True),
    ModernNounSpec("хайлайт", "masc", force=True),
    ModernNounSpec("таймлапс", "masc", force=True),
    ModernNounSpec("бэкстейдж", "masc", force=True),
    ModernNounSpec("бекстейдж", "masc", force=True),
    ModernNounSpec("мудборд", "masc", force=True),
    ModernNounSpec("гайд", "masc", force=True),
    ModernNounSpec("туториал", "masc", force=True),
    ModernNounSpec("чеклист", "masc", force=True),
    ModernNounSpec("роадмап", "masc", force=True),

    # IT, AI, gadgets, gaming & work culture
    ModernNounSpec("нейросеть", "femn", force=True),
    ModernNounSpec("нейронка", "femn", gen_pl="нейронок", force=True),
    ModernNounSpec("промпт", "masc", force=True),
    ModernNounSpec("промптинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("эмбеддинг", "masc", force=True),
    ModernNounSpec("файнтюн", "masc", force=True),
    ModernNounSpec("токен", "masc", force=True),
    ModernNounSpec("датасет", "masc", force=True),
    ModernNounSpec("пайплайн", "masc", force=True),
    ModernNounSpec("дашборд", "masc", force=True),
    ModernNounSpec("бэклог", "masc", force=True),
    ModernNounSpec("лендинг", "masc", force=True),
    ModernNounSpec("оффер", "masc", force=True),
    ModernNounSpec("онбординг", "masc", kind="sgtm", force=True),
    ModernNounSpec("кастдев", "masc", force=True),
    ModernNounSpec("тимлид", "masc", anim=True, force=True),
    ModernNounSpec("джун", "masc", anim=True, force=True),
    ModernNounSpec("мидл", "masc", anim=True, force=True),
    ModernNounSpec("сеньор", "masc", anim=True),
    ModernNounSpec("айтишник", "masc", anim=True, force=True),
    ModernNounSpec("разраб", "masc", anim=True, force=True),
    ModernNounSpec("ментор", "masc", anim=True),
    ModernNounSpec("менторинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("коуч", "masc", anim=True, force=True),
    ModernNounSpec("коучинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("сторителлинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("маркетплейс", "masc", force=True),
    ModernNounSpec("селлер", "masc", anim=True, force=True),
    ModernNounSpec("фулфилмент", "masc", force=True),
    ModernNounSpec("самовыкуп", "masc", force=True),
    ModernNounSpec("промокод", "masc", force=True),
    ModernNounSpec("кэшбэк", "masc", force=True),
    ModernNounSpec("кешбэк", "masc", force=True),
    ModernNounSpec("тайминг", "masc", force=True),
    ModernNounSpec("таймкод", "masc", force=True),
    ModernNounSpec("пресет", "masc", force=True),
    ModernNounSpec("бенчмарк", "masc", force=True),
    ModernNounSpec("троттлинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("гейминг", "masc", kind="sgtm", force=True),
    ModernNounSpec("геймплей", "masc", kind="sgtm", force=True),
    ModernNounSpec("геймпад", "masc", force=True),
    ModernNounSpec("тачпад", "masc", force=True),
    ModernNounSpec("трекпад", "masc", force=True),
    ModernNounSpec("мультитач", "masc", force=True),
    ModernNounSpec("саундбар", "masc", force=True),
    ModernNounSpec("девайс", "masc", force=True),
    ModernNounSpec("стилус", "masc", force=True),
    ModernNounSpec("ширик", "masc", force=True),
    ModernNounSpec("ультраширик", "masc", force=True),
    ModernNounSpec("фронталка", "femn", gen_pl="фронталок", force=True),
    ModernNounSpec("камерофон", "masc", force=True),
    ModernNounSpec("камерафон", "masc", force=True),
    ModernNounSpec("звонилка", "femn", gen_pl="звонилок", force=True),
    ModernNounSpec("менюшка", "femn", gen_pl="менюшек", force=True),
    ModernNounSpec("герцовка", "femn", gen_pl="герцовок", force=True),
    ModernNounSpec("операционка", "femn", gen_pl="операционок", force=True),
    ModernNounSpec("прошка", "femn", gen_pl="прошек", force=True),
    ModernNounSpec("повербанк", "masc", force=True),
    ModernNounSpec("пауэрбанк", "masc", force=True),
    ModernNounSpec("зарядник", "masc", force=True),
    ModernNounSpec("переходничок", "masc", fleeting="переходничк", force=True),
    ModernNounSpec("разъемчик", "masc", force=True),
    ModernNounSpec("вайфай", "masc", force=True),
    ModernNounSpec("блютуз", "masc", force=True),
    ModernNounSpec("винда", "femn", kind="sgtm", force=True),
    ModernNounSpec("линукс", "masc", force=True),
    ModernNounSpec("андроид", "masc", force=True),
    ModernNounSpec("айфон", "masc", force=True),
    ModernNounSpec("айпад", "masc", force=True),
    ModernNounSpec("макбук", "masc", force=True),
    ModernNounSpec("байк", "masc", skip_forms=("байка", "байке", "байки")),
    ModernNounSpec("велик", "masc", skip_forms=("велика", "великом")),
    ModernNounSpec("кикшеринг", "masc", force=True),
    ModernNounSpec("каршеринг", "masc", force=True),
    ModernNounSpec("шеринг", "masc", force=True),
    ModernNounSpec("коворкинг", "masc", force=True),
    ModernNounSpec("коливинг", "masc", force=True),
    ModernNounSpec("релокация", "femn", force=True),
    ModernNounSpec("релокант", "masc", anim=True, force=True),
    ModernNounSpec("удаленка", "femn", kind="sgtm", force=True),
    ModernNounSpec("удаленщик", "masc", anim=True, force=True),
    ModernNounSpec("фриланс", "masc", kind="sgtm", force=True),
    ModernNounSpec("фрилансер", "masc", anim=True, force=True),
    ModernNounSpec("митап", "masc", force=True),
    ModernNounSpec("воркшоп", "masc", force=True),
    ModernNounSpec("хакатон", "masc", force=True),
    ModernNounSpec("дедлайн", "masc", force=True),
    ModernNounSpec("созвон", "masc", force=True),
    ModernNounSpec("дейлик", "masc", force=True),
    ModernNounSpec("таска", "femn", gen_pl="тасок", force=True),
    ModernNounSpec("тикет", "masc", force=True),
    ModernNounSpec("спринт", "masc"),
    ModernNounSpec("апдейт", "masc", force=True),
    ModernNounSpec("апгрейд", "masc", force=True),
    ModernNounSpec("даунгрейд", "masc", force=True),
    ModernNounSpec("деплой", "masc", force=True),
    ModernNounSpec("бэкап", "masc", force=True),
    ModernNounSpec("бекап", "masc", force=True),
    ModernNounSpec("хотфикс", "masc", force=True),
    ModernNounSpec("багфикс", "masc", force=True),
    ModernNounSpec("рефакторинг", "masc", force=True),
    ModernNounSpec("парсер", "masc", force=True),
    ModernNounSpec("краулер", "masc", force=True),
    ModernNounSpec("фронтенд", "masc", force=True),
    ModernNounSpec("бэкенд", "masc", force=True),
    ModernNounSpec("фулстек", "masc", force=True),
    ModernNounSpec("девопс", "masc", force=True),
    ModernNounSpec("крипта", "femn", kind="sgtm", force=True),
    ModernNounSpec("криптобиржа", "femn", gen_pl="криптобирж", force=True),
    ModernNounSpec("криптовалюта", "femn", force=True),
    ModernNounSpec("биткоин", "masc", force=True),
    ModernNounSpec("биткойн", "masc", force=True),
    ModernNounSpec("майнинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("майнер", "masc", anim=True, force=True),
    ModernNounSpec("блокчейн", "masc", force=True),
    ModernNounSpec("стейкинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("трейдинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("дроппер", "masc", anim=True, force=True),
    ModernNounSpec("фишинг", "masc", kind="sgtm", force=True),
    ModernNounSpec("кибератака", "femn", force=True),
    ModernNounSpec("кибербезопасность", "femn", kind="sgtm", force=True),
    ModernNounSpec("кибермошенник", "masc", anim=True, force=True),
    ModernNounSpec("киберспорт", "masc", kind="sgtm", force=True),
    ModernNounSpec("киберспортсмен", "masc", anim=True, force=True),
    ModernNounSpec("лут", "masc", kind="sgtm", force=True),
    ModernNounSpec("лутбокс", "masc", force=True),
    ModernNounSpec("скин", "masc", force=True),
    ModernNounSpec("скинчик", "masc", force=True),
    ModernNounSpec("скилл", "masc", force=True),
    ModernNounSpec("читер", "masc", anim=True, force=True),
    ModernNounSpec("сервак", "masc", force=True),
    ModernNounSpec("комьюнити", "neut", kind="fixd", force=True),
    ModernNounSpec("фандом", "masc", force=True),
    ModernNounSpec("косплей", "masc", force=True),
    ModernNounSpec("косплеер", "masc", anim=True, force=True),
    ModernNounSpec("анимешник", "masc", anim=True, force=True),
    ModernNounSpec("дорама", "femn", force=True),
    ModernNounSpec("драмеди", "neut", kind="fixd", force=True),
    ModernNounSpec("стендап", "masc", force=True),
    ModernNounSpec("стендапер", "masc", anim=True, force=True),
    ModernNounSpec("барбер", "masc", anim=True, force=True),
    ModernNounSpec("барбершоп", "masc", force=True),
    ModernNounSpec("фудкорт", "masc", force=True),
    ModernNounSpec("стритфуд", "masc", force=True),
    ModernNounSpec("бариста", "masc", anim=True, kind="fixd", force=True),
    ModernNounSpec("смузи", "masc", kind="fixd", force=True),
    ModernNounSpec("худи", "neut", kind="fixd", force=True),
    ModernNounSpec("комбо", "neut", kind="fixd", force=True),

    # Modern everyday / media / technical nouns found across 2026 articles & video reviews
    ModernNounSpec("ламинат", "masc", force=True),
    ModernNounSpec("оверлок", "masc", force=True),
    ModernNounSpec("небулайзер", "masc", force=True),
    ModernNounSpec("райдер", "masc", force=True),
    ModernNounSpec("зум", "masc", force=True),
    ModernNounSpec("спрей", "masc", force=True),
    ModernNounSpec("принт", "masc", force=True),
    ModernNounSpec("вейп", "masc", force=True),
    ModernNounSpec("ковид", "masc", kind="sgtm", force=True),
    ModernNounSpec("утильсбор", "masc", force=True),
    ModernNounSpec("ливневка", "femn", gen_pl="ливневок", force=True),
    ModernNounSpec("мелатонин", "masc", kind="sgtm", force=True),
    ModernNounSpec("кортизол", "masc", kind="sgtm", force=True),
    ModernNounSpec("снек", "masc", force=True),
    ModernNounSpec("опарыш", "masc", anim=True, force=True),
    ModernNounSpec("госномер", "masc", force=True),
    ModernNounSpec("приграничье", "neut", force=True),
    ModernNounSpec("влагозащита", "femn", kind="sgtm", force=True),
    ModernNounSpec("термоусадка", "femn", gen_pl="термоусадок", force=True),
    ModernNounSpec("вторичка", "femn", kind="sgtm", force=True),
    ModernNounSpec("мусорка", "femn", gen_pl="мусорок", force=True),
    ModernNounSpec("постоянка", "femn", kind="sgtm", force=True),
    ModernNounSpec("клеммник", "masc", force=True),
    ModernNounSpec("фаркоп", "masc", force=True),
    ModernNounSpec("термопаста", "femn", force=True),
    ModernNounSpec("изолента", "femn", force=True),
    ModernNounSpec("сидушка", "femn", gen_pl="сидушек", force=True),
    ModernNounSpec("моделька", "femn", gen_pl="моделек", force=True),
    ModernNounSpec("наждачка", "femn", gen_pl="наждачек", force=True),
    ModernNounSpec("отверточка", "femn", gen_pl="отверточек", force=True),
    ModernNounSpec("прокладочка", "femn", gen_pl="прокладочек", force=True),
    ModernNounSpec("подсветочка", "femn", gen_pl="подсветочек", force=True),
    ModernNounSpec("шайбочка", "femn", gen_pl="шайбочек", force=True),
    ModernNounSpec("втулочка", "femn", gen_pl="втулочек", force=True),
    ModernNounSpec("насадочка", "femn", gen_pl="насадочек", force=True),
    ModernNounSpec("шовчик", "masc", force=True),
    ModernNounSpec("зазорчик", "masc", force=True),
    ModernNounSpec("пробничек", "masc", fleeting="пробничк", force=True),
    ModernNounSpec("укрывистость", "femn", kind="sgtm", force=True),
    ModernNounSpec("износостойкость", "femn", kind="sgtm", force=True),
    ModernNounSpec("ароматика", "femn", kind="sgtm", force=True),
    ModernNounSpec("нацпроект", "masc", force=True),
    ModernNounSpec("маткапитал", "masc", force=True),
    ModernNounSpec("оперштаб", "masc", force=True),
    ModernNounSpec("физлицо", "neut", gen_pl="физлиц", stressed_ablt=True, force=True),
    ModernNounSpec("юрлицо", "neut", gen_pl="юрлиц", stressed_ablt=True, force=True),
    ModernNounSpec("соцфонд", "masc", force=True),
    ModernNounSpec("соцподдержка", "femn", kind="sgtm", force=True),
    ModernNounSpec("соцполитика", "femn", kind="sgtm", force=True),
    ModernNounSpec("госизмена", "femn", force=True),
    ModernNounSpec("погранпереход", "masc", force=True),
    ModernNounSpec("турпоток", "masc", force=True),
    ModernNounSpec("большегруз", "masc", force=True),
    ModernNounSpec("волонтерство", "neut", kind="sgtm", force=True),
    ModernNounSpec("деменция", "femn", force=True),
    # v0.5.0: everyday & technical nouns missing paradigms in OpenCorpora
    ModernNounSpec("пеллета", "femn", force=True),
    ModernNounSpec("излив", "masc", force=True),
    ModernNounSpec("вырыв", "masc", force=True),
    ModernNounSpec("тэн", "masc", force=True),
    ModernNounSpec("хаб", "masc", force=True),
    ModernNounSpec("кофемашина", "femn", force=True),
    ModernNounSpec("нутрициолог", "masc", anim=True, force=True),
    ModernNounSpec("трихолог", "masc", anim=True, force=True),
    ModernNounSpec("сомнолог", "masc", anim=True, force=True),
    ModernNounSpec("репродуктолог", "masc", anim=True, force=True),
    ModernNounSpec("аритмолог", "masc", anim=True, force=True),
    ModernNounSpec("трансплантолог", "masc", anim=True, force=True),
    ModernNounSpec("гастроэнтеролог", "masc", anim=True, force=True),
    ModernNounSpec("ортодонт", "masc", anim=True, force=True),
    ModernNounSpec("онковакцина", "femn", force=True),
    ModernNounSpec("онкодиспансер", "masc", force=True),
    ModernNounSpec("огнеборец", "masc", anim=True, fleeting="огнеборц", force=True),
    ModernNounSpec("обналичивание", "neut", force=True),
    ModernNounSpec("цифровизация", "femn", kind="sgtm", force=True),
    ModernNounSpec("четырехдневка", "femn", gen_pl="четырехдневок", force=True),
    ModernNounSpec("трехдневка", "femn", gen_pl="трехдневок", force=True),
    ModernNounSpec("дроновод", "masc", anim=True, force=True),
    ModernNounSpec("медцентр", "masc", force=True),
    ModernNounSpec("спортшкола", "femn", force=True),
    ModernNounSpec("райсуд", "masc", force=True),
    ModernNounSpec("облдума", "femn", force=True),
    ModernNounSpec("лимфоузел", "masc", fleeting="лимфоузл", force=True),
    ModernNounSpec("недосказанность", "femn", kind="sgtm", force=True),
    ModernNounSpec("суперлуние", "neut", force=True),
    ModernNounSpec("медосвидетельствование", "neut", force=True),
    ModernNounSpec("эскроу", "neut", kind="fixd", force=True),
    ModernNounSpec("разведданные", "", kind="pltm", gen_pl="разведданных", force=True),
    # v0.5.3: curated eval-corpus & inbox general-language nouns
    ModernNounSpec("каллета", "femn", gen_pl="каллет", force=True),
    ModernNounSpec("роллета", "femn", gen_pl="роллет", force=True),
    ModernNounSpec("пауч", "masc", force=True),
    ModernNounSpec("коуш", "masc", force=True),
    ModernNounSpec("левел", "masc", force=True),
    ModernNounSpec("хромакей", "masc", force=True),
    ModernNounSpec("легинсы", "", kind="pltm", gen_pl="легинсов", force=True),
    ModernNounSpec("леггинсы", "", kind="pltm", gen_pl="леггинсов", force=True),
    ModernNounSpec("трусики", "", kind="pltm", gen_pl="трусиков", force=True),
    ModernNounSpec("беруши", "", kind="pltm", gen_pl="берушей", force=True),
    ModernNounSpec("гурме", "neut", kind="fixd", force=True),
    ModernNounSpec("тетра", "femn", gen_pl="тетр", force=True),
    ModernNounSpec("белоснежка", "femn", gen_pl="белоснежек", force=True),
    ModernNounSpec("штангетка", "femn", gen_pl="штангеток", force=True),
    ModernNounSpec("бутса", "femn", gen_pl="бутс", force=True),
    ModernNounSpec("балетка", "femn", gen_pl="балеток", force=True),
    # v0.6.1: high-frequency modern everyday & catalog nouns missing paradigms in OpenCorpora
    ModernNounSpec("шуруповерт", "masc", force=True),
    ModernNounSpec("винтоверт", "masc", force=True),
    ModernNounSpec("болтоверт", "masc", force=True),
    ModernNounSpec("гайковерт", "masc", force=True),
    ModernNounSpec("отпариватель", "masc", force=True),
    ModernNounSpec("проветриватель", "masc", force=True),
    ModernNounSpec("прорезыватель", "masc", force=True),
    ModernNounSpec("распарыватель", "masc", force=True),
    ModernNounSpec("шлифмашина", "femn", force=True),
    ModernNounSpec("шлифмашинка", "femn", gen_pl="шлифмашинок", force=True),
    ModernNounSpec("шашлычница", "femn", force=True),
    ModernNounSpec("йогуртница", "femn", force=True),
    ModernNounSpec("бутербродница", "femn", force=True),
    ModernNounSpec("сэндвичница", "femn", force=True),
    ModernNounSpec("менажница", "femn", force=True),
    ModernNounSpec("обувница", "femn", force=True),
    ModernNounSpec("салфетница", "femn", force=True),
    ModernNounSpec("таблетница", "femn", force=True),
    ModernNounSpec("конфетница", "femn", force=True),
    ModernNounSpec("сырница", "femn", force=True),
    ModernNounSpec("тортница", "femn", force=True),
    ModernNounSpec("креманка", "femn", gen_pl="креманок", force=True),
    ModernNounSpec("бокорезы", "", kind="pltm", gen_pl="бокорезов", force=True),
    ModernNounSpec("круглогубцы", "", kind="pltm", gen_pl="круглогубцев", force=True),
    ModernNounSpec("длинногубцы", "", kind="pltm", gen_pl="длинногубцев", force=True),
    ModernNounSpec("тонкогубцы", "", kind="pltm", gen_pl="тонкогубцев", force=True),
    ModernNounSpec("рольставни", "", kind="pltm", gen_pl="рольставней", force=True),
    ModernNounSpec("грипса", "femn", gen_pl="грипс", extra_forms=("грипсов",), force=True),
    ModernNounSpec("типса", "femn", gen_pl="типс", extra_forms=("типсов",), force=True),
    ModernNounSpec("материнка", "femn", gen_pl="материнок", force=True),
    ModernNounSpec("банкетка", "femn", gen_pl="банкеток", force=True),
    ModernNounSpec("барсетка", "femn", gen_pl="барсеток", force=True),
    ModernNounSpec("беззеркалка", "femn", gen_pl="беззеркалок", force=True),
    ModernNounSpec("зеркалка", "femn", gen_pl="зеркалок", force=True),
    ModernNounSpec("сталька", "femn", gen_pl="сталек", force=True),
    ModernNounSpec("стиралка", "femn", gen_pl="стиралок", force=True),
    ModernNounSpec("тоналка", "femn", gen_pl="тоналок", force=True),
    ModernNounSpec("москитка", "femn", gen_pl="москиток", force=True),
    ModernNounSpec("настолка", "femn", gen_pl="настолок", force=True),
    ModernNounSpec("омывайка", "femn", gen_pl="омываек", force=True),
    ModernNounSpec("мицеллярка", "femn", gen_pl="мицеллярок", force=True),
    ModernNounSpec("эпоксидка", "femn", kind="sgtm", force=True),
    ModernNounSpec("пайетка", "femn", gen_pl="пайеток", force=True),
    ModernNounSpec("паетка", "femn", gen_pl="паеток", force=True),
    ModernNounSpec("рашгард", "masc", force=True),
    ModernNounSpec("плейсмат", "masc", force=True),
    ModernNounSpec("антистеплер", "masc", force=True),
    ModernNounSpec("степлер", "masc", force=True),
    ModernNounSpec("алкотестер", "masc", force=True),
    ModernNounSpec("бесперебойник", "masc", force=True),
    ModernNounSpec("заварник", "masc", force=True),
    ModernNounSpec("адресник", "masc", force=True),
    ModernNounSpec("проточник", "masc", force=True),
    ModernNounSpec("дошиповщик", "masc", force=True),
    ModernNounSpec("воскоплав", "masc", force=True),
    ModernNounSpec("ремувер", "masc", force=True),
    ModernNounSpec("антиперспирант", "masc", force=True),
    ModernNounSpec("антикор", "masc", force=True),
    ModernNounSpec("атомайзер", "masc", force=True),
    ModernNounSpec("вакууматор", "masc", force=True),
    ModernNounSpec("капучинатор", "masc", force=True),
    ModernNounSpec("молдинг", "masc", force=True),
    ModernNounSpec("транспондер", "masc", force=True),
    ModernNounSpec("парктроник", "masc", force=True),
    ModernNounSpec("праймер", "masc", force=True),
    ModernNounSpec("консилер", "masc", force=True),
    ModernNounSpec("диммер", "masc", force=True),
    ModernNounSpec("рейлинг", "masc", force=True),
    ModernNounSpec("сайдинг", "masc", force=True),
    ModernNounSpec("ортез", "masc", force=True),
    ModernNounSpec("стайлер", "masc", force=True),
    ModernNounSpec("мультистайлер", "masc", force=True),
    ModernNounSpec("кляймер", "masc", force=True),
    ModernNounSpec("скиммер", "masc", force=True),
    ModernNounSpec("тажин", "masc", force=True),
    ModernNounSpec("урбеч", "masc", force=True),
    ModernNounSpec("спред", "masc", force=True),
    ModernNounSpec("дарсонваль", "masc", force=True),
    ModernNounSpec("тремпель", "masc", force=True),
    ModernNounSpec("мобиль", "masc", force=True),
    ModernNounSpec("автозапчасть", "femn", force=True),
    ModernNounSpec("мезонить", "femn", force=True),
    ModernNounSpec("дискошар", "masc", force=True),
    ModernNounSpec("антицарапин", "masc", force=True),
    ModernNounSpec("сухпаек", "masc", fleeting="сухпайк", force=True),
    ModernNounSpec("подсачек", "masc", fleeting="подсачк", force=True),
    ModernNounSpec("грызунок", "masc", fleeting="грызунк", force=True),
    ModernNounSpec("подступенок", "masc", fleeting="подступенк", force=True),
    ModernNounSpec("скрадок", "masc", fleeting="скрадк", force=True),
    ModernNounSpec("хамам", "masc", force=True),
    ModernNounSpec("хаммам", "masc", force=True),
    ModernNounSpec("бомбер", "masc", force=True),
    ModernNounSpec("свитшот", "masc", force=True),
    ModernNounSpec("лонгслив", "masc", force=True),
    ModernNounSpec("картридер", "masc", force=True),
    ModernNounSpec("кардридер", "masc", force=True),
    ModernNounSpec("бизиборд", "masc", force=True),
    ModernNounSpec("вейкборд", "masc", force=True),
    ModernNounSpec("лонгборд", "masc", force=True),
    ModernNounSpec("беговел", "masc", force=True),
    ModernNounSpec("бризер", "masc", force=True),
    ModernNounSpec("воблер", "masc", force=True),
    ModernNounSpec("гейнер", "masc", force=True),
    ModernNounSpec("гидролат", "masc", force=True),
    ModernNounSpec("диспоузер", "masc", force=True),
    ModernNounSpec("каремат", "masc", force=True),
    ModernNounSpec("ковролин", "masc", force=True),
    ModernNounSpec("керамогранит", "masc", force=True),
    ModernNounSpec("гипсокартон", "masc", force=True),
    ModernNounSpec("патчкорд", "masc", force=True),
    ModernNounSpec("сайлентблок", "masc", force=True),
    ModernNounSpec("спикерфон", "masc", force=True),
    ModernNounSpec("тинт", "masc", force=True),
    ModernNounSpec("тейп", "masc", force=True),
    ModernNounSpec("топпер", "masc", force=True),
    ModernNounSpec("спонжик", "masc", force=True),
    ModernNounSpec("билинза", "femn", force=True),
    ModernNounSpec("бандана", "femn", force=True),
    ModernNounSpec("алькантара", "femn", force=True),
    ModernNounSpec("пиньята", "femn", force=True),
    ModernNounSpec("бахила", "femn", force=True),
    ModernNounSpec("макивара", "femn", force=True),
    ModernNounSpec("джезва", "femn", force=True),
    ModernNounSpec("комбуча", "femn", force=True),
    ModernNounSpec("бомбилья", "femn", gen_pl="бомбилий", force=True),
    ModernNounSpec("чабань", "femn", force=True),
    ModernNounSpec("формикарий", "masc", force=True),
    ModernNounSpec("сухпай", "masc", force=True),
    ModernNounSpec("пескоструй", "masc", force=True),
    ModernNounSpec("чахай", "masc", force=True),
    ModernNounSpec("соленье", "neut", gen_pl="солений", force=True),
    ModernNounSpec("шале", "neut", kind="fixd", force=True),
    ModernNounSpec("маршмеллоу", "neut", kind="fixd", force=True),
    ModernNounSpec("киноа", "neut", kind="fixd", force=True),
    ModernNounSpec("гуаша", "neut", kind="fixd", force=True),
    ModernNounSpec("васаби", "neut", kind="fixd", force=True),
    ModernNounSpec("укулеле", "neut", kind="fixd", force=True),
    ModernNounSpec("песто", "neut", kind="fixd", force=True),
    ModernNounSpec("багги", "masc", kind="fixd", force=True),
    ModernNounSpec("гриссини", "neut", kind="fixd", force=True),
    ModernNounSpec("дзюдоги", "neut", kind="fixd", force=True),
    ModernNounSpec("тахини", "neut", kind="fixd", force=True),
    ModernNounSpec("фрисби", "neut", kind="fixd", force=True),
    ModernNounSpec("маньхуа", "neut", kind="fixd", force=True),
    ModernNounSpec("электропиано", "neut", kind="fixd", force=True),
    # v0.6.2: verified modern general-language nouns (IT, finance, retail, construction)
    ModernNounSpec("донгл", "masc", force=True),
    ModernNounSpec("грейс", "masc", force=True),
    ModernNounSpec("ритейлер", "masc", anim=True, force=True),
    ModernNounSpec("ретейлер", "masc", anim=True, force=True),
    ModernNounSpec("даркстор", "masc", force=True),
    ModernNounSpec("вентзазор", "masc", force=True),
    ModernNounSpec("рассинхронизация", "femn", force=True),
    # v0.6.4: verified modern general-language nouns from production feedback
    ModernNounSpec("ревью", "neut", kind="fixd", force=True),
    ModernNounSpec("превью", "neut", kind="fixd", force=True),
    ModernNounSpec("бад", "masc", force=True),
    # v0.6.5: general-language OC homonym/declension fixes & modern everyday nouns
    ModernNounSpec("вагина", "femn", skip_forms=("вагин",), force=True),
    ModernNounSpec("гальваника", "femn", kind="sgtm", force=True),
    ModernNounSpec("кракелюр", "masc", force=True),
    ModernNounSpec("муром", "masc", kind="sgtm", force=True),
    ModernNounSpec("видяха", "femn", gen_pl="видях", force=True),
    ModernNounSpec("лыжероллер", "masc", force=True),
    ModernNounSpec("эспадрилья", "femn", gen_pl="эспадрилий", force=True),
    ModernNounSpec("ошиповка", "femn", gen_pl="ошиповок", force=True),
    ModernNounSpec("аудиобар", "masc", force=True),
    ModernNounSpec("аэрогрильница", "femn", force=True),
    ModernNounSpec("бумагоуничтожитель", "masc", force=True),
    ModernNounSpec("термовентилятор", "masc", force=True),
    ModernNounSpec("велосидение", "neut", gen_pl="велосидений", force=True),
    ModernNounSpec("велосиденье", "neut", gen_pl="велосидений", force=True),
    # v0.6.6: general-language warehouse/medical/cultural nouns from live feedback
    ModernNounSpec("штабелер", "masc", force=True),
    ModernNounSpec("ортониксия", "femn", kind="sgtm", force=True),
    ModernNounSpec("никах", "masc", force=True),
    # v0.7.0: high-frequency declinable abbreviation absent from OpenCorpora base form (цума is in dict)
    ModernNounSpec("цум", "masc", force=True),
    # v0.8.0: verified general-language, pharma/nutrition & everyday catalog nouns from live feedback
    ModernNounSpec("биотин", "masc", kind="sgtm", force=True),
    ModernNounSpec("пребиотик", "masc", force=True),
    ModernNounSpec("пробиотик", "masc", force=True),
    ModernNounSpec("синбиотик", "masc", force=True),
    ModernNounSpec("симбиотик", "masc", force=True),
    ModernNounSpec("постбиотик", "masc", force=True),
    ModernNounSpec("метабиотик", "masc", force=True),
    ModernNounSpec("эубиотик", "masc", force=True),
    ModernNounSpec("психобиотик", "masc", force=True),
    ModernNounSpec("топик", "masc", force=True),
    ModernNounSpec("деним", "masc", kind="sgtm", force=True),
    ModernNounSpec("бакля", "femn", gen_pl="баклей", extra_forms=("бакель",), force=True),
    ModernNounSpec("анимация", "femn", gen_pl="анимаций", force=True),
    ModernNounSpec("алоказия", "femn", gen_pl="алоказий", force=True),
    ModernNounSpec("инфузия", "femn", gen_pl="инфузий", force=True),
    ModernNounSpec("запекание", "neut", gen_pl="запеканий", force=True),
    ModernNounSpec("слеживание", "neut", gen_pl="слеживаний", force=True),
    ModernNounSpec("полулитр", "masc", force=True),
    # v0.8.1: modern cosmetic noun (body/face/hair mist) replacing broken archaic OC "мистый"
    ModernNounSpec("мист", "masc", force=True),
    # v0.8.2: full inanimate paradigms replacing broken FakeDictionary/UnknownPrefix entries
    ModernNounSpec("флизелин", "masc", force=True),
    ModernNounSpec("трансформер", "masc", force=True),
    ModernNounSpec("буддлея", "femn", gen_pl="буддлей", force=True),
    ModernNounSpec("катальпа", "femn", gen_pl="катальп", force=True),
    ModernNounSpec("кордилина", "femn", gen_pl="кордилин", force=True),
    ModernNounSpec("пилея", "femn", gen_pl="пилей", force=True),
    ModernNounSpec("хойя", "femn", gen_pl="хой", skip_forms=("хой",), force=True),
    ModernNounSpec("кран-букса", "femn", gen_pl="кран-букс", force=True),
    ModernNounSpec("приспособа", "femn", gen_pl="приспособ", force=True),
    ModernNounSpec("калимба", "femn", gen_pl="калимб", force=True),
    # v0.8.3: textile material noun matching full adjective paradigm below
    ModernNounSpec("флис", "masc", kind="sgtm", force=True),
)

# --- 2. Modern Adjectives (full 26-slot declension + adj_forms agreement) ---
MODERN_ADJS: tuple[ModernAdjSpec, ...] = (
    ModernAdjSpec("вайбовый", force=True),
    ModernAdjSpec("кринжовый", force=True),
    ModernAdjSpec("кринжевый", force=True),
    ModernAdjSpec("имбовый", force=True),
    ModernAdjSpec("хайповый", force=True),
    ModernAdjSpec("топовый", force=True),
    ModernAdjSpec("ламповый", force=True),
    ModernAdjSpec("кайфовый", force=True),
    ModernAdjSpec("стремный", force=True),
    ModernAdjSpec("дешманский", force=True),
    ModernAdjSpec("суперский", force=True),
    ModernAdjSpec("фейковый", force=True),
    ModernAdjSpec("рандомный", force=True),
    ModernAdjSpec("кликбейтный", force=True),
    ModernAdjSpec("залипательный", force=True),
    ModernAdjSpec("офигенный", force=True),
    ModernAdjSpec("шикарнейший", force=True),
    ModernAdjSpec("люксовый", force=True),
    ModernAdjSpec("пудровый", force=True),
    ModernAdjSpec("шаровой", force=True),
    ModernAdjSpec("цельнозерновой", force=True),
    ModernAdjSpec("ваттный", force=True),
    ModernAdjSpec("мегапиксельный", force=True),
    ModernAdjSpec("шестигранный", force=True),
    ModernAdjSpec("восьмигранный", force=True),
    ModernAdjSpec("парфюмированный", force=True),
    ModernAdjSpec("клининговый", force=True),
    ModernAdjSpec("ковидный", force=True),
    ModernAdjSpec("коронавирусный", force=True),
    ModernAdjSpec("краснокнижный", force=True),
    ModernAdjSpec("трехкомнатный", force=True),
    ModernAdjSpec("двухкомнатный", force=True),
    ModernAdjSpec("однокомнатный", force=True),
    ModernAdjSpec("четырехкомнатный", force=True),
    ModernAdjSpec("разыскной", force=True),
    ModernAdjSpec("считаный", force=True),
    ModernAdjSpec("кастомный", force=True),
    ModernAdjSpec("дефолтный", force=True),
    ModernAdjSpec("нативный", force=True),
    ModernAdjSpec("офлайновый", force=True),
    ModernAdjSpec("онлайновый", force=True),
    ModernAdjSpec("нейросетевой", force=True),
    ModernAdjSpec("генеративный", force=True),
    ModernAdjSpec("крафтовый", force=True),
    ModernAdjSpec("веганский", force=True),
    ModernAdjSpec("безглютеновый", force=True),
    ModernAdjSpec("безлактозный", force=True),
    ModernAdjSpec("блогерский", force=True),
    ModernAdjSpec("геймерский", force=True),
    ModernAdjSpec("стримерский", force=True),
    ModernAdjSpec("киберспортивный", force=True),
    ModernAdjSpec("айтишный", force=True),
    ModernAdjSpec("гелевый", force=True),
    ModernAdjSpec("мемный", force=True),
    ModernAdjSpec("виральный", force=True),
    ModernAdjSpec("трендовый", force=True),
    ModernAdjSpec("чиловый", force=True),
    ModernAdjSpec("чилловый", force=True),
    ModernAdjSpec("криповый", force=True),
    ModernAdjSpec("олдовый", force=True),
    ModernAdjSpec("читерский", force=True),
    ModernAdjSpec("багованный", force=True),
    ModernAdjSpec("забагованный", force=True),
    ModernAdjSpec("кроссплатформенный", force=True),
    ModernAdjSpec("мультиплеерный", force=True),
    ModernAdjSpec("хардкорный", force=True),
    ModernAdjSpec("казуальный", force=True),
    ModernAdjSpec("оверсайзный", force=True),
    ModernAdjSpec("никотинсодержащий", force=True),
    ModernAdjSpec("играбельный", force=True),
    ModernAdjSpec("юзабельный", force=True),
    ModernAdjSpec("кликабельный", force=True),
    ModernAdjSpec("читабельный", force=True),
    ModernAdjSpec("смотрибельный", force=True),
    ModernAdjSpec("бушный", force=True),
    ModernAdjSpec("зумерский", force=True),
    ModernAdjSpec("бумерский", force=True),
    ModernAdjSpec("абьюзивный", force=True),
    ModernAdjSpec("ресурсный", force=True),
    ModernAdjSpec("флагманский", force=True),
    ModernAdjSpec("премиальный", force=True),
    ModernAdjSpec("угарный", force=True),
    ModernAdjSpec("зашкварный", force=True),
    ModernAdjSpec("масштабируемый", force=True),
    ModernAdjSpec("ремонтопригодный", force=True),
    ModernAdjSpec("липоевый", force=True),
    ModernAdjSpec("койевый", force=True),
    ModernAdjSpec("холлофайберовый", force=True),
    # v0.6.2: verified modern general-language adjectives & full participles
    ModernAdjSpec("фитинговый", force=True),
    ModernAdjSpec("акционный", force=True),
    ModernAdjSpec("стриминговый", force=True),
    ModernAdjSpec("предзаполненный", force=True),
    ModernAdjSpec("задвоенный", force=True),
    # v0.6.5: modern everyday/technical adjectives missing from OpenCorpora
    ModernAdjSpec("антипробуксовочный", force=True),
    ModernAdjSpec("противобуксовочный", force=True),
    ModernAdjSpec("мусоросжигательный", force=True),
    # v0.6.6: everyday & sports adjectives hijacked to -ой by pymorphy3 UnknownPrefixAnalyzer
    ModernAdjSpec("пейнтбольный", force=True),
    ModernAdjSpec("страйкбольный", force=True),
    ModernAdjSpec("орбибольный", force=True),
    ModernAdjSpec("уходовый", force=True),
    ModernAdjSpec("йогуртовый", force=True),
    ModernAdjSpec("придверный", force=True),
    ModernAdjSpec("трехцветный", force=True),
    ModernAdjSpec("эластановый", force=True),
    ModernAdjSpec("легкосплавный", force=True),
    ModernAdjSpec("бэушный", force=True),
    # v0.8.3: everyday fabric adjective whose oblique "флисовой" was hijacked to "флисова"
    ModernAdjSpec("флисовый", force=True),
)

# --- 3. Modern Verbs (regular Russian conjugation generator -> lemmas & morph) ---
MODERN_VERBS: tuple[ModernVerbSpec, ...] = (
    # Internet / youth / colloquial verbs
    ModernVerbSpec("рофлить", "it", force=True),
    ModernVerbSpec("кринжевать", "evat", force=True),
    ModernVerbSpec(
        "чиллить", "it",
        extra_forms=("чилю", "чилишь", "чилит", "чилите", "чилят", "чилил", "чилила", "чилили"),
        force=True,
    ),
    ModernVerbSpec("флексить", "it", skip_impr=True, force=True),
    ModernVerbSpec("хайпить", "it", force=True),
    ModernVerbSpec("хайповать", "ovat", force=True),
    ModernVerbSpec("хейтить", "it", force=True),
    ModernVerbSpec("душнить", "it", skip_forms=("душнила",), force=True),
    ModernVerbSpec("байтить", "it", force=True),
    ModernVerbSpec("тапать", "at", force=True),
    ModernVerbSpec("юзать", "at", force=True),
    ModernVerbSpec("поюзать", "at", force=True),
    ModernVerbSpec("чекать", "at", force=True),
    ModernVerbSpec("чекнуть", "nut", force=True),
    ModernVerbSpec("пруфануть", "nut", force=True),
    ModernVerbSpec("гуглить", "it", force=True),
    ModernVerbSpec("загуглить", "it", force=True),
    ModernVerbSpec("погуглить", "it", force=True),
    ModernVerbSpec("скипать", "at", force=True),
    ModernVerbSpec("скипнуть", "nut", force=True),
    ModernVerbSpec("агриться", "it", refl=True, force=True),
    ModernVerbSpec("заагриться", "it", refl=True, force=True),
    ModernVerbSpec("токсичить", "it", force=True),
    ModernVerbSpec(
        "буллить", "it", impr_stem="булль",
        extra_forms=("булю", "булишь", "булит", "булим", "булите", "булят", "булил", "булила", "булили"),
        force=True,
    ),
    ModernVerbSpec("абьюзить", "it", force=True),
    ModernVerbSpec("газлайтить", "it", force=True),
    ModernVerbSpec("триггерить", "it", force=True),
    ModernVerbSpec("триггериться", "it", refl=True, force=True),
    ModernVerbSpec("шеймить", "it", force=True),
    ModernVerbSpec("кэнселить", "it", force=True),
    ModernVerbSpec("канселить", "it", force=True),
    ModernVerbSpec("сталкерить", "it", force=True),
    ModernVerbSpec("троллить", "it", impr_stem="тролль", force=True),
    ModernVerbSpec("потроллить", "it", impr_stem="потролль", force=True),
    ModernVerbSpec("флудить", "it", force=True),
    ModernVerbSpec("спамить", "it", impr_stem="спамь", force=True),
    ModernVerbSpec("банить", "it", skip_impr=True, skip_forms=("баню", "бани", "бань"), force=True),
    ModernVerbSpec("забанить", "it", impr_stem="забань", force=True),
    ModernVerbSpec("разбанить", "it", impr_stem="разбань", force=True),
    ModernVerbSpec("мутить", "it", skip_forms=("мути",)),
    ModernVerbSpec("замутить", "it", force=True),
    ModernVerbSpec("кикать", "at", force=True),
    ModernVerbSpec("кикнуть", "nut", force=True),
    ModernVerbSpec("лайкать", "at", force=True),
    ModernVerbSpec("лайкнуть", "nut", force=True),
    ModernVerbSpec("дизлайкать", "at", force=True),
    ModernVerbSpec("дизлайкнуть", "nut", force=True),
    ModernVerbSpec("репостить", "it", impr_stem="репость", force=True),
    ModernVerbSpec("репостнуть", "nut", force=True),
    ModernVerbSpec("постить", "it", impr_stem="пость", force=True),
    ModernVerbSpec("запостить", "it", impr_stem="запость", force=True),
    ModernVerbSpec("комментить", "it", force=True),
    ModernVerbSpec("фолловить", "it", force=True),
    ModernVerbSpec("стримить", "it", impr_stem="стримь", force=True),
    ModernVerbSpec("постримить", "it", impr_stem="постримь", force=True),
    ModernVerbSpec("донатить", "it", impr_stem="донать", force=True),
    ModernVerbSpec("задонатить", "it", impr_stem="задонать", force=True),
    ModernVerbSpec("скамить", "it", force=True),
    ModernVerbSpec("заскамить", "it", force=True),
    ModernVerbSpec("пранковать", "ovat", force=True),
    ModernVerbSpec("спойлерить", "it", force=True),
    ModernVerbSpec("читерить", "it", force=True),
    ModernVerbSpec("фармить", "it", force=True),
    ModernVerbSpec("нафармить", "it", force=True),
    ModernVerbSpec("гриндить", "it", force=True),
    ModernVerbSpec("лутать", "at", force=True),
    ModernVerbSpec("залутать", "at", force=True),
    ModernVerbSpec("нерфить", "it", force=True),
    ModernVerbSpec("понерфить", "it", force=True),
    ModernVerbSpec("бафать", "at", skip_forms=("бафало",), force=True),
    ModernVerbSpec("баффать", "at", skip_forms=("баффало",), force=True),
    ModernVerbSpec("бустить", "it", force=True),
    ModernVerbSpec("забустить", "it", force=True),
    ModernVerbSpec("вайбить", "it", force=True),
    ModernVerbSpec("кайфовать", "ovat", force=True),
    ModernVerbSpec("кайфануть", "nut", force=True),
    ModernVerbSpec("офигеть", "et", force=True),
    ModernVerbSpec("офигевать", "at", force=True),
    ModernVerbSpec("охренеть", "et", force=True),
    ModernVerbSpec("охреневать", "at", force=True),
    ModernVerbSpec("шарить", "it", skip_forms=("шари",)),
    ModernVerbSpec("прошарить", "it", force=True),
    ModernVerbSpec("форсить", "it", force=True),
    ModernVerbSpec("зафорсить", "it", force=True),
    ModernVerbSpec("залипать", "at", force=True),
    ModernVerbSpec("залипнуть", "nut", force=True),
    ModernVerbSpec("фоткать", "at", force=True),
    ModernVerbSpec("сфоткать", "at", force=True),
    ModernVerbSpec("прокрастинировать", "ovat", force=True),
    ModernVerbSpec("релоцироваться", "ovat", refl=True, force=True),
    ModernVerbSpec("фрилансить", "it", force=True),

    # IT, gadgets, video reviews & everyday 2026 verbs
    ModernVerbSpec("заморачиваться", "at", refl=True, force=True),
    ModernVerbSpec("заморочиться", "it", refl=True, impr_stem="заморочь", force=True),
    ModernVerbSpec("тестить", "it", skip_impr=True, skip_forms=("тещу",), force=True),
    ModernVerbSpec("потестить", "it", skip_forms=("потещу",), extra_forms=("потестю",), force=True),
    ModernVerbSpec("протестить", "it", skip_forms=("протещу",), extra_forms=("протестю",), force=True),
    ModernVerbSpec("затестить", "it", skip_forms=("затещу",), extra_forms=("затестю",), force=True),
    ModernVerbSpec("потестировать", "ovat", force=True),
    ModernVerbSpec("протестировать", "ovat", force=True),
    ModernVerbSpec("поднастроить", "it", force=True),
    ModernVerbSpec("лагать", "at", force=True),
    ModernVerbSpec("залагать", "at", force=True),
    ModernVerbSpec("подлагивать", "at", force=True),
    ModernVerbSpec("фризить", "it", force=True),
    ModernVerbSpec("крашиться", "it", refl=True, force=True),
    ModernVerbSpec("глючить", "it", force=True),
    ModernVerbSpec("заглючить", "it", force=True),
    ModernVerbSpec("подглючивать", "at", force=True),
    ModernVerbSpec("затупить", "it", force=True),
    ModernVerbSpec("подтормаживать", "at", force=True),
    ModernVerbSpec("троттлить", "it", force=True),
    ModernVerbSpec("люфтить", "it", force=True),
    ModernVerbSpec("бликовать", "ovat", force=True),
    ModernVerbSpec("кликать", "at", force=True),
    ModernVerbSpec("кликнуть", "nut", force=True),
    ModernVerbSpec("свайпать", "at", force=True),
    ModernVerbSpec("свайпнуть", "nut", force=True),
    ModernVerbSpec(
        "скроллить", "it",
        extra_forms=("скролю", "скролишь", "скролит", "скролим", "скролите", "скролят", "скролил"),
        force=True,
    ),
    ModernVerbSpec("зумить", "it", force=True),
    ModernVerbSpec("скринить", "it", impr_stem="скринь", force=True),
    ModernVerbSpec("заскринить", "it", impr_stem="заскринь", force=True),
    ModernVerbSpec("расшарить", "it", impr_stem="расшарь", force=True),
    ModernVerbSpec("деплоить", "it", force=True),
    ModernVerbSpec("задеплоить", "it", force=True),
    ModernVerbSpec("пушить", "it", force=True),
    ModernVerbSpec("запушить", "it", force=True),
    ModernVerbSpec("мержить", "it", force=True),
    ModernVerbSpec("смержить", "it", force=True),
    ModernVerbSpec("коммитить", "it", force=True),
    ModernVerbSpec("закоммитить", "it", force=True),
    ModernVerbSpec("фиксить", "it", skip_impr=True, force=True),
    ModernVerbSpec("пофиксить", "it", force=True),
    ModernVerbSpec("зафиксить", "it", force=True),
    ModernVerbSpec("дебажить", "it", force=True),
    ModernVerbSpec("рефакторить", "it", force=True),
    ModernVerbSpec("парсить", "it", extra_forms=("парсю",), force=True),
    ModernVerbSpec("спарсить", "it", extra_forms=("спарсю",), force=True),
    ModernVerbSpec("распарсить", "it", extra_forms=("распарсю",), force=True),
    ModernVerbSpec("логировать", "ovat", force=True),
    ModernVerbSpec("залогировать", "ovat", force=True),
    ModernVerbSpec("мониторить", "it", force=True),
    ModernVerbSpec("промониторить", "it", force=True),
    ModernVerbSpec("кэшировать", "ovat", force=True),
    ModernVerbSpec("кешировать", "ovat", force=True),
    ModernVerbSpec("бэкапить", "it", force=True),
    ModernVerbSpec("забэкапить", "it", force=True),
    ModernVerbSpec("апдейтить", "it", force=True),
    ModernVerbSpec("апгрейдить", "it", force=True),
    ModernVerbSpec("майнить", "it", force=True),
    ModernVerbSpec("намайнить", "it", force=True),
    ModernVerbSpec("трейдить", "it", force=True),
    ModernVerbSpec("стейкать", "at", force=True),
    ModernVerbSpec("запилить", "it", force=True),
    ModernVerbSpec("подшаманить", "it", force=True),
    ModernVerbSpec("колхозить", "it", force=True),
    ModernVerbSpec("обеспылить", "it", force=True),
    ModernVerbSpec("прогрунтовать", "ovat", force=True),
    ModernVerbSpec("прозванивать", "at", force=True),
    ModernVerbSpec("откалибровать", "ovat", force=True),
    ModernVerbSpec("отсканировать", "ovat", force=True),
    ModernVerbSpec("просканировать", "ovat", force=True),
    ModernVerbSpec("разблокироваться", "ovat", refl=True, force=True),
    ModernVerbSpec("отщелкиваться", "at", refl=True, force=True),
    ModernVerbSpec("маркироваться", "ovat", refl=True, force=True),
    ModernVerbSpec("задействоваться", "ovat", refl=True, force=True),
    ModernVerbSpec("зацикливаться", "at", refl=True, force=True),
    ModernVerbSpec("зашкаливать", "at", force=True),
    ModernVerbSpec("дубеть", "et", force=True),
    ModernVerbSpec("вылазить", "it", force=True),
    ModernVerbSpec("подлазить", "it", force=True),
    ModernVerbSpec("парковать", "ovat", force=True),
    ModernVerbSpec("парковаться", "ovat", refl=True, force=True),
    ModernVerbSpec("сдетонировать", "ovat", force=True),
    ModernVerbSpec("дистанцироваться", "ovat", refl=True, force=True),
    ModernVerbSpec("пшикать", "at", force=True),
    ModernVerbSpec("пшикнуть", "nut", force=True),
    # v0.6.2: verified modern general-language verbs
    ModernVerbSpec("задвоить", "it", extra_forms=("задвоен", "задвоена", "задвоено", "задвоены"), force=True),
    ModernVerbSpec("задвоиться", "it", refl=True, force=True),
    ModernVerbSpec("предзаполнить", "it", extra_forms=("предзаполнен", "предзаполнена", "предзаполнено", "предзаполнены"), force=True),
    # v0.8.0: verified general-language verbs from live feedback
    ModernVerbSpec("кодить", "it", skip_forms=("кожу", "коди"), force=True),
    ModernVerbSpec("полосить", "it", skip_forms=("полошу", "полоси"), force=True),
)

# --- 4. Modern Invariables (adverbs, particles, interjections, abbreviations) ---
# tuple of (word, POS) or (word, "NOUN", gender, number) where:
#   gender in {"masc", "femn", "neut", ""} ("" = ambiguous gender or pluralia tantum)
#   number in {"sing", "plur", "both"}
MODERN_INVARIABLES: tuple[tuple[str, ...], ...] = (
    ("вуаля", "INTJ"),
    ("нифига", "ADVB"),
    ("нафига", "ADVB"),
    ("пофиг", "PRED"),
    ("пофигу", "PRED"),
    ("пошагово", "ADVB"),
    ("ровненько", "ADVB"),
    ("плавненько", "ADVB"),
    ("четенько", "ADVB"),
    ("красивенько", "ADVB"),
    ("мягенько", "ADVB"),
    ("гладенько", "ADVB"),
    ("сложновато", "ADVB"),
    ("кайфово", "ADVB"),
    ("стремно", "ADVB"),
    ("кринжово", "ADVB"),
    ("вайбово", "ADVB"),
    ("имбово", "ADVB"),
    ("топово", "ADVB"),
    ("лампово", "ADVB"),
    ("угарно", "ADVB"),
    ("зашкварно", "ADVB"),
    ("играбельно", "ADVB"),
    ("юзабельно", "ADVB"),
    ("кликабельно", "ADVB"),
    ("читабельно", "ADVB"),
    ("смотрибельно", "ADVB"),
    ("изи", "ADVB"),
    ("сорян", "INTJ"),
    ("здарова", "INTJ"),
    ("посерединке", "ADVB"),
    ("навсего", "PRCL"),
    ("фух", "INTJ"),
    ("окей", "PRCL"),
    ("нормуль", "ADVB"),
    ("офигенно", "ADVB"),
    ("жиза", "PRED"),
    ("онлайн", "ADVB"),
    ("офлайн", "ADVB"),
    ("лол", "INTJ"),
    ("кек", "INTJ"),
    ("имхо", "ADVB"),
    ("афк", "ADVB"),
    ("слоумо", "ADVB"),
    ("догфрендли", "ADJF"),
    ("экофрендли", "ADJF"),
    ("унисекс", "NOUN"),
    ("бьюти", "NOUN"),
    ("реалити", "NOUN"),
    ("аниме", "NOUN"),
    ("тофу", "NOUN"),
    ("капучино", "NOUN"),
    ("промо", "NOUN"),
    ("демо", "NOUN"),
    ("прокси", "NOUN"),
    ("айпи", "NOUN"),
    # v0.4.4: General-language Russian technical, material & everyday invariable abbreviations (NOUN, Fixd)
    ("пвх", "NOUN"),
    ("мдф", "NOUN"),
    ("дсп", "NOUN"),
    ("осб", "NOUN"),
    ("абс", "NOUN"),
    ("тн", "NOUN"),
    ("вэд", "NOUN"),
    ("окпд", "NOUN"),
    ("юсб", "NOUN"),
    ("ибп", "NOUN"),
    ("пду", "NOUN"),
    ("экг", "NOUN"),
    ("жк", "NOUN"),
    ("ккм", "NOUN"),
    ("ушм", "NOUN"),
    ("мфц", "NOUN"),
    ("ммс", "NOUN"),
    ("ссд", "NOUN"),
    ("хдд", "NOUN"),
    ("двд", "NOUN"),
    ("нфс", "NOUN"),
    ("жпс", "NOUN"),
    ("боке", "NOUN"),
    ("био", "NOUN"),
    ("екб", "NOUN"),
    ("мск", "NOUN"),
    ("нск", "NOUN"),
    ("кз", "NOUN"),
    ("рб", "NOUN"),
    ("еаэс", "NOUN"),
    ("тк", "NOUN"),
    ("нк", "NOUN"),
    ("пао", "NOUN"),
    ("лэд", "NOUN"),
    ("цпу", "NOUN"),
    ("гпу", "NOUN"),
    ("бп", "NOUN"),
    ("тэц", "NOUN"),
    # v0.5.0: additional general-language Russian technical & official invariable abbreviations
    ("пнд", "NOUN"),
    ("пдф", "NOUN"),
    ("пнг", "NOUN"),
    ("бу", "NOUN"),
    ("инн", "NOUN"),
    ("осаго", "NOUN"),
    ("каско", "NOUN"),
    ("снилс", "NOUN"),
    ("огрн", "NOUN"),
    ("дпс", "NOUN"),
    # v0.6.4: verified adverb + general-language Russian technical/engineering/official abbreviations
    # with normative gender & number ("" gender = pluralia tantum or genuinely ambiguous across expansions)
    ("небыстро", "ADVB"),
    ("двс", "NOUN", "masc", "both"),   # двигатель внутреннего сгорания
    ("впн", "NOUN", "masc", "both"),   # VPN (сервис/канал)
    ("гбц", "NOUN", "femn", "both"),   # головка блока цилиндров
    ("двп", "NOUN", "femn", "both"),   # древесноволокнистая плита
    ("дпк", "NOUN", "masc", "both"),   # древесно-полимерный композит
    ("пва", "NOUN", "masc", "both"),   # поливинилацетат (клей ПВА)
    ("снт", "NOUN", "neut", "both"),   # садовое некоммерческое товарищество
    ("шим", "NOUN", "femn", "both"),   # широтно-импульсная модуляция
    ("огэ", "NOUN", "masc", "both"),   # основной государственный экзамен
    ("чпу", "NOUN", "neut", "both"),   # числовое программное управление
    ("гур", "NOUN", "masc", "both"),   # гидроусилитель руля
    ("пэт", "NOUN", "masc", "both"),   # полиэтилентерефталат
    ("смд", "NOUN", "", "both"),       # SMD (компонент/деталь/монтаж — род зависит от контекста)
    ("гбо", "NOUN", "neut", "both"),   # газобаллонное оборудование
    ("пуэ", "NOUN", "", "plur"),       # правила устройства электроустановок
    ("ппс", "NOUN", "", "both"),       # ППС (служба ж.р. / пенополистирол м.р.)
    ("доу", "NOUN", "neut", "both"),   # дошкольное образовательное учреждение
    ("грм", "NOUN", "masc", "both"),   # газораспределительный механизм
    ("сдо", "NOUN", "femn", "both"),   # система дистанционного обучения
    ("гдз", "NOUN", "", "plur"),       # готовые домашние задания
    ("авр", "NOUN", "masc", "both"),   # автоматический ввод резерва
    ("гвс", "NOUN", "neut", "sing"),   # горячее водоснабжение
    ("эбу", "NOUN", "masc", "both"),   # электронный блок управления
    ("ттх", "NOUN", "", "plur"),       # тактико-технические характеристики
    ("мрт", "NOUN", "femn", "both"),   # магнитно-резонансная томография
    ("гвл", "NOUN", "masc", "both"),   # гипсоволокнистый лист
    ("гкл", "NOUN", "masc", "both"),   # гипсокартонный лист
    ("впр", "NOUN", "femn", "both"),   # всероссийская проверочная работа / функция ВПР
    ("птс", "NOUN", "masc", "both"),   # паспорт транспортного средства
    ("эур", "NOUN", "masc", "both"),   # электроусилитель руля
    ("ггц", "NOUN", "masc", "both"),   # гигагерц
    ("мгц", "NOUN", "masc", "both"),   # мегагерц
    ("мач", "NOUN", "masc", "both"),   # миллиампер-час
    ("атм", "NOUN", "femn", "both"),   # атмосфера (единица давления)
    ("узо", "NOUN", "neut", "both"),   # устройство защитного отключения
    ("ппр", "NOUN", "masc", "both"),   # полипропилен / проект производства работ
    ("овз", "NOUN", "", "plur"),       # ограниченные возможности здоровья
    ("ппу", "NOUN", "masc", "both"),   # пенополиуретан
    ("гис", "NOUN", "femn", "both"),   # геоинформационная / госинформационная система
    ("птф", "NOUN", "femn", "both"),   # противотуманная фара (левая ПТФ / противотуманные фары)
    ("пвз", "NOUN", "masc", "both"),   # пункт выдачи заказов
    ("цсп", "NOUN", "femn", "both"),   # цементно-стружечная плита
    ("дхо", "NOUN", "masc", "both"),   # дневной ходовой огонь (левый ДХО / дневные ходовые огни)
    ("дцп", "NOUN", "masc", "sing"),   # детский церебральный паралич
    ("мкд", "NOUN", "masc", "both"),   # многоквартирный дом
    ("мгн", "NOUN", "", "plur"),       # маломобильные группы населения
    ("зип", "NOUN", "", "both"),       # ЗИП (комплект м.р. / запчасти мн.ч.)
    ("тгк", "NOUN", "", "both"),       # ТГК (компания ж.р. / телеграм-канал м.р.)
    ("скс", "NOUN", "femn", "both"),   # структурированная кабельная система
    ("кср", "NOUN", "masc", "both"),   # классификатор строительных ресурсов
    ("усб", "NOUN", "", "both"),       # УСБ (USB м.р. / УСБ ср.р. / опечатка ОСБ ж.р.)
    # v0.7.0: general-language technical/agricultural abbreviations from OOV feedback
    ("крс", "NOUN", "masc", "sing"),   # крупный рогатый скот
    ("мма", "NOUN", "", "both"),       # MMA (ручная дуговая сварка ж.р. / единоборства мн.ч.)
    # v0.8.0: verified general-language adverbs absent from OpenCorpora
    ("ботанически", "ADVB"),
    ("синтетически", "ADVB"),
    ("климатически", "ADVB"),
    ("направленно", "ADVB"),
)


def decline_modern_noun(spec: ModernNounSpec) -> list[str]:
    """Generate 12-slot noun paradigm: sing (nomn..loct), plur (nomn..loct)."""
    lm = spec.lemma
    if spec.kind == "fixd":
        return [lm] * 12

    if spec.kind == "pltm":
        # Pluralia tantum (e.g. разведданные -> adjectival plural declension)
        if lm.endswith("ые"):
            st = lm[:-2]
            gp = spec.gen_pl or (st + "ых")
            return [""] * 6 + [lm, gp, st + "ым", lm, st + "ыми", st + "ых"]
        if lm.endswith("ие"):
            st = lm[:-2]
            gp = spec.gen_pl or (st + "их")
            return [""] * 6 + [lm, gp, st + "им", lm, st + "ими", st + "их"]
        if lm.endswith("вни") and len(lm) >= 5:
            st = lm[:-1]
            gp = spec.gen_pl or (st + "ей")
            return [""] * 6 + [lm, gp, st + "ям", lm, st + "ями", st + "ях"]
        if lm.endswith(("ы", "и")) and len(lm) >= 4:
            st = lm[:-1]
            gp = spec.gen_pl or (st + ("ей" if st[-1] in SIBILANTS else "ов"))
            return [""] * 6 + [lm, gp, st + "ам", lm, st + "ами", st + "ах"]
        return [""] * 6 + [lm] * 6

    sing: list[str]
    plur: list[str]

    if spec.gender == "masc":
        if lm.endswith("ь"):
            st = lm[:-1]
            nom_s, gen_s, dat_s, ablt_s, loc_s = lm, st + "я", st + "ю", st + "ем", st + "е"
            acc_s = gen_s if spec.anim else nom_s
            nom_p, gen_p, dat_p, ablt_p, loc_p = st + "и", spec.gen_pl or (st + "ей"), st + "ям", st + "ями", st + "ях"
            acc_p = gen_p if spec.anim else nom_p
        elif lm.endswith("й"):
            st = lm[:-1]
            loc_s = st + "и" if lm.endswith("ий") else st + "е"
            nom_s, gen_s, dat_s, ablt_s = lm, st + "я", st + "ю", st + "ем"
            acc_s = gen_s if spec.anim else nom_s
            nom_p, gen_p, dat_p, ablt_p, loc_p = st + "и", spec.gen_pl or (st + "ев"), st + "ям", st + "ями", st + "ях"
            acc_p = gen_p if spec.anim else nom_p
        elif lm.endswith("а") or lm.endswith("я"):
            # Masculine noun ending in -а/-я (rare)
            st = lm[:-1]
            nom_s, gen_s, dat_s, acc_s, ablt_s, loc_s = lm, st + "ы", st + "е", st + "у", st + "ой", st + "е"
            nom_p, gen_p, dat_p, ablt_p, loc_p = st + "ы", spec.gen_pl or st, st + "ам", st + "ами", st + "ах"
            acc_p = gen_p if spec.anim else nom_p
        else:
            st = spec.fleeting or lm
            last = st[-1]
            nom_s = lm
            gen_s = st + "а"
            dat_s = st + "у"
            acc_s = gen_s if spec.anim else nom_s
            if spec.stressed_ablt:
                ablt_s = st + "ом"
            else:
                ablt_s = st + ("ем" if last in SIBILANTS or last == "ц" else "ом")
            loc_s = st + "е"
            nom_p = st + ("и" if last in VELARS_SIB else "ы")
            if spec.gen_pl:
                gen_p = spec.gen_pl
            elif last in SIBILANTS:
                gen_p = st + "ей"
            elif last == "ц":
                gen_p = st + "ев"
            else:
                gen_p = st + "ов"
            dat_p = st + "ам"
            acc_p = gen_p if spec.anim else nom_p
            ablt_p = st + "ами"
            loc_p = st + "ах"
        sing = [nom_s, gen_s, dat_s, acc_s, ablt_s, loc_s]
        plur = [""] * 6 if spec.kind == "sgtm" else [nom_p, gen_p, dat_p, acc_p, ablt_p, loc_p]

    elif spec.gender == "femn":
        if lm.endswith("ия"):
            st = lm[:-2]
            sing = [lm, st + "ии", st + "ии", st + "ию", st + "ией", st + "ии"]
            gp = spec.gen_pl or (st + "ий")
            plur = [""] * 6 if spec.kind == "sgtm" else [st + "ии", gp, st + "иям", gp if spec.anim else st + "ии", st + "иями", st + "иях"]
        elif lm.endswith("ь"):
            st = lm[:-1]
            sing = [lm, st + "и", st + "и", lm, st + "ью", st + "и"]
            gp = spec.gen_pl or (st + "ей")
            plur = [""] * 6 if spec.kind == "sgtm" else [st + "и", gp, st + "ям", gp if spec.anim else st + "и", st + "ями", st + "ях"]
        elif lm.endswith("я"):
            st = lm[:-1]
            sing = [lm, st + "и", st + "е", st + "ю", st + "ей", st + "е"]
            gp = spec.gen_pl or (st + "ь")
            plur = [""] * 6 if spec.kind == "sgtm" else [st + "и", gp, st + "ям", gp if spec.anim else st + "и", st + "ями", st + "ях"]
        else:  # -а
            st = lm[:-1]
            last = st[-1]
            gen_s = st + ("и" if last in VELARS_SIB else "ы")
            if spec.stressed_ablt:
                ablt_s = st + "ой"
            else:
                ablt_s = st + ("ей" if last in SIBILANTS or last == "ц" else "ой")
            sing = [lm, gen_s, st + "е", st + "у", ablt_s, st + "е"]
            nom_p = gen_s
            gp = spec.gen_pl or st
            acc_p = gp if spec.anim else nom_p
            plur = [""] * 6 if spec.kind == "sgtm" else [nom_p, gp, st + "ам", acc_p, st + "ами", st + "ах"]

    else:  # neut
        if lm.endswith("ие"):
            st = lm[:-2]
            sing = [lm, st + "ия", st + "ию", lm, st + "ием", st + "ии"]
            gp = spec.gen_pl or (st + "ий")
            plur = [""] * 6 if spec.kind == "sgtm" else [st + "ия", gp, st + "иям", st + "ия", st + "иями", st + "иях"]
        elif lm.endswith("ье"):
            st = lm[:-2]
            sing = [lm, st + "ья", st + "ью", lm, st + "ьем", st + "ье"]
            gp = spec.gen_pl or (st + "ий")
            plur = [""] * 6 if spec.kind == "sgtm" else [st + "ья", gp, st + "ьям", st + "ья", st + "ьями", st + "ьях"]
        elif lm.endswith("о"):
            st = lm[:-1]
            last = st[-1]
            if spec.stressed_ablt:
                ablt_s = st + "ом"
            else:
                ablt_s = st + ("ем" if last in SIBILANTS or last == "ц" else "ом")
            sing = [lm, st + "а", st + "у", lm, ablt_s, st + "е"]
            gp = spec.gen_pl or st
            plur = [""] * 6 if spec.kind == "sgtm" else [st + "а", gp, st + "ам", st + "а", st + "ами", st + "ах"]
        else:
            sing = [lm] * 6
            plur = [""] * 6 if spec.kind == "sgtm" else [lm] * 6

    return sing + plur


def noun_lemma_forms(spec: ModernNounSpec) -> list[str]:
    """All wordforms of a ModernNounSpec eligible for lemmas.tsv.gz (excluding skip_forms)."""
    skip = set(spec.skip_forms)
    out: list[str] = []
    seen: set[str] = set()
    for f in decline_modern_noun(spec) + list(spec.extra_forms):
        if f and f not in skip and f not in seen:
            seen.add(f)
            out.append(f)
    return out


def decline_modern_adj(lemma: str) -> list[str]:
    """Generate 26-slot adjective paradigm matching paradigms.tsv.gz layout.

    0..5: masc,sing (nomn,gent,datv,accs_inan,ablt,loct)
    6..11: femn,sing
    12..17: neut,sing
    18..23: plur (accs_inan)
    24: masc,sing,accs,anim
    25: plur,accs,anim
    """
    st = lemma[:-2]
    last = st[-1]
    if lemma.endswith("ой"):
        # Stressed -ой (разыскной, сетевой, шаровой, цельнозерновой)
        if last in VELARS:
            masc = [lemma, st + "ого", st + "ому", lemma, st + "им", st + "ом"]
            femn = [st + "ая", st + "ой", st + "ой", st + "ую", st + "ой", st + "ой"]
            neut = [st + "ое", st + "ого", st + "ому", st + "ое", st + "им", st + "ом"]
            plur = [st + "ие", st + "их", st + "им", st + "ие", st + "ими", st + "их"]
        else:
            masc = [lemma, st + "ого", st + "ому", lemma, st + "ым", st + "ом"]
            femn = [st + "ая", st + "ой", st + "ой", st + "ую", st + "ой", st + "ой"]
            neut = [st + "ое", st + "ого", st + "ому", st + "ое", st + "ым", st + "ом"]
            plur = [st + "ые", st + "ых", st + "ым", st + "ые", st + "ыми", st + "ых"]
    elif lemma.endswith("ий") and last in VELARS:
        # Velar stem -ский/-кий/-гий/-хий (дешманский, блогерский, веганский)
        masc = [lemma, st + "ого", st + "ому", lemma, st + "им", st + "ом"]
        femn = [st + "ая", st + "ой", st + "ой", st + "ую", st + "ой", st + "ой"]
        neut = [st + "ое", st + "ого", st + "ому", st + "ое", st + "им", st + "ом"]
        plur = [st + "ие", st + "их", st + "им", st + "ие", st + "ими", st + "их"]
    elif lemma.endswith("ий") and last in SIBILANTS:
        # Sibilant stem -ший/-щий (шикарнейший, никотинсодержащий)
        masc = [lemma, st + "его", st + "ему", lemma, st + "им", st + "ем"]
        femn = [st + "ая", st + "ей", st + "ей", st + "ую", st + "ей", st + "ей"]
        neut = [st + "ее", st + "его", st + "ему", st + "ее", st + "им", st + "ем"]
        plur = [st + "ие", st + "их", st + "им", st + "ие", st + "ими", st + "их"]
    else:
        # Standard hard -ый (вайбовый, кринжовый, имбовый, топовый)
        masc = [lemma, st + "ого", st + "ому", lemma, st + "ым", st + "ом"]
        femn = [st + "ая", st + "ой", st + "ой", st + "ую", st + "ой", st + "ой"]
        neut = [st + "ое", st + "ого", st + "ому", st + "ое", st + "ым", st + "ом"]
        plur = [st + "ые", st + "ых", st + "ым", st + "ые", st + "ыми", st + "ых"]

    return masc + femn + neut + plur + [masc[1], plur[1]]


def _it_1sg_stem(stem: str) -> tuple[str, str]:
    """Russian 2nd-conjugation 1st-person singular stem mutation (байтить->байчу, фиксить->фикшу, вайбить->вайблю)."""
    if stem.endswith("ст"):
        return stem[:-2] + "щ", "у"
    last = stem[-1]
    if last == "т":
        return stem[:-1] + "ч", "у"
    if last == "д":
        return stem[:-1] + "ж", "у"
    if last == "с":
        return stem[:-1] + "ш", "у"
    if last == "з":
        return stem[:-1] + "ж", "у"
    if last in ("б", "п", "в", "ф", "м"):
        return stem + "л", "ю"
    if last in SIBILANTS:
        return stem, "у"
    return stem, "ю"


def conjugate_modern_verb(spec: ModernVerbSpec) -> set[str]:
    """Generate common Russian finite, imperative, and past verb forms for modern verbs."""
    lm = spec.lemma
    base = lm[:-2] if spec.refl and lm.endswith("ся") else lm
    forms: set[str] = {lm}

    def add_fin(raw: str) -> None:
        if not spec.refl:
            forms.add(raw)
        else:
            forms.add(raw + ("сь" if raw[-1] in VOWELS else "ся"))

    if spec.conj == "at":
        # -ать (юзать, лагать, тапать, заморачиваться)
        st = base[:-2]  # drop -ть -> юза, лага, заморачива
        for end in ("ю", "ешь", "ет", "ем", "ете", "ют", "л", "ла", "ло", "ли"):
            add_fin(st + end)
        if not spec.skip_impr:
            for end in ("й", "йте"):
                add_fin(st + end)
    elif spec.conj == "et":
        # -еть (офигеть, охренеть, дубеть)
        st = base[:-2]  # офиге, дубе
        for end in ("ю", "ешь", "ет", "ем", "ете", "ют", "л", "ла", "ло", "ли"):
            add_fin(st + end)
        if not spec.skip_impr:
            for end in ("й", "йте"):
                add_fin(st + end)
    elif spec.conj == "ovat":
        # -овать (кайфовать, бликовать, протестировать, откалибровать, парковаться)
        pst = base[:-2]  # кайфова
        ust = base[:-5] + "у"  # кайфу
        for end in ("ю", "ешь", "ет", "ем", "ете", "ют"):
            add_fin(ust + end)
        if not spec.skip_impr:
            for end in ("й", "йте"):
                add_fin(ust + end)
        for end in ("л", "ла", "ло", "ли"):
            add_fin(pst + end)
    elif spec.conj == "evat":
        # -евать (кринжевать -> кринжую / кринжевал)
        pst = base[:-2]
        ust = base[:-5] + ("у" if base[:-5][-1] in SIBILANTS else "ю")
        for end in ("ю", "ешь", "ет", "ем", "ете", "ют"):
            add_fin(ust + end)
        if not spec.skip_impr:
            for end in ("й", "йте"):
                add_fin(ust + end)
        for end in ("л", "ла", "ло", "ли"):
            add_fin(pst + end)
    elif spec.conj == "nut":
        # -нуть (чекнуть, лайкнуть, скипнуть, пшикнуть)
        pst = base[:-2]  # чекну
        st = base[:-3]   # чекн
        for end in ("у", "ешь", "ет", "ем", "ете", "ут"):
            add_fin(st + end)
        if not spec.skip_impr:
            for end in ("и", "ите"):
                add_fin(st + end)
        for end in ("л", "ла", "ло", "ли"):
            add_fin(pst + end)
    elif spec.conj == "it":
        # -ить (рофлить, чиллить, хейтить, фиксить, глючить, мониторить, деплоить)
        pst = base[:-2]  # рофли, деплои
        st = base[:-3]   # рофл, депло
        st1, end1 = _it_1sg_stem(st)
        add_fin(st1 + end1)
        end3pl = "ат" if st[-1] in SIBILANTS else "ят"
        for end in ("ишь", "ит", "им", "ите", end3pl):
            add_fin(st + end)
        for end in ("л", "ла", "ло", "ли"):
            add_fin(pst + end)
        if not spec.skip_impr:
            if spec.impr_stem:
                impr = spec.impr_stem
            elif st[-1] in VOWELS:
                impr = st + "й"
            else:
                impr = st + "и"
            add_fin(impr)
            add_fin(impr + "те")

    for ef in spec.extra_forms:
        forms.add(ef)
    for sf in spec.skip_forms:
        forms.discard(sf)
    return forms


def verify_modern_lexicon() -> dict[str, int]:
    """Quick self-check for duplicates and sample morphology."""
    n_forms = a_forms = v_forms = 0
    seen_n: set[str] = set()
    for ns in MODERN_NOUNS:
        assert ns.lemma not in seen_n, f"duplicate modern noun: {ns.lemma}"
        seen_n.add(ns.lemma)
        fs = decline_modern_noun(ns)
        assert len(fs) == 12
        n_forms += len(noun_lemma_forms(ns))
    seen_a: set[str] = set()
    for aspec in MODERN_ADJS:
        assert aspec.lemma not in seen_a, f"duplicate modern adj: {aspec.lemma}"
        seen_a.add(aspec.lemma)
        fs = decline_modern_adj(aspec.lemma)
        assert len(fs) == 26
        a_forms += len({f for f in fs if f and f not in aspec.skip_forms})
    seen_v: set[str] = set()
    for vs in MODERN_VERBS:
        assert vs.lemma not in seen_v, f"duplicate modern verb: {vs.lemma}"
        seen_v.add(vs.lemma)
        fs = conjugate_modern_verb(vs)
        v_forms += len(fs)
    seen_inv: set[str] = set()
    for item in MODERN_INVARIABLES:
        assert len(item) in (2, 4), f"invalid invariable spec: {item}"
        w, pos = item[0], item[1]
        assert w not in seen_inv, f"duplicate modern invariable: {w}"
        seen_inv.add(w)
        if len(item) == 4:
            _, _, g, n = item
            assert pos == "NOUN", f"gender/number tuple only supported for NOUN: {item}"
            assert g in ("", "masc", "femn", "neut"), f"invalid gender: {item}"
            assert n in ("sing", "plur", "both"), f"invalid number: {item}"
            if n == "plur":
                assert g == "", f"plur invariable must have empty gender: {item}"
    return {
        "nouns": len(MODERN_NOUNS),
        "noun_forms": n_forms,
        "adjs": len(MODERN_ADJS),
        "adj_forms": a_forms,
        "verbs": len(MODERN_VERBS),
        "verb_forms": v_forms,
        "invariables": len(MODERN_INVARIABLES),
    }


if __name__ == "__main__":
    print(verify_modern_lexicon())
    for w in ("вайб", "кринж", "видос", "имба", "скуф", "душнила", "нейросеть", "блогерша", "переходничок", "физлицо", "приграничье", "разведданные"):
        sp = next(s for s in MODERN_NOUNS if s.lemma == w)
        print("NOUN", w, "->", decline_modern_noun(sp))
    for w in ("вайбовый", "дешманский", "шикарнейший", "разыскной", "шаровой", "цельнозерновой"):
        print("ADJ ", w, "->", decline_modern_adj(w)[:10])
    for w in ("рофлить", "кринжевать", "юзать", "заморачиваться", "хейтить", "фиксить", "чиллить", "чекнуть", "деплоить", "банить", "тестить", "парсить"):
        sp = next(s for s in MODERN_VERBS if s.lemma == w)
        print("VERB", w, "->", sorted(conjugate_modern_verb(sp)))
