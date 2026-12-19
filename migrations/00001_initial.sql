-- +goose Up
PRAGMA foreign_keys = ON;

CREATE TABLE items (
    id INTEGER PRIMARY KEY,
    url TEXT NOT NULL,
    normalized_url TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    site_name TEXT NOT NULL DEFAULT '',
    favorite INTEGER NOT NULL DEFAULT 0 CHECK (favorite IN (0, 1)),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX items_updated_at_idx ON items(updated_at DESC);
CREATE INDEX items_favorite_idx ON items(favorite);

CREATE TABLE tags (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL UNIQUE COLLATE NOCASE,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE TABLE item_tags (
    item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    tag_id INTEGER NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    PRIMARY KEY (item_id, tag_id)
);
CREATE INDEX item_tags_tag_idx ON item_tags(tag_id);

CREATE TABLE collections (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL UNIQUE COLLATE NOCASE,
    description TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE TABLE item_collections (
    item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    collection_id INTEGER NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
    PRIMARY KEY (item_id, collection_id)
);
CREATE INDEX item_collections_collection_idx ON item_collections(collection_id);

CREATE TABLE notes (
    id INTEGER PRIMARY KEY,
    title TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE TABLE item_notes (
    item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    note_id INTEGER NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
    PRIMARY KEY (item_id, note_id)
);
CREATE INDEX item_notes_note_idx ON item_notes(note_id);

CREATE VIRTUAL TABLE search_index USING fts5(kind UNINDEXED, record_id UNINDEXED, title, content);
-- +goose StatementBegin
CREATE TRIGGER items_search_insert AFTER INSERT ON items BEGIN
  INSERT INTO search_index(kind,record_id,title,content) VALUES ('item',new.id,new.title,new.url || ' ' || new.description || ' ' || new.site_name);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER items_search_update AFTER UPDATE ON items BEGIN
  DELETE FROM search_index WHERE kind='item' AND record_id=old.id;
  INSERT INTO search_index(kind,record_id,title,content) VALUES ('item',new.id,new.title,new.url || ' ' || new.description || ' ' || new.site_name);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER items_search_delete AFTER DELETE ON items BEGIN
  DELETE FROM search_index WHERE kind='item' AND record_id=old.id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER notes_search_insert AFTER INSERT ON notes BEGIN
  INSERT INTO search_index(kind,record_id,title,content) VALUES ('note',new.id,new.title,new.body);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER notes_search_update AFTER UPDATE ON notes BEGIN
  DELETE FROM search_index WHERE kind='note' AND record_id=old.id;
  INSERT INTO search_index(kind,record_id,title,content) VALUES ('note',new.id,new.title,new.body);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER notes_search_delete AFTER DELETE ON notes BEGIN
  DELETE FROM search_index WHERE kind='note' AND record_id=old.id;
END;
-- +goose StatementEnd

-- +goose Down
DROP TABLE IF EXISTS search_index;
DROP TABLE IF EXISTS item_notes;
DROP TABLE IF EXISTS notes;
DROP TABLE IF EXISTS item_collections;
DROP TABLE IF EXISTS collections;
DROP TABLE IF EXISTS item_tags;
DROP TABLE IF EXISTS tags;
DROP TABLE IF EXISTS items;
