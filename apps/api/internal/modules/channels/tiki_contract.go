package channels

// Shared reason codes describe connector support, not seller-entered capability grants.
const (
	TikiInventoryReadBlocked  = "WAREHOUSE_MAPPING_NOT_IMPLEMENTED"
	TikiInventoryWriteBlocked = "WAREHOUSE_SCOPE_AND_QUANTITY_SEMANTICS_UNVERIFIED"
	TikiProductWriteBlocked   = "TIKI_SAFE_CREATE_UNVERIFIED"
	TikiPriceWriteBlocked     = "TIKI_PRICE_WRITE_UNVERIFIED"
	TikiActiveWriteBlocked    = "TIKI_ACTIVE_WRITE_UNVERIFIED"
)
