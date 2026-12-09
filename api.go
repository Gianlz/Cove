package main

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
)

type channelOut struct {
	Channel
	Peer *Friend `json:"peer,omitempty"` // DM display partner
}

type meOut struct {
	User     *MeUser `json:"user"`
	Announce string  `json:"announce"`
}

type MeUser struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (n *Node) me(w http.ResponseWriter, r *http.Request) {
	u := &MeUser{ID: n.userID, Name: n.userName}
	if n.userID == "" {
		u = nil // first run: onboarding will create the identity
	}
	writeJSON(w, http.StatusOK, meOut{User: u, Announce: n.announce})
}

func (n *Node) setIdentity(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := jsonDecode(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	name := strings.TrimSpace(body.Name)
	if !usernameRe.MatchString(name) {
		httpError(w, http.StatusBadRequest, "username must be 2-20 chars: letters, numbers, underscore")
		return
	}
	if err := n.setIdentityName(name); err != nil {
		log500(w, err)
		return
	}
	writeJSON(w, http.StatusOK, meOut{User: &MeUser{ID: n.userID, Name: n.userName}, Announce: n.announce})
}

func (n *Node) listFriends(w http.ResponseWriter, r *http.Request) {
	friends, err := n.db.listFriends()
	if err != nil {
		log500(w, err)
		return
	}
	writeJSON(w, http.StatusOK, friends)
}

// addFriendByAddr dials a manually entered address, handshakes, and adds the
// friend. Fallback for tailnets where the CLI isn't installed.
func (n *Node) addFriendByAddr(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Addr string `json:"addr"`
	}
	if err := jsonDecode(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	addr := discoverPeerAddr(body.Addr)
	if addr == "" {
		httpError(w, http.StatusBadRequest, "addr required")
		return
	}
	c, hello, err := n.peers.dialOnce(addr, "")
	if err != nil {
		httpError(w, http.StatusBadGateway, "could not reach a cove node at "+addr+": "+err.Error())
		return
	}
	c.close() // throwaway probe; the dial loop or their dial keeps us linked

	f, err := n.db.friendByID(hello.ID)
	if err != nil {
		log500(w, err)
		return
	}
	if f == nil {
		name := hello.Name
		if name == "" {
			name = "peer"
		}
		f = &Friend{ID: hello.ID, Name: name, Addr: addr}
		n.db.addFriend(*f)
		n.hub.broadcastUI(map[string]any{"type": "friend.added", "friend": f})
	} else {
		f.Addr = addr
		n.db.addFriend(*f)
	}
	if n.userID != "" && n.userID < f.ID {
		n.peers.spawnDialLoop(f.ID)
	}
	writeJSON(w, http.StatusOK, f)
}

func (n *Node) removeFriend(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	n.peers.removeFriend(id)
	w.WriteHeader(http.StatusNoContent)
}

func (n *Node) discover(w http.ResponseWriter, r *http.Request) {
	added, err := n.scanTailnet()
	if err != nil {
		httpError(w, http.StatusBadGateway, "tailscale status failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"added": added})
}

func (n *Node) listChannels(w http.ResponseWriter, r *http.Request) {
	channels, err := n.db.listChannels()
	if err != nil {
		log500(w, err)
		return
	}
	out := make([]channelOut, 0, len(channels))
	for _, ch := range channels {
		var peer *Friend
		if ch.Kind == "dm" {
			if a, b, ok := dmPair(ch.ID); ok {
				other := a
				if other == n.userID {
					other = b
				}
				if f, err := n.db.friendByID(other); err == nil {
					peer = f
				}
			}
		}
		out = append(out, channelOut{Channel: ch, Peer: peer})
	}
	writeJSON(w, http.StatusOK, out)
}

func (n *Node) createChannel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := jsonDecode(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	name := strings.ToLower(strings.TrimSpace(body.Name))
	if !channelNameRe.MatchString(name) {
		httpError(w, http.StatusBadRequest, "channel names: 2-32 chars, lowercase letters, numbers, dashes")
		return
	}
	ch, err := n.createChannelRow(name)
	if err != nil {
		log500(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ch)
}

func (n *Node) history(w http.ResponseWriter, r *http.Request) {
	chID := r.PathValue("id")
	if a, b, ok := dmPair(chID); ok && a != n.userID && b != n.userID {
		httpError(w, http.StatusForbidden, "not a member of this DM")
		return
	}
	before := r.URL.Query().Get("before")
	limit := 50
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 && l <= 200 {
		limit = l
	}
	msgs, err := n.db.listMessages(chID, before, limit)
	if err != nil {
		log500(w, err)
		return
	}
	writeJSON(w, http.StatusOK, msgs)
}

func (n *Node) startDM(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UserID string `json:"user_id"`
	}
	if err := jsonDecode(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if body.UserID == n.userID {
		httpError(w, http.StatusBadRequest, "can't DM yourself")
		return
	}
	ch, err := n.openDM(body.UserID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			httpError(w, http.StatusNotFound, "friend not found")
			return
		}
		log500(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ch)
}

func log500(w http.ResponseWriter, err error) {
	log.Printf("server error: %v", err)
	httpError(w, http.StatusInternalServerError, "server error")
}
