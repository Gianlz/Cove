package store

import (
	"database/sql"
	"strings"
)

// ---- channels ----

// dmChannelID is deterministic: both nodes derive the same id from the pair,
// so a DM created on either node lands on the same row everywhere.
func dmChannelID(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return "dm:" + a + ":" + b
}

// DMPair parses a dm channel id; ok=false for non-DM ids.
func DMPair(chID string) (a, b string, ok bool) {
	parts := strings.Split(chID, ":")
	if len(parts) != 3 || parts[0] != "dm" {
		return "", "", false
	}
	return parts[1], parts[2], true
}

func (d *DB) InsertChannel(ch Channel) error {
	_, err := d.StoreChannel(ch)
	return err
}

func (d *DB) StoreChannel(ch Channel) (bool, error) {
	res, err := d.Exec(`INSERT INTO channels(id, name, kind) VALUES(?,?,?) ON CONFLICT(id) DO NOTHING`,
		ch.ID, ch.Name, ch.Kind)
	if err != nil {
		return false, err
	}
	count, err := res.RowsAffected()
	return count != 0, err
}

func (d *DB) ChannelByID(id string) (*Channel, error) {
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

func (d *DB) ListChannels() ([]Channel, error) {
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

// GetOrCreateDM derives the deterministic DM channel for a pair. The name is
// the display name of the *other* member from this node's perspective; the
// losing side's row keeps whatever name it first learned (names are cosmetic —
// the id is what matters for dedupe).
func (d *DB) GetOrCreateDM(myID, myName, theirID, theirName string) (Channel, error) {
	ch := Channel{ID: dmChannelID(myID, theirID), Name: theirName, Kind: "dm"}
	if err := d.InsertChannel(ch); err != nil {
		return Channel{}, err
	}
	return ch, nil
}
