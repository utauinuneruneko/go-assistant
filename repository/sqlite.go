package repository

import (
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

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
// bundled migrations. WAL + foreign_keys are enabled per connection via DSN.
func NewSQLite(dbPath string) (*SQLiteStore, error) {
	dsn := dbPath
	if !strings.Contains(dsn, "?") {
		dsn = "file:" + dbPath +
			"?_pragma=busy_timeout(5000)" +
			"&_pragma=journal_mode(WAL)" +
			"&_pragma=foreign_keys(1)"
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// Multiple readers while one writer holds a short transaction.
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)

	if err := applyMigrations(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}

	return &SQLiteStore{db: db}, nil
}

// applyMigrations executes every *.sql file under schema/ in lexicographic order.
func applyMigrations(db *sql.DB) error {
	entries, err := fs.ReadDir(schemaFS, "schema")
	if err != nil {
		return err
	}

	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".sql" {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)

	for _, name := range names {
		data, err := schemaFS.ReadFile("schema/" + name)
		if err != nil {
			return err
		}
		for _, stmt := range splitSQLStatements(string(data)) {
			if _, err := db.Exec(stmt); err != nil {
				return fmt.Errorf("exec %s: %w", name, err)
			}
		}
	}
	return nil
}

// splitSQLStatements splits a migration file into individual statements,
// ignoring ';' inside single-quoted strings and -- line comments.
func splitSQLStatements(src string) []string {
	var out []string
	var b strings.Builder
	inSingle := false
	inComment := false

	for i := 0; i < len(src); i++ {
		ch := src[i]

		if inComment {
			if ch == '\n' {
				inComment = false
				b.WriteByte(ch)
			}
			continue
		}

		if inSingle {
			b.WriteByte(ch)
			if ch == '\'' {
				if i+1 < len(src) && src[i+1] == '\'' {
					b.WriteByte(src[i+1])
					i++
				} else {
					inSingle = false
				}
			}
			continue
		}

		switch {
		case ch == '-' && i+1 < len(src) && src[i+1] == '-':
			inComment = true
			i++
		case ch == '\'':
			inSingle = true
			b.WriteByte(ch)
		case ch == ';':
			if s := strings.TrimSpace(b.String()); s != "" {
				out = append(out, s)
			}
			b.Reset()
		default:
			b.WriteByte(ch)
		}
	}

	if s := strings.TrimSpace(b.String()); s != "" {
		out = append(out, s)
	}
	return out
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
	return scanWorkspace(row)
}

// GetWorkspace returns a single workspace by ID, or sql.ErrNoRows if missing.
func (s *SQLiteStore) GetWorkspace(id int64) (*models.Workspace, error) {
	row := s.db.QueryRow(
		`SELECT id, name, description, created_at, updated_at FROM workspaces WHERE id = ?`,
		id,
	)
	return scanWorkspace(row)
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

	query := fmt.Sprintf(
		`UPDATE workspaces SET %s WHERE id = ?
		 RETURNING id, name, description, created_at, updated_at`,
		strings.Join(set, ", "),
	)
	return scanWorkspace(s.db.QueryRow(query, args...))
}

// DeleteWorkspace removes a workspace; FK ON DELETE CASCADE cleans up files and chunks.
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
		return nil, err
	}
	return &w, nil
}

// ---- File ---------------------------------------------------------------

const fileColumns = `id, workspace_id, filename, size, mime_type, path, content_hash,
	coalesce(chunk_count, 0), embedding_status, coalesce(embedding_version, 0),
	embedding_model, last_embedded_at, embedding_error, created_at, updated_at`

// CreateFile inserts a new file row; embedding_status defaults to pending (0).
func (s *SQLiteStore) CreateFile(f models.File) (*models.File, error) {
	row := s.db.QueryRow(
		`INSERT INTO files (workspace_id, filename, size, mime_type, path, content_hash)
		 VALUES (?, ?, ?, ?, ?, ?)
		 RETURNING `+fileColumns,
		f.WorkspaceID, f.Filename, f.Size, f.MimeType, f.Path, f.ContentHash,
	)
	return scanFile(row)
}

