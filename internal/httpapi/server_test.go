package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"blackbox/internal/models"
	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"
)

func newTestAPI(t *testing.T) (http.Handler, *sql.DB) {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "blackbox-test.db")
	db, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	if err := goose.SetDialect("sqlite3"); err != nil {
		t.Fatalf("set Goose dialect: %v", err)
	}
	if err := goose.Up(db, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	return New(db), db
}

func requestJSON(t *testing.T, handler http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("encode request: %v", err)
	}
	return requestRaw(handler, method, path, string(payload))
}

func requestRaw(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	return requestRawWithContext(context.Background(), handler, method, path, body)
}

func requestRawWithContext(ctx context.Context, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	return response
}

type trackingReadCloser struct {
	*bytes.Reader
	closed bool
}

func (body *trackingReadCloser) Close() error {
	body.closed = true
	return nil
}

func decodeResponse[T any](t *testing.T, response *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode response (status %d): %v; body: %s", response.Code, err, response.Body.String())
	}
	return value
}

func assertAPIError(t *testing.T, response *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d; body: %s", response.Code, status, response.Body.String())
	}
	var payload struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode error response: %v; body: %s", err, response.Body.String())
	}
	if payload.Error.Code != code {
		t.Fatalf("error code = %q, want %q", payload.Error.Code, code)
	}
	if payload.Error.Message == "" {
		t.Fatal("error message is empty")
	}
}

func createTestItem(t *testing.T, handler http.Handler, rawURL, title string, extra map[string]any) models.Item {
	t.Helper()
	body := map[string]any{"url": rawURL, "title": title}
	for key, value := range extra {
		body[key] = value
	}
	response := requestJSON(t, handler, http.MethodPost, "/api/v1/items", body)
	if response.Code != http.StatusCreated {
		t.Fatalf("create item: status = %d; body: %s", response.Code, response.Body.String())
	}
	return decodeResponse[models.Item](t, response)
}

func TestHealthEndpoint(t *testing.T) {
	handler, db := newTestAPI(t)
	response := requestRaw(handler, http.MethodGet, "/healthz", "")
	if response.Code != http.StatusOK {
		t.Fatalf("health status = %d, want 200", response.Code)
	}
	var payload map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode health response: %v", err)
	}
	if payload["status"] != "ok" {
		t.Fatalf("health status body = %q, want ok", payload["status"])
	}

	if err := db.Close(); err != nil {
		t.Fatalf("close test database: %v", err)
	}
	response = requestRaw(handler, http.MethodGet, "/healthz", "")
	assertAPIError(t, response, http.StatusServiceUnavailable, "database_unavailable")
	assertAPIError(t, requestRaw(handler, http.MethodGet, "/api/v1/items", ""), http.StatusInternalServerError, "internal_error")
}

