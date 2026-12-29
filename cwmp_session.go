package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

const cwmpCookie = "modern_acs_cwmp"
const cwmpSessionTTL = 2 * time.Minute
const cwmpMaxActive = 1024
const cwmpMaxBuffered = 32 << 20
const cwmpMaxCompleted = 16384

var (
	errSessionUnknown             = errors.New("unknown or expired CWMP session")
	errSessionBusy                = errors.New("session already active or committing")
	errSessionCapacity            = errors.New("CWMP session capacity reached")
	errPendingRPC                 = errors.New("pending RPC is not implemented")
	statOK, statErr, statRejected atomic.Uint64
	cwmpSessions                  = newCWMPManager(time.Now)
	parseAdmission                = make(chan struct{}, 32)
)

type bufferedCWMP struct {
	inform     cwmpInform
	deadline   time.Time
	committing bool
}
type cwmpManager struct {
	mu                                sync.Mutex
	active                            map[string]*bufferedCWMP
	device                            map[string]string
	completed                         map[string]time.Time
	now                               func() time.Time
	ttl                               time.Duration
	maxActive, maxBytes, maxCompleted int
	bytes                             int
	expired                           uint64
	started                           uint64
}

func newCWMPManager(now func() time.Time) *cwmpManager {
	return &cwmpManager{active: map[string]*bufferedCWMP{}, device: map[string]string{}, completed: map[string]time.Time{}, now: now, ttl: cwmpSessionTTL, maxActive: cwmpMaxActive, maxBytes: cwmpMaxBuffered, maxCompleted: cwmpMaxCompleted}
}
func (m *cwmpManager) remove(token string, s *bufferedCWMP) {
	delete(m.active, token)
	delete(m.device, s.inform.Device)
	m.bytes -= s.inform.Bytes
}
func (m *cwmpManager) prune(now time.Time) {
	for token, s := range m.active {
		if !s.committing && !s.deadline.After(now) {
			m.remove(token, s)
			m.expired++
		}
	}
	for token, deadline := range m.completed {
		if !deadline.After(now) {
			delete(m.completed, token)
		}
	}
}
func (m *cwmpManager) sweep(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.mu.Lock()
			m.prune(m.now())
			m.mu.Unlock()
		}
	}
}
func (m *cwmpManager) begin(inform cwmpInform) (string, error) {
	var secret [32]byte
	if _, e := rand.Read(secret[:]); e != nil {
		return "", e
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.prune(now)
	if _, ok := m.device[inform.Device]; ok {
		return "", errSessionBusy
	}
	if len(m.active) >= m.maxActive || inform.Bytes > m.maxBytes-m.bytes {
		return "", errSessionCapacity
	}
	m.active[token] = &bufferedCWMP{inform: inform, deadline: now.Add(m.ttl)}
	m.device[inform.Device] = token
	m.bytes += inform.Bytes
	m.started++
	return token, nil
}
func (m *cwmpManager) isActive(token string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune(m.now())
	_, ok := m.active[token]
	return ok
}
func (m *cwmpManager) acquire(token string) (*bufferedCWMP, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune(m.now())
	if _, ok := m.completed[token]; ok {
		return nil, true, nil
	}
	s := m.active[token]
	if s == nil {
		return nil, false, errSessionUnknown
	}
	if s.committing {
		return nil, false, errSessionBusy
	}
	s.committing = true
	return s, false, nil
}
func (m *cwmpManager) release(token string, s *bufferedCWMP, success bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if !success {
		s.committing = false
		m.prune(now)
		return
	}
	m.remove(token, s)
	// Bound replay tombstones; they retain neither parameters nor identity.
	if len(m.completed) >= m.maxCompleted {
		var oldest string
		var t time.Time
		for k, v := range m.completed {
			if oldest == "" || v.Before(t) {
				oldest = k
				t = v
			}
		}
		delete(m.completed, oldest)
	}
	m.completed[token] = now.Add(m.ttl)
}

type cwmpSessionStats struct {
	Active   int    `json:"active_sessions"`
	Buffered int    `json:"buffered_bytes"`
	Expired  uint64 `json:"expired_sessions"`
	Started  uint64 `json:"started_sessions"`
}

func (m *cwmpManager) stats() cwmpSessionStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune(m.now())
	return cwmpSessionStats{len(m.active), m.bytes, m.expired, m.started}
}
func cookieToken(r *http.Request) (string, bool) {
	var token string
	count := 0
	for _, c := range r.Cookies() {
		if c.Name == cwmpCookie {
			count++
			token = c.Value
		}
	}
	if count != 1 {
		return "", false
	}
	b, e := base64.RawURLEncoding.DecodeString(token)
	return token, e == nil && len(b) == 32 && base64.RawURLEncoding.EncodeToString(b) == token
}
func sessionCookie(token string, age int) *http.Cookie {
	return &http.Cookie{Name: cwmpCookie, Value: token, Path: "/cwmp", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: age}
}

