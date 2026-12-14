package store

import (
	"context"
	"database/sql"

	"github.com/martin/vps-monitor/internal/protocol"
)

type rangeSpec struct {
	windowSec int64
	bucketSec int64
}

var rangeSpecs = map[string]rangeSpec{
	"1h":  {windowSec: 3600, bucketSec: 30},
	"24h": {windowSec: 86400, bucketSec: 720},
	"7d":  {windowSec: 604800, bucketSec: 5040},
}

// InsertSample persists a single metric sample for a node, upserting on (node_id, ts).
func (s *Store) InsertSample(ctx context.Context, nodeID string, ts int64, m protocol.Metrics) error {
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO metric_samples (
			node_id, ts, cpu_percent, mem_used_bytes, swap_used_bytes,
			disk_used_bytes, load_1, net_rx_bps, net_tx_bps, latency_ms
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
		ON CONFLICT(node_id, ts) DO UPDATE SET
			cpu_percent = excluded.cpu_percent,
			mem_used_bytes = excluded.mem_used_bytes,
			swap_used_bytes = excluded.swap_used_bytes,
			disk_used_bytes = excluded.disk_used_bytes,
			load_1 = excluded.load_1,
			net_rx_bps = excluded.net_rx_bps,
			net_tx_bps = excluded.net_tx_bps,
			latency_ms = excluded.latency_ms`,
		nodeID,
		ts,
		m.CPUPercent,
		m.MemUsedBytes,
		m.SwapUsedBytes,
		m.DiskUsedBytes,
		m.Load1,
		m.NetRxBps,
		m.NetTxBps,
	)
	return err
}

// PersistSampleAndTouch atomically persists a metric sample (including WebSocket RTT latency)
// and updates the node's last_seen_at (and static host metadata when host is non-nil) in a single transaction.
func (s *Store) PersistSampleAndTouch(ctx context.Context, nodeID string, host *protocol.HostInfo, ts int64, m protocol.Metrics, latencyMs int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var res sql.Result
	if host != nil {
		res, err = tx.ExecContext(
			ctx,
			`UPDATE nodes
			 SET os = ?, arch = ?, hostname = ?, cpu_cores = ?,
			     mem_total_bytes = ?, swap_total_bytes = ?, disk_total_bytes = ?,
			     agent_version = ?, last_seen_at = ?
			 WHERE id = ?`,
			host.OS,
			host.Arch,
			host.Hostname,
			host.CPUCores,
			host.MemTotalBytes,
			host.SwapTotalBytes,
			host.DiskTotalBytes,
			host.AgentVersion,
			ts,
			nodeID,
		)
	} else {
		res, err = tx.ExecContext(
			ctx,
			`UPDATE nodes SET last_seen_at = ? WHERE id = ?`,
			ts, nodeID,
		)
	}
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO metric_samples (
			node_id, ts, cpu_percent, mem_used_bytes, swap_used_bytes,
			disk_used_bytes, load_1, net_rx_bps, net_tx_bps, latency_ms
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(node_id, ts) DO UPDATE SET
			cpu_percent = excluded.cpu_percent,
			mem_used_bytes = excluded.mem_used_bytes,
			swap_used_bytes = excluded.swap_used_bytes,
			disk_used_bytes = excluded.disk_used_bytes,
			load_1 = excluded.load_1,
			net_rx_bps = excluded.net_rx_bps,
			net_tx_bps = excluded.net_tx_bps,
			latency_ms = excluded.latency_ms`,
		nodeID,
		ts,
		m.CPUPercent,
		m.MemUsedBytes,
		m.SwapUsedBytes,
		m.DiskUsedBytes,
		m.Load1,
		m.NetRxBps,
		m.NetTxBps,
		latencyMs,
	); err != nil {
		return err
	}

	return tx.Commit()
}

