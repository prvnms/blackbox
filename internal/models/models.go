package models

// Item is a saved webpage and its organization metadata.
type Item struct {
	ID          int64    `json:"id"`
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	SiteName    string   `json:"site_name"`
	Favorite    bool     `json:"favorite"`
	Tags        []string `json:"tags"`
	Collections []int64  `json:"collection_ids"`
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
}

// Note is a Markdown document optionally associated with saved items.
type Note struct {
	ID        int64   `json:"id"`
	Title     string  `json:"title"`
	Body      string  `json:"body"`
	ItemIDs   []int64 `json:"item_ids"`
	CreatedAt string  `json:"created_at"`
	UpdatedAt string  `json:"updated_at"`
}

// Collection groups saved items.
type Collection struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// SearchResult is a matching item or note returned by full-text search.
type SearchResult struct {
	Kind    string `json:"kind"`
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
}

// Tag labels saved items.
type Tag struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
