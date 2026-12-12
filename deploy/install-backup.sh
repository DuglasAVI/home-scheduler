#!/bin/bash
set -euo pipefail
umask 077
cd /opt/home-scheduler/deploy
command -v rclone >/dev/null
install -d -m 700 /etc/scheduler-backup /var/lib/scheduler-backup
install -m 700 scheduler-yandex scheduler-yandex-folder scheduler-switch-folder /usr/local/sbin/
install -m 644 scheduler-backup@.service scheduler-{backup,verify}.timer /etc/systemd/system/
systemctl daemon-reload
if [[ ${1:-} == --new-key ]]; then
    cd /etc/scheduler-backup
    if [[ -e crypt.conf || -e rclone.conf ]]; then
        echo "Existing configuration. Refusing to replace keys." >&2
        exit 1
    fi
    {
        echo '[encrypted]'
        echo 'type = crypt'
        echo 'remote = yd:Backups/HomeScheduler'
        echo 'filename_encryption = off'
        echo 'directory_name_encryption = false'
        for field in password password2; do
            value=$(openssl rand -hex 32 | rclone obscure -)
            test "${#value}" -gt 55
            printf '%s = %s\n' "$field" "$value"
        done
    } > crypt.new
    mv crypt.new crypt.conf
fi
echo "Installed. Provide crypt.conf and authorize Yandex before enabling timers."
