<div align="center">

<a href="https://rulemma.ru/">
  <img src="https://raw.githubusercontent.com/DimaKorshikov/rulemma/main/assets/cover.jpg" alt="rulemma — словарный движок морфологии русского языка" width="900" />
</a>

<h1>rulemma</h1>

<p>Словарный лемматизатор, компактный морфоанализатор и движок склонения русского языка<br />
Go (stdlib) · Python (ctypes, 0 зависимостей) · JavaScript / TypeScript (WASM) · CLI</p>

<p>
  <a href="https://github.com/DimaKorshikov/rulemma/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/DimaKorshikov/rulemma/ci.yml?style=flat-square&label=CI" alt="CI" /></a>
  <a href="https://rulemma.ru/"><img src="https://img.shields.io/badge/website-rulemma.ru-C46542?style=flat-square" alt="Website rulemma.ru" /></a>
  <a href="https://github.com/DimaKorshikov/rulemma/releases"><img src="https://img.shields.io/badge/release-v0.8.5-4E7B99?style=flat-square" alt="Release v0.8.5" /></a>
  <a href="https://go.dev/"><img src="https://img.shields.io/badge/Go-1.23%2B-4E7B99?style=flat-square" alt="Go 1.23+" /></a>
  <a href="https://www.python.org/"><img src="https://img.shields.io/badge/Python-3.9%2B-4F7D63?style=flat-square" alt="Python 3.9+" /></a>
  <a href="https://nodejs.org/"><img src="https://img.shields.io/badge/Node.js-18%2B-4F7D63?style=flat-square" alt="Node.js 18+" /></a>
  <a href="https://github.com/DimaKorshikov/rulemma/blob/main/LICENSE"><img src="https://img.shields.io/badge/License-MIT-2E3538?style=flat-square" alt="License MIT" /></a>
</p>

<p>
  <a href="https://rulemma.ru/">Официальный сайт rulemma.ru</a> ·
  <a href="https://rulemma.ru/tools/">Попробовать в браузере (WASM)</a> ·
  <a href="https://rulemma.ru/api/">HTTP API</a> ·
  <a href="#динамика-версий">Динамика версий</a> ·
  <a href="#сравнение-с-конкурентами-и-бенчмарк">Бенчмарк</a> ·
  <a href="#быстрый-старт">Быстрый старт</a> ·
  <a href="#словари-и-настройка-под-свой-домен">Словари</a> ·
  <a href="https://github.com/DimaKorshikov/rulemma/blob/main/CHANGELOG.md">История изменений</a>
</p>

<p><sub>47.1 МБ база RSS в Python (21.3 МБ в Go) · 69 854 запр/с (20k, в 289× быстрее pymorphy3 под высокой нагрузкой хоста; 1M за 7.90 с) · CLI 199k/с · 1.37 МБ WASM</sub></p>

</div>

---

## Зачем появилась эта библиотека

Стандартные морфологические анализаторы русского языка создавались под художественную прозу и новости. На миллионах коротких поисковых запросов и карточек каталога они системно ошибаются на брендах, причастиях, технических характеристиках и упираются в GIL.

| Задача | Без очистки (OpenCorpora) | rulemma 0.8.5 |
|---|---|---|
| Бренды и единицы | спрей → спреть, худи → худить, см → смотреть | спрей, худи, сяоми, см, кофемашина, тэн, `h&m` |
| Причастия в карточках | оцинкованные → оцинковать, встраиваемые → встраивать | оцинкованный, встраиваемый (3 873 причастия) |
| Живой русский 2018–2026 | рофлит → рофлита, промптов → промптов, мистов → мистовый | рофлить, промпт, скуф, вайбовый, мист (5 мистов), 5 видосов |
| Неявные дубли и омонимы | зимние кроссовки ≠ кроссовки на зиму; стали → стать; фаты → фат | зима кроссовок; нержавеющей стали → сталь; фаты → фата; может повести → повести |
| Характеристики | 256 gb ≠ 256 гб, 1 л ≠ 1 литр, б у ≠ б/у | 256 gb == 256 гб, 1 л == 1 литр, б у == б.у. == б/у, 24в 2а == 24 в 2 а |
| Склонение и числа | 40 рядомов, 112 активнов, 5 оптимизированов | 40 рядом, 112 активны, 5 оптимизирована, 5 флизелинов, 55 пар |
| Скорость и память | 242 запр/с без кэша (pymorphy3, пик 45.2 МБ RSS), GIL, 234.4–584.2 МБ у Natasha / SteosMorphy | 69 854–126 560 запр/с в Python (Go CGO, под высокой нагрузкой хоста), 47.1 МБ база / 77.3 МБ пик RSS на батче 20k |

Внутри ядра — очищенный словарь на 239 925 словоформ (включая современную лексику 2018–2026 годов, базовые глагольные формы, краткие прилагательные, краткие страдательные причастия и неопределённые местоимения) в байтовой арене без указателей для сборщика мусора, словарно-проверяемый разбор несловарных слов без обрубков, контекстное снятие омонимии во фразах (`из нержавеющей стали` → `сталь`, `для торцевых пил` → `пила`, `комплект сопел` → `сопло`, `может ли повести` → `повести`, `том ям` → `том ям`, `вин код` → `вин код`), 3 949 пар «прилагательное → существительное» и 74 396 форм согласования. Поверх базового словаря работает приоритетный файл `data/overrides.tsv` (561 правило), многослойное подключение `WithOverrides` без копирования таблиц в памяти и детерминированный `Fingerprint` для кэшей. Таблицы морфологии (168 888 словоформ с признаками словарной `ё` и омографов `е`/`ё`, 12 539 омонимов с родами и числами кандидатов, прямой и обратный парадигмальный вывод для несловарных слов) и склонения (46 285 записей: 354 парадигмы на 45 512 лемм, 419 послотовых карт `ё`, явный выбор леммы и рода для омонимов, защита кратких прилагательных, кратких причастий, наречий и глаголов от ложного склонения, препозитивные модификаторы вроде `блютуз колонки` / `степ платформы`, плюс продуктивное склонение регулярных несловарных и сложных существительных) подгружаются лениво по первому обращению. Для Python и WebAssembly доступны пакетные вызовы `analyze_batch`, `word_candidates_batch` и `adj_to_noun_batch` за один переход через границу языка (в 16.8–59.2 раза быстрее цикла одиночных вызовов по замеру Python CGO).

---

<a id="динамика-версий"></a>

