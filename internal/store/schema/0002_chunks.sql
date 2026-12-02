-- schema/0002_chunks.sql
-- Chunk + embedding storage for the RAG pipeline.
-- embedding_json holds a JSON array of floats, e.g. [0.013,-0.221,...].

CREATE TABLE IF NOT EXISTS chunks (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    file_id           INTEGER NOT NULL,
    workspace_id      INTEGER NOT NULL,      -- denormalized for workspace-scoped retrieval
    chunk_index       INTEGER NOT NULL,      -- 0-based ordinal within the file
    content           TEXT NOT NULL,
    char_count        INTEGER NOT NULL,
    embedding_json    TEXT,                  -- JSON array of floats
    embedding_dim     INTEGER,
    embedding_model   TEXT,
    embedding_version INTEGER NOT NULL DEFAULT 0,
    created_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (file_id) REFERENCES files(id) ON DELETE CASCADE
);

-- Idempotent re-index: a file can never hold two chunks with the same ordinal.
CREATE UNIQUE INDEX IF NOT EXISTS uq_chunks_file_index ON chunks(file_id, chunk_index);
CREATE INDEX IF NOT EXISTS idx_chunks_workspace ON chunks(workspace_id);
