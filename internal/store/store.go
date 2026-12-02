// Package store defines the persistence abstraction and SQLite implementation.
package store

import (
    "time"

    "github.com/utauinuneruneko/go-assistant/models"
)

// Store abstracts the data-access layer. Handlers depend on this interface,
// not on any specific database driver, so mocks are trivial to inject in tests.
type Store interface {
    // Workspace CRUD
    CreateWorkspace(wc models.WorkspaceCreate) (*models.Workspace, error)
    GetWorkspace(id int64) (*models.Workspace, error)
    ListWorkspaces() ([]models.Workspace, error)
    UpdateWorkspace(id int64, wu models.WorkspaceUpdate) (*models.Workspace, error)
    DeleteWorkspace(id int64) error

    // File
    CreateFile(f models.File) (*models.File, error)
    GetFile(id int64) (*models.File, error)
    ListFiles(workspaceID int64) ([]models.File, error)
    DeleteFile(id int64) error

    // RAG 调度器预留接口（本轮仅签名，SQLite 实现返回空）
    ListFilesByStatus(status models.EmbeddingStatus) ([]models.File, error)
    UpdateFileEmbeddingResult(id int64, status models.EmbeddingStatus, chunkCount int, embedModel string, embedVersion int, lastAt *time.Time, errMsg string) error
    MarkFilePendingIfHashChanged(id int64, newHash string) (bool, error)

    Close() error
}
