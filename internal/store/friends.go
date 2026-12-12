package store

import (
	"database/sql"
	"encoding/json"
)

// ---- friends ----

// scanFriend reads one row in the column order used by the friends queries.
func scanFriend(scanner interface{ Scan(...any) error }) (Friend, error) {
	var f Friend
	var addrsJSON string
	var online int
	if err := scanner.Scan(&f.ID, &f.Name, &f.Pubkey, &addrsJSON, &f.AddrsSeq, &online); err != nil {
		return Friend{}, err
	}
	f.Addrs = []string{}
	if addrsJSON != "" {
		var decoded []string
		if err := json.Unmarshal([]byte(addrsJSON), &decoded); err == nil && decoded != nil {
			f.Addrs = decoded
		}
	}
	f.Online = online != 0
	f.NeedsRelink = f.Pubkey == ""
	return f, nil
}

const friendCols = `user_id, name, pubkey, addrs, addrs_seq, online`

func (d *DB) AddFriend(f Friend) error {
	addrs := f.Addrs
	if addrs == nil {
		addrs = []string{}
	}
	addrsJSON, err := json.Marshal(addrs)
	if err != nil {
		return err
	}
	_, err = d.Exec(`INSERT INTO friends(user_id, name, pubkey, addrs, addrs_seq, online) VALUES(?,?,?,?,?,0)
		ON CONFLICT(user_id) DO UPDATE SET
			name=excluded.name,
			pubkey=CASE WHEN excluded.pubkey<>'' THEN excluded.pubkey ELSE friends.pubkey END,
			addrs=CASE WHEN excluded.addrs<>'[]' THEN excluded.addrs ELSE friends.addrs END,
			addrs_seq=MAX(friends.addrs_seq, excluded.addrs_seq)`,
		f.ID, f.Name, f.Pubkey, string(addrsJSON), f.AddrsSeq)
	return err
}

func (d *DB) removeFriend(id string) error {
	_, err := d.Exec(`DELETE FROM friends WHERE user_id=?`, id)
	return err
}

func (d *DB) ForgetFriend(id string) error {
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

func (d *DB) FriendByID(id string) (*Friend, error) {
	f, err := scanFriend(d.QueryRow(`SELECT `+friendCols+` FROM friends WHERE user_id=?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// FriendByPubkey returns the friend pinned to the TLS fingerprint fp, or
// (nil, nil) if none. An empty fp never matches.
func (d *DB) FriendByPubkey(fp string) (*Friend, error) {
	if fp == "" {
		return nil, nil
	}
	f, err := scanFriend(d.QueryRow(`SELECT `+friendCols+` FROM friends WHERE pubkey=? AND pubkey<>''`, fp))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// PubkeyAllowed reports whether some friend is pinned to fp.
func (d *DB) PubkeyAllowed(fp string) bool {
	if fp == "" {
		return false
	}
	var n int
	if err := d.QueryRow(`SELECT count(*) FROM friends WHERE pubkey=?`, fp).Scan(&n); err != nil {
		return false
	}
	return n > 0
}

// SetFriendAddrs stores addrs only if seq is newer than the stored AddrsSeq.
// It reports whether a row changed.
func (d *DB) SetFriendAddrs(id string, addrs []string, seq int64) (bool, error) {
	if addrs == nil {
		addrs = []string{}
	}
	addrsJSON, err := json.Marshal(addrs)
	if err != nil {
		return false, err
	}
	res, err := d.Exec(`UPDATE friends SET addrs=?, addrs_seq=? WHERE user_id=? AND addrs_seq < ?`,
		string(addrsJSON), seq, id, seq)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (d *DB) ListFriends() ([]Friend, error) {
	rows, err := d.Query(`SELECT ` + friendCols + ` FROM friends ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Friend{}
	for rows.Next() {
		f, err := scanFriend(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (d *DB) SetFriendOnline(id string, online bool) error {
	v := 0
	if online {
		v = 1
	}
	_, err := d.Exec(`UPDATE friends SET online=? WHERE user_id=?`, v, id)
	return err
}
