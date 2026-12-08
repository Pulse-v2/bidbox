package httpapi

import (
	"encoding/json"
	"net/http"
)

// errorResponse is the body of every error response: {"error": {"code": "...", "message": "..."}}.
type errorResponse struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// writeError writes an error response. code is UPPER_SNAKE_CASE; message is safe to show clients
// and must never contain raw database or model errors.
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorResponse{Error: errorDetail{Code: code, Message: message}})
}

// internalErrorBody is a fixed response used when encoding fails, so it can never fail itself.
const internalErrorBody = `{"error":{"code":"INTERNAL_ERROR","message":"internal server error"}}`

// writeJSON encodes v as JSON and writes it with the given status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		// Encoding our own response types should never fail; if it does, it is a bug.
		status = http.StatusInternalServerError
		body = []byte(internalErrorBody)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// A write error means the client went away. The status is already sent, so there is
	// nothing useful left to do; the access log still records the request.
	_, _ = w.Write(body)
}
