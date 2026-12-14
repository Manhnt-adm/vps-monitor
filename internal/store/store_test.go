package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/martin/vps-monitor/internal/protocol"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(%q) failed: %v", dbPath, err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("Close() failed: %v", err)
		}
	})
	return st
}

func TestStore_SettingsRoundTrip(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	// Missing key returns "", false, nil.
	val, ok, err := st.GetSetting(ctx, "missing_key")
	if err != nil {
		t.Fatalf("GetSetting missing: %v", err)
	}
	if ok || val != "" {
		t.Fatalf("expected missing key, got (%q, %v)", val, ok)
	}

	// Set and read back.
	if err := st.SetSetting(ctx, "session_secret", "deadbeef"); err != nil {
		t.Fatalf("SetSetting insert: %v", err)
	}
	val, ok, err = st.GetSetting(ctx, "session_secret")
	if err != nil {
		t.Fatalf("GetSetting existing: %v", err)
	}
	if !ok || val != "deadbeef" {
		t.Fatalf("got (%q, %v), want (\"deadbeef\", true)", val, ok)
	}

	// Overwrite existing key.
	if err := st.SetSetting(ctx, "session_secret", "cafebabe"); err != nil {
		t.Fatalf("SetSetting update: %v", err)
	}
	val, ok, err = st.GetSetting(ctx, "session_secret")
	if err != nil {
		t.Fatalf("GetSetting updated: %v", err)
	}
	if !ok || val != "cafebabe" {
		t.Fatalf("got (%q, %v), want (\"cafebabe\", true)", val, ok)
	}
}

