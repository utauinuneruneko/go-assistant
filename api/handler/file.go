package handler

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/utauinuneruneko/go-assistant/repository"
	"github.com/utauinuneruneko/go-assistant/models"
)

// Enqueuer schedules a file for background chunking + embedding.
type Enqueuer interface {
	Enqueue(fileID int64) bool
}

// FileHandler handles /api/workspaces/:id/files and /api/files/:file_id.
type FileHandler struct {
	store     repository.Store
	uploadDir string
	enqueuer  Enqueuer
}

// NewFileHandler wires the handler to a Store and an upload directory.
func NewFileHandler(s repository.Store, uploadDir string, enq Enqueuer) *FileHandler {
	return &FileHandler{store: s, uploadDir: uploadDir, enqueuer: enq}
}

// Upload POST /api/workspaces/:id/files
//
// Semantics: uploading a file whose name already exists inside the workspace
// replaces it. If the content hash is unchanged the stored copy is kept as-is;
// otherwise the old chunks are dropped and the file is re-indexed from scratch.
func (h *FileHandler) Upload(c *gin.Context) {
	workspaceID, err := parseID(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, "bad_request", err.Error())
		return
	}

	if _, err := h.store.GetWorkspace(workspaceID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fail(c, http.StatusNotFound, "not_found", "workspace not found")
			return
		}
		fail(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		fail(c, http.StatusBadRequest, "bad_request", "missing 'file' field")
		return
	}

	src, err := fileHeader.Open()
	if err != nil {
		fail(c, http.StatusInternalServerError, "io_error", err.Error())
		return
	}
	defer src.Close()

	// Stream to disk while hashing.
	hash := sha256.New()
	tee := io.TeeReader(src, hash)

	storedName := fmt.Sprintf("%d_%d%s", workspaceID, time.Now().UnixNano(), filepath.Ext(fileHeader.Filename))
	targetPath := filepath.Join(h.uploadDir, storedName)

	if err := os.MkdirAll(h.uploadDir, 0o755); err != nil {
		fail(c, http.StatusInternalServerError, "io_error", err.Error())
		return
	}

	dst, err := os.Create(targetPath)
	if err != nil {
		fail(c, http.StatusInternalServerError, "io_error", err.Error())
		return
	}
	written, copyErr := io.Copy(dst, tee)
	closeErr := dst.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(targetPath)
		err := copyErr
		if err == nil {
			err = closeErr
		}
		fail(c, http.StatusInternalServerError, "io_error", err.Error())
		return
	}

	contentHash := fmt.Sprintf("%x", hash.Sum(nil))
	mimeType := fileHeader.Header.Get("Content-Type")

	// --- replace an existing file with the same name ---------------------
	existing, err := h.store.FindFileByFilename(workspaceID, fileHeader.Filename)
	switch {
	case err == nil:
		if existing.ContentHash == contentHash {
			// Content unchanged: discard the new blob, keep existing index.
			_ = os.Remove(targetPath)
			ok(c, http.StatusOK, existing)
			return
		}

		oldPath := existing.Path
		if err := h.store.ReplaceFileContent(existing.ID, written, mimeType, targetPath, contentHash); err != nil {
			_ = os.Remove(targetPath)
			fail(c, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		if oldPath != "" && oldPath != targetPath {
			if rerr := os.Remove(oldPath); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
				fmt.Fprintf(os.Stderr, "warn: could not remove old file %s: %v\n", oldPath, rerr)
			}
		}

		updated, err := h.store.GetFile(existing.ID)
		if err != nil {
			fail(c, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		h.enqueue(updated.ID)
		ok(c, http.StatusOK, updated)
		return

	case errors.Is(err, sql.ErrNoRows):
		// Fall through to insert.

	default:
		_ = os.Remove(targetPath)
		fail(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	// --- brand new file ---------------------------------------------------
	f, err := h.store.CreateFile(models.File{
		WorkspaceID: workspaceID,
		Filename:    fileHeader.Filename,
		Size:        written,
		MimeType:    mimeType,
		Path:        targetPath,
		ContentHash: contentHash,
	})
	if err != nil {
		_ = os.Remove(targetPath)
		fail(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	h.enqueue(f.ID)
	ok(c, http.StatusCreated, f)
}

// List GET /api/workspaces/:id/files
func (h *FileHandler) List(c *gin.Context) {
	workspaceID, err := parseID(c, "id")
	if err != nil {
		fail(c, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	files, err := h.store.ListFiles(workspaceID)
	if err != nil {
		fail(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	ok(c, http.StatusOK, files)
}

// Delete DELETE /api/files/:file_id
// Removes the physical blob first, then the DB row (chunks cascade).
func (h *FileHandler) Delete(c *gin.Context) {
	fileID, err := parseID(c, "file_id")
	if err != nil {
		fail(c, http.StatusBadRequest, "bad_request", err.Error())
		return
	}

	f, err := h.store.GetFile(fileID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fail(c, http.StatusNotFound, "not_found", "file not found")
			return
		}
		fail(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	if f.Path != "" {
		if rerr := os.Remove(f.Path); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "warn: could not remove file %s: %v\n", f.Path, rerr)
		}
	}

	if err := h.store.DeleteFile(fileID); err != nil {
		fail(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	ok(c, http.StatusNoContent, nil)
}

// Reindex POST /api/files/:file_id/reindex
// Drops existing chunks, resets the file to pending and queues a fresh run.
func (h *FileHandler) Reindex(c *gin.Context) {
	fileID, err := parseID(c, "file_id")
	if err != nil {
		fail(c, http.StatusBadRequest, "bad_request", err.Error())
		return
	}

	f, err := h.store.GetFile(fileID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fail(c, http.StatusNotFound, "not_found", "file not found")
			return
		}
		fail(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	if err := h.store.ResetFileForReindex(f.ID); err != nil {
		fail(c, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	enqueued := h.enqueue(f.ID)
	ok(c, http.StatusAccepted, gin.H{
		"file_id":          f.ID,
		"enqueued":         enqueued,
		"embedding_status": models.EmbeddingStatusPending,
	})
}

func (h *FileHandler) enqueue(fileID int64) bool {
	if h.enqueuer == nil {
		return false
	}
	if !h.enqueuer.Enqueue(fileID) {
		fmt.Fprintf(os.Stderr, "warn: embedding queue full, file %d left pending\n", fileID)
		return false
	}
	return true
}
