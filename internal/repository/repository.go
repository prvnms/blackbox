package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"blackbox/internal/models"
	"modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")
var ErrInvalidSearchQuery = errors.New("invalid search query")

type Repository struct{ DB *sql.DB }

func NormalizeURL(raw string) (string, error) {
	u, e := url.Parse(strings.TrimSpace(raw))
	if e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", fmt.Errorf("url must be an absolute http(s) URL")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	if (u.Scheme == "http" && strings.HasSuffix(u.Host, ":80")) || (u.Scheme == "https" && strings.HasSuffix(u.Host, ":443")) {
		u.Host = u.Hostname()
	}
	u.Fragment = ""
	return u.String(), nil
}

func (r *Repository) SaveItem(ctx context.Context, x models.Item, tagNames []string, collectionIDs []int64) (models.Item, error) {
	norm, e := NormalizeURL(x.URL)
	if e != nil {
		return x, e
	}
	tx, e := r.DB.BeginTx(ctx, nil)
	if e != nil {
		return x, e
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if x.ID == 0 {
		res, e := tx.ExecContext(ctx, `INSERT INTO items(url,normalized_url,title,description,site_name,favorite,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`, x.URL, norm, x.Title, x.Description, x.SiteName, x.Favorite, now, now)
		if e != nil {
			return x, e
		}
		x.ID, _ = res.LastInsertId()
		x.CreatedAt = now
	} else {
		res, e := tx.ExecContext(ctx, `UPDATE items SET url=?,normalized_url=?,title=?,description=?,site_name=?,favorite=?,updated_at=? WHERE id=?`, x.URL, norm, x.Title, x.Description, x.SiteName, x.Favorite, now, x.ID)
		if e != nil {
			return x, e
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return x, ErrNotFound
		}
		if _, e = tx.ExecContext(ctx, `DELETE FROM item_tags WHERE item_id=?`, x.ID); e != nil {
			return x, e
		}
		if _, e = tx.ExecContext(ctx, `DELETE FROM item_collections WHERE item_id=?`, x.ID); e != nil {
			return x, e
		}
	}
	for _, name := range tagNames {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO tags(name) VALUES(?) ON CONFLICT(name) DO NOTHING`, name); e != nil {
			return x, e
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO item_tags(item_id,tag_id) SELECT ?,id FROM tags WHERE name=?`, x.ID, name); e != nil {
			return x, e
		}
	}
	for _, id := range collectionIDs {
		if _, e = tx.ExecContext(ctx, `INSERT INTO item_collections(item_id,collection_id) VALUES(?,?)`, x.ID, id); e != nil {
			return x, e
		}
	}
	if e = tx.Commit(); e != nil {
		return x, e
	}
	return r.GetItem(ctx, x.ID)
}
func (r *Repository) GetItem(ctx context.Context, id int64) (models.Item, error) {
	var x models.Item
	var fav int
	e := r.DB.QueryRowContext(ctx, `SELECT id,url,title,description,site_name,favorite,created_at,updated_at FROM items WHERE id=?`, id).Scan(&x.ID, &x.URL, &x.Title, &x.Description, &x.SiteName, &fav, &x.CreatedAt, &x.UpdatedAt)
	if errors.Is(e, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	if e != nil {
		return x, e
	}
	x.Favorite = fav != 0
	x.Tags = []string{}
	x.Collections = []int64{}
	rows, e := r.DB.QueryContext(ctx, `SELECT t.name FROM tags t JOIN item_tags it ON it.tag_id=t.id WHERE it.item_id=? ORDER BY t.name`, id)
	if e != nil {
		return x, e
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if e = rows.Scan(&n); e != nil {
			return x, e
		}
		x.Tags = append(x.Tags, n)
	}
	rows, e = r.DB.QueryContext(ctx, `SELECT collection_id FROM item_collections WHERE item_id=? ORDER BY collection_id`, id)
	if e != nil {
		return x, e
	}
	defer rows.Close()
	for rows.Next() {
		var n int64
		if e = rows.Scan(&n); e != nil {
			return x, e
		}
		x.Collections = append(x.Collections, n)
	}
	return x, rows.Err()
}
func (r *Repository) ListItems(ctx context.Context, limit, offset int, favorite bool) ([]models.Item, error) {
	q := `SELECT id FROM items`
	args := []any{}
	if favorite {
		q += ` WHERE favorite=1`
	}
	q += ` ORDER BY updated_at DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, e := r.DB.QueryContext(ctx, q, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		ids = append(ids, id)
	}
	out := make([]models.Item, 0, len(ids))
	for _, id := range ids {
		x, e := r.GetItem(ctx, id)
		if e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
func (r *Repository) DeleteItem(ctx context.Context, id int64) error {
	res, e := r.DB.ExecContext(ctx, `DELETE FROM items WHERE id=?`, id)
	if e != nil {
		return e
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
func (r *Repository) Favorite(ctx context.Context, id int64, v bool) error {
	res, e := r.DB.ExecContext(ctx, `UPDATE items SET favorite=?,updated_at=? WHERE id=?`, v, time.Now().UTC().Format(time.RFC3339Nano), id)
	if e != nil {
		return e
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) SaveNote(ctx context.Context, x models.Note) (models.Note, error) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, e := r.DB.BeginTx(ctx, nil)
	if e != nil {
		return x, e
	}
	defer tx.Rollback()
	if x.ID == 0 {
		res, err := tx.ExecContext(ctx, `INSERT INTO notes(title,body,created_at,updated_at) VALUES(?,?,?,?)`, x.Title, x.Body, now, now)
		if err != nil {
			return x, err
		}
		x.ID, _ = res.LastInsertId()
		x.CreatedAt = now
	} else {
		res, err := tx.ExecContext(ctx, `UPDATE notes SET title=?,body=?,updated_at=? WHERE id=?`, x.Title, x.Body, now, x.ID)
		if err != nil {
			return x, err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return x, ErrNotFound
		}
		_, e = tx.ExecContext(ctx, `DELETE FROM item_notes WHERE note_id=?`, x.ID)
		if e != nil {
			return x, e
		}
	}
	for _, id := range x.ItemIDs {
		if _, e = tx.ExecContext(ctx, `INSERT INTO item_notes(item_id,note_id) VALUES(?,?)`, id, x.ID); e != nil {
			return x, e
		}
	}
	if e = tx.Commit(); e != nil {
		return x, e
	}
	return r.GetNote(ctx, x.ID)
}
func (r *Repository) GetNote(ctx context.Context, id int64) (models.Note, error) {
	var x models.Note
	e := r.DB.QueryRowContext(ctx, `SELECT id,title,body,created_at,updated_at FROM notes WHERE id=?`, id).Scan(&x.ID, &x.Title, &x.Body, &x.CreatedAt, &x.UpdatedAt)
	if errors.Is(e, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	if e != nil {
		return x, e
	}
	x.ItemIDs = []int64{}
	rows, e := r.DB.QueryContext(ctx, `SELECT item_id FROM item_notes WHERE note_id=? ORDER BY item_id`, id)
	if e != nil {
		return x, e
	}
	defer rows.Close()
	for rows.Next() {
		var n int64
		if e = rows.Scan(&n); e != nil {
			return x, e
		}
		x.ItemIDs = append(x.ItemIDs, n)
	}
	return x, rows.Err()
}
func (r *Repository) ListNotes(ctx context.Context, limit, offset int) ([]models.Note, error) {
	rows, e := r.DB.QueryContext(ctx, `
		SELECT page.id, page.title, page.body, page.created_at, page.updated_at, item_notes.item_id
		FROM (
			SELECT id, title, body, created_at, updated_at
			FROM notes
			ORDER BY updated_at DESC, id DESC
			LIMIT ? OFFSET ?
		) AS page
		LEFT JOIN item_notes ON item_notes.note_id = page.id
		ORDER BY page.updated_at DESC, page.id DESC, item_notes.item_id`, limit, offset)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := make([]models.Note, 0)
	for rows.Next() {
		var note models.Note
		var itemID sql.NullInt64
		if e = rows.Scan(&note.ID, &note.Title, &note.Body, &note.CreatedAt, &note.UpdatedAt, &itemID); e != nil {
			return nil, e
		}
		if len(out) == 0 || out[len(out)-1].ID != note.ID {
			note.ItemIDs = make([]int64, 0)
			out = append(out, note)
		}
		if itemID.Valid {
			last := len(out) - 1
			out[last].ItemIDs = append(out[last].ItemIDs, itemID.Int64)
		}
	}
	return out, rows.Err()
}
func (r *Repository) DeleteNote(ctx context.Context, id int64) error {
	res, e := r.DB.ExecContext(ctx, `DELETE FROM notes WHERE id=?`, id)
	if e != nil {
		return e
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) Search(ctx context.Context, q string, limit int) ([]models.SearchResult, error) {
	rows, e := r.DB.QueryContext(ctx, `SELECT kind,CAST(record_id AS INTEGER),title,snippet(search_index,3,'','…','…',12) FROM search_index WHERE search_index MATCH ? ORDER BY rank LIMIT ?`, q, limit)
	if e != nil {
		return nil, classifySearchError(q, e)
	}
	defer rows.Close()
	out := []models.SearchResult{}
	for rows.Next() {
		var x models.SearchResult
		if e = rows.Scan(&x.Kind, &x.ID, &x.Title, &x.Snippet); e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	if e = rows.Err(); e != nil {
		return nil, classifySearchError(q, e)
	}
	return out, nil
}

func classifySearchError(query string, err error) error {
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) || sqliteErr.Code()&0xff != 1 { // SQLITE_ERROR
		return err
	}

	message := strings.ToLower(sqliteErr.Error())
	if strings.Contains(message, "fts5: syntax error") ||
		strings.Contains(message, "unterminated string") ||
		strings.Contains(message, "expected integer, got") ||
		strings.Contains(message, "queries are not supported") ||
		strings.Contains(message, "unknown special query:") ||
		(strings.Contains(message, "no such column:") && hasUnknownFTSColumn(query)) {
		return ErrInvalidSearchQuery
	}
	return err
}

func hasUnknownFTSColumn(query string) bool {
	knownColumns := map[string]struct{}{
		"kind": {}, "record_id": {}, "title": {}, "content": {},
	}
	for _, token := range strings.Fields(query) {
		field, _, hasFilter := strings.Cut(token, ":")
		if !hasFilter {
			continue
		}
		field = strings.Trim(field, `{"'} `)
		if _, known := knownColumns[strings.ToLower(field)]; !known {
			return true
		}
	}
	return false
}

func (r *Repository) ListCollections(ctx context.Context) ([]models.Collection, error) {
	rows, e := r.DB.QueryContext(ctx, `SELECT id,name,description,created_at,updated_at FROM collections ORDER BY name`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []models.Collection{}
	for rows.Next() {
		var x models.Collection
		if e = rows.Scan(&x.ID, &x.Name, &x.Description, &x.CreatedAt, &x.UpdatedAt); e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (r *Repository) GetCollection(ctx context.Context, id int64) (models.Collection, error) {
	var x models.Collection
	err := r.DB.QueryRowContext(ctx, `SELECT id,name,description,created_at,updated_at FROM collections WHERE id=?`, id).Scan(&x.ID, &x.Name, &x.Description, &x.CreatedAt, &x.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	return x, err
}

func (r *Repository) ListTags(ctx context.Context) ([]models.Tag, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT id,name FROM tags ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Tag{}
	for rows.Next() {
		var x models.Tag
		if err = rows.Scan(&x.ID, &x.Name); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
func (r *Repository) SaveCollection(ctx context.Context, x models.Collection) (models.Collection, error) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if x.ID == 0 {
		res, e := r.DB.ExecContext(ctx, `INSERT INTO collections(name,description,created_at,updated_at) VALUES(?,?,?,?)`, x.Name, x.Description, now, now)
		if e != nil {
			return x, e
		}
		x.ID, _ = res.LastInsertId()
		x.CreatedAt = now
		x.UpdatedAt = now
	} else {
		res, e := r.DB.ExecContext(ctx, `UPDATE collections SET name=?,description=?,updated_at=? WHERE id=?`, x.Name, x.Description, now, x.ID)
		if e != nil {
			return x, e
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return x, ErrNotFound
		}
		x.UpdatedAt = now
	}
	return x, nil
}
func (r *Repository) DeleteCollection(ctx context.Context, id int64) error {
	res, e := r.DB.ExecContext(ctx, `DELETE FROM collections WHERE id=?`, id)
	if e != nil {
		return e
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
