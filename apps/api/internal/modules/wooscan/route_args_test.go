package wooscan

import (
	"encoding/json"
	"testing"
)

func TestWordPressRouteArguments(t *testing.T) {
	for _, input := range []string{"[]", " [ ] ", "{}", "null"} {
		var args routeArgs
		if e := json.Unmarshal([]byte(input), &args); e != nil || len(args) != 0 {
			t.Fatalf("empty WordPress argument map %s: %v", input, e)
		}
	}
	var args routeArgs
	if e := json.Unmarshal([]byte(`{"after":{},"before":{},"dates_are_gmt":{}}`), &args); e != nil || len(args) != 3 {
		t.Fatal("lost native order filter evidence", e)
	}
	for _, input := range []string{`[{"after":{}}]`, `"after"`, "true", "3"} {
		if e := json.Unmarshal([]byte(input), &args); e == nil {
			t.Fatalf("accepted unsupported WordPress argument shape %s", input)
		}
	}
}
