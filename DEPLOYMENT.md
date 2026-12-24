# Home Scheduler на отдельной VPS

Схема проверена 20 декабря 2026 года. Адрес VPS и схемы с реальными IP хранятся в локальной карточке проекта. В примерах замените `VPS_IP` адресом сервера. Для обычного выпуска начинайте с [подготовки образа](#подготовка-образа). При потере VPS используйте [инструкцию восстановления](RECOVERY.md).

## Как устроен продакшен

```text
Браузер, PWA, Telegram Mini App
  → HTTPS 443 → nginx на хосте → HTTP 127.0.0.1:8080 → app
                                                      ↓
                               worker ↔ PostgreSQL 16 (db:5432) ← backup
                                 ↕
                       Telegram Bot API и Яндекс
```

| Компонент | Как работает |
|---|---|
| nginx | На порту 80 обслуживает проверку ACME и перенаправляет остальные запросы сайта на HTTPS. На 443 завершает TLS и ограничивает частоту запросов. |
| `app` | Запускает миграции при старте, отдаёт PWA, API и Mini App. Локальная публикация порта задана в серверном override. |
| `worker` | Одна реплика из того же образа, профиль `telegram` на VPS. Сам опрашивает Telegram, отправляет напоминания и сводки. Входящий порт ему не нужен. |
| `db` | Доступна в сети `home-scheduler_default`. Данные в томе `home-scheduler_pgdata`. Порт 5432 на хост не опубликован. |
| `backup` | Делает дамп при старте и далее раз в сутки, проверяет архив через pg_restore. Том `home-scheduler_backups`, порог очистки 14 дней. |
| systemd | Продление TLS, мониторинг, уведомления о входах SSH, ночная зашифрованная копия на Яндекс Диске и еженедельное тестовое восстановление. |

Compose-проект называется `home-scheduler`. Базовый [docker-compose.yml](docker-compose.yml) требует внешнюю сеть `home_scheduler_edge`. К ней подключён только `app`. Запросы от nginx идут через loopback. Старые примеры `deploy/Caddyfile.scheduler.example` и `deploy/edge-networks.example.yml` относятся к варианту совместного размещения. На этой VPS их не подключают.

## Подготовка сервера

Этот раздел нужен при первом развёртывании. На действующей VPS сохраните её `.env`, секреты, конфигурацию nginx и `docker-compose.override.yml`. Команды для сервера выполняются от root в Bash. Для доступа по SSH предварительно проверьте ключ сервера.

1. Установите Docker Engine с Compose, nginx, OpenSSL, curl и systemd. Для ночных копий и мониторинга нужны также зависимости из [RECOVERY.md](RECOVERY.md) и [docs/MONITORING.md](docs/MONITORING.md).
2. Перенесите из выбранного коммита `docker-compose.yml` и каталог `deploy/` в `/opt/home-scheduler`. Сохраните права исполнения скриптов и переносы строк LF. При обычном выпуске сравните эти файлы с версией на сервере и отдельно примените необходимые изменения. В образ не входят настройки хоста.
3. Подготовьте каталог секретов и существующую либо новую сеть. Генерируйте пароль только для новой базы.

```bash
cd /opt/home-scheduler
umask 077
install -d -m 700 secrets
if ! test -e secrets/postgres_password; then
  openssl rand -hex 32 > secrets/postgres_password
  chmod 444 secrets/postgres_password
fi
docker network inspect home_scheduler_edge >/dev/null 2>&1 || docker network create home_scheduler_edge
```

Каталог `secrets` доступен только root. Права файла пароля позволяют процессам разных UID читать его внутри контейнеров. В [инструкции Telegram](docs/TELEGRAM.md#docker--vps) описана установка токена с владельцем `10001:10001` и правами `0400`. Держите ключи, дампы и рабочие настройки вне Git.

Создайте `.env` с правами `0600`. Укажите `APP_PUBLIC_URL=https://VPS_IP` без завершающего слеша. Для диктовки добавьте `YANDEX_FOLDER_ID`. Секреты передаются файлами. Локальный `docker-compose.local.yml` оставьте для разработки.

Пример **для новой установки** с мониторингом и диктовкой. В `docker-compose.override.yml` замените оба `RELEASE_TAG` первыми 12 символами хеша одного коммита. Подготовьте [мониторинг](docs/MONITORING.md) и [ключ Яндекса](#личные-заметки-через-telegram) до запуска worker. Если эти функции отключены, опустите соответствующие переменные и монтирования.

```yaml
services:
  app:
    image: home-scheduler:RELEASE_TAG
    ports:
      - "127.0.0.1:8080:8080"
  worker:
    image: home-scheduler:RELEASE_TAG
    profiles: ["telegram"]
    environment:
      SCHEDULER_MONITOR_DIR: /run/scheduler-monitor
      YANDEX_FOLDER_ID: ${YANDEX_FOLDER_ID:?Set YANDEX_FOLDER_ID}
      YANDEX_AI_KEY_FILE: /run/scheduler-ai/key
    volumes:
      - /opt/scheduler-monitor/public:/run/scheduler-monitor:ro
      - /etc/scheduler-ai:/run/scheduler-ai:ro
```

Compose читает базовый файл и override из одного каталога. На VPS используйте `docker compose --profile '*'` для всех сервисов. Флаг `-f docker-compose.yml` без override исключит локальную привязку порта, теги и настройки worker.

## nginx и HTTPS

Выделите для сайта `/etc/nginx/sites-enabled/home-scheduler`. Подставьте адрес вместо `VPS_IP`, включая пути к сертификату. Сначала включите HTTP-блок, убедитесь в доступности webroot и выпустите доверенный сертификат на IP через Certbot. Добавляйте HTTPS-блок после появления файлов сертификата и ключа.

```nginx
server {
    listen 80;
    server_name VPS_IP;
    location ^~ /.well-known/acme-challenge/ { root /var/www/html; }
    location / { return 301 https://VPS_IP$request_uri; }
}

server {
    listen 443 ssl;
    server_name VPS_IP;
    ssl_certificate /etc/letsencrypt/live/VPS_IP/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/VPS_IP/privkey.pem;
    add_header X-Content-Type-Options nosniff always;
    add_header Referrer-Policy same-origin always;

    location / {
        proxy_set_header Host VPS_IP;
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header X-Forwarded-For $remote_addr;
        include /etc/nginx/snippets/scheduler-limits.conf;
        proxy_pass http://127.0.0.1:8080;
    }
}
```

Установите [зоны](deploy/nginx-zones.conf) как `/etc/nginx/conf.d/scheduler-zones.conf` в контексте `http`, [лимиты](deploy/nginx-limits.conf) как `/etc/nginx/snippets/scheduler-limits.conf`. Для одного IP действуют 10 запросов в минуту суммарно на вход и смену пароля, 3 на регистрацию и 5 на приглашения и вступление в семью. Общая квота API составляет 10 запросов в секунду с `burst=30`. При превышении nginx возвращает HTTP 429.

На VPS `scheduler-renew.timer` запускает Certbot в Docker, затем служба проверяет nginx и перезагружает его конфигурацию. При переносе сохраните или воссоздайте эти два юнита и настройки продления Certbot. В репозитории их нет. Проверьте сертификат и срабатывание таймера для нового адреса. Оставьте 8080, 5432 и порт мониторинга 8090 закрытыми для внешних подключений.

```bash
nginx -t && systemctl reload nginx
systemctl list-timers --all scheduler-renew.timer
systemctl status scheduler-renew.service
```

## Подготовка образа

Релиз собирают на рабочем компьютере из проверенного коммита. На VPS Git не требуется. Исходники на сервере могут отставать от работающего образа. До выпуска проверьте результаты тестов и независимого ревью, миграции и наличие предыдущего образа для отката.

Пример для Bash на рабочем компьютере. Задайте `HOST` для SSH, например `root@VPS_IP`. Выполняйте команды из корня репозитория после проверки `HEAD`. Каталог для загрузки создаётся один раз на релиз. При повторном выпуске сохраните предыдущие архивы и выберите новый каталог.

```bash
set -euo pipefail
: "${HOST:?Set HOST}"
rev=$(git rev-parse HEAD)
tag=${rev:0:12}
image=home-scheduler:$tag
dir=/opt/home-scheduler-backups/$tag
out=$(mktemp -d)
mkdir "$out/src"
git archive "$rev" | tar -xf - -C "$out/src"
docker build --platform linux/amd64 --provenance=false \
  --label "org.opencontainers.image.revision=$rev" -t "$image" "$out/src"
docker run --rm --network none "$image" sha256sum /usr/local/bin/server /usr/local/bin/worker
docker image save -o "$out/image.tar" "$image"
sha256sum "$out/image.tar"
echo "$rev"
ssh "$HOST" "install -d -m 700 /opt/home-scheduler-backups && mkdir -m 700 '$dir'"
scp "$out/image.tar" "$HOST:$dir/image.tar"
```

На VPS в отдельной сессии Bash задайте `REV` полным хешем, `SHA256` контрольной суммой архива с рабочей машины. Сравните также обе суммы исполняемых файлов. Остановитесь при любом несовпадении. Продолжайте в той же сессии с функцией `dc` и переменными ниже.

```bash
set -euo pipefail
cd /opt/home-scheduler
umask 077
[[ "$REV" =~ ^[0-9a-f]{40}$ && "$SHA256" =~ ^[0-9a-f]{64}$ ]] || exit 1
tag=${REV:0:12}
image=home-scheduler:$tag
dir=/opt/home-scheduler-backups/$tag
dc() { docker compose --profile '*' "$@"; }
echo "$SHA256  $dir/image.tar" | sha256sum -c -
docker image load -i "$dir/image.tar"
test "$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image")" = "$REV"
docker run --pull never --rm --network none "$image" sha256sum /usr/local/bin/server /usr/local/bin/worker
dc config --quiet
dc ps
df -h /opt
```

**Первая установка на пустой базе.** Укажите проверенный тег в обоих сервисах, выполните `dc pull db backup` и запустите только PostgreSQL командой `dc up -d --wait db`. Перейдите к [запуску релиза](#запуск-релиза). Первый дамп нужно снять после создания таблиц. Если у вас уже есть данные для восстановления, используйте [инструкцию восстановления](RECOVERY.md#восстановление-после-потери-vps) до запуска приложения.

## Обновление действующего сервера

Сохраните рабочий override и подготовьте рядом его копию. В копии замените только теги `image` у `app` и `worker` на значение `$image`. Сохраните прочие настройки, включая профиль Telegram, URL, тома мониторинга и диктовки. Проверьте конфигурацию до остановки.

```bash
test ! -e "$dir/override.before.yml"
test ! -e "$dir/pre-release.dump"
cp -p docker-compose.override.yml "$dir/override.before.yml"
cp -p docker-compose.override.yml "$dir/override.after.yml"
echo "$image"
vi "$dir/override.after.yml"
dc -f docker-compose.yml -f "$dir/override.after.yml" config --quiet
test "$(dc -f docker-compose.yml -f "$dir/override.after.yml" config --images | grep -Fxc "$image")" = 2
dc exec -T db psql -X -U scheduler -d home_scheduler -c 'SELECT version,dirty FROM schema_migrations'
```

Если `dirty=true`, сначала выясните причину незавершённой миграции. Сохраните текущую версию БД для сравнения. Остановите только два процесса, которые пишут в БД. Получите отдельный дамп при остановленных записях. Ежедневные копии продолжают работать независимо.

```bash
dc stop worker app
dc exec -T db pg_dump -U scheduler -d home_scheduler -Fc > "$dir/pre-release.dump"
test -s "$dir/pre-release.dump"
dc exec -T db pg_restore --exit-on-error --file=/dev/null < "$dir/pre-release.dump"
sha256sum "$dir/pre-release.dump" > "$dir/dump.sha256"
sha256sum -c "$dir/dump.sha256"
cp -p "$dir/override.after.yml" docker-compose.override.yml
dc config --quiet
```

Если проверка прервалась до запуска нового `app`, верните сохранённый override и выполните `docker compose --profile '*' start app worker` для прежних контейнеров. При повторном входе в SSH перейдите в `/opt/home-scheduler` и заново задайте путь к каталогу релиза.

## Запуск релиза

`app` автоматически применяет миграции. До запуска worker дождитесь готовности приложения, сверьте версию с миграциями выбранного коммита и убедитесь, что `dirty=false`. Для релиза `e0af38d65f04` ожидается версия 11. Для версии с очередью личных сообщений и совместными покупками последовательно применяются [миграция 12](migrations/000012_telegram_inbox.up.sql) и [миграция 13](migrations/000013_shopping_events.up.sql). Для общей синхронизации календаря и покупок нужна [миграция 14](migrations/000014_family_events.up.sql). Перед запуском нового worker проверьте версию 14 и `dirty=false`.

```bash
dc up -d --wait --no-deps --no-build --pull never app
dc exec -T db psql -X -U scheduler -d home_scheduler -c 'SELECT version,dirty FROM schema_migrations'
curl -fsS http://127.0.0.1:8080/healthz
```

**Только при первой установке** после успешной миграции выполните `dc up -d --no-deps --no-build --pull never backup`. Проверьте в `dc logs --tail=20 backup` сообщение `Verified archive`. При плановом обновлении работающий backup оставьте запущенным.

Перед запуском worker убедитесь, что другой экземпляр бота с тем же токеном остановлен.

```bash
dc up -d --no-deps --no-build --pull never worker
dc ps
dc logs --tail=80 app worker
```

## Проверка релиза

- Проверьте с внешнего устройства `https://VPS_IP/healthz` и главную страницу с доверенным сертификатом. Откройте PWA, проверьте загрузку актуального JS и `/sw.js`.
- В `dc ps` проверьте одинаковые теги app и worker, состояние базы и локальной копии. В `/healthz` поля `database`, `worker` и `telegram` должны быть истинными. До 90 секунд видны прежние сигналы, поэтому сравните времена в БД со стартом нового worker.
- Проверьте [мониторинг](docs/MONITORING.md), отсутствие ошибок и перезапусков. На тестовой семье или изолированной копии проверьте изменённые сценарии, включая синхронизацию после потери связи. Не запускайте тестовый worker с рабочим токеном.

```bash
docker inspect -f '{{.Name}} {{.State.StartedAt}} {{.RestartCount}}' "$(dc ps -q worker)"
dc exec -T db psql -X -U scheduler -d home_scheduler \
  -c "SELECT key,updated_at FROM worker_state WHERE key IN ('heartbeat','telegram_poll')"
systemctl list-timers --all 'scheduler-*.timer'
```

Для схемы 14 откройте календарь одной тестовой семьи на двух устройствах через HTTPS. Для выбранной семьи ожидается один запрос `/api/families/{familyID}/events?user={userID}` с типом `text/event-stream`. При подключении придёт `change` со значением `all`, затем служебное событие `pulse` каждые 20 секунд. Измените карточку и покупку. Второй клиент должен увидеть изменения до следующего резервного опроса. Скройте вкладку, измените данные и вернитесь. Проверьте повторное подключение и актуальность данных. Старые PWA используют `/homes/events` внутри маршрута семьи.

Приложение отключает буферизацию заголовком `X-Accel-Buffering: no`. Проверьте, что nginx его учитывает. При недоступном потоке работает опрос раз в 30 секунд, при исправном — контрольная сверка раз в пять минут. На процесс app нужен один дополнительный сеанс PostgreSQL для LISTEN по каналам `shopping_changed` и `family_changed`. Лимит потоков составляет 8 на пользователя и 512 на процесс.

Для worker проверьте раздельную обработку списка и диктовки. В логах `Telegram route` и `Telegram inbox` видны правило, использование ИИ, номер попытки и время обработки. Проверяйте размер и возраст очереди без чтения содержимого сообщений.

```bash
dc exec -T db psql -X -U scheduler -d home_scheduler \
  -c "SELECT use_ai,count(*),max(now()-received_at) AS oldest FROM telegram_inbox GROUP BY use_ai"
```

## Откат

Если предыдущий код совместим со схемой и данными, проверьте наличие прежних образов, остановите app и worker, верните `override.before.yml` как `docker-compose.override.yml` и повторите [запуск](#запуск-релиза) с предыдущими тегами. Проверьте работоспособность обоих сервисов. Не удаляйте тома через `down -v`.

**Переход со схемы 14 на 13.** Остановите app и worker, сохраните и проверьте свежий дамп. Перед запуском образа, которому неизвестна версия 14, выполните один шаг вниз через golang-migrate с набором миграций нового релиза. [Обратная миграция](migrations/000014_family_events.down.sql) удаляет только четыре новых триггера и их функцию. Сверьте версию 13 и `dirty=false`. Старый канал покупок сохраняется.

**Переход со схемы 13 на 11.** Сначала дайте worker обработать очередь. Остановите оба процесса, повторно убедитесь, что `telegram_inbox` пуста, и сохраните дамп. На изолированной копии проверьте обратные миграции [13](migrations/000013_shopping_events.down.sql) и [12](migrations/000012_telegram_inbox.down.sql) в таком порядке через средство миграций с учётом версии схемы. Обратная миграция 12 отклоняет непустую очередь. При проблемах сохраните задания и восстановите работу совместимого worker до повторной попытки отката. Не меняйте номер схемы вручную.

**Переход со схемы 11 на 10.** Проверено на изолированной PostgreSQL 16. Образ `4572aaebb97f` завершает запуск с ошибкой `no migration found for version 11`. В нём нет этой миграции, а старые запросы не учитывают `bought_at`. Одной смены тегов недостаточно. [Down-миграция](migrations/000011_purchased_items.down.sql) блокирует откат при наличии истории покупок.

Предпочтительно исправить проблему на новой схеме. Если возврат к предыдущей версии необходим, остановите записи, сохраните отдельную копию текущей базы и согласуйте перенос изменений после предрелизного снимка. Восстановите совместимую копию в отдельной БД и проверьте её с прежней версией приложения до переключения. При возврате к снимку без переноса более поздние изменения будут потеряны.

Проверка архива чтением не гарантирует успешный запуск приложения. Для проверки локального дампа используйте отдельный пустой PostgreSQL 16 без доступа к рабочей базе. Передайте архив в `pg_restore --exit-on-error --single-transaction --no-owner --no-acl` с указанием тестовой БД. Сверьте данные, версию схемы и совместимость образа до переключения. Для ночных зашифрованных копий используйте [RECOVERY.md](RECOVERY.md).

## Первый аккаунт

После запуска приложения и применения миграций выполните в каталоге проекта на сервере следующую команду.

```sh
docker compose exec -T db psql -X -v ON_ERROR_STOP=1 -U scheduler -d home_scheduler < deploy/first-invite.sql
```

Скрипт выдаёт одноразовый код на 24 часа только при отсутствии пользователей. Повторный запуск заменяет предыдущий стартовый код. Для локального PostgreSQL выполните этот SQL в базе приложения. Уже зарегистрированные пользователи создают коды в интерфейсе.

## Личные заметки через Telegram

Для app и worker используйте одну версию. Настройки из [deploy/dictation.yml](deploy/dictation.yml) уже учтены в примере override. Задайте YANDEX_FOLDER_ID в окружении Compose. Сервисному аккаунту в этом каталоге нужны роли ai.speechkit-stt.user и ai.languageModels.user. Ключу нужны области yc.ai.speechkitStt.execute и yc.ai.languageModels.execute. Не записывайте секрет в репозиторий или .env.

Для образа из этого репозитория выполните от root следующие команды. Если изменили образ, замените 10001 на GID пользователя worker.

```sh
install -d -o root -g 10001 -m 0750 /etc/scheduler-ai
install -m 0700 deploy/scheduler-ai-token /usr/local/sbin/scheduler-ai-token
scheduler-ai-token
```

Команда читает ключ без эха. Worker читает его для каждого запроса. Для ротации запустите команду ещё раз. Для отключения используйте `scheduler-ai-token --disable`. Действующие привязки сохраняются. Обычные семейные публикации работают без ключа.

В настройках выбранной семьи подключите диктовку. Отправьте одноразовую команду /link боту в личный чат. Один аккаунт связывается с одним личным Telegram и одной семьёй. Для смены отключите привязку в настройках или отправьте /unlink. Команда /note показывает справку. Отправьте текст или голосовое Ogg Opus до 30 секунд и 1 МБ. Яндекс распознаёт аудио и разбирает расшифровку и неоднозначный текст. См. [порядок выбора обработчика и хранение данных](docs/TELEGRAM.md#как-бот-выбирает-способ-разбора). Сохранение аудио на сервере приложения не предусмотрено. Проверьте черновик перед подтверждением. Код и черновик действуют 15 минут. Изменение отменяет старый черновик и требует продиктовать новую версию целиком. Напоминания доставляются по существующим настройкам семейного чата.

Локальные текстовые команды имеют [отдельный лимит](docs/TELEGRAM.md) в 20 сообщений в минуту на пользователя. Лимиты ИИ на Telegram ID составляют 5 запросов за минуту и 30 за 24 часа. На весь сервис отведено 300 ₽ расчётных расходов в календарный месяц по Москве. Перед запросом резервируется 1 ₽. Для одного исправления невалидного ответа модели проверяются те же лимиты и создаётся отдельный резерв. Аудио при исправлении повторно не обрабатывается. При получении статистики от модели резерв заменяется оценкой по длительности и токенам. При неопределённом результате резерв сохраняется. Хранятся идентификаторы Telegram и сообщения, время, длительность и оценка расходов до 62 дней. Суммы в /service приблизительные, сверяйте их с биллингом. Порог уведомления владельца составляет 80%. При изменении тарифов обновите коэффициенты в internal/ai/yandex.go и internal/telegram/interpret.go.
