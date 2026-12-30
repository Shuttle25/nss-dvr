// Package fakedvr is an in-process fake of an NSS/Raysharp PDR-M800 DVR for
// offline tests. It speaks Digest auth (realm "Control"), serves and stores
// menus, reports record state and streams a synthetic PDVR fixture.
package fakedvr

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// RecordingRefusal is the body the fake answers (with HTTP 406) to a store
// while its setup is locked, or while recording and RefuseWhileRecording is
// set. The locked-setup answer is verified on the device (2026-12-30); that
// recording gives the same answer is an assumption until tested with an HDD.
const RecordingRefusal = "Current OSD Setup Entered"

// RecordStartOK is the device's body for an accepted RecordStart (sic).
const RecordStartOK = "RecordStart Commnad Process Success"

// Username and Password are the credentials the fake accepts.
const (
	Username = "admin"
	Password = "000000"
	realm    = "Control"
)

// Store is one recorded store request.
type Store struct {
	Section string
	Values  url.Values
}

// DVR is the fake device. Exported fields may be set before or between
// requests; guard concurrent access with Lock when the server is live.
type DVR struct {
	sync.Mutex
	Server               *httptest.Server
	Menus                map[string]string // section -> raw menu text (mutated by store)
	Stores               []Store           // every store request, in order
	Controls             []string          // Cmd values of control.cgi POSTs, in order
	Calls                []string          // "store:<section>", "control:<Cmd>", in order
	Recording            bool              // control.cgi state
	RefuseWhileRecording bool              // store answers RecordingRefusal when Recording
	Live                 []byte            // PDVR stream served by monitor.cgi (looped)
	Playback             map[string][]byte // Time param (YYYYMMDDhhmmss) -> PDVR stream
	Search               map[string]string // raw query string -> response body
	Down                 bool              // when true, close connections immediately
	FailRecordStart      bool              // RecordStart answers 500 and changes nothing
	IgnoreRecordStart    bool              // RecordStart answers 200 but recording stays off
	FailRecordStop       bool              // RecordStop stops recording, then answers 500
	DropStoreKey         string            // a store silently ignores this dotted key
	// HDD: status reports a working hard disk. Note: with HDD false a plain
	// RecordStart still turns Recording on (older tests rely on it); set
	// NoDiskStartLocks to get the device's real no-disk behaviour.
	HDD         bool
	Monitors    []string // StreamType of every monitor.cgi request, in order
	SetupLocked bool     // every store answers 406 RecordingRefusal
	// NoDiskStartLocks mimics what the device did on 2026-12-30: RecordStart
	// without an HDD answered 200 RecordStartOK, recording stayed off, and
	// every later store was refused until a power cycle (SetupLocked).
	NoDiskStartLocks bool
	// OnRequest, when set, sees every request first (before Down is checked),
	// without the lock held; it may Lock and change fields.
	OnRequest func(r *http.Request)

	done      chan struct{}
	closeOnce sync.Once

	nonces map[string]bool
	cmsids map[string]bool
}

const (
	statusText = "CurrentTime: 2026/12/25 07:09:50\nOperationTime: 0:02:13\n" +
		"VideoConnectedChannel: 0007\nAudioConnectedChannel: 000F\nVideoRecordChannel: 0000\n" +
		"AlarmChannel: 0000\nMotionDetection: 0000\nDigitalInput: 0000\nDigitalOutput: 0000\nSystemCheck: 0000\n" +
		"BuzzerOn: NO\nTotalHddSize: 0G\nFreeHddSize: 0G\nPossibleRecordTime: 0:00:00\n" +
		"BackupOn: NO\nRecordOn: NO\nScheduleOn: NO\nHardDiskOK: NO\n"
	configXML   = "<?xml version=\"1.0\"?>\n<Config><Device>TESTDVR1</Device></Config>\n"
	emptySearch = "[Storage]\n  MAIN\n[/Storage]\n[Data]\n[/Data]\n"
)

var menuSections = []string{"record", "network", "display", "device", "camera", "system", "disk", "backup"}

// New starts a fake DVR using ../testdata relative to this package.
func New(t testing.TB) *DVR {
	t.Helper()
	d, err := Start(TestdataDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

// TestdataDir returns the pkg/dvr/testdata directory, located relative to this
// source file so it works from any package or working directory.
func TestdataDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "testdata")
}

// Start loads menus/*.txt and synthetic_live_0007.bin from dataDir and starts
// the server on a random local port.
func Start(dataDir string) (*DVR, error) {
	return start(dataDir, "")
}

// StartOn is like Start but listens on addr (e.g. "127.0.0.1:7070").
func StartOn(dataDir, addr string) (*DVR, error) {
	return start(dataDir, addr)
}

