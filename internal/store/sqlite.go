package store

import (
    "database/sql"
    "embed"
    "errors"
    "fmt"
    "io/fs"
    "path/filepath"
    "sort"
    "time"

    "github.com/utauinuneruneko/go-assistant/models"

    _ "modernc.org/sqlite" // registers the "sqlite" driver (pure Go, no cgo)
)

//go:embed schema
var schemaFS embed.FS

// SQLiteStore is the default Store implementation backed by modernc.org/sqlite.
type SQLiteStore struct {
    db *sql.DB
}

// NewSQLite opens (or creates) an SQLite database at dbPath and applies the
// bundled init schema. Returns a closeable *SQLiteStore.
func NewSQLite(dbPath string) (*SQLiteStore, error) {
    db, err := sql.Open("sqlite", dbPath)
    if err != nil {
        return nil, fmt.Errorf("open sqlite: %w", err)
    }

    // SQLite tuning: single-writer is fine for a dev/self-hosted tool.
    db.SetMaxOpenConns(1)

    // Apply schema migrations in lex order (schema/0001_init.sql, ...).
    if err := applyMigrations(db); err != nil {
        db.Close()
        return nil, fmt.Errorf("apply schema: %w", err)
    }

    return &SQLiteStore{db: db}, nil
}

func applyMigrations(db *sql.DB) error {
    entries, err := fs.ReadDir(schemaFS, "schema")
    if err != nil {
        return err
    }

    sqls := make([]string, 0, len(entries))
    for _, e := range entries {
        if e.IsDir() {
            continue
        }
        // Only run *.sql files.
        if filepath.Ext(e.Name()) != ".sql" {
            continue
        }
        data, rerr := schemaFS.ReadFile("schema/" + e.Name())
        if rerr != nil {
            return rerr
        }
        sqls = append(sqls, string(data))
    }

    sort.Strings(sqls) // run in deterministic lex order
    for _, stmt := range sqls {
        if _, err := db.Exec(stmt); err != nil {
            return fmt.Errorf("exec migration: %w", err)
        }
    }
    return nil
}

// Close closes the underlying database connection.
func (s *SQLiteStore) Close() error {
    return s.db.Close()
}

// ---- Workspace CRUD -----------------------------------------------------

// CreateWorkspace inserts a new workspace row.
func (s *SQLiteStore) CreateWorkspace(wc models.WorkspaceCreate) (*models.Workspace, error) {
    row := s.db.QueryRow(
        `INSERT INTO workspaces (name, description) VALUES (?, ?)
         RETURNING id, name, description, created_at, updated_at`,
        wc.Name, wc.Description,
    )
    w, err := scanWorkspace(row)
    if err != nil {
        return nil, err
    }
    return w, nil
}

// GetWorkspace returns a single workspace by ID, or sql.ErrNoRows if missing.
func (s *SQLiteStore) GetWorkspace(id int64) (*models.Workspace, error) {
    row := s.db.QueryRow(
        `SELECT id, name, description, created_at, updated_at FROM workspaces WHERE id = ?`,
        id,
    )
    w, err := scanWorkspace(row)
    if err != nil {
        return nil, err
    }
    return w, nil
}

// ListWorkspaces returns every workspace ordered by created_at desc.
func (s *SQLiteStore) ListWorkspaces() ([]models.Workspace, error) {
    rows, err := s.db.Query(
        `SELECT id, name, description, created_at, updated_at FROM workspaces ORDER BY created_at DESC`,
    )
    if err != nil {
        return nil, err
    }
    defer rows.Close()

    out := make([]models.Workspace, 0)
    for rows.Next() {
        w, err := scanWorkspace(rows)
        if err != nil {
            return nil, err
        }
        out = append(out, *w)
    }
    return out, rows.Err()
}

// UpdateWorkspace patches a workspace. Only non-nil fields in wu are applied.
func (s *SQLiteStore) UpdateWorkspace(id int64, wu models.WorkspaceUpdate) (*models.Workspace, error) {
    // Build dynamic SET clause — simpler than a giant CASE WHEN.
    // Always touch updated_at.
    set := make([]string, 0, 3)
    args := make([]interface{}, 0, 4)

    if wu.Name != nil {
        set = append(set, "name = ?")
        args = append(args, *wu.Name)
    }
    if wu.Description != nil {
        set = append(set, "description = ?")
        args = append(args, *wu.Description)
    }
    set = append(set, "updated_at = CURRENT_TIMESTAMP")
    args = append(args, id)

    query := fmt.Sprintf(`UPDATE workspaces SET %s WHERE id = ? RETURNING id, name, description, created_at, updated_at`, joinStrings(set, ", "))
    row := s.db.QueryRow(query, args...)
    w, err := scanWorkspace(row)
    if err != nil {
        return nil, err
    }
    return w, nil
}

// DeleteWorkspace removes a workspace and relies on the FK's ON DELETE CASCADE
// to clean up associated file rows. Physical file cleanup is the caller's job.
func (s *SQLiteStore) DeleteWorkspace(id int64) error {
    res, err := s.db.Exec(`DELETE FROM workspaces WHERE id = ?`, id)
    if err != nil {
        return err
    }
    n, err := res.RowsAffected()
    if err != nil {
        return err
    }
    if n == 0 {
        return sql.ErrNoRows
    }
    return nil
}

// scanWorkspace reads one workspace from a *sql.Row or *sql.Rows.
type rowScanner interface {
    Scan(dest ...interface{}) error
}

