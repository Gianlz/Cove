package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"cove/internal/ids"
)

func testDB(t *testing.T) *DB {
	t.Helper()
	db, err := openDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestNewIDSortsChronologically(t *testing.T) {
	idList := make([]string, 200)
	for i := range idList {
		idList[i] = ids.New()
	}
	for i := 1; i < len(idList); i++ {
		if idList[i] <= idList[i-1] {
			t.Fatalf("id %d (%s) does not sort after %d (%s)", i, idList[i], i-1, idList[i-1])
		}
	}
}

func TestInsertMessageDedupe(t *testing.T) {
	db := testDB(t)
	m := Message{ID: ids.New(), ChannelID: "c1", SenderID: "u1", SenderName: "alice",
		Kind: "text", Body: "hi", CreatedAt: 1}

	inserted, err := db.insertMessage(m)
	if err != nil || !inserted {
		t.Fatalf("first insert: %v %v", inserted, err)
	}
	inserted, err = db.insertMessage(m)
	if err != nil || inserted {
		t.Fatalf("duplicate insert should be ignored: %v %v", inserted, err)
	}

	got, err := db.messageByID(m.ID)
	if err != nil || got == nil {
		t.Fatalf("messageByID: %v %v", got, err)
	}
	if got.Body != "hi" || got.SenderName != "alice" {
		t.Fatalf("round trip: %+v", got)
	}
}

func TestInsertMessageBlobRoundTrip(t *testing.T) {
	db := testDB(t)
	m := Message{ID: ids.New(), ChannelID: "c1", SenderID: "u1", SenderName: "alice",
		Kind: "image", CreatedAt: 1,
		Blob: &BlobInfo{ID: "abc123", Name: "photo.png", Size: 4242, MIME: "image/png", Origin: "10.0.0.1:8080"}}

	if _, err := db.insertMessage(m); err != nil {
		t.Fatal(err)
	}
	got, _ := db.messageByID(m.ID)
	if got.Blob == nil {
		t.Fatal("blob missing")
	}
	if *got.Blob != *m.Blob {
		t.Fatalf("blob round trip: %+v vs %+v", got.Blob, m.Blob)
	}
}

func TestMessagesAfterAndListMessages(t *testing.T) {
	db := testDB(t)
	var idList []string
	for i := 0; i < 5; i++ {
		id := ids.New()
		idList = append(idList, id)
		db.insertMessage(Message{ID: id, ChannelID: "c1", SenderID: "u1", SenderName: "a",
			Kind: "text", Body: string(rune('0' + i)), CreatedAt: int64(i)})
	}
	otherID := ids.New()
	db.insertMessage(Message{ID: otherID, ChannelID: "c2", SenderID: "u1", SenderName: "a",
		Kind: "text", Body: "other channel", CreatedAt: 9})

	// backfill is global (all channels), id-ordered: the receiver filters.
	after, err := db.messagesAfter(idList[1], 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 4 {
		t.Fatalf("messagesAfter: got %d want 4", len(after))
	}
	want := []string{idList[2], idList[3], idList[4], otherID}
	for i, m := range after {
		if m.ID != want[i] {
			t.Fatalf("messagesAfter order: %d is %s, want %s", i, m.ID, want[i])
		}
	}

	// limit
	lim, _ := db.messagesAfter("", 2)
	if len(lim) != 2 {
		t.Fatalf("messagesAfter limit: got %d", len(lim))
	}

	// listMessages: chronological, channel-scoped
	msgs, err := db.listMessages("c1", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 5 {
		t.Fatalf("listMessages: got %d want 5", len(msgs))
	}
	for i := 1; i < len(msgs); i++ {
		if msgs[i].ID <= msgs[i-1].ID {
			t.Fatal("listMessages not chronological")
		}
	}

	// pagination with before
	page, err := db.listMessages("c1", idList[3], 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 3 || page[0].ID != idList[0] || page[2].ID != idList[2] {
		t.Fatalf("before pagination: %+v", page)
	}
}

func TestDMChannelIDDeterministic(t *testing.T) {
	a, b := "uuid-a", "uuid-b"
	if dmChannelID(a, b) != dmChannelID(b, a) {
		t.Fatal("DM id must not depend on argument order")
	}
	lo, hi, ok := dmPair(dmChannelID(a, b))
	if !ok {
		t.Fatal("dmPair failed")
	}
	if lo != "uuid-a" || hi != "uuid-b" {
		t.Fatalf("pair: %s %s", lo, hi)
	}
	if _, _, ok := dmPair("01900000-0000-7000-8000-000000000001"); ok {
		t.Fatal("text channel id must not parse as DM")
	}

	db := testDB(t)
	ch1, err := db.getOrCreateDM("u1", "alice", "u2", "bob")
	if err != nil {
		t.Fatal(err)
	}
	ch2, _ := db.getOrCreateDM("u2", "bob", "u1", "alice")
	if ch1.ID != ch2.ID {
		t.Fatalf("getOrCreateDM not deterministic: %s vs %s", ch1.ID, ch2.ID)
	}
	if ch1.Kind != "dm" {
		t.Fatalf("kind: %s", ch1.Kind)
	}
}

func TestCursorsAndFriends(t *testing.T) {
	db := testDB(t)
	if db.getCursor("p1") != "" {
		t.Fatal("fresh cursor should be empty")
	}
	db.setCursor("p1", "id-5")
	db.setCursor("p1", "id-9") // overwrite, not append
	if db.getCursor("p1") != "id-9" {
		t.Fatalf("cursor: %s", db.getCursor("p1"))
	}

	db.addFriend(Friend{ID: "f1", Name: "alice", Addr: "10.0.0.1:8080"})
	db.addFriend(Friend{ID: "f1", Name: "alice2", Addr: "10.0.0.2:8080"}) // upsert
	f, err := db.friendByID("f1")
	if err != nil || f == nil {
		t.Fatalf("friendByID: %v %v", f, err)
	}
	if f.Name != "alice2" || f.Addr != "10.0.0.2:8080" || f.Online {
		t.Fatalf("friend: %+v", f)
	}
	db.setFriendOnline("f1", true)
	f, _ = db.friendByID("f1")
	if !f.Online {
		t.Fatal("online flag not set")
	}
	db.removeFriend("f1")
	f, _ = db.friendByID("f1")
	if f != nil {
		t.Fatal("friend not removed")
	}
}

func TestMetaGetOrSet(t *testing.T) {
	db := testDB(t)
	v, err := db.metaGetOrSet("k", "first")
	if err != nil || v != "first" {
		t.Fatalf("first: %q %v", v, err)
	}
	v, err = db.metaGetOrSet("k", "second")
	if err != nil || v != "first" {
		t.Fatalf("second should keep first: %q %v", v, err)
	}
	if db.metaGet("missing") != "" {
		t.Fatal("missing key should be empty")
	}
}

func TestBlobsDirCreated(t *testing.T) {
	// sanity: openDB works on a fresh data dir layout
	dir := t.TempDir()
	blobs := filepath.Join(dir, "blobs")
	if err := os.MkdirAll(blobs, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := openDB(filepath.Join(dir, "cove.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
}

func TestEmptyListsAreNeverNil(t *testing.T) {
	// A nil slice marshals to JSON `null`, which crashes the frontend
	// (friends.length on a fresh account rendered a gray screen). Every
	// list query must return an empty slice, not nil, when it has no rows.
	db := testDB(t)
	if frs, err := db.listFriends(); err != nil || frs == nil {
		t.Errorf("listFriends: %v %v", frs, err)
	}
	if chs, err := db.listChannels(); err != nil || chs == nil {
		t.Errorf("listChannels: %v %v", chs, err)
	}
	if msgs, err := db.listMessages("c1", "", 50); err != nil || msgs == nil {
		t.Errorf("listMessages: %v %v", msgs, err)
	}
	if after, err := db.messagesAfter("", 50); err != nil || after == nil {
		t.Errorf("messagesAfter: %v %v", after, err)
	}
}

func TestOpenDBQuarantinesOldSchema(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cove.db")

	// a pre-rewrite database: messages keyed by user_id, no sender_id
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE messages (id INTEGER PRIMARY KEY, channel_id INTEGER NOT NULL, user_id INTEGER NOT NULL, kind TEXT NOT NULL DEFAULT 'text', body TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`INSERT INTO meta(key,value) VALUES('user_name','legacy')`); err != nil {
		t.Fatal(err)
	}
	old.Close()

	db, err := openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// the fresh database works: a message round-trips
	m := Message{ID: ids.New(), ChannelID: "c1", SenderID: "u1", SenderName: "alice", Kind: "text", Body: "hi", CreatedAt: 1}
	if _, err := db.insertMessage(m); err != nil {
		t.Fatal(err)
	}
	msgs, err := db.listMessages("c1", "", 10)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("history after quarantine: %v %v", msgs, err)
	}

	// old data is preserved beside the fresh db, not deleted
	matches, _ := filepath.Glob(path + ".old-*")
	if len(matches) != 1 {
		t.Fatalf("expected one quarantined file, got %v", matches)
	}
}

func TestOpenDBFreshIsStable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cove.db")
	db, err := openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.metaSet("k", "v"); err != nil {
		t.Fatal(err)
	}
	db.Close()

	// reopening a current-schema db must not quarantine or lose data
	db2, err := openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	if got := db2.metaGet("k"); got != "v" {
		t.Fatalf("meta lost across reopen: %q", got)
	}
	matches, _ := filepath.Glob(path + ".old-*")
	if len(matches) != 0 {
		t.Fatalf("fresh db was quarantined: %v", matches)
	}
}
