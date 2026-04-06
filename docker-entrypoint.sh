#!/bin/sh
set -e
mkdir -p /app/data
chown app:app /app/data
exec su-exec app /app/oledger "$@"
