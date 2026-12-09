package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestDBRoundTrip(t *testing.T) {
	dir := t.TempDir()
	db, err := openDB(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// users + sessions
	alice, err := db.createUser("alice", hashPassword("pw12345678"))
	if err != nil {
		t.Fatal(err)
	}
	bob, err := db.createUser("bob", hashPassword("pw12345678"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.createSession("tok1", alice.ID, time.Hour); err != nil {
		t.Fatal(err)
	}
	su, err := db.sessionUser("tok1")
	if err != nil || su == nil || su.ID != alice.ID {
		t.Fatalf("sessionUser: %v %v", su, err)
	}
	if _, err := db.createUser("alice", "x"); err == nil {
		t.Fatal("duplicate username should fail")
	}

	// channels
	db.seedChannel("general")
	g, err := db.channelByName("general")
	if err != nil || g == nil || g.Kind != "text" {
		t.Fatalf("channelByName: %v %v", g, err)
	}
	if err := db.seedChannel("general"); err != nil {
		t.Fatalf("seedChannel must be idempotent: %v", err)
	}

	// DMs: getOrCreateDM twice returns the same channel
	ch1, err := db.getOrCreateDM(alice.ID, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	ch2, err := db.getOrCreateDM(bob.ID, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ch1.ID != ch2.ID {
		t.Fatal("getOrCreateDM created duplicate DM channels")
	}
	in, err := db.isChannelMember(ch1.ID, bob.ID)
	if err != nil || !in {
		t.Fatalf("isChannelMember: %v %v", in, err)
	}

	// messages with upload + transfer
	up := UploadInfo{ID: "up1", Name: "photo.png", Size: 42, MIME: "image/png", URL: "/uploads/up1.png"}
	if err := db.insertUpload(up, alice.ID, "up1.png"); err != nil {
		t.Fatal(err)
	}
	got, stored, err := db.uploadByID("up1")
	if err != nil || got == nil || stored != "up1.png" || got.URL != "/uploads/up1.png" {
		t.Fatalf("uploadByID: %v %v %v", got, stored, err)
	}
	owner, err := db.uploadOwner("up1")
	if err != nil || owner != alice.ID {
		t.Fatalf("uploadOwner: %v %v", owner, err)
	}

	m1, err := db.insertMessage(ch1.ID, alice.ID, "text", "hello", "")
	if err != nil {
		t.Fatal(err)
	}
	m2, err := db.insertMessage(ch1.ID, bob.ID, "image", "look", "up1")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.insertTransfer("up1", "code12345"); err != nil {
		t.Fatal(err)
	}
	msgs, err := db.listMessages(ch1.ID, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("want 2 messages, got %d", len(msgs))
	}
	if msgs[0].ID != m1.ID || msgs[1].ID != m2.ID {
		t.Fatal("messages not in chronological order")
	}
	if msgs[0].Username != "alice" || msgs[1].Username != "bob" {
		t.Fatalf("usernames wrong: %v %v", msgs[0].Username, msgs[1].Username)
	}
	if msgs[1].Upload == nil || msgs[1].Upload.Name != "photo.png" {
		t.Fatal("upload missing on image message")
	}
	if msgs[1].Transfer == nil || msgs[1].Transfer.Code != "code12345" || msgs[1].Transfer.Status != "pending" {
		t.Fatalf("transfer missing/wrong: %+v", msgs[1].Transfer)
	}
	if msgs[0].Upload != nil || msgs[0].Transfer != nil {
		t.Fatal("text message should have no upload/transfer")
	}

	// pagination: before=last id returns only earlier messages
	page, err := db.listMessages(ch1.ID, m2.ID, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 1 || page[0].ID != m1.ID {
		t.Fatalf("before pagination wrong: %d messages", len(page))
	}

	// transfer status + expiry
	if err := db.setTransferStatus("up1", "received"); err != nil {
		t.Fatal(err)
	}
	if err := db.insertTransfer("up2", "code99999"); err != nil {
		t.Fatal(err)
	}
	if err := db.expirePendingTransfers(); err != nil {
		t.Fatal(err)
	}
	// up2 was pending -> expired; up1 received -> untouched
	if err := db.setTransferStatus("nope", "x"); err != nil {
		t.Fatal(err) // no-op on missing row is fine
	}
}

func TestPasswordHash(t *testing.T) {
	h := hashPassword("correct horse")
	if !checkPassword(h, "correct horse") {
		t.Fatal("valid password rejected")
	}
	if checkPassword(h, "wrong horse") {
		t.Fatal("invalid password accepted")
	}
	if checkPassword("garbage", "correct horse") {
		t.Fatal("garbage hash accepted")
	}
}
