package release

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

func BrokerURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return nil, errors.New("broker URL must be an HTTPS origin or path prefix")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u, nil
}

func Subscribe(ctx context.Context, broker *url.URL, token, channel, repo string, key ed25519.PublicKey, receive func(Manifest)) {
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	dialer := *websocket.DefaultDialer
	dialer.HandshakeTimeout = 10 * time.Second
	subscribe(ctx, broker, token, channel, repo, key, receive, client, dialer)
}

func subscribe(ctx context.Context, broker *url.URL, token, channel, repo string, key ed25519.PublicKey,
	receive func(Manifest), client *http.Client, dialer websocket.Dialer) {
	headers := http.Header{"Authorization": {"Bearer " + token}}
	socket := *broker
	socket.Scheme = "wss"
	socket = *socket.JoinPath("events")
	latest := broker.JoinPath("latest", channel)
	var etag string
	syncState := func() error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, latest.String(), nil)
		if err != nil {
			return err
		}
		req.Header = headers.Clone()
		req.Header.Set("If-None-Match", etag)
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusNotModified:
			if etag == "" {
				return errors.New("broker returned 304 without cached state")
			}
			return nil
		case http.StatusNoContent:
			etag = ""
			return nil
		case http.StatusOK:
			data, err := ReadLimited(resp.Body, MaxMetadata)
			if err != nil {
				return err
			}
			m, err := Verify(data, key, repo)
			if err != nil || m.Channel != channel {
				return errors.New("broker returned invalid release state")
			}
			receive(m)
			etag = resp.Header.Get("ETag")
			return nil
		default:
			return fmt.Errorf("broker state returned %d", resp.StatusCode)
		}
	}
	// Recover existing state even if the notification socket is unavailable at startup.
	if err := syncState(); err != nil && ctx.Err() == nil {
		slog.Warn("initial release synchronization failed", "error", err)
	}
	connect := func() (bool, error) {
		conn, response, err := dialer.DialContext(ctx, socket.String(), headers)
		if err != nil {
			if response != nil {
				response.Body.Close()
			}
			return false, err
		}
		defer conn.Close()
		stop := context.AfterFunc(ctx, func() { conn.Close() })
		defer stop()
		conn.SetReadLimit(4096)
		conn.SetReadDeadline(time.Now().Add(time.Minute))
		conn.SetPingHandler(func(data string) error {
			conn.SetReadDeadline(time.Now().Add(time.Minute))
			return conn.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(5*time.Second))
		})
		synchronized := false
		for {
			var event Event
			if err := conn.ReadJSON(&event); err != nil {
				return synchronized, err
			}
			if event.Type == "update.sync" || event.Type == "update.available" {
				// Always synchronize the selected channel. Another channel can have
				// occupied the broker's queue when our channel was published.
				if err := syncState(); err != nil {
					return synchronized, err
				}
				synchronized = true
			}
		}
	}
	for delay := time.Second; ctx.Err() == nil; delay = min(delay*2, time.Minute) {
		start := time.Now()
		synced, err := connect()
		if ctx.Err() != nil {
			return
		}
		if synced && time.Since(start) > time.Minute {
			delay = time.Second
		}
		slog.Warn("release connection interrupted", "error", err)
		timer := time.NewTimer(delay/2 + time.Duration(rand.Int64N(int64(delay))))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
