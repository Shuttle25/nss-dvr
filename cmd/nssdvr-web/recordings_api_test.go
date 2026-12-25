package main

import (
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"nssdvr/pkg/dvr"
	"nssdvr/pkg/dvr/fakedvr"
)

const fixtureT = "20261225071039" // wall-clock time of the synthetic fixture frames

func TestPlaybackEmpty(t *testing.T) {
	s, _ := testServer(t)
	w := do(newMux(s, RoleLocal), "GET", "/api/recordings/stream?ch=0&t="+fixtureT, "", nil)
	if w.Code != 404 || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %q %s", w.Code, w.Header().Get("Content-Type"), w.Body)
	}
	if e := decode(t, w.Body.Bytes())["error"]; e != "no video at this time" {
		t.Errorf("error %v", e)
	}
}

func TestPlaybackStream(t *testing.T) {
	s, f := testServer(t)
	f.Lock()
	f.Playback[fixtureT] = f.Live
	f.Unlock()
	w := do(newMux(s, RoleLocal), "GET", "/api/recordings/stream?ch=1&t="+fixtureT+"&speed=2", "", nil)
	if w.Code != 200 || w.Header().Get("X-Start") != fixtureT {
		t.Fatalf("%d X-Start=%q %s", w.Code, w.Header().Get("X-Start"), w.Body)
	}
	b := w.Body.Bytes()
	var n int
	for len(b) > 0 {
		if len(b) < 16 {
			t.Fatalf("truncated frame header")
		}
		l := int(binary.BigEndian.Uint32(b))
		if b[4] != 1 {
			t.Errorf("frame for channel %d", b[4])
		}
		if n == 0 && b[5] != 1 {
			t.Errorf("first frame not key")
		}
		ts := binary.BigEndian.Uint64(b[8:])
		if want := []uint64{0, 200000}; n < 2 && ts != want[n] {
			t.Errorf("frame %d ts %d µs, want %d", n, ts, want[n])
		}
		b = b[16+l:]
		n++
	}
	if n != 2 {
		t.Errorf("%d frames, want 2", n)
	}
}

func TestPlaybackBadParams(t *testing.T) {
	s, _ := testServer(t)
	h := newMux(s, RoleLocal)
	for _, q := range []string{"ch=16&t=" + fixtureT, "ch=0&t=2026", "ch=0&t=" + fixtureT + "&speed=3",
		"ch=0&t=" + fixtureT + "&q=hd"} {
		if w := do(h, "GET", "/api/recordings/stream?"+q, "", nil); w.Code != 400 {
			t.Errorf("%s: %d", q, w.Code)
		}
	}
}

func TestPlaybackDefaultQuality(t *testing.T) {
	for _, tc := range []struct {
		role Role
		q    string
		want dvr.StreamType
	}{{RoleLocal, "", dvr.StreamMain}, {RoleRemote, "", dvr.StreamSub}, {RoleRemote, "main", dvr.StreamMain}, {RoleLocal, "sub", dvr.StreamSub}} {
		r := httptest.NewRequest("GET", "/api/recordings/stream?q="+tc.q, nil)
		r = r.WithContext(context.WithValue(r.Context(), roleKey{}, tc.role))
		if got, ok := playbackQuality(r); !ok || got != tc.want {
			t.Errorf("role %d q=%q: %v %v", tc.role, tc.q, got, ok)
		}
	}
}

func TestDownloadTooLong(t *testing.T) {
	s, _ := testServer(t)
	h := newMux(s, RoleLocal)
	for _, q := range []string{
		"ch=0&from=20261225070000&to=20261225080001", // 3601 s
		"ch=0&from=20261225070000&to=20261225070000", // to == from
		"ch=0&from=20261225070000&to=20261225065900", // to < from
		"ch=16&from=20261225070000&to=20261225070100",
		"ch=0&from=2026-12-25&to=20261225070100",
	} {
		if w := do(h, "GET", "/api/recordings/download?"+q, "", nil); w.Code != 400 {
			t.Errorf("%s: %d %s", q, w.Code, w.Body)
		}
	}
}

// plentyOfDisk makes the free-space check pass regardless of the test machine's disk.
func plentyOfDisk(t *testing.T) {
	freeSpace = func(string) (uint64, error) { return 100 << 30, nil }
	t.Cleanup(func() { freeSpace = statfsFree })
}

func TestStatfsFree(t *testing.T) {
	if n, err := statfsFree(t.TempDir()); err != nil || n == 0 {
		t.Fatalf("statfsFree = %d, %v", n, err)
	}
}

