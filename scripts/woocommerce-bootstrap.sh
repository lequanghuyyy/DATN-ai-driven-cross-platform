#!/bin/sh
set -eu

site_url="http://localhost:${WORDPRESS_PORT:-8090}"

if ! wp core is-installed >/dev/null 2>&1; then
  wp core install \
    --url="$site_url" \
    --title="OctoFlow Development Store" \
    --admin_user="$WORDPRESS_ADMIN_USER" \
    --admin_password="$WORDPRESS_ADMIN_PASSWORD" \
    --admin_email="$WORDPRESS_ADMIN_EMAIL" \
    --skip-email
else
  echo 'WordPress is already installed; keeping the existing administrator and settings.'
fi

if ! wp plugin is-installed woocommerce >/dev/null 2>&1; then
  wp plugin install woocommerce
fi
if ! wp plugin is-active woocommerce >/dev/null 2>&1; then
  wp plugin activate woocommerce
fi

wp option update permalink_structure '/%postname%/'
wp rewrite flush
wp option update woocommerce_currency VND
wp eval-file /scripts/woocommerce-local-settings.php
echo 'WordPress is ready; WooCommerce is active, currency is VND, pretty permalinks are enabled, and offline test checkout is configured.'
