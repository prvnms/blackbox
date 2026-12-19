package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"blackbox/internal/fetcher"
	"blackbox/internal/models"
	"blackbox/internal/repository"
)

type Server struct{ repo *repository.Repository }

func New(db *sql.DB) http.Handler {
	s := &Server{repo: &repository.Repository{DB: db}}
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", s.health)
	m.HandleFunc("GET /api/v1/items", s.items)
	m.HandleFunc("POST /api/v1/items", s.items)
	m.HandleFunc("GET /api/v1/items/{id}", s.item)
	m.HandleFunc("PATCH /api/v1/items/{id}", s.item)
	m.HandleFunc("DELETE /api/v1/items/{id}", s.item)
	m.HandleFunc("PUT /api/v1/items/{id}/favorite", s.favorite)
	m.HandleFunc("DELETE /api/v1/items/{id}/favorite", s.favorite)
	m.HandleFunc("GET /api/v1/notes", s.notes)
	m.HandleFunc("POST /api/v1/notes", s.notes)
	m.HandleFunc("GET /api/v1/notes/{id}", s.note)
	m.HandleFunc("PATCH /api/v1/notes/{id}", s.note)
	m.HandleFunc("DELETE /api/v1/notes/{id}", s.note)
	m.HandleFunc("GET /api/v1/collections", s.collections)
	m.HandleFunc("POST /api/v1/collections", s.collections)
	m.HandleFunc("GET /api/v1/collections/{id}", s.collection)
	m.HandleFunc("PATCH /api/v1/collections/{id}", s.collection)
	m.HandleFunc("DELETE /api/v1/collections/{id}", s.collection)
	m.HandleFunc("GET /api/v1/tags", s.tags)
	m.HandleFunc("GET /api/v1/search", s.search)

	// Methodless patterns are less specific than the method-specific routes.
	// ServeMux therefore dispatches supported methods normally and sends only
	// unsupported methods through these JSON 405 handlers.
	registerMethodNotAllowed(m, "/healthz", http.MethodGet, http.MethodHead)
	registerMethodNotAllowed(m, "/api/v1/items", http.MethodGet, http.MethodHead, http.MethodPost)
	registerMethodNotAllowed(m, "/api/v1/items/{id}", http.MethodDelete, http.MethodGet, http.MethodHead, http.MethodPatch)
	registerMethodNotAllowed(m, "/api/v1/items/{id}/favorite", http.MethodDelete, http.MethodPut)
	registerMethodNotAllowed(m, "/api/v1/notes", http.MethodGet, http.MethodHead, http.MethodPost)
	registerMethodNotAllowed(m, "/api/v1/notes/{id}", http.MethodDelete, http.MethodGet, http.MethodHead, http.MethodPatch)
	registerMethodNotAllowed(m, "/api/v1/collections", http.MethodGet, http.MethodHead, http.MethodPost)
	registerMethodNotAllowed(m, "/api/v1/collections/{id}", http.MethodDelete, http.MethodGet, http.MethodHead, http.MethodPatch)
	registerMethodNotAllowed(m, "/api/v1/tags", http.MethodGet, http.MethodHead)
	registerMethodNotAllowed(m, "/api/v1/search", http.MethodGet, http.MethodHead)
	return recoverer(m)
}

func registerMethodNotAllowed(mux *http.ServeMux, pattern string, methods ...string) {
	allow := strings.Join(methods, ", ")
	mux.HandleFunc(pattern, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Allow", allow)
		methodNotAllowed(w)
	})
}

func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				log.Printf("http panic: %v", v)
				writeError(w, 500, "internal_error", "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if e := s.repo.DB.PingContext(ctx); e != nil {
		writeError(w, 503, "database_unavailable", "database unavailable")
		return
	}
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

type itemInput struct {
	URL           string   `json:"url"`
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	SiteName      string   `json:"site_name"`
	Favorite      bool     `json:"favorite"`
	Tags          []string `json:"tags"`
	CollectionIDs []int64  `json:"collection_ids"`
}

const maxJSONBodyBytes = 2 << 20

