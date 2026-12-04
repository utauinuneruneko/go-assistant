// Package handler contains HTTP handlers for the JSON API.
// Each handler is a thin adapter between Gin's context and the Store interface.
package handler

import (
    "database/sql"
    "errors"
    "net/http"
    "strconv"

    "github.com/gin-gonic/gin"

    "github.com/utauinuneruneko/go-assistant/repository"
    "github.com/utauinuneruneko/go-assistant/models"
)

// WorkspaceHandler handles /api/workspaces/* endpoints.
type WorkspaceHandler struct {
    store repository.Store
}

// NewWorkspaceHandler wires the handler to a Store.
func NewWorkspaceHandler(s repository.Store) *WorkspaceHandler {
    return &WorkspaceHandler{store: s}
}

// CreateWorkspace POST /api/workspaces
func (h *WorkspaceHandler) Create(c *gin.Context) {
    var in models.WorkspaceCreate
    if err := c.ShouldBindJSON(&in); err != nil {
        fail(c, http.StatusBadRequest, "bad_request", err.Error())
        return
    }
    w, err := h.store.CreateWorkspace(in)
    if err != nil {
        fail(c, http.StatusInternalServerError, "db_error", err.Error())
        return
    }
    ok(c, http.StatusCreated, w)
}

// ListWorkspaces GET /api/workspaces
func (h *WorkspaceHandler) List(c *gin.Context) {
    ws, err := h.store.ListWorkspaces()
    if err != nil {
        fail(c, http.StatusInternalServerError, "db_error", err.Error())
        return
    }
    ok(c, http.StatusOK, ws)
}

// GetWorkspace GET /api/workspaces/:id
func (h *WorkspaceHandler) Get(c *gin.Context) {
    id, err := parseID(c, "id")
    if err != nil {
        fail(c, http.StatusBadRequest, "bad_request", err.Error())
        return
    }
    w, err := h.store.GetWorkspace(id)
    if err != nil {
        if errors.Is(err, sql.ErrNoRows) {
            fail(c, http.StatusNotFound, "not_found", "workspace not found")
            return
        }
        fail(c, http.StatusInternalServerError, "db_error", err.Error())
        return
    }
    ok(c, http.StatusOK, w)
}

// UpdateWorkspace PUT /api/workspaces/:id
func (h *WorkspaceHandler) Update(c *gin.Context) {
    id, err := parseID(c, "id")
    if err != nil {
        fail(c, http.StatusBadRequest, "bad_request", err.Error())
        return
    }
    var in models.WorkspaceUpdate
    if err := c.ShouldBindJSON(&in); err != nil {
        fail(c, http.StatusBadRequest, "bad_request", err.Error())
        return
    }
    w, err := h.store.UpdateWorkspace(id, in)
    if err != nil {
        if errors.Is(err, sql.ErrNoRows) {
            fail(c, http.StatusNotFound, "not_found", "workspace not found")
            return
        }
        fail(c, http.StatusInternalServerError, "db_error", err.Error())
        return
    }
    ok(c, http.StatusOK, w)
}

// DeleteWorkspace DELETE /api/workspaces/:id
// 级联删除 DB files 行；物理文件的清理由 FileHandler.Delete 逐个执行，
// 也可以在这里遍历 workspace 下所有文件路径统一 os.RemoveAll。
// 本轮先完成 DB 层删除，物理清理留给后续版本补齐。
func (h *WorkspaceHandler) Delete(c *gin.Context) {
    id, err := parseID(c, "id")
    if err != nil {
        fail(c, http.StatusBadRequest, "bad_request", err.Error())
        return
    }
    if err := h.store.DeleteWorkspace(id); err != nil {
        if errors.Is(err, sql.ErrNoRows) {
            fail(c, http.StatusNotFound, "not_found", "workspace not found")
            return
        }
        fail(c, http.StatusInternalServerError, "db_error", err.Error())
        return
    }
    ok(c, http.StatusNoContent, nil)
}

// parseID extracts and parses a URL path parameter as int64.
func parseID(c *gin.Context, key string) (int64, error) {
    raw := c.Param(key)
    return strconv.ParseInt(raw, 10, 64)
}

// ok writes a successful API response.
func ok(c *gin.Context, code int, data interface{}) {
    c.JSON(code, models.APIResponse{Success: true, Data: data})
}

// fail writes an error API response.
func fail(c *gin.Context, code int, errCode, msg string) {
    c.JSON(code, models.APIResponse{
        Success: false,
        Error:   &models.ErrorInfo{Code: errCode, Message: msg},
    })
}
