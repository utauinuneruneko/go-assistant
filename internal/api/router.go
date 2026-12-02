// Package api assembles the Gin router and wires handlers to the Store.
package api

import (
    "net/http"

    "github.com/gin-gonic/gin"

    "github.com/utauinuneruneko/go-assistant/handler"
    "github.com/utauinuneruneko/go-assistant/internal/store"
)

// NewGinRouter builds a fully-wired Gin engine ready for http.ListenAndServe.
func NewGinRouter(s store.Store, uploadDir string) *gin.Engine {
    gin.SetMode(gin.ReleaseMode)

    r := gin.New()
    r.Use(gin.Logger())
    r.Use(gin.Recovery())
    r.Use(cors())

    // --- health probe -------------------------------------------------------
    r.GET("/healthz", func(c *gin.Context) {
        c.JSON(http.StatusOK, gin.H{"status": "ok"})
    })

    // --- handlers -----------------------------------------------------------
    wsH := handler.NewWorkspaceHandler(s)
    fH := handler.NewFileHandler(s, uploadDir)
    askH := handler.NewAskHandler()

    // --- /api group ---------------------------------------------------------
    api := r.Group("/api")
    {
        // Workspaces
        api.POST("/workspaces", wsH.Create)
        api.GET("/workspaces", wsH.List)
        api.GET("/workspaces/:id", wsH.Get)
        api.PUT("/workspaces/:id", wsH.Update)
        api.DELETE("/workspaces/:id", wsH.Delete)

        // Files (nested under workspace)
        api.POST("/workspaces/:id/files", fH.Upload)
        api.GET("/workspaces/:id/files", fH.List)

        // Files (flat by file id)
        api.DELETE("/files/:file_id", fH.Delete)

        // RAG entry point
        api.POST("/ask", askH.Ask)
    }

    return r
}