type patchValue[T any] struct {
	set   bool
	null  bool
	value T
}

func (field *patchValue[T]) UnmarshalJSON(data []byte) error {
	field.set = true
	data = bytes.TrimSpace(data)
	if bytes.Equal(data, []byte("null")) {
		field.null = true
		return nil
	}
	return json.Unmarshal(data, &field.value)
}

type itemPatchInput struct {
	URL           patchValue[string]   `json:"url"`
	Title         patchValue[string]   `json:"title"`
	Description   patchValue[string]   `json:"description"`
	SiteName      patchValue[string]   `json:"site_name"`
	Favorite      patchValue[bool]     `json:"favorite"`
	Tags          patchValue[[]string] `json:"tags"`
	CollectionIDs patchValue[[]int64]  `json:"collection_ids"`
}

func (s *Server) items(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		limit, offset := page(r)
		xs, e := s.repo.ListItems(r.Context(), limit, offset, r.URL.Query().Get("favorite") == "true")
		if e != nil {
			internal(w, e)
			return
		}
		writeJSON(w, 200, xs)
	case http.MethodPost:
		var in itemInput
		if !decode(w, r, &in) {
			return
		}
		if strings.TrimSpace(in.URL) == "" {
			writeError(w, 400, "validation_error", "url is required")
			return
		}
		x := models.Item{URL: in.URL, Title: in.Title, Description: in.Description, SiteName: in.SiteName, Favorite: in.Favorite}
		if x.Title == "" {
			if md, e := fetcher.Fetch(r.Context(), x.URL); e == nil {
				x.Title = md.Title
				x.Description = choose(x.Description, md.Description)
				x.SiteName = md.SiteName
			}
		}
		saved, e := s.repo.SaveItem(r.Context(), x, in.Tags, in.CollectionIDs)
		if e != nil {
			if strings.Contains(strings.ToLower(e.Error()), "unique") {
				writeError(w, 409, "duplicate_url", "an item with this URL already exists")
				return
			}
			if strings.Contains(strings.ToLower(e.Error()), "foreign key") {
				writeError(w, 400, "invalid_reference", "one or more collection IDs do not exist")
				return
			}
			if strings.Contains(e.Error(), "url must") {
				writeError(w, 400, "validation_error", e.Error())
				return
			}
			internal(w, e)
			return
		}
		writeJSON(w, 201, saved)
	default:
		methodNotAllowed(w)
	}
}
func (s *Server) item(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		writeError(w, 400, "invalid_id", "id must be a positive integer")
		return
	}
	switch r.Method {
	case http.MethodGet:
		x, e := s.repo.GetItem(r.Context(), id)
		if e != nil {
			notFoundOrInternal(w, e)
			return
		}
		writeJSON(w, 200, x)
	case http.MethodDelete:
		if e = s.repo.DeleteItem(r.Context(), id); e != nil {
			notFoundOrInternal(w, e)
			return
		}
		w.WriteHeader(204)
	case http.MethodPatch:
		old, e := s.repo.GetItem(r.Context(), id)
		if e != nil {
			notFoundOrInternal(w, e)
			return
		}
		var in itemPatchInput
		if !decode(w, r, &in) {
			return
		}
		if in.URL.null || in.Title.null || in.Description.null || in.SiteName.null || in.Favorite.null || in.Tags.null || in.CollectionIDs.null {
			writeError(w, http.StatusBadRequest, "validation_error", "PATCH fields cannot be null; omit a field to preserve it")
			return
		}

		if in.URL.set {
			old.URL = in.URL.value
		}
		if in.Title.set {
			old.Title = in.Title.value
		}
		if in.Description.set {
			old.Description = in.Description.value
		}
		if in.SiteName.set {
			old.SiteName = in.SiteName.value
		}
		if in.Favorite.set {
			old.Favorite = in.Favorite.value
		}

		tags := old.Tags
		if in.Tags.set {
			tags = in.Tags.value
		}
		collections := old.Collections
		if in.CollectionIDs.set {
			collections = in.CollectionIDs.value
		}
		x, e := s.repo.SaveItem(r.Context(), old, tags, collections)
		if e != nil {
			if strings.Contains(strings.ToLower(e.Error()), "unique") {
				writeError(w, 409, "duplicate_url", "an item with this URL already exists")
				return
			}
			if strings.Contains(strings.ToLower(e.Error()), "foreign key") {
				writeError(w, 400, "invalid_reference", "one or more collection IDs do not exist")
				return
			}
			if strings.Contains(e.Error(), "url must") {
				writeError(w, 400, "validation_error", e.Error())
				return
			}
			internal(w, e)
			return
		}
		writeJSON(w, 200, x)
	default:
		methodNotAllowed(w)
	}
}
func (s *Server) favorite(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		writeError(w, 400, "invalid_id", "id must be a positive integer")
		return
	}
	e = s.repo.Favorite(r.Context(), id, r.Method == http.MethodPut)
	if e != nil {
		notFoundOrInternal(w, e)
		return
	}
	w.WriteHeader(204)
}

