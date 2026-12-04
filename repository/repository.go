// Package repository defines the persistence abstraction and SQLite implementation.
package repository

import (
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

	// FindFileByFilename returns the latest file with the given name inside a
	// workspace, or sql.ErrNoRows. Used to implement upload-replace semantics.
	FindFileByFilename(workspaceID int64, filename string) (*models.File, error)

	// ReplaceFileContent swaps the physical path/content hash of an existing
	// file row, drops its chunks and resets the embedding state to pending.
	ReplaceFileContent(fileID int64, size int64, mimeType, path, contentHash string) error

	// Chunk / embedding lifecycle
	ListChunksByWorkspace(workspaceID int64) ([]models.Chunk, error)
	SaveFileEmbedding(fileID int64, chunks []models.Chunk, model string, version int) error
	FailFileEmbedding(fileID int64, errMsg string) error
	MarkFileProcessing(fileID int64) (bool, error)
	ResetFileForReindex(fileID int64) error
	ListFilesByStatus(status models.EmbeddingStatus) ([]models.File, error)

	Close() error
}
