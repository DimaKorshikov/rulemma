# Рецепт `conda-forge` для `rulemma`

Эта папка содержит готовый рецепт формата `rattler-build` (`recipe.yaml`, `schema_version: 1`) для публикации пакета `rulemma` в канал [`conda-forge`](https://conda-forge.org/) (`conda install -c conda-forge rulemma` / `pixi add rulemma`).

## Как подать PR в `conda-forge/staged-recipes`

1. После выхода релиза `vX.Y.Z` на PyPI получите SHA-256 архива `rulemma-X.Y.Z.tar.gz` (официальный сайт: [rulemma.ru](https://rulemma.ru/)):

```bash
curl -sL "https://pypi.org/pypi/rulemma/0.7.0/json" \
  | python3 -c "import json,sys; d=json.load(sys.stdin); print([u['digests']['sha256'] for u in d['urls'] if u['packagetype']=='sdist'][0])"
```

2. Подставьте полученный `sha256` и актуальную `version` в `recipe.yaml`.
3. Сделайте форк [`conda-forge/staged-recipes`](https://github.com/conda-forge/staged-recipes), скопируйте `recipe.yaml` в `recipes/rulemma/recipe.yaml` и откройте Pull Request.
4. После зелёных сборок CI (`linux-64`, `linux-aarch64`, `osx-arm64`, `osx-64`, `win-64`) и ревью мейнтейнеров `conda-forge` создаст отдельный репозиторий `conda-forge/rulemma-feedstock`, который дальше будет обновляться автоматически ботом `regro-cf-autotick-bot` при каждом новом релизе на PyPI.

## Особенности сборки

- Нативная разделяемая библиотека (`librulemma.so` / `librulemma.dylib` / `rulemma.dll`) компилируется из исходников Go (`./capi`) с `CGO_ENABLED=1` компилятором `go-cgo` без внешних Go-зависимостей (`go.mod` не имеет сторонних модулей).
- Все открытые словари (`data/*.tsv.gz`, `data/overrides.tsv`, `data/manifest.json`) и файлы лицензий (`LICENSE`, `THIRD_PARTY_LICENSES`) упаковываются внутрь пакета автоматически через `setup.py`.
