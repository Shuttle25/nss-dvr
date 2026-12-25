package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Role is fixed per listener: the local listener has full rights, the remote one
// requires a login and is subject to pkg/policy.
type Role int

const (
	RoleLocal Role = iota
	RoleRemote
)

type roleKey struct{}

const (
	sessionCookie  = "nssdvr_s"
	sessionTTL     = 30 * 24 * time.Hour
	loginFailDelay = 500 * time.Millisecond
)

// sleep is injectable so tests can observe the wrong-password delay.
var sleep = time.Sleep

// RoleFrom returns the request's role. A proxy header (Cf-Connecting-IP,
// X-Forwarded-For) means the request came through a tunnel, so it is remote even
// on the local listener. With no role in the context, remote (the safe default).
func RoleFrom(r *http.Request) Role {
	if r.Header.Get("Cf-Connecting-IP") != "" || r.Header.Get("X-Forwarded-For") != "" {
		return RoleRemote
	}
	if v, ok := r.Context().Value(roleKey{}).(Role); ok {
		return v
	}
	return RoleRemote
}

func withRole(role Role, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), roleKey{}, role)))
	})
}

type auth struct {
	attempt  sync.Mutex // serializes password checks so failures are globally rate-limited
	hash     []byte
	mu       sync.Mutex
	sessions map[string]time.Time
}

func newAuth(hash string) *auth {
	return &auth{hash: []byte(hash), sessions: map[string]time.Time{}}
}

func (a *auth) valid(r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := a.sessions[c.Value]
	if ok && time.Now().After(exp) {
		delete(a.sessions, c.Value)
		return false
	}
	return ok
}

// requireLogin lets local requests through and demands a session for remote ones.
func (a *auth) requireLogin(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if RoleFrom(r) == RoleLocal || r.URL.Path == "/login.html" || r.URL.Path == "/api/login" || a.valid(r) {
			h.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/stream" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"login required"}`))
			return
		}
		http.Redirect(w, r, "/login.html", http.StatusFound)
	})
}

func (a *auth) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
	a.attempt.Lock()
	ok := len(a.hash) != 0 && bcrypt.CompareHashAndPassword(a.hash, []byte(req.Password)) == nil
	if !ok {
		sleep(loginFailDelay) // held under the lock: parallel guesses queue up
	}
	a.attempt.Unlock()
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"wrong password"}`))
		return
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		http.Error(w, "rng", http.StatusInternalServerError)
		return
	}
	tok := base64.RawURLEncoding.EncodeToString(b)
	now := time.Now()
	a.mu.Lock()
	for k, exp := range a.sessions {
		if now.After(exp) {
			delete(a.sessions, k)
		}
	}
	a.sessions[tok] = now.Add(sessionTTL)
	a.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: tok, Path: "/", MaxAge: int(sessionTTL / time.Second),
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: RoleFrom(r) == RoleRemote}) // never trust X-Forwarded-Proto
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"ok":true}`))
}

func (a *auth) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		a.mu.Lock()
		delete(a.sessions, c.Value)
		a.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: RoleFrom(r) == RoleRemote})
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"ok":true}`))
}

// localOnly rejects requests that are remote by role or by proxy header, even
// when they hold a valid session on the local listener.
func localOnly(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if RoleFrom(r) == RoleRemote {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"error":"not allowed remotely"}`))
			return
		}
		h.ServeHTTP(w, r)
	})
}

// newMux registers the routes for one listener. Task 6 MUST register every
// risky (local-only) route through localOnly(...), and only when role == RoleLocal.
func newMux(s *server, role Role) *http.ServeMux {
	if s.auth == nil {
		s.auth = newAuth("")
	}
	inner := http.NewServeMux()
	inner.Handle("/", staticHandler())
	inner.HandleFunc("/stream", s.serveStream)
	inner.HandleFunc("/api/info", s.serveInfo)
	if role == RoleLocal {
		inner.Handle("/api/local/ping", localOnly(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"ok":true}`))
		})))
	}
	s.registerSettingsAPI(inner, role)
	registerRecordings(inner, s, role)
	inner.Handle("POST /api/login", requireJSON(s.auth.login))
	inner.Handle("POST /api/logout", requireJSON(s.auth.logout))

	var h http.Handler = withRole(role, s.auth.requireLogin(inner))
	if role == RoleLocal {
		h = checkHost(s.listen, h)
	}
	mux := http.NewServeMux()
	mux.Handle("/", noFraming(h))
	return mux
}

// noFraming forbids embedding the UI in frames (clickjacking).
func noFraming(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		h.ServeHTTP(w, r)
	})
}

// hostOf returns the host part of a Host header or listen address, without
// port or IPv6 brackets, lower-cased.
func hostOf(hostport string) string {
	h := hostport
	if hh, _, err := net.SplitHostPort(hostport); err == nil {
		h = hh
	}
	return strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(h, "["), "]"))
}

// checkHost guards the local listener against DNS rebinding: a page on another
// site whose name resolves to 127.0.0.1 would send its own Host header. Only
// loopback names, and the exact host of a non-wildcard listen address, pass.
func checkHost(listen string, h http.Handler) http.Handler {
	allowed := map[string]bool{"127.0.0.1": true, "localhost": true, "::1": true}
	if lh := hostOf(listen); lh != "" && lh != "0.0.0.0" && lh != "::" {
		allowed[lh] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[hostOf(r.Host)] {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"error":"unexpected Host header"}`))
			return
		}
		h.ServeHTTP(w, r)
	})
}
