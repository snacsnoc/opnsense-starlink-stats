package main

import (
	"os"
	"path/filepath"
	"testing"

	pb "github.com/starlink-community/starlink-grpc-go/pkg/spacex.com/api/device"
)

func TestProtoMessageToMapOmitsUnsetScalars(t *testing.T) {
	response := &pb.Response{
		Response: &pb.Response_DishGetStatus{
			DishGetStatus: &pb.DishGetStatusResponse{
				DeviceState:      &pb.DeviceState{},
				ObstructionStats: &pb.DishObstructionStats{},
			},
		},
	}

	got, err := protoMessageToMap(response)
	if err != nil {
		t.Fatalf("protoMessageToMap() error = %v", err)
	}
	status := getMap(got, "dish_get_status")
	for _, key := range []string{
		"pop_ping_drop_rate",
		"downlink_throughput_bps",
		"uplink_throughput_bps",
		"pop_ping_latency_ms",
	} {
		if value, ok := status[key]; ok {
			t.Errorf("status[%q] = %#v, want omitted unset scalar", key, value)
		}
	}
	obstruction := getMap(status, "obstruction_stats")
	if _, ok := obstruction["fraction_obstructed"]; ok {
		t.Errorf("obstruction_stats[fraction_obstructed] was emitted, want omitted unset scalar")
	}
}

func TestMapToSamplePreservesZeroTelemetry(t *testing.T) {
	status := map[string]any{
		"dish_get_status": map[string]any{
			"device_state": map[string]any{"uptime_s": float64(0)},
			"obstruction_stats": map[string]any{
				"fraction_obstructed": float64(0),
			},
			"downlink_throughput_bps": float64(0),
			"uplink_throughput_bps":   float64(0),
			"pop_ping_latency_ms":     float64(0),
			"pop_ping_drop_rate":      float64(0),
			"snr":                     float64(0),
			"gps_enabled":             false,
		},
	}

	got := mapToSample(status, nil)
	for name, value := range map[string]*float64{
		"uptime":         got.UptimeS,
		"downlink":       got.DownlinkBps,
		"uplink":         got.UplinkBps,
		"latency":        got.PopPingMS,
		"packet loss":    got.PacketLossPct,
		"obstruction":    got.ObstructionPct,
		"signal quality": got.SignalQuality,
	} {
		if value == nil || *value != 0 {
			t.Errorf("%s = %#v, want pointer to zero", name, value)
		}
	}
	if got.GPSEnabled == nil || *got.GPSEnabled {
		t.Errorf("gps enabled = %#v, want pointer to false", got.GPSEnabled)
	}
}

func TestMapToSampleTreatsDefaultDishStateAsConnected(t *testing.T) {
	status := map[string]any{
		"dish_get_status": map[string]any{
			"state": "DISH_STATE_UNKNOWN",
		},
	}

	got := mapToSample(status, nil)
	if got.DishState == nil || *got.DishState != "connected" {
		t.Fatalf("dish state = %#v, want connected", got.DishState)
	}
}

func TestMapToSampleUsesZeroObstructionWhenStatsGroupIsPresent(t *testing.T) {
	status := map[string]any{
		"dish_get_status": map[string]any{
			"obstruction_stats": map[string]any{},
		},
	}

	got := mapToSample(status, nil)
	if got.ObstructionPct == nil || *got.ObstructionPct != 0 {
		t.Fatalf("obstruction = %#v, want pointer to zero", got.ObstructionPct)
	}
}

