package lazada

import (
	"encoding/json"
	"testing"
)

func TestFulfillmentRequiresEveryRemoteItemAndPackage(t *testing.T) {
	items := []orderItem{{ID: "11", PackageID: "FP1"}, {ID: "12", PackageID: "FP1"}}
	var packed fulfillmentResult
	if err := json.Unmarshal([]byte(`{"code":"0","result":{"success":true,"data":{"pack_order_list":[{"order_id":99,"order_item_list":[{"order_item_id":11,"item_err_code":"0","package_id":"FP1"},{"order_item_id":12,"item_err_code":"0","package_id":"FP1"}]}]}}}`), &packed); err != nil {
		t.Fatal(err)
	}
	if code := validatePackResult(packed, "99", items); code != "" {
		t.Fatalf("valid pack: %s", code)
	}
	packed.Result.Data.PackOrders[0].Items[1].Code = "700026"
	if code := validatePackResult(packed, "99", items); code != "PACK_ITEM_FAILED" {
		t.Fatalf("partial pack: %s", code)
	}
	packed.Result.Data.PackOrders[0].Items[1].Code = "0"
	packed.Result.Data.PackOrders[0].Items[1].ID = "11"
	if code := validatePackResult(packed, "99", items); code != "PACK_RESULT_INCOMPLETE" {
		t.Fatalf("duplicate item: %s", code)
	}

	var ready fulfillmentResult
	if err := json.Unmarshal([]byte(`{"code":"0","result":{"success":true,"data":{"packages":[{"package_id":"FP1","item_err_code":"0"}]}}}`), &ready); err != nil {
		t.Fatal(err)
	}
	if code := validateRTSResult(ready, items); code != "" {
		t.Fatalf("valid ready: %s", code)
	}
	ready.Result.Data.Packages[0].Code = "600002"
	if code := validateRTSResult(ready, items); code != "RTS_PACKAGE_FAILED" {
		t.Fatalf("rejected package: %s", code)
	}
}
