package node

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"regexp"
	"strings"

	"cove/internal/ids"
	"cove/internal/logging"
	"cove/internal/p2p"
	"cove/internal/store"
)

const (
	cardPrefix = "cove1:"
	maxAddrs   = 8
)

// Card is what friends exchange to link: who I am, the key to pin, and where
// to reach me. Addresses carry no trust — the pinned key does.
type Card struct {
	V      int      `json:"v"`
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Pubkey string   `json:"pubkey"`
	Addrs  []string `json:"addrs"`
	Seq    int64    `json:"seq,omitempty"`
	// Invite is a secret only in the owner's own code: whoever holds it can
	// join this node (and, through introductions, its friends). Cards built
	// for introductions never carry it.
	Invite string `json:"invite,omitempty"`
}

var userIDRe = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)

// inviteToken is the secret in this node's contact code (created on first use).
func (n *Node) inviteToken() string {
	tok, err := n.db.MetaGetOrSet("invite_token", ids.RandomHex(16))
	if err != nil {
		slog.Error("invite token unavailable", "component", "peer", "err", err)
		return ""
	}
	return tok
}

// rotateInvite revokes every previously shared code: new joiners need the new
// one. Existing friends stay linked.
func (n *Node) rotateInvite() (string, error) {
	tok := ids.RandomHex(16)
	if err := n.db.MetaSet("invite_token", tok); err != nil {
		return "", err
	}
	logging.Audit("invite.rotated", logging.OK, "actor", n.identity().ID)
	return tok, nil
}

func encodeCard(c Card) string {
	b, _ := json.Marshal(c)
	return cardPrefix + base64.RawURLEncoding.EncodeToString(b)
}

func parseCard(code string) (Card, error) {
	var c Card
	code = strings.TrimSpace(code)
	if !strings.HasPrefix(code, cardPrefix) {
		return c, errors.New("not a cove contact code")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(code, cardPrefix))
	if err != nil {
		return c, errors.New("contact code is corrupted")
	}
	if err := json.Unmarshal(raw, &c); err != nil || c.ID == "" || c.Pubkey == "" {
		return c, errors.New("contact code is incomplete")
	}
	return c, nil
}

// selfAddrs is the address set this node advertises.
func (n *Node) selfAddrs() []string {
	if n.addrsFn != nil {
		return n.addrsFn()
	}
	if n.peers.tr == nil {
		return nil
	}
	return p2p.LocalAddrs(n.peers.tr.Port())
}

// card is this node's own contact card.
func (n *Node) card() Card {
	u := n.identity()
	return Card{V: 1, ID: u.ID, Name: u.Name, Pubkey: n.ident.Fingerprint, Addrs: n.selfAddrs(), Seq: n.selfSeq.Load(), Invite: n.inviteToken()}
}

func cardOf(f store.Friend) Card {
	return Card{V: 1, ID: f.ID, Name: f.Name, Pubkey: f.Pubkey, Addrs: f.Addrs, Seq: f.AddrsSeq}
}

// sanitizeAddrs keeps well-formed global IPv6 "[addr]:port" entries (loopback
// too when allowLocal, for tests), deduplicated and capped. Peers can send us
// arbitrary strings, and we will fire UDP at whatever survives this.
func (n *Node) sanitizeAddrs(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		ap, err := netip.ParseAddrPort(s)
		if err != nil || ap.Port() == 0 {
			continue
		}
		local := n.allowLocal && ap.Addr().IsLoopback() // tests only
		if !local && !p2p.IsGlobalV6(ap.Addr()) {
			continue
		}
		if seen[ap.String()] {
			continue
		}
		seen[ap.String()] = true
		out = append(out, ap.String())
		if len(out) == maxAddrs {
			break
		}
	}
	return out
}

// addContact pins a friend from a card. manual = the user pasted it (explicit
// consent: may revive a removed friend or replace a changed key); otherwise
// it came from an introduction and never overrides existing state.
func (n *Node) addContact(c Card, manual bool) (*store.Friend, error) {
	via := "introduction"
	if manual {
		via = "code"
	}
	return n.addContactVia(c, via)
}

// addContactVia is addContact with the audit reason: "code" (pasted by the
// user), "invite" (the card's owner presented our invite token), or
// "introduction" (a friend vouched for it).
func (n *Node) addContactVia(c Card, via string) (*store.Friend, error) {
	manual := via == "code"
	me := n.identity()
	if me.ID == "" {
		return nil, errors.New("set a username first")
	}
	if !userIDRe.MatchString(c.ID) || c.Pubkey == "" || c.ID == me.ID || c.Pubkey == n.ident.Fingerprint {
		return nil, errors.New("invalid contact")
	}
	if r := []rune(strings.TrimSpace(c.Name)); len(r) > 40 {
		c.Name = string(r[:40])
	}
	if n.db.MetaGet("removed_peer:"+c.ID) != "" {
		if !manual {
			return nil, errors.New("removed")
		}
		if err := n.db.MetaSet("removed_peer:"+c.ID, ""); err != nil {
			return nil, err
		}
	}
	existing, err := n.db.FriendByID(c.ID)
	if err != nil {
		return nil, err
	}
	addrs := n.sanitizeAddrs(c.Addrs)
	if existing != nil && existing.Pubkey == c.Pubkey && !manual {
		// already linked: an introduction can only refresh addresses (newest seq wins)
		n.db.SetFriendAddrs(c.ID, addrs, c.Seq)
		n.peers.spawnDialLoop(c.ID)
		return existing, nil
	}
	if existing != nil && existing.Pubkey != "" && existing.Pubkey != c.Pubkey && !manual {
		return nil, errors.New("key mismatch")
	}
	if other, _ := n.db.FriendByPubkey(c.Pubkey); other != nil && other.ID != c.ID {
		return nil, errors.New("key already belongs to another friend")
	}
	name := strings.TrimSpace(c.Name)
	if name == "" {
		name = "peer"
	}
	f := store.Friend{ID: c.ID, Name: name, Pubkey: c.Pubkey, Addrs: addrs, AddrsSeq: c.Seq}
	if existing != nil {
		f.Addrs, f.AddrsSeq = nil, 0 // keep the stored set unless the card is newer
	}
	if err := n.db.AddFriend(f); err != nil {
		return nil, err
	}
	if existing != nil {
		n.db.SetFriendAddrs(c.ID, addrs, c.Seq)
	}
	if manual && c.Invite != "" {
		// presented to them on connect so they admit us without pasting our code
		if err := n.db.MetaSet("invite_for:"+c.ID, c.Invite); err != nil {
			return nil, err
		}
	}
	got, err := n.db.FriendByID(c.ID)
	if err != nil || got == nil {
		return nil, err
	}
	logging.Audit("friend.added", logging.OK, "target", c.ID, "via", via)
	slog.Info("friend linked", "component", "peer", "peer_id", c.ID, "via", via)
	if existing == nil {
		n.hub.broadcastUI(map[string]any{"type": "friend.added", "friend": got})
	}
	n.peers.spawnDialLoop(c.ID)
	return got, nil
}
