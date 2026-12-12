package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestAddFriendPubkeyRoundTrip(t *testing.T) {
	db := testDB(t)
	if err := db.AddFriend(Friend{ID: "f1", Name: "alice", Pubkey: "fp-alice", Addrs: []string{"[::1]:9000"}, AddrsSeq: 3}); err != nil {
		t.Fatal(err)
	}
	f, err := db.FriendByPubkey("fp-alice")
	if err != nil || f == nil {
		t.Fatalf("FriendByPubkey: %v %v", f, err)
	}
	if f.ID != "f1" || f.Name != "alice" || f.Pubkey != "fp-alice" || f.AddrsSeq != 3 || f.NeedsRelink {
		t.Fatalf("round trip: %+v", f)
	}
	if len(f.Addrs) != 1 || f.Addrs[0] != "[::1]:9000" {
		t.Fatalf("addrs: %v", f.Addrs)
	}
	if !db.PubkeyAllowed("fp-alice") || db.PubkeyAllowed("nope") || db.PubkeyAllowed("") {
		t.Fatal("PubkeyAllowed wrong")
	}
	if none, err := db.FriendByPubkey("nope"); err != nil || none != nil {
		t.Fatalf("unknown pubkey: %v %v", none, err)
	}
	if none, err := db.FriendByPubkey(""); err != nil || none != nil {
		t.Fatalf("empty pubkey must not match: %v %v", none, err)
	}
}

func TestSetFriendAddrsSeq(t *testing.T) {
	db := testDB(t)
	if err := db.AddFriend(Friend{ID: "f1", Name: "alice", Pubkey: "fp", AddrsSeq: 5, Addrs: []string{"[::1]:1"}}); err != nil {
		t.Fatal(err)
	}
	changed, err := db.SetFriendAddrs("f1", []string{"[::9]:9"}, 4)
	if err != nil || changed {
		t.Fatalf("stale seq should be ignored: %v %v", changed, err)
	}
	f, _ := db.FriendByID("f1")
	if f.AddrsSeq != 5 || f.Addrs[0] != "[::1]:1" {
		t.Fatalf("stale seq applied: %+v", f)
	}
	changed, err = db.SetFriendAddrs("f1", []string{"[::9]:9"}, 6)
	if err != nil || !changed {
		t.Fatalf("newer seq should apply: %v %v", changed, err)
	}
	f, _ = db.FriendByID("f1")
	if f.AddrsSeq != 6 || len(f.Addrs) != 1 || f.Addrs[0] != "[::9]:9" {
		t.Fatalf("newer seq not applied: %+v", f)
	}
}

func TestLegacyFriendsMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE friends (user_id TEXT PRIMARY KEY, name TEXT NOT NULL, addr TEXT NOT NULL DEFAULT '', online INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`INSERT INTO friends(user_id, name, addr, online) VALUES('f1','alice','10.0.0.1:8080',1)`); err != nil {
		t.Fatal(err)
	}
	old.Close()

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	frs, err := db.ListFriends()
	if err != nil || len(frs) != 1 {
		t.Fatalf("ListFriends after migration: %v %v", frs, err)
	}
	f := frs[0]
	if f.ID != "f1" || f.Name != "alice" || !f.NeedsRelink || len(f.Addrs) != 0 || f.Addrs == nil {
		t.Fatalf("legacy row: %+v", f)
	}

	// reopening must be idempotent
	db.Close()
	db2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen after migration: %v", err)
	}
	defer db2.Close()
}
