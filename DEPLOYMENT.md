# Деплой на VPS рядом с life-energy

Документ описывает ручной первый деплой и последующие обновления. Автоматический CD не настраивается. Календарь и игра остаются отдельными Compose-проектами с разными репозиториями, PostgreSQL, volumes и секретами.

На VPS уже есть `life-energy` и общий Caddy. Его конфигурация только дополняется: существующие site blocks, volumes, сети и сервисы игры не заменяются.

## Схема

```text
Internet
   │
   ▼
Существующий Caddy (80/443)
   ├── существующий сайт life-energy → существующая edge-сеть игры
   └── https://VPS_IP → home_scheduler_edge → scheduler:8080 (app)
                                                    │
                                                    ▼
                                      PostgreSQL 16 / backup / worker
```

- Только Caddy публикует внешние порты. Базовый Compose календаря не содержит `ports`.
- В сеть `home_scheduler_edge` подключены существующий Caddy и **только `app` календаря** под alias `scheduler`.
- `db`, `worker` и `backup` находятся только во внутренней сети календаря.
- Мониторинг и observability-стек игры не дублируются и не меняются.
- Лимиты памяти календаря в Compose суммарно ограничены примерно 1 ГБ; фактическое потребление обычно ниже. Перед деплоем всё равно проверьте свободные RAM и диск.

## 0. Важное ограничение доступа по IP

Адрес `https://VPS_IP` можно использовать без покупки домена и DNS, но нужен TLS-сертификат, содержащий этот IP. Пример Caddy ожидает уже выпущенные `fullchain.pem` и `privkey.pem`; выдача сертификата не входит в проект. Self-signed сертификат технически возможен, но браузеры будут показывать предупреждение, пока пользователь не доверит CA.

**Один `IP:443` не может одновременно обозначать два разных сайта.** Если `life-energy` уже открывается по `https://VPS_IP`, нельзя добавить второй такой же Caddy site block для календаря. Выберите один из вариантов:

1. оставить игру на её домене, а календарь открывать по IP — основная схема этого документа;
2. выделить календарю отдельный порт, например `https://VPS_IP:8443`, и соответствующий сертификат;
3. использовать отдельный домен для календаря.

Не применяйте пример поверх существующего блока игры с тем же адресом. Сначала устраните конфликт маршрутизации.

## 1. Подготовка

Нужны:

- SSH-доступ и права управлять Docker;
- Docker Engine и Docker Compose plugin;
- актуальный backup `life-energy` и проверка её работоспособности;
- IP TLS certificate и private key;
- Telegram token из [отдельной инструкции](docs/TELEGRAM.md);
- свободное место для Docker-образа, PostgreSQL volume и backups.

Каталог календаря в примерах:

```bash
sudo install -d -m 755 /opt/home-scheduler
sudo chown "$USER":"$USER" /opt/home-scheduler
cd /opt/home-scheduler
git clone git@github.com:DuglasAVI/home-scheduler.git .
```

Если репозиторий уже склонирован, используйте `git pull` вместо повторного clone. Не клонируйте календарь внутрь каталога игры.

## 2. Секреты и environment

В `/opt/home-scheduler`:

```bash
mkdir -p secrets deploy/certs deploy/acme
openssl rand -hex 32 > secrets/postgres_password
install -m 600 /dev/null secrets/telegram_bot_token
# Вставьте токен BotFather одной строкой в secrets/telegram_bot_token.
# Контейнеры app и worker работают с UID 10001. При обычном Docker
# Compose файловые секреты монтируются с правами хоста.
sudo chown 10001:10001 secrets/postgres_password secrets/telegram_bot_token
sudo chmod 600 secrets/postgres_password secrets/telegram_bot_token
```

Создайте `/opt/home-scheduler/.env`:

```dotenv
APP_PUBLIC_URL=https://VPS_IP
```

Замените `VPS_IP` на реальный адрес без `https://` только в Caddy environment; в `APP_PUBLIC_URL` схема нужна. Завершающий `/` не добавляйте.