## Динамика версий (v0.2.0 → v0.8.5)

От v0.2.0 до v0.8.5 объём словарных и грамматических таблиц вырос в 2.2 раза (250k → 551k записей), точность доведена до 99.2% / 100.0% / 100.0%, а переход на байтовую арену без указателей для сборщика мусора (GC) в v0.4.0 и ленивая загрузка таблиц удерживают базовый RSS на уровне 47.1 МБ даже после добавления современной лексики, 14 749 инфинитивов OpenCorpora, кратких прилагательных и причастий, неопределённых местоимений, послотовых карт «ё», пакетных методов морфоанализа и числа кандидатов `Candidate.Number`.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/DimaKorshikov/rulemma/v0.8.5/assets/version-evolution-dark.svg" />
    <source media="(prefers-color-scheme: light)" srcset="https://raw.githubusercontent.com/DimaKorshikov/rulemma/v0.8.5/assets/version-evolution-light.svg" />
    <img src="https://raw.githubusercontent.com/DimaKorshikov/rulemma/v0.8.5/assets/version-evolution-light.svg" alt="График динамики версий rulemma v0.2.0 — v0.8.5: память RSS, холодный старт, охват словарей и WASM" width="960" />
  </picture>
</p>

| Версия | Записей | Старт Py/Go | RSS | Что появилось |
|---|---:|---:|---:|---|
| v0.2.0 | 250k | 209&nbsp;мс | — | Ядро Go + Python CGO, `lemma_key`, `semantic_key`, `BuildSEOName` |
| v0.2.2 | 288k | 172&nbsp;мс | 60.9&nbsp;МБ | 3 755 причастий, защита 2–3-букв. слов, `embedded`, ABI v1 |
| v0.3.0 | 461k | 198&nbsp;мс | 62.1&nbsp;МБ | `profile="technical"`, омоглифы, `Analyze`, `InflectPhrase`, fork |
| v0.3.1 | 481k | 185 / 187&nbsp;мс | 62.4&nbsp;МБ | Разбор несловарных слов `inferred`, чистка 2 694 артефактов и 50 `adj_noun` |
| v0.4.0 | 481k | 93 / 59&nbsp;мс | 37.1&nbsp;МБ | Байтовая арена без GC (5.5k вместо 297k), `LoadMemory`, WASM 1.09 МБ |
| **v0.8.5** | **551k** | **484 / 545&nbsp;мс*** | **47.1&nbsp;МБ** | Живой русский, `WithOverrides`, WASM 1.37 МБ, пакетный морфоанализ Python (`16.8–59.2×`), `Candidate.Number`, `527` кратких причастий, `вин код` / `вин-код`, `ампер → а` / `21V` / `3в1` / `7600XT`, 34 согласованные формы прилагательных на `-ое`/`-ее`, единая лемма `основной`, чистка 352 мужских род. п./фамилий и 82 форм на `-ы` (`алиссума → алиссум`, `чарушина → чарушин`, `аглаонемы → аглаонема`), разбор 5–6-буквенных `-ии`/`-ию`/`-ией` (`иксии → иксия`), `ям`/`ямах`/`ямами → яма` с защитой `том ям` / `том-ям` и `лихва` |

<sub>*Замеры времени `v0.8.5` (старт и скорость) выполнены при высокой фоновой нагрузке CPU хоста; в историческом замере `v0.8.4` при низкой фоновой нагрузке холодный старт составлял `80 / 66 мс` при сопоставимом объёме памяти `47.1 МБ` (Go `21.2–21.3 МБ`).</sub>

<details>
<summary>Подробное сравнение Go, Python и WebAssembly в v0.4.0 (до и после)</summary>

<br />

| Метрика | Было (v0.3) | Стало (v0.4.0) | Эффект |
|---|---:|---:|---:|
| Go `Load("data")`: время / Heap / объекты | 187.2&nbsp;мс · 37.1&nbsp;МБ · 297k | 59.0&nbsp;мс · 11.3&nbsp;МБ · 5.5k | 3.2× быстрее, 54× меньше GC |
| Go RSS: `Load("data")` / `Preload()` | 42.0 / 79.0&nbsp;МБ | 15.6 / 29.2&nbsp;МБ | −26.4 / −49.8&nbsp;МБ |
| Python `RuLemma()`: старт / RSS (база → все 8) | 181&nbsp;мс · 56.4 → 93.5&nbsp;МБ | 55.5&nbsp;мс · 30.8 → 42.3&nbsp;МБ | 3.3× быстрее, −51.2&nbsp;МБ |
| WASM `full`: старт / память | 881.4&nbsp;мс · 156.8&nbsp;МБ | 317.2&nbsp;мс · 80.7&nbsp;МБ | 2.8× быстрее, −76.1&nbsp;МБ |
| WASM `core`: gzip / старт / память | 3.69&nbsp;МБ · 881.4&nbsp;мс · 156.8&nbsp;МБ | 2.29&nbsp;МБ · 260.2&nbsp;мс · 39.3&nbsp;МБ | −38% вес, 4× меньше RAM |
| WASM `thin`: gzip / старт / память | 3.69&nbsp;МБ · 881.4&nbsp;мс · 156.8&nbsp;МБ | 1.09&nbsp;МБ · 258.5&nbsp;мс · 46.1&nbsp;МБ | 3.4× быстрее, −110.7&nbsp;МБ |

</details>

---

<a id="сравнение-с-конкурентами-и-бенчмарк"></a>

## Сравнение с конкурентами и бенчмарк

