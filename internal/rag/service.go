package rag

import "context"

// Service is the RAG pipeline entry point used by the Ask handler.
// Implemented in a later phase.
type Service interface {
	Ask(ctx context.Context, workspaceID int64, question string) (string, error)
}

// IndexerPipeline indexes a stored file (chunk + embed + persist).
type IndexerPipeline interface {
	IndexFile(ctx context.Context, fileID int64) error
}