Не копируйте `docker-compose.local.yml` на VPS. Если он случайно попал туда, не передавайте его через `-f`: он открывает локальные порты и отключает защищённые cookie.

Проверьте, что реальные секреты игнорируются Git:

```bash
git status --short --ignored .env secrets deploy/certs
```

## 3. TLS-файлы

Скопируйте сертификат и ключ по защищённому каналу:

```text
/opt/home-scheduler/deploy/certs/fullchain.pem
/opt/home-scheduler/deploy/certs/privkey.pem
```

Права:

```bash
chmod 644 deploy/certs/fullchain.pem
chmod 600 deploy/certs/privkey.pem
```

Caddy получит каталог read-only. Ключ не должен попадать в Git или образ. Обновление сертификата выполняется заменой этих файлов и reload/recreate Caddy.

`deploy/acme` — опциональный webroot для внешнего процесса выдачи/продления, который заранее кладёт challenge-файлы на host. При явном `tls fullchain.pem privkey.pem` Caddy не управляет выпуском этого IP-сертификата автоматически.

## 4. Общая edge-сеть

Создайте сеть один раз:

```bash
docker network create home_scheduler_edge 2>/dev/null || true
docker network inspect home_scheduler_edge
```

Не удаляйте и не пересоздавайте её при обновлениях.

## 5. Изменения только Caddy в life-energy

Перейдите в каталог игры и сделайте резервные копии её Compose и Caddyfile.

### 5.1. Caddyfile

Добавьте содержимое `deploy/Caddyfile.scheduler.example` **к существующему** Caddyfile, не удаляя блоки игры:

```caddy
https://{$SCHEDULER_IP} {
    encode zstd gzip
    tls /etc/caddy/certs/fullchain.pem /etc/caddy/certs/privkey.pem
    reverse_proxy scheduler:8080

    header {
        Strict-Transport-Security "max-age=31536000"
        X-Content-Type-Options "nosniff"
        X-Frame-Options "DENY"
        Referrer-Policy "strict-origin-when-cross-origin"
        -Server
    }
}

http://{$SCHEDULER_IP} {
    @acme path /.well-known/acme-challenge/*
    handle @acme {
        root * /srv/acme
        file_server
    }
    handle {
        redir https://{host}{uri} permanent
    }
}
```

Если webroot не нужен, можно оставить в HTTP-блоке только redirect. При конфликте существующего HTTP/HTTPS IP-блока остановитесь и выберите схему из раздела 0.

### 5.2. Compose игры

Используйте `deploy/edge-networks.example.yml` как фрагмент, а не как самостоятельный файл. У существующего сервиса `caddy` игры должны появиться:

```yaml
services:
  caddy:
    networks:
      - default
      - scheduler_edge
    volumes:
      # Сохраните все уже существующие volumes Caddy и добавьте эти две строки.
      - /opt/home-scheduler/deploy/certs:/etc/caddy/certs:ro
      - /opt/home-scheduler/deploy/acme:/srv/acme:ro
    environment:
      # Сохраните существующие переменные и добавьте SCHEDULER_IP.
      SCHEDULER_IP: ${SCHEDULER_IP}

networks:
  # Сохраните существующие сети игры и добавьте:
  scheduler_edge:
    name: home_scheduler_edge
    external: true
```

Если у игры Compose-файлы разложены иначе, внесите те же изменения в её основной файл. В `.env` **игры** добавьте:

```dotenv
SCHEDULER_IP=VPS_IP
```

Здесь подставляется только числовой IP, без схемы, порта и пути.

## 6. Проверка конфигурации перед запуском

В каталоге календаря:

```bash
cd /opt/home-scheduler
docker compose --env-file .env -f docker-compose.yml config --quiet
```

В каталоге игры — её обычная команда проверки Compose, например:

```bash
docker compose config --quiet
```

Если игра использует несколько `-f`, передайте тот же набор, что и при её обычном запуске. Дополнительно убедитесь, что итоговый config:

