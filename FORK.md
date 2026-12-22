# Форк

Форк [`raohwork/forgejo-mcp`](https://github.com/raohwork/forgejo-mcp) (MPL-2.0)
с нашими правками поверх. Публичная копия —
[`xandr0s/forgejo-mcp`](https://github.com/xandr0s/forgejo-mcp), ветка `master`.

`master` = апстрим + все наши патчи. Собирать и ставить надо отсюда: в
апстримовой сборке и в образе `ronmi/forgejo-mcp` наших тулов нет (см.
таблицу ниже).

## Копия на GitHub

Основной репозиторий — наш внутренний Forgejo: там PR и сборка образа для
прода. GitHub — копия одного `master`: после каждого пуша в `master`
её обновляет `.forgejo/workflows/mirror-github.yml`, только перемоткой вперёд,
по deploy key с записью в один этот репозиторий (секрет `GH_DEPLOY_KEY`).

Правки вносить только во внутреннем репозитории. В `master` на GitHub
напрямую не пушить: ветки разойдутся, задание копирования начнёт падать и
будет падать, пока расхождение не сведут мержем во внутреннем `master`.
Остальные ветки на GitHub (головы PR в апстрим) задание не трогает.

## Версии

```
v<следующая апстримовая патч-версия>-flant.<n>
```

Сейчас — `v0.0.8-flant.5`: апстрим на `v0.0.7`, мы идём впереди него и ещё не
являемся его `v0.0.8`.

**Почему не `+flant.<n>`, как в форке `disciplined-agentic-engineering`.** Там
суффикс через `+` — build metadata по semver, которая на порядок версий не
влияет, и это ровно нужный смысл: «база та же, сборка наша». Здесь так нельзя:
Go-модули запрещают build metadata в версиях (единственное исключение —
`+incompatible`), и тег `v0.0.7+flant.1` сломает установку через `go install`.

Поэтому берём pre-release **следующей** версии. `v0.0.8-flant.1` сортируется
выше `v0.0.7` и ниже будущего `v0.0.8` — то есть «новее апстрима, но не он
сам». Вариант `v0.0.7-flant.1` был бы хуже: pre-release сортируется **ниже**
своей версии, и форк выглядел бы старее апстрима, из которого собран.

Счётчик: новая правка на той же апстримовой базе — `-flant.<n+1>`; апстрим
выпустил `v0.0.8` — подтягиваем и начинаем с `v0.0.9-flant.1`.

Версия живёт в `types/version.go`. **Ведущая `v` обязательна**: `cmd/lib.go`
отдаёт в MCP-хендшейк `types.VERSION[1:]`, и без неё версия уезжает обрезанной
(у апстрима там `"dev-test"`, то есть клиент видит `ev-test`).

Тегов форк не ставит: `.forgejo/workflows/release.yml` из апстрима на тег
собирает и публикует образ под учёткой апстрима. Ставить с `master`.

## Чем расходимся

| Что | Коммиты | Апстрим |
| --- | --- | --- |
| `list_action_run_jobs`, `get_action_job_logs`, `dispatch_workflow` | `851d9eb`, `78f9934` | [PR #17](https://github.com/raohwork/forgejo-mcp/pull/17), не разобран |
| `get_action_job_logs` по ссылке на задание (`url`), `list_action_run_jobs` по номеру запуска (`run_number`) | `1df4c3c` | — |
| `create_repository` | `2b7e683` | [PR #18](https://github.com/raohwork/forgejo-mcp/pull/18), не разобран |
| Справка `--help`: строка про `create_pull_request` | `fcc4ce0` | [PR #16](https://github.com/raohwork/forgejo-mcp/pull/16), не разобран |
| ID метки в markdown-выводе | `174afdd` | то же в чужом [PR #11](https://github.com/raohwork/forgejo-mcp/pull/11), не разобран |
| URL задачи и именованные колонки в списке задач | `0e73b40` | — |
| `patch_issue_body` | `62334d6` | — |
| `merge_pull_request` | `e09cefc` | — |
| HTTP-сессии закрываются после 15 минут без запросов (утечка памяти в режиме `http`), go-sdk `v0.4.0` → `v1.3.1` | `b59d482` | — |
| Режим `http`: stateless Streamable HTTP с JSON-ответами, SSE (`/sse` и `GET`-поток) удалён | `631f957` | — |
| Справка `--help`: строки про наши тулы | `fcc4ce0` | — |
| Версия по схеме форка | `fcc4ce0` | не пойдёт (наша схема) |

**Апстрим стоит.** Последний коммит в `master` — 2025-10-28, релиз `v0.0.7`
того же дня; с тех пор ни одного мержа. Наши #16, #17 и #18 висят там с
августа 2026, остальное мы туда больше не предлагаем: правки несёт форк, и
таблица выше — единственное, что о них знает. Если апстрим оживёт и что-то
примет — убрать строку отсюда при следующем подтягивании.

## Подтянуть апстрим

Именно мерж, не rebase: ветки опубликованы, force-push запрещён.

```bash
git remote add up https://github.com/raohwork/forgejo-mcp.git
git fetch up
git checkout -b chore/merge-upstream-<версия> origin/master
git merge up/master
go build ./... && go vet ./... && go test ./...
```

После мержа проверить, что наши тулы живы — чистой сборки мало:

```bash
go run . --help | sed -n '/Supported operations/,/^$/p'
strings $(go build -o /dev/stdout . 2>/dev/null || echo forgejo-mcp) | grep -c 'dispatch_workflow\|patch_issue_body'
```

И поднять `-flant.<n>` в `types/version.go`.

## Установка

`go install github.com/xandr0s/forgejo-mcp@latest` не работает и работать не
может: `go.mod` объявляет апстримовый путь `github.com/raohwork/forgejo-mcp`,
а Go требует, чтобы объявленный путь совпадал с запрошенным. Переименовать
module path — значит переписать импорты во всех файлах и завести вечный
конфликтный шов с апстримом. Поэтому ставим сборкой из клона (Go 1.24+):

```bash
git clone https://github.com/xandr0s/forgejo-mcp.git
cd forgejo-mcp
go build -o forgejo-mcp .
mv forgejo-mcp ~/.local/bin/forgejo-mcp
```

Без локального Go — та же сборка в контейнере, бинарь под свою ОС:

```bash
docker run --rm -v "$PWD":/src -w /src -e GOOS=darwin -e GOARCH=arm64 \
  golang:1.24.5 go build -o forgejo-mcp .
```

**macOS: заменять бинарь через `mv`, а не `cp` поверх.** Запись в существующий
файл ломает его подпись, и следующий запуск macOS убивает с `Killed: 9`.
Атомарное переименование оставляет уже запущенные серверы на старом иноде.

Дальше — как в [README](README.md#client-configuration): режим `stdio` с
`--server` и `--token`, либо общий сервер в режиме `http` (многопользовательский,
токен в заголовке `Authorization`). MCP-серверы клиент поднимает на старте, так
что после замены бинаря нужен перезапуск клиента.
