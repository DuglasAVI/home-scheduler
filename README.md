# Домашний холодильник

Семейный календарь в виде стикеров на холодильнике. Это рабочий каркас сервиса: регистрация, семейные группы, день/неделя/месяц, история изменений и публикации расписания в Telegram.

## Что уже работает

- Регистрация и вход по имени и паролю, без почты и подтверждений.
- Создание семьи и вход остальных участников по одноразовому коду приглашения.
- Личные календари участников внутри семьи. Все участники могут добавлять и редактировать записи друг друга. Галочки сохраняются для конкретного пользователя и семьи в этом браузере.
- Многодневные записи. Укажите начало и последнюю дату включительно. В неделе и месяце запись занимает одну полосу на каждую затронутую неделю. Пустая конечная дата означает один день.
- Дела, события и напоминания на любую дату, необязательное время, заметки и статус.
- Все карточки одного календаря имеют общий цвет. Для семейного по умолчанию выбран светло-жёлтый. Его можно изменить в настройках семьи. Владелец личного календаря выбирает цвет при создании и может изменить его карандашом рядом с названием.
- Представления «День», «Неделя» и «Месяц», адаптивная мобильная раскладка и PWA.
- Отображение последнего редактора и история версий каждой записи.
- Оптимистичная конкурентность: при редактировании устаревшей версии API возвращает `409 Conflict`, а не затирает чужие изменения.
- Мягкое удаление записей; ревизии сохраняются отдельно.
- Настройки названия семьи, часового пояса и фона.
- Привязка семейного Telegram-чата, ежедневные и понедельничные публикации, повторные попытки и защита от повторного планирования.
- PostgreSQL backups, Docker-образ и конфигурация для совместного размещения с `life-energy` на одной VPS.

## Технологии

| Слой | Решение |
|---|---|
| Backend | Go 1.23.4, `net/http`, `database/sql`, `lib/pq` |
| Данные | PostgreSQL 16, миграции `golang-migrate` |
| Аутентификация | Argon2id, серверные сессии в PostgreSQL, SHA-256 от случайного session token |
| Frontend | React 19, TypeScript, Vite, TanStack Query, React Hook Form, Zod |
| PWA | `vite-plugin-pwa`, локальные Variable Fonts с кириллицей |
| Telegram | Отдельный worker, Bot API long polling, очередь публикаций в PostgreSQL |
| Запуск | Один Docker-образ с процессами `server` и `worker`, Docker Compose |
| Тесты | Go unit, Vitest, PostgreSQL integration, Playwright Chromium E2E |

Проект — модульный монолит. Общего кода и общей базы с `life-energy` нет: переиспользуются только проверенные инфраструктурные подходы и существующий Caddy.

## Структура

```text
cmd/server/             HTTP-приложение
cmd/worker/             Telegram-планировщик и long polling
internal/auth/          Пароли, пользователи, сессии
internal/calendar/      Доменные правила календаря
internal/store/         PostgreSQL и транзакции
internal/telegram/      Bot API, форматирование и worker
migrations/             SQL-миграции
web/                    React/PWA
e2e/                    Браузерный пользовательский сценарий
deploy/                 Фрагменты для общего Caddy
docs/TELEGRAM.md        Настройка бота и публикаций
DEPLOYMENT.md           Деплой на VPS рядом с life-energy
```

## Windows без Docker

В PowerShell из каталога проекта запустите `.\local.cmd start`. Откройте http://127.0.0.1:8080.
База доступна только локально на порту 55439. Сервер и база работают в фоне до остановки или перезагрузки.
Данные и логи находятся в `%LOCALAPPDATA%\HomeScheduler`. Чтобы не потерять сеанс, всегда открывайте один и тот же адрес.

| Команда | Действие |
|---|---|
| `.\local.cmd status` | Проверить процессы приложения и PostgreSQL |
| `.\local.cmd build` | Установить зависимости из lock-файла, пересобрать Go и PWA, запустить сервер. Бот останется выключенным |
| `.\local.cmd bot` | Запустить Telegram с токеном из `secrets\telegram_bot_token` |
| `.\local.cmd stop-bot` | Остановить только Telegram |
| `.\local.cmd stop` | Остановить все три процесса с сохранением данных |

