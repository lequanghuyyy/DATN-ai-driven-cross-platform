package tiki

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTrackingReasonIsBoundedPlainText(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`"Nhà bán chưa đủ quyền danh mục."`, "Nhà bán chưa đủ quyền danh mục."},
		{`["Thiếu giấy tờ","Kiểm tra hồ sơ"]`, "Thiếu giấy tờ\nKiểm tra hồ sơ"},
		{`"  Hồ sơ\u0000 chưa duyệt  "`, "Hồ sơ  chưa duyệt"},
		{`null`, ""},
		{`{"unexpected":"shape"}`, ""},
		{`"<img src=x onerror=alert(1)>"`, "<img src=x onerror=alert(1)>"},
	} {
		if got := trackingReasonText(json.RawMessage(tc.raw)); got != tc.want {
			t.Fatalf("reason %s: got %q want %q", tc.raw, got, tc.want)
		}
	}
	raw, _ := json.Marshal(strings.Repeat("ệ", 2100))
	got := trackingReasonText(raw)
	if !utf8.ValidString(got) || utf8.RuneCountInString(got) != 2000 || !strings.HasSuffix(got, "…") {
		t.Fatal("unbounded or invalid UTF-8 tracking reason")
	}
}

func TestRejectedTrackingDoesNotLoseStateWhenReasonShapeChanges(t *testing.T) {
	c := fixtureClient(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodGet {
			t.Fatal("tracking mutated Tiki")
		}
		return response(200, `{"track_id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","state":"rejected","reason":{"unrecognized":true}}`), nil
	})
	got, err := c.trackProduct(context.Background(), "fixture", strings.Repeat("a", 32))
	if err != nil || got.State != "rejected" || trackingReasonText(got.Reason) != "" {
		t.Fatalf("valid rejection became unknown: %+v %v", got, err)
	}
}