func start(dataDir, addr string) (*DVR, error) {
	d := &DVR{
		Menus:    map[string]string{},
		Playback: map[string][]byte{},
		Search:   map[string]string{},
		done:     make(chan struct{}),
		nonces:   map[string]bool{},
		cmsids:   map[string]bool{},
	}
	for _, s := range menuSections {
		b, err := os.ReadFile(filepath.Join(dataDir, "menus", s+".txt"))
		if err != nil {
			return nil, err
		}
		d.Menus[s] = string(b)
	}
	live, err := os.ReadFile(filepath.Join(dataDir, "synthetic_live_0007.bin"))
	if err != nil {
		return nil, err
	}
	d.Live = live
	d.Server = httptest.NewUnstartedServer(http.HandlerFunc(d.serve))
	if addr != "" {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			return nil, err
		}
		d.Server.Listener.Close()
		d.Server.Listener = l
	}
	d.Server.Start()
	return d, nil
}

// Close shuts the server down.
func (d *DVR) Close() {
	d.closeOnce.Do(func() { close(d.done) })
	d.Server.CloseClientConnections()
	d.Server.Close()
}

// Host returns the listen host and port.
func (d *DVR) Host() (string, int) {
	h, p, _ := net.SplitHostPort(d.Server.Listener.Addr().String())
	n, _ := strconv.Atoi(p)
	return h, n
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func md5hex(s string) string { h := md5.Sum([]byte(s)); return hex.EncodeToString(h[:]) }

var kvRe = regexp.MustCompile(`(\w+)=(?:"([^"]*)"|([^,\s]+))`)

// authorized reports whether the request carries a valid CMSID or Digest.
func (d *DVR) authorized(r *http.Request) bool {
	if c, err := r.Cookie("CMSID"); err == nil && d.cmsids[c.Value] {
		return true
	}
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Digest ") {
		return false
	}
	f := map[string]string{}
	for _, m := range kvRe.FindAllStringSubmatch(h[7:], -1) {
		v := m[2]
		if v == "" {
			v = m[3]
		}
		f[m[1]] = v
	}
	if f["username"] != Username || !d.nonces[f["nonce"]] {
		return false
	}
	ha1 := md5hex(Username + ":" + realm + ":" + Password)
	ha2 := md5hex(r.Method + ":" + f["uri"])
	want := md5hex(ha1 + ":" + f["nonce"] + ":" + f["nc"] + ":" + f["cnonce"] + ":" + f["qop"] + ":" + ha2)
	return want == f["response"]
}

