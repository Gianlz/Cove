package store

type Friend struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Addr   string `json:"addr"`
	Online bool   `json:"online"` // running the cove app right now
	// Tailnet is not stored: the API fills it from live `tailscale status`
	// (device reachable on the tailnet, cove app maybe closed).
	Tailnet bool `json:"tailnet"`
}

type Channel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"` // text | dm
}

type BlobInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	MIME   string `json:"mime"`
	Origin string `json:"origin"` // announce address of the node that holds the bytes
}

type Message struct {
	ID         string    `json:"id"`
	ChannelID  string    `json:"channel_id"`
	SenderID   string    `json:"sender_id"`
	SenderName string    `json:"sender_name"`
	Kind       string    `json:"kind"` // text | image | file
	Body       string    `json:"body"`
	CreatedAt  int64     `json:"created_at"`
	Blob       *BlobInfo `json:"blob,omitempty"`
}
