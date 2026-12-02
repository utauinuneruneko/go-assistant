package models

import "time"

// Workspace represents a logical container for uploaded files.
type Workspace struct {
    ID          int64     `json:"id"`
    Name        string    `json:"name"`
    Description string    `json:"description,omitempty"`
    CreatedAt   time.Time `json:"created_at"`
    UpdatedAt   time.Time `json:"updated_at"`
}

// WorkspaceCreate is the request body for creating a workspace.
type WorkspaceCreate struct {
    Name        string `json:"name" binding:"required"`
    Description string `json:"description,omitempty"`
}

// WorkspaceUpdate is the request body for updating a workspace.
// All fields are optional; only non-nil fields will be updated.
type WorkspaceUpdate struct {
    Name        *string `json:"name,omitempty"`
    Description *string `json:"description,omitempty"`
}