- не добавляет `ports` сервисам `app`, `worker`, `db`, `backup` календаря;
- сохраняет порты и volumes игры;
- подключает Caddy игры к `home_scheduler_edge`;
- не содержит реальных паролей в tracked-файлах.

Проверьте доступ к секретам из собранного образа перед первым запуском. Команды проверяют наличие данных без вывода содержимого.

```bash
docker compose -f docker-compose.yml build app worker
docker compose -f docker-compose.yml run --rm --no-deps app sh -ec 'test -n "$(cat /run/secrets/postgres_password)"'
docker compose -f docker-compose.yml run --rm --no-deps worker sh -ec 'test -n "$(cat /run/secrets/telegram_bot_token)"'
```

При переносе Telegram с Windows сначала выполните там `.\local.cmd stop-bot`. Порядок переноса описан в [инструкции бота](docs/TELEGRAM.md).

## 7. Первый запуск

Сначала запустите календарь:

```bash
cd /opt/home-scheduler
docker compose --env-file .env -f docker-compose.yml up -d --build
docker compose ps
docker compose logs --tail=100 app worker db
```

Дождитесь `healthy` у `db` и `app`. Миграции выполняются автоматически под PostgreSQL advisory lock.

Затем пересоздайте **только Caddy игры**, потому что ему добавили сеть и volumes:

```bash
cd /path/to/life-energy
docker compose up -d caddy
```

Не выполняйте из этого документа `down`, `prune`, миграции или обновление образов игры.

Проверка:

```bash
curl --fail --silent --show-error https://VPS_IP/healthz
# Ожидается: {"ok":true}
```

Откройте `https://VPS_IP` в браузере, создайте первого пользователя и семью. Затем отдельно проверьте прежний URL `life-energy`. Для Telegram выполните [привязку чата](docs/TELEGRAM.md).

Firewall менять не нужно для основной схемы: используются уже открытые 80/443 Caddy. Не открывайте `8080` и `5432` из интернета.

## 8. Ручной backup перед обновлением

Миграция 000011 сохраняет историю покупок и разделяет лимиты команд Telegram. Остановите app и worker, сделайте и проверьте дамп, запустите обновлённый app и после успешной миграции запустите worker той же версии. Проверьте отметку покупки, возврат товара и список из Telegram. Обновите открытые вкладки и PWA.

Старый сервер покажет купленные товары снова активными. При наличии истории down-миграция заблокирована. Перед откатом сохраните отдельную копию текущей базы и согласуйте перенос новых данных. Восстановление предрелизного дампа вместе со старыми app и worker приведёт к потере изменений после дампа.

Автоматический `backup` делает `pg_dump -Fc` при старте и затем раз в сутки, хранит файлы 14 дней в отдельном volume. Контейнер читает весь архив через `pg_restore --exit-on-error --file=/dev/null` до публикации файла. При ошибке повторяет попытку через пять минут. Healthcheck проверяет наличие дампа за последние 25 часов. Регулярно проверяйте восстановление на отдельной БД и храните копию вне VPS.

Миграция 000004 добавляет расписания, исключения из серий и журнал отправки. Для старых записей напоминания отключены. Перед обновлением остановите worker и сделайте резервную копию. Для отката восстановите её вместе с предыдущей версией приложения.

В ответе `/healthz` поле `database` отражает доступность PostgreSQL, `worker` и `telegram` показывают активность планировщика и успешный опрос Telegram за последние 90 секунд. При недоступной базе возвращается HTTP 503.

Перед обновлением создайте дополнительный дамп вне репозитория:

```bash
sudo install -d -m 700 /opt/home-scheduler-backups
cd /opt/home-scheduler
docker compose exec -T db sh -c \
  'PGPASSWORD="$(cat /run/secrets/postgres_password)" pg_dump -U scheduler -d home_scheduler -Fc' \
  > "/opt/home-scheduler-backups/manual_$(date +%Y%m%d_%H%M%S).dump"
chmod 600 /opt/home-scheduler-backups/manual_*.dump
```

