package store

import "database/sql"

// ---- friends ----

func (d *DB) AddFriend(f Friend) error {
	_, err := d.Exec(`INSERT INTO friends(user_id, name, addr, online) VALUES(?,?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET name=excluded.name, addr=excluded.addr`,
		f.ID, f.Name, f.Addr, 0)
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

func (d *DB) ListFriends() ([]Friend, error) {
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

func (d *DB) SetFriendOnline(id string, online bool) error {
	v := 0
	if online {
		v = 1
	}
	_, err := d.Exec(`UPDATE friends SET online=? WHERE user_id=?`, v, id)
	return err
}
