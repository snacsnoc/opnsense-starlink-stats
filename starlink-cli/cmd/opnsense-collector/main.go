package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	pb "github.com/starlink-community/starlink-grpc-go/pkg/spacex.com/api/device"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	secondsPerHour         = 3600
	secondsPerDay          = 24 * secondsPerHour
	outageWindow15mSec     = 15 * 60
	historyTailSamples     = 20
	defaultDBPath          = "/var/db/starlink/starlink.db"
	defaultConfigPath      = "/conf/config.xml"
	defaultDishHost        = "192.168.100.1"
	defaultDishPort        = "9200"
	defaultIntervalSec     = 5
	minIntervalSec         = 1
	maxIntervalSec         = 60
	defaultGRPCTimeoutSec  = 5
	defaultSampleRetention = 7 * secondsPerDay
	defaultOutageRetention = 30 * secondsPerDay
	defaultDetailRetention = 6 * secondsPerHour
)

var outageStates = map[string]struct{}{
	"offline":      {},
	"searching":    {},
	"booting":      {},
	"disconnected": {},
}

var healthyStates = map[string]struct{}{
	"connected": {},
	"online":    {},
}

type sample struct {
	Timestamp          int64
	UptimeS            *float64
	DownlinkBps        *float64
	UplinkBps          *float64
	PopPingMS          *float64
	PacketLossPct      *float64
	ObstructionPct     *float64
	SignalQuality      *float64
	DownlinkDropRate   *float64
	UplinkDropRate     *float64
	OutageCountLast15m *int64
	OutageSecsLast15m  *float64
	DishState          *string
	GPSEnabled         *bool
	GPSValid           *bool
}

type detailSnapshot struct {
	Timestamp           int64
	PopPingLatencyMS    *float64
	PopPingDropRate     *float64
	DownlinkThroughputB *float64
	UplinkThroughputB   *float64
	AlertsJSON          *string
	ObstructionStatsJS  *string
	DeviceStateJSON     *string
	HistorySamplesJSON  *string
}

type config struct {
	DBPath             string
	ConfigPath         string
	Addr               string
	IntervalSec        int
	GRPCTimeoutSec     int
	SampleRetentionSec int
	OutageRetentionSec int
	DetailRetentionSec int
	EmitJSON           bool
	Once               bool
}

func main() {
	cfg := parseFlags()
	if err := run(cfg); err != nil {
		log.Printf("collector failed: %v", err)
		os.Exit(1)
	}
}

func parseFlags() config {
	cfg := config{}
	flag.StringVar(&cfg.DBPath, "db", defaultDBPath, "SQLite DB path")
	flag.StringVar(&cfg.ConfigPath, "config", defaultConfigPath, "OPNsense config.xml path")
	flag.StringVar(&cfg.Addr, "addr", defaultDishHost, "Dish host or host:port (port defaults to 9200)")
	flag.StringVar(&cfg.Addr, "dish-host", defaultDishHost, "Deprecated alias for --addr")
	flag.IntVar(&cfg.IntervalSec, "interval", defaultIntervalSec, "poll interval in seconds")
	flag.IntVar(&cfg.GRPCTimeoutSec, "grpc-timeout-s", defaultGRPCTimeoutSec, "gRPC timeout in seconds")
	flag.IntVar(&cfg.SampleRetentionSec, "sample-retention-s", defaultSampleRetention, "sample retention in seconds")
	flag.IntVar(&cfg.OutageRetentionSec, "outage-retention-s", defaultOutageRetention, "outage retention in seconds")
	flag.IntVar(&cfg.DetailRetentionSec, "detail-retention-s", defaultDetailRetention, "details retention in seconds")
	flag.BoolVar(&cfg.EmitJSON, "emit-json", true, "emit normalized sample JSON to stdout")
	flag.BoolVar(&cfg.Once, "once", false, "collect one sample and exit")
	flag.Parse()

	addrExplicit := false
	intervalExplicit := false
	flag.CommandLine.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "addr", "dish-host":
			addrExplicit = true
		case "interval":
			intervalExplicit = true
		}
	})
	if err := applyOPNsenseSettings(&cfg, addrExplicit, intervalExplicit); err != nil {
		log.Printf("warning: unable to load OPNsense Starlink settings: %v; using defaults where needed", err)
	}
	return cfg
}

