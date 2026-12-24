# Home Scheduler · Продакшен

Последняя проверка продакшена прошла 25 декабря 2026 года в 00:06 МСК. Все сервисы размещены на одном VPS «Хорек».
Контейнеры app и worker используют один образ `home-scheduler:b987b875b2ab`. Схема БД 14. Приложение хранит историю покупок 90 суток. При запуске и затем каждый час app удаляет просроченные записи из PostgreSQL. Сервер получает уведомления PostgreSQL об изменениях календаря, покупок и состава семьи и передаёт сигналы открытым клиентам по SSE. Бот обрабатывает сообщения из очереди PostgreSQL. Он локально разбирает события на весь день, время с минутами и без них, а также простые напоминания в момент события. Для даты без года бот выбирает ближайшую подходящую дату после дня получения сообщения в часовом поясе семьи и сверяет с ней ответ модели. Если ответ модели не проходит проверку формата или полей, бот может один раз запросить исправление в пределах квоты ИИ.

## Приложение и бот

[Открыть PNG](home-scheduler-app.png)

```mermaid
flowchart TB
    PWA["Браузер и PWA<br/>React · офлайн и синхронизация семьи по SSE"]
    MINI["Telegram Mini App<br/>Редактор черновиков"]
    CHAT["Личный чат и семейная группа"]
    TG["Telegram Bot API<br/>api.telegram.org"]
    YA["Yandex Cloud<br/>SpeechKit · Alice AI LLM Flash"]
    subgraph VPS01["VPS 01 · Хорек"]
        NGINX["nginx на хосте<br/>TLS · 443"]
        subgraph COMPOSE01["Docker Compose · home-scheduler_default"]
            APP["app · Go HTTP<br/>PWA · API · Mini App · SSE"]
            WORKER["worker · Go<br/>Правила · обработчики ИИ<br/>Напоминания · сводки"]
            DB[("db · PostgreSQL 16<br/>home_scheduler<br/>telegram_inbox · shopping_items")]
            BACKUP["backup · локальный pg_dump"]
            APP <-->|"SQL и LISTEN/NOTIFY · db:5432"| DB
            WORKER <-->|"Очередь и черновики · db:5432"| DB
            BACKUP -->|"чтение · db:5432"| DB
        end
        DATA[("Том home-scheduler_pgdata")]
        DUMPS[("Том home-scheduler_backups")]
        NGINX <-->|"HTTP и SSE · localhost:8080"| APP
        DB --- DATA
        BACKUP -->|"каждые 24 ч"| DUMPS
    end
    PWA <-->|"HTTPS · API и SSE"| NGINX
    MINI -->|"HTTPS"| NGINX
    CHAT <--> TG
    WORKER -->|"HTTPS · long polling и отправка"| TG
    WORKER -->|"HTTPS · голос и неоднозначный текст"| YA
    classDef external fill:#edf5ff,stroke:#5483bf,color:#183559
    classDef compute fill:#e7f7f2,stroke:#328673,color:#153e34
    classDef storage fill:#f5f0ff,stroke:#9175c3,color:#483367
    class PWA,MINI,CHAT,TG,YA external
    class APP,WORKER,NGINX,BACKUP compute
    class DB,DATA,DUMPS storage
```

Двусторонние стрелки показывают обмен данными. Worker сам опрашивает Telegram. Входящий вебхук ему не нужен. App и worker обмениваются состоянием через PostgreSQL, включая черновики, настройки, очередь личных сообщений и очередь публикаций. Порт БД не опубликован на хосте.

После изменения карточки или покупки в Telegram, Mini App или PWA триггер PostgreSQL уведомляет app об изменении в семье. Клиент получает сигнал через nginx и запрашивает обновлённые данные. Если поток прервался, видимая вкладка опрашивает сервер каждые 30 секунд. Однозначный текст бот разбирает локально. Голос проходит SpeechKit и языковую модель, а при конфликте текстовых правил бот обращается к модели напрямую.

На хосте nginx также слушает HTTP на порту 80. Для приложения используется HTTPS. Сеть `home_scheduler_edge` подключена только к app. В рабочем маршруте nginx обращается к app через loopback.

## Синхронизация календаря и покупок

