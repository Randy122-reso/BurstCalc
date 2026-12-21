// Package httpapi berisi handler JSON API, middleware keamanan (request ID,
// rate limit, batas body, CIDR), dan autentikasi Bearer token admin.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"
)

// Kode error API yang dipakai konsisten di seluruh endpoint.
const (
	CodeInvalidJSON         = "invalid_json"
	CodePayloadTooLarge     = "payload_too_large"
	CodeValidationFailed    = "validation_failed"
	CodeUnknownFormat       = "unknown_format"
	CodeUnauthorized        = "unauthorized"
	CodeTokenLocked         = "token_locked"
	CodeRateLimited         = "rate_limited"
	CodeServerBusy          = "server_busy"
	CodeNotFound            = "not_found"
	CodeMethodNotAllowed    = "method_not_allowed"
	CodeIPNotAllowed        = "ip_not_allowed"
	CodeApplyDisabled       = "apply_disabled"
	CodeInternalError       = "internal_error"
	CodeIdempotencyConflict = "idempotency_conflict"
)

// APIError adalah objek error di dalam envelope response.
type APIError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"requestId"`
	Details   any    `json:"details,omitempty"`
}

type errorEnvelope struct {
	Error APIError `json:"error"`
}

// WriteJSON menulis response JSON dengan header yang konsisten.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		WriteError(w, nil, http.StatusInternalServerError, CodeInternalError, "Terjadi kesalahan internal.", nil)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// WriteError menulis error dengan format {"error":{code,message,requestId,details}}.
func WriteError(w http.ResponseWriter, r *http.Request, status int, code, message string, details any) {
	reqID := ""
	if r != nil {
		reqID = RequestIDFromContext(r.Context())
	}
	data, err := json.Marshal(errorEnvelope{Error: APIError{
		Code:      code,
		Message:   message,
		RequestID: reqID,
		Details:   details,
	}})
	if err != nil {
		// Fallback statis: details tidak bisa di-marshal.
		data = []byte(`{"error":{"code":"internal_error","message":"Terjadi kesalahan internal.","requestId":""}}`)
		status = http.StatusInternalServerError
	}
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// requestError adalah kesalahan decode body yang sudah dipetakan ke HTTP.
type requestError struct {
	Status  int
	Code    string
	Message string
}

func (e *requestError) Error() string { return e.Code + ": " + e.Message }

// decodeJSON membaca tepat satu nilai JSON dari body dengan batas ukuran.
// Body kosong, JSON rusak, tipe salah, field asing, data sisa, dan body
// terlalu besar dipetakan ke requestError yang sesuai.
func decodeJSON(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) *requestError {
	if r.Body == nil {
		return &requestError{Status: http.StatusBadRequest, Code: CodeInvalidJSON, Message: "Body JSON wajib diisi."}
	}
	if maxBytes <= 0 {
		maxBytes = 16384
	}
	if r.ContentLength > maxBytes {
		return &requestError{Status: http.StatusRequestEntityTooLarge, Code: CodePayloadTooLarge, Message: "Body request melebihi batas ukuran."}
	}
	body := http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return &requestError{Status: http.StatusRequestEntityTooLarge, Code: CodePayloadTooLarge, Message: "Body request melebihi batas ukuran."}
		}
		if errors.Is(err, io.EOF) {
			return &requestError{Status: http.StatusBadRequest, Code: CodeInvalidJSON, Message: "Body JSON kosong."}
		}
		return &requestError{Status: http.StatusBadRequest, Code: CodeInvalidJSON, Message: "Body JSON tidak valid."}
	}
	// Pastikan tidak ada data tambahan setelah nilai JSON pertama.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return &requestError{Status: http.StatusRequestEntityTooLarge, Code: CodePayloadTooLarge, Message: "Body request melebihi batas ukuran."}
		}
		return &requestError{Status: http.StatusBadRequest, Code: CodeInvalidJSON, Message: "Body JSON memuat data tambahan setelah nilai pertama."}
	}
	return nil
}

// retryAfterSeconds membulatkan durasi tunggu ke atas dalam detik (minimal 1).
func retryAfterSeconds(d time.Duration) int {
	sec := int(math.Ceil(d.Seconds()))
	if sec < 1 {
		sec = 1
	}
	return sec
}

// setRetryAfter memasang header Retry-After dalam detik.
func setRetryAfter(w http.ResponseWriter, d time.Duration) int {
	sec := retryAfterSeconds(d)
	w.Header().Set("Retry-After", strconv.Itoa(sec))
	return sec
}

// requestIDKey adalah tipe key context untuk request ID.
type requestIDKey struct{}

// RequestIDFromContext mengambil request ID dari context.
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(requestIDKey{}).(string); ok {
		return v
	}
	return ""
}