Сравнение `rulemma 0.8.5` с семью популярными библиотеками русского NLP выполнено одним воспроизводимым скриптом [benchmarks/compare_models.py](https://github.com/DimaKorshikov/rulemma/blob/main/benchmarks/compare_models.py). Каждая библиотека запускалась в отдельном изолированном процессе для честного замера пикового RSS (20 000 уникальных 7-словных запросов, 751 уникальный токен, медиана из 3 замеров после прогрева для быстрых окон, Linux x86_64, AMD Ryzen 9 5950X, Python 3.12.3, Go 1.23, под высокой фоновой нагрузкой CPU хоста).

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/DimaKorshikov/rulemma/v0.8.5/assets/benchmark-dark.svg" />
    <source media="(prefers-color-scheme: light)" srcset="https://raw.githubusercontent.com/DimaKorshikov/rulemma/v0.8.5/assets/benchmark-light.svg" />
    <img src="https://raw.githubusercontent.com/DimaKorshikov/rulemma/v0.8.5/assets/benchmark-light.svg" alt="Бенчмарк rulemma 0.8.5 против 7 библиотек русского NLP: скорость батча, точность E-Commerce и пик RSS" width="960" />
  </picture>
</p>

| Библиотека | Общий RU | E-Com | Дедуп F1 | Пик RSS | 1 запрос | Батч 20k |
|---|---:|---:|---:|---:|---:|---:|
| **rulemma 0.8.5** (Go CGO, MIT) | 99.2% | 100.0% | 100.0% (FP=0) | 77.3 МБ* | 741.3 мкс | 69 854 запр/с |
| [pymorphy3](https://github.com/no-plagiarism/pymorphy3) (без кэша) | 94.7% | 41.7% | 18.2% (FP=0) | 45.2 МБ | 4124.1 мкс | 242 запр/с |
| [pymorphy3](https://github.com/no-plagiarism/pymorphy3) (`lru_cache` 200k) | 94.7% | 41.7% | 18.2% (FP=0) | 45.2 МБ | 31.4 мкс | 31 852 запр/с |
| [mawo-pymorphy3](https://pypi.org/project/mawo-pymorphy3/) 1.0.4 | 81.2% | 76.7% | 14.0% (FP=0) | 41.1 МБ | 1651.9 мкс | 602 запр/с |
| [SteosMorphy](https://github.com/SteosOfficial/SteosMorphy-py) 1.1.1 | 84.2% | 76.7% | 18.2% (FP=0) | 584.2 МБ | 35482.5 мкс | 69 запр/с |
| [Natasha](https://github.com/natasha/natasha) (Slovnet) | 95.5% | 74.2% | 13.6% (FP=1) | 234.4 МБ | 48847.5 мкс | 20 запр/с |
| [simplemma](https://github.com/adbar/simplemma) (ru) | 93.2% | 90.0% | 14.0% (FP=0) | 163.0 МБ | 33.3 мкс | 30 039 запр/с |
| [pymystem3](https://github.com/nlpub/pymystem3) (MyStem) | 92.5% | 89.2% | 22.2% (FP=0) | 33.8 МБ† | 863.2 мкс | 1 164 запр/с |
| [SnowballStemmer](https://github.com/snowballstem/snowball) (ru) | 16.5%‡ | 49.2%‡ | 29.2% (FP=1) | 21.5 МБ | 542.8 мкс | 1 842 запр/с |

<sub>*У rulemma 0.8.5 сразу после загрузки базовых словарей RSS процесса в бенчмарке составляет 47.1 МБ (у pymorphy3 — 45.1 МБ; в чистом Go — 21.3 МБ RSS). Пик 77.3 МБ возникает во время параллельного батча из 20 000 строк. У SteosMorphy словарь на диске занимает 445 МБ против 2.9 МБ у rulemma.<br />†В pymystem3 бинарник mystem работает в дочернем процессе, поэтому RUSAGE_SELF отражает только Python-обёртку.<br />‡SnowballStemmer возвращает усечённые основы, а не словарные леммы.</sub>

При пакетной обработке **20 000–1 000 000 уникальных 7-словных запросов** из Python rulemma 0.8.5 показывает **69 854 запр/с** в основном прогоне на 20 000 строк (`63 005 / 48 323 запр/с` в прогретом тесте масштабирования на 20 000 строк и `82 861 / 62 072 запр/с` на 100 000 строк), а на **1 000 000 строк** — **126 560 запр/с (`7.901 с`)** для `lemmatize_batch` и **107 387 запр/с (`9.312 с`)** для `semantic_keys` (все девять конфигураций и масштабирование замерялись подряд на итоговом словаре под высокой фоновой нагрузкой CPU хоста — при этом rulemma остаётся в 289× быстрее `pymorphy3` без кэша, в 2.2× быстрее `pymorphy3` с `lru_cache` и в 2.3× быстрее `simplemma`; однопроходный `lemmatize_all` возвращает все 3 колонки быстрее трёх раздельных вызовов). Пакетные вызовы морфоанализа на 1 000 уникальных слов ускоряют прогрев из Python в **16.8×** (`analyze_batch`: 524.41 → 31.28 мс), **19.0×** (`word_candidates_batch`: 455.1 → 23.9 мс) и **59.2×** (`adj_to_noun_batch`: 318.07 → 5.37 мс; сырые замеры: [benchmarks/results_extra.json](https://github.com/DimaKorshikov/rulemma/blob/main/benchmarks/results_extra.json), скрипт [benchmarks/bench_extra.py](https://github.com/DimaKorshikov/rulemma/blob/main/benchmarks/bench_extra.py)). На открытом контрольном наборе живого современного русского 2018–2026 ([tests/golden/golden_modern_ru.tsv](https://github.com/DimaKorshikov/rulemma/blob/main/tests/golden/golden_modern_ru.tsv), 386 форм сленга, видео, ИИ/IT и повседневной речи) `rulemma 0.8.5` набирает 100.0% (против 25.9% у v0.4.2, 51.8% у simplemma, 57.8% у pymorphy3, 58.0% у Natasha и 68.4% у pymystem3). В чистом Go в этом же прогоне `v0.8.5` один вызов `LemmaKey` занимает 22.6 мкс (560 Б, 16 аллокаций), загрузка `Load("data")` — 544.6 мс (RSS 21.3 МБ), а потоковый CLI `rulemma tsv -mode semkey -workers 32` обрабатывает 500 000 строк с записью на диск за 2.514 с (198 904 строк/с). Полные сырые замеры: [benchmarks/results.json](https://github.com/DimaKorshikov/rulemma/blob/main/benchmarks/results.json), [benchmarks/results_extra.json](https://github.com/DimaKorshikov/rulemma/blob/main/benchmarks/results_extra.json) и [benchmarks/RESULTS.md](https://github.com/DimaKorshikov/rulemma/blob/main/benchmarks/RESULTS.md).

<details>
<summary>Сравнение в Node.js 22 (JavaScript / TypeScript + WASM против az.js и natural)</summary>

<br />

Воспроизводимый скрипт: [benchmarks/bench_js.mjs](https://github.com/DimaKorshikov/rulemma/blob/main/benchmarks/bench_js.mjs) (сырые результаты: [benchmarks/results_js.json](https://github.com/DimaKorshikov/rulemma/blob/main/benchmarks/results_js.json), отдельный процесс Node.js 22 на каждую библиотеку, 20 000 запросов, замер всех трёх библиотек подряд в равных условиях под высокой фоновой нагрузкой хоста):

| Библиотека (Node.js 22) | Общий RU | E-Com | Совр. RU | Старт | 1 запрос | Батч 20k |
|---|---:|---:|---:|---:|---:|---:|
| **rulemma 0.8.5** (Go WASM, MIT) | 99.2% | 100.0% | 100.0% | 2 476 мс | 377.2 мкс | 8 255 запр/с |
| az.js (OpenCorpora ~2015) | 88.7% | 63.3% | 74.6% | 555 мс | 479.4 мкс | 2 608 запр/с |
| natural (`PorterStemmerRu`) | 16.5% | 49.2% | 40.7% | 0 мс | 99.2 мкс | 22 181 запр/с |

Пакет `rulemma` в Node.js работает офлайн без `node-gyp` и внешних процессов, в 3.2 раза быстрее `az.js` на пакетной обработке (8 255 против 2 608 запр/с) и на 25–37 процентных пунктов точнее на товарной и современной лексике, сохраняя полный набор методов ядра (`semanticKey`, `key`, `analyze`, `analyzeBatch`, `wordCandidatesBatch`, `adjToNounBatch`, `inflectPhrase`, `agreeNumber`).

</details>

<details>
<summary>Примеры ответов: rulemma против pymorphy3, MyStem и simplemma</summary>

<br />

| Слово | rulemma 0.8.5 | pymorphy3 | MyStem | simplemma |
|---|---|---|---|---|
| спрей | спрей | спреть | спрей | спрей |
| кофемашина | кофемашина | кофемашин | кофемашина | кофемашина |
| кружка | кружка | кружка | кружка | кружок |
| худи | худи | худить | худить | худи |
| сяоми | сяоми | сяомь | сяомить | сяоми |
| см | см | смотреть | см | сантиметр |
| оцинкованные | оцинкованный | оцинковать | оцинковывать | оцинкованный |
| роботов-пылесосов | робот-пылесос | робот-пылесос | робот-пылесос | роботов-пылесосов |
| рофлит | рофлить | рофлита | рофлит | рофлит |
| промптов | промпт | промптов | промптов | промптов |
| скуфы | скуф | скуфа | скуф | скуфы |
| пеллетах | пеллета | пелгод | пеллет | пеллетах |
| таблет | таблет | табгод | таблет | таблет |
| духовой | духовой | духов | духовой | духовой |
| цветов (без контекста) | цвет | цвет | цветок | цветок |

</details>

## Открытые оговорки по методике замера

1. **Авторство тестовых наборов.** Все три файла ([benchmarks/gold_general_ru.tsv](https://github.com/DimaKorshikov/rulemma/blob/main/benchmarks/gold_general_ru.tsv), [benchmarks/gold_ecommerce_ru.tsv](https://github.com/DimaKorshikov/rulemma/blob/main/benchmarks/gold_ecommerce_ru.tsv), [benchmarks/gold_dedup_pairs.tsv](https://github.com/DimaKorshikov/rulemma/blob/main/benchmarks/gold_dedup_pairs.tsv)) и целевой набор современной лексики ([tests/golden/golden_modern_ru.tsv](https://github.com/DimaKorshikov/rulemma/blob/main/tests/golden/golden_modern_ru.tsv)) составлены авторами rulemma. В v0.2.1 были закрыты 5 реальных промахов, найденных при выпуске v0.2.0 (отпариватели, дочерей, воробьев, автодорог, большие), и зафиксированы в [CHANGELOG.md](https://github.com/DimaKorshikov/rulemma/blob/main/CHANGELOG.md) и эталонных тестах [tests/golden/](https://github.com/DimaKorshikov/rulemma/tree/main/tests/golden). Единственное расхождение на `gold_general_ru.tsv` (132/133, 99.2%) — честный бесконтекстный омоним цветов → цвет (в тесте ожидается цветок). На независимых внешних эталонах отдельно подтверждены разные задачи: согласование единиц измерения `Unicode CLDR 49` (97.5%, 115/118), склонение `UniMorph Inflect` (98.39%, 107 166/108 920) и связные тексты `UD Russian-GSD dev` (NOUN 92.7%, ADJ 85.3%, PROPN 85.7%, VERB 57.3%).
2. **Дедупликация F1 у конкурентов (13.6%–29.2%).** Из 40 положительных пар в `gold_dedup_pairs.tsv` 35 проверяют склейку относительного прилагательного с существительным (зимние кроссовки ↔ кроссовки на зиму, кожаный ремень ↔ ремень из кожи) и 5 — обычное словоизменение (13.6%–22.2% у лемматизаторов и 29.2% у стеммера SnowballStemmer с `FP=1`). Без `adj -> noun` метод `lemma_key` набирает 22.2%, а `semantic_key` — 100.0% (FP=0) и не склеивает 15 пар-ловушек (умные часы ≠ часы ум, мороженая рыба ≠ мороженое рыба, соленые огурцы ≠ соль огурцы).
3. **Одиночный вызов из Python.** При вызове по одному запросу в цикле pymorphy3 с `lru_cache` (31.4 мкс) и simplemma (33.3 мкс) быстрее rulemma (741.3 мкс) из-за перехода `ctypes → CGO`. Преимущество Go раскрывается при пакетной обработке (`lemmatize_all`, `lemmatize_batch`, `semantic_keys`, `keys_batch`, `analyze_batch`, `word_candidates_batch`, `adj_to_noun_batch`), в CLI и при вызове из Go.
4. **Кэш pymorphy3.** В тесте на 20 000 запросов словарь ограничен 751 уникальным токеном, поэтому `lru_cache(200_000)` показывает 31 852 запр/с. На реальных логах с миллионами уникальных артикулов и опечаток скорость падает в сторону режима без кэша (242 запр/с).

---

<a id="быстрый-старт"></a>

## Быстрый старт

### Python (нативный CGO через `ctypes`, 0 зависимостей)

Готовые колёса (`wheels`) собраны под Linux (`x86_64`, `aarch64`), macOS (`arm64`, `x86_64`) и Windows (`win_amd64`) для Python 3.9–3.14 — компилятор Go и внешние пакеты не требуются:

```bash
pip install rulemma
```

При установке из исходного кода (`sdist` или клона репозитория) нужны Go 1.23+ и компилятор C (`gcc` или `clang`):

```bash
git clone https://github.com/DimaKorshikov/rulemma.git
cd rulemma
make build            # собирает bin/rulemma и python/rulemma/librulemma.so
pip install .
```

```python
from rulemma import RuLemma, normalize_homoglyphs, normalize_phrase, preposition

print(normalize_phrase("  Чёрная кофемашина, 35 см! "))  # черная кофемашина 35 см
print(normalize_homoglyphs("Кабель 5cм intеl рrо"))      # Кабель 5см intel pro

with RuLemma(min_version="0.8.5", min_dict_version="2026.12.15", require_native=True) as lem:
    print(lem.backend, lem.library_version, lem.abi_version)  # native 0.8.5 1
    print(lem.word("спрей"), lem.word("см"))                  # спрей см
    print(lem.lookup_word("приоритетного"))                   # ('приоритетный', 'rule')

    # Смысловой ключ и технический профиль (дроби, размеры, слэши, спецификаторы)
    a = lem.semantic_key("зимние кроссовки найк")
    b = lem.semantic_key("кроссовки на зиму найк")
    assert a == b == "зима кроссовок найк"
    print(lem.semantic_key("зимние ботинки б/у", profile="technical"))
    # "б/у ботинок зима"

    # Морфоанализ (включая несловарные слова) и склонение товарных фраз
    assert lem.prep_governs("с", "дипломом") is True
    print(lem.inflect_phrase("стиральная машина LG F2V5", "accs"))
    # ('стиральную машину LG F2V5', True)
    print(lem.inflect_phrase("роботы-пылесосы Roborock", "nomn", "sing"))
    # ('робот-пылесос Roborock', True)
    print(lem.agree_number(21, "товар"), preposition("с", "скидкой"))
    # 21 товар со

    # Детерминированный отпечаток конфигурации (движок + словарь + overrides + опции) для кэшей
    fp = lem.fingerprint(profile="technical", preserve_prep_bindings=True)
    print(fp[:16])

    # Однопроходный параллельный батч в горутинах Go (без GIL)
    queries = ["зимние кроссовки найк", "кроссовки на зиму найк"]
    print(lem.lemmatize_all(queries, profile="technical"))
```

Для обработки тысяч и миллионов строк передавайте списки в `lemmatize_all`, `lemmatize_batch`, `lemma_keys`, `semantic_keys`, `keys_batch` или `normalize_homoglyphs_batch` — переход `ctypes → CGO` выполняется один раз на весь батч, а работа идёт параллельно на всех ядрах CPU.

> [!IMPORTANT]
> **Многопроцессность и `os.fork()`:** рантайм Go запускает фоновые потоки при загрузке разделяемой библиотеки. В Python используйте `multiprocessing.get_context("spawn")` либо создавайте `RuLemma()` только после `fork()`. При вызове в форкнутом потомке после загрузки библиотеки в родителе поднимается `RuntimeError` вместо зависания.

<details>
<summary>Расширенные возможности Python API (связки предлогов, омонимы, инспекция словаря, SEO-названия)</summary>

<br />

```python
from rulemma import RuLemma

with RuLemma(min_version="0.8.5") as lem:
    # Связки предлогов, защита главного слова и спецификаторы в техпрофиле
    k1 = lem.key("кофе без сахара с молоком", preserve_prep_bindings=True)
    k2 = lem.key("кофе с сахаром без молока", preserve_prep_bindings=True)
    assert k1 != k2

    k3 = lem.key("пластиковые окна", bind_purpose_prep=True)
    k4 = lem.key("пластик для окон", bind_purpose_prep=True)
    assert k3 != k4

    k5 = lem.key("зеркальный пластик", keep_words={"пластик"})
    k6 = lem.key("пластиковое зеркало", keep_words={"пластик"})
    assert k5 != k6

    assert lem.semantic_key("витамин с 1000", profile="technical") == lem.semantic_key(
        "витамин C 1000", profile="technical"
    )

    # Все словарные кандидаты для омонима и защита предлога от цифр ("витамин С 1000")
    print(lem.analyze("пил")["candidates"])
    assert lem.prep_governs("с", "1000") is False

    # Инспекция словаря и пакетный морфоанализ за 1 переход Python -> CGO (см. замеры выше)
    print(lem.is_known_batch(["кофемашина", "пеллетах", "абракадабра"]))  # [True, True, False]
    print(lem.analyze_batch(["пил", "гастроемкости", "выпасти"]))
    print(lem.word_candidates_batch(["пил", "стали"]))
    print(lem.adj_to_noun_batch(["зимние", "малярный"]))                  # [('зима', True), ('малярный', False)]
    print(lem.noun_to_adjs("зима"))                                       # ['зимний', ...]
    print(lem.normalize_homoglyphs_batch(["Кабель 5cм", "intеl рrо"]))

    # Согласование прилагательных и сборка SEO-названий с лимитом длины
    print(lem.agree_adjective("мужской", "Парка"))  # ('мужская', True)
    print(lem.build_seo_name("Сумка кожаная", "Сумка", ["кожаный", "синие"], 100))
    # ('Сумка кожаная, синяя', 1, 1)
```

</details>

<details>
<summary>Go (go get, embedded 2.9 МБ / -tags rulemma_core 1.3 МБ, LoadMemory)</summary>

<br />

Модуль не имеет внешних зависимостей; потокобезопасность проверена под `go test -race ./...`. Доступны три режима загрузки: с диска (`rulemma.Load("data")`), встраивание одной строкой через `rulemma/embedded` (2.9 МБ все 8 таблиц или 1.3 МБ ядра с `-tags rulemma_core`) и загрузка из памяти (`rulemma.LoadMemory` + отложенная `LoadTable`).

```bash
go get github.com/DimaKorshikov/rulemma
```

```go
package main

import (
    "fmt"
    "log"

    "github.com/DimaKorshikov/rulemma"
    "github.com/DimaKorshikov/rulemma/embedded"
)

func main() {
    lem, err := embedded.Load() // или rulemma.Load("data")
    if err != nil {
        log.Fatal(err)
    }

    fmt.Println(rulemma.NormalizePhrase("Чёрная, 35 см!", false)) // черная 35 см
    fmt.Println(lem.Word("отпариватели"))                         // отпариватель
    fmt.Println(lem.SemanticKey("зимние кроссовки найк"))         // зима кроссовок найк

    tech := rulemma.KeyOptions{
        Semantic:             true,
        Profile:              "technical",
        PreservePrepBindings: true,
    }
    fmt.Println(lem.KeyWithOptions("кофе без сахара с молоком", tech))
    // без_сахар кофе молоко
    fmt.Println("fingerprint:", lem.Fingerprint(tech)[:16])

    fmt.Println(lem.PrepGoverns("с", "цинком")) // true
    inf, _ := lem.InflectPhrase("стиральная машина LG F2V5", "accs", "")
    fmt.Println(inf, "|", lem.AgreeNumber(21, "товар"))
    // стиральную машину LG F2V5 | 21 товар
}
```

</details>

<details>
<summary>CLI (bin/rulemma — потоковая обработка TSV и stdin в горутинах)</summary>

<br />

```bash
make build-cli

# Версия движка/ABI, статистика словарей, SHA-256 overrides и fingerprint (в т.ч. --json)
./bin/rulemma version
./bin/rulemma info --data data --json

# Поток через stdin (режимы: text | key | semkey | both | all | norm)
printf "зимние ботинки б/у\nкофе без сахара с молоком\n" \
  | ./bin/rulemma lemmatize --mode semkey --profile technical --bind-preps

# Морфологический разбор и склонение
./bin/rulemma analyze пил
./bin/rulemma inflect --case accs стиральная машина LG F2V5

# Потоковый TSV (O(workers) RAM: ~58 МБ на --workers 4; 199k строк/с в -mode semkey на 32 с записью на диск под высокой нагрузкой хоста)
./bin/rulemma tsv --in queries.tsv --out out.tsv --col 0 --mode all --workers 4
```

</details>

<details>
<summary>JavaScript / TypeScript (Node.js 18+, браузер, WebAssembly — 0 зависимостей)</summary>

<br />

Пакет [js/](https://github.com/DimaKorshikov/rulemma/tree/main/js) поставляется с готовым модулем `rulemma-thin.wasm` (1.37 МБ gzip), `wasm_exec.js`, открытыми словарями и строгими типами TypeScript (ESM, CommonJS и отдельная точка входа `rulemma/browser` без Node-импортов):

```ts
import { createRuLemma } from "rulemma";

const lem = await createRuLemma();
try {
  console.log(lem.word("кроссовками"));                        // "кроссовок"
  console.log(lem.semanticKey("Купить деревянный стол"));       // "дерево стол"
  console.log(lem.agreeNumber(5, "cd-проигрыватель"));          // "5 cd-проигрывателей"
  console.log(lem.inflectPhrase("подставка для турки", "accs").result);
} finally {
  lem.close();
}
```

Поддерживаются несколько независимых экземпляров в одном процессе или Web Worker и добавление своих правок без копирования базовых словарей в памяти (`lem.withOverrides({ битой: "бита" })`). Сборка и проверка полного паритета с Go из репозитория: `make test-npm`. Подробная документация: [js/README.md](https://github.com/DimaKorshikov/rulemma/blob/main/js/README.md).

</details>

<details>
<summary>WebAssembly (make build-wasm — 3 профиля: thin 1.36 МБ / core 2.66 МБ / full 4.27 МБ gzip-9)</summary>

<br />

Модуль [cmd/rulemma-wasm/](https://github.com/DimaKorshikov/rulemma/tree/main/cmd/rulemma-wasm) собирается командой `make build-wasm` в три профиля (в `bin/wasm/` автоматически копируются `wasm_exec.js`, `LICENSE` и `THIRD_PARTY_LICENSES`):

```bash
make build-wasm
# bin/wasm/rulemma-thin.wasm  raw= 5.11 MB  gzip-9= 1.36 MB  (LoadMemory/LoadTable)
# bin/wasm/rulemma-core.wasm  raw= 6.47 MB  gzip-9= 2.66 MB  (wasm_embed,rulemma_core)
# bin/wasm/rulemma-full.wasm  raw= 8.09 MB  gzip-9= 4.27 MB  (wasm_embed)
```

В режиме `thin` браузер компилирует `rulemma-thin.wasm` (1.36 МБ gzip-9) параллельно с загрузкой базовых таблиц (`lemmas.tsv.gz` + `adj_noun.tsv.gz` + `overrides.tsv` = 1.28 МБ), а `paradigms.tsv.gz` (223 КБ) или `morph.tsv.gz` (730 КБ) докачивает по требованию через `loadTable` / `rulemmaLoadTableH`.

</details>

---

<a id="архитектура-конвейера"></a>

## Архитектура конвейера

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://raw.githubusercontent.com/DimaKorshikov/rulemma/v0.8.5/assets/pipeline-dark.svg" />
    <source media="(prefers-color-scheme: light)" srcset="https://raw.githubusercontent.com/DimaKorshikov/rulemma/v0.8.5/assets/pipeline-light.svg" />
    <img src="https://raw.githubusercontent.com/DimaKorshikov/rulemma/v0.8.5/assets/pipeline-light.svg" alt="Архитектура конвейера rulemma 0.8.5: очистка, байтовая арена без GC, ленивые таблицы и среды выполнения" width="960" />
  </picture>
</p>

---

## Когда лучше взять Natasha, MyStem, pymorphy3 или simplemma

`rulemma` — лёгкий словарный движок с предложным снятием частых омонимов, рассчитанный на короткие поисковые запросы, товарные каталоги, SEO-кластеризацию и пакетные задачи на миллионы строк.

- Берите [Natasha](https://github.com/natasha/natasha) или [Яндекс MyStem](https://yandex.ru/dev/mystem/), если разбираете связные предложения, новости и отзывы, где смысл определяется широким синтаксисом без подсказки предлога («в душе спокойно» vs «мыться в душе», «лепнина с цветами» vs «букет с цветами»), либо нужны NER и синтаксический разбор. Предложные омонимы с падежным управлением («из нержавеющей стали» vs «они стали работать», «для торцевых пил» vs «он пил воду») `rulemma` различает сама.
- Берите [pymorphy3](https://github.com/no-plagiarism/pymorphy3), если нужны вероятностные предсказатели редких несловарных глаголов или полный набор редких граммем OpenCorpora (вид, залог, наклонение, лицо). Для существительных, прилагательных, причастий, предложного управления и омонимов в `rulemma` уже встроены `analyze`, `prep_governs`, `inflect` и `inflect_phrase`.
- Берите [simplemma](https://github.com/adbar/simplemma), если проект мультиязычный (40+ языков) и нужен чистый Python без нативных расширений.
- Берите **rulemma**, если обрабатываете русскоязычные поисковые запросы, каталоги и теги, хотите убрать ошибки OpenCorpora на брендах, единицах измерения и причастиях, беречь технические характеристики, склеивать пары прилагательное ↔ существительное и укладываться в 47.1 МБ базового RSS в Python (77.3 МБ пик на батче 20k, 21.3 МБ в Go) при высокой скорости пакетной обработки под MIT-лицензией.

---

<a id="словари-и-настройка-под-свой-домен"></a>

## Словари и настройка под свой домен

Все данные лежат в папке `data/` в сжатых TSV-файлах общим весом 2.9 МБ с манифестом версий и контрольных сумм SHA-256 [data/manifest.json](https://github.com/DimaKorshikov/rulemma/blob/main/data/manifest.json).

<details open>
<summary>Состав 8 таблиц словаря (dict_version: 2026.12.15, schema_version: 1)</summary>

<br />

- `data/lemmas.tsv.gz` — 239 925 очищенных русских и товарных словоформ (включая живую современную лексику 2018–2026 из `tools/modern_ru_lexicon.py`, полные парадигмы `флис`, `флисовый`, `флизелин`, `трансформер`, `буддлея`, `катальпа`, `кордилина`, `пилея`, `хойя`, `кран-букса`, `приспособа`, `калимба`, дозаполнение 527 строго однозначных кратких страдательных причастий прошедшего времени, подборки личных форм глаголов, кратких прилагательных, дефисных неопределённых местоимений и наречий `-то`/`-нибудь`/`-либо`/`кое-`, базовые формы `третьему`/`третьими`, `прогонять` и `лихва`, материализованные словарные формы `-ую`, род. п. `-а` и коротких конфликтов `-ии`/`-ию`, очистку 154 несловарных форм жен. р. на `-ы`/`-и`, проходы очистки несловарных мужских род. п./фамилий (`352`), самолемм на `-ы` (`82`) и перепривязки входящих ссылок (`32`), исправление несловарных прилагательных на `-ой`, топонимических совпадений с `ADJF`, 34 несогласованных косвенных форм прилагательных среднего рода на `-ое`/`-ее` и омонимии `яма` против архаичного `ям`, нормализацию 3 873 причастий, ударных `-ой` (включая `основной`) и `-овой/-евой` прилагательных, защиту 2–3-буквенных слов, однозначных инфинитивов на `-и`, буквенно-цифровых дефисных кодов серий, защиту от ложных отчеств `-ыч`, `*-биотики` и выдуманных склонений неизменяемых `Fixd`-лемм, несловарных форм без супплетивных искажений, дефисных наречий/префиксоидов и 241 формы дефисных городов).
- `data/adj_forms.tsv.gz` — 74 396 словоформ прилагательных и причастий для согласования по роду и числу (индекс по 18 850+ основам в 4-слотовой арене).
- `data/types.tsv.gz` — 4 669 записей рода и числа для товарных типов (с проверкой рода и поддержкой мн. ч. и составных названий в `TypeGram`, плюс резерв через `morph.tsv.gz`).
- `data/adj_noun.tsv.gz` — 3 949 проверенных относительных пар прилагательное → существительное (`tools/build_adj_noun.py`) с защитой от смыслового дрейфа.
- `data/morph.tsv.gz` — 168 888 словоформ с 32-битной маской грамматических признаков (POS, род, число, падежи, одушевлённость, `Pltm`/`Sgtm`/`Fixd`, словарные признаки буквы `ё` и омографов `е`/`ё`, точные падежные маски для косвенных форм типов товаров, общетехнические неизменяемые аббревиатуры и 14 749 однозначных инфинитивов OpenCorpora; загружается лениво).
- `data/alt_lemmas.tsv.gz` — 12 539 омонимичных словоформ со всеми словарными разборами, родами (`#G`, 9 198 записей) и грамматическим числом (`#N`, 12 426 записей) кандидатов (загружается лениво).
- `data/paradigms.tsv.gz` — 46 285 записей (354 суффиксные парадигмы для 45 512 существительных, прилагательных, причастий, единиц СИ/IT и современной лексики, 419 послотовых карт `ё` и флаг субстантиватов `PF_SUBX`; загружается лениво).
- `data/overrides.tsv` — 561 базовое ручное правило с наивысшим приоритетом.
- `data/manifest.json` — схема `schema_version: 1`, версия словаря, счётчики записей и SHA-256 хеши всех файлов.

</details>

Один или несколько своих файлов переопределений подключаются без пересборки словарей (последующий файл перекрывает предыдущий): через повторяемый `--overrides base.tsv --overrides project.tsv` в CLI, `RuLemma(overrides=["base.tsv", "project.tsv"])` в Python или `rulemma.LoadWithOverrides("data", "base.tsv", "project.tsv")` в Go. Для сервисов с несколькими проектами и раздельными каталогами доступны лёгкие слои `base.WithOverrides(paths...)` / `base.WithOverridesMap(map)` (в Python — `base.with_overrides(*paths)` и `base.with_overrides_map(dict)` на нативном бэкенде; все слои сохраняются и в `lemmatize_tsv()`): дочерний экземпляр разделяет базовые байтовые арены без копирования в памяти (см. [examples/10_ecommerce_overrides/](https://github.com/DimaKorshikov/rulemma/tree/main/examples/10_ecommerce_overrides)):

```tsv
# слово<TAB>лемма
ушм	болгарка
квадрокоптеры	дрон
```

---

## Примеры использования (`examples/01..15` и Jupyter-тетрадки с API)

В папке [examples/](https://github.com/DimaKorshikov/rulemma/blob/main/examples/README.md) собраны два набора проверяемых примеров:

- **15 локальных примеров** (Python, Go и CLI): базовая лемматизация, сравнение со стеммингом, пакетная обработка 100 000 строк и TSV, миграция с pymorphy3, Go-горутины с `embedded.Load()`, предобработка, собственные стоп-слова, частотный анализ, дедупликация запросов, пользовательские `overrides.tsv`, сборка SEO-названий, TF-IDF, возможности v0.3–v0.4, [выбор режима ключа на 50 контрастных парах](https://github.com/DimaKorshikov/rulemma/blob/main/examples/14_contrastive_key_modes/main.py) и [живой современный русский 2018–2026](https://github.com/DimaKorshikov/rulemma/blob/main/examples/15_modern_russian_2026/main.py).
- **5 Jupyter-тетрадок с HTTP API** ([examples/notebooks/](https://github.com/DimaKorshikov/rulemma/blob/main/examples/notebooks/README.md)) для Google Colab и локального Jupyter без установки Go: быстрый старт, дедупликация с техпрофилем, морфоанализ/склонение/SEO-названия, частотный анализ с TF-IDF и потоковая обработка CSV/TSV с повторами при сбоях и контролем квоты. Бесплатный API-ключ выпускается в личном кабинете [rulemma.ru/account/](https://rulemma.ru/account/).

<details>
<summary>Какой режим ключа выбрать: поиск кандидатов против безопасной склейки (50 контрастных пар)</summary>

<br />

| Режим | Верные склейки | Ложные склейки | Когда использовать |
|---|---:|---:|---|
| `normalize_phrase` | 0/25 (0%) | 0/25 (0%) | Точный кэш строк без потери порядка слов |
| `lemmatize` | 1/25 (4%) | 0/25 (0%) | Полнотекстовый поиск и направленные фразы («из Омска в Томск») |
| `lemma_key` | 8/25 (32%) | 10/25 (40%) | Базовая группировка кандидатов без `adj -> noun` |
| `semantic_key` | 13/25 (52%) | 17/25 (68%) | Широкий охват кандидатов |
| `profile="technical"` + `compact_codes` | 23/25 (92%) | 16/25 (64%) | Широкий охват товарных запросов с сохранением дробей, размеров и кодов |
| `+ preserve_prep_bindings` | 23/25 (92%) | 12/25 (48%) | Защита отрицаний («без сахара с молоком» ≠ «с сахаром без молока») |
| `+ bind_purpose_prep` | 17/25 (68%) | 5/25 (20%) | Безопасная авто-склейка («пластиковые окна» ≠ «пластик для окон») |

Полный воспроизводимый тест: [examples/14_contrastive_key_modes/main.py](https://github.com/DimaKorshikov/rulemma/blob/main/examples/14_contrastive_key_modes/main.py) и [tests/golden/golden_contrastive_pairs.tsv](https://github.com/DimaKorshikov/rulemma/blob/main/tests/golden/golden_contrastive_pairs.tsv).

</details>

<details>
<summary>Структура репозитория</summary>

```text
rulemma/
├── version.go             # Version (0.8.5), ABIVersion (1), DictSchemaVersion (1)
├── arena.go               # Байтовые арены без GC-указателей + hash/maphash
├── fingerprint.go         # VersionInfo, OverridesSHA256, детерминированный Fingerprint
├── memfs.go               # Потокобезопасная in-memory fs.FS (LoadMemory / LoadTable)
├── dict.go                # Потоковый zero-alloc загрузчик .tsv.gz и manifest.json
├── lemmatizer.go          # NormalizePhrase, Word, LookupWord, LemmaKey, SemanticKey, SEOName
├── disambig.go            # Контекстное предложное снятие омонимии во фразах (без ленивых таблиц)
├── technical.go           # NormalizeHomoglyphs, TokenizeTechnical, KeyWithOptions
├── morph.go               # Ленивый морфоанализ: Analyze, WordCandidates, PrepGoverns
├── morph_infer.go         # Вывод морфологии для несловарных словоформ через paradigms.tsv.gz
├── inflect.go             # Склонение: Inflect, InflectPhrase, AgreeNumber, Preposition
├── inflect_productive.go  # Продуктивное склонение несловарных и сложных существительных, ё
├── embedded/              # //go:embed (2.9 МБ или 1.3 МБ с -tags rulemma_core)
├── capi/                  # Обратно совместимая C-shared библиотека (ABI v1) и чистый C free (free.c)
├── cmd/rulemma/           # Параллельный CLI (version, info, lemmatize, tsv, analyze)
├── cmd/rulemma-wasm/      # WebAssembly handle-API (thin 1.36 МБ / core 2.66 МБ / full 4.27 МБ)
├── python/rulemma/        # Python-пакет без зависимостей (ctypes + fork-safety + Windows DLL)
├── js/                    # Пакет JavaScript/TypeScript + WASM (ESM, CJS, browser, 0 зависимостей)
├── packaging/conda-forge/ # Рецепт rattler-build (recipe.yaml) для conda-forge
├── data/                  # Компактные словари (.tsv.gz), overrides.tsv, manifest.json
├── assets/                # Акварельная обложка и Light/Dark SVG-графики README
├── examples/              # 15 локальных примеров (Python/Go/CLI) и 5 Jupyter-тетрадок (API)
├── tools/                 # Сборка словарей, modern_ru_lexicon.py, manifest и release_check.py
├── benchmarks/            # Эталонные наборы (.tsv), сравнение библиотек (Python/JS), render_charts.py
├── tests/                 # Python-тесты, тесты примеров и tests/golden/
├── THIRD_PARTY_LICENSES   # Реестр лицензий и происхождения таблиц (MIT / CC BY-SA 3.0 / CLDR)
└── MANIFEST.in            # Строгий перечень файлов для исходной сборки (sdist)
```

</details>

<details>
<summary>Воспроизведение тестов, WASM, бенчмарков и графиков</summary>

```bash
# Сборка CLI и разделяемой библиотеки, проверка манифеста, Go (-race), Python и examples
make build
make release-check
make test

# Сборка 3 профилей WebAssembly (thin / core / full) в bin/wasm/
make build-wasm

# Сравнение 8 библиотек + масштабирование до 1M + перегенерация SVG-ассетов README
python3 -m venv .venv-bench
.venv-bench/bin/pip install "setuptools<81" pymorphy3 mawo-pymorphy3 steosmorphy \
  natasha pymystem3 simplemma snowballstemmer
.venv-bench/bin/python benchmarks/compare_models.py --scale
make charts
```

</details>

---

## Авторы и лицензия

Авторы: **Коршиков Дмитрий и Gemini**. Официальный сайт проекта: [rulemma.ru](https://rulemma.ru/).

Код распространяется под лицензией MIT, подробности в файле [LICENSE](https://github.com/DimaKorshikov/rulemma/blob/main/LICENSE). Полный реестр лицензий и происхождения словарных таблиц (MIT для кода и ручных переопределений, CC BY-SA 3.0 для производных морфологических таблиц на базе [OpenCorpora](https://opencorpora.org/), Unicode-3.0 для эталона CLDR 49) приведён в файле [THIRD_PARTY_LICENSES](https://github.com/DimaKorshikov/rulemma/blob/main/THIRD_PARTY_LICENSES).
