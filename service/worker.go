package service

import (
	"context"
	"log"
	"sync"
	"time"
)

// Worker drains a bounded queue of file IDs and indexes them with N goroutines.
// Enqueue never blocks the HTTP request: when the queue is full the file is
// left in pending state and can be retried via the reindex endpoint.
type Worker struct {
	indexer *Indexer
	queue   chan int64
	wg      sync.WaitGroup

	mu     sync.RWMutex
	closed bool
}

// NewWorker creates a worker with the given queue capacity.
func NewWorker(ix *Indexer, capacity int) *Worker {
	if capacity <= 0 {
		capacity = 256
	}
	return &Worker{
		indexer: ix,
		queue:   make(chan int64, capacity),
	}
}

// Enqueue queues a file ID for indexing. Returns false when the queue is full
// or the worker has been stopped.
func (w *Worker) Enqueue(fileID int64) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed {
		return false
	}
	select {
	case w.queue <- fileID:
		return true
	default:
		log.Printf("rag: queue full, file %d left pending", fileID)
		return false
	}
}

// Start launches n indexing goroutines.
func (w *Worker) Start(n int) {
	if n <= 0 {
		n = 1
	}
	for i := 0; i < n; i++ {
		w.wg.Add(1)
		go w.loop(i)
	}
}

func (w *Worker) loop(id int) {
	defer w.wg.Done()
	for fileID := range w.queue {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		if err := w.indexer.IndexFile(ctx, fileID); err != nil {
			log.Printf("rag worker %d: index file %d: %v", id, fileID, err)
		}
		cancel()
	}
}

// Stop closes the queue and waits for in-flight jobs to drain.
func (w *Worker) Stop() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	close(w.queue)
	w.mu.Unlock()

	w.wg.Wait()
}