func TestStore_NodeCRUDAndTokenRotation(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	const now = int64(1765704000)

	// Create node.
	created, err := st.CreateNode(ctx, "node-1", "Tokyo-01", "ap-northeast", "prod,1gb", "hash-v1", now)
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	if created.ID != "node-1" || created.Name != "Tokyo-01" || created.Region != "ap-northeast" || created.Tags != "prod,1gb" || created.TokenHash != "hash-v1" || created.CreatedAt != now {
		t.Fatalf("unexpected created node: %+v", created)
	}

	// Lookup by ID and by token hash.
	got, err := st.GetNode(ctx, "node-1")
	if err != nil {
		t.Fatalf("GetNode: %v", err)
	}
	if got.Name != "Tokyo-01" {
		t.Fatalf("GetNode name = %q, want Tokyo-01", got.Name)
	}

	byHash, err := st.GetNodeByTokenHash(ctx, "hash-v1")
	if err != nil {
		t.Fatalf("GetNodeByTokenHash: %v", err)
	}
	if byHash.ID != "node-1" {
		t.Fatalf("GetNodeByTokenHash ID = %q, want node-1", byHash.ID)
	}

	// List nodes.
	nodes, err := st.ListNodes(ctx)
	if err != nil {
		t.Fatalf("ListNodes: %v", err)
	}
	if len(nodes) != 1 || nodes[0].ID != "node-1" {
		t.Fatalf("ListNodes = %+v, want 1 node", nodes)
	}

	// Update metadata.
	updated, err := st.UpdateNode(ctx, "node-1", "Tokyo-02", "jp-east", "prod,arm64")
	if err != nil {
		t.Fatalf("UpdateNode: %v", err)
	}
	if updated.Name != "Tokyo-02" || updated.Region != "jp-east" || updated.Tags != "prod,arm64" {
		t.Fatalf("unexpected updated node: %+v", updated)
	}

	// Update host info and last_seen_at.
	host := &protocol.HostInfo{
		OS:             "linux",
		Arch:           "arm64",
		Hostname:       "vps-arm",
		CPUCores:       2,
		MemTotalBytes:  1024 * 1024 * 1024,
		SwapTotalBytes: 512 * 1024 * 1024,
		DiskTotalBytes: 20 * 1024 * 1024 * 1024,
		AgentVersion:   "0.1.0",
	}
	if err := st.UpdateNodeHostAndSeen(ctx, "node-1", host, now+10); err != nil {
		t.Fatalf("UpdateNodeHostAndSeen(with host): %v", err)
	}
	got, err = st.GetNode(ctx, "node-1")
	if err != nil {
		t.Fatalf("GetNode after host update: %v", err)
	}
	if got.Host.Hostname != "vps-arm" || got.Host.CPUCores != 2 || got.LastSeenAt != now+10 {
		t.Fatalf("unexpected host/seen after update: %+v", got)
	}

	// Update last_seen_at only (host == nil) preserves host fields.
	if err := st.UpdateNodeHostAndSeen(ctx, "node-1", nil, now+20); err != nil {
		t.Fatalf("UpdateNodeHostAndSeen(nil host): %v", err)
	}
	got, err = st.GetNode(ctx, "node-1")
	if err != nil {
		t.Fatalf("GetNode after seen update: %v", err)
	}
	if got.Host.Hostname != "vps-arm" || got.LastSeenAt != now+20 {
		t.Fatalf("host overwritten or seen not updated: %+v", got)
	}

	// Rotate token invalidates old hash and matches new hash.
	if err := st.RotateNodeToken(ctx, "node-1", "hash-v2"); err != nil {
		t.Fatalf("RotateNodeToken: %v", err)
	}
	if _, err := st.GetNodeByTokenHash(ctx, "hash-v1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for old hash, got %v", err)
	}
	byNewHash, err := st.GetNodeByTokenHash(ctx, "hash-v2")
	if err != nil {
		t.Fatalf("GetNodeByTokenHash(hash-v2): %v", err)
	}
	if byNewHash.ID != "node-1" {
		t.Fatalf("got ID %q, want node-1", byNewHash.ID)
	}

	// Insert sample, then delete node and verify cascade deletes metric_samples.
	err = st.InsertSample(ctx, "node-1", now, protocol.Metrics{
		CPUPercent:    15.5,
		MemUsedBytes:  1000,
		SwapUsedBytes: 100,
		DiskUsedBytes: 2000,
		Load1:         0.5,
		NetRxBps:      300,
		NetTxBps:      400,
	})
	if err != nil {
		t.Fatalf("InsertSample: %v", err)
	}

	if err := st.DeleteNode(ctx, "node-1"); err != nil {
		t.Fatalf("DeleteNode: %v", err)
	}
	if _, err := st.GetNode(ctx, "node-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}

	var sampleCount int
	if err := st.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM metric_samples WHERE node_id = ?", "node-1").Scan(&sampleCount); err != nil {
		t.Fatalf("count metric_samples: %v", err)
	}
	if sampleCount != 0 {
		t.Fatalf("expected 0 metric_samples after cascade delete, got %d", sampleCount)
	}

	// Missing node operations return ErrNotFound.
	if _, err := st.UpdateNode(ctx, "missing", "a", "b", "c"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateNode missing: got %v, want ErrNotFound", err)
	}
	if err := st.RotateNodeToken(ctx, "missing", "h"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("RotateNodeToken missing: got %v, want ErrNotFound", err)
	}
	if err := st.DeleteNode(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("DeleteNode missing: got %v, want ErrNotFound", err)
	}
	if err := st.UpdateNodeHostAndSeen(ctx, "missing", nil, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateNodeHostAndSeen missing: got %v, want ErrNotFound", err)
	}
}