func TestNormalizeDishAddrSupportsIPv6(t *testing.T) {
	for _, input := range []string{
		"2001:db8::1",
		"[2001:db8::1]",
		"[2001:db8::1]:9",
	} {
		if !validDishHost(input) {
			t.Errorf("validDishHost(%q) = false, want true", input)
		}
	}

	for input, want := range map[string]string{
		"2001:db8::1":     "[2001:db8::1]:9200",
		"[2001:db8::1]":   "[2001:db8::1]:9200",
		"[2001:db8::1]:9": "[2001:db8::1]:9",
	} {
		if got := normalizeDishAddr(input); got != want {
			t.Errorf("normalizeDishAddr(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestApplyOPNsenseSettingsAndFlagPrecedence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.xml")
	contents := `<opnsense><OPNsense><Starlink><general><dish_host>dish.example.test:9201</dish_host><poll_interval>12</poll_interval></general></Starlink></OPNsense></opnsense>`
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := config{ConfigPath: path, Addr: defaultDishHost, IntervalSec: defaultIntervalSec}
	if err := applyOPNsenseSettings(&cfg, false, false); err != nil {
		t.Fatalf("applyOPNsenseSettings() error = %v", err)
	}
	if cfg.Addr != "dish.example.test:9201" || cfg.IntervalSec != 12 {
		t.Fatalf("settings = %#v, want configured host and interval", cfg)
	}

	cfg = config{ConfigPath: path, Addr: "override.test", IntervalSec: 3}
	if err := applyOPNsenseSettings(&cfg, true, true); err != nil {
		t.Fatalf("applyOPNsenseSettings(explicit) error = %v", err)
	}
	if cfg.Addr != "override.test" || cfg.IntervalSec != 3 {
		t.Fatalf("explicit settings = %#v, want flag values", cfg)
	}
}

func TestApplyOPNsenseSettingsFallsBackForInvalidValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.xml")
	contents := `<opnsense><OPNsense><Starlink><general><dish_host>bad host</dish_host><poll_interval>61</poll_interval></general></Starlink></OPNsense></opnsense>`
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := config{ConfigPath: path, Addr: defaultDishHost, IntervalSec: defaultIntervalSec}
	if err := applyOPNsenseSettings(&cfg, false, false); err != nil {
		t.Fatalf("applyOPNsenseSettings() error = %v", err)
	}
	if cfg.Addr != defaultDishHost || cfg.IntervalSec != defaultIntervalSec {
		t.Fatalf("invalid settings = %#v, want defaults", cfg)
	}
}

func TestOutageLifecycleClosesOpenOutage(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "starlink.db")
	if err := initDB(dbPath); err != nil {
		t.Fatal(err)
	}
	offline := "offline"
	if err := syncOutageLifecycle(dbPath, 100, &offline); err != nil {
		t.Fatal(err)
	}
	connected := "connected"
	if err := syncOutageLifecycle(dbPath, 160, &connected); err != nil {
		t.Fatal(err)
	}
	openID, _, err := getOpenOutage(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if openID != nil {
		t.Fatalf("open outage = %v, want none", *openID)
	}
	count, seconds, err := outageWindowStats(dbPath, 0, 200)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || seconds != 60 {
		t.Fatalf("outage stats = (%d, %v), want (1, 60)", count, seconds)
	}
}

func TestPruneRemovesExpiredRows(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "starlink.db")
	if err := initDB(dbPath); err != nil {
		t.Fatal(err)
	}
	oldSample := sample{Timestamp: 10}
	newSample := sample{Timestamp: 100}
	if err := writeSample(dbPath, oldSample); err != nil {
		t.Fatal(err)
	}
	if err := writeSample(dbPath, newSample); err != nil {
		t.Fatal(err)
	}
	if err := writeDetails(dbPath, detailSnapshot{Timestamp: 10}); err != nil {
		t.Fatal(err)
	}
	if err := writeDetails(dbPath, detailSnapshot{Timestamp: 100}); err != nil {
		t.Fatal(err)
	}
	if _, err := runSQLite(dbPath, "INSERT INTO outages (start_ts, end_ts, duration_s) VALUES (10, 20, 10), (100, 110, 10);"); err != nil {
		t.Fatal(err)
	}
	if err := prune(dbPath, 50, 50, 50); err != nil {
		t.Fatal(err)
	}
	result, err := runSQLite(dbPath, "SELECT (SELECT count(*) FROM samples), (SELECT count(*) FROM details), (SELECT count(*) FROM outages);")
	if err != nil {
		t.Fatal(err)
	}
	if result != "1|1|1\n" {
		t.Fatalf("remaining row counts = %q, want 1|1|1", result)
	}
}
