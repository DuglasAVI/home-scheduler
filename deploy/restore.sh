#!/bin/bash
set -eu
exec python3 "$(dirname "$(realpath "$0")")/scheduler_backup.py" restore "$@"
