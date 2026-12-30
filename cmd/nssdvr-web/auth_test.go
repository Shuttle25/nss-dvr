package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"nssdvr/pkg/dvr"
	"nssdvr/pkg/dvr/fakedvr"
)

const testPass = "s3cret"

func testServer(t *testing.T) (*server, *fakedvr.DVR) {
	t.Helper()
	f := fakedvr.New(t)
	host, port := f.Host()
	client, err := dvr.New(dvr.Config{Host: host, Port: port, Username: "admin", Password: "000000"})
	if err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(testPass), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return &server{client: client, chans: "0007", hubs: map[string]*hub{}, auth: newAuth(string(hash)),
		dataDir: t.TempDir(), backupsKeep: 50}, f
}

func do(h http.Handler, method, path, body string, hdr map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = "127.0.0.1:8090"
	for k, v := range hdr {
		if k == "Host" {
			r.Host = v
			continue
		}
		r.Header.Set(k, v)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func login(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	w := do(h, "POST", "/api/login", `{"password":"`+testPass+`"}`, jsonHdr)
	if w.Code != 200 {
		t.Fatalf("login %d %s", w.Code, w.Body)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == "nssdvr_s" {
			if !c.HttpOnly || c.MaxAge < 29*24*3600 {
				t.Errorf("cookie flags: %+v", c)
			}
			return c
		}
	}
	t.Fatal("no session cookie")
	return nil
}

func TestRemoteNeedsLogin(t *testing.T) {
	s, _ := testServer(t)
	h := newMux(s, RoleRemote)
	w := do(h, "GET", "/api/info", "", nil)
	if w.Code != 401 || !strings.Contains(w.Header().Get("Content-Type"), "json") {
		t.Fatalf("got %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	w = do(h, "GET", "/", "", nil)
	if w.Code != 302 || w.Header().Get("Location") != "/login.html" {
		t.Fatalf("page: %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := do(h, "GET", "/login.html", "", nil); w.Code != 200 {
		t.Fatalf("login page %d", w.Code)
	}
	c := login(t, h)
	if w := do(h, "GET", "/api/info", "", nil, c); w.Code != 200 {
		t.Fatalf("after login: %d", w.Code)
	}
	do(h, "POST", "/api/logout", "", jsonHdr, c)
	if w := do(h, "GET", "/api/info", "", nil, c); w.Code != 401 {
		t.Fatalf("after logout: %d", w.Code)
	}
}

func TestLocalNeedsNoLogin(t *testing.T) {
	s, _ := testServer(t)
	if w := do(newMux(s, RoleLocal), "GET", "/api/info", "", nil); w.Code != 200 {
		t.Fatalf("local: %d", w.Code)
	}
}

func TestForwardedHeaderIsRemote(t *testing.T) {
	s, _ := testServer(t)
	h := newMux(s, RoleLocal)
	for _, hd := range []string{"Cf-Connecting-IP", "X-Forwarded-For"} {
		if w := do(h, "GET", "/api/info", "", map[string]string{hd: "1.2.3.4"}); w.Code != 401 {
			t.Errorf("%s: %d, want 401", hd, w.Code)
		}
	}
}

func TestWrongPasswordDelayed(t *testing.T) {
	s, _ := testServer(t)
	var slept time.Duration
	old := sleep
	sleep = func(d time.Duration) { slept += d }
	defer func() { sleep = old }()
	w := do(newMux(s, RoleRemote), "POST", "/api/login", `{"password":"nope"}`, jsonHdr)
	if w.Code != 401 {
		t.Fatalf("code %d", w.Code)
	}
	if slept < 500*time.Millisecond {
		t.Fatalf("delay %s < 500ms", slept)
	}
	if len(w.Result().Cookies()) != 0 {
		t.Error("cookie set on failure")
	}
}

func TestEmptyHashNeverLogsIn(t *testing.T) {
	s, _ := testServer(t)
	s.auth = newAuth("")
	old := sleep
	sleep = func(time.Duration) {}
	defer func() { sleep = old }()
	if w := do(newMux(s, RoleRemote), "POST", "/api/login", `{"password":""}`, jsonHdr); w.Code != 401 {
		t.Fatalf("code %d", w.Code)
	}
}

func TestRemoteCannotWriteLocalOnly(t *testing.T) {
	s, f := testServer(t)
	h := newMux(s, RoleRemote)
	c := login(t, h)
	w := do(h, "POST", "/api/settings/network", `{"changes":{"general.stream_mode":"optimized"}}`, jsonHdr, c)
	if w.Code != 403 {
		t.Fatalf("code %d", w.Code)
	}
	f.Lock()
	defer f.Unlock()
	if len(f.Stores) != 0 {
		t.Fatalf("stores: %v", f.Stores)
	}
}

func TestForwardedWithSessionCannotUseLocalOnly(t *testing.T) {
	s, _ := testServer(t)
	c := login(t, newMux(s, RoleRemote)) // sessions are shared via s.auth
	h := newMux(s, RoleLocal)
	if w := do(h, "GET", "/api/local/ping", "", nil); w.Code != 200 {
		t.Fatalf("local ping %d", w.Code)
	}
	w := do(h, "GET", "/api/local/ping", "", map[string]string{"Cf-Connecting-IP": "1.2.3.4"}, c)
	if w.Code != 403 {
		t.Fatalf("got %d, want 403", w.Code)
	}
	if w := do(newMux(s, RoleRemote), "GET", "/api/local/ping", "", nil, c); w.Code != 404 {
		t.Fatalf("remote mux ping %d, want 404", w.Code)
	}
}

func TestConcurrentWrongPasswordsSerialized(t *testing.T) {
	s, _ := testServer(t)
	var mu sync.Mutex
	var total time.Duration
	active, maxActive := 0, 0
	old := sleep
	sleep = func(d time.Duration) {
		mu.Lock()
		active++
		if active > maxActive {
			maxActive = active
		}
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
		active--
		total += d
		mu.Unlock()
	}
	defer func() { sleep = old }()
	h := newMux(s, RoleRemote)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); do(h, "POST", "/api/login", `{"password":"x"}`, jsonHdr) }()
	}
	wg.Wait()
	if total < time.Second || maxActive != 1 {
		t.Fatalf("total delay %s, max concurrent %d", total, maxActive)
	}
}

func TestRemoteCookieSecure(t *testing.T) {
	s, _ := testServer(t)
	c := login(t, newMux(s, RoleRemote))
	if !c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie: %+v", c)
	}
}

func TestInfoReportsRole(t *testing.T) {
	s, _ := testServer(t)
	get := func(h http.Handler, hdr map[string]string, c ...*http.Cookie) string {
		w := do(h, "GET", "/api/info", "", hdr, c...)
		var m map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		r, _ := m["role"].(string)
		return r
	}
	if r := get(newMux(s, RoleLocal), nil); r != "local" {
		t.Fatalf("local listener: %q", r)
	}
	h := newMux(s, RoleRemote)
	if r := get(h, nil, login(t, h)); r != "remote" {
		t.Fatalf("remote listener: %q", r)
	}
}

func TestLocalHostHeaderChecked(t *testing.T) {
	s, _ := testServer(t)
	h := newMux(s, RoleLocal)
	for host, want := range map[string]int{"evil.example": 403, "evil.example:8090": 403, "127.0.0.1:8090": 200,
		"localhost:8090": 200, "[::1]:8090": 200, "LOCALHOST": 200, "192.0.2.7:8090": 403} {
		w := do(h, "GET", "/api/info", "", map[string]string{"Host": host})
		if w.Code != want {
			t.Errorf("Host %s: %d, want %d", host, w.Code, want)
		}
		if want == 403 && decode(t, w.Body.Bytes())["error"] == nil {
			t.Errorf("Host %s: no JSON error: %s", host, w.Body)
		}
		if w.Header().Get("X-Frame-Options") != "DENY" || w.Header().Get("Content-Security-Policy") != "frame-ancestors 'none'" {
			t.Errorf("Host %s: framing headers %v", host, w.Header())
		}
	}
	// The exact host of a specific listen address is accepted too; a wildcard adds nothing.
	s.listen = "192.0.2.7:8090"
	if w := do(newMux(s, RoleLocal), "GET", "/api/info", "", map[string]string{"Host": "192.0.2.7:8090"}); w.Code != 200 {
		t.Errorf("listen host: %d", w.Code)
	}
	s.listen = "0.0.0.0:8090"
	if w := do(newMux(s, RoleLocal), "GET", "/api/info", "", map[string]string{"Host": "0.0.0.0:8090"}); w.Code != 403 {
		t.Errorf("wildcard listen host: %d", w.Code)
	}
}

func TestRemoteFramingHeaders(t *testing.T) {
	s, _ := testServer(t)
	w := do(newMux(s, RoleRemote), "GET", "/login.html", "", map[string]string{"Host": "dvr.example.org"})
	if w.Code != 200 || w.Header().Get("X-Frame-Options") != "DENY" || w.Header().Get("Content-Security-Policy") != "frame-ancestors 'none'" {
		t.Errorf("%d %v", w.Code, w.Header())
	}
}

// R23: a remote user must not learn a hidden credential by naming it in
// base (conflict answer) or changes ("unchanged" answer).
func TestRemoteCannotProbeSecrets(t *testing.T) {
	s, f := testServer(t)
	h := newMux(s, RoleRemote)
	c := login(t, h)
	for _, body := range []string{
		`{"base":{"camera.admin_password":"guess"},"changes":{"general.post_record_time":"15"}}`,
		`{"base":{"camera.admin_password":""},"changes":{"general.post_record_time":"15"}}`,
		`{"changes":{"general.post_record_time":"15","general.ftp_passwd":"guess"}}`,
	} {
		w := do(h, "POST", "/api/settings/record", body, jsonHdr, c)
		if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), `"dvr"`) {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	f.Lock()
	defer f.Unlock()
	if len(f.Stores) != 0 {
		t.Fatalf("stores: %v", f.Stores)
	}
}
