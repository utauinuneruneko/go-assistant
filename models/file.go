package models

import "time"

// EmbeddingStatus maps 1:1 to the files.embedding_status TINYINT column.
type EmbeddingStatus int8

const (
    EmbeddingStatusPending    EmbeddingStatus = 0 // 新上传 / 待重跑
    EmbeddingStatusProcessing EmbeddingStatus = 1 // 正在切片 + embedding
    EmbeddingStatusDone       EmbeddingStatus = 2 // 完成
    EmbeddingStatusFailed     EmbeddingStatus = 3 // 失败（原因见 embedding_error）
)

// String returns the human-readable label for the status.
func (s EmbeddingStatus) String() string {
    switch s {
    case EmbeddingStatusPending:
        return "pending"
    case EmbeddingStatusProcessing:
        return "processing"
    case EmbeddingStatusDone:
        return "done"
    case EmbeddingStatusFailed:
        return "failed"
    default:
        return "unknown"
    }
}

// MarshalJSON encodes the enum as a human-readable string in JSON responses.
func (s EmbeddingStatus) MarshalJSON() ([]byte, error) {
    return []byte(`"` + s.String() + `"`), nil
}

// StatusFromString converts an API-input string into the enum value.
// Returns (0, false) if the string is unrecognised.
func StatusFromString(s string) (EmbeddingStatus, bool) {
    switch s {
    case "pending":
        return EmbeddingStatusPending, true
    case "processing":
        return EmbeddingStatusProcessing, true
    case "done":
        return EmbeddingStatusDone, true
    case "failed":
        return EmbeddingStatusFailed, true
    default:
        return 0, false
    }
}

// File represents a document stored inside a Workspace.
type File struct {
    ID          int64  `json:"id"`
    WorkspaceID int64  `json:"workspace_id"`
    Filename    string `json:"filename"`
    Size        int64  `json:"size"`
    MimeType    string `json:"mime_type"`
    Path        string `json:"-"`      // physical storage path, not exposed to API
    ContentHash string `json:"-"`      // SHA-256 of file content, used to detect changes
    ChunkCount  int    `json:"chunk_count,omitempty"`

    // Embedding 生命周期
    EmbeddingStatus  EmbeddingStatus `json:"embedding_status"`
    EmbeddingVersion int             `json:"embedding_version"`
    EmbeddingModel   string          `json:"embedding_model,omitempty"`
    LastEmbeddedAt   *time.Time      `json:"last_embedded_at,omitempty"`
    EmbeddingError   string          `json:"embedding_error,omitempty"`

    CreatedAt time.Time `json:"created_at"`
    UpdatedAt time.Time `json:"updated_at"`
}
