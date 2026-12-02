package models

// APIResponse is the standard envelope for every JSON response.
type APIResponse struct {
    Success bool        `json:"success"`
    Data    interface{} `json:"data,omitempty"`
    Error   *ErrorInfo  `json:"error,omitempty"`
}

// ErrorInfo carries structured error details.
type ErrorInfo struct {
    Code    string `json:"code"`
    Message string `json:"message"`
}
