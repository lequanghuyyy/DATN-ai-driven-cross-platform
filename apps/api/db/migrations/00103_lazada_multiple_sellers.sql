-- +goose Up
DROP INDEX channels_shop_code_unique_non_ebay;
CREATE UNIQUE INDEX channels_shop_code_unique_non_ebay_lazada ON channels(shop_id, code)
    WHERE code NOT IN ('ebay', 'lazada');

-- +goose Down
DROP INDEX channels_shop_code_unique_non_ebay_lazada;
CREATE UNIQUE INDEX channels_shop_code_unique_non_ebay ON channels(shop_id, code) WHERE code <> 'ebay';
