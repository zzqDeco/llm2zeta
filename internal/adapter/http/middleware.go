package httpadapter

import (
	"compress/gzip"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/zzqDeco/llm2zeta/internal/domain"
)

type statusRecorder struct {
	http.ResponseWriter
	status    int
	bytes     int
	errorCode domain.ErrorCode
}

func (r *statusRecorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
		r.ResponseWriter.WriteHeader(code)
	}
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(p)
	r.bytes += n
	return n, err
}

func (h *Handler) wrapRoute(route string, requireAuth bool, next func(w http.ResponseWriter, r *http.Request, reqID string) domain.ErrorCode) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqID := strings.TrimSpace(r.Header.Get("X-Request-Id"))
		if !isSafeRequestID(reqID) {
			reqID = newRequestID()
		}
		w.Header().Set("X-Request-Id", reqID)

		ctx, endSpan := h.propagator.StartServerSpan(r.Context(), r.Method+" "+route, r.Header)
		defer endSpan()
		r = r.WithContext(ctx)

		rec := &statusRecorder{ResponseWriter: w}
		panicked := false
		defer func() {
			if recov := recover(); recov != nil {
				panicked = true
				if rec.status == 0 {
					_, rec.errorCode = writeDomainError(rec, domain.NewInternalError("internal server error", nil))
				}
			}
			status := rec.status
			if status == 0 {
				status = http.StatusOK
			}
			h.observer.RecordHTTPRequest(ctx, domain.HTTPRequestEvent{
				RequestID:     reqID,
				Route:         route,
				Method:        r.Method,
				Status:        status,
				ResponseBytes: rec.bytes,
				Duration:      time.Since(start),
				ErrorCode:     rec.errorCode,
				Panic:         panicked,
			})
		}()

		if requireAuth && !h.authorize(r) {
			_, rec.errorCode = writeDomainError(rec, domain.NewUnauthorizedError("missing or invalid bearer token"))
			return
		}

		rec.errorCode = next(rec, r, reqID)
	}
}

func (h *Handler) authorize(r *http.Request) bool {
	if h.cfg.InboundAPIKey == "" {
		return true
	}
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	var supplied string
	if len(authz) > 7 && strings.EqualFold(authz[:7], "Bearer ") {
		supplied = strings.TrimSpace(authz[7:])
	} else if xkey := strings.TrimSpace(r.Header.Get("X-Api-Key")); xkey != "" {
		supplied = xkey
	}
	if supplied == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(supplied), []byte(h.cfg.InboundAPIKey)) == 1
}

func readBoundedBody(r *http.Request, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = 2 * 1024 * 1024
	}
	var reader io.Reader = r.Body
	enc := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Encoding")))
	switch enc {
	case "", "identity":
	case "gzip":
		gz, err := gzip.NewReader(io.LimitReader(r.Body, maxBytes+1))
		if err != nil {
			return nil, domain.NewInvalidRequestError("invalid gzip request body", err)
		}
		defer gz.Close()
		reader = gz
	default:
		return nil, domain.NewInvalidRequestError("unsupported content-encoding", nil)
	}

	limited := io.LimitReader(reader, maxBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, domain.NewPayloadTooLargeError("request body exceeds maximum allowed size")
		}
		return nil, domain.NewInvalidRequestError("failed to read request body", err)
	}
	if int64(len(data)) > maxBytes {
		return nil, domain.NewPayloadTooLargeError("request body exceeds maximum allowed size")
	}
	return data, nil
}

func isSafeRequestID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' {
			continue
		}
		return false
	}
	return true
}

func newRequestID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "req-0"
	}
	return hex.EncodeToString(b[:])
}