func TestStore_MetricsDownsamplingAndRetention(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	// Align `now` to a multiple of 5040s so bucket boundaries are exact.
	const now = int64(1765713600) // divisible by 5040 (1765713600 / 5040 = 350340)
	if _, err := st.CreateNode(ctx, "node-m", "MetricsNode", "us", "", "hash-m", now-8*86400); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	// 1) Reject invalid range.
	if _, err := st.QueryMetrics(ctx, "node-m", "30d", now); !errors.Is(err, ErrInvalidRange) {
		t.Fatalf("QueryMetrics(30d) got %v, want ErrInvalidRange", err)
	}

	// 2) Insert samples in the same 30s bucket within 1h: [now-60, now-30) -> e.g. now-50 and now-40.
	// Note: (now-50)/30 == (now-40)/30 because now is divisible by 5040 (and therefore by 30).
	// Wait: (now-50) = 30k - 50 -> bucket = 30k - 60. (now-40) = 30k - 40 -> bucket = 30k - 60.
	if err := st.InsertSample(ctx, "node-m", now-50, protocol.Metrics{
		CPUPercent: 10, MemUsedBytes: 100, SwapUsedBytes: 10, DiskUsedBytes: 1000, Load1: 0.2, NetRxBps: 100, NetTxBps: 200,
	}); err != nil {
		t.Fatalf("InsertSample 1: %v", err)
	}
	if err := st.InsertSample(ctx, "node-m", now-40, protocol.Metrics{
		CPUPercent: 30, MemUsedBytes: 300, SwapUsedBytes: 30, DiskUsedBytes: 3000, Load1: 0.6, NetRxBps: 300, NetTxBps: 400,
	}); err != nil {
		t.Fatalf("InsertSample 2: %v", err)
	}

	// Insert a sample in a different 720s bucket (within 24h, outside 1h).
	if err := st.InsertSample(ctx, "node-m", now-7200, protocol.Metrics{
		CPUPercent: 50, MemUsedBytes: 500, SwapUsedBytes: 50, DiskUsedBytes: 5000, Load1: 1.0, NetRxBps: 500, NetTxBps: 600,
	}); err != nil {
		t.Fatalf("InsertSample 24h: %v", err)
	}

	// Insert a sample at 5 days ago (within 7d, outside 24h).
	if err := st.InsertSample(ctx, "node-m", now-5*86400, protocol.Metrics{
		CPUPercent: 70, MemUsedBytes: 700, SwapUsedBytes: 70, DiskUsedBytes: 7000, Load1: 1.5, NetRxBps: 700, NetTxBps: 800,
	}); err != nil {
		t.Fatalf("InsertSample 7d: %v", err)
	}

	// Insert a sample at 8 days ago (outside 7d, should be pruned).
	if err := st.InsertSample(ctx, "node-m", now-8*86400, protocol.Metrics{
		CPUPercent: 99, MemUsedBytes: 999, SwapUsedBytes: 99, DiskUsedBytes: 9999, Load1: 9.9, NetRxBps: 999, NetTxBps: 999,
	}); err != nil {
		t.Fatalf("InsertSample 8d: %v", err)
	}

	// Verify 1h query: 1 bucket with AVG cpu=20, MAX cpu=30, AVG mem=200.
	pts1h, err := st.QueryMetrics(ctx, "node-m", "1h", now)
	if err != nil {
		t.Fatalf("QueryMetrics(1h): %v", err)
	}
	if len(pts1h) != 1 {
		t.Fatalf("QueryMetrics(1h) len = %d, want 1 (%+v)", len(pts1h), pts1h)
	}
	if pts1h[0].TS != now-60 {
		t.Fatalf("1h bucket TS = %d, want %d", pts1h[0].TS, now-60)
	}
	if pts1h[0].CPUPercent != 20 || pts1h[0].CPUMax != 30 || pts1h[0].MemUsedBytes != 200 || pts1h[0].NetRxBps != 200 || pts1h[0].NetTxBps != 300 {
		t.Fatalf("1h bucket values unexpected: %+v", pts1h[0])
	}

	// Verify 24h query: 2 buckets (now-7200 and now-720).
	pts24h, err := st.QueryMetrics(ctx, "node-m", "24h", now)
	if err != nil {
		t.Fatalf("QueryMetrics(24h): %v", err)
	}
	if len(pts24h) != 2 {
		t.Fatalf("QueryMetrics(24h) len = %d, want 2 (%+v)", len(pts24h), pts24h)
	}

	// Verify 7d query: 3 buckets (5d ago, 2h ago, 1m ago), excluding 8d ago.
	pts7d, err := st.QueryMetrics(ctx, "node-m", "7d", now)
	if err != nil {
		t.Fatalf("QueryMetrics(7d): %v", err)
	}
	if len(pts7d) != 3 {
		t.Fatalf("QueryMetrics(7d) len = %d, want 3 (%+v)", len(pts7d), pts7d)
	}

	// Prune older than 7 days: should delete only the 8d-ago row.
	pruned, err := st.PruneMetricsOlderThan(ctx, now-7*86400)
	if err != nil {
		t.Fatalf("PruneMetricsOlderThan: %v", err)
	}
	if pruned != 1 {
		t.Fatalf("PruneMetricsOlderThan deleted %d rows, want 1", pruned)
	}

	var remaining int
	if err := st.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM metric_samples WHERE node_id = ?", "node-m").Scan(&remaining); err != nil {
		t.Fatalf("count remaining: %v", err)
	}
	if remaining != 4 {
		t.Fatalf("remaining samples = %d, want 4", remaining)
	}
}

