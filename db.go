package main

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

type DB struct {
	*sql.DB
}

type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

type Channel struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"` // text | dm
}

type UploadInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	MIME string `json:"mime"`
	URL  string `json:"url"`
}

type TransferInfo struct {
	Code   string `json:"code"`
	Status string `json:"status"` // pending | received | expired | failed
}

type Message struct {
	ID        int64         `json:"id"`
	ChannelID int64         `json:"channel_id"`
	UserID    int64         `json:"user_id"`
	Username  string        `json:"username"`
	Kind      string        `json:"kind"` // text | image | file
	Body      string        `json:"body"`
	CreatedAt int64         `json:"created_at"`
	Upload    *UploadInfo   `json:"upload,omitempty"`
	Transfer  *TransferInfo `json:"transfer,omitempty"`
}

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY,
	username TEXT NOT NULL UNIQUE,
	pass_hash TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
	token TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL,
	expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS channels (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	kind TEXT NOT NULL DEFAULT 'text'
);
CREATE TABLE IF NOT EXISTS channel_members (
	channel_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	PRIMARY KEY (channel_id, user_id)
);
CREATE TABLE IF NOT EXISTS messages (
	id INTEGER PRIMARY KEY,
	channel_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	kind TEXT NOT NULL DEFAULT 'text',
	body TEXT NOT NULL DEFAULT '',
	upload_id TEXT,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_messages_channel ON messages(channel_id, id);
CREATE TABLE IF NOT EXISTS uploads (
	id TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL,
	filename TEXT NOT NULL,
	stored_name TEXT NOT NULL,
	size INTEGER NOT NULL,
	mime TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS transfers (
	upload_id TEXT PRIMARY KEY,
	code TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'pending',
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`

func openDB(path string) (*DB, error) {
	sqlDB, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	if _, err := sqlDB.Exec(schema); err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	return &DB{sqlDB}, nil
}

// expirePendingTransfers marks transfers whose croc process died with a
// previous server run.
func (d *DB) expirePendingTransfers() error {
	_, err := d.Exec(`UPDATE transfers SET status='expired', updated_at=? WHERE status='pending'`, time.Now().UnixMilli())
	return err
}

func (d *DB) createUser(username, passHash string) (User, error) {
	now := time.Now().UnixMilli()
	res, err := d.Exec(`INSERT INTO users(username, pass_hash, created_at) VALUES(?,?,?)`, username, passHash, now)
	if err != nil {
		return User{}, err
	}
	id, _ := res.LastInsertId()
	return User{ID: id, Username: username}, nil
}

func (d *DB) userByName(name string) (*User, error) {
	u := &User{}
	err := d.QueryRow(`SELECT id, username FROM users WHERE username=?`, name).Scan(&u.ID, &u.Username)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return u, err
}

func (d *DB) userByID(id int64) (*User, error) {
	u := &User{}
	err := d.QueryRow(`SELECT id, username FROM users WHERE id=?`, id).Scan(&u.ID, &u.Username)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return u, err
}

func (d *DB) listUsers() ([]User, error) {
	rows, err := d.Query(`SELECT id, username FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Username); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (d *DB) createSession(token string, userID int64, ttl time.Duration) error {
	_, err := d.Exec(`INSERT INTO sessions(token, user_id, expires_at) VALUES(?,?,?)`,
		token, userID, time.Now().Add(ttl).UnixMilli())
	return err
}

func (d *DB) sessionUser(token string) (*User, error) {
	if token == "" {
		return nil, nil
	}
	var userID int64
	var expires int64
	err := d.QueryRow(`SELECT user_id, expires_at FROM sessions WHERE token=?`, token).Scan(&userID, &expires)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if time.Now().UnixMilli() > expires {
		return nil, nil
	}
	return d.userByID(userID)
}

func (d *DB) seedChannel(name string) error {
	_, err := d.Exec(`INSERT INTO channels(name, kind) VALUES(?, 'text') ON CONFLICT(name) DO NOTHING`, name)
	return err
}

func (d *DB) createChannel(name string) (Channel, error) {
	res, err := d.Exec(`INSERT INTO channels(name, kind) VALUES(?, 'text')`, name)
	if err != nil {
		return Channel{}, err
	}
	id, _ := res.LastInsertId()
	return Channel{ID: id, Name: name, Kind: "text"}, nil
}

func (d *DB) channelByID(id int64) (*Channel, error) {
	c := &Channel{}
	err := d.QueryRow(`SELECT id, name, kind FROM channels WHERE id=?`, id).Scan(&c.ID, &c.Name, &c.Kind)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return c, err
}

// channelsForUser returns public text channels plus DM channels the user is in.
func (d *DB) channelsForUser(userID int64) ([]Channel, error) {
	rows, err := d.Query(`
		SELECT id, name, kind FROM channels
		WHERE kind='text'
		   OR id IN (SELECT channel_id FROM channel_members WHERE user_id=?)
		ORDER BY kind DESC, id ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Channel
	for rows.Next() {
		var c Channel
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (d *DB) isChannelMember(chID, userID int64) (bool, error) {
	var n int
	err := d.QueryRow(`SELECT COUNT(*) FROM channel_members WHERE channel_id=? AND user_id=?`, chID, userID).Scan(&n)
	return n > 0, err
}

func (d *DB) channelMemberIDs(chID int64) ([]int64, error) {
	rows, err := d.Query(`SELECT user_id FROM channel_members WHERE channel_id=?`, chID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// dmPartner returns the other member of a DM channel, or nil.
func (d *DB) dmPartner(chID, userID int64) (*User, error) {
	ids, err := d.channelMemberIDs(chID)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if id != userID {
			return d.userByID(id)
		}
	}
	return nil, nil
}

func (d *DB) getOrCreateDM(a, b int64) (Channel, error) {
	tx, err := d.Begin()
	if err != nil {
		return Channel{}, err
	}
	defer tx.Rollback()

	// a DM channel exists only when both users are members of it
	var c Channel
	err = tx.QueryRow(`
		SELECT c.id, c.name, c.kind FROM channels c
		JOIN channel_members m1 ON m1.channel_id = c.id AND m1.user_id = ?
		JOIN channel_members m2 ON m2.channel_id = c.id AND m2.user_id = ?
		WHERE c.kind = 'dm'
		LIMIT 1`, a, b).Scan(&c.ID, &c.Name, &c.Kind)
	if err == nil {
		return c, tx.Commit()
	}
	if err != sql.ErrNoRows {
		return Channel{}, err
	}

	name := fmt.Sprintf("dm-%d-%d", a, b)
	if a > b {
		name = fmt.Sprintf("dm-%d-%d", b, a)
	}
	res, err := tx.Exec(`INSERT INTO channels(name, kind) VALUES(?, 'dm')`, name)
	if err != nil {
		return Channel{}, err
	}
	chID, _ := res.LastInsertId()
	for _, uid := range []int64{a, b} {
		if _, err := tx.Exec(`INSERT INTO channel_members(channel_id, user_id) VALUES(?,?)`, chID, uid); err != nil {
			return Channel{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Channel{}, err
	}
	return Channel{ID: chID, Name: name, Kind: "dm"}, nil
}

func (d *DB) insertUpload(u UploadInfo, userID int64, storedName string) error {
	_, err := d.Exec(`INSERT INTO uploads(id, user_id, filename, stored_name, size, mime, created_at) VALUES(?,?,?,?,?,?,?)`,
		u.ID, userID, u.Name, storedName, u.Size, u.MIME, time.Now().UnixMilli())
	return err
}

func (d *DB) uploadByID(id string) (*UploadInfo, string, error) {
	var u UploadInfo
	var stored string
	err := d.QueryRow(`SELECT id, filename, size, mime, stored_name FROM uploads WHERE id=?`, id).
		Scan(&u.ID, &u.Name, &u.Size, &u.MIME, &stored)
	if err == sql.ErrNoRows {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	u.URL = "/uploads/" + stored
	return &u, stored, nil
}

func (d *DB) uploadOwner(id string) (int64, error) {
	var uid int64
	err := d.QueryRow(`SELECT user_id FROM uploads WHERE id=?`, id).Scan(&uid)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return uid, err
}

func (d *DB) insertMessage(channelID, userID int64, kind, body, uploadID string) (Message, error) {
	res, err := d.Exec(`INSERT INTO messages(channel_id, user_id, kind, body, upload_id, created_at) VALUES(?,?,?,?,?,?)`,
		channelID, userID, kind, body, nullable(uploadID), time.Now().UnixMilli())
	if err != nil {
		return Message{}, err
	}
	id, _ := res.LastInsertId()
	return d.messageByID(id)
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (d *DB) messageByID(id int64) (Message, error) {
	const q = `
		SELECT m.id, m.channel_id, m.user_id, u.username, m.kind, m.body, m.created_at,
		       up.id, up.filename, up.size, up.mime, up.stored_name,
		       t.code, t.status
		FROM messages m
		JOIN users u ON u.id = m.user_id
		LEFT JOIN uploads up ON up.id = m.upload_id
		LEFT JOIN transfers t ON t.upload_id = m.upload_id
		WHERE m.id = ?`
	var (
		m                              Message
		upID, upName, upStored, upMIME sql.NullString
		upSize                         sql.NullInt64
		trCode, trStatus               sql.NullString
	)
	err := d.QueryRow(q, id).Scan(&m.ID, &m.ChannelID, &m.UserID, &m.Username, &m.Kind, &m.Body, &m.CreatedAt,
		&upID, &upName, &upSize, &upMIME, &upStored, &trCode, &trStatus)
	if err != nil {
		return Message{}, err
	}
	if upID.Valid {
		m.Upload = &UploadInfo{ID: upID.String, Name: upName.String, Size: upSize.Int64, MIME: upMIME.String, URL: "/uploads/" + upStored.String}
	}
	if trCode.Valid {
		m.Transfer = &TransferInfo{Code: trCode.String, Status: trStatus.String}
	}
	return m, nil
}

func (d *DB) listMessages(channelID int64, before int64, limit int) ([]Message, error) {
	q := `
		SELECT m.id, m.channel_id, m.user_id, u.username, m.kind, m.body, m.created_at,
		       up.id, up.filename, up.size, up.mime, up.stored_name,
		       t.code, t.status
		FROM messages m
		JOIN users u ON u.id = m.user_id
		LEFT JOIN uploads up ON up.id = m.upload_id
		LEFT JOIN transfers t ON t.upload_id = m.upload_id
		WHERE m.channel_id = ?`
	args := []any{channelID}
	if before > 0 {
		q += ` AND m.id < ?`
		args = append(args, before)
	}
	q += ` ORDER BY m.id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Message
	for rows.Next() {
		var (
			m                              Message
			upID, upName, upStored, upMIME sql.NullString
			upSize                         sql.NullInt64
			trCode, trStatus               sql.NullString
		)
		if err := rows.Scan(&m.ID, &m.ChannelID, &m.UserID, &m.Username, &m.Kind, &m.Body, &m.CreatedAt,
			&upID, &upName, &upSize, &upMIME, &upStored, &trCode, &trStatus); err != nil {
			return nil, err
		}
		if upID.Valid {
			m.Upload = &UploadInfo{ID: upID.String, Name: upName.String, Size: upSize.Int64, MIME: upMIME.String, URL: "/uploads/" + upStored.String}
		}
		if trCode.Valid {
			m.Transfer = &TransferInfo{Code: trCode.String, Status: trStatus.String}
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// reverse to chronological order
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

func (d *DB) insertTransfer(uploadID, code string) error {
	_, err := d.Exec(`INSERT INTO transfers(upload_id, code, status, updated_at) VALUES(?,?,'pending',?)`,
		uploadID, code, time.Now().UnixMilli())
	return err
}

func (d *DB) setTransferStatus(uploadID, status string) error {
	_, err := d.Exec(`UPDATE transfers SET status=?, updated_at=? WHERE upload_id=?`, status, time.Now().UnixMilli(), uploadID)
	return err
}

func (d *DB) channelByName(name string) (*Channel, error) {
	c := &Channel{}
	err := d.QueryRow(`SELECT id, name, kind FROM channels WHERE name=?`, name).Scan(&c.ID, &c.Name, &c.Kind)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return c, err
}

func (d *DB) metaSet(key, value string) (string, error) {
	_, err := d.Exec(`INSERT INTO meta(key, value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	if err != nil {
		return "", err
	}
	return value, nil
}

func (d *DB) metaGetOrSet(key, value string) (string, error) {
	var cur string
	err := d.QueryRow(`SELECT value FROM meta WHERE key=?`, key).Scan(&cur)
	if err == sql.ErrNoRows {
		if _, err := d.Exec(`INSERT INTO meta(key, value) VALUES(?,?)`, key, value); err != nil {
			return "", err
		}
		return value, nil
	}
	if err != nil {
		return "", err
	}
	return cur, nil
}
