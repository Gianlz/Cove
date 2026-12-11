package store

import "database/sql"

// ---- messages ----

// InsertMessage stores a message, ignoring duplicates (id is the dedupe key).
// Returns true if the row was newly inserted.
func (d *DB) InsertMessage(m Message) (bool, error) {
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

func (d *DB) MessageByID(id string) (*Message, error) {
	m, err := scanMessage(d.QueryRow(`SELECT `+messageCols+` FROM messages WHERE id=?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// MessagesAfter returns messages with id > afterID in id order — the backfill
// stream. UUIDv7 ids sort chronologically as strings.
func (d *DB) MessagesAfter(afterID string, limit int) ([]Message, error) {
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
func (d *DB) MessagesSince(position int64, limit int) ([]Message, int64, error) {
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

func (d *DB) ListMessages(channelID, beforeID string, limit int) ([]Message, error) {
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
