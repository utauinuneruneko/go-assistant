package models

import "time"

// Chunk is a slice of a File together with its embedding vector.
type Chunk struct {
    ID               int64     `json:"id"`
    FileID           int64     `json:"file_id"`
    WorkspaceID      int64     `json:"workspace_id"`
    ChunkIndex       int       `json:"chunk_index"`
    Content          string    `json:"content"`
    CharCount        int       `json:"char_count"`
    EmbeddingJSON    string    `json:"-"` // vectors are never sent to API clients
    EmbeddingDim     int       `json:"embedding_dim"`
    EmbeddingModel   string    `json:"embedding_model"`
    EmbeddingVersion int       `json:"embedding_version"`
    CreatedAt        time.Time `json:"created_at"`
}