func TestStore_MigrateFromV1Schema(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "v1.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}

	const v1Schema = `
CREATE TABLE settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE nodes (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	region TEXT NOT NULL DEFAULT '',
	tags TEXT NOT NULL DEFAULT '',
	token_hash TEXT NOT NULL UNIQUE,
	os TEXT NOT NULL DEFAULT '',
	arch TEXT NOT NULL DEFAULT '',
	hostname TEXT NOT NULL DEFAULT '',
	cpu_cores INTEGER NOT NULL DEFAULT 0,
	mem_total_bytes INTEGER NOT NULL DEFAULT 0,
	swap_total_bytes INTEGER NOT NULL DEFAULT 0,
	disk_total_bytes INTEGER NOT NULL DEFAULT 0,
	agent_version TEXT NOT NULL DEFAULT '',
	last_seen_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);
CREATE TABLE metric_samples (
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	ts INTEGER NOT NULL,
	cpu_percent REAL NOT NULL,
	mem_used_bytes INTEGER NOT NULL,
	swap_used_bytes INTEGER NOT NULL,
	disk_used_bytes INTEGER NOT NULL,
	load_1 REAL NOT NULL,
	net_rx_bps INTEGER NOT NULL,
	net_tx_bps INTEGER NOT NULL,
	PRIMARY KEY (node_id, ts)
);
CREATE INDEX idx_metric_samples_ts ON metric_samples(ts);
`
	if _, err := rawDB.Exec(v1Schema); err != nil {
		_ = rawDB.Close()
		t.Fatalf("create v1 schema: %v", err)
	}
	if _, err := rawDB.Exec(
		`INSERT INTO nodes (id, name, region, tags, token_hash, hostname, cpu_cores, last_seen_at, created_at)
		 VALUES ('v1-node', 'Legacy-VPS', 'sg', 'prod', 'v1-hash', 'legacy-host', 1, 1765704000, 1765700000)`,
	); err != nil {
		_ = rawDB.Close()
		t.Fatalf("insert v1 node: %v", err)
	}
	if _, err := rawDB.Exec(
		`INSERT INTO metric_samples (node_id, ts, cpu_percent, mem_used_bytes, swap_used_bytes, disk_used_bytes, load_1, net_rx_bps, net_tx_bps)
		 VALUES ('v1-node', 1765704000, 22.5, 512000, 1024, 1024000, 0.3, 100, 200)`,
	); err != nil {
		_ = rawDB.Close()
		t.Fatalf("insert v1 metric_sample: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close rawDB: %v", err)
	}

	// Reopen with v2 Store.Open -> must migrate safely without data loss.
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Store.Open on v1 DB failed: %v", err)
	}
	defer st.Close()

	ctx := context.Background()

	// Verify old node is intact and new columns have defaults.
	node, err := st.GetNode(ctx, "v1-node")
	if err != nil {
		t.Fatalf("GetNode(v1-node): %v", err)
	}
	if node.Name != "Legacy-VPS" || node.Host.Hostname != "legacy-host" || node.TokenHash != "v1-hash" {
		t.Fatalf("v1 node data corrupted: %+v", node)
	}

	// Verify old metric sample is intact and latency_ms defaults to 0.
	pts, err := st.QueryMetrics(ctx, "v1-node", "1h", 1765704030)
	if err != nil {
		t.Fatalf("QueryMetrics on migrated DB: %v", err)
	}
	if len(pts) != 1 || pts[0].CPUPercent != 22.5 || pts[0].LatencyMs != 0 {
		t.Fatalf("migrated metric sample unexpected: %+v", pts)
	}

	// Verify new columns exist in PRAGMA table_info.
	hasCol := func(table, col string) bool {
		rows, err := st.db.QueryContext(ctx, "PRAGMA table_info("+table+")")
		if err != nil {
			t.Fatalf("PRAGMA table_info(%s): %v", table, err)
		}
		defer rows.Close()
		for rows.Next() {
			var cid int
			var name, typ string
			var notnull int
			var dflt sql.NullString
			var pk int
			if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
				t.Fatalf("scan table_info: %v", err)
			}
			if name == col {
				return true
			}
		}
		return false
	}

	for _, col := range []string{"accent_color", "provider", "price", "currency", "billing_cycle", "expires_at", "notes"} {
		if !hasCol("nodes", col) {
			t.Fatalf("nodes table missing migrated column %q", col)
		}
	}
	if !hasCol("metric_samples", "latency_ms") {
		t.Fatalf("metric_samples table missing migrated column latency_ms")
	}

	// Verify alert_events table exists and is usable.
	if _, err := st.InsertAlertEvent(ctx, protocol.AlertEvent{
		NodeID:    "v1-node",
		NodeName:  "Legacy-VPS",
		Kind:      "cpu",
		Severity:  "warning",
		Message:   "CPU high",
		CreatedAt: 1765704010,
	}); err != nil {
		t.Fatalf("InsertAlertEvent on migrated DB: %v", err)
	}

	// Reopen a second time to verify idempotency.
	if err := st.Close(); err != nil {
		t.Fatalf("close st: %v", err)
	}
	st2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("second Open on migrated DB failed: %v", err)
	}
	_ = st2.Close()
}