На VPS работает релиз `b987b875b2ab` со схемой БД 14.

[Открыть PNG](home-scheduler-sync.png)

```mermaid
sequenceDiagram
    participant A as Участник 1
    participant S as API приложения
    participant D as PostgreSQL
    participant B as Участник 2
    B->>S: Подписка на события семьи
    S-->>B: Поток SSE открыт
    A->>S: Правка карточки или покупки
    S->>D: Проверка версии и запись
    D-->>S: NOTIFY после фиксации
    S-->>A: Изменение сохранено
    S->>S: Проверка сессии и доступа
    S-->>B: Сигнал об изменении
    B->>S: Запрос обновлённых данных
    S-->>B: Актуальная версия
    Note over S,B: Браузер учитывает локальные правки
    alt Вкладка скрыта
        B-->>S: Закрытие потока
        B->>S: При возврате — сверка и подписка
    else Поток недоступен
        B->>S: Опрос каждые 30 секунд
    end
```

Одна видимая вкладка держит один поток для выбранной семьи. Между приложением и браузером работает тот же nginx. Все подписки делят один сеанс LISTEN на процесс API. Изменения из Telegram проходят через те же триггеры PostgreSQL. В сигнале передаётся только раздел данных.

При исправном потоке браузер сверяет данные раз в пять минут. После 45 секунд без сигналов он восстанавливает подключение. В скрытой вкладке периодический опрос приостановлен. Старые версии PWA могут продолжать пользоваться потоком покупок.

## Копии, наблюдение и доставка релиза

[Открыть PNG](home-scheduler-ops.png)

```mermaid
flowchart TB
    PC["Рабочий компьютер<br/>Сборка образа linux/amd64"]
    DISK["Яндекс Диск<br/>Зашифрованные дампы · 30 дней"]
    ALERT["Telegram · уведомления владельцу"]
    subgraph VPS01["VPS 01 · Хорек"]
        PROD["Docker Compose<br/>app + worker"]
        DB[("PostgreSQL 16")]
        LOCAL["Контейнер backup<br/>pg_dump + проверка pg_restore"]
        VOL[("Том home-scheduler_backups<br/>Очистка по порогу 14 дней")]
        NIGHT["systemd · scheduler-backup<br/>Ежедневно в 00:00 МСК"]
        CHECK["systemd · scheduler-verify<br/>Воскресенье в 01:00 МСК"]
        TEST[("Временная PostgreSQL<br/>Проверка восстановления")]
        MON["scheduler-monitor<br/>Каждую минуту"]
        SSHALERT["scheduler-ssh-alert"]
        BES["Beszel · agent + hub<br/>localhost:8090"]
        PROD -->|"SQL"| DB
        DB -->|"данные"| LOCAL
        LOCAL -->|"раз в сутки"| VOL
        DB -->|"ночной дамп"| NIGHT
        NIGHT --> VOL
        CHECK --> TEST
        MON -.->|"проверки HTTPS и контейнеров"| PROD
        MON -.->|"публикации"| DB
        BES -.->|"метрики"| PROD
    end
    PC -->|"образ по SSH · Docker Compose"| PROD
    PC -.->|"SSH-туннель"| BES
    NIGHT -->|"rclone crypt · сверка SHA-256"| DISK
    DISK -->|"последняя копия"| CHECK
    MON --> ALERT
    SSHALERT --> ALERT
```

Вторая схема показывает путь данных и проверки. Локальный backup и ночное задание systemd работают независимо. Проверка восстановления использует изолированную временную БД. Рабочий PostgreSQL, локальные копии и мониторинг находятся на одной машине.

## Как поддерживать схему

При добавлении машины создайте отдельный блок `VPS02` с именем и ролью. Перенесите в него соответствующие узлы и подпишите межсерверные соединения. В Git указывайте только имена узлов и сервисов. Адреса серверов храните в локальной версии схемы.

Состояние на дату проверки сверено по запущенным контейнерам, конфигурации nginx, сетям Docker, таймерам и результатам systemd. Назначение сервисов уточнено по `cmd/server`, `cmd/worker`, `docker-compose.yml`, `deploy/`, `docs/MONITORING.md` и `RECOVERY.md`.
