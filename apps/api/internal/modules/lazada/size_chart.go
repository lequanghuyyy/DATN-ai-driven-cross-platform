package lazada

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

type sizeChart struct {
	ID   remoteID `json:"sizeChartId"`
	Name string   `json:"sizeChartName"`
}

func supportsSizeChart(attributes []categoryAttribute) bool {
	for _, a := range attributes {
		if a.Type == "normal" && a.Name == "size_chart" {
			return true
		}
	}
	return false
}

// Keep template IDs as strings even when Lazada returns JSON numbers.
func (c *Client) sizeCharts(ctx context.Context, token string) ([]sizeChart, error) {
	charts := []sizeChart{}
	seen := map[remoteID]bool{}
	for page := 1; page <= 50; page++ {
		var reply struct {
			Data struct {
				Total *int        `json:"total"`
				Items []sizeChart `json:"sizeChartResponses"`
			} `json:"data"`
		}
		if err := c.Get(ctx, "/size/chart/template/get", token, url.Values{"page_no": {strconv.Itoa(page)}, "page_size": {"100"}}, &reply); err != nil {
			return nil, err
		}
		d := reply.Data
		if d.Total == nil || *d.Total < len(charts)+len(d.Items) {
			return nil, ErrRemote
		}
		for _, item := range d.Items {
			if !numericRemoteID(string(item.ID)) || seen[item.ID] {
				return nil, ErrRemote
			}
			seen[item.ID] = true
			charts = append(charts, item)
		}
		if len(charts) == *d.Total {
			return charts, nil
		}
		if len(d.Items) == 0 {
			break
		}
	}
	return nil, ErrRemote
}

func (c *Client) sizeChartIssue(ctx context.Context, token, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	} // Mandatory fields are checked by the category validator.
	if normalized, err := normalizeLazadaImageURL(value); err == nil {
		u, _ := url.Parse(normalized)
		if strings.Trim(u.Path, "/") != "" {
			return ""
		}
	}
	if !numericRemoteID(value) {
		return "SIZE_CHART_INVALID"
	}
	charts, err := c.sizeCharts(ctx, token)
	if err != nil {
		return "SIZE_CHART_UNAVAILABLE"
	}
	for _, chart := range charts {
		if string(chart.ID) == value {
			return ""
		}
	}
	return "SIZE_CHART_INVALID"
}
