<?php
/**
 * Allow only the local OctoFlow WooCommerce webhook endpoint through WordPress's
 * SSRF-safe HTTP URL validation. This is for the Compose development store only.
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
			isset( $parts['query'] ) ||
			isset( $parts['fragment'] )
		) {
			return false;
		}

		return 1 === preg_match(
			'#^/api/v1/webhooks/woocommerce/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$#i',
			$parts['path'] ?? ''
		);
	},
	10,
	3
);
