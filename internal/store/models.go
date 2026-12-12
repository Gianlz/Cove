package store

type Friend struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Pubkey      string   `json:"pubkey"`       // pinned TLS fingerprint; "" = legacy friend, needs re-link
	Addrs       []string `json:"addrs"`        // "[v6]:port" strings, newest known set
	AddrsSeq    int64    `json:"-"`            // version of Addrs; higher wins
	Online      bool     `json:"online"`       // connected right now
	NeedsRelink bool     `json:"needs_relink"` // Pubkey == ""; filled by the store readers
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
	Origin string `json:"origin"` // user id of the node that holds the bytes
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
