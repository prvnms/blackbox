package repository

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"blackbox/internal/models"
	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"
)

func TestNormalizeURL(t *testing.T) {
	got, err := NormalizeURL("HTTPS://Example.COM:443/path?q=1#part")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://example.com/path?q=1" {
		t.Fatalf("got %q", got)
	}
	if _, err = NormalizeURL("file:///etc/passwd"); err == nil {
		t.Fatal("expected unsupported scheme to fail")
	}
}

func TestRepositorySQLiteIntegration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	goose.SetDialect("sqlite3")
	if err = goose.Up(db, "../../migrations"); err != nil {
		t.Fatal(err)
	}
	r := &Repository{DB: db}
	ctx := context.Background()
	c, err := r.SaveCollection(ctx, models.Collection{Name: "Reading"})
	if err != nil {
		t.Fatal(err)
	}
	item, err := r.SaveItem(ctx, models.Item{URL: "https://example.com/a#top", Title: "Example"}, []string{"go", "reading"}, []int64{c.ID})
	if err != nil {
		t.Fatal(err)
	}
	if item.ID == 0 || len(item.Tags) != 2 || len(item.Collections) != 1 {
		t.Fatalf("unexpected saved item: %+v", item)
	}
	if _, err = r.SaveItem(ctx, models.Item{URL: "https://example.com/a", Title: "Duplicate"}, nil, nil); err == nil {
		t.Fatal("expected duplicate URL constraint")
	}
	note, err := r.SaveNote(ctx, models.Note{Title: "Thought", Body: "Markdown **works**", ItemIDs: []int64{item.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(note.ItemIDs) != 1 || note.ItemIDs[0] != item.ID {
		t.Fatalf("unexpected note association: %+v", note)
	}
	results, err := r.Search(ctx, "Markdown", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Kind != "note" {
		t.Fatalf("unexpected search results: %+v", results)
	}
}
