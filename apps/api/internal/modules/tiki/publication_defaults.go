package tiki

import (
	"maps"
	"strings"
)

// This deployment uses Octoflow's fixed seller settings; remote ownership is still verified before sending.
func WithOctoflowDefaults(spec *PublicationSpec) *PublicationSpec {
	if spec == nil {
		return nil
	}
	next := *spec
	next.Attributes = maps.Clone(spec.Attributes)
	if next.Attributes == nil {
		next.Attributes = map[string]string{}
	}
	next.Attributes["Organization_name"] = "octoflow"
	next.Attributes["Organization_address"] = "Octoflow"
	next.Attributes["origin"] = "Việt Nam"
	if next.OperationModel == "" {
		next.OperationModel = "dropship"
	}
	next.WarehouseIDs = []string{"425372"}
	next.InitialState = "inactive"
	return &next
}

func noExpiryAttribute(name, input string) bool {
	return input == "boolean" && strings.Contains(strings.ToLower(name), "hạn sử dụng")
}

// Tiki's category schema marks this optional, but asynchronous product review rejects
// a missing warranty selection. Require an explicit seller choice when it is in the schema.
func warrantySelectionAttribute(code, input string) bool {
	return code == "is_warranty_applied" && input == "boolean"
}
