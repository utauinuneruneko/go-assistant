package rag

import (
    "context"

    "github.com/utauinuneruneko/go-assistant/models"
)

// Service is the RAG pipeline entry point used by the Ask handler.
// 本轮只写接口，实现留待下一阶段。
type Service interface {
    Ask(ctx context.Context, workspaceID int64, question string) (string, error)
}

// Indexer queues a file for embedding and writes the result back to Store.
type Indexer interface {
    IndexFile(ctx context.Context, f models.File) error
}
