-- schema/0001_init.sql
-- SQLite initial schema. This file is the authoritative source for DB structure.

CREATE TABLE IF NOT EXISTS workspaces (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT NOT NULL,
    description TEXT,
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_workspaces_name ON workspaces(name);

CREATE TABLE IF NOT EXISTS files (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    workspace_id      INTEGER NOT NULL,
    filename          TEXT NOT NULL,
    size              INTEGER NOT NULL,
    mime_type         TEXT,
    path              TEXT NOT NULL,
    content_hash      TEXT,
    chunk_count       INTEGER DEFAULT 0,
    embedding_status  TINYINT NOT NULL DEFAULT 0,   -- 0=pending 1=processing 2=done 3=failed
    embedding_version INTEGER DEFAULT 0,
    embedding_model   TEXT,
    last_embedded_at  DATETIME,
    embedding_error   TEXT,
    created_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_files_workspace ON files(workspace_id);
CREATE INDEX IF NOT EXISTS idx_files_status ON files(embedding_status);
