package node

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"cove/internal/logging"
	"cove/internal/store"
	"cove/internal/tailscale"
)

type channelOut struct {
	store.Channel
	Peer *store.Friend `json:"peer,omitempty"` // DM display partner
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
	user := n.identity()
	u := &user
	if u.ID == "" {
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
	logging.Audit("identity.set", logging.OK, "actor", n.identity().ID, "remote", logging.Host(r.RemoteAddr))
	n.me(w, r)
}

func (n *Node) listFriends(w http.ResponseWriter, r *http.Request) {
	friends, err := n.db.ListFriends()
	if err != nil {
		log500(w, err)
		return
	}
	hosts := tailscale.OnlineHosts()
	for i := range friends {
		friends[i].Tailnet = tailscale.OnlineAddr(friends[i].Addr, hosts)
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
	c, _, err := n.peers.dialOnce(addr, "")
	if err != nil {
		logging.Audit("friend.add", logging.Failed, "actor", n.identity().ID, "addr", addr, "err", err.Error(), "remote", logging.Host(r.RemoteAddr))
		httpError(w, http.StatusBadGateway, "could not reach a cove node at "+addr+": "+err.Error())
		return
	}
	if !n.peers.register(c, true) {
		httpError(w, http.StatusBadGateway, "could not link friend")
		return
	}
	f, err := n.db.FriendByID(c.peerID)
	if err != nil {
		log500(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (n *Node) removeFriend(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := n.peers.removeFriend(id); err != nil {
		logging.Audit("friend.removed", logging.Failed, "actor", n.identity().ID, "target", id, "err", err.Error())
		log500(w, err)
		return
	}
	logging.Audit("friend.removed", logging.OK, "actor", n.identity().ID, "target", id, "remote", logging.Host(r.RemoteAddr))
	w.WriteHeader(http.StatusNoContent)
}

func (n *Node) discover(w http.ResponseWriter, r *http.Request) {
	added, err := n.scanTailnet()
	if err != nil {
		slog.Warn("tailnet scan failed", "err", err)
		httpError(w, http.StatusBadGateway, "tailscale status failed: "+err.Error())
		return
	}
	logging.Audit("friend.discover", logging.OK, "actor", n.identity().ID, "added", len(added), "remote", logging.Host(r.RemoteAddr))
	writeJSON(w, http.StatusOK, map[string]any{"added": added})
}

func (n *Node) listChannels(w http.ResponseWriter, r *http.Request) {
	channels, err := n.db.ListChannels()
	if err != nil {
		log500(w, err)
		return
	}
	out := make([]channelOut, 0, len(channels))
	for _, ch := range channels {
		if view, visible := n.channelView(ch); visible {
			out = append(out, view)
		}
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
	logging.Audit("channel.created", logging.OK, "actor", n.identity().ID, "target", ch.ID, "remote", logging.Host(r.RemoteAddr))
	writeJSON(w, http.StatusOK, ch)
}

func (n *Node) history(w http.ResponseWriter, r *http.Request) {
	chID := r.PathValue("id")
	if !channelForUser(chID, n.identity().ID) {
		logging.Audit("channel.history", logging.Denied, "actor", n.identity().ID, "target", chID, "remote", logging.Host(r.RemoteAddr))
		httpError(w, http.StatusForbidden, "not a member of this DM")
		return
	}
	before := r.URL.Query().Get("before")
	limit := 50
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 && l <= 200 {
		limit = l
	}
	msgs, err := n.db.ListMessages(chID, before, limit)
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
	if body.UserID == n.identity().ID {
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
	slog.Error("server error", "err", err, "request_id", w.Header().Get("X-Request-Id"))
	httpError(w, http.StatusInternalServerError, "server error")
}
