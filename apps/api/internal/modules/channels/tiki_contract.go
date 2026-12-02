package channels

// Shared reason codes describe connector support, not seller-entered capability grants.
const (
	TikiInventoryReadBlocked  = "WAREHOUSE_MAPPING_NOT_IMPLEMENTED"
	TikiInventoryWriteBlocked = "WAREHOUSE_SCOPE_AND_QUANTITY_SEMANTICS_UNVERIFIED"
	TikiProductWriteBlocked   = "TIKI_SAFE_CREATE_UNVERIFIED"
	TikiPriceWriteBlocked     = "TIKI_PRICE_WRITE_UNVERIFIED"
	TikiActiveWriteBlocked    = "TIKI_ACTIVE_WRITE_UNVERIFIED"
)

func TikiPriceCapability(enabled bool, connection string) map[string]any {
	cap := featureState(true, true, enabled, connection, "NOT_VERIFIED")
	cap["can_execute"] = enabled && connection == StatusConnected
	if enabled && connection == StatusConnected {
		cap["reason_code"], cap["reason_message"] = "GUARDED_PRICE_WRITE", "Queues price-only updates for verified seller/SKU mappings; live permission is checked by the operation, not inferred from catalog access."
	}
	return cap
}

func TikiOperationCapability(enabled bool, connection, reason string) map[string]any {
	cap := featureState(true, true, enabled, connection, "NOT_VERIFIED")
	cap["can_execute"] = enabled && connection == StatusConnected
	if enabled && connection == StatusConnected {
		cap["reason_code"] = reason
		cap["reason_message"] = "Supported with per-operation validation; no seller write permission is inferred from catalog access."
	}
	return cap
}
