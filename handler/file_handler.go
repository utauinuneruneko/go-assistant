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

    "github.com/utauinuneruneko/go-assistant/internal/store"
    "github.com/utauinuneruneko/go-assistant/models"
)

// FileHandler handles /api/workspaces/:id/files and /api/files/:file_id.
type FileHandler struct {
    store      store.Store
    uploadDir  string // physical storage root, e.g. ./storage/uploads
}

// NewFileHandler wires the handler to a Store and an upload directory.
func NewFileHandler(s store.Store, uploadDir string) *FileHandler {
    return &FileHandler{store: s, uploadDir: uploadDir}
}

// UploadFile POST /api/workspaces/:id/files
// Accepts multipart/form-data with a single "file" field.
func (h *FileHandler) Upload(c *gin.Context) {
    workspaceID, err := parseID(c, "id")
    if err != nil {
        fail(c, http.StatusBadRequest, "bad_request", err.Error())
        return
    }

    fileHeader, err := c.FormFile("file")
    if err != nil {
        fail(c, http.StatusBadRequest, "bad_request", "missing 'file' field")
        return
    }

    // 1. Open the upload stream
    src, err := fileHeader.Open()
    if err != nil {
        fail(c, http.StatusInternalServerError, "io_error", err.Error())
        return
    }
    defer src.Close()

    // 2. Hash + write to disk in a subdir keyed by workspaceID (flat avoids fan-in on 10k+ files)
    hash := sha256.New()
    tee := io.TeeReader(src, hash)

    ext := filepath.Ext(fileHeader.Filename)
    storedName := fmt.Sprintf("%d_%d%s", workspaceID, time.Now().UnixNano(), ext)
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
    n, err := io.Copy(dst, tee)
    dst.Close()
    if err != nil {
        os.Remove(targetPath) // best-effort rollback
        fail(c, http.StatusInternalServerError, "io_error", err.Error())
        return
    }
    _ = n

    // 3. Persist DB row — starts in EmbeddingStatusPending.
    f, err := h.store.CreateFile(models.File{
        WorkspaceID: workspaceID,
        Filename:    fileHeader.Filename,
        Size:        fileHeader.Size,
        MimeType:    fileHeader.Header.Get("Content-Type"),
        Path:        targetPath,
        ContentHash: fmt.Sprintf("%x", hash.Sum(nil)),
    })
    if err != nil {
        os.Remove(targetPath)
        fail(c, http.StatusInternalServerError, "db_error", err.Error())
        return
    }
    ok(c, http.StatusCreated, f)
}

// ListFiles GET /api/workspaces/:id/files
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

// DeleteFile DELETE /api/files/:file_id
// Deletes the physical file first, then the DB row. Rollback is best-effort only.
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

    // Remove physical file (best-effort, don't fail if already gone).
    if f.Path != "" {
        if err := os.Remove(f.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
            // Log but don't abort — DB row still needs to disappear.
            fmt.Fprintf(os.Stderr, "warn: could not remove file %s: %v\n", f.Path, err)
        }
    }

    if err := h.store.DeleteFile(fileID); err != nil {
        fail(c, http.StatusInternalServerError, "db_error", err.Error())
        return
    }
    ok(c, http.StatusNoContent, nil)
}