// GetFile returns a single file by ID.
func (s *SQLiteStore) GetFile(id int64) (*models.File, error) {
	row := s.db.QueryRow(`SELECT `+fileColumns+` FROM files WHERE id = ?`, id)
	return scanFile(row)
}

// ListFiles returns all files belonging to workspaceID, newest first.
func (s *SQLiteStore) ListFiles(workspaceID int64) ([]models.File, error) {
	rows, err := s.db.Query(
		`SELECT `+fileColumns+` FROM files WHERE workspace_id = ? ORDER BY created_at DESC`,
		workspaceID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collectFiles(rows)
}

// ListFilesByStatus returns files matching the given embedding status.
func (s *SQLiteStore) ListFilesByStatus(status models.EmbeddingStatus) ([]models.File, error) {
	rows, err := s.db.Query(
		`SELECT `+fileColumns+` FROM files WHERE embedding_status = ? ORDER BY id`,
		status,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collectFiles(rows)
}

// FindFileByFilename returns the latest file with the given name in a workspace.
func (s *SQLiteStore) FindFileByFilename(workspaceID int64, filename string) (*models.File, error) {
	row := s.db.QueryRow(
		`SELECT `+fileColumns+` FROM files
		 WHERE workspace_id = ? AND filename = ?
		 ORDER BY id DESC LIMIT 1`,
		workspaceID, filename,
	)
	return scanFile(row)
}

// ReplaceFileContent swaps the stored blob of an existing file and resets the
// embedding state so the next index run re-chunks from scratch.
func (s *SQLiteStore) ReplaceFileContent(fileID int64, size int64, mimeType, path, contentHash string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM chunks WHERE file_id = ?`, fileID); err != nil {
		return err
	}

	res, err := tx.Exec(
		`UPDATE files SET
		    size = ?, mime_type = ?, path = ?, content_hash = ?,
		    embedding_status = ?, chunk_count = 0,
		    embedding_model = NULL, last_embedded_at = NULL, embedding_error = NULL,
		    updated_at = CURRENT_TIMESTAMP
		 WHERE id = ?`,
		size, mimeType, path, contentHash, models.EmbeddingStatusPending, fileID,
	)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}

// DeleteFile removes a single file row; FK cascade removes its chunks.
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

func collectFiles(rows *sql.Rows) ([]models.File, error) {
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

func scanFile(r rowScanner) (*models.File, error) {
	var (
		f             models.File
		mime          sql.NullString
		contentHash   sql.NullString
		embedModel    sql.NullString
		embedError    sql.NullString
		lastEmbedded  sql.NullTime
	)
	if err := r.Scan(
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
		&embedError,
		&f.CreatedAt,
		&f.UpdatedAt,
	); err != nil {
		return nil, err
	}

	f.MimeType = mime.String
	f.ContentHash = contentHash.String
	f.EmbeddingModel = embedModel.String
	f.EmbeddingError = embedError.String
	if lastEmbedded.Valid {
		t := lastEmbedded.Time
		f.LastEmbeddedAt = &t
	}
	return &f, nil
}

// ---- Chunk / embedding lifecycle ----------------------------------------

const chunkColumns = `id, file_id, workspace_id, chunk_index, content, char_count,
	embedding_json, coalesce(embedding_dim, 0), embedding_model, embedding_version, created_at`

// ListChunksByWorkspace returns every chunk of a workspace ordered by file and
// position. Used by the RAG retrieval path.
func (s *SQLiteStore) ListChunksByWorkspace(workspaceID int64) ([]models.Chunk, error) {
	rows, err := s.db.Query(
		`SELECT `+chunkColumns+` FROM chunks WHERE workspace_id = ? ORDER BY file_id, chunk_index`,
		workspaceID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.Chunk, 0)
	for rows.Next() {
		var (
			ch    models.Chunk
			emb   sql.NullString
			model sql.NullString
		)
		if err := rows.Scan(
			&ch.ID, &ch.FileID, &ch.WorkspaceID, &ch.ChunkIndex,
			&ch.Content, &ch.CharCount, &emb, &ch.EmbeddingDim,
			&model, &ch.EmbeddingVersion, &ch.CreatedAt,
		); err != nil {
			return nil, err
		}
		ch.EmbeddingJSON = emb.String
		ch.EmbeddingModel = model.String
		out = append(out, ch)
	}
	return out, rows.Err()
}

// SaveFileEmbedding atomically replaces every chunk of a file and marks it done.
// The transaction is intentionally short: callers must finish all Ollama calls
// before invoking this method.
func (s *SQLiteStore) SaveFileEmbedding(fileID int64, chunks []models.Chunk, model string, version int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM chunks WHERE file_id = ?`, fileID); err != nil {
		return err
	}

	for i := range chunks {
		chunks[i].FileID = fileID
	}
	if err := insertChunks(tx, chunks); err != nil {
		return err
	}

	res, err := tx.Exec(
		`UPDATE files SET
		    embedding_status = ?, chunk_count = ?, embedding_model = ?,
		    embedding_version = ?, last_embedded_at = CURRENT_TIMESTAMP,
		    embedding_error = NULL, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ?`,
		models.EmbeddingStatusDone, len(chunks), model, version, fileID,
	)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}

// insertChunks inserts chunks in batches to stay well below SQLite's
// variable-count limit.
func insertChunks(tx *sql.Tx, chunks []models.Chunk) error {
	const perStmt = 100
	const cols = 9

	for start := 0; start < len(chunks); start += perStmt {
		end := start + perStmt
		if end > len(chunks) {
			end = len(chunks)
		}
		batch := chunks[start:end]

		var b strings.Builder
		b.WriteString(`INSERT INTO chunks
			(file_id, workspace_id, chunk_index, content, char_count,
			 embedding_json, embedding_dim, embedding_model, embedding_version) VALUES `)

		args := make([]interface{}, 0, len(batch)*cols)
		for i, ch := range batch {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString("(?,?,?,?,?,?,?,?,?)")
			args = append(args,
				ch.FileID, ch.WorkspaceID, ch.ChunkIndex, ch.Content, ch.CharCount,
				ch.EmbeddingJSON, ch.EmbeddingDim, ch.EmbeddingModel, ch.EmbeddingVersion,
			)
		}

		if _, err := tx.Exec(b.String(), args...); err != nil {
			return err
		}
	}
	return nil
}

// FailFileEmbedding records a terminal failure for a file.
func (s *SQLiteStore) FailFileEmbedding(fileID int64, errMsg string) error {
	_, err := s.db.Exec(
		`UPDATE files SET
		    embedding_status = ?, embedding_error = ?, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ?`,
		models.EmbeddingStatusFailed, errMsg, fileID,
	)
	return err
}

// MarkFileProcessing transitions pending/failed -> processing.
// Returns false when the file is already processing or done (nothing to do).
func (s *SQLiteStore) MarkFileProcessing(fileID int64) (bool, error) {
	res, err := s.db.Exec(
		`UPDATE files SET
		    embedding_status = ?, embedding_error = NULL, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ? AND embedding_status IN (?, ?)`,
		models.EmbeddingStatusProcessing, fileID,
		models.EmbeddingStatusPending, models.EmbeddingStatusFailed,
	)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ResetFileForReindex drops existing chunks and returns the file to pending.
func (s *SQLiteStore) ResetFileForReindex(fileID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM chunks WHERE file_id = ?`, fileID); err != nil {
		return err
	}
	if _, err := tx.Exec(
		`UPDATE files SET
		    embedding_status = ?, chunk_count = 0, embedding_error = NULL,
		    last_embedded_at = NULL, updated_at = CURRENT_TIMESTAMP
		 WHERE id = ?`,
		models.EmbeddingStatusPending, fileID,
	); err != nil {
		return err
	}
	return tx.Commit()
}