Проверьте, что файл не пустой. Периодически копируйте дампы на другое устройство и выполняйте тестовое восстановление.

## 9. Обновление календаря

Миграция 000002 переносит существующие записи в общий календарь с одинаковыми начальной и конечной датами. Перед обновлением сделайте дамп и остановите старые app и worker. После миграции старый сервер не сможет создавать записи без end_date. Для отката восстановите резервную копию. Down-миграция удаляет личные календари и конечные даты.

```bash
cd /opt/home-scheduler
# Сначала ручной backup из раздела 8.
git pull --ff-only
docker compose -f docker-compose.yml build app worker
docker compose -f docker-compose.yml stop worker app
docker compose --env-file .env -f docker-compose.yml config --quiet
docker compose --env-file .env -f docker-compose.yml up -d --build
docker compose ps
docker compose logs --tail=100 app worker
curl --fail --silent --show-error https://VPS_IP/healthz
```

Caddy игры пересоздавать при обычном обновлении календаря не нужно. `git pull` не затрагивает игнорируемые `.env`, secrets и TLS-файлы.

## 10. Rollback

Зафиксируйте проблемный commit, логи и текущий backup. Вернитесь на последний рабочий commit календаря:

```bash
cd /opt/home-scheduler
git log --oneline -10
git checkout <LAST_GOOD_COMMIT>
docker compose --env-file .env -f docker-compose.yml up -d --build
```

После проверки вернитесь на `main` только когда исправление будет готово. Down-миграции автоматически не выполняются. Если между версиями появилась несовместимая схема БД, простого отката кода недостаточно: восстановите совместимый дамп, понимая, что данные, созданные после него, будут потеряны.

Изменения Caddy откатываются отдельно из заранее сохранённых копий конфигурации игры. Не откатывайте весь репозиторий `life-energy` из-за проблемы календаря.

## 11. Восстановление PostgreSQL

Остановите записи и backup на время восстановления:

```bash
cd /opt/home-scheduler
docker compose stop app worker backup
cat /opt/home-scheduler-backups/RESTORE_ME.dump | \
  docker compose exec -T db sh -c \
  'PGPASSWORD="$(cat /run/secrets/postgres_password)" pg_restore -U scheduler -d home_scheduler --clean --if-exists --no-owner'
docker compose up -d app worker backup
docker compose logs --tail=100 app
```

`pg_restore --clean` перезаписывает существующие объекты. Сначала сделайте аварийный дамп текущего состояния и по возможности проверьте процедуру на отдельной БД. Не удаляйте `pgdata` volume для «исправления» ошибки восстановления.

## 12. Эксплуатационные команды

```bash
# Статус и ресурсы
docker compose ps
docker stats

# Логи без постоянного слежения
docker compose logs --tail=200 app worker db backup

# Временно без Telegram, но с работающим вебом
docker compose stop worker

# Запуск Telegram после паузы
docker compose start worker

# Остановка календаря без удаления volumes
docker compose stop
```

Не используйте `docker compose down -v`: это удаляет PostgreSQL и backup volumes календаря. Не запускайте `docker system prune --volumes` на общей VPS без отдельной проверки всех volumes игры и календаря.

## 13. Чек-лист готовности

- [ ] `https://VPS_IP/healthz` возвращает успех, сертификат доверен браузером.
- [ ] Прежний адрес `life-energy` работает как раньше.
- [ ] Порты 8080/5432 календаря недоступны из интернета.
- [ ] Регистрация, создание семьи, приглашение и редактирование записи проверены.
- [ ] Одновременное редактирование возвращает конфликт, а не теряет данные.
- [ ] Мобильная версия открывается по HTTPS и не имеет горизонтальной прокрутки.
- [ ] Telegram-чат привязан, daily/weekly настроены в правильном timezone.
- [ ] Запущена только одна реплика worker.
- [ ] Ручной дамп создан и скопирован вне VPS.
- [ ] Проверено восстановление на отдельной тестовой БД.
- [ ] `.env`, secrets, приватный ключ и дампы отсутствуют в Git.

