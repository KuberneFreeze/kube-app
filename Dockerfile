# syntax=docker/dockerfile:1.12

# Base images pinned by digest. Update them together with their tag.
ARG PHP_IMAGE=php:8.4.28-apache@sha256:95c1a1dfaaffef4bcfee563838c50620457a3c00196c4bf5ddb66934d707fea2
ARG COMPOSER_IMAGE=composer:2.11.3@sha256:5b2137f112f939a92788ceb5e55f54859d9dbf467a44037cf7760bdda949f365

# --- PHP runtime with the MySQL driver ---------------------------------------
FROM ${PHP_IMAGE} AS runtime
# Pull Debian security fixes published after the base image was built. The CI
# passes the current date: otherwise its layer cache would keep old packages.
ARG APT_REFRESH=unset
RUN echo "security fixes as of: ${APT_REFRESH}" \
    && apt-get update \
    && apt-get upgrade -y --no-install-recommends \
    && rm -rf /var/lib/apt/lists/*
RUN docker-php-ext-install -j"$(nproc)" pdo_mysql \
    && cp "$PHP_INI_DIR/php.ini-production" "$PHP_INI_DIR/php.ini"
COPY docker/php-app.ini "$PHP_INI_DIR/conf.d/zz-app.ini"
# Replace the default site: port 8080, document root public/.
RUN a2dissite 000-default \
    && sed -i 's/^Listen 80$//' /etc/apache2/ports.conf
COPY docker/apache-app.conf /etc/apache2/sites-enabled/app.conf

# --- Dependencies (no dev packages) ------------------------------------------
# Built in the composer image (zip, unzip, git). composer.json pins
# config.platform.php to the runtime PHP version.
FROM ${COMPOSER_IMAGE} AS vendor
WORKDIR /app
COPY src/composer.json src/composer.lock ./
RUN composer install --no-dev --no-interaction --no-progress --no-scripts --no-autoloader --prefer-dist
COPY src/ ./
RUN composer dump-autoload --no-dev --optimize --classmap-authoritative \
    && php artisan package:discover --ansi \
    && rm -rf tests phpunit.xml .env.example

# --- Final image -------------------------------------------------------------
FROM runtime
ARG VERSION=0.0.0
ARG REVISION=unknown
# true only for the "faulty" demo image: readiness then always fails.
ARG APP_FAULTY=false
# true only for the "buggy" demo image: healthy pods, but one request in two fails.
ARG APP_BUGGY=false

LABEL org.opencontainers.image.title="kube-app" \
      org.opencontainers.image.source="https://github.com/KuberneFreeze/kube-app" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}" \
      org.opencontainers.image.licenses="MIT"

ENV APP_ENV=production \
    APP_DEBUG=false \
    APP_VERSION=${VERSION} \
    APP_FAULTY=${APP_FAULTY} \
    APP_BUGGY=${APP_BUGGY} \
    LOG_CHANNEL=stderr \
    APACHE_RUN_DIR=/tmp \
    APACHE_LOCK_DIR=/tmp \
    APACHE_PID_FILE=/tmp/apache2.pid

WORKDIR /var/www/html
# Code owned by root and read-only for the app user. Only storage/ is writable
# (an emptyDir in Kubernetes, the root filesystem being read-only).
COPY --from=vendor /app /var/www/html
RUN chown 10001:10001 storage
COPY --chmod=755 docker/entrypoint.sh /usr/local/bin/app-entrypoint

USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["app-entrypoint"]
CMD ["apache2-foreground"]
