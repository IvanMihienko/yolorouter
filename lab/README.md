# YoloRouter: локальная лаборатория

Рабочая ветка — `develop`. Для новой задачи создавай `feature/...` или `fix/...` от неё и направляй PR в `develop` **своего форка**. `main` остаётся зеркалом оригинала. Для PR в оригинал переноси только нужные изменения в отдельную ветку от `upstream/main`.

## Быстрый старт

Нужны Go 1.25.7+, Node 22.15+ с `zstdDecompressSync` (рекомендуется свежий 22.x), npm, Bash, Docker Compose v2 с `--wait`. На macOS тесты используют установленный Google Chrome, на Linux установи Chromium: `(cd lab && npx playwright install --with-deps chromium)` после установки пакетов.

Из корня репозитория:

```bash
bash lab/lab.sh install      # первый запуск или смена lock-файлов
bash lab/lab.sh dev          # оставить в терминале; Ctrl+C останавливает dev
```

В другом терминале:

```bash
bash lab/lab.sh open dev     # отдельный временный браузер, автоматический вход
bash lab/lab.sh test dev
bash lab/lab.sh stage        # пересборка и запуск тестового Docker
bash lab/lab.sh open stage
bash lab/lab.sh test stage
bash lab/lab.sh status
bash lab/lab.sh down         # остановка staging с сохранением SQLite
```

`open` работает до закрытия окна. Не входи в разные окружения в одном профиле: cookies на одном хосте общие для всех портов. Не запускай голый Vite без `VITE_BACKEND_TARGET`: стандартный proxy указывает на 8080. Vite обновляет UI на лету, после изменений Go перезапусти `dev`. Для проверки изменений в контейнере повтори `stage`. Не запускай несколько копий лаборатории с одними портами или Compose-проектом.

| Среда | Интерфейс | API | Mock | Хранилище |
|---|---|---|---|---|
| Dev | 127.0.0.1:5173 | 127.0.0.1:8081 | 127.0.0.1:8091 | `.scratch/lab/dev/data/yolorouter.db` |
| Stage | 127.0.0.1:8082 | тот же порт | 127.0.0.1:8092 | Docker volume `yolorouter-lab_sqlite` |

Конфигурации и случайные учётные данные лежат в `.scratch/lab/{dev,stage}` с правами только для пользователя. Не удаляй конфигурацию при сохранении БД, не копируй рабочие ключи и не коммить `.scratch`. Для доступа к mock разрешены частные адреса только в тестовых конфигах. Порты публикуются на loopback; это не запрет исходящего сетевого доступа. Не подключай платные провайдеры. Входящие тестовые запросы не пересылаются реальным LLM. Банк числовых проб строится локально из закреплённого npm-пакета с проверкой SHA-256. При обновлении пакета останови оба стенда и перемести только `.scratch/lab/data.bin` перед повторной подготовкой.

## Проверки

В браузере: Mock Provider → Model Mapping → Import Models → выбери `lab-chat` → Probe. Должны появиться две полосы, шесть выборок и итог 6/6. Ответы синтетические: подпись не является измерением реальной модели. `lab-quota` и `lab-broken` имитируют ошибку 429 и незавершённый поток на этапе fingerprint. `lab-401`, `lab-402`, `lab-429`, `lab-500`, `lab-503` возвращают соответствующий HTTP-код; `lab-slow` задерживает ответ до отмены или 125 секунд. Мок поддерживает базовые JSON/SSE-ответы Chat Completions, Messages, Responses и Gemini, а также фикстуры tools и vision для Chat. Это не полная реализация API провайдеров.

Playwright проверяет браузерный путь с реальным API и отдельными контекстами, а также контракты mock напрямую. При сбоях смотри локальный `lab/test-results/`. Успешный HTTP 200 сам по себе не считается подтверждением завершения SSE.

## CI

Workflow `CI` на push в `develop`, `feature/**`, `fix/**`, `maintenance/**`, `release/**`, `main` и на PR (если в соответствующей ветке есть обновлённый workflow). Проверки Go, Windows, Postgres, lint, frontend, сборка и тестовая Docker-лаборатория. Сборка создаёт образы linux/amd64 и linux/arm64; браузерный прогон на GitHub — на amd64. После успешного задания build скачай `lab-images-<SHA>` из Actions (5 дней), распакуй и загрузи `docker load -i lab-images.tar.gz`. Для проверенного запуска конкретного артефакта из соответствующего checkout после `install`:

```bash
docker tag "yolorouter-lab:$(go env GOARCH)" yolorouter-lab:stage
bash lab/lab.sh stage --prebuilt
bash lab/lab.sh test stage
```

Это тестовые образы с mock, не продакшен-релиз. CI не публикует их в registry и не подключается к локальной машине. Workflow релизов по тегам отдельный.
