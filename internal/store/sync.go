package store

// ---- sync cursors ----

func (d *DB) GetCursor(peerID string) string {
	var c string
	err := d.QueryRow(`SELECT cursor FROM cursors WHERE peer_id=?`, peerID).Scan(&c)
	if err != nil {
		return ""
	}
	return c
}

func (d *DB) SetCursor(peerID, cursor string) {
	d.Exec(`INSERT INTO cursors(peer_id, cursor) VALUES(?,?)
		ON CONFLICT(peer_id) DO UPDATE SET cursor=max(cursor, excluded.cursor)`, peerID, cursor)
}

func (d *DB) SyncPosition(peerID string) *int64 {
	var position int64
	d.QueryRow(`SELECT position FROM sync_positions WHERE peer_id=?`, peerID).Scan(&position)
	return &position
}

func (d *DB) SaveSyncPosition(peerID string, position int64) error {
	_, err := d.Exec(`INSERT INTO sync_positions(peer_id, position) VALUES(?,?)
		ON CONFLICT(peer_id) DO UPDATE SET position=max(position, excluded.position)`, peerID, position)
	return err
}
