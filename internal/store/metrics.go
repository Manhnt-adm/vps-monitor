package store

import (
	"context"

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
			disk_used_bytes, load_1, net_rx_bps, net_tx_bps
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(node_id, ts) DO UPDATE SET
			cpu_percent = excluded.cpu_percent,
			mem_used_bytes = excluded.mem_used_bytes,
			swap_used_bytes = excluded.swap_used_bytes,
			disk_used_bytes = excluded.disk_used_bytes,
			load_1 = excluded.load_1,
			net_rx_bps = excluded.net_rx_bps,
			net_tx_bps = excluded.net_tx_bps`,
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
			CAST(ROUND(AVG(net_tx_bps)) AS INTEGER)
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

// PruneMetricsOlderThan deletes metric samples strictly older than cutoffUnix and returns the deleted row count.
func (s *Store) PruneMetricsOlderThan(ctx context.Context, cutoffUnix int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM metric_samples WHERE ts < ?`, cutoffUnix)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
