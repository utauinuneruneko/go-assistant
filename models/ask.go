package models

import "errors"

// ErrNoChunks is returned when a workspace has no embedded chunks to retrieve.
// 放在 models 是为了让 api/handler 可以直接做错误分支，而不依赖 service 包。
var ErrNoChunks = errors.New("workspace has no indexed chunks")

// Citation points back to the chunk that grounded (part of) the answer.
type Citation struct {
	Rank       int     `json:"rank"`
	ChunkID    int64   `json:"chunk_id"`
	FileID     int64   `json:"file_id"`
	Filename   string  `json:"filename"`
	ChunkIndex int     `json:"chunk_index"`
	Score      float64 `json:"score"`
	Content    string  `json:"content"`
}

// AskResult is the payload returned by the ask endpoint.
type AskResult struct {
	Answer    string     `json:"answer"`
	Citations []Citation `json:"citations"`
}
