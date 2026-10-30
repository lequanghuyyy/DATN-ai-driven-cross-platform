$ErrorActionPreference = 'Stop'

node scripts/setup.mjs
if ($LASTEXITCODE -ne 0) { throw 'Could not prepare .env.' }

docker compose run --rm --entrypoint sh wordpress-cli /scripts/woocommerce-bootstrap.sh
if ($LASTEXITCODE -ne 0) { throw 'WordPress/WooCommerce bootstrap failed.' }

Write-Host 'Sign in at http://localhost:8090/wp-admin with the local administrator in .env.'
