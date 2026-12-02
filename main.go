package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/utauinuneruneko/go-assistant/internal/api"
	"github.com/utauinuneruneko/go-assistant/internal/rag"
	"github.com/utauinuneruneko/go-assistant/internal/store"
	"github.com/utauinuneruneko/go-assistant/models"
)

func main() {
	var (
		dbPath       = flag.String("db", "./data.db", "path to SQLite DB file")
		uploadDir    = flag.String("upload-dir", "./storage/uploads", "physical file storage root")
		addr         = flag.String("addr", ":8080", "listen address")
		ollamaURL    = flag.String("ollama", "http://localhost:11434", "ollama base url")
		embedModel   = flag.String("embed-model", "nomic-embed-text", "embedding model")
		embedVer     = flag.Int("embed-version", 1, "embedding version stamped on chunks")
		chunkSize    = flag.Int("chunk-size", 800, "chunk window size in characters")
		chunkOverlap = flag.Int("chunk-overlap", 100, "overlap between adjacent chunks")
		maxChunks    = flag.Int("max-chunks", 500, "max chunks per file")
		embedBatch   = flag.Int("embed-batch", 16, "chunks per /api/embed request")
		embedWorkers = flag.Int("embed-workers", 2, "parallel indexing workers")
		queueSize    = flag.Int("queue-size", 256, "embedding queue capacity")
	)
	flag.Parse()

	if err := os.MkdirAll(*uploadDir, 0o755); err != nil {
		log.Fatalf("create upload dir: %v", err)
	}

	db, err := store.NewSQLite(*dbPath)
	if err != nil {
		log.Fatalf("init sqlite: %v", err)
	}
	defer db.Close()

	// --- RAG pipeline ------------------------------------------------------
	ollama := rag.NewOllamaClient(*ollamaURL)
	chunker := rag.NewChunker(*chunkSize, *chunkOverlap, *maxChunks)
	indexer := rag.NewIndexer(db, ollama, chunker, *embedModel, *embedVer, *embedBatch)

	worker := rag.NewWorker(indexer, *queueSize)
	worker.Start(*embedWorkers)
	defer worker.Stop()

	// --- router ------------------------------------------------------------
	r := api.NewGinRouter(db, *uploadDir, worker)

	srv := &http.Server{
		Addr:         *addr,
		Handler:      r,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
	}

	go func() {
		log.Printf("go-assistant listening on %s (db=%s, uploads=%s, embed-model=%s)",
			*addr, absPath(*dbPath), absPath(*uploadDir), *embedModel)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server: %v", err)
		}
	}()

	// Recover files left unindexed by a previous run.
	resumePending(db, worker)

	// --- graceful shutdown -------------------------------------------------
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("shutdown signal received, draining connections...")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("shutdown error: %v", err)
	}
	log.Println("bye")
}

// resumePending re-queues files stuck in pending/processing after a restart.
// Files left in processing have partial chunks, so they are reset first.
func resumePending(db store.Store, worker *rag.Worker) {
	processing, err := db.ListFilesByStatus(models.EmbeddingStatusProcessing)
	if err != nil {
		log.Printf("resume: list processing: %v", err)
	}
	for _, f := range processing {
		if err := db.ResetFileForReindex(f.ID); err != nil {
			log.Printf("resume: reset file %d: %v", f.ID, err)
			continue
		}
		worker.Enqueue(f.ID)
	}

	pending, err := db.ListFilesByStatus(models.EmbeddingStatusPending)
	if err != nil {
		log.Printf("resume: list pending: %v", err)
	}
	for _, f := range pending {
		worker.Enqueue(f.ID)
	}

	if len(processing)+len(pending) > 0 {
		log.Printf("resume: re-queued %d file(s) (processing=%d, pending=%d)",
			len(processing)+len(pending), len(processing), len(pending))
	}
}

// absPath returns an absolute path for a relative input, mainly for nicer logs.
func absPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return fmt.Sprintf("%s", abs)
}