func TestItemCRUDDuplicatesFavoritesAndTags(t *testing.T) {
	handler, _ := newTestAPI(t)

	collectionResponse := requestJSON(t, handler, http.MethodPost, "/api/v1/collections", map[string]any{
		"name": "Reading", "description": "To read",
	})
	if collectionResponse.Code != http.StatusCreated {
		t.Fatalf("create collection status = %d; body: %s", collectionResponse.Code, collectionResponse.Body.String())
	}
	collection := decodeResponse[models.Collection](t, collectionResponse)

	item := createTestItem(t, handler, "https://example.com/article#top", "Example", map[string]any{
		"tags": []string{"go", "reading"}, "collection_ids": []int64{collection.ID},
	})
	if item.ID == 0 || len(item.Tags) != 2 || len(item.Collections) != 1 || item.Collections[0] != collection.ID {
		t.Fatalf("unexpected created item: %+v", item)
	}

	response := requestRaw(handler, http.MethodGet, fmt.Sprintf("/api/v1/items/%d", item.ID), "")
	if response.Code != http.StatusOK {
		t.Fatalf("get item status = %d; body: %s", response.Code, response.Body.String())
	}
	got := decodeResponse[models.Item](t, response)
	if got.URL != item.URL || got.Title != "Example" {
		t.Fatalf("unexpected item detail: %+v", got)
	}

	response = requestJSON(t, handler, http.MethodPatch, fmt.Sprintf("/api/v1/items/%d", item.ID), map[string]any{
		"title": "Updated title", "description": "Updated description", "favorite": true,
		"tags": []string{"updated"}, "collection_ids": []int64{collection.ID},
	})
	if response.Code != http.StatusOK {
		t.Fatalf("patch item status = %d; body: %s", response.Code, response.Body.String())
	}
	got = decodeResponse[models.Item](t, response)
	if got.Title != "Updated title" || !got.Favorite || len(got.Tags) != 1 || got.Tags[0] != "updated" {
		t.Fatalf("item patch did not update fields and associations: %+v", got)
	}

	response = requestRaw(handler, http.MethodGet, "/api/v1/items?favorite=true", "")
	if response.Code != http.StatusOK {
		t.Fatalf("list favourites status = %d", response.Code)
	}
	items := decodeResponse[[]models.Item](t, response)
	if len(items) != 1 || items[0].ID != item.ID {
		t.Fatalf("favourite filter returned %+v", items)
	}

	response = requestRaw(handler, http.MethodPut, fmt.Sprintf("/api/v1/items/%d/favorite", item.ID), "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("set favourite status = %d", response.Code)
	}
	response = requestRaw(handler, http.MethodDelete, fmt.Sprintf("/api/v1/items/%d/favorite", item.ID), "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("clear favourite status = %d", response.Code)
	}

	response = requestRaw(handler, http.MethodGet, "/api/v1/tags", "")
	if response.Code != http.StatusOK {
		t.Fatalf("list tags status = %d", response.Code)
	}
	tags := decodeResponse[[]models.Tag](t, response)
	if len(tags) != 3 {
		t.Fatalf("tag list has %d entries, want 3: %+v", len(tags), tags)
	}

	duplicate := requestJSON(t, handler, http.MethodPost, "/api/v1/items", map[string]any{
		"url": "https://EXAMPLE.com/article", "title": "Duplicate",
	})
	assertAPIError(t, duplicate, http.StatusConflict, "duplicate_url")

	response = requestRaw(handler, http.MethodGet, "/api/v1/items", "")
	if response.Code != http.StatusOK || len(decodeResponse[[]models.Item](t, response)) != 1 {
		t.Fatalf("item listing failed: status %d; body: %s", response.Code, response.Body.String())
	}
	response = requestRaw(handler, http.MethodDelete, fmt.Sprintf("/api/v1/items/%d", item.ID), "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete item status = %d; body: %s", response.Code, response.Body.String())
	}
	assertAPIError(t, requestRaw(handler, http.MethodGet, fmt.Sprintf("/api/v1/items/%d", item.ID), ""), http.StatusNotFound, "not_found")
}

func TestItemRequestValidation(t *testing.T) {
	handler, _ := newTestAPI(t)
	tests := []struct {
		name string
		body string
		code string
	}{
		{name: "malformed JSON", body: `{"url":`, code: "invalid_json"},
		{name: "trailing JSON", body: `{"url":"https://example.com","title":"x"} {}`, code: "invalid_json"},
		{name: "unknown field", body: `{"url":"https://example.com","title":"x","extra":true}`, code: "invalid_json"},
		{name: "missing URL", body: `{"title":"x"}`, code: "validation_error"},
		{name: "unsupported URL scheme", body: `{"url":"ftp://example.com/file","title":"x"}`, code: "validation_error"},
		{name: "invalid collection reference", body: `{"url":"https://example.com","title":"x","collection_ids":[999]}`, code: "invalid_reference"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := requestRaw(handler, http.MethodPost, "/api/v1/items", test.body)
			assertAPIError(t, response, http.StatusBadRequest, test.code)
		})
	}

	assertAPIError(t, requestJSON(t, handler, http.MethodPost, "/api/v1/collections", map[string]any{"name": "  "}), http.StatusBadRequest, "validation_error")
	assertAPIError(t, requestRaw(handler, http.MethodGet, "/api/v1/items/not-an-id", ""), http.StatusBadRequest, "invalid_id")
	assertAPIError(t, requestRaw(handler, http.MethodGet, "/api/v1/search", ""), http.StatusBadRequest, "validation_error")

	largeBody := strings.Repeat("x", (1<<20)+1)
	response := requestJSON(t, handler, http.MethodPost, "/api/v1/notes", map[string]any{"body": largeBody})
	assertAPIError(t, response, http.StatusRequestEntityTooLarge, "body_too_large")

	response = requestJSON(t, handler, http.MethodPost, "/api/v1/notes", map[string]any{
		"title": "Invalid association", "body": "text", "item_ids": []int64{999},
	})
	assertAPIError(t, response, http.StatusBadRequest, "invalid_reference")
	list := requestRaw(handler, http.MethodGet, "/api/v1/notes", "")
	if list.Code != http.StatusOK || len(decodeResponse[[]models.Note](t, list)) != 0 {
		t.Fatalf("invalid note association left a partial note: status=%d body=%s", list.Code, list.Body.String())
	}
	assertAPIError(t, requestJSON(t, handler, http.MethodPost, "/api/v1/notes", map[string]any{}), http.StatusBadRequest, "validation_error")
}