func scanWorkspace(r rowScanner) (*models.Workspace, error) {
    var w models.Workspace
    if err := r.Scan(&w.ID, &w.Name, &w.Description, &w.CreatedAt, &w.UpdatedAt); err != nil {
        if errors.Is(err, sql.ErrNoRows) {
            return nil, err
        }
        return nil, err
    }
    return &w, nil
}

func joinStrings(in []string, sep string) string {
    if len(in) == 0 {
        return ""
    }
    out := in[0]
    for _, s := range in[1:] {
        out += sep + s
    }
    return out
}

// ---- File (skeleton) ----------------------------------------------------

// CreateFile inserts a new file row and returns the populated model.
func (s *SQLiteStore) CreateFile(f models.File) (*models.File, error) {
    row := s.db.QueryRow(
        `INSERT INTO files
            (workspace_id, filename, size, mime_type, path, content_hash)
         VALUES (?, ?, ?, ?, ?, ?)
         RETURNING id, workspace_id, filename, size, mime_type, path, content_hash,
                   coalesce(chunk_count, 0), embedding_status, coalesce(embedding_version, 0),
                   embedding_model, last_embedded_at, embedding_error, created_at, updated_at`,
        f.WorkspaceID, f.Filename, f.Size, f.MimeType, f.Path, f.ContentHash,
    )
    return scanFile(row)
}

// GetFile returns a single file by ID.
func (s *SQLiteStore) GetFile(id int64) (*models.File, error) {
    row := s.db.QueryRow(
        `SELECT id, workspace_id, filename, size, mime_type, path, content_hash,
                coalesce(chunk_count, 0), embedding_status, coalesce(embedding_version, 0),
                embedding_model, last_embedded_at, embedding_error, created_at, updated_at
         FROM files WHERE id = ?`,
        id,
    )
    return scanFile(row)
}

// ListFiles returns all files belonging to workspaceID, newest first.
func (s *SQLiteStore) ListFiles(workspaceID int64) ([]models.File, error) {
    rows, err := s.db.Query(
        `SELECT id, workspace_id, filename, size, mime_type, path, content_hash,
                coalesce(chunk_count, 0), embedding_status, coalesce(embedding_version, 0),
                embedding_model, last_embedded_at, embedding_error, created_at, updated_at
         FROM files WHERE workspace_id = ? ORDER BY created_at DESC`,
        workspaceID,
    )
    if err != nil {
        return nil, err
    }
    defer rows.Close()

    out := make([]models.File, 0)
    for rows.Next() {
        f, err := scanFile(rows)
        if err != nil {
            return nil, err
        }
        out = append(out, *f)
    }
    return out, rows.Err()
}

// DeleteFile removes a single file row.
func (s *SQLiteStore) DeleteFile(id int64) error {
    res, err := s.db.Exec(`DELETE FROM files WHERE id = ?`, id)
    if err != nil {
        return err
    }
    n, err := res.RowsAffected()
    if err != nil {
        return err
    }
    if n == 0 {
        return sql.ErrNoRows
    }
    return nil
}

// scanFile reads one file row.
func scanFile(r rowScanner) (*models.File, error) {
    var f models.File
    var lastEmbedded sql.NullTime
    var contentHash sql.NullString
    var mime sql.NullString
    var embedModel sql.NullString
    var embedErr sql.NullString

    err := r.Scan(
        &f.ID,
        &f.WorkspaceID,
        &f.Filename,
        &f.Size,
        &mime,
        &f.Path,
        &contentHash,
        &f.ChunkCount,
        &f.EmbeddingStatus,
        &f.EmbeddingVersion,
        &embedModel,
        &lastEmbedded,
        &embedErr,
        &f.CreatedAt,
        &f.UpdatedAt,
    )
    if err != nil {
        if errors.Is(err, sql.ErrNoRows) {
            return nil, err
        }
        return nil, err
    }
    if contentHash.Valid {
        f.ContentHash = contentHash.String
    }
    if mime.Valid {
        f.MimeType = mime.String
    }
    if embedModel.Valid {
        f.EmbeddingModel = embedModel.String
    }
    if embedErr.Valid {
        f.EmbeddingError = embedErr.String
    }
    if lastEmbedded.Valid {
        t := lastEmbedded.Time
        f.LastEmbeddedAt = &t
    }
    return &f, nil
}

// ---- RAG scheduler stubs (本轮返回空) -------------------------------------

// ListFilesByStatus returns files matching the given embedding status.
// 本轮只返回空切片，完整实现在 RAG 阶段补齐。
func (s *SQLiteStore) ListFilesByStatus(status models.EmbeddingStatus) ([]models.File, error) {
    // TODO(RAG): implement real query.
    _ = status
    return []models.File{}, nil
}

// UpdateFileEmbeddingResult writes the outcome of an embedding run back to the row.
// 本轮仅签名占位。
func (s *SQLiteStore) UpdateFileEmbeddingResult(id int64, status models.EmbeddingStatus, chunkCount int, embedModel string, embedVersion int, lastAt *time.Time, errMsg string) error {
    // TODO(RAG): implement real UPDATE.
    _, _, _, _, _, _, _ = id, status, chunkCount, embedModel, embedVersion, lastAt, errMsg
    return nil
}

// MarkFilePendingIfHashChanged compares the stored content_hash with newHash
// and resets the row to EmbeddingStatusPending when they differ.
// Returns true when the row was actually updated.
// 本轮仅签名占位。
func (s *SQLiteStore) MarkFilePendingIfHashChanged(id int64, newHash string) (bool, error) {
    // TODO(RAG): implement real SELECT + conditional UPDATE.
    _, _ = id, newHash
    return false, nil
}