type opnsenseConfigXML struct {
	Starlink starlinkConfigXML `xml:"OPNsense>Starlink"`
}

type starlinkConfigXML struct {
	General starlinkGeneralXML `xml:"general"`
}

type starlinkGeneralXML struct {
	DishHost     string `xml:"dish_host"`
	PollInterval string `xml:"poll_interval"`
}

func applyOPNsenseSettings(cfg *config, addrExplicit, intervalExplicit bool) error {
	if strings.TrimSpace(cfg.ConfigPath) == "" {
		cfg.ConfigPath = defaultConfigPath
	}

	settings, err := readOPNsenseSettings(cfg.ConfigPath)
	if err != nil {
		return err
	}

	if !addrExplicit && settings.DishHost != "" {
		if validDishHost(settings.DishHost) {
			cfg.Addr = settings.DishHost
		} else {
			log.Printf("warning: invalid Starlink dish_host %q; using %q", settings.DishHost, defaultDishHost)
			cfg.Addr = defaultDishHost
		}
	}
	if !intervalExplicit && settings.PollInterval != "" {
		interval, parseErr := strconv.Atoi(strings.TrimSpace(settings.PollInterval))
		if parseErr != nil || interval < minIntervalSec || interval > maxIntervalSec {
			log.Printf("warning: invalid Starlink poll_interval %q; using %d seconds", settings.PollInterval, defaultIntervalSec)
			cfg.IntervalSec = defaultIntervalSec
		} else {
			cfg.IntervalSec = interval
		}
	}
	return nil
}

