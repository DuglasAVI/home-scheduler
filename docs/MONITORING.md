# Мониторинг календаря

На VPS работают Beszel и независимый таймер systemd. Панель открывается по SSH. В команде замените HOST на адрес сервера.

```powershell
ssh -i "$HOME\.ssh\sheduler" -L 127.0.0.1:8090:127.0.0.1:8090 root@HOST
```

Пока сеанс открыт, перейдите на http://localhost:8090. Логин панели — `admin@scheduler.local`. Начальный пароль доступен только root через `cat /opt/scheduler-monitor/admin-password`. После смены пароля файл автоматически не обновляется. Не отправляйте его в чат.

## Личная привязка

1. Напишите действующему боту `/id` в личном диалоге.
2. Выполните `scheduler-owner` на VPS от root и введите полученное число. Команда проверяет тип диалога через getChat. Другого получателя поверх существующего зарегистрировать нельзя.
3. Проверьте `/service` в личке. Участники семей, включая владельцев, прав на мониторинг не получают. Команда в группе игнорируется.
4. Для отзыва переместите `/opt/scheduler-monitor/public/owner` за пределы каталога public и дождитесь завершения текущей проверки. Для новой привязки повторите первые два шага.

## Диагностика

```sh
systemctl status scheduler-monitor.timer
journalctl -u scheduler-monitor.service -n 20
cat /opt/scheduler-monitor/public/status
cd /opt/scheduler-monitor
docker compose ps
```

Проверки выполняются раз в минуту. CPU и RAM от 90% вызывают уведомление после пяти замеров, диск от 85% и недоступность сервисов после двух. Срок TLS менее 36 часов и возраст копии от 25 часов проверяются без задержки. Учитываются ошибки отправки напоминаний, три и более ошибки приложения или бота за пять минут и неотправленные сводки за час. Для каждого контейнера проверяются последние 500 строк за пять минут. После успешной отправки уведомление повторно не отправляется до восстановления.

Проверка HTTPS идёт через локальный nginx с проверкой сертификата. При потере питания, внешней связи VPS или недоступности Telegram нужен независимый внешний канал. Команда использует последний снимок, устаревшие данные старше трёх минут не показывает.

## Обновление

Сохраните в override сервиса worker настройки из `deploy/worker-monitor.yml`. При сборке обновите и тег образа worker. Сборка без этих изменений не знает про /service. После обновления проверьте `/healthz` и `/service`.

Для установки таймера нужны Python 3, curl, openssl и Docker. Установите `deploy/monitor.py` в `/opt/scheduler-monitor/`, `deploy/scheduler-owner` в `/usr/local/sbin/` с режимом 700. Создайте `/opt/scheduler-monitor` с режимом 700 и подкаталог `public` с режимом 755. В `/etc/default/scheduler-monitor` задайте MONITOR_IP равным публичному IPv4. Установите файлы service и timer в /etc/systemd/system, затем выполните `systemctl daemon-reload` и `systemctl enable --now scheduler-monitor.timer`. Скрипт рассчитан на Compose-проекты home-scheduler и scheduler-monitor с настройками по умолчанию.

Шаблон `deploy/beszel.yml` используется в каталоге /opt/scheduler-monitor как compose.yml. Вначале запустите hub и создайте администратора через SSH-туннель. Запишите публичную часть ключа хаба в beszel_socket/key.pub с помощью `ssh-keygen -y -f beszel_data/id_ed25519 > beszel_socket/key.pub`. Добавьте систему с хостом /beszel_socket/beszel.sock, затем запустите agent. Не публикуйте порт 8090 наружу.

## Права агента

Перед запуском агента создайте отдельную группу scheduler-stats с GID 54123. Выдайте UID 54123 права записи на каталог beszel_socket и каталог данных агента. Установите deploy/docker-metrics.py в /usr/local/lib/scheduler/ с правами 644 и юниты scheduler-metrics.service и scheduler-metrics.socket в /etc/systemd/system. Выполните `systemctl daemon-reload` и `systemctl enable --now scheduler-metrics.socket`.

Агент работает без root и capabilities. Через Unix-сокет ему доступны проверка связи, версия Docker, отфильтрованный список контейнеров и разовые измерения. Прокси получает доступ к настоящему сокету Docker через группу docker. Это привилегированный компонент, защищайте его код и файлы systemd от записи. После обновления проверьте свежесть данных контейнеров в Beszel.

## Успешные SSH-входы

Установите deploy/ssh-alert.py в /usr/local/lib/scheduler/ с правами 644. После настройки личного получателя установите scheduler-ssh-alert.service и scheduler-ssh-alert.timer в /etc/systemd/system. Выполните `systemctl daemon-reload`, затем `systemctl start scheduler-ssh-alert.service` и `systemctl enable --now scheduler-ssh-alert.timer`.

Задача читает новые события Accepted из журнала ssh.service, включая входы для SCP и туннелей. Каждые 15 секунд она проверяет журнал и отправляет время по Москве, логин, IP и способ авторизации в личный чат. При сбое отправки курсор не меняется. Старые события до первого запуска не пересылаются. Если журнал успеет очиститься во время длительного сбоя, непрочитанные события будут потеряны. Изменять sshd или PAM не требуется.