На новой машине нужны Go 1.23.4+, Node.js 22 с npm и PostgreSQL 16 с initdb и pg_ctl в PATH.
Вместо PATH можно распаковать их в `%LOCALAPPDATA%\HomeScheduler\tools` с путями
`go\bin\go.exe`, `node\npm.cmd` и `postgres\bin\pg_ctl.exe`.
Первый запуск собирает приложение и инициализирует отдельный кластер PostgreSQL.
После изменения исходников используйте `.\local.cmd build`.
У экземпляров из разных каталогов под одной учётной записью Windows общие данные и порты.

## Быстрый локальный запуск в Docker

Нужны Docker с Compose plugin и `openssl`.

```bash
cp .env.example .env
openssl rand -hex 32 > secrets/postgres_password
docker network create home_scheduler_edge
docker compose --env-file .env \
  -f docker-compose.yml -f docker-compose.local.yml \
  up -d --build app db backup
```

Откройте `http://localhost:8080`. Override-файл включает локальные порты и небезопасные cookie только для HTTP. **Не копируйте `docker-compose.local.yml` на VPS.**

Команда выше не запускает Telegram worker, поэтому токен для первого запуска интерфейса не нужен. Для запуска всего стека сначала настройте `secrets/telegram_bot_token` по [инструкции Telegram](docs/TELEGRAM.md), затем:

```bash
docker compose --env-file .env \
  -f docker-compose.yml -f docker-compose.local.yml up -d --build
```

## Разработка и тесты

Требуются Go 1.23.4 и Node.js 20+. PostgreSQL для разработки можно запустить через Docker; integration/E2E без `TEST_DATABASE_URL` сами скачивают и запускают изолированный embedded PostgreSQL 16.

```bash
make frontend-test       # Vitest
make frontend-build      # TypeScript, Vite, PWA; создаёт web/dist для go:embed
go test ./...            # Go unit
make test-integration    # PostgreSQL integration
make test-e2e            # Chromium E2E
make test                # Всё последовательно
```

Для использования уже запущенного PostgreSQL задайте:

```bash
export TEST_DATABASE_URL='postgres://scheduler:password@localhost:5432/home_scheduler_test?sslmode=disable'
```

Не используйте для тестов рабочую БД: тесты применяют миграции и создают данные. Embedded PostgreSQL и Chromium скачиваются при первом запуске, поэтому нужен доступ в интернет. Чтобы сохранить скриншоты E2E:

```bash
E2E_SCREENSHOT_DIR=/tmp/home-scheduler-screens make test-e2e
```

Перед коммитом запускайте `make test`. Перед деплоем дополнительно проверяйте конфигурацию Compose и сборку Docker.

## Основные правила данных и безопасности

- Пароль хранится только в виде Argon2id PHC-хеша; параметры хеширования находятся в самой строке.
- В cookie находится случайный токен сессии, в БД — только его SHA-256. Cookie: `HttpOnly`, `SameSite=Lax`; `Secure` включается для HTTPS.
- Приглашение семьи действует 7 дней, Telegram connect code — 15 минут. В БД хранятся хеши кодов, а не их исходные значения.
- Все операции с записями проверяют членство пользователя в семье.
- В production секреты передаются файлами через Compose secrets. `.env`, реальные файлы из `secrets/`, сертификаты и backups не коммитятся.
- Наружный HTTP/API и PostgreSQL не публикуются базовым Compose-файлом. Во внешнюю сеть выходит только `app`.

Это каркас, а не завершённый security audit. Перед публичной эксплуатацией стоит добавить rate limiting на вход/регистрацию, централизованные уведомления об ошибках и регулярную проверку восстановления backups.

## Документы

- [Telegram: BotFather, подключение чата, расписание и диагностика](docs/TELEGRAM.md)
- [Деплой, обновление, rollback и восстановление на VPS](DEPLOYMENT.md)