## Первый аккаунт

После запуска приложения и применения миграций выполните в каталоге проекта на сервере

```sh
docker compose exec -T db psql -X -v ON_ERROR_STOP=1 -U scheduler -d home_scheduler < deploy/first-invite.sql
```

Скрипт выдаёт одноразовый код на 24 часа только при отсутствии пользователей. Повторный запуск заменяет предыдущий стартовый код. Для локального PostgreSQL выполните этот SQL в базе приложения. Уже зарегистрированные пользователи создают коды в интерфейсе. При обновлении до миграции 5 обновите и сервер, и Telegram worker.

## Ограничения nginx

Установите `deploy/nginx-zones.conf` как `/etc/nginx/conf.d/scheduler-zones.conf` в контексте http. Установите `deploy/nginx-limits.conf` как `/etc/nginx/snippets/scheduler-limits.conf`. В HTTPS location с proxy_pass добавьте `include /etc/nginx/snippets/scheduler-limits.conf;`. Проверьте конфигурацию командой `nginx -t && systemctl reload nginx`. Закройте прямой доступ к порту приложения извне.

Лимиты рассчитаны на прямые подключения клиентов к nginx. На один IP действуют общие для входа и смены пароля 10 запросов в минуту, для регистрации 3 в минуту, для выдачи приглашений и вступления в семью вместе 5 в минуту. Для всего API действует дополнительный предел 10 запросов в секунду. Короткие серии допускаются в пределах burst. При превышении nginx возвращает HTTP 429.

## Личные заметки через Telegram

Для сервера и worker нужна одна и та же версия с миграцией 6. Включите для worker настройки из `deploy/dictation.yml` в действующем override или добавляйте файл ко всем вызовам Compose. Задайте YANDEX_FOLDER_ID в окружении Compose. Сервисному аккаунту в этом каталоге нужны роли ai.speechkit-stt.user и ai.languageModels.user. Ключу нужны области yc.ai.speechkitStt.execute и yc.ai.languageModels.execute. Не записывайте секрет в репозиторий или .env.

На сервере с исходным Dockerfile выполните от root следующие команды. Если изменили образ, замените 10001 на GID пользователя worker.

```sh
install -d -o root -g 10001 -m 0750 /etc/scheduler-ai
install -m 0700 deploy/scheduler-ai-token /usr/local/sbin/scheduler-ai-token
scheduler-ai-token
```

Команда читает ключ без эха. Worker читает его для каждого запроса. Для ротации запустите команду ещё раз. Для отключения используйте `scheduler-ai-token --disable`. Действующие привязки сохраняются. Обычные семейные публикации работают без ключа.

В настройках выбранной семьи подключите диктовку. Отправьте одноразовую команду /link боту в личный чат. Один аккаунт связывается с одним личным Telegram и одной семьёй. Для смены отключите привязку в настройках или отправьте /unlink. Команда /note показывает справку. Отправьте текст или голосовое Ogg Opus до 30 секунд и 1 МБ. Яндекс получает аудио для распознавания, а для разбора получает текст, местное время и названия активных личных календарей автора. Сохранение аудио на сервере приложения не предусмотрено. Проверьте черновик перед подтверждением. Код и черновик действуют 15 минут. Изменение отменяет старый черновик и требует продиктовать новую версию целиком. Напоминания доставляются по существующим настройкам семейного чата.

Лимиты на Telegram ID составляют 5 запросов за минуту и 30 за 24 часа. На весь сервис отведено 300 ₽ расчётных расходов в календарный месяц по Москве. Перед запросом резервируется 1 ₽. При получении статистики от модели резерв заменяется оценкой по длительности и токенам. При неопределённом результате резерв сохраняется. Хранятся идентификаторы Telegram и сообщения, время, длительность и оценка расходов до 62 дней. Суммы в /service приблизительные, сверяйте их с биллингом. Порог уведомления владельца составляет 80%. При изменении тарифов обновите коэффициенты в internal/ai/yandex.go и internal/telegram/dictation.go.
