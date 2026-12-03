# rulemma (JavaScript / TypeScript + WebAssembly)

Быстрый словарный движок морфологии русского языка на базе Go WebAssembly для **Node.js 18+**, браузеров и Web Workers — без внешних зависимостей, без `node-gyp` и без вызова сторонних консольных утилит.

Поведение, словари (`226 148` словоформ, `74 431` форма прилагательных, `139 754` морфологических записи, `46 184` записи парадигм склонения) и контрольный отпечаток `fingerprint()` полностью совпадают с Go-ядром и Python-пакетом `rulemma`.

## Установка

```bash
npm install rulemma
```

В состав пакета уже входят скомпилированный `wasm/rulemma-thin.wasm`, соответствующий ему `wasm/wasm_exec.js` и открытые словари `data/*.tsv.gz` — в Node.js библиотека работает офлайн сразу после установки.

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

  console.log(lem.agreeAdjective("оцинкованный", "Маркер-краска").result);
  // -> "оцинкованный"

  console.log(lem.analyze("пил"));
  // -> { word: "пил", lemma: "пить", pos: "VERB", is_homonym: true, candidates: [...] }
} finally {
  lem.close();
}
```

Поддерживается также подключение через `require("rulemma")` (CommonJS) и автоматическое освобождение через `using lem = await createRuLemma()` (Node.js 22+).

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

// При необходимости догрузить склонение позже:
await lem.loadTableFromUrl("paradigms.tsv.gz", "/assets/data/paradigms.tsv.gz");
```

## Основные методы

- **Лемматизация и ключи:** `word`, `lookupWord`, `isKnown`, `isKnownBatch`, `lemmatize`, `lemmatizeBatch`, `lemmaKey`, `semanticKey`, `key`, `keysBatch`, `lemmatizeAll`, `tokenizeTechnical`, `normalizeHomoglyphs`, `normalizeHomoglyphsBatch`.
- **Морфология:** `analyze`, `wordCandidates`, `prepGoverns`, `typeGram`.
- **Склонение и согласование:** `inflect`, `inflectAdj`, `inflectPhrase`, `allForms`, `agreeNumber`, `agreeAdjective`, `preposition`, `buildSeoName`.
- **Управление и воспроизводимость:** `withOverrides`, `loadTable`, `loadTableFromUrl`, `stats`, `versionInfo`, `manifest`, `fingerprint`, `close`.

## Лицензия

Исходный код распространяется под лицензией MIT (`LICENSE`). Сведения о лицензиях словарей и сторонних компонентов приведены в `THIRD_PARTY_LICENSES`.
