// Package api assembles the Gin router and wires handlers to the Store.
package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/utauinuneruneko/go-assistant/api/handler"
	"github.com/utauinuneruneko/go-assistant/api/middleware"
	"github.com/utauinuneruneko/go-assistant/repository"
)

// New builds a fully-wired Gin engine ready for http.ListenAndServe.
// enq may be nil, in which case uploads stay in pending state.
func New(s repository.Store, uploadDir string, enq handler.Enqueuer, askSvc handler.AskService) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)

	r := gin.New()
	r.Use(middleware.Logger())
	r.Use(middleware.Recovery())
	r.Use(middleware.CORS())
	r.Use(middleware.Auth()) // 占位，未来接入鉴权

	r.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	wsH := handler.NewWorkspaceHandler(s)
	fH := handler.NewFileHandler(s, uploadDir, enq)
	askH := handler.NewAskHandler(askSvc)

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
		api.POST("/files/:file_id/reindex", fH.Reindex)

		// RAG entry point
		api.POST("/workspaces/:id/ask", askH.Ask)
	}

	return r
}
