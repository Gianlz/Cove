package node

import (
	"testing"
	"time"
)

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func connected(a, b *testNode) bool {
	a.peers.mu.Lock()
	defer a.peers.mu.Unlock()
	return a.peers.conns[b.userID] != nil
}

// A links to B and B links to C: A and C get introduced and connect directly.
func TestIntroductionBuildsMesh(t *testing.T) {
	a := newTestNode(t, "alice")
	b := newTestNode(t, "bob")
	c := newTestNode(t, "carol")
	linkNodes(t, a, b)
	linkNodes(t, b, c)
	waitFor(t, "a<->c direct link", func() bool { return connected(a, c) && connected(c, a) })
}

func TestIntroductionDisabled(t *testing.T) {
	a := newTestNode(t, "alice")
	b := newTestNode(t, "bob")
	c := newTestNode(t, "carol")
	b.SetAutoIntroduce(false)
	linkNodes(t, a, b)
	linkNodes(t, b, c)
	time.Sleep(400 * time.Millisecond)
	if f, _ := a.db.FriendByID(c.userID); f != nil {
		t.Fatalf("introduced despite auto-introduce off: %+v", f)
	}
}

func TestIntroductionRespectsRemovedFriend(t *testing.T) {
	a := newTestNode(t, "alice")
	b := newTestNode(t, "bob")
	c := newTestNode(t, "carol")
	if err := a.db.MetaSet("removed_peer:"+c.userID, "1"); err != nil {
		t.Fatal(err)
	}
	linkNodes(t, a, b)
	linkNodes(t, b, c)
	time.Sleep(400 * time.Millisecond)
	if f, _ := a.db.FriendByID(c.userID); f != nil || connected(a, c) {
		t.Fatalf("removed friend was re-added by introduction: %+v", f)
	}
}

// A friend whose key is pinned under one user id cannot claim another.
func TestSpoofedHelloRejected(t *testing.T) {
	a := newTestNode(t, "alice")
	m := newTestNode(t, "mallory")
	card := m.card()
	card.ID = "some-other-user-id"
	if _, err := a.addContact(card, true); err != nil {
		t.Fatal(err)
	}
	m.introduce(t, a)
	time.Sleep(600 * time.Millisecond)
	if connected(a, m) || connected(m, a) {
		t.Fatal("link established although hello id != pinned id")
	}
	a.peers.mu.Lock()
	n := len(a.peers.conns)
	a.peers.mu.Unlock()
	if n != 0 {
		t.Fatalf("a has %d live conns", n)
	}
}

// A node nobody pinned cannot connect at all.
func TestUnlinkedNodeCannotConnect(t *testing.T) {
	a := newTestNode(t, "alice")
	m := newTestNode(t, "mallory")
	card := a.card()
	card.Invite = "" // mallory has alice's address and key, but not her invite token
	if _, err := m.addContact(card, true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(600 * time.Millisecond)
	if connected(a, m) || connected(m, a) {
		t.Fatal("unpinned node connected")
	}
}

func TestAddressGossipUpdatesFriends(t *testing.T) {
	a := newTestNode(t, "alice")
	b := newTestNode(t, "bob")
	linkNodes(t, a, b)
	old := a.addrsFn()
	next := append([]string{"127.0.0.1:9"}, old...)
	a.addrsFn = func() []string { return next }
	a.selfSeq.Store(time.Now().UnixMilli() + 1000)
	a.peers.announceAddrs()
	waitFor(t, "bob learns alice's new address", func() bool {
		f, _ := b.db.FriendByID(a.userID)
		if f == nil {
			return false
		}
		for _, x := range f.Addrs {
			if x == "127.0.0.1:9" {
				return true
			}
		}
		return false
	})
}

// A mutual friend relays an address change to a friend who is offline from
// the changing node.
func TestAddressChangeRelayedByMutualFriend(t *testing.T) {
	a := newTestNode(t, "alice")
	b := newTestNode(t, "bob")
	c := newTestNode(t, "carol")
	linkNodes(t, a, b)
	linkNodes(t, b, c)
	waitFor(t, "mesh", func() bool { return connected(a, c) })
	a.addrsFn = func() []string { return []string{"127.0.0.1:9"} }
	a.selfSeq.Store(time.Now().UnixMilli() + 1000)
	a.peers.announceAddrs()
	waitFor(t, "carol learns alice's address via bob", func() bool {
		f, _ := c.db.FriendByID(a.userID)
		return f != nil && len(f.Addrs) == 1 && f.Addrs[0] == "127.0.0.1:9"
	})
}

// One link is enough: B pastes A's code only, and A admits B and introduces
// B to all of A's friends. Checked for both user-id orderings.
func TestOneSidedJoin(t *testing.T) {
	for _, swap := range []bool{false, true} {
		x := newTestNode(t, "xavier")
		y := newTestNode(t, "yara")
		a, b := x, y
		if swap {
			a, b = y, x
		}
		b.introduce(t, a) // only b pastes a's code
		waitFor(t, "b connected to a", func() bool { return connected(b, a) })
		waitFor(t, "a connected to b", func() bool { return connected(a, b) })
		if f, _ := a.db.FriendByID(b.userID); f == nil || f.Pubkey != b.Fingerprint() {
			t.Fatalf("a did not pin b: %+v", f)
		}
	}
}

func TestJoinerGetsAllFriendsEvenOfflineOnes(t *testing.T) {
	a := newTestNode(t, "alice")
	c := newTestNode(t, "carol")
	d := newTestNode(t, "dave")
	linkNodes(t, a, c)
	linkNodes(t, a, d)
	d.peers.stopDialLoop(a.userID) // dave drops off alice's radar
	a.peers.mu.Lock()
	dc := a.peers.conns[d.userID]
	a.peers.mu.Unlock()
	dc.close()
	waitFor(t, "dave offline for alice", func() bool { return !connected(a, d) })

	b := newTestNode(t, "bob")
	b.introduce(t, a) // bob only knows alice's code
	waitFor(t, "bob <-> carol", func() bool { return connected(b, c) && connected(c, b) })
	// dave was offline: bob still learns him from alice's friend list
	if f, _ := b.db.FriendByID(d.userID); f == nil {
		t.Fatal("bob was not given alice's offline friend")
	}
	// dave comes back to alice and learns about bob
	d.peers.spawnDialLoop(a.userID)
	waitFor(t, "bob <-> dave", func() bool { return connected(b, d) && connected(d, b) })
}

func TestWrongOrRotatedInviteRejected(t *testing.T) {
	a := newTestNode(t, "alice")
	b := newTestNode(t, "bob")
	old := a.card()
	if _, err := a.rotateInvite(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.addContact(old, true); err != nil { // stale link
		t.Fatal(err)
	}
	time.Sleep(600 * time.Millisecond)
	if connected(a, b) || connected(b, a) {
		t.Fatal("revoked invite still worked")
	}
	if f, _ := a.db.FriendByID(b.userID); f != nil {
		t.Fatalf("alice pinned bob with a revoked token: %+v", f)
	}
	// the fresh code works
	if _, err := b.addContact(a.card(), true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "join with the new code", func() bool { return connected(b, a) && connected(a, b) })
}
