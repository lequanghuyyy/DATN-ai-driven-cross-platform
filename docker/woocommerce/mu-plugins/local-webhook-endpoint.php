<?php
/**
 * Allow only the local OctoFlow WooCommerce webhook and signed product-media endpoints
 * through WordPress's SSRF-safe HTTP URL validation. This is for the Compose development
 * store only.
 */

add_filter(
	'http_request_host_is_external',
	static function ( $external, $host, $url ) {
		if ( $external || 'api' !== strtolower( (string) $host ) ) {
			return $external;
		}

		$parts = wp_parse_url( $url );
		if (
			! is_array( $parts ) ||
			'http' !== ( $parts['scheme'] ?? '' ) ||
			8080 !== ( $parts['port'] ?? 0 ) ||
			isset( $parts['user'] ) ||
			isset( $parts['pass'] ) ||
			isset( $parts['fragment'] )
		) {
			return false;
		}

		$path = $parts['path'] ?? '';
		if ( 1 === preg_match( '#^/api/v1/webhooks/woocommerce/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$#i', $path ) ) {
			return ! isset( $parts['query'] );
		}

		$is_product_media_path = 1 === preg_match(
			'#^/api/v1/integrations/woocommerce/product-media/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}[.](?:jpg|png)$#i',
			$path
		);
		$is_signed_media_query = 1 === preg_match(
			'/^expires=[1-9][0-9]*&signature=[0-9a-f]{64}$/',
			$parts['query'] ?? ''
		);

		return $is_product_media_path && $is_signed_media_query;
	},
	10,
	3
);