type commitInform func(context.Context, cwmpInform, string) error

func cwmpHandler(w http.ResponseWriter, r *http.Request) {
	serveCWMP(w, r, cwmpSessions, func(ctx context.Context, i cwmpInform, token string) error {
		if store == nil {
			return errors.New("storage unavailable")
		}
		return store.CommitCWMP(ctx, i, token)
	})
}
func serveCWMP(w http.ResponseWriter, r *http.Request, m *cwmpManager, commit commitInform) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST only", 405)
		return
	}
	select {
	case parseAdmission <- struct{}{}:
		defer func() { <-parseAdmission }()
	default:
		http.Error(w, "CWMP request capacity reached", 503)
		return
	}
	body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCWMPBody))
	if e != nil {
		statErr.Add(1)
		var tooLarge *http.MaxBytesError
		if errors.As(e, &tooLarge) {
			http.Error(w, "CWMP message too large", 413)
		} else {
			http.Error(w, "CWMP read failed", 400)
		}
		return
	}
	token, hasCookie := cookieToken(r)
	if len(body) != 0 {
		i, e := parseCWMPInform(body)
		if e != nil {
			if errors.Is(e, errInvalidIdentity) {
				statRejected.Add(1)
				http.Error(w, "invalid DeviceId", 403)
			} else {
				statErr.Add(1)
				http.Error(w, "invalid or unsupported CWMP Inform", 400)
			}
			return
		}
		if hasCookie && m.isActive(token) {
			statRejected.Add(1)
			http.Error(w, "CWMP session already active", 409)
			return
		}
		token, e = m.begin(i)
		if e != nil {
			if errors.Is(e, errSessionBusy) {
				statRejected.Add(1)
				http.Error(w, "device already has an active session", 409)
			} else {
				http.Error(w, "CWMP session unavailable", 503)
			}
			return
		}
		http.SetCookie(w, sessionCookie(token, int(m.ttl/time.Second)))
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		w.Write(informResponse(i))
		return
	}
	// Only a server-issued session cookie authorizes the empty POST transition.
	if !hasCookie {
		statRejected.Add(1)
		http.Error(w, "missing CWMP session", 409)
		return
	}
	s, replay, e := m.acquire(token)
	if e != nil {
		statRejected.Add(1)
		http.Error(w, "unknown, expired or busy CWMP session", 409)
		return
	}
	if !replay {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		digest := sha256.Sum256([]byte(token))
		e = commit(ctx, s.inform, hex.EncodeToString(digest[:]))
		cancel()
		if e == nil {
			// Only one committing request owns this state; publish metrics once.
			committedFields.add(time.Since(fieldsSince), uint64(len(s.inform.Values)))
			statOK.Add(1)
		}
		m.release(token, s, e == nil)
		if e != nil {
			statErr.Add(1)
			if errors.Is(e, errPendingRPC) {
				http.Error(w, "pending RPC dispatch is not supported", 501)
			} else {
				http.Error(w, "CWMP session commit failed; retry empty POST", 503)
			}
			return
		}
	}
	http.SetCookie(w, sessionCookie("", -1))
	w.WriteHeader(http.StatusNoContent)
}
