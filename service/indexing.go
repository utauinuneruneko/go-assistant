package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/utauinuneruneko/go-assistant/integration/ollama"
	"github.com/utauinuneruneko/go-assistant/models"
	"github.com/utauinuneruneko/go-assistant/repository"
	"github.com/utauinuneruneko/go-assistant/utils"
)

// textExtensions is a conservative allowlist for plain-text documents.
var textExtensions = map[string]bool{
	".txt": true, ".text": true, ".md": true, ".markdown": true,
	".json": true, ".csv": true, ".log": true, ".yaml": true, ".yml": true,
}

// Indexer turns an uploaded file into chunks + embeddings and persists them.
type Indexer struct {
	store   repository.Store
	client  *ollama.Client
	chunker *utils.Chunker
	model   string
	version int
	batch   int
}

// NewIndexer wires the pipeline. batch is the number of chunks per embed call.
func NewIndexer(s repository.Store, c *ollama.Client, ch *utils.Chunker, model string, version, batch int) *Indexer {
	if model == "" {
		model = "nomic-embed-text"
	}
	if batch <= 0 {
		batch = 16
	}
	return &Indexer{
		store:   s,
		client:  c,
		chunker: ch,
		model:   model,
		version: version,
		batch:   batch,
	}
}

// IndexFile runs the full pipeline for one file. Any error is also recorded on
// the files row so callers can surface it via the API.
func (ix *Indexer) IndexFile(ctx context.Context, fileID int64) error {
	f, err := ix.store.GetFile(fileID)
	if err != nil {
		return fmt.Errorf("load file %d: %w", fileID, err)
	}

	proceed, err := ix.store.MarkFileProcessing(fileID)
	if err != nil {
		return fmt.Errorf("mark processing: %w", err)
	}
	if !proceed {
		// Already done or being processed by another worker.
		return nil
	}

	if err := ix.index(ctx, f); err != nil {
		msg := err.Error()
		if len(msg) > 1000 {
			msg = msg[:1000]
		}
		if ferr := ix.store.FailFileEmbedding(fileID, msg); ferr != nil {
			log.Printf("rag: record failure for file %d: %v", fileID, ferr)
		}
		return err
	}
	return nil
}

func (ix *Indexer) index(ctx context.Context, f *models.File) error {
	data, err := os.ReadFile(f.Path)
	if err != nil {
		return fmt.Errorf("read %s: %w", f.Path, err)
	}
	if !isTextFile(f, data) {
		return fmt.Errorf("unsupported file type: mime=%q ext=%q", f.MimeType, filepath.Ext(f.Filename))
	}

	pieces := ix.chunker.Split(string(data))
	if len(pieces) == 0 {
		return errors.New("no extractable text")
	}

	chunks := make([]models.Chunk, 0, len(pieces))
	for start := 0; start < len(pieces); start += ix.batch {
		end := start + ix.batch
		if end > len(pieces) {
			end = len(pieces)
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		embs, err := ix.client.Embed(ctx, ix.model, pieces[start:end])
		if err != nil {
			return fmt.Errorf("embed chunks %d-%d: %w", start, end-1, err)
		}

		for i, piece := range pieces[start:end] {
			vec := embs[i]
			encoded, err := json.Marshal(vec)
			if err != nil {
				return fmt.Errorf("marshal embedding: %w", err)
			}
			chunks = append(chunks, models.Chunk{
				FileID:           f.ID,
				WorkspaceID:      f.WorkspaceID,
				ChunkIndex:       start + i,
				Content:          piece,
				CharCount:        utf8.RuneCountInString(piece),
				EmbeddingJSON:    string(encoded),
				EmbeddingDim:     len(vec),
				EmbeddingModel:   ix.model,
				EmbeddingVersion: ix.version,
			})
		}
	}

	return ix.store.SaveFileEmbedding(f.ID, chunks, ix.model, ix.version)
}

// isTextFile decides whether the uploaded blob can be chunked as text.
func isTextFile(f *models.File, data []byte) bool {
	if strings.HasPrefix(strings.ToLower(f.MimeType), "text/") {
		return true
	}
	if textExtensions[strings.ToLower(filepath.Ext(f.Filename))] {
		return true
	}
	// Unknown extension: accept valid UTF-8 without NUL bytes.
	return utf8.Valid(data) && !bytes.ContainsRune(data, 0)
}
