package main

import (
	"strings"
	"testing"
)

func TestLiveMetricsPayloadReportsOnlyProbedValues(t *testing.T) {
	pr := ProbeResult{
		VIPHolder: "gw1",
		Gateways: map[string]GWProbe{
			"gw1": {HAProxy: "UP", Keepalived: "UP", Metrics: GWMetrics{TotalRequests: 10, HTTP2xx: 8, HTTP5xx: 2,
				Backends: map[string]string{"team1_backend": "UP;dur=3", "team2_backend": "DOWN;dur=0"}}},
			"gw2": {HAProxy: "UP", Keepalived: "UP"},
		},
	}
	payload := liveMetricsPayload(pr)
	summary := payload["summary"].(map[string]any)
	if summary["requests_total"].(int64) != 10 || summary["http_5xx"].(int64) != 2 {
		t.Fatalf("unexpected totals: %+v", summary)
	}
	if summary["error_rate_pct"].(float64) != 20 {
		t.Fatalf("error rate = %v, want 20", summary["error_rate_pct"])
	}
	if summary["active_backends"].(int) != 1 || summary["total_backends"].(int) != 2 {
		t.Fatalf("backend counts: %+v", summary)
	}
	if series := payload["time_series"].([]map[string]any); len(series) != 0 {
		t.Fatalf("live mode must not invent a time series, got %d points", len(series))
	}
	if !strings.Contains(payload["prometheus_text"].(string), `felcloud_vrrp_is_vip_owner{gateway="gw1"} 1`) {
		t.Fatalf("missing VIP owner metric: %s", payload["prometheus_text"])
	}
}

func TestLiveMetricsPayloadWithoutProbeData(t *testing.T) {
	payload := liveMetricsPayload(ProbeResult{Gateways: map[string]GWProbe{}})
	summary := payload["summary"].(map[string]any)
	if summary["requests_total"].(int64) != 0 || summary["vip_holder"] != "unknown" {
		t.Fatalf("expected empty live metrics, got %+v", summary)
	}
}
