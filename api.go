package main

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

var channelNameRe = regexp.MustCompile(`^[a-z0-9-]{2,32}$`)

type channelOut struct {
	Channel
	Peer *User `json:"peer,omitempty"` // DM display partner
}

func (a *App) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := a.db.listUsers()
	if err != nil {
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (a *App) listChannels(w http.ResponseWriter, r *http.Request) {
	u := userOf(r)
	channels, err := a.db.channelsForUser(u.ID)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}
	out := make([]channelOut, 0, len(channels))
	for _, ch := range channels {
		var peer *User
		if ch.Kind == "dm" {
			peer, err = a.db.dmPartner(ch.ID, u.ID)
			if err != nil {
				httpError(w, http.StatusInternalServerError, "server error")
				return
			}
		}
		out = append(out, channelOut{Channel: ch, Peer: peer})
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *App) createChannel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := jsonDecode(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	name := strings.ToLower(body.Name)
	if !channelNameRe.MatchString(name) {
		httpError(w, http.StatusBadRequest, "channel names: 2-32 chars, lowercase letters, numbers, dashes")
		return
	}
	if existing, _ := a.db.channelByName(name); existing != nil {
		httpError(w, http.StatusConflict, "channel name taken")
		return
	}
	ch, err := a.db.createChannel(name)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}
	writeJSON(w, http.StatusOK, ch)
}

func (a *App) history(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpError(w, http.StatusBadRequest, "bad channel id")
		return
	}
	ch, err := a.db.channelByID(id)
	if err != nil || ch == nil {
		httpError(w, http.StatusNotFound, "channel not found")
		return
	}
	u := userOf(r)
	if ch.Kind == "dm" {
		ok, err := a.db.isChannelMember(ch.ID, u.ID)
		if err != nil || !ok {
			httpError(w, http.StatusForbidden, "not a member of this DM")
			return
		}
	}

	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	limit := 50
	if l, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && l > 0 && l <= 100 {
		limit = l
	}
	msgs, err := a.db.listMessages(ch.ID, before, limit)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}
	writeJSON(w, http.StatusOK, msgs)
}

func (a *App) startDM(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UserID int64 `json:"user_id"`
	}
	if err := jsonDecode(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	u := userOf(r)
	if body.UserID == u.ID {
		httpError(w, http.StatusBadRequest, "can't DM yourself")
		return
	}
	target, err := a.db.userByID(body.UserID)
	if err != nil || target == nil {
		httpError(w, http.StatusNotFound, "user not found")
		return
	}
	ch, err := a.db.getOrCreateDM(u.ID, body.UserID)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "server error")
		return
	}
	writeJSON(w, http.StatusOK, ch)
}
