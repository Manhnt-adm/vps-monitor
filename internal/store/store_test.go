package store

import (
	"context"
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