func TestJSONBodyBelowAndAtLimit(t *testing.T) {
	handler, _ := newTestAPI(t)
	response := requestJSON(t, handler, http.MethodPost, "/api/v1/items", map[string]any{
		"url": "https://example.com/below-limit", "title": "Below limit",
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("valid JSON below limit: status=%d body=%s", response.Code, response.Body.String())
	}

	body := `{"url":"https://example.com/exact-limit","title":"At limit"}`
	if len(body) >= maxJSONBodyBytes {
		t.Fatal("test payload unexpectedly exceeds the configured body limit")
	}
	body += strings.Repeat(" ", maxJSONBodyBytes-len(body))
	if len(body) != maxJSONBodyBytes {
		t.Fatalf("exact-limit payload length = %d, want %d", len(body), maxJSONBodyBytes)
	}
	response = requestRaw(handler, http.MethodPost, "/api/v1/items", body)
	if response.Code != http.StatusCreated {
		t.Fatalf("valid JSON exactly at limit: status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestMalformedJSONRemainsBadRequest(t *testing.T) {
	handler, _ := newTestAPI(t)
	response := requestRaw(handler, http.MethodPost, "/api/v1/items", `{"url":`)
	assertAPIError(t, response, http.StatusBadRequest, "invalid_json")
}

func TestDecodeClosesRequestBody(t *testing.T) {
	handler, _ := newTestAPI(t)
	tests := []struct {
		name       string
		body       string
		statusCode int
	}{
		{name: "valid body", body: `{"url":"https://example.com/close-body","title":"Close"}`, statusCode: http.StatusCreated},
		{name: "empty body", body: "", statusCode: http.StatusBadRequest},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body := &trackingReadCloser{Reader: bytes.NewReader([]byte(test.body))}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/items", body)
			req.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != test.statusCode {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, test.statusCode, response.Body.String())
			}
			if test.name == "empty body" {
				assertAPIError(t, response, http.StatusBadRequest, "invalid_json")
			}
			if !body.closed {
				t.Fatal("request body was not closed")
			}
		})
	}
}