func readOPNsenseSettings(path string) (starlinkGeneralXML, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return starlinkGeneralXML{}, err
	}
	var document opnsenseConfigXML
	if err := xml.Unmarshal(data, &document); err != nil {
		return starlinkGeneralXML{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return document.Starlink.General, nil
}

func validDishHost(value string) bool {
	host := strings.TrimSpace(value)
	if host == "" || strings.ContainsAny(host, " \t\r\n/") {
		return false
	}
	if strings.Count(host, ":") == 0 {
		return true
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		return net.ParseIP(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")) != nil
	}
	if strings.Count(host, ":") > 1 && !strings.HasPrefix(host, "[") {
		return net.ParseIP(host) != nil
	}
	parsedHost, parsedPort, err := net.SplitHostPort(host)
	if err != nil || parsedHost == "" || parsedPort == "" {
		return false
	}
	port, err := strconv.Atoi(parsedPort)
	return err == nil && port >= 1 && port <= 65535
}

func run(cfg config) error {
	if !validDishHost(cfg.Addr) {
		return fmt.Errorf("dish host is invalid")
	}
	if cfg.IntervalSec < minIntervalSec || cfg.IntervalSec > maxIntervalSec {
		return fmt.Errorf("interval must be between %d and %d seconds", minIntervalSec, maxIntervalSec)
	}
	if cfg.GRPCTimeoutSec < 1 {
		return fmt.Errorf("grpc-timeout-s must be >= 1")
	}
	if cfg.DetailRetentionSec < 1 {
		return fmt.Errorf("detail-retention-s must be >= 1")
	}
	if err := os.MkdirAll(filepath.Dir(cfg.DBPath), 0o755); err != nil {
		return fmt.Errorf("create db parent dir: %w", err)
	}
	if err := initDB(cfg.DBPath); err != nil {
		return err
	}
	if err := setDBPermissions(cfg.DBPath); err != nil {
		log.Printf("warning: could not set db permissions for www group: %v", err)
	}

	for {
		cycleStart := time.Now()
		now := cycleStart.Unix()

		sampleRow, detailRow, err := collectOne(cfg, now)
		if err != nil {
			log.Printf("fetch failed, recording unknown sample: %v", err)
			sampleRow = unknownSample(now)
			detailRow = unknownDetails(now)
		}

		if err := syncOutageLifecycle(cfg.DBPath, now, sampleRow.DishState); err != nil {
			log.Printf("outage lifecycle failed: %v", err)
		}
		outageCount15m, outageSecs15m, err := outageWindowStats(cfg.DBPath, now-outageWindow15mSec, now)
		if err != nil {
			log.Printf("outage stats failed: %v", err)
		} else {
			sampleRow.OutageCountLast15m = &outageCount15m
			sampleRow.OutageSecsLast15m = &outageSecs15m
		}
		if err := writeSample(cfg.DBPath, sampleRow); err != nil {
			log.Printf("write sample failed: %v", err)
		}
		if err := writeDetails(cfg.DBPath, detailRow); err != nil {
			log.Printf("write details failed: %v", err)
		}
		if err := prune(
			cfg.DBPath,
			now-int64(cfg.SampleRetentionSec),
			now-int64(cfg.OutageRetentionSec),
			now-int64(cfg.DetailRetentionSec),
		); err != nil {
			log.Printf("prune failed: %v", err)
		}
		if cfg.EmitJSON || cfg.Once {
			if err := emitSampleJSON(sampleRow); err != nil {
				log.Printf("emit json failed: %v", err)
			}
		}

		if cfg.Once {
			break
		}
		sleep := time.Duration(cfg.IntervalSec)*time.Second - time.Since(cycleStart)
		if sleep > 0 {
			time.Sleep(sleep)
		}
	}
	return nil
}

func collectOne(cfg config, now int64) (sample, detailSnapshot, error) {
	addr := normalizeDishAddr(cfg.Addr)
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.GRPCTimeoutSec)*time.Second)
	defer cancel()

	conn, err := grpc.DialContext(ctx, addr, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithBlock())
	if err != nil {
		return sample{}, detailSnapshot{}, fmt.Errorf("dial %s: %w", addr, err)
	}
	defer conn.Close()

	client := pb.NewDeviceClient(conn)
	statusResp, err := client.Handle(ctx, &pb.Request{Request: &pb.Request_GetStatus{}})
	if err != nil {
		return sample{}, detailSnapshot{}, fmt.Errorf("status rpc: %w", err)
	}
	historyResp, _ := client.Handle(ctx, &pb.Request{Request: &pb.Request_GetHistory{}})

	statusMap, err := protoMessageToMap(statusResp)
	if err != nil {
		return sample{}, detailSnapshot{}, err
	}
	var historyMap map[string]any
	if historyResp != nil {
		historyMap, _ = protoMessageToMap(historyResp)
	}

	sampleRow := mapToSample(statusMap, historyMap)
	sampleRow.Timestamp = now
	detailRow := mapToDetails(statusMap, historyMap)
	detailRow.Timestamp = now
	return sampleRow, detailRow, nil
}

func normalizeDishAddr(input string) string {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return defaultDishHost + ":" + defaultDishPort
	}
	if net.ParseIP(trimmed) != nil {
		return net.JoinHostPort(trimmed, defaultDishPort)
	}
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		return net.JoinHostPort(strings.TrimSuffix(strings.TrimPrefix(trimmed, "["), "]"), defaultDishPort)
	}
	if _, _, err := net.SplitHostPort(trimmed); err == nil {
		return trimmed
	}
	if strings.Contains(trimmed, ":") {
		return trimmed
	}
	return trimmed + ":" + defaultDishPort
}

