package store

import (
	"context"

	"github.com/martin/vps-monitor/internal/protocol"
)

// InsertAlertEvent persists a new alert event and returns its generated row ID.
func (s *Store) InsertAlertEvent(ctx context.Context, ev protocol.AlertEvent) (int64, error) {
	resolvedInt := 0
	if ev.Resolved {
		resolvedInt = 1
	}
	res, err := s.db.ExecContext(
		ctx,
		`INSERT INTO alert_events (node_id, node_name, kind, severity, message, resolved, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ev.NodeID, ev.NodeName, ev.Kind, ev.Severity, ev.Message, resolvedInt, ev.CreatedAt,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListAlertEvents returns up to limit most recent alert events ordered newest-first.
func (s *Store) ListAlertEvents(ctx context.Context, limit int) ([]protocol.AlertEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, node_id, node_name, kind, severity, message, resolved, created_at
		 FROM alert_events
		 ORDER BY created_at DESC, id DESC
		 LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	events := make([]protocol.AlertEvent, 0)
	for rows.Next() {
		var ev protocol.AlertEvent
		var resolvedInt int
		if err := rows.Scan(
			&ev.ID,
			&ev.NodeID,
			&ev.NodeName,
			&ev.Kind,
			&ev.Severity,
			&ev.Message,
			&resolvedInt,
			&ev.CreatedAt,
		); err != nil {
			return nil, err
		}
		ev.Resolved = resolvedInt != 0
		events = append(events, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return events, nil
}

// PruneAlertEventsOlderThan deletes alert events strictly older than cutoffUnix and returns the deleted row count.
func (s *Store) PruneAlertEventsOlderThan(ctx context.Context, cutoffUnix int64) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM alert_events WHERE created_at < ?`, cutoffUnix)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