type noteInput struct {
	Title   string  `json:"title"`
	Body    string  `json:"body"`
	ItemIDs []int64 `json:"item_ids"`
}

type notePatchInput struct {
	Title   *string `json:"title"`
	Body    *string `json:"body"`
	ItemIDs []int64 `json:"item_ids"`
}

func hasNoteContent(title, body string) bool {
	return strings.TrimSpace(title) != "" || strings.TrimSpace(body) != ""
}

func writeNoteContentValidationError(w http.ResponseWriter) {
	writeError(w, http.StatusBadRequest, "validation_error", "note must have a non-empty title or body")
}

func (s *Server) notes(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		l, o := page(r)
		x, e := s.repo.ListNotes(r.Context(), l, o)
		if e != nil {
			internal(w, e)
			return
		}
		writeJSON(w, 200, x)
		return
	}
	var in noteInput
	if !decode(w, r, &in) {
		return
	}
	if len(in.Body) > 1<<20 {
		writeError(w, 413, "body_too_large", "note body exceeds 1 MiB")
		return
	}
	if !hasNoteContent(in.Title, in.Body) {
		writeNoteContentValidationError(w)
		return
	}
	x, e := s.repo.SaveNote(r.Context(), models.Note{Title: in.Title, Body: in.Body, ItemIDs: in.ItemIDs})
	if e != nil {
		if strings.Contains(strings.ToLower(e.Error()), "foreign key") {
			writeError(w, 400, "invalid_reference", "one or more item IDs do not exist")
			return
		}
		internal(w, e)
		return
	}
	writeJSON(w, 201, x)
}
func (s *Server) note(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		writeError(w, 400, "invalid_id", "id must be a positive integer")
		return
	}
	switch r.Method {
	case http.MethodGet:
		x, e := s.repo.GetNote(r.Context(), id)
		if e != nil {
			notFoundOrInternal(w, e)
			return
		}
		writeJSON(w, 200, x)
	case http.MethodDelete:
		if e = s.repo.DeleteNote(r.Context(), id); e != nil {
			notFoundOrInternal(w, e)
			return
		}
		w.WriteHeader(204)
	case http.MethodPatch:
		old, e := s.repo.GetNote(r.Context(), id)
		if e != nil {
			notFoundOrInternal(w, e)
			return
		}
		var in notePatchInput
		if !decode(w, r, &in) {
			return
		}
		if in.Title != nil {
			old.Title = *in.Title
		}
		if in.Body != nil {
			old.Body = *in.Body
		}
		if !hasNoteContent(old.Title, old.Body) {
			writeNoteContentValidationError(w)
			return
		}
		if in.ItemIDs != nil {
			old.ItemIDs = in.ItemIDs
		}
		x, e := s.repo.SaveNote(r.Context(), models.Note{ID: id, Title: old.Title, Body: old.Body, ItemIDs: old.ItemIDs})
		if e != nil {
			if strings.Contains(strings.ToLower(e.Error()), "foreign key") {
				writeError(w, 400, "invalid_reference", "one or more item IDs do not exist")
				return
			}
			internal(w, e)
			return
		}
		writeJSON(w, 200, x)
	default:
		methodNotAllowed(w)
	}
}

type collectionInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (s *Server) collections(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		x, e := s.repo.ListCollections(r.Context())
		if e != nil {
			internal(w, e)
			return
		}
		writeJSON(w, 200, x)
		return
	}
	var in collectionInput
	if !decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		writeError(w, 400, "validation_error", "name is required")
		return
	}
	x, e := s.repo.SaveCollection(r.Context(), models.Collection{Name: in.Name, Description: in.Description})
	if e != nil {
		if strings.Contains(strings.ToLower(e.Error()), "unique") {
			writeError(w, 409, "duplicate_collection", "collection name already exists")
			return
		}
		internal(w, e)
		return
	}
	writeJSON(w, 201, x)
}

func (s *Server) tags(w http.ResponseWriter, r *http.Request) {
	x, err := s.repo.ListTags(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, x)
}
func (s *Server) collection(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		writeError(w, 400, "invalid_id", "id must be a positive integer")
		return
	}
	if r.Method == http.MethodGet {
		x, err := s.repo.GetCollection(r.Context(), id)
		if err != nil {
			notFoundOrInternal(w, err)
			return
		}
		writeJSON(w, http.StatusOK, x)
		return
	}
	if r.Method == http.MethodDelete {
		e = s.repo.DeleteCollection(r.Context(), id)
		if e != nil {
			notFoundOrInternal(w, e)
			return
		}
		w.WriteHeader(204)
		return
	}
	var in collectionInput
	if !decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		writeError(w, 400, "validation_error", "name is required")
		return
	}
	x, e := s.repo.SaveCollection(r.Context(), models.Collection{ID: id, Name: in.Name, Description: in.Description})
	if e != nil {
		if errors.Is(e, repository.ErrNotFound) {
			writeError(w, 404, "not_found", "collection not found")
			return
		}
		if strings.Contains(strings.ToLower(e.Error()), "unique") {
			writeError(w, 409, "duplicate_collection", "collection name already exists")
			return
		}
		internal(w, e)
		return
	}
	writeJSON(w, 200, x)
}
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeError(w, 400, "validation_error", "q is required")
		return
	}
	l, _ := page(r)
	xs, e := s.repo.Search(r.Context(), q, l)
	if e != nil {
		if errors.Is(e, repository.ErrInvalidSearchQuery) {
			writeError(w, http.StatusBadRequest, "invalid_query", "search query is invalid")
			return
		}
		internal(w, e)
		return
	}
	writeJSON(w, 200, xs)
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	defer r.Body.Close()

	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return writeJSONDecodeError(w, err)
	}
	if err := d.Decode(&struct{}{}); err != io.EOF {
		if err != nil {
			return writeJSONDecodeError(w, err)
		}
		writeError(w, 400, "invalid_json", "request must contain one JSON value")
		return false
	}
	return true
}

func writeJSONDecodeError(w http.ResponseWriter, err error) bool {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "request body exceeds 2 MiB")
		return false
	}
	writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
	return false
}

func page(r *http.Request) (int, int) {
	l := 50
	o := 0
	if n, e := strconv.Atoi(r.URL.Query().Get("limit")); e == nil && n > 0 {
		l = n
	}
	if l > 100 {
		l = 100
	}
	if n, e := strconv.Atoi(r.URL.Query().Get("offset")); e == nil && n >= 0 {
		o = n
	}
	return l, o
}
func pathID(r *http.Request) (int64, error) {
	id, e := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if e != nil || id < 1 {
		return 0, fmt.Errorf("invalid id")
	}
	return id, nil
}
func choose(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}
func internal(w http.ResponseWriter, e error) {
	log.Printf("request failed: %v", e)
	writeError(w, 500, "internal_error", "internal server error")
}
func notFoundOrInternal(w http.ResponseWriter, e error) {
	if errors.Is(e, repository.ErrNotFound) {
		writeError(w, 404, "not_found", "resource not found")
	} else {
		internal(w, e)
	}
}
func methodNotAllowed(w http.ResponseWriter) {
	writeError(w, 405, "method_not_allowed", "method not allowed")
}
