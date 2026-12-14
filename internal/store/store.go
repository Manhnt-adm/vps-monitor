package store

import (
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
`
	_, err := db.Exec(schema)
	return err
}
