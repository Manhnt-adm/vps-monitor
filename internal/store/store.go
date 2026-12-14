package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

var (
	// ErrNotFound is returned when a requested record does not exist.
	ErrNotFound = errors.New("store: not found")
	// ErrInvalidRange is returned when QueryMetrics receives an unsupported range string.
	ErrInvalidRange = errors.New("store: invalid range")
)

// Store wraps the SQLite database handle for vps-master persistence.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) the SQLite database at dbPath, configures WAL pragmas,
// restricts max open connections to 1, and runs schema migrations.
func Open(dbPath string) (*Store, error) {
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create db directory: %w", err)
			}
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// Single writer connection avoids SQLITE_BUSY contention on 1-core VPS nodes.
	db.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA synchronous = NORMAL;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA foreign_keys = ON;",
		"PRAGMA cache_size = -4000;",
		"PRAGMA journal_size_limit = 67108864;",
		"PRAGMA auto_vacuum = INCREMENTAL;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("apply pragma %q: %w", p, err)
		}
	}

	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate schema: %w", err)
	}

	return &Store{db: db}, nil
}

// Close closes the underlying SQLite database connection.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// CheckpointWAL truncates the SQLite WAL file to reclaim disk space after pruning.
func (s *Store) CheckpointWAL(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE);`)
	return err
}

func migrate(db *sql.DB) error {
	const schema = `
CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS nodes (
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

CREATE TABLE IF NOT EXISTS metric_samples (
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

CREATE INDEX IF NOT EXISTS idx_metric_samples_ts ON metric_samples(ts);

CREATE TABLE IF NOT EXISTS alert_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	node_name TEXT NOT NULL,
	kind TEXT NOT NULL,
	severity TEXT NOT NULL,
	message TEXT NOT NULL,
	resolved INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_alert_events_created_at ON alert_events(created_at DESC);
`
	if _, err := db.Exec(schema); err != nil {
		return err
	}

	nodeAdditions := []struct {
		col string
		ddl string
	}{
		{"accent_color", "TEXT NOT NULL DEFAULT 'emerald'"},
		{"provider", "TEXT NOT NULL DEFAULT ''"},
		{"price", "REAL NOT NULL DEFAULT 0"},
		{"currency", "TEXT NOT NULL DEFAULT ''"},
		{"billing_cycle", "TEXT NOT NULL DEFAULT ''"},
		{"expires_at", "INTEGER NOT NULL DEFAULT 0"},
		{"notes", "TEXT NOT NULL DEFAULT ''"},
	}
	for _, add := range nodeAdditions {
		if err := ensureColumn(db, "nodes", add.col, add.ddl); err != nil {
			return err
		}
	}

	if err := ensureColumn(db, "metric_samples", "latency_ms", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}

	return nil
}

func ensureColumn(db *sql.DB, table, column, ddlType string) error {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return fmt.Errorf("inspect %s columns: %w", table, err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid     int
			name    string
			typ     string
			notnull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			return fmt.Errorf("scan %s table_info: %w", table, err)
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate %s table_info: %w", table, err)
	}

	if _, err := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, ddlType)); err != nil {
		return fmt.Errorf("add column %s.%s: %w", table, column, err)
	}
	return nil
}