func TestStore_PersistSampleAndTouchAndAlerts(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	const now = int64(1765713600)

	meta := NodeMeta{
		Name:         "Hetzner-DE",
		Region:       "eu-central",
		Tags:         "prod,docker",
		AccentColor:  "blue",
		Provider:     "Hetzner",
		Price:        5.35,
		Currency:     "EUR",
		BillingCycle: "monthly",
		ExpiresAt:    now + 30*86400,
		Notes:        "Main gateway",
	}
	created, err := st.CreateNodeWithMeta(ctx, "node-tx", meta, "hash-tx", now-100)
	if err != nil {
		t.Fatalf("CreateNodeWithMeta: %v", err)
	}
	if created.AccentColor != "blue" || created.Provider != "Hetzner" || created.Price != 5.35 || created.Currency != "EUR" || created.BillingCycle != "monthly" || created.Notes != "Main gateway" {
		t.Fatalf("unexpected CreateNodeWithMeta result: %+v", created)
	}

	meta.AccentColor = "purple"
	meta.Notes = "Updated note"
	updated, err := st.UpdateNodeWithMeta(ctx, "node-tx", meta)
	if err != nil {
		t.Fatalf("UpdateNodeWithMeta: %v", err)
	}
	if updated.AccentColor != "purple" || updated.Notes != "Updated note" {
		t.Fatalf("unexpected UpdateNodeWithMeta result: %+v", updated)
	}

	host := &protocol.HostInfo{
		OS:             "linux",
		Arch:           "amd64",
		Hostname:       "de-01",
		CPUCores:       2,
		MemTotalBytes:  2048,
		SwapTotalBytes: 1024,
		DiskTotalBytes: 40960,
		AgentVersion:   "2.0.0",
	}
	m1 := protocol.Metrics{
		CPUPercent:    15.0,
		MemUsedBytes:  512,
		SwapUsedBytes: 0,
		DiskUsedBytes: 10240,
		Load1:         0.25,
		NetRxBps:      1000,
		NetTxBps:      2000,
	}
	if err := st.PersistSampleAndTouch(ctx, "node-tx", host, now-20, m1, 35); err != nil {
		t.Fatalf("PersistSampleAndTouch(with host): %v", err)
	}

	m2 := m1
	m2.CPUPercent = 25.0
	if err := st.PersistSampleAndTouch(ctx, "node-tx", nil, now-10, m2, 45); err != nil {
		t.Fatalf("PersistSampleAndTouch(nil host): %v", err)
	}

	// Missing node returns ErrNotFound and does not leave orphaned sample.
	if err := st.PersistSampleAndTouch(ctx, "missing-node", nil, now-10, m2, 10); !errors.Is(err, ErrNotFound) {
		t.Fatalf("PersistSampleAndTouch(missing) = %v, want ErrNotFound", err)
	}

	got, err := st.GetNode(ctx, "node-tx")
	if err != nil {
		t.Fatalf("GetNode: %v", err)
	}
	if got.Host.Hostname != "de-01" || got.Host.AgentVersion != "2.0.0" || got.LastSeenAt != now-10 {
		t.Fatalf("unexpected node host/seen after PersistSampleAndTouch: %+v", got)
	}

	pts, err := st.QueryMetrics(ctx, "node-tx", "1h", now)
	if err != nil {
		t.Fatalf("QueryMetrics: %v", err)
	}
	if len(pts) != 1 || pts[0].LatencyMs != 40 {
		t.Fatalf("expected 1 bucket with avg latency_ms=40, got %+v", pts)
	}

	// Alert events CRUD & pruning.
	id1, err := st.InsertAlertEvent(ctx, protocol.AlertEvent{
		NodeID:    "node-tx",
		NodeName:  "Hetzner-DE",
		Kind:      "cpu",
		Severity:  "critical",
		Message:   "CPU >= 90%",
		Resolved:  false,
		CreatedAt: now - 1000,
	})
	if err != nil || id1 <= 0 {
		t.Fatalf("InsertAlertEvent 1: id=%d err=%v", id1, err)
	}
	id2, err := st.InsertAlertEvent(ctx, protocol.AlertEvent{
		NodeID:    "node-tx",
		NodeName:  "Hetzner-DE",
		Kind:      "cpu",
		Severity:  "info",
		Message:   "CPU recovered",
		Resolved:  true,
		CreatedAt: now - 10,
	})
	if err != nil || id2 <= id1 {
		t.Fatalf("InsertAlertEvent 2: id=%d err=%v", id2, err)
	}

	events, err := st.ListAlertEvents(ctx, 10)
	if err != nil {
		t.Fatalf("ListAlertEvents: %v", err)
	}
	if len(events) != 2 || events[0].ID != id2 || !events[0].Resolved || events[1].ID != id1 || events[1].Resolved {
		t.Fatalf("unexpected ListAlertEvents: %+v", events)
	}

	prunedAlerts, err := st.PruneAlertEventsOlderThan(ctx, now-500)
	if err != nil {
		t.Fatalf("PruneAlertEventsOlderThan: %v", err)
	}
	if prunedAlerts != 1 {
		t.Fatalf("PruneAlertEventsOlderThan = %d, want 1", prunedAlerts)
	}

	if err := st.CheckpointWAL(ctx); err != nil {
		t.Fatalf("CheckpointWAL: %v", err)
	}
}