func (d *DVR) serve(w http.ResponseWriter, r *http.Request) {
	d.Lock()
	hook := d.OnRequest
	d.Unlock()
	if hook != nil {
		hook(r)
	}
	d.Lock()
	down := d.Down
	d.Unlock()
	if down {
		if hj, ok := w.(http.Hijacker); ok {
			if c, _, err := hj.Hijack(); err == nil {
				c.Close()
			}
		}
		return
	}
	d.Lock()
	ok := d.authorized(r)
	if !ok {
		nonce := randHex(16)
		d.nonces[nonce] = true
		d.Unlock()
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Digest realm="%s", domain="PDVR M800", nonce="%s", algorithm=MD5, qop="auth"`, realm, nonce))
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if _, err := r.Cookie("CMSID"); err != nil {
		id := randHex(16)
		d.cmsids[id] = true
		http.SetCookie(w, &http.Cookie{Name: "CMSID", Value: id, Path: "/"})
	}
	d.Unlock()
	w.Header().Set("Server", "PDR-M800/1.0")

	switch r.URL.Path {
	case "/info.cgi":
		d.info(w, r)
	case "/pdr_config.dat":
		io.WriteString(w, configXML)
	case "/status.cgi":
		d.Lock()
		hdd := d.HDD
		d.Unlock()
		if hdd {
			io.WriteString(w, strings.Replace(strings.Replace(statusText, "HardDiskOK: NO", "HardDiskOK: YES", 1),
				"TotalHddSize: 0G", "TotalHddSize: 931G", 1))
		} else {
			io.WriteString(w, statusText)
		}
	case "/control.cgi":
		d.control(w, r)
	case "/monitor.cgi":
		d.monitor(w, r)
	case "/playback.cgi":
		d.Lock()
		b := d.Playback[r.URL.Query().Get("Time")]
		d.Unlock()
		w.Write(b)
	case "/search.cgi":
		d.Lock()
		body, ok := d.Search[r.URL.RawQuery]
		d.Unlock()
		if !ok {
			body = emptySearch
		}
		io.WriteString(w, body)
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func (d *DVR) info(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("mode")
	if sec, ok := trimMenu(strings.TrimPrefix(mode, "store.")); ok && strings.HasPrefix(mode, "store.") && r.Method == http.MethodPost {
		form := postForm(r)
		d.Lock()
		defer d.Unlock()
		if _, known := d.Menus[sec]; !known {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		d.Stores = append(d.Stores, Store{Section: sec, Values: form})
		d.Calls = append(d.Calls, "store:"+sec)
		if d.SetupLocked || (d.Recording && d.RefuseWhileRecording) {
			w.WriteHeader(http.StatusNotAcceptable)
			io.WriteString(w, RecordingRefusal)
			return
		}
		for k, vs := range form {
			if k == d.DropStoreKey {
				continue
			}
			d.Menus[sec] = applyPath(d.Menus[sec], strings.Split(k, "."), vs[0])
		}
		return
	}
	if sec, ok := trimMenu(mode); ok {
		d.Lock()
		text, known := d.Menus[sec]
		d.Unlock()
		if known {
			io.WriteString(w, text)
			return
		}
	}
	w.WriteHeader(http.StatusBadRequest)
}

func trimMenu(m string) (string, bool) {
	if !strings.HasPrefix(m, "menu_") || !strings.HasSuffix(m, "_t") {
		return "", false
	}
	return strings.TrimSuffix(strings.TrimPrefix(m, "menu_"), "_t"), true
}

// applyPath sets the leaf at the dotted path inside nested <block> sections.
// Missing leaves are left alone.
func applyPath(text string, path []string, val string) string {
	lines := strings.Split(text, "\n")
	pi := 0 // how many path elements are open
	depth := 0
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		switch {
		case strings.HasPrefix(t, "</"):
			depth--
			if depth < pi {
				pi = depth
			}
		case strings.HasPrefix(t, "<") && strings.HasSuffix(t, ">"):
			name := strings.Trim(t, "<>")
			if pi == depth && pi < len(path)-1 && name == path[pi] {
				pi++
			}
			depth++
		case pi == len(path)-1 && depth == pi:
			if k, _, ok := strings.Cut(t, ":"); ok && k == path[pi] {
				ind := ln[:len(ln)-len(strings.TrimLeft(ln, " "))]
				lines[i] = ind + k + ": " + val
				return strings.Join(lines, "\n")
			}
		}
	}
	return text
}

func (d *DVR) control(w http.ResponseWriter, r *http.Request) {
	cmd := r.URL.Query().Get("Cmd")
	if r.Method == http.MethodPost {
		if c := postForm(r).Get("Cmd"); c != "" {
			cmd = c
		}
	}
	d.Lock()
	defer d.Unlock()
	switch {
	case r.Method == http.MethodGet && cmd == "State":
		st := "OFF"
		if d.Recording {
			st = "ON"
		}
		fmt.Fprintf(w, "<Status>\n  NormalRecord: %s\n  AutoBackup: OFF\n</Status>\n", st)
	case r.Method == http.MethodPost && cmd == "RecordStart" && d.FailRecordStart:
		d.Calls = append(d.Calls, "control:"+cmd)
		w.WriteHeader(http.StatusInternalServerError)
	case r.Method == http.MethodPost && cmd == "RecordStart" && d.IgnoreRecordStart:
		d.Calls = append(d.Calls, "control:"+cmd)
	case r.Method == http.MethodPost && cmd == "RecordStart" && d.NoDiskStartLocks && !d.HDD:
		d.Calls = append(d.Calls, "control:"+cmd)
		d.Controls = append(d.Controls, cmd)
		d.SetupLocked = true
		io.WriteString(w, RecordStartOK)
	case r.Method == http.MethodPost && cmd == "RecordStop" && d.FailRecordStop:
		d.Recording = false
		d.Controls = append(d.Controls, cmd)
		d.Calls = append(d.Calls, "control:"+cmd)
		w.WriteHeader(http.StatusInternalServerError)
	case r.Method == http.MethodPost && cmd == "RecordStop" && !d.Recording:
		d.Controls = append(d.Controls, cmd)
		d.Calls = append(d.Calls, "control:"+cmd)
		w.WriteHeader(http.StatusNotModified) // device: stopping while stopped
	case r.Method == http.MethodPost && (cmd == "RecordStart" || cmd == "RecordStop"):
		d.Recording = cmd == "RecordStart"
		d.Controls = append(d.Controls, cmd)
		d.Calls = append(d.Calls, "control:"+cmd)
		if cmd == "RecordStart" {
			io.WriteString(w, RecordStartOK)
		}
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

// monitor loops the Live fixture, one channel group (3 frames) per 200 ms,
// until the client disconnects.
func (d *DVR) monitor(w http.ResponseWriter, r *http.Request) {
	d.Lock()
	live := d.Live
	d.Monitors = append(d.Monitors, r.URL.Query().Get("StreamType"))
	d.Unlock()
	const hdrLen = 0x478
	if len(live) < hdrLen {
		return
	}
	w.Write(live[:hdrLen])
	var groups [][]byte
	var cur []byte
	rest := live[hdrLen:]
	n := 0
	for len(rest) >= 8 {
		total := int(rest[4]) | int(rest[5])<<8 | int(rest[6])<<16 | int(rest[7])<<24
		if total < 56 || total > len(rest) {
			break
		}
		cur = append(cur, rest[:total]...)
		rest = rest[total:]
		if n++; n%3 == 0 {
			groups = append(groups, cur)
			cur = nil
		}
	}
	if len(cur) > 0 {
		groups = append(groups, cur)
	}
	if len(groups) == 0 {
		return
	}
	fl, _ := w.(http.Flusher)
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for i := 0; ; i++ {
		if _, err := w.Write(groups[i%len(groups)]); err != nil {
			return
		}
		if fl != nil {
			fl.Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-d.done:
			return
		case <-tick.C:
		}
	}
}

// postForm parses a urlencoded body regardless of the Content-Type header.
func postForm(r *http.Request) url.Values {
	b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	v, _ := url.ParseQuery(string(b))
	return v
}