// QueryMetrics returns downsampled historical metric points for rangeStr ("1h", "24h", or "7d").
func (s *Store) QueryMetrics(ctx context.Context, nodeID, rangeStr string, now int64) ([]protocol.MetricPoint, error) {
	spec, ok := rangeSpecs[rangeStr]
	if !ok {
		return nil, ErrInvalidRange
	}

	cutoff := now - spec.windowSec
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT
			(ts / ?) * ? AS bucket_ts,
			AVG(cpu_percent),
			MAX(cpu_percent),
			CAST(ROUND(AVG(mem_used_bytes)) AS INTEGER),
			CAST(ROUND(AVG(swap_used_bytes)) AS INTEGER),
			CAST(ROUND(AVG(disk_used_bytes)) AS INTEGER),
			AVG(load_1),
			CAST(ROUND(AVG(net_rx_bps)) AS INTEGER),
			CAST(ROUND(AVG(net_tx_bps)) AS INTEGER),
			CAST(ROUND(AVG(latency_ms)) AS INTEGER)
		FROM metric_samples
		WHERE node_id = ? AND ts >= ? AND ts <= ?
		GROUP BY (ts / ?)
		ORDER BY bucket_ts ASC`,
		spec.bucketSec,
		spec.bucketSec,
		nodeID,
		cutoff,
		now,
		spec.bucketSec,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	points := make([]protocol.MetricPoint, 0)
	for rows.Next() {
		var pt protocol.MetricPoint
		if err := rows.Scan(
			&pt.TS,
			&pt.CPUPercent,
			&pt.CPUMax,
			&pt.MemUsedBytes,
			&pt.SwapUsedBytes,
			&pt.DiskUsedBytes,
			&pt.Load1,
			&pt.NetRxBps,
			&pt.NetTxBps,
			&pt.LatencyMs,
		); err != nil {
			return nil, err
		}
		points = append(points, pt)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return points, nil
}

// PruneMetricsOlderThan deletes metric samples strictly older than cutoffUnix in batches
// of 5000, checkpoints the WAL and runs incremental_vacuum when rows were removed, and returns
// the deleted row count.
func (s *Store) PruneMetricsOlderThan(ctx context.Context, cutoffUnix int64) (int64, error) {
	const batchLimit = 5000
	var totalDeleted int64
	for {
		res, err := s.db.ExecContext(
			ctx,
			`DELETE FROM metric_samples WHERE rowid IN (SELECT rowid FROM metric_samples WHERE ts < ? LIMIT ?)`,
			cutoffUnix,
			batchLimit,
		)
		if err != nil {
			return totalDeleted, err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return totalDeleted, err
		}
		totalDeleted += affected
		if affected < batchLimit {
			break
		}
	}
	if totalDeleted > 0 {
		if err := s.CheckpointWAL(ctx); err != nil {
			return totalDeleted, err
		}
		if _, err := s.db.ExecContext(ctx, `PRAGMA incremental_vacuum(200);`); err != nil {
			return totalDeleted, err
		}
	}
	return totalDeleted, nil
}

// NodeUptime24h computes the percentage of 5-minute buckets in the last 24 hours
// that contain at least one metric sample for nodeID.
// Returns hasData=false when no samples exist in the 24h window.
func (s *Store) NodeUptime24h(ctx context.Context, nodeID string, now int64) (float64, bool, error) {
	const (
		windowSec    = int64(86400)
		bucketSec    = int64(300)
		totalBuckets = 288.0
	)
	cutoff := now - windowSec
	var activeBuckets int64
	err := s.db.QueryRowContext(
		ctx,
		`SELECT COUNT(DISTINCT (ts / ?))
		 FROM metric_samples
		 WHERE node_id = ? AND ts >= ? AND ts <= ?`,
		bucketSec,
		nodeID,
		cutoff,
		now,
	).Scan(&activeBuckets)
	if err != nil {
		return 0, false, err
	}
	if activeBuckets <= 0 {
		return 0, false, nil
	}
	pct := (float64(activeBuckets) / totalBuckets) * 100.0
	if pct > 100.0 {
		pct = 100.0
	}
	return pct, true, nil
}
