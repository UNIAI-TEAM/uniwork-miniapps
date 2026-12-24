#!/bin/sh
set -e

# DEMO ONLY: this deletes the database, makes new keys and runs the development server of PHP.
# See "Before you go live" in README.md.

if [ -z "$APP_KEY" ]; then
  export APP_KEY="base64:$(php -r 'echo base64_encode(random_bytes(32));')"
fi

rm -f /app/database/database.sqlite
touch /app/database/database.sqlite

php artisan migrate --force
php artisan passport:keys --force
php artisan app:seed-demo

exec php -S "0.0.0.0:${PORT:-8080}" -t /app/public /app/public/index.php