func TestCollectionCRUD(t *testing.T) {
	handler, _ := newTestAPI(t)
	created := requestJSON(t, handler, http.MethodPost, "/api/v1/collections", map[string]any{"name": "Ideas", "description": "Initial"})
	if created.Code != http.StatusCreated {
		t.Fatalf("create collection status = %d; body: %s", created.Code, created.Body.String())
	}
	collection := decodeResponse[models.Collection](t, created)
	assertAPIError(t, requestJSON(t, handler, http.MethodPost, "/api/v1/collections", map[string]any{"name": "ideas"}), http.StatusConflict, "duplicate_collection")

	response := requestJSON(t, handler, http.MethodPatch, fmt.Sprintf("/api/v1/collections/%d", collection.ID), map[string]any{"name": "Projects", "description": "Updated"})
	if response.Code != http.StatusOK {
		t.Fatalf("patch collection status = %d; body: %s", response.Code, response.Body.String())
	}
	got := decodeResponse[models.Collection](t, response)
	if got.Name != "Projects" || got.Description != "Updated" {
		t.Fatalf("unexpected collection update: %+v", got)
	}
	response = requestRaw(handler, http.MethodGet, fmt.Sprintf("/api/v1/collections/%d", collection.ID), "")
	if response.Code != http.StatusOK || decodeResponse[models.Collection](t, response).Name != "Projects" {
		t.Fatalf("get collection failed: status=%d body=%s", response.Code, response.Body.String())
	}
	response = requestRaw(handler, http.MethodGet, "/api/v1/collections", "")
	if response.Code != http.StatusOK || len(decodeResponse[[]models.Collection](t, response)) != 1 {
		t.Fatalf("list collections failed: status=%d body=%s", response.Code, response.Body.String())
	}

	item := createTestItem(t, handler, "https://example.com/collection", "Associated", map[string]any{"collection_ids": []int64{collection.ID}})
	response = requestRaw(handler, http.MethodDelete, fmt.Sprintf("/api/v1/collections/%d", collection.ID), "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete collection status = %d; body: %s", response.Code, response.Body.String())
	}
	response = requestRaw(handler, http.MethodGet, fmt.Sprintf("/api/v1/items/%d", item.ID), "")
	if response.Code != http.StatusOK || len(decodeResponse[models.Item](t, response).Collections) != 0 {
		t.Fatalf("collection deletion did not clear item association: status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestNoteCRUDAndAssociations(t *testing.T) {
	handler, _ := newTestAPI(t)
	item := createTestItem(t, handler, "https://example.com/note-link", "Linked item", nil)

	created := requestJSON(t, handler, http.MethodPost, "/api/v1/notes", map[string]any{
		"title": "First note", "body": "Markdown **body**", "item_ids": []int64{item.ID},
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create note status = %d; body: %s", created.Code, created.Body.String())
	}
	note := decodeResponse[models.Note](t, created)
	if len(note.ItemIDs) != 1 || note.ItemIDs[0] != item.ID {
		t.Fatalf("note association missing: %+v", note)
	}

	response := requestRaw(handler, http.MethodGet, fmt.Sprintf("/api/v1/notes/%d", note.ID), "")
	if response.Code != http.StatusOK || decodeResponse[models.Note](t, response).Body != "Markdown **body**" {
		t.Fatalf("get note failed: status=%d body=%s", response.Code, response.Body.String())
	}
	response = requestJSON(t, handler, http.MethodPatch, fmt.Sprintf("/api/v1/notes/%d", note.ID), map[string]any{
		"title": "Updated note", "body": "Updated Markdown", "item_ids": []int64{},
	})
	if response.Code != http.StatusOK {
		t.Fatalf("patch note status = %d; body: %s", response.Code, response.Body.String())
	}
	updated := decodeResponse[models.Note](t, response)
	if updated.Title != "Updated note" || updated.Body != "Updated Markdown" || len(updated.ItemIDs) != 0 {
		t.Fatalf("note update/association replacement failed: %+v", updated)
	}

	response = requestRaw(handler, http.MethodDelete, fmt.Sprintf("/api/v1/notes/%d", note.ID), "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete note status = %d", response.Code)
	}
	assertAPIError(t, requestRaw(handler, http.MethodGet, fmt.Sprintf("/api/v1/notes/%d", note.ID), ""), http.StatusNotFound, "not_found")

	cascadeNoteResponse := requestJSON(t, handler, http.MethodPost, "/api/v1/notes", map[string]any{
		"title": "Cascade note", "body": "Keep this note", "item_ids": []int64{item.ID},
	})
	if cascadeNoteResponse.Code != http.StatusCreated {
		t.Fatalf("create cascade note status = %d", cascadeNoteResponse.Code)
	}
	cascadeNote := decodeResponse[models.Note](t, cascadeNoteResponse)
	response = requestRaw(handler, http.MethodDelete, fmt.Sprintf("/api/v1/items/%d", item.ID), "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete associated item status = %d", response.Code)
	}
	response = requestRaw(handler, http.MethodGet, fmt.Sprintf("/api/v1/notes/%d", cascadeNote.ID), "")
	if response.Code != http.StatusOK || len(decodeResponse[models.Note](t, response).ItemIDs) != 0 {
		t.Fatalf("deleting an item did not clear note association: status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestNoteContentValidationOnCreateAndUpdate(t *testing.T) {
	handler, _ := newTestAPI(t)

	create := func(t *testing.T, payload map[string]any) models.Note {
		t.Helper()
		response := requestJSON(t, handler, http.MethodPost, "/api/v1/notes", payload)
		if response.Code != http.StatusCreated {
			t.Fatalf("create note status = %d; body: %s", response.Code, response.Body.String())
		}
		return decodeResponse[models.Note](t, response)
	}

	t.Run("title only is valid", func(t *testing.T) {
		note := create(t, map[string]any{"title": "Title only"})
		if note.Title != "Title only" || note.Body != "" {
			t.Fatalf("unexpected title-only note: %+v", note)
		}
	})
	t.Run("body only is valid", func(t *testing.T) {
		note := create(t, map[string]any{"body": "Body only"})
		if note.Title != "" || note.Body != "Body only" {
			t.Fatalf("unexpected body-only note: %+v", note)
		}
	})
	t.Run("whitespace in one field is allowed when the other has content", func(t *testing.T) {
		note := create(t, map[string]any{"title": " \t", "body": "Useful Markdown"})
		if note.Body != "Useful Markdown" {
			t.Fatalf("unexpected note: %+v", note)
		}
	})

	invalidCreatePayloads := []struct {
		name    string
		payload map[string]any
	}{
		{name: "omitted fields", payload: map[string]any{}},
		{name: "empty fields", payload: map[string]any{"title": "", "body": ""}},
		{name: "whitespace fields", payload: map[string]any{"title": " \t ", "body": "\n  "}},
		{name: "whitespace title only", payload: map[string]any{"title": " \t"}},
		{name: "whitespace body only", payload: map[string]any{"body": " \n"}},
	}
	for _, test := range invalidCreatePayloads {
		t.Run("reject create/"+test.name, func(t *testing.T) {
			response := requestJSON(t, handler, http.MethodPost, "/api/v1/notes", test.payload)
			assertAPIError(t, response, http.StatusBadRequest, "validation_error")
		})
	}

	t.Run("explicit empty string can clear one field", func(t *testing.T) {
		note := create(t, map[string]any{"title": "Existing title", "body": "Existing body"})
		response := requestJSON(t, handler, http.MethodPatch, fmt.Sprintf("/api/v1/notes/%d", note.ID), map[string]any{"title": ""})
		if response.Code != http.StatusOK {
			t.Fatalf("clear title while body remains status = %d; body: %s", response.Code, response.Body.String())
		}
		updated := decodeResponse[models.Note](t, response)
		if updated.Title != "" || updated.Body != "Existing body" {
			t.Fatalf("unexpected note after clearing title: %+v", updated)
		}

		response = requestJSON(t, handler, http.MethodPatch, fmt.Sprintf("/api/v1/notes/%d", note.ID), map[string]any{"body": ""})
		if response.Code != http.StatusBadRequest {
			t.Fatalf("clearing the final content should fail: status=%d body=%s", response.Code, response.Body.String())
		}
		assertAPIError(t, response, http.StatusBadRequest, "validation_error")
	})

	t.Run("reject update leaving only whitespace and preserve stored note", func(t *testing.T) {
		note := create(t, map[string]any{"title": "Keep title", "body": "Keep body"})
		response := requestJSON(t, handler, http.MethodPatch, fmt.Sprintf("/api/v1/notes/%d", note.ID), map[string]any{
			"title": " \t ", "body": "\n ",
		})
		assertAPIError(t, response, http.StatusBadRequest, "validation_error")

		response = requestRaw(handler, http.MethodGet, fmt.Sprintf("/api/v1/notes/%d", note.ID), "")
		if response.Code != http.StatusOK {
			t.Fatalf("get note after rejected update status = %d", response.Code)
		}
		unchanged := decodeResponse[models.Note](t, response)
		if unchanged.Title != "Keep title" || unchanged.Body != "Keep body" {
			t.Fatalf("rejected update changed the note: %+v", unchanged)
		}
	})

	t.Run("omitted fields are preserved on update", func(t *testing.T) {
		note := create(t, map[string]any{"title": "Original title", "body": "Original body"})
		response := requestJSON(t, handler, http.MethodPatch, fmt.Sprintf("/api/v1/notes/%d", note.ID), map[string]any{"title": "Updated title"})
		if response.Code != http.StatusOK {
			t.Fatalf("patch note status = %d; body: %s", response.Code, response.Body.String())
		}
		updated := decodeResponse[models.Note](t, response)
		if updated.Title != "Updated title" || updated.Body != "Original body" {
			t.Fatalf("omitted body was not preserved: %+v", updated)
		}
	})
}

func TestListNotesWithSingleConnection(t *testing.T) {
	handler, _ := newTestAPI(t)
	item := createTestItem(t, handler, "https://example.com/listed-note", "Linked item", nil)
	response := requestJSON(t, handler, http.MethodPost, "/api/v1/notes", map[string]any{
		"title": "Listed note", "body": "text", "item_ids": []int64{item.ID},
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create note status = %d", response.Code)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	response = requestRawWithContext(ctx, handler, http.MethodGet, "/api/v1/notes", "")
	if response.Code != http.StatusOK {
		t.Errorf("list notes status = %d, want 200; body=%s", response.Code, response.Body.String())
		return
	}
	notes := decodeResponse[[]models.Note](t, response)
	if len(notes) != 1 || notes[0].Title != "Listed note" || len(notes[0].ItemIDs) != 1 || notes[0].ItemIDs[0] != item.ID {
		t.Fatalf("unexpected notes list: %+v", notes)
	}
}

func TestMissingResourcesAndInvalidIDs(t *testing.T) {
	handler, _ := newTestAPI(t)
	missing := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/items/100", ""},
		{http.MethodPatch, "/api/v1/items/100", `{"title":"missing"}`},
		{http.MethodDelete, "/api/v1/items/100", ""},
		{http.MethodPut, "/api/v1/items/100/favorite", ""},
		{http.MethodDelete, "/api/v1/items/100/favorite", ""},
		{http.MethodGet, "/api/v1/notes/100", ""},
		{http.MethodPatch, "/api/v1/notes/100", `{"title":"missing"}`},
		{http.MethodDelete, "/api/v1/notes/100", ""},
		{http.MethodGet, "/api/v1/collections/100", ""},
		{http.MethodPatch, "/api/v1/collections/100", `{"name":"missing"}`},
		{http.MethodDelete, "/api/v1/collections/100", ""},
	}
	for _, test := range missing {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			assertAPIError(t, requestRaw(handler, test.method, test.path, test.body), http.StatusNotFound, "not_found")
		})
	}

	for _, path := range []string{"/api/v1/items/0", "/api/v1/notes/abc", "/api/v1/collections/-1"} {
		t.Run("invalid ID "+path, func(t *testing.T) {
			assertAPIError(t, requestRaw(handler, http.MethodGet, path, ""), http.StatusBadRequest, "invalid_id")
		})
	}
}

func TestSearchAndPagination(t *testing.T) {
	handler, _ := newTestAPI(t)
	createTestItem(t, handler, "https://example.com/search-item", "quasar bookmark", nil)
	response := requestJSON(t, handler, http.MethodPost, "/api/v1/notes", map[string]any{"title": "Quasar note", "body": "A note body"})
	if response.Code != http.StatusCreated {
		t.Fatalf("create searchable note status = %d", response.Code)
	}

	response = requestRaw(handler, http.MethodGet, "/api/v1/search?q=quasar", "")
	if response.Code != http.StatusOK {
		t.Fatalf("search status = %d; body: %s", response.Code, response.Body.String())
	}
	results := decodeResponse[[]models.SearchResult](t, response)
	if len(results) != 2 {
		t.Fatalf("search returned %d results, want 2: %+v", len(results), results)
	}
	kinds := map[string]bool{}
	for _, result := range results {
		kinds[result.Kind] = true
		if result.Title == "" || result.Snippet == "" {
			t.Errorf("search result missing title/snippet: %+v", result)
		}
	}
	if !kinds["item"] || !kinds["note"] {
		t.Fatalf("search did not return both entity kinds: %+v", kinds)
	}
	response = requestRaw(handler, http.MethodGet, "/api/v1/search?q=absentterm", "")
	if response.Code != http.StatusOK || len(decodeResponse[[]models.SearchResult](t, response)) != 0 {
		t.Fatalf("empty search result failed: status=%d body=%s", response.Code, response.Body.String())
	}
	for _, invalidQuery := range []string{`"`, "unknowncolumn:term"} {
		response = requestRaw(handler, http.MethodGet, "/api/v1/search?q="+url.QueryEscape(invalidQuery), "")
		assertAPIError(t, response, http.StatusBadRequest, "invalid_query")
	}

	for i := 0; i < 3; i++ {
		createTestItem(t, handler, fmt.Sprintf("https://example.com/page-%d", i), fmt.Sprintf("Page %d", i), nil)
	}
	for _, query := range []string{"?limit=1", "?limit=invalid&offset=invalid", "?limit=200"} {
		response = requestRaw(handler, http.MethodGet, "/api/v1/items"+query, "")
		if response.Code != http.StatusOK {
			t.Fatalf("list items %s status = %d", query, response.Code)
		}
		items := decodeResponse[[]models.Item](t, response)
		if query == "?limit=1" && len(items) != 1 {
			t.Fatalf("limit=1 returned %d items", len(items))
		}
		if query != "?limit=1" && len(items) != 4 {
			t.Fatalf("current fallback/clamp behavior for %s returned %d items", query, len(items))
		}
	}
}

func TestPatchPreservesOmittedItemFieldsAndAllowsClearing(t *testing.T) {
	handler, _ := newTestAPI(t)
	collectionResponse := requestJSON(t, handler, http.MethodPost, "/api/v1/collections", map[string]any{"name": "Patch collection"})
	if collectionResponse.Code != http.StatusCreated {
		t.Fatalf("create collection status = %d", collectionResponse.Code)
	}
	collection := decodeResponse[models.Collection](t, collectionResponse)
	item := createTestItem(t, handler, "https://example.com/patch-fields", "Original", map[string]any{
		"description": "Keep or clear", "site_name": "Example", "favorite": true,
		"tags": []string{"preserved"}, "collection_ids": []int64{collection.ID},
	})

	response := requestJSON(t, handler, http.MethodPatch, fmt.Sprintf("/api/v1/items/%d", item.ID), map[string]any{"title": "Changed"})
	if response.Code != http.StatusOK {
		t.Fatalf("patch item status = %d", response.Code)
	}
	updated := decodeResponse[models.Item](t, response)
	if !updated.Favorite || updated.Description != "Keep or clear" || updated.SiteName != "Example" || len(updated.Tags) != 1 || len(updated.Collections) != 1 {
		t.Errorf("PATCH changed omitted fields: %+v", updated)
	}

	response = requestJSON(t, handler, http.MethodPatch, fmt.Sprintf("/api/v1/items/%d", item.ID), map[string]any{"favorite": false})
	if response.Code != http.StatusOK {
		t.Fatalf("set favorite false status = %d", response.Code)
	}
	updated = decodeResponse[models.Item](t, response)
	if updated.Favorite {
		t.Errorf("explicit favorite=false was ignored: %+v", updated)
	}

	response = requestJSON(t, handler, http.MethodPatch, fmt.Sprintf("/api/v1/items/%d", item.ID), map[string]any{
		"title": "", "description": "", "site_name": "", "tags": []string{}, "collection_ids": []int64{},
	})
	if response.Code != http.StatusOK {
		t.Fatalf("clear fields status = %d; body: %s", response.Code, response.Body.String())
	}
	updated = decodeResponse[models.Item](t, response)
	if updated.Title != "" || updated.Description != "" || updated.SiteName != "" || len(updated.Tags) != 0 || len(updated.Collections) != 0 || updated.Favorite {
		t.Errorf("explicit empty values were not applied: %+v", updated)
	}

	for _, field := range []string{"url", "title", "description", "site_name", "favorite", "tags", "collection_ids"} {
		t.Run("null "+field, func(t *testing.T) {
			body := fmt.Sprintf(`{%q:null}`, field)
			response := requestRaw(handler, http.MethodPatch, fmt.Sprintf("/api/v1/items/%d", item.ID), body)
			assertAPIError(t, response, http.StatusBadRequest, "validation_error")
		})
	}

	for _, rawURL := range []string{`{"url":""}`, `{"url":"ftp://example.com"}`} {
		response = requestRaw(handler, http.MethodPatch, fmt.Sprintf("/api/v1/items/%d", item.ID), rawURL)
		assertAPIError(t, response, http.StatusBadRequest, "validation_error")
	}
}

func TestSearchDatabaseFailureUsesServerError(t *testing.T) {
	handler, db := newTestAPI(t)
	if err := db.Close(); err != nil {
		t.Fatalf("close test database: %v", err)
	}
	response := requestRaw(handler, http.MethodGet, "/api/v1/search?q=anything", "")
	assertAPIError(t, response, http.StatusInternalServerError, "internal_error")
	if strings.Contains(response.Body.String(), "database is closed") || strings.Contains(response.Body.String(), "sqlite") {
		t.Fatalf("internal database detail leaked in response: %s", response.Body.String())
	}
}

func TestUnsupportedMethodUsesAPIErrorShape(t *testing.T) {
	handler, _ := newTestAPI(t)
	tests := []struct {
		method string
		path   string
		allow  string
	}{
		{http.MethodPost, "/healthz", "GET, HEAD"},
		{http.MethodPatch, "/api/v1/items", "GET, HEAD, POST"},
		{http.MethodPost, "/api/v1/items/42", "DELETE, GET, HEAD, PATCH"},
		{http.MethodGet, "/api/v1/items/42/favorite", "DELETE, PUT"},
		{http.MethodPut, "/api/v1/notes", "GET, HEAD, POST"},
		{http.MethodPut, "/api/v1/notes/42", "DELETE, GET, HEAD, PATCH"},
		{http.MethodDelete, "/api/v1/collections", "GET, HEAD, POST"},
		{http.MethodPost, "/api/v1/collections/42", "DELETE, GET, HEAD, PATCH"},
		{http.MethodPost, "/api/v1/tags", "GET, HEAD"},
		{http.MethodPost, "/api/v1/search", "GET, HEAD"},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			response := requestRaw(handler, test.method, test.path, "")
			assertAPIError(t, response, http.StatusMethodNotAllowed, "method_not_allowed")
			if got := response.Header().Get("Allow"); got != test.allow {
				t.Errorf("Allow header = %q, want %q", got, test.allow)
			}
			if got := response.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
				t.Errorf("Content-Type = %q, want application/json", got)
			}
		})
	}

	response := requestRaw(handler, http.MethodPost, "/api/v1/unknown", "")
	if response.Code != http.StatusNotFound {
		t.Errorf("unknown route status = %d, want 404", response.Code)
	}
}

func TestOversizedJSONRequest(t *testing.T) {
	handler, _ := newTestAPI(t)
	body := `{"url":"https://example.com","title":"` + strings.Repeat("x", (2<<20)+1) + `"}`
	response := requestRaw(handler, http.MethodPost, "/api/v1/items", body)
	assertAPIError(t, response, http.StatusRequestEntityTooLarge, "body_too_large")

	validJSON := `{"url":"https://example.com/trailing-limit","title":"Trailing"}`
	body = validJSON + strings.Repeat(" ", maxJSONBodyBytes-len(validJSON)+1)
	response = requestRaw(handler, http.MethodPost, "/api/v1/items", body)
	assertAPIError(t, response, http.StatusRequestEntityTooLarge, "body_too_large")
	if bytes.Contains(response.Body.Bytes(), []byte("invalid_json")) {
		t.Errorf("oversized request was reported as malformed JSON: %s", response.Body.String())
	}
}
