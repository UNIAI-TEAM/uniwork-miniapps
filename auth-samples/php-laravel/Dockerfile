FROM php:8.4.29-cli-alpine

RUN apk add --no-cache sqlite-dev unzip git \
    && docker-php-ext-install pdo_sqlite \
    && addgroup -S app && adduser -S app -G app

COPY --from=composer:2.11.4 /usr/bin/composer /usr/bin/composer

WORKDIR /app
COPY composer.json composer.lock ./
RUN composer install --no-dev --no-interaction --prefer-dist --no-scripts

COPY . ./
RUN composer dump-autoload --optimize \
    && mkdir -p storage/framework/sessions storage/framework/views storage/framework/cache bootstrap/cache database \
    && chown -R app:app /app/storage /app/bootstrap/cache /app/database \
    && sed -i 's/\r$//' /app/docker-entrypoint.sh \
    && chmod +x /app/docker-entrypoint.sh

ENV PORT=8080
EXPOSE 8080
USER app

ENTRYPOINT ["/app/docker-entrypoint.sh"]