func protoMessageToMap(msg proto.Message) (map[string]any, error) {
	data, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(msg)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func mapToSample(statusResp map[string]any, historyResp map[string]any) sample {
	status := getMap(statusResp, "dish_get_status")
	deviceState := getMap(status, "device_state")
	obstruction := getMap(status, "obstruction_stats")
	gps := getMap(status, "gps_stats")

	state := normalizeState(getString(status, "state"))
	packetLoss := numberPercentPtr(status, "pop_ping_drop_rate")
	if packetLoss == nil {
		history := getMap(historyResp, "dish_get_history")
		if arr, ok := getSlice(history, "pop_ping_drop_rate"); ok {
			if n, ok := lastNumeric(arr); ok {
				packetLoss = asPercentPtr(n)
			}
		}
	}
	obstructionPct := numberPercentPtr(obstruction, "fraction_obstructed")
	if obstructionPct == nil && obstruction != nil {
		// Keep zero when the stats group is present. ProtoJSON omits an unset
		// scalar, but group presence confirms that the response included stats.
		obstructionPct = asPercentPtr(0)
	}

	var dishState *string
	if state != "" && state != "unknown" {
		dishState = strPtr(state)
	} else {
		// Proto3 uses DISH_STATE_UNKNOWN when firmware omits a stable state. A
		// successful status RPC confirms reachability, so report connected.
		dishState = strPtr("connected")
	}

	return sample{
		UptimeS:        numberPtr(deviceState, "uptime_s"),
		DownlinkBps:    numberPtr(status, "downlink_throughput_bps"),
		UplinkBps:      numberPtr(status, "uplink_throughput_bps"),
		PopPingMS:      numberPtr(status, "pop_ping_latency_ms"),
		PacketLossPct:  packetLoss,
		ObstructionPct: obstructionPct,
		SignalQuality:  numberPtr(status, "snr"),
		DishState:      dishState,
		GPSEnabled:     boolPtrOrNil(status, "gps_enabled"),
		GPSValid:       boolPtrOrNil(gps, "gps_valid"),
	}
}

func mapToDetails(statusResp map[string]any, historyResp map[string]any) detailSnapshot {
	status := getMap(statusResp, "dish_get_status")
	history := getMap(historyResp, "dish_get_history")

	alerts := getMap(status, "alerts")
	obstructionStats := getMap(status, "obstruction_stats")
	deviceState := getMap(status, "device_state")
	historySamples := pickHistorySamples(history)

	return detailSnapshot{
		PopPingLatencyMS:    numberPtr(status, "pop_ping_latency_ms"),
		PopPingDropRate:     numberPtr(status, "pop_ping_drop_rate"),
		DownlinkThroughputB: numberPtr(status, "downlink_throughput_bps"),
		UplinkThroughputB:   numberPtr(status, "uplink_throughput_bps"),
		AlertsJSON:          jsonStringPtr(alerts),
		ObstructionStatsJS:  jsonStringPtr(obstructionStats),
		DeviceStateJSON:     jsonStringPtr(deviceState),
		HistorySamplesJSON:  jsonStringPtr(historySamples),
	}
}

func pickHistorySamples(history map[string]any) map[string]any {
	if history == nil {
		return nil
	}
	keys := []string{
		"pop_ping_latency_ms",
		"pop_ping_drop_rate",
		"downlink_throughput_bps",
		"uplink_throughput_bps",
	}
	out := make(map[string]any)
	for _, key := range keys {
		if value, ok := history[key]; ok && value != nil {
			if series, isSlice := value.([]any); isSlice {
				out[key] = tailSlice(series, historyTailSamples)
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func tailSlice(values []any, limit int) []any {
	if limit <= 0 || len(values) <= limit {
		return values
	}
	start := len(values) - limit
	return values[start:]
}

func unknownSample(now int64) sample {
	state := "unknown"
	return sample{Timestamp: now, DishState: &state}
}

func unknownDetails(now int64) detailSnapshot {
	return detailSnapshot{Timestamp: now}
}

func normalizeState(state string) string {
	s := strings.TrimSpace(strings.ToLower(state))
	s = strings.ReplaceAll(s, "-", "_")
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.TrimPrefix(s, "dish_state_")
	s = strings.TrimPrefix(s, "dish_")
	if s == "ok" {
		return "connected"
	}
	if _, ok := healthyStates[s]; ok {
		return "connected"
	}
	return s
}

func isOutageState(state *string) bool {
	if state == nil {
		return false
	}
	_, ok := outageStates[strings.ToLower(strings.TrimSpace(*state))]
	return ok
}

func isHealthyState(state *string) bool {
	if state == nil {
		return false
	}
	_, ok := healthyStates[strings.ToLower(strings.TrimSpace(*state))]
	return ok
}

func initDB(dbPath string) error {
	sql := `
CREATE TABLE IF NOT EXISTS samples (
  timestamp INTEGER NOT NULL,
  uptime_s REAL,
  downlink_throughput_bps REAL,
  uplink_throughput_bps REAL,
  pop_ping_ms REAL,
  packet_loss_pct REAL,
  obstruction_pct REAL,
  signal_quality REAL,
  downlink_drop_rate REAL,
  uplink_drop_rate REAL,
  outage_count_last_15m INTEGER,
  outage_secs_last_15m REAL,
  dish_state TEXT,
  gps_enabled INTEGER,
  gps_valid INTEGER
);
CREATE INDEX IF NOT EXISTS idx_samples_ts ON samples(timestamp);
CREATE TABLE IF NOT EXISTS outages (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  start_ts INTEGER NOT NULL,
  end_ts INTEGER,
  duration_s REAL,
  reason TEXT
);
CREATE INDEX IF NOT EXISTS idx_outages_start ON outages(start_ts);
CREATE TABLE IF NOT EXISTS details (
  timestamp INTEGER NOT NULL,
  pop_ping_latency_ms REAL,
  pop_ping_drop_rate REAL,
  downlink_throughput_bps REAL,
  uplink_throughput_bps REAL,
  alerts_json TEXT,
  obstruction_stats_json TEXT,
  device_state_json TEXT,
  history_samples_json TEXT
);
CREATE INDEX IF NOT EXISTS idx_details_ts ON details(timestamp);
PRAGMA journal_mode=WAL;
`
	_, err := runSQLite(dbPath, sql)
	return err
}

func setDBPermissions(dbPath string) error {
	group, err := user.LookupGroup("www")
	if err != nil {
		return fmt.Errorf("lookup www group: %w", err)
	}
	gid, err := strconv.Atoi(group.Gid)
	if err != nil {
		return fmt.Errorf("parse www gid: %w", err)
	}

	dbDir := filepath.Dir(dbPath)
	if err := os.Chown(dbDir, -1, gid); err != nil {
		return fmt.Errorf("chown db dir: %w", err)
	}
	if err := os.Chmod(dbDir, 0o2750); err != nil {
		return fmt.Errorf("chmod db dir: %w", err)
	}

	for _, path := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		if err := os.Chown(path, -1, gid); err != nil {
			return fmt.Errorf("chown %s: %w", path, err)
		}
		if err := os.Chmod(path, 0o640); err != nil {
			return fmt.Errorf("chmod %s: %w", path, err)
		}
	}
	return nil
}

func writeSample(dbPath string, s sample) error {
	sql := fmt.Sprintf(`
INSERT INTO samples (
 timestamp, uptime_s, downlink_throughput_bps, uplink_throughput_bps,
 pop_ping_ms, packet_loss_pct, obstruction_pct, signal_quality,
 downlink_drop_rate, uplink_drop_rate, outage_count_last_15m, outage_secs_last_15m,
 dish_state, gps_enabled, gps_valid
) VALUES (
 %d,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s
);`,
		s.Timestamp,
		sqlFloat(s.UptimeS),
		sqlFloat(s.DownlinkBps),
		sqlFloat(s.UplinkBps),
		sqlFloat(s.PopPingMS),
		sqlFloat(s.PacketLossPct),
		sqlFloat(s.ObstructionPct),
		sqlFloat(s.SignalQuality),
		sqlFloat(s.DownlinkDropRate),
		sqlFloat(s.UplinkDropRate),
		sqlInt(s.OutageCountLast15m),
		sqlFloat(s.OutageSecsLast15m),
		sqlString(s.DishState),
		sqlBool(s.GPSEnabled),
		sqlBool(s.GPSValid),
	)
	_, err := runSQLite(dbPath, sql)
	return err
}

func writeDetails(dbPath string, d detailSnapshot) error {
	sql := fmt.Sprintf(`
INSERT INTO details (
 timestamp, pop_ping_latency_ms, pop_ping_drop_rate, downlink_throughput_bps, uplink_throughput_bps,
 alerts_json, obstruction_stats_json, device_state_json, history_samples_json
) VALUES (
 %d,%s,%s,%s,%s,%s,%s,%s,%s
);`,
		d.Timestamp,
		sqlFloat(d.PopPingLatencyMS),
		sqlFloat(d.PopPingDropRate),
		sqlFloat(d.DownlinkThroughputB),
		sqlFloat(d.UplinkThroughputB),
		sqlString(d.AlertsJSON),
		sqlString(d.ObstructionStatsJS),
		sqlString(d.DeviceStateJSON),
		sqlString(d.HistorySamplesJSON),
	)
	_, err := runSQLite(dbPath, sql)
	return err
}

func syncOutageLifecycle(dbPath string, now int64, dishState *string) error {
	openID, openStart, err := getOpenOutage(dbPath)
	if err != nil {
		return err
	}
	if isOutageState(dishState) && openID == nil {
		reason := "NULL"
		if dishState != nil {
			reason = "'dish_state=" + escapeSQL(*dishState) + "'"
		}
		_, err := runSQLite(dbPath, fmt.Sprintf("INSERT INTO outages (start_ts, end_ts, duration_s, reason) VALUES (%d, NULL, NULL, %s);", now, reason))
		return err
	}
	if isHealthyState(dishState) && openID != nil && openStart != nil {
		duration := float64(maxInt64(0, now-*openStart))
		_, err := runSQLite(dbPath, fmt.Sprintf("UPDATE outages SET end_ts = %d, duration_s = %.6f WHERE id = %d;", now, duration, *openID))
		return err
	}
	return nil
}

func getOpenOutage(dbPath string) (*int64, *int64, error) {
	out, err := runSQLite(dbPath, "SELECT id, start_ts FROM outages WHERE end_ts IS NULL ORDER BY start_ts DESC LIMIT 1;")
	if err != nil {
		return nil, nil, err
	}
	line := strings.TrimSpace(out)
	if line == "" {
		return nil, nil, nil
	}
	parts := strings.Split(line, "|")
	if len(parts) < 2 {
		return nil, nil, nil
	}
	id, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return nil, nil, nil
	}
	start, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return nil, nil, nil
	}
	return &id, &start, nil
}

func outageWindowStats(dbPath string, start, end int64) (int64, float64, error) {
	if end <= start {
		return 0, 0, nil
	}
	sql := fmt.Sprintf(`
SELECT start_ts, COALESCE(end_ts, %d) AS effective_end_ts
FROM outages
WHERE start_ts < %d AND COALESCE(end_ts, %d) > %d;`, end, end, end, start)
	out, err := runSQLite(dbPath, sql)
	if err != nil {
		return 0, 0, err
	}
	var count int64
	var total float64
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 2 {
			continue
		}
		os, err1 := strconv.ParseInt(parts[0], 10, 64)
		oe, err2 := strconv.ParseInt(parts[1], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		overlapStart := maxInt64(os, start)
		overlapEnd := minInt64(oe, end)
		if overlapEnd > overlapStart {
			count++
			total += float64(overlapEnd - overlapStart)
		}
	}
	return count, total, nil
}

func prune(dbPath string, sampleCutoff, outageCutoff, detailCutoff int64) error {
	sql := fmt.Sprintf(`
DELETE FROM samples WHERE timestamp < %d;
DELETE FROM outages WHERE end_ts IS NOT NULL AND end_ts < %d;
DELETE FROM details WHERE timestamp < %d;
`, sampleCutoff, outageCutoff, detailCutoff)
	_, err := runSQLite(dbPath, sql)
	return err
}

func runSQLite(dbPath, sql string) (string, error) {
	cmd := exec.Command(resolveSQLitePath(), "-batch", "-separator", "|", dbPath, sql)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("sqlite3: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func resolveSQLitePath() string {
	candidates := []string{"/usr/local/bin/sqlite3", "/usr/bin/sqlite3"}
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() && (info.Mode()&0o111) != 0 {
			return candidate
		}
	}
	if found, err := exec.LookPath("sqlite3"); err == nil {
		return found
	}
	return "sqlite3"
}

func emitSampleJSON(s sample) error {
	record := map[string]any{
		"timestamp":               s.Timestamp,
		"uptime_s":                floatValue(s.UptimeS),
		"downlink_throughput_bps": floatValue(s.DownlinkBps),
		"uplink_throughput_bps":   floatValue(s.UplinkBps),
		"pop_ping_ms":             floatValue(s.PopPingMS),
		"packet_loss_pct":         floatValue(s.PacketLossPct),
		"obstruction_pct":         floatValue(s.ObstructionPct),
		"signal_quality":          floatValue(s.SignalQuality),
		"downlink_drop_rate":      floatValue(s.DownlinkDropRate),
		"uplink_drop_rate":        floatValue(s.UplinkDropRate),
		"outage_count_last_15m":   intValue(s.OutageCountLast15m),
		"outage_secs_last_15m":    floatValue(s.OutageSecsLast15m),
		"dish_state":              stringValue(s.DishState),
		"gps_enabled":             boolValue(s.GPSEnabled),
		"gps_valid":               boolValue(s.GPSValid),
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return err
	}
	fmt.Println(string(encoded))
	return nil
}

func floatValue(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func intValue(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func boolValue(v *bool) any {
	if v == nil {
		return nil
	}
	return *v
}

func stringValue(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func getMap(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	if v, ok := m[key]; ok {
		if out, ok := v.(map[string]any); ok {
			return out
		}
	}
	return nil
}

func getSlice(m map[string]any, key string) ([]any, bool) {
	if m == nil {
		return nil, false
	}
	v, ok := m[key]
	if !ok {
		return nil, false
	}
	arr, ok := v.([]any)
	return arr, ok
}

func getString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return s
}

func getBool(m map[string]any, key string) (bool, bool) {
	if m == nil {
		return false, false
	}
	v, ok := m[key]
	if !ok || v == nil {
		return false, false
	}
	b, ok := v.(bool)
	return b, ok
}

func getNumber(m map[string]any, key string) (float64, bool) {
	if m == nil {
		return 0, false
	}
	v, ok := m[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		if err == nil {
			return f, true
		}
	case string:
		if n == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(n, 64)
		if err == nil {
			return f, true
		}
	}
	return 0, false
}

func lastNumeric(values []any) (float64, bool) {
	for i := len(values) - 1; i >= 0; i-- {
		switch n := values[i].(type) {
		case float64:
			return n, true
		case float32:
			return float64(n), true
		case int:
			return float64(n), true
		case int64:
			return float64(n), true
		}
	}
	return 0, false
}

func numberPtr(m map[string]any, key string) *float64 {
	if n, ok := getNumber(m, key); ok {
		return &n
	}
	return nil
}

func numberPercentPtr(m map[string]any, key string) *float64 {
	if n, ok := getNumber(m, key); ok {
		return asPercentPtr(n)
	}
	return nil
}

func asPercentPtr(v float64) *float64 {
	if v >= 0 && v <= 1 {
		v *= 100
	}
	return &v
}

func boolPtrOrNil(m map[string]any, key string) *bool {
	if v, ok := getBool(m, key); ok {
		return &v
	}
	return nil
}

func strPtr(v string) *string { return &v }

func jsonStringPtr(v any) *string {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	s := string(b)
	return &s
}

func sqlFloat(v *float64) string {
	if v == nil {
		return "NULL"
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

func sqlInt(v *int64) string {
	if v == nil {
		return "NULL"
	}
	return strconv.FormatInt(*v, 10)
}

func sqlBool(v *bool) string {
	if v == nil {
		return "NULL"
	}
	if *v {
		return "1"
	}
	return "0"
}

func sqlString(v *string) string {
	if v == nil || strings.TrimSpace(*v) == "" {
		return "NULL"
	}
	return "'" + escapeSQL(*v) + "'"
}

func escapeSQL(v string) string {
	return strings.ReplaceAll(v, "'", "''")
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
