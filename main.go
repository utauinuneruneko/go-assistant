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
)

func main() {
	var (
		dbPath    = flag.String("db", "./data.db", "path to SQLite DB file")
		uploadDir = flag.String("upload-dir", "./storage/uploads", "physical file storage root")
		addr      = flag.String("addr", ":8080", "listen address")
		ollamaURL = flag.String("ollama", "http://localhost:11434", "ollama base url")
	)
	flag.Parse()

	// --- ensure upload dir exists ---------------------------------------
	if err := os.MkdirAll(*uploadDir, 0o755); err != nil {
		log.Fatalf("create upload dir: %v", err)
	}

	// --- store -----------------------------------------------------------
	db, err := store.NewSQLite(*dbPath)
	if err != nil {
		log.Fatalf("init sqlite: %v", err)
	}
	defer db.Close()

	// --- rag client (placeholder) ---------------------------------------
	ollama := rag.NewOllamaClient(*ollamaURL)
	_ = ollama // TODO: wire into handler.Ask when RAG pipeline lands

	// --- router ----------------------------------------------------------
	r := api.NewGinRouter(db, *uploadDir)

	srv := &http.Server{
		Addr:         *addr,
		Handler:      r,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 60 * time.Second,
	}

	// --- startup ---------------------------------------------------------
	go func() {
		log.Printf("go-assistant listening on %s (db=%s, uploads=%s)",
			*addr, absPath(*dbPath), absPath(*uploadDir))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server: %v", err)
		}
	}()

	// --- graceful shutdown ----------------------------------------------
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

// absPath returns an absolute path for a relative input, mainly for nicer logs.
func absPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return fmt.Sprintf("%s", abs)
}
