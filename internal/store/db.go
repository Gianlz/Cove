package store

import (
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"time"

	"cove/internal/logging"

	_ "modernc.org/sqlite"
)

type DB struct {
	*sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS friends (
	user_id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	addr TEXT NOT NULL DEFAULT '',
	online INTEGER NOT NULL DEFAULT 0,
	pubkey TEXT NOT NULL DEFAULT '',
	addrs TEXT NOT NULL DEFAULT '[]',
	addrs_seq INTEGER NOT NULL DEFAULT 0
);
-- per-peer backfill cursor: highest message id received via that peer
CREATE TABLE IF NOT EXISTS cursors (
	peer_id TEXT PRIMARY KEY,
	cursor TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS sync_positions (
	peer_id TEXT PRIMARY KEY,
	position INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS channels (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	kind TEXT NOT NULL DEFAULT 'text'
);
CREATE TABLE IF NOT EXISTS messages (
	id TEXT PRIMARY KEY,
	channel_id TEXT NOT NULL,
	sender_id TEXT NOT NULL,
	sender_name TEXT NOT NULL,
	kind TEXT NOT NULL DEFAULT 'text',
	body TEXT NOT NULL DEFAULT '',
	blob_id TEXT,
	blob_name TEXT,
	blob_size INTEGER,
	blob_mime TEXT,
	blob_origin TEXT,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_messages_channel ON messages(channel_id, id);
CREATE INDEX IF NOT EXISTS idx_messages_id ON messages(id);
`

func Open(path string) (*DB, error) {
	db, err := openFresh(path)
	if err != nil {
		return nil, err
	}
	ok, err := schemaCompatible(db.DB)
	if err == nil && !ok {
		// Pre-rewrite database (messages.user_id, INTEGER ids, croc
		// transfers…). CREATE TABLE IF NOT EXISTS keeps the old tables and
		// every new query fails, so move the whole thing aside and start
		// clean. Nothing is deleted.
		db.Close()
		aside, qerr := quarantineDB(path)
		if qerr != nil {
			return nil, fmt.Errorf("database incompatible and could not be moved aside: %w", qerr)
		}
		slog.Warn("database uses an older schema; moved aside, starting fresh", "component", "store", "path", path, "moved_to", aside)
		logging.Audit("db.quarantined", logging.OK, "path", path, "moved_to", aside)
		if db, err = openFresh(path); err != nil {
			return nil, err
		}
	}
	return db, nil
}

func openFresh(path string) (*DB, error) {
	sqlDB, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	if _, err := sqlDB.Exec(schema); err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	if err := migrateFriends(sqlDB); err != nil {
		return nil, fmt.Errorf("migrate friends: %w", err)
	}
	return &DB{sqlDB}, nil
}

// migrateFriends adds the columns introduced after the original friends
// table (pubkey, addrs, addrs_seq). Idempotent: missing columns only.
func migrateFriends(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(friends)`)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		have[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	adds := []struct{ col, stmt string }{
		{"pubkey", `ALTER TABLE friends ADD COLUMN pubkey TEXT NOT NULL DEFAULT ''`},
		{"addrs", `ALTER TABLE friends ADD COLUMN addrs TEXT NOT NULL DEFAULT '[]'`},
		{"addrs_seq", `ALTER TABLE friends ADD COLUMN addrs_seq INTEGER NOT NULL DEFAULT 0`},
	}
	for _, a := range adds {
		if have[a.col] {
			continue
		}
		if _, err := db.Exec(a.stmt); err != nil {
			return err
		}
	}
	return nil
}

// schemaCompatible: a messages table without sender_id belongs to the old
// architecture. No messages table at all means a fresh data dir.
func schemaCompatible(db *sql.DB) (bool, error) {
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='messages'`).Scan(&n); err != nil {
		return false, err
	}
	if n == 0 {
		return true, nil
	}
	rows, err := db.Query(`PRAGMA table_info(messages)`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == "sender_id" {
			return true, nil
		}
	}
	return false, rows.Err()
}

// quarantineDB renames the db (and its WAL/SHM sidecars) with an .old-<ts>
// suffix so the next open starts a clean database.
func quarantineDB(path string) (string, error) {
	aside := fmt.Sprintf("%s.old-%d", path, time.Now().Unix())
	for _, suffix := range []string{"", "-wal", "-shm"} {
		src := path + suffix
		if _, err := os.Stat(src); err == nil {
			if err := os.Rename(src, aside+suffix); err != nil {
				return aside, err
			}
		}
	}
	return aside, nil
}

// ---- meta / identity ----

func (d *DB) MetaGet(key string) string {
	var v string
	err := d.QueryRow(`SELECT value FROM meta WHERE key=?`, key).Scan(&v)
	if err != nil {
		return ""
	}
	return v
}

func (d *DB) MetaSet(key, value string) error {
	_, err := d.Exec(`INSERT INTO meta(key, value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (d *DB) MetaGetOrSet(key, value string) (string, error) {
	cur := d.MetaGet(key)
	if cur != "" {
		return cur, nil
	}
	if err := d.MetaSet(key, value); err != nil {
		return "", err
	}
	return value, nil
}
