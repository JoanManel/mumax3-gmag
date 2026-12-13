package gpucontrol

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/mumax/3/cmd/mumax3-server/internal/coordwire"
)

const coordinationProtocol = "gmag-gpu-control/1"
const coordinationPrefix = "/coordination/v1/"

// Private handler; no listener, configuration loader or production caller.
// The lifetime gate is mandatory even for lookup and status. Transport limits
// are explicit caller configuration; there are no workload limits here.
type coordinationHandler struct {
	mu            sync.Mutex
	m             *DurableManager
	address       string
	maxBody       int64
	maxIdentifier int
	stopping      bool
}

func loopbackAddress(address string) bool {
	host, port, e := net.SplitHostPort(address)
	ip := net.ParseIP(host)
	p, pe := strconv.Atoi(port)
	return e == nil && pe == nil && p > 0 && p <= 65535 && ip != nil && ip.IsLoopback()
}
func newCoordinationHandler(m *DurableManager, address string, maxBody int64, maxIdentifier int) (*coordinationHandler, error) {
	if m == nil || !loopbackAddress(address) || maxBody <= 0 || maxIdentifier <= 0 {
		return nil, ErrIdentity
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.coordinationGateLocked(); err != nil {
		return nil, err
	}
	return &coordinationHandler{m: m, address: address, maxBody: maxBody, maxIdentifier: maxIdentifier}, nil
}
func (h *coordinationHandler) stop() { h.mu.Lock(); defer h.mu.Unlock(); h.stopping = true }

// Only the authority call holds the shutdown gate. Body reads and response
// writes must not prevent stopping the handler.
func (h *coordinationHandler) run(fn func() ([]byte, error)) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stopping {
		return nil, ErrBlocked
	}
	return fn()
}
func replyError(w http.ResponseWriter, status int, code string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"protocol": coordinationProtocol, "code": code})
}
func replyAuthorityError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrIdentity), errors.Is(err, ErrRevision), errors.Is(err, errOperationConflict):
		replyError(w, 409, "conflict")
	case errors.Is(err, ErrBlocked):
		replyError(w, 423, "blocked")
	default:
		replyError(w, 503, "authority_unavailable")
	}
}
func withinIdentifiers(o map[string]any, max int) bool {
	for _, key := range []string{"authority_id", "recipient_id", "profile_id"} {
		if len(o[key].(string)) > max {
			return false
		}
	}
	for _, s := range o["scope"].([]any) {
		if len(s.(string)) > max {
			return false
		}
	}
	for _, pair := range o["gpu_keys"].([]any) {
		if len(pair.([]any)[0].(string)) > max {
			return false
		}
	}
	return true
}
func (h *coordinationHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !loopbackAddress(r.RemoteAddr) || r.Host != h.address || r.Header.Get("Origin") != "" {
		replyError(w, 403, "local_only")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" {
		replyError(w, 400, "invalid_target")
		return
	}
	headers := r.Header.Values("Authorization")
	// The immutable policy has no mutation or rotation path in this slice.
	e := h.m.store.enrollment
	if len(headers) != 1 || !e.control.authenticate(headers[0]) {
		replyError(w, 401, "unauthorized")
		return
	}
	switch {
	case r.URL.Path == coordinationPrefix+"status" && r.Method == http.MethodGet:
		body, err := h.run(func() ([]byte, error) {
			status, err := h.m.coordinationStatus()
			if err != nil {
				return nil, err
			}
			return json.Marshal(status)
		})
		if err != nil {
			replyAuthorityError(w, err)
			return
		}
		_, _ = w.Write(body)
	case r.URL.Path == coordinationPrefix+"permission" && r.Method == http.MethodPost:
		ct, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || ct != "application/json" {
			replyError(w, 400, "invalid_content_type")
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, h.maxBody))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				replyError(w, 422, "message_too_large")
			} else {
				replyError(w, 400, "invalid_json")
			}
			return
		}
		if !utf8.Valid(raw) || !json.Valid(raw) {
			replyError(w, 400, "invalid_json")
			return
		}
		o, err := coordwire.ParseOperation(raw)
		if err != nil || !withinIdentifiers(o, h.maxIdentifier) {
			replyError(w, 422, "invalid_operation")
			return
		}
		if !e.authorizes(o) {
			replyError(w, 403, "scope_forbidden")
			return
		}
		body, err := h.run(func() ([]byte, error) { return h.m.wirePermission(raw) })
		if err != nil {
			replyAuthorityError(w, err)
			return
		}
		_, _ = w.Write(body)
	case strings.HasPrefix(r.URL.Path, coordinationPrefix+"operations/") && r.Method == http.MethodGet:
		id, err := coordwire.UUIDHex(strings.TrimPrefix(r.URL.Path, coordinationPrefix+"operations/"))
		if err != nil {
			replyError(w, 422, "invalid_operation_id")
			return
		}
		body, err := h.run(func() ([]byte, error) { return h.m.coordinationReceipt(id) })
		if err != nil {
			replyAuthorityError(w, err)
			return
		}
		if body == nil {
			replyError(w, 404, "receipt_not_found")
			return
		}
		_, _ = w.Write(body)
	default:
		replyError(w, 404, "not_found")
	}
}
