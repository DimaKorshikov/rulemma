<div align="center">

<h1>rulemma</h1>

<p>Словарный лемматизатор, компактный морфоанализатор и движок склонения русского языка<br />
JavaScript / TypeScript + Go WebAssembly (Node.js 18+, браузеры и Web Workers)</p>

<p>
  <a href="https://rulemma.ru/"><img src="https://img.shields.io/badge/website-rulemma.ru-C46542?style=flat-square" alt="Website rulemma.ru" /></a>
  <a href="https://www.npmjs.com/package/rulemma"><img src="https://img.shields.io/badge/npm-v0.8.3-4E7B99?style=flat-square" alt="npm v0.8.3" /></a>
  <a href="https://nodejs.org/"><img src="https://img.shields.io/badge/Node.js-18%2B-4F7D63?style=flat-square" alt="Node.js 18+" /></a>
  <a href="https://github.com/DimaKorshikov/rulemma/blob/main/LICENSE"><img src="https://img.shields.io/badge/License-MIT-2E3538?style=flat-square" alt="License MIT" /></a>
</p>

<p>
  <a href="https://rulemma.ru/">Официальный сайт rulemma.ru</a> ·
  <a href="https://rulemma.ru/tools/">Попробовать в браузере (WASM)</a> ·
  <a href="https://rulemma.ru/api/">HTTP API</a> ·
  <a href="https://github.com/DimaKorshikov/rulemma">GitHub</a> ·
  <a href="https://github.com/DimaKorshikov/rulemma/blob/main/CHANGELOG.md">История изменений</a>
</p>

</div>

---

Быстрый словарный движок морфологии русского языка на базе Go WebAssembly для **Node.js 18+**, браузеров и Web Workers — без внешних зависимостей, без `node-gyp` и без вызова сторонних консольных программ.

Поведение, открытые словари (`dict_version: 2026.12.13`: `239 883` словоформы, `74 400` форм прилагательных, `168 828` морфологических записей, `46 275` записей парадигм склонения) и контрольный отпечаток `fingerprint()` полностью совпадают с Go-ядром и Python-пакетом [rulemma](https://rulemma.ru/).

## Установка

```bash
npm install rulemma
```

В состав пакета уже входят скомпилированный `wasm/rulemma-thin.wasm`, соответствующий ему `wasm/wasm_exec.js` и открытые словари `data/*.tsv.gz` — в Node.js библиотека готова к работе без подключения к интернету сразу после установки.

## Быстрый старт (Node.js ESM и CommonJS)

```ts
import { createRuLemma } from "rulemma";

const lem = await createRuLemma();
try {
  console.log(lem.word("кроссовками"));
  // -> "кроссовок"

  console.log(lem.semanticKey("Купить деревянный стол недорого"));
  // -> "дерево стол"

  console.log(lem.key("кабель 3х2,5 мм 12 В", { profile: "technical", semantic: true }));
  // -> "12 3x2.5 в кабель мм"

  console.log(lem.inflectPhrase("подставка для турки", "accs").result);
  // -> "подставку для турки"

  console.log(lem.agreeNumber(5, "cd-проигрыватель"));
  // -> "5 cd-проигрывателей"

  // Явный выбор леммы и рода для омонимов ("пар" vs "пара")
  console.log(lem.agreeNumber(55, "пар"));                              // -> "55 пар"
  console.log(lem.agreeNumber(55, "пар", { lemma: "пар" }));            // -> "55 паров"
  console.log(lem.agreeNumber(2, "новых пар", { gender: "femn" }));     // -> "2 новые пары"
  console.log(lem.inflect("пар", "gent", "plur", { lemma: "пара" }));   // -> { result: "пар", changed: true }

  console.log(lem.agreeAdjective("оцинкованный", "Маркер-краска").result);
  // -> "оцинкованный"

  console.log(lem.analyze("сложенный"));
  // -> { word: "сложенный", lemma: "сложенный", in_vocab: true, known: true, has_yo: true, yo_ambiguous: true, ... }
} finally {
  lem.close();
}
```

Поддерживается также подключение через `require("rulemma")` (CommonJS) и автоматическое освобождение ресурсов через `using lem = await createRuLemma()` (Node.js 22+).

## Несколько независимых экземпляров и свои правки (`withOverrides`)

Можно одновременно использовать несколько экземпляров и добавлять свои словари правок (в виде объекта `{ слово: лемма }`, бинарного TSV или `.tsv.gz`) без копирования базовых словарей в памяти:

```ts
const base = await createRuLemma();
const custom = base.withOverrides({ битой: "бита", мойбренд: "мойбренд" });

console.log(base.word("битой"));   // "битый"
console.log(custom.word("битой")); // "бита"

custom.close();
base.close();
```

## Использование в браузере и Web Worker

Для браузера подключите `rulemma/wasm_exec.js` (он задаёт `globalThis.Go`) и укажите URL до `rulemma-thin.wasm` и папки `data/`:

```ts
import { createRuLemma } from "rulemma/browser";

const lem = await createRuLemma({
  wasmUrl: "/assets/rulemma-thin.wasm",
  dataBaseUrl: "/assets/data/",
  tables: "core", // загружает базовые таблицы; morph/paradigms можно догрузить позже
});

// При необходимости догрузить базовое склонение позже:
await lem.loadTableFromUrl("paradigms.tsv.gz", "/assets/data/paradigms.tsv.gz");
// Для полного морфоанализа, снятия омонимии (InflectOptions) и супплетивных форм (лет, цветы, судов):
await lem.loadTableFromUrl("morph.tsv.gz", "/assets/data/morph.tsv.gz");
await lem.loadTableFromUrl("alt_lemmas.tsv.gz", "/assets/data/alt_lemmas.tsv.gz");
```

## Основные методы

- **Лемматизация и ключи:** `word`, `lookupWord`, `isKnown`, `isKnownBatch`, `lemmatize`, `lemmatizeBatch`, `lemmaKey`, `semanticKey`, `key`, `keysBatch`, `lemmatizeAll`, `adjToNoun`, `adjToNounBatch`, `tokenizeTechnical`, `normalizeHomoglyphs`, `normalizeHomoglyphsBatch`.
- **Морфология:** `analyze`, `analyzeBatch`, `wordCandidates`, `wordCandidatesBatch`, `prepGoverns`, `typeGram`.
- **Склонение и согласование:** `inflect`, `inflectAdj`, `inflectPhrase`, `allForms`, `agreeNumber`, `agreeAdjective`, `preposition`, `buildSeoName`.
- **Управление и воспроизводимость:** `withOverrides`, `loadTable`, `loadTableFromUrl`, `stats`, `versionInfo`, `manifest`, `fingerprint`, `close`.

## Ссылки и лицензия

Официальный сайт проекта: [rulemma.ru](https://rulemma.ru/) · Онлайн-инструменты в браузере: [rulemma.ru/tools/](https://rulemma.ru/tools/) · Документация HTTP API: [rulemma.ru/api/](https://rulemma.ru/api/) · Исходный код: [GitHub](https://github.com/DimaKorshikov/rulemma).

Исходный код распространяется под лицензией MIT (`LICENSE`). Сведения о лицензиях словарей и сторонних компонентов приведены в `THIRD_PARTY_LICENSES`.
