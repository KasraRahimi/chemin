// Package respond writes JSON responses and JSON error envelopes.
package respond

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
)

var (
	// ErrEncode means v could not be encoded. Nothing has been written to w,
	// so the caller may still send a different response.
	ErrEncode = errors.New("respond: encode response")

	// ErrWrite means the status and headers were already sent and writing
	// the body failed (usually the client disconnected). The response
	// cannot be changed.
	ErrWrite = errors.New("respond: write response")
)

// APIError is the body of an error response.
type APIError struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

// ErrorBody is the {"error": {...}} envelope that error responses are sent in.
type ErrorBody struct {
	Error APIError `json:"error"`
}

// NewErrorBody builds an ErrorBody from its parts.
func NewErrorBody(code string, msg string, fields map[string]string) ErrorBody {
	return ErrorBody{
		Error: APIError{
			Code:    code,
			Message: msg,
			Fields:  fields,
		},
	}
}

// JSON encodes v and writes it with the given status. The returned error
// wraps ErrEncode or ErrWrite; see HandleError for the default handling.
func JSON(w http.ResponseWriter, status int, v any) error {
	jsonBytes, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrEncode, err)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, err = w.Write(jsonBytes)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrWrite, err)
	}

	return nil
}

// Error writes an error envelope with the given status, code and message.
func Error(w http.ResponseWriter, status int, code string, msg string) {
	err := JSON(w, status, NewErrorBody(code, msg, nil))
	if err != nil {
		log.Printf("respond.Error: %v", err)
	}
}

// HandleError is the default handling for an error returned by JSON:
// an encode failure becomes a 500 response, a write failure is logged,
// and nil does nothing.
func HandleError(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	if errors.Is(err, ErrEncode) {
		Error(w, http.StatusInternalServerError, "server_error", "something went wrong")
		return
	}
	log.Printf("respond: %v", err)
}

// SendJSON writes v with JSON and handles any error with HandleError.
func SendJSON(w http.ResponseWriter, status int, v any) {
	HandleError(w, JSON(w, status, v))
}