func TestDownloadClip(t *testing.T) {
	s, f := testServer(t)
	plentyOfDisk(t)
	var created string
	onClipTemp = func(p string) { created = p }
	t.Cleanup(func() { onClipTemp = nil })
	f.Lock()
	f.Playback[fixtureT] = f.Live
	f.Unlock()
	// The fixture holds 0.2 s of video: the stream ends (EOF) long before "to".
	w := do(newMux(s, RoleLocal), "GET", "/api/recordings/download?ch=0&from="+fixtureT+"&to=20261225080000", "", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("%d %q %s", w.Code, w.Header().Get("Content-Type"), w.Body)
	}
	if cd := w.Header().Get("Content-Disposition"); cd != `attachment; filename="ch1_`+fixtureT+`.mp4"` {
		t.Errorf("Content-Disposition %q", cd)
	}
	if w.Header().Get("X-Truncated") != "" {
		t.Errorf("clean EOF marked truncated")
	}
	b := w.Body.Bytes()
	if len(b) < 8 || string(b[4:8]) != "ftyp" {
		t.Fatalf("body does not start with ftyp: % x", b[:min(16, len(b))])
	}
	tmp := filepath.Join(s.dataDir, "tmp")
	if filepath.Dir(created) != tmp {
		t.Errorf("temp file %q not under %s", created, tmp)
	}
	if fi, err := os.Stat(tmp); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("tmp dir: %v %v", fi, err)
	}
	if ents, _ := os.ReadDir(tmp); len(ents) != 0 {
		t.Errorf("temp files left: %v", ents)
	}
}

func TestDownloadBusy(t *testing.T) {
	s, f := testServer(t)
	plentyOfDisk(t)
	f.Lock()
	f.Playback[fixtureT] = f.Live
	f.Unlock()
	downloadSlot <- struct{}{} // another download holds the slot
	w := do(newMux(s, RoleLocal), "GET", "/api/recordings/download?ch=0&from="+fixtureT+"&to=20261225071539", "", nil)
	<-downloadSlot
	if w.Code != 503 || decode(t, w.Body.Bytes())["error"] != "another download is in progress" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	// The slot is released after a download finishes.
	for i := 0; i < 2; i++ {
		if w := do(newMux(s, RoleLocal), "GET", "/api/recordings/download?ch=0&from="+fixtureT+"&to=20261225071539", "", nil); w.Code != 200 {
			t.Fatalf("run %d: %d %s", i, w.Code, w.Body)
		}
	}
}

func TestDownloadConcurrent(t *testing.T) {
	// A DVR that starts playback and then stalls keeps the first download busy.
	release := make(chan struct{})
	s := rawDVRServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	plentyOfDisk(t)
	h := newMux(s, RoleLocal)
	done := make(chan int)
	go func() {
		done <- do(h, "GET", "/api/recordings/download?ch=0&from="+fixtureT+"&to=20261225071539", "", nil).Code
	}()
	deadline := time.Now().Add(5 * time.Second)
	for len(downloadSlot) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	w := do(h, "GET", "/api/recordings/download?ch=1&from="+fixtureT+"&to=20261225071539", "", nil)
	if w.Code != 503 {
		t.Errorf("second download: %d %s", w.Code, w.Body)
	}
	close(release)
	<-done
}

func TestDownloadLowDisk(t *testing.T) {
	s, f := testServer(t)
	f.Lock()
	f.Playback[fixtureT] = f.Live
	f.Unlock()
	freeSpace = func(string) (uint64, error) { return 1 << 30, nil }
	t.Cleanup(func() { freeSpace = statfsFree })
	w := do(newMux(s, RoleLocal), "GET", "/api/recordings/download?ch=0&from="+fixtureT+"&to=20261225071539", "", nil)
	if w.Code != 507 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if e, _ := decode(t, w.Body.Bytes())["error"].(string); !strings.Contains(e, "disk space") || strings.Contains(e, s.dataDir) {
		t.Errorf("error %q", e)
	}
}

func TestSweepClipTemps(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"nssdvr-clip-123.mp4", "nssdvr-clip-abc", "keep.mp4", "pdr_config_20261225-000000.dat"} {
		os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600)
	}
	sweepClipTemps(dir)
	ents, _ := os.ReadDir(dir)
	var left []string
	for _, e := range ents {
		left = append(left, e.Name())
	}
	if strings.Join(left, ",") != "keep.mp4,pdr_config_20261225-000000.dat" {
		t.Fatalf("left %v", left)
	}
	sweepClipTemps(filepath.Join(dir, "missing")) // no directory yet: no panic, nothing to do
}

