package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"kindle-inkos/internal/config"
)

// HubBundle is the single unified JSON payload returned by a user-configured server
// (configured right inside KindleInkOS Settings) to supply server metrics, AI quotas,
// and calendar events in a single Wi-Fi request.
type HubBundle struct {
	Servers    []ServerMetric  `json:"servers,omitempty"`
	Quotas     []QuotaItem     `json:"quotas,omitempty"`
	Events     []CalendarEvent `json:"events,omitempty"`
	CalendarICS string         `json:"calendar_ics,omitempty"`
	UpdatedAt  time.Time       `json:"updated_at,omitempty"`
}

func FetchHubBundle(ctx context.Context, client *http.Client, hub config.HubConfig, loc *time.Location) (*HubBundle, error) {
	base := strings.TrimRight(strings.TrimSpace(hub.BaseURL), "/")
	if base == "" {
		return nil, fmt.Errorf("未配置统一服务器地址")
	}
	path := hub.BundlePath
	if path == "" {
		path = "/api/bundle"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	fullURL := base + path

	headers := map[string]string{}
	if tok := strings.TrimSpace(hub.BearerToken); tok != "" {
		headers["Authorization"] = "Bearer " + tok
	}

	body, err := doGet(ctx, client, fullURL, headers)
	if err != nil {
		return nil, err
	}

	var b HubBundle
	if err := json.Unmarshal(body, &b); err != nil {
		return nil, fmt.Errorf("解析聚合服务器 JSON 失败: %w", err)
	}
	now := time.Now().In(loc)
	for i := range b.Servers {
		if b.Servers[i].Status == "" {
			b.Servers[i].Status = "online"
		}
		if b.Servers[i].UpdatedAt.IsZero() {
			b.Servers[i].UpdatedAt = now
		}
	}
	for i := range b.Quotas {
		if b.Quotas[i].Status == "" {
			b.Quotas[i].Status = "ok"
		}
		if b.Quotas[i].UpdatedAt.IsZero() {
			b.Quotas[i].UpdatedAt = now
		}
	}
	for i := range b.Events {
		b.Events[i].Start = b.Events[i].Start.In(loc)
		if !b.Events[i].End.IsZero() {
			b.Events[i].End = b.Events[i].End.In(loc)
		}
	}
	if b.CalendarICS != "" {
		winStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
		winEnd := winStart.AddDate(0, 0, 15)
		b.Events = append(b.Events, ParseICS(b.CalendarICS, winStart, winEnd, loc)...)
	}
	return &b, nil
}
