<?php
/**
 * Add the OctoFlow clothing demo catalogue without resetting existing products or stock.
 * Run with: wp eval-file /scripts/woocommerce-seed.php
 */

if ( ! class_exists( 'WooCommerce' ) || ! function_exists( 'wc_get_product_id_by_sku' ) ) {
	WP_CLI::error( 'WooCommerce must be installed and active before seeding the demo catalogue.' );
}

function octoflow_seed_product_by_sku( string $sku ) {
	$product_id = wc_get_product_id_by_sku( $sku );
	return $product_id ? wc_get_product( $product_id ) : false;
}

function octoflow_seed_simple_product( array $data ): bool {
	$existing = octoflow_seed_product_by_sku( $data['sku'] );
	if ( $existing ) {
		if ( ! $existing->is_type( 'simple' ) ) {
			WP_CLI::error( sprintf( 'SKU %s already belongs to a non-simple product (ID %d).', $data['sku'], $existing->get_id() ) );
		}
		WP_CLI::log( sprintf( 'Kept existing SKU %s (product ID %d).', $data['sku'], $existing->get_id() ) );
		return false;
	}

	$product = new WC_Product_Simple();
	$product->set_name( $data['name'] );
	$product->set_description( $data['description'] );
	$product->set_sku( $data['sku'] );
	$product->set_status( 'publish' );
	$product->set_catalog_visibility( 'visible' );
	$product->set_regular_price( $data['price'] );
	$product->set_manage_stock( true );
	$product->set_stock_quantity( $data['stock'] );
	$product->set_backorders( 'no' );
	$product->save();
	WP_CLI::log( sprintf( 'Created simple product %s (product ID %d).', $data['sku'], $product->get_id() ) );
	return true;
}

$simple_products = array(
	array(
		'sku' => 'OCF-TEE-CORE-01',
		'name' => 'OctoFlow áo thun cotton cơ bản',
		'description' => 'Áo thun cotton demo, tồn kho được quản lý ở cấp sản phẩm.',
		'price' => '149000',
		'stock' => 20,
	),
	array(
		'sku' => 'OCF-CAP-CORE-01',
		'name' => 'OctoFlow nón lưỡi trai',
		'description' => 'Nón lưỡi trai demo, tồn kho được quản lý ở cấp sản phẩm.',
		'price' => '99000',
		'stock' => 12,
	),
	array(
		'sku' => 'OCF-TOTE-CORE-01',
		'name' => 'OctoFlow túi tote canvas',
		'description' => 'Túi tote canvas demo, tồn kho được quản lý ở cấp sản phẩm.',
		'price' => '129000',
		'stock' => 15,
	),
);

$created_count = 0;
foreach ( $simple_products as $data ) {
	$created_count += octoflow_seed_simple_product( $data ) ? 1 : 0;
}

$parent_sku = 'OCF-HOODIE-CORE-01';
$parent = octoflow_seed_product_by_sku( $parent_sku );
if ( $parent && ! $parent->is_type( 'variable' ) ) {
	WP_CLI::error( sprintf( 'SKU %s already belongs to a non-variable product (ID %d).', $parent_sku, $parent->get_id() ) );
}

$colors = array( 'Black', 'Navy' );
$sizes  = array( 'S', 'M' );
if ( ! $parent ) {
	$color_attribute = new WC_Product_Attribute();
	$color_attribute->set_name( 'Color' );
	$color_attribute->set_options( $colors );
	$color_attribute->set_position( 0 );
	$color_attribute->set_visible( true );
	$color_attribute->set_variation( true );

	$size_attribute = new WC_Product_Attribute();
	$size_attribute->set_name( 'Size' );
	$size_attribute->set_options( $sizes );
	$size_attribute->set_position( 1 );
	$size_attribute->set_visible( true );
	$size_attribute->set_variation( true );

	$parent = new WC_Product_Variable();
	$parent->set_name( 'OctoFlow áo hoodie Core' );
	$parent->set_description( 'Áo hoodie demo với biến thể theo màu và kích cỡ; tồn kho theo từng biến thể.' );
	$parent->set_sku( $parent_sku );
	$parent->set_status( 'publish' );
	$parent->set_catalog_visibility( 'visible' );
	$parent->set_manage_stock( false );
	$parent->set_backorders( 'no' );
	$parent->set_attributes( array( $color_attribute, $size_attribute ) );
	$parent->save();
	$created_count++;
	WP_CLI::log( sprintf( 'Created variable product %s (product ID %d).', $parent_sku, $parent->get_id() ) );
} else {
	$parent_attributes = array();
	foreach ( $parent->get_attributes() as $attribute ) {
		$parent_attributes[ sanitize_title( $attribute->get_name() ) ] = $attribute;
	}
	foreach ( array( 'color' => $colors, 'size' => $sizes ) as $name => $options ) {
		if ( ! isset( $parent_attributes[ $name ] ) || ! $parent_attributes[ $name ]->get_variation() ) {
			WP_CLI::error( sprintf( 'Existing parent SKU %s must expose the variation attribute %s.', $parent_sku, $name ) );
		}
		$existing_options = array_map( 'strval', $parent_attributes[ $name ]->get_options() );
		if ( array_diff( $options, $existing_options ) ) {
			WP_CLI::error( sprintf( 'Existing parent SKU %s is missing seeded %s options.', $parent_sku, $name ) );
		}
	}
	WP_CLI::log( sprintf( 'Kept existing variable parent SKU %s (product ID %d).', $parent_sku, $parent->get_id() ) );
}

foreach ( $colors as $color ) {
	foreach ( $sizes as $size ) {
		$color_code = 'Black' === $color ? 'BLK' : 'NAV';
		$sku        = sprintf( 'OCF-HOODIE-%s-%s', $color_code, $size );
		$existing   = octoflow_seed_product_by_sku( $sku );
		if ( $existing ) {
			$existing_attributes = $existing->is_type( 'variation' ) ? $existing->get_variation_attributes( false ) : array();
			if ( ! $existing->is_type( 'variation' ) || (int) $existing->get_parent_id() !== (int) $parent->get_id() ) {
				WP_CLI::error( sprintf( 'SKU %s already belongs to a different product or variation parent.', $sku ) );
			}
			if ( ( $existing_attributes['color'] ?? null ) !== $color || ( $existing_attributes['size'] ?? null ) !== $size ) {
				WP_CLI::error( sprintf( 'Existing variation SKU %s has different color/size attributes.', $sku ) );
			}
			WP_CLI::log( sprintf( 'Kept existing variation SKU %s (product ID %d).', $sku, $existing->get_id() ) );
			continue;
		}

		$variation = new WC_Product_Variation();
		$variation->set_parent_id( $parent->get_id() );
		$variation->set_attributes( array( 'color' => $color, 'size' => $size ) );
		$variation->set_sku( $sku );
		$variation->set_status( 'publish' );
		$variation->set_regular_price( '399000' );
		$variation->set_manage_stock( true );
		$variation->set_stock_quantity( 6 );
		$variation->set_backorders( 'no' );
		$variation->save();
		$created_count++;
		WP_CLI::log( sprintf( 'Created variation %s (product ID %d, %s / %s).', $sku, $variation->get_id(), $color, $size ) );
	}
}

WP_CLI::success( sprintf( 'WooCommerce demo catalogue is ready; %d SKU-bearing products were added in this run.', $created_count ) );
