// Package httpx provides unified error mapping and JSON output helpers.
package httpx

import (
	"encoding/json"
	"net/http"
)

// ErrorBody is the unified error response body.
type ErrorBody struct {
	Error ErrorInfo `json:"error"`
}

// ErrorInfo carries a machine code and human message.
type ErrorInfo struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// AppError represents a domain error with an HTTP status and code.
type AppError struct {
	Status  int
	Code    string
	Message string
}

func (e *AppError) Error() string { return e.Message }

// New builds an AppError.
func New(status int, code, message string) *AppError {
	return &AppError{Status: status, Code: code, Message: message}
}

// WriteJSON writes v as JSON with the given status code.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes a unified error body.
func WriteError(w http.ResponseWriter, err error) {
	app, ok := err.(*AppError)
	if !ok {
		app = &AppError{Status: http.StatusInternalServerError, Code: "internal", Message: err.Error()}
	}
	WriteJSON(w, app.Status, ErrorBody{Error: ErrorInfo{Code: app.Code, Message: app.Message}})
}

// DecodeJSON decodes a JSON request body.
func DecodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		return New(http.StatusBadRequest, "bad_request", "invalid request body: "+err.Error())
	}
	return nil
}