func TestStore_BatchedPruneMetrics(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	const now = int64(1765713600)

	if _, err := st.CreateNode(ctx, "node-batch", "BatchNode", "sg", "", "hash-batch", now-10*86400); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	// Insert 5,500 old rows (> 5,000 batch limit) and 10 recent rows in one transaction.
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO metric_samples (node_id, ts, cpu_percent, mem_used_bytes, swap_used_bytes, disk_used_bytes, load_1, net_rx_bps, net_tx_bps, latency_ms) VALUES (?, ?, 10, 100, 0, 1000, 0.1, 10, 20, 5)`)
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	const oldCount = 5500
	const keepCount = 10
	cutoff := now - 7*86400
	for i := 0; i < oldCount; i++ {
		if _, err := stmt.ExecContext(ctx, "node-batch", cutoff-int64(i+1)); err != nil {
			t.Fatalf("insert old row %d: %v", i, err)
		}
	}
	for i := 0; i < keepCount; i++ {
		if _, err := stmt.ExecContext(ctx, "node-batch", cutoff+int64(i)); err != nil {
			t.Fatalf("insert keep row %d: %v", i, err)
		}
	}
	if err := stmt.Close(); err != nil {
		t.Fatalf("stmt.Close: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("tx.Commit: %v", err)
	}

	deleted, err := st.PruneMetricsOlderThan(ctx, cutoff)
	if err != nil {
		t.Fatalf("PruneMetricsOlderThan: %v", err)
	}
	if deleted != oldCount {
		t.Fatalf("PruneMetricsOlderThan deleted %d, want %d", deleted, oldCount)
	}

	var remaining int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM metric_samples WHERE node_id = ?`, "node-batch").Scan(&remaining); err != nil {
		t.Fatalf("count remaining: %v", err)
	}
	if remaining != keepCount {
		t.Fatalf("remaining = %d, want %d", remaining, keepCount)
	}
}

