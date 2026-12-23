package lazada

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

func TestSizeChartValidation(t *testing.T) {
	c := NewClient(config.LazadaConfig{AppKey: "test", AppSecret: "test"})
	calls := 0
	c.http.Transport = gateTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || !strings.HasSuffix(r.URL.Path, "/size/chart/template/get") {
			t.Fatal("unexpected request")
		}
		body := `{"code":"0","data":{"total":2,"sizeChartResponses":[{"sizeChartId":9999999999999999,"sizeChartName":"One"}]}}`
		if r.URL.Query().Get("page_no") == "2" {
			body = `{"code":"0","data":{"total":2,"sizeChartResponses":[{"sizeChartId":"234","sizeChartName":"Two"}]}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for value, want := range map[string]string{"": "", "120": "SIZE_CHART_INVALID", "9999999999999999": "", "234": "", "https://vn.slatic.net/chart.jpg": "", "https://vn.slatic.net/": "SIZE_CHART_INVALID", "https://vn.slatic.net.invalid/a": "SIZE_CHART_INVALID"} {
		if got := c.sizeChartIssue(context.Background(), "test", value); got != want {
			t.Errorf("%q got %q", value, got)
		}
	}
	if calls != 6 {
		t.Errorf("got %d calls", calls)
	}
	c.http.Transport = gateTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":"0","data":{"total":2}}`))}, nil
	})
	if got := c.sizeChartIssue(context.Background(), "test", "120"); got != "SIZE_CHART_UNAVAILABLE" {
		t.Fatal(got)
	}
}

func TestProductValidationDetailsSanitized(t *testing.T) {
	for _, tt := range []struct{ path, field, want string }{
		{"/product/create", "size_chart", "SIZE_CHART_REJECTED"},
		{"/product/update", "package_weight", "PACKAGE_MEASURE_INVALID"},
		{"/product/create", "unknown", "500"},
		{"/orders/get", "package_weight", "500"},
	} {
		body := `{"code":"500","detail":[{"message":"invalid ` + tt.field + ` sensitive request data"}]}`
		err := (&Client{}).readAPIResponse(&http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil, tt.path)
		if publishAPIErrorCode(err) != tt.want || strings.Contains(err.Error(), "sensitive") || !productWriteRejected(err) {
			t.Errorf("unexpected result %v", err)
		}
	}
}
