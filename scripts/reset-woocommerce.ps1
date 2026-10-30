$ErrorActionPreference = 'Stop'

Write-Host 'This removes only the WordPress and WooCommerce MariaDB data volumes.'
Write-Host 'PostgreSQL volume postgres_data is not removed.'
$confirmation = Read-Host 'Type RESET-WOOCOMMERCE to continue'
if ($confirmation -cne 'RESET-WOOCOMMERCE') {
    Write-Host 'Reset cancelled.'
    exit 1
}

node scripts/setup.mjs
if ($LASTEXITCODE -ne 0) { throw 'Could not prepare .env.' }

docker compose rm --stop --force wordpress woocommerce-db
if ($LASTEXITCODE -ne 0) { throw 'Could not remove WooCommerce containers.' }

docker volume rm datt_woocommerce_db_data datt_woocommerce_wp_data
if ($LASTEXITCODE -ne 0) { throw 'Could not remove the two WooCommerce volumes.' }

docker compose up --detach --wait woocommerce-db wordpress
if ($LASTEXITCODE -ne 0) { throw 'Could not start WooCommerce after resetting its data.' }

docker compose run --rm --entrypoint sh wordpress-cli /scripts/woocommerce-bootstrap.sh
if ($LASTEXITCODE -ne 0) { throw 'Could not bootstrap WordPress and WooCommerce after reset.' }

docker compose run --rm wordpress-cli eval-file /scripts/woocommerce-seed.php
if ($LASTEXITCODE -ne 0) { throw 'Could not restore the WooCommerce demo catalogue.' }

Write-Host 'WooCommerce was reset and demo data was recreated. OctoFlow containers and PostgreSQL data were left untouched.'
