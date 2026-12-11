package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type DB struct {
	*sql.DB
}

type Friend struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Addr   string `json:"addr"`
	Online bool   `json:"online"` // running the cove app right now
	// Tailnet is not stored: the API fills it from live `tailscale status`
	// (device reachable on the tailnet, cove app maybe closed).
	Tailnet bool `json:"tailnet"`
}

type Channel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"` // text | dm
}

type BlobInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	MIME   string `json:"mime"`
	Origin string `json:"origin"` // announce address of the node that holds the bytes
}

type Message struct {
	ID         string    `json:"id"`
	ChannelID  string    `json:"channel_id"`
	SenderID   string    `json:"sender_id"`
	SenderName string    `json:"sender_name"`
	Kind       string    `json:"kind"` // text | image | file
	Body       string    `json:"body"`
	CreatedAt  int64     `json:"created_at"`
	Blob       *BlobInfo `json:"blob,omitempty"`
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
	online INTEGER NOT NULL DEFAULT 0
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

func openDB(path string) (*DB, error) {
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
		log.Printf("cove: %s uses an older schema — moved to %s, starting with a fresh database", path, aside)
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
	return &DB{sqlDB}, nil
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

func (d *DB) metaGet(key string) string {
	var v string
	err := d.QueryRow(`SELECT value FROM meta WHERE key=?`, key).Scan(&v)
	if err != nil {
		return ""
	}
	return v
}

func (d *DB) metaSet(key, value string) error {
	_, err := d.Exec(`INSERT INTO meta(key, value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (d *DB) metaGetOrSet(key, value string) (string, error) {
	cur := d.metaGet(key)
	if cur != "" {
		return cur, nil
	}
	if err := d.metaSet(key, value); err != nil {
		return "", err
	}
	return value, nil
}

// ---- friends ----

func (d *DB) addFriend(f Friend) error {
	_, err := d.Exec(`INSERT INTO friends(user_id, name, addr, online) VALUES(?,?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET name=excluded.name, addr=excluded.addr`,
		f.ID, f.Name, f.Addr, 0)
	return err
}

func (d *DB) removeFriend(id string) error {
	_, err := d.Exec(`DELETE FROM friends WHERE user_id=?`, id)
	return err
}

func (d *DB) forgetFriend(id string) error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO meta(key, value) VALUES(?, '1') ON CONFLICT(key) DO NOTHING`, "removed_peer:"+id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM friends WHERE user_id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) friendByID(id string) (*Friend, error) {
	f := &Friend{}
	var online int
	err := d.QueryRow(`SELECT user_id, name, addr, online FROM friends WHERE user_id=?`, id).
		Scan(&f.ID, &f.Name, &f.Addr, &online)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f.Online = online != 0
	return f, nil
}

func (d *DB) listFriends() ([]Friend, error) {
	rows, err := d.Query(`SELECT user_id, name, addr, online FROM friends ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Friend{}
	for rows.Next() {
		var f Friend
		var online int
		if err := rows.Scan(&f.ID, &f.Name, &f.Addr, &online); err != nil {
			return nil, err
		}
		f.Online = online != 0
		out = append(out, f)
	}
	return out, rows.Err()
}

func (d *DB) setFriendOnline(id string, online bool) error {
	v := 0
	if online {
		v = 1
	}
	_, err := d.Exec(`UPDATE friends SET online=? WHERE user_id=?`, v, id)
	return err
}

// ---- sync cursors ----

func (d *DB) getCursor(peerID string) string {
	var c string
	err := d.QueryRow(`SELECT cursor FROM cursors WHERE peer_id=?`, peerID).Scan(&c)
	if err != nil {
		return ""
	}
	return c
}

func (d *DB) setCursor(peerID, cursor string) {
	d.Exec(`INSERT INTO cursors(peer_id, cursor) VALUES(?,?)
		ON CONFLICT(peer_id) DO UPDATE SET cursor=max(cursor, excluded.cursor)`, peerID, cursor)
}

func (d *DB) syncPosition(peerID string) *int64 {
	var position int64
	d.QueryRow(`SELECT position FROM sync_positions WHERE peer_id=?`, peerID).Scan(&position)
	return &position
}

func (d *DB) saveSyncPosition(peerID string, position int64) error {
	_, err := d.Exec(`INSERT INTO sync_positions(peer_id, position) VALUES(?,?)
		ON CONFLICT(peer_id) DO UPDATE SET position=max(position, excluded.position)`, peerID, position)
	return err
}

// ---- channels ----

// dmChannelID is deterministic: both nodes derive the same id from the pair,
// so a DM created on either node lands on the same row everywhere.
func dmChannelID(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return "dm:" + a + ":" + b
}

// dmPair parses a dm channel id; ok=false for non-DM ids.
func dmPair(chID string) (a, b string, ok bool) {
	parts := strings.Split(chID, ":")
	if len(parts) != 3 || parts[0] != "dm" {
		return "", "", false
	}
	return parts[1], parts[2], true
}

func (d *DB) insertChannel(ch Channel) error {
	_, err := d.storeChannel(ch)
	return err
}

func (d *DB) storeChannel(ch Channel) (bool, error) {
	res, err := d.Exec(`INSERT INTO channels(id, name, kind) VALUES(?,?,?) ON CONFLICT(id) DO NOTHING`,
		ch.ID, ch.Name, ch.Kind)
	if err != nil {
		return false, err
	}
	count, err := res.RowsAffected()
	return count != 0, err
}

func (d *DB) channelByID(id string) (*Channel, error) {
	c := &Channel{}
	err := d.QueryRow(`SELECT id, name, kind FROM channels WHERE id=?`, id).Scan(&c.ID, &c.Name, &c.Kind)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (d *DB) listChannels() ([]Channel, error) {
	rows, err := d.Query(`SELECT id, name, kind FROM channels ORDER BY kind DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Channel{}
	for rows.Next() {
		var c Channel
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// getOrCreateDM derives the deterministic DM channel for a pair. The name is
// the display name of the *other* member from this node's perspective; the
// losing side's row keeps whatever name it first learned (names are cosmetic —
// the id is what matters for dedupe).
func (d *DB) getOrCreateDM(myID, myName, theirID, theirName string) (Channel, error) {
	ch := Channel{ID: dmChannelID(myID, theirID), Name: theirName, Kind: "dm"}
	if err := d.insertChannel(ch); err != nil {
		return Channel{}, err
	}
	return ch, nil
}

// ---- messages ----

// insertMessage stores a message, ignoring duplicates (id is the dedupe key).
// Returns true if the row was newly inserted.
func (d *DB) insertMessage(m Message) (bool, error) {
	var blobID, blobName, blobMIME, blobOrigin any
	var blobSize any
	if m.Blob != nil {
		blobID, blobName = m.Blob.ID, m.Blob.Name
		blobSize, blobMIME, blobOrigin = m.Blob.Size, m.Blob.MIME, m.Blob.Origin
	}
	res, err := d.Exec(`INSERT OR IGNORE INTO messages
		(id, channel_id, sender_id, sender_name, kind, body, blob_id, blob_name, blob_size, blob_mime, blob_origin, created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.ID, m.ChannelID, m.SenderID, m.SenderName, m.Kind, m.Body,
		blobID, blobName, blobSize, blobMIME, blobOrigin, m.CreatedAt)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func scanMessage(row interface {
	Scan(...any) error
}, prefix ...any) (Message, error) {
	var (
		m                                      Message
		blobID, blobName, blobMIME, blobOrigin sql.NullString
		blobSize                               sql.NullInt64
	)
	err := row.Scan(append(prefix, &m.ID, &m.ChannelID, &m.SenderID, &m.SenderName, &m.Kind, &m.Body, &m.CreatedAt,
		&blobID, &blobName, &blobSize, &blobMIME, &blobOrigin)...)
	if err != nil {
		return Message{}, err
	}
	if blobID.Valid {
		m.Blob = &BlobInfo{ID: blobID.String, Name: blobName.String, Size: blobSize.Int64, MIME: blobMIME.String, Origin: blobOrigin.String}
	}
	return m, nil
}

const messageCols = `id, channel_id, sender_id, sender_name, kind, body, created_at,
	blob_id, blob_name, blob_size, blob_mime, blob_origin`

func (d *DB) messageByID(id string) (*Message, error) {
	m, err := scanMessage(d.QueryRow(`SELECT `+messageCols+` FROM messages WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// messagesAfter returns messages with id > afterID in id order — the backfill
// stream. UUIDv7 ids sort chronologically as strings.
func (d *DB) messagesAfter(afterID string, limit int) ([]Message, error) {
	rows, err := d.Query(`SELECT `+messageCols+` FROM messages WHERE id > ? ORDER BY id ASC LIMIT ?`, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// The messages table is append-only. Row order reflects when this node
// learned a message, even when its UUID predates the last sync.
func (d *DB) messagesSince(position int64, limit int) ([]Message, int64, error) {
	rows, err := d.Query(`SELECT rowid, `+messageCols+` FROM messages WHERE rowid > ? ORDER BY rowid LIMIT ?`, position, limit)
	if err != nil {
		return nil, position, err
	}
	defer rows.Close()
	var messages []Message
	for rows.Next() {
		m, err := scanMessage(rows, &position)
		if err != nil {
			return nil, position, err
		}
		messages = append(messages, m)
	}
	return messages, position, rows.Err()
}

func (d *DB) listMessages(channelID, beforeID string, limit int) ([]Message, error) {
	q := `SELECT ` + messageCols + ` FROM messages WHERE channel_id = ?`
	args := []any{channelID}
	if beforeID != "" {
		q += ` AND id < ?`
		args = append(args, beforeID)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}
