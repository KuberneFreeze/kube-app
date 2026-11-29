#!/bin/sh
# storage/ is an empty volume in Kubernetes (the root filesystem is read-only).
# Laravel refuses to start if its storage tree is missing: recreate it.
set -eu
mkdir -p storage/framework/cache/data storage/framework/sessions storage/framework/views storage/logs
exec docker-php-entrypoint "$@"