func TestDownloadOpenTimeout(t *testing.T) {
	// The DVR answers 200 but never sends a byte.
	s := rawDVRServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	plentyOfDisk(t)
	clipOpenTimeout = 100 * time.Millisecond
	t.Cleanup(func() { clipOpenTimeout = 15 * time.Second })
	start := time.Now()
	w := do(newMux(s, RoleLocal), "GET", "/api/recordings/download?ch=0&from="+fixtureT+"&to=20261225080000", "", nil)
	if w.Code != 504 || time.Since(start) > 5*time.Second {
		t.Fatalf("%d after %s: %s", w.Code, time.Since(start), w.Body)
	}
	if len(downloadSlot) != 0 {
		t.Errorf("slot not released")
	}
}

func TestDownloadTruncated(t *testing.T) {
	live, err := os.ReadFile(filepath.Join(fakedvr.TestdataDir(), "synthetic_live_0007.bin"))
	if err != nil {
		t.Fatal(err)
	}
	// The DVR sends the fixture, then stalls long before "to".
	s := rawDVRServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write(live)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	plentyOfDisk(t)
	clipStall = 200 * time.Millisecond
	t.Cleanup(func() { clipStall = stallTimeout })
	w := do(newMux(s, RoleLocal), "GET", "/api/recordings/download?ch=0&from="+fixtureT+"&to=20261225080000", "", nil)
	if w.Code != 200 || w.Header().Get("X-Truncated") != "1" {
		t.Fatalf("%d X-Truncated=%q %s", w.Code, w.Header().Get("X-Truncated"), w.Body)
	}
	if b := w.Body.Bytes(); len(b) < 8 || string(b[4:8]) != "ftyp" {
		t.Errorf("no ftyp")
	}
}

// rawDVRServer is a server whose DVR is a bare handler (no auth) for odd playback behaviour.
func rawDVRServer(t *testing.T, h http.HandlerFunc) *server {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(func() { ts.CloseClientConnections(); ts.Close() })
	u, _ := url.Parse(ts.URL)
	port, _ := strconv.Atoi(u.Port())
	client, err := dvr.New(dvr.Config{Host: u.Hostname(), Port: port, Username: "admin", Password: "x"})
	if err != nil {
		t.Fatal(err)
	}
	return &server{client: client, chans: "0001", hubs: map[string]*hub{}, auth: newAuth(""), dataDir: t.TempDir(), backupsKeep: 1}
}

func TestDownloadEmpty(t *testing.T) {
	s, _ := testServer(t)
	plentyOfDisk(t)
	w := do(newMux(s, RoleLocal), "GET", "/api/recordings/download?ch=0&from="+fixtureT+"&to=20261225071539", "", nil)
	if w.Code != 404 || decode(t, w.Body.Bytes())["error"] != "no video at this time" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestSearchProxy(t *testing.T) {
	s, f := testServer(t)
	f.Lock()
	f.Search["year=2026&month=12"] = "[Storage]\n  MAIN\n[/Storage]\n[Data]\n25\n[/Data]\n"
	f.Unlock()
	h := newMux(s, RoleLocal)
	w := do(h, "GET", "/api/recordings/search?year=2026&month=12", "", nil)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	m := decode(t, w.Body.Bytes())
	if m["hdd_ok"] != false {
		t.Errorf("hdd_ok %v", m["hdd_ok"])
	}
	if d, _ := m["Days"].([]any); len(d) != 1 || d[0] != 25.0 {
		t.Errorf("Days %v", m["Days"])
	}
	if st, _ := m["Storage"].([]any); len(st) != 1 || st[0] != "MAIN" {
		t.Errorf("Storage %v", m["Storage"])
	}
	for _, q := range []string{"", "year=abc", "year=2026&month=13", "year=2026&month=12&day=32", "year=2026&month=12&day=1&hour=24"} {
		if w := do(h, "GET", "/api/recordings/search?"+q, "", nil); w.Code != 400 {
			t.Errorf("%q: %d", q, w.Code)
		}
	}
}

func TestRecordingsRemoteNeedsLogin(t *testing.T) {
	s, _ := testServer(t)
	h := newMux(s, RoleRemote)
	if w := do(h, "GET", "/api/recordings/search?year=2026", "", nil); w.Code != 401 {
		t.Errorf("no session: %d", w.Code)
	}
	c := login(t, h)
	if w := do(h, "GET", "/api/recordings/search?year=2026", "", nil, c); w.Code != 200 {
		t.Errorf("with session: %d %s", w.Code, w.Body)
	}
}
