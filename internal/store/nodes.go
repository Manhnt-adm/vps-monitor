package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/martin/vps-monitor/internal/protocol"
)

// NodeMeta holds mutable user-configured metadata and billing fields for a node.
type NodeMeta struct {
	Name         string
	Region       string
	Tags         string
	AccentColor  string
	Provider     string
	Price        float64
	Currency     string
	BillingCycle string
	ExpiresAt    int64
	Notes        string
}

// NodeRecord represents a persisted monitored node and its static host metadata.
type NodeRecord struct {
	ID           string
	Name         string
	Region       string
	Tags         string
	TokenHash    string
	AccentColor  string
	Provider     string
	Price        float64
	Currency     string
	BillingCycle string
	ExpiresAt    int64
	Notes        string
	Host         protocol.HostInfo
	LastSeenAt   int64
	CreatedAt    int64
}

const nodeSelectColumns = `
	id, name, region, tags, token_hash,
	accent_color, provider, price, currency, billing_cycle, expires_at, notes,
	os, arch, hostname, cpu_cores, mem_total_bytes, swap_total_bytes, disk_total_bytes, agent_version,
	last_seen_at, created_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanNodeRecord(row rowScanner) (NodeRecord, error) {
	var rec NodeRecord
	err := row.Scan(
		&rec.ID,
		&rec.Name,
		&rec.Region,
		&rec.Tags,
		&rec.TokenHash,
		&rec.AccentColor,
		&rec.Provider,
		&rec.Price,
		&rec.Currency,
		&rec.BillingCycle,
		&rec.ExpiresAt,
		&rec.Notes,
		&rec.Host.OS,
		&rec.Host.Arch,
		&rec.Host.Hostname,
		&rec.Host.CPUCores,
		&rec.Host.MemTotalBytes,
		&rec.Host.SwapTotalBytes,
		&rec.Host.DiskTotalBytes,
		&rec.Host.AgentVersion,
		&rec.LastSeenAt,
		&rec.CreatedAt,
	)
	return rec, err
}

// CreateNode inserts a new node record with its initial SHA-256 token hash.
func (s *Store) CreateNode(ctx context.Context, id, name, region, tags, tokenHash string, now int64) (NodeRecord, error) {
	return s.CreateNodeWithMeta(ctx, id, NodeMeta{
		Name:   name,
		Region: region,
		Tags:   tags,
	}, tokenHash, now)
}

// CreateNodeWithMeta inserts a new node record with full metadata, billing info, and initial SHA-256 token hash.
func (s *Store) CreateNodeWithMeta(ctx context.Context, id string, meta NodeMeta, tokenHash string, now int64) (NodeRecord, error) {
	accent := meta.AccentColor
	if accent == "" {
		accent = "emerald"
	}
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO nodes (
			id, name, region, tags, token_hash,
			accent_color, provider, price, currency, billing_cycle, expires_at, notes,
			created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, meta.Name, meta.Region, meta.Tags, tokenHash,
		accent, meta.Provider, meta.Price, meta.Currency, meta.BillingCycle, meta.ExpiresAt, meta.Notes,
		now,
	)
	if err != nil {
		return NodeRecord{}, err
	}
	return s.GetNode(ctx, id)
}

// ListNodes returns all registered nodes ordered by creation time and ID.
func (s *Store) ListNodes(ctx context.Context) ([]NodeRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+nodeSelectColumns+` FROM nodes ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	nodes := make([]NodeRecord, 0)
	for rows.Next() {
		rec, err := scanNodeRecord(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return nodes, nil
}

// GetNode fetches a single node by ID, returning ErrNotFound when missing.
func (s *Store) GetNode(ctx context.Context, id string) (NodeRecord, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+nodeSelectColumns+` FROM nodes WHERE id = ?`, id)
	rec, err := scanNodeRecord(row)
	if errors.Is(err, sql.ErrNoRows) {
		return NodeRecord{}, ErrNotFound
	}
	return rec, err
}

// GetNodeByTokenHash fetches a single node by its SHA-256 token hash, returning ErrNotFound when missing.
func (s *Store) GetNodeByTokenHash(ctx context.Context, tokenHash string) (NodeRecord, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+nodeSelectColumns+` FROM nodes WHERE token_hash = ?`, tokenHash)
	rec, err := scanNodeRecord(row)
	if errors.Is(err, sql.ErrNoRows) {
		return NodeRecord{}, ErrNotFound
	}
	return rec, err
}

// UpdateNode updates a node's mutable metadata (name, region, tags).
func (s *Store) UpdateNode(ctx context.Context, id, name, region, tags string) (NodeRecord, error) {
	res, err := s.db.ExecContext(
		ctx,
		`UPDATE nodes SET name = ?, region = ?, tags = ? WHERE id = ?`,
		name, region, tags, id,
	)
	if err != nil {
		return NodeRecord{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return NodeRecord{}, err
	}
	if affected == 0 {
		return NodeRecord{}, ErrNotFound
	}
	return s.GetNode(ctx, id)
}

// UpdateNodeWithMeta updates a node's mutable metadata and billing fields.
func (s *Store) UpdateNodeWithMeta(ctx context.Context, id string, meta NodeMeta) (NodeRecord, error) {
	accent := meta.AccentColor
	if accent == "" {
		accent = "emerald"
	}
	res, err := s.db.ExecContext(
		ctx,
		`UPDATE nodes
		 SET name = ?, region = ?, tags = ?,
		     accent_color = ?, provider = ?, price = ?, currency = ?,
		     billing_cycle = ?, expires_at = ?, notes = ?
		 WHERE id = ?`,
		meta.Name, meta.Region, meta.Tags,
		accent, meta.Provider, meta.Price, meta.Currency,
		meta.BillingCycle, meta.ExpiresAt, meta.Notes,
		id,
	)
	if err != nil {
		return NodeRecord{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return NodeRecord{}, err
	}
	if affected == 0 {
		return NodeRecord{}, ErrNotFound
	}
	return s.GetNode(ctx, id)
}

// RotateNodeToken replaces the stored SHA-256 token hash for a node.
func (s *Store) RotateNodeToken(ctx context.Context, id, newTokenHash string) error {
	res, err := s.db.ExecContext(
		ctx,
		`UPDATE nodes SET token_hash = ? WHERE id = ?`,
		newTokenHash, id,
	)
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
	return nil
}

// DeleteNode deletes a node and cascades deletion to its metric_samples rows.
func (s *Store) DeleteNode(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, id)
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
	return nil
}

// UpdateNodeHostAndSeen updates last_seen_at and, when host is non-nil, static host metadata.
func (s *Store) UpdateNodeHostAndSeen(ctx context.Context, id string, host *protocol.HostInfo, lastSeen int64) error {
	var (
		res sql.Result
		err error
	)
	if host != nil {
		res, err = s.db.ExecContext(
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
			lastSeen,
			id,
		)
	} else {
		res, err = s.db.ExecContext(
			ctx,
			`UPDATE nodes SET last_seen_at = ? WHERE id = ?`,
			lastSeen, id,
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
	return nil
}
