<?php
/** Apply idempotent, local-only checkout settings for WOO-01. */

if ( ! class_exists( 'WooCommerce' ) ) {
	WP_CLI::error( 'WooCommerce must be active before applying local checkout settings.' );
}

update_option( 'woocommerce_currency', 'VND' );
update_option( 'woocommerce_default_country', 'VN' );

$bacs_settings = get_option( 'woocommerce_bacs_settings', array() );
$bacs_settings['enabled']         = 'yes';
$bacs_settings['title']           = 'Offline test order (no payment)';
$bacs_settings['description']     = 'Local development order only. Do not transfer money.';
$bacs_settings['instructions']    = 'No payment is required for this local test order.';
$bacs_settings['account_details'] = array();
update_option( 'woocommerce_bacs_settings', $bacs_settings );

$zone_name = 'OctoFlow local test shipping (VN)';
$zone      = false;
foreach ( WC_Shipping_Zones::get_zones() as $zone_id => $zone_data ) {
	if ( $zone_name === $zone_data['zone_name'] ) {
		$zone = new WC_Shipping_Zone( (int) $zone_id );
		break;
	}
}

if ( ! $zone ) {
	$zone = new WC_Shipping_Zone();
	$zone->set_zone_name( $zone_name );
	$zone->set_zone_order( 0 );
	$zone->save();
	$zone->add_location( 'VN', 'country' );
	$zone->save();
}

$flat_rate_instance_id = 0;
foreach ( $zone->get_shipping_methods( false ) as $method ) {
	if ( 'flat_rate' === $method->id ) {
		$flat_rate_instance_id = (int) $method->instance_id;
		break;
	}
}
if ( ! $flat_rate_instance_id ) {
	$flat_rate_instance_id = (int) $zone->add_shipping_method( 'flat_rate' );
}
if ( ! $flat_rate_instance_id ) {
	WP_CLI::error( 'Could not create the local flat-rate shipping method.' );
}

$flat_rate_option = 'woocommerce_flat_rate_' . $flat_rate_instance_id . '_settings';
$flat_rate_settings = get_option( $flat_rate_option, array() );
$flat_rate_settings['enabled']   = 'yes';
$flat_rate_settings['title']     = 'Local test delivery';
$flat_rate_settings['tax_status'] = 'none';
$flat_rate_settings['cost']      = '0';
update_option( $flat_rate_option, $flat_rate_settings );

WP_CLI::success( 'Enabled offline BACS test checkout and zero-cost shipping for Vietnam; no bank details or payment gateway are configured.' );