func TestStore_NodeUptime24h(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	// Aligned to 300s boundary.
	const now = int64(1765713600)

	if _, err := st.CreateNode(ctx, "node-up", "UptimeNode", "sg", "", "hash-up", now-2*86400); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	// 1) No samples -> hasData = false.
	pct, hasData, err := st.NodeUptime24h(ctx, "node-up", now)
	if err != nil {
		t.Fatalf("NodeUptime24h(empty): %v", err)
	}
	if hasData || pct != 0 {
		t.Fatalf("expected (0, false), got (%v, %v)", pct, hasData)
	}

	// 2) Sample older than 24h -> still hasData = false.
	if err := st.InsertSample(ctx, "node-up", now-86400-1, protocol.Metrics{CPUPercent: 10}); err != nil {
		t.Fatalf("InsertSample old: %v", err)
	}
	pct, hasData, err = st.NodeUptime24h(ctx, "node-up", now)
	if err != nil {
		t.Fatalf("NodeUptime24h(old only): %v", err)
	}
	if hasData || pct != 0 {
		t.Fatalf("expected (0, false) for old-only sample, got (%v, %v)", pct, hasData)
	}

	// 3) Insert 144 distinct 5-minute buckets (50% of 288) plus a duplicate in bucket 0.
	for i := 0; i < 144; i++ {
		ts := now - 86400 + int64(i)*300 + 10
		if err := st.InsertSample(ctx, "node-up", ts, protocol.Metrics{CPUPercent: 10}); err != nil {
			t.Fatalf("InsertSample bucket %d: %v", i, err)
		}
	}
	// Duplicate sample in first bucket should not increase bucket count.
	if err := st.InsertSample(ctx, "node-up", now-86400+20, protocol.Metrics{CPUPercent: 15}); err != nil {
		t.Fatalf("InsertSample dup: %v", err)
	}
	pct, hasData, err = st.NodeUptime24h(ctx, "node-up", now)
	if err != nil {
		t.Fatalf("NodeUptime24h(50%%): %v", err)
	}
	if !hasData || pct != 50.0 {
		t.Fatalf("expected (50.0, true), got (%v, %v)", pct, hasData)
	}

	// 4) Fill remaining 144 buckets -> 100%.
	for i := 144; i < 288; i++ {
		ts := now - 86400 + int64(i)*300 + 10
		if err := st.InsertSample(ctx, "node-up", ts, protocol.Metrics{CPUPercent: 10}); err != nil {
			t.Fatalf("InsertSample bucket %d: %v", i, err)
		}
	}
	// Even with an extra sample at exact `now` (unaligned boundary), result is capped at 100%.
	if err := st.InsertSample(ctx, "node-up", now, protocol.Metrics{CPUPercent: 10}); err != nil {
		t.Fatalf("InsertSample at now: %v", err)
	}
	pct, hasData, err = st.NodeUptime24h(ctx, "node-up", now)
	if err != nil {
		t.Fatalf("NodeUptime24h(100%%): %v", err)
	}
	if !hasData || pct != 100.0 {
		t.Fatalf("expected (100.0, true), got (%v, %v)", pct, hasData)
	}
}
