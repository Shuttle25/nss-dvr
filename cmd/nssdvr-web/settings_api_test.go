package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"nssdvr/pkg/dvr/fakedvr"
)

var jsonHdr = map[string]string{"Content-Type": "application/json"}

func decode(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("json %q: %v", body, err)
	}
	return m
}

func storeCount(f *fakedvr.DVR) int {
	f.Lock()
	defer f.Unlock()
	return len(f.Stores)
}

func calls(f *fakedvr.DVR) []string {
	f.Lock()
	defer f.Unlock()
	return append([]string(nil), f.Calls...)
}

func backupFiles(t *testing.T, s *server) []string {
	t.Helper()
	ents, _ := os.ReadDir(filepath.Join(s.dataDir, "backups"))
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

func auditLines(t *testing.T, s *server) []map[string]any {
	t.Helper()
	fh, err := os.Open(filepath.Join(s.dataDir, "audit.log"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	var out []map[string]any
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		out = append(out, decode(t, sc.Bytes()))
	}
	return out
}

func TestSaveHappyPath(t *testing.T) {
	s, f := testServer(t)
	h := newMux(s, RoleLocal)
	w := do(h, "POST", "/api/settings/record",
		`{"base":{"general.post_record_time":"10","general.pre_record_time":"5"},
		  "changes":{"general.post_record_time":"15","general.pre_record_time":"5"}}`, jsonHdr)
	if w.Code != 200 || decode(t, w.Body.Bytes())["saved"] != true {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	f.Lock()
	if len(f.Stores) != 1 || len(f.Stores[0].Values) != 1 || f.Stores[0].Values.Get("general.post_record_time") != "15" {
		t.Errorf("stores %v", f.Stores)
	}
	f.Unlock()
	b := backupFiles(t, s)
	if len(b) != 1 || !regexp.MustCompile(`^pdr_config_\d{8}-\d{6}\.dat$`).MatchString(b[0]) {
		t.Fatalf("backups %v", b)
	}
	if st, _ := os.Stat(filepath.Join(s.dataDir, "backups", b[0])); st.Mode().Perm() != 0o600 {
		t.Errorf("backup mode %v", st.Mode())
	}
	a := auditLines(t, s)
	if len(a) != 1 {
		t.Fatalf("audit %v", a)
	}
	for k, v := range map[string]any{"role": "local", "user": "local", "section": "record",
		"key": "general.post_record_time", "old": "10", "new": "15", "result": "ok"} {
		if a[0][k] != v {
			t.Errorf("audit %s = %v, want %v", k, a[0][k], v)
		}
	}
	if _, err := time.Parse(time.RFC3339, a[0]["time"].(string)); err != nil {
		t.Errorf("audit time: %v", err)
	}
	// Nothing changed: no backup, no store.
	w = do(h, "POST", "/api/settings/record",
		`{"base":{"general.post_record_time":"15"},"changes":{"general.post_record_time":"15"}}`, jsonHdr)
	if w.Code != 200 || storeCount(f) != 1 || len(backupFiles(t, s)) != 1 {
		t.Fatalf("no-op save: %d %s stores=%d", w.Code, w.Body, storeCount(f))
	}
}

func TestSaveConflict(t *testing.T) {
	s, f := testServer(t)
	w := do(newMux(s, RoleLocal), "POST", "/api/settings/record",
		`{"base":{"general.post_record_time":"20"},"changes":{"general.post_record_time":"15"}}`, jsonHdr)
	m := decode(t, w.Body.Bytes())
	if w.Code != 409 || m["error"] != "conflict" || m["key"] != "general.post_record_time" || m["dvr"] != "10" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if storeCount(f) != 0 || len(backupFiles(t, s)) != 0 {
		t.Fatal("stored or backed up on conflict")
	}
}

func TestValidateTitle(t *testing.T) {
	s, f := testServer(t)
	h := newMux(s, RoleLocal)
	for _, title := range []string{"玄関", strings.Repeat("a", 21), "tab\there"} {
		body, _ := json.Marshal(map[string]any{"changes": map[string]string{"channel_00.title": title}})
		w := do(h, "POST", "/api/settings/camera", string(body), jsonHdr)
		if m := decode(t, w.Body.Bytes()); w.Code != 400 || m["key"] != "channel_00.title" {
			t.Errorf("%q: %d %s", title, w.Code, w.Body)
		}
	}
	if storeCount(f) != 0 {
		t.Fatal("stored an invalid title")
	}
	w := do(h, "POST", "/api/settings/camera", `{"changes":{"channel_00.title":"`+strings.Repeat("b", 20)+`"}}`, jsonHdr)
	if w.Code != 200 {
		t.Fatalf("20-char title: %d %s", w.Code, w.Body)
	}
}

func TestValidateOptionAndRange(t *testing.T) {
	s, f := testServer(t)
	h := newMux(s, RoleLocal)
	for _, c := range []string{
		`"general.post_record_time":"7"`,   // off step 5
		`"general.post_record_time":"305"`, // above max
		`"general.post_record_time":"0"`,   // below min
		`"general.post_record_time":"ten"`, // not a number
		`"general.preserve_limit":"9 days"`,
		`"general.no_such_key":"1"`,
		`"system.video_count":"4"`, // capability data is read-only
	} {
		w := do(h, "POST", "/api/settings/record", `{"changes":{`+c+`}}`, jsonHdr)
		m := decode(t, w.Body.Bytes())
		if w.Code != 400 || m["key"] == nil || m["error"] == nil {
			t.Errorf("%s: %d %s", c, w.Code, w.Body)
		}
	}
	if storeCount(f) != 0 {
		t.Fatal("stored an invalid value")
	}
	if w := do(h, "POST", "/api/settings/record", `{"changes":{"general.preserve_limit":"1 week"}}`, jsonHdr); w.Code != 200 {
		t.Fatalf("valid option: %d %s", w.Code, w.Body)
	}
}

func TestSaveRecordingRefusedThenRestart(t *testing.T) {
	s, f := testServer(t)
	h := newMux(s, RoleLocal)
	f.Lock()
	f.Recording, f.RefuseWhileRecording = true, true
	f.Unlock()
	body := `{"changes":{"general.post_record_time":"15"}}`
	w := do(h, "POST", "/api/settings/record", body, jsonHdr)
	if m := decode(t, w.Body.Bytes()); w.Code != 409 || m["error"] != "recording" || m["canRestart"] != true {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	f.Lock()
	f.Calls = nil
	f.Unlock()
	w = do(h, "POST", "/api/settings/record", `{"changes":{"general.post_record_time":"15"},"restartRecording":true}`, jsonHdr)
	if w.Code != 200 || decode(t, w.Body.Bytes())["saved"] != true {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	got := strings.Join(calls(f), ",")
	if got != "store:record,control:RecordStop,store:record,control:RecordStart" {
		t.Fatalf("call order %s", got)
	}
	f.Lock()
	defer f.Unlock()
	if !f.Recording {
		t.Error("recording not restarted")
	}
}

func TestRestartFailureAlert(t *testing.T) {
	s, f := testServer(t)
	h := newMux(s, RoleLocal)
	f.Lock()
	f.Recording, f.RefuseWhileRecording, f.FailRecordStart = true, true, true
	f.Unlock()
	w := do(h, "POST", "/api/settings/record", `{"changes":{"general.post_record_time":"15"},"restartRecording":true}`, jsonHdr)
	m := decode(t, w.Body.Bytes())
	if w.Code != 200 || m["saved"] != true || !strings.Contains(m["warning"].(string), "SITE NOT RECORDING") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	alert := func() string {
		w := do(h, "GET", "/api/info", "", nil)
		a, _ := decode(t, w.Body.Bytes())["alert"].(string)
		return a
	}
	if !strings.Contains(alert(), "SITE NOT RECORDING") {
		t.Fatalf("no sticky alert")
	}
	if a := auditLines(t, s); len(a) != 1 || !strings.Contains(a[0]["result"].(string), "restart failed") {
		t.Errorf("audit %v", a)
	}
	// Still off: the alert stays.
	do(h, "GET", "/api/control", "", nil)
	if alert() == "" {
		t.Fatal("alert cleared while not recording")
	}
	f.Lock()
	f.Recording = true
	f.Unlock()
	if w := do(h, "GET", "/api/control", "", nil); decode(t, w.Body.Bytes())["recording"] != true {
		t.Fatalf("control: %s", w.Body)
	}
	if a := alert(); a != "" {
		t.Fatalf("alert still %q after recording seen on", a)
	}
}

func TestSettingsDVRDown(t *testing.T) {
	s, f := testServer(t)
	h := newMux(s, RoleLocal)
	f.Lock()
	f.Down = true
	f.Unlock()
	start := time.Now()
	for _, req := range [][3]string{
		{"GET", "/api/settings/record", ""},
		{"POST", "/api/settings/record", `{"changes":{"general.post_record_time":"15"}}`},
		{"GET", "/api/control", ""},
	} {
		w := do(h, req[0], req[1], req[2], jsonHdr)
		if w.Code != 502 || decode(t, w.Body.Bytes())["error"] != "DVR unreachable" {
			t.Errorf("%s %s: %d %s", req[0], req[1], w.Code, w.Body)
		}
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("took %s", d)
	}
}

func TestRemoteRestoreNotRegistered(t *testing.T) {
	s, _ := testServer(t)
	h := newMux(s, RoleRemote)
	c := login(t, h)
	name := "pdr_config_20261225-070000.dat"
	if w := do(h, "POST", "/api/config/restore/"+name, `{}`, jsonHdr, c); w.Code != 404 {
		t.Fatalf("restore: %d", w.Code)
	}
	if w := do(h, "GET", "/api/config/backup/"+name, "", nil, c); w.Code != 404 {
		t.Fatalf("download: %d", w.Code)
	}
	// Forwarded requests on the local listener are refused too.
	w := do(newMux(s, RoleLocal), "POST", "/api/config/restore/"+name, `{}`,
		map[string]string{"Content-Type": "application/json", "Cf-Connecting-IP": "1.2.3.4"}, c)
	if w.Code != 403 {
		t.Fatalf("forwarded restore: %d", w.Code)
	}
}

func TestSettingsGet(t *testing.T) {
	s, _ := testServer(t)
	w := do(newMux(s, RoleLocal), "GET", "/api/settings/record", "", nil)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var resp struct {
		Section  string
		Options  map[string][]string
		Ranges   map[string]struct{ Min, Max, Step int }
		Values   map[string]string
		Order    []string
		Writable map[string]bool
	}
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Section != "record" || resp.Values["general.post_record_time"] != "10" || len(resp.Order) == 0 ||
		len(resp.Options["preserve_limit"]) == 0 {
		t.Fatalf("resp %+v", resp)
	}
	if r := resp.Ranges["general.post_record_time"]; r.Min != 5 || r.Max != 300 || r.Step != 5 {
		t.Errorf("range %+v", r)
	}
	if !resp.Writable["general.post_record_time"] || resp.Writable["system.video_count"] {
		t.Errorf("local writable %v / %v", resp.Writable["general.post_record_time"], resp.Writable["system.video_count"])
	}
	if len(resp.Writable) != len(resp.Values) {
		t.Errorf("writable %d entries, values %d", len(resp.Writable), len(resp.Values))
	}

	h := newMux(s, RoleRemote)
	c := login(t, h)
	w = do(h, "GET", "/api/settings/network", "", nil, c)
	json.Unmarshal(w.Body.Bytes(), &resp)
	if w.Code != 200 || resp.Writable["general.stream_mode"] {
		t.Fatalf("remote network: %d writable=%v", w.Code, resp.Writable["general.stream_mode"])
	}
	if w := do(h, "GET", "/api/settings/bogus", "", nil, c); w.Code != 404 {
		t.Errorf("unknown section %d", w.Code)
	}
}

func TestRemoteSaveAllowedKey(t *testing.T) {
	s, f := testServer(t)
	h := newMux(s, RoleRemote)
	c := login(t, h)
	w := do(h, "POST", "/api/settings/record", `{"changes":{"general.post_record_time":"20"}}`, jsonHdr, c)
	if w.Code != 200 || storeCount(f) != 1 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if a := auditLines(t, s); len(a) != 1 || a[0]["role"] != "remote" || a[0]["user"] != "remote" {
		t.Errorf("audit %v", a)
	}
	w = do(h, "POST", "/api/settings/record", `{"changes":{"system.video_count":"2"}}`, jsonHdr, c)
	if m := decode(t, w.Body.Bytes()); w.Code != 403 || m["error"] != "local-only setting" || m["key"] != "system.video_count" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestPostRequiresJSON(t *testing.T) {
	s, f := testServer(t)
	h := newMux(s, RoleLocal)
	for _, p := range []string{"/api/settings/record", "/api/control", "/api/config/restore/pdr_config_20261225-070000.dat",
		"/api/login", "/api/logout"} {
		w := do(h, "POST", p, `{"changes":{"general.post_record_time":"15"},"action":"record_start"}`,
			map[string]string{"Content-Type": "text/plain"})
		if w.Code != http.StatusUnsupportedMediaType {
			t.Errorf("%s: %d", p, w.Code)
		}
	}
	if len(calls(f)) != 0 {
		t.Fatalf("calls %v", calls(f))
	}
}

func TestControl(t *testing.T) {
	s, f := testServer(t)
	h := newMux(s, RoleLocal)
	w := do(h, "GET", "/api/control", "", nil)
	m := decode(t, w.Body.Bytes())
	if w.Code != 200 || m["recording"] != false || m["hdd_ok"] != false || m["dvr_time"] != "2026/12/25 07:09:50" || m["box_time"] == "" ||
		!strings.Contains(fmt.Sprint(m["box_tz"]), "DVR's zone GMT+00:00") || !strings.Contains(fmt.Sprint(m["box_tz"]), "(UTC") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	f.Lock()
	f.HDD = true
	f.Unlock()
	if w := do(h, "POST", "/api/control", `{"action":"record_start"}`, jsonHdr); w.Code != 200 {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	if w := do(h, "POST", "/api/control", `{"action":"clock_sync"}`, jsonHdr); w.Code != 200 {
		t.Fatalf("clock: %d %s", w.Code, w.Body)
	}
	if w := do(h, "POST", "/api/control", `{"action":"format_disk"}`, jsonHdr); w.Code != 400 {
		t.Fatalf("unknown action: %d", w.Code)
	}
	f.Lock()
	if !f.Recording || len(f.Stores) != 1 || f.Stores[0].Section != "system" || f.Stores[0].Values.Get("time.date") == "" {
		t.Errorf("recording=%v stores=%v", f.Recording, f.Stores)
	}
	f.Unlock()
	a := auditLines(t, s)
	if len(a) != 2 || a[0]["section"] != "control" || a[0]["key"] != "record_start" || a[0]["result"] != "ok" ||
		a[1]["key"] != "clock_sync" {
		t.Fatalf("audit %v", a)
	}

	// Failures are audited with the error text.
	f.Lock()
	f.FailRecordStart = true
	f.Unlock()
	if w := do(h, "POST", "/api/control", `{"action":"record_start"}`, jsonHdr); w.Code != 502 {
		t.Fatalf("failed start: %d %s", w.Code, w.Body)
	}
	if a := auditLines(t, s); len(a) != 3 || a[2]["result"] == "ok" || a[2]["result"] == "" {
		t.Fatalf("failure audit %v", a)
	}

	w = do(h, "GET", "/api/audit?limit=2", "", nil)
	var entries []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &entries); err != nil || len(entries) != 2 {
		t.Fatalf("audit api: %s", w.Body)
	}
	if entries[0]["key"] != "record_start" || entries[0]["result"] == "ok" {
		t.Errorf("newest first: %v", entries)
	}
}

func TestBackupsListDownloadPrune(t *testing.T) {
	s, _ := testServer(t)
	s.backupsKeep = 2
	h := newMux(s, RoleLocal)
	// Pre-existing older backups.
	dir := filepath.Join(s.dataDir, "backups")
	os.MkdirAll(dir, 0o700)
	for _, n := range []string{"pdr_config_20200101-000000.dat", "pdr_config_20200102-000000.dat"} {
		os.WriteFile(filepath.Join(dir, n), []byte("old"), 0o600)
	}
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("keep me"), 0o600)
	if w := do(h, "POST", "/api/settings/record", `{"changes":{"general.post_record_time":"20"}}`, jsonHdr); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	got := backupFiles(t, s)
	if len(got) != 3 || got[0] != "notes.txt" || got[1] != "pdr_config_20200102-000000.dat" {
		t.Fatalf("after prune %v", got)
	}
	w := do(h, "GET", "/api/config/backups", "", nil)
	var list []struct {
		Name string
		Time string
		Size int64
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list) != 2 || list[0].Name != got[2] || list[0].Size == 0 {
		t.Fatalf("list %s", w.Body)
	}
	w = do(h, "GET", "/api/config/backup/"+got[2], "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "TESTDVR1") || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("download %d %q", w.Code, w.Body)
	}
	for _, bad := range []string{"..%2f..%2fetc%2fpasswd", "notes.txt", "pdr_config_2020.dat"} {
		if w := do(h, "GET", "/api/config/backup/"+bad, "", nil); w.Code != 400 && w.Code != 404 {
			t.Errorf("%s: %d", bad, w.Code)
		}
		if w := do(h, "POST", "/api/config/restore/"+bad, `{}`, jsonHdr); w.Code != 400 && w.Code != 404 {
			t.Errorf("restore %s: %d", bad, w.Code)
		}
	}
	if w := do(h, "GET", "/api/config/backup/pdr_config_19990101-000000.dat", "", nil); w.Code != 404 {
		t.Errorf("missing: %d", w.Code)
	}
}

func TestLocalRestoreBacksUpFirst(t *testing.T) {
	s, f := testServer(t)
	h := newMux(s, RoleLocal)
	dir := filepath.Join(s.dataDir, "backups")
	os.MkdirAll(dir, 0o700)
	name := "pdr_config_20200101-000000.dat"
	os.WriteFile(filepath.Join(dir, name), []byte("<Config/>"), 0o600)
	// The fake has no /config.cgi, so the upload fails after the safety backup.
	w := do(h, "POST", "/api/config/restore/"+name, `{}`, jsonHdr)
	if w.Code != 502 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if len(backupFiles(t, s)) != 2 {
		t.Fatalf("no safety backup: %v", backupFiles(t, s))
	}
	if a := auditLines(t, s); len(a) != 1 || a[0]["section"] != "config" || a[0]["key"] != "restore" || a[0]["result"] == "ok" {
		t.Fatalf("audit %v", a)
	}
	_ = f
}

func alertOf(t *testing.T, h http.Handler) string {
	t.Helper()
	w := do(h, "GET", "/api/info", "", nil)
	a, _ := decode(t, w.Body.Bytes())["alert"].(string)
	return a
}

// A RecordStop that stops the DVR but errors on the reply must still be
// followed by a restart attempt.
func TestRecordStopErrorStillRestarts(t *testing.T) {
	s, f := testServer(t)
	h := newMux(s, RoleLocal)
	f.Lock()
	f.Recording, f.RefuseWhileRecording, f.FailRecordStop = true, true, true
	f.Unlock()
	w := do(h, "POST", "/api/settings/record", `{"changes":{"general.post_record_time":"15"},"restartRecording":true}`, jsonHdr)
	if w.Code != 502 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	c := calls(f)
	if len(c) == 0 || c[len(c)-1] != "control:RecordStart" {
		t.Fatalf("no restart after failed stop: %v", c)
	}
	f.Lock()
	rec := f.Recording
	f.Unlock()
	if !rec {
		t.Fatal("site left unrecorded")
	}
	if a := alertOf(t, h); a != "" {
		t.Errorf("alert %q although recording was restarted", a)
	}
}

func TestRecordStopAndStartErrorAlerts(t *testing.T) {
	s, f := testServer(t)
	h := newMux(s, RoleLocal)
	f.Lock()
	f.Recording, f.RefuseWhileRecording, f.FailRecordStop, f.FailRecordStart = true, true, true, true
	f.Unlock()
	w := do(h, "POST", "/api/settings/record", `{"changes":{"general.post_record_time":"15"},"restartRecording":true}`, jsonHdr)
	m := decode(t, w.Body.Bytes())
	if w.Code != 502 || !strings.Contains(fmt.Sprint(m["warning"]), "SITE NOT RECORDING") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if !strings.Contains(alertOf(t, h), "SITE NOT RECORDING") {
		t.Fatal("no sticky alert")
	}
}

// RecordStart answering OK is not enough: the state must be confirmed ON.
func TestRestartNotConfirmedAlerts(t *testing.T) {
	s, f := testServer(t)
	h := newMux(s, RoleLocal)
	f.Lock()
	f.Recording, f.RefuseWhileRecording = true, true
	f.Unlock()
	// Make RecordStart a silent no-op: answer 200 but never turn recording on.
	f.Lock()
	f.IgnoreRecordStart = true
	f.Unlock()
	w := do(h, "POST", "/api/settings/record", `{"changes":{"general.post_record_time":"15"},"restartRecording":true}`, jsonHdr)
	m := decode(t, w.Body.Bytes())
	if w.Code != 200 || !strings.Contains(fmt.Sprint(m["warning"]), "SITE NOT RECORDING") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if alertOf(t, h) == "" {
		t.Fatal("no sticky alert")
	}
}

// A RecordState read that started before the alert was set must not clear it.
func TestStaleRecordStateDoesNotClearAlert(t *testing.T) {
	s, _ := testServer(t)
	gen := s.alertGen()
	s.setAlert("SITE NOT RECORDING — x")
	s.sawRecording(gen, true) // stale read: began before the alert
	if s.alert == "" {
		t.Fatal("stale read cleared the alert")
	}
	s.sawRecording(s.alertGen(), false)
	if s.alert == "" {
		t.Fatal("OFF read cleared the alert")
	}
	s.sawRecording(s.alertGen(), true)
	if s.alert != "" {
		t.Fatal("fresh ON read did not clear the alert")
	}
}

func TestPruneKeepsNewBackupWhenClockWentBack(t *testing.T) {
	s, _ := testServer(t)
	s.backupsKeep = 2
	h := newMux(s, RoleLocal)
	dir := filepath.Join(s.dataDir, "backups")
	os.MkdirAll(dir, 0o700)
	for _, n := range []string{"pdr_config_20990101-000000.dat", "pdr_config_20990102-000000.dat"} {
		os.WriteFile(filepath.Join(dir, n), []byte("future"), 0o600)
	}
	w := do(h, "POST", "/api/settings/record", `{"changes":{"general.post_record_time":"20"}}`, jsonHdr)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	name := decode(t, w.Body.Bytes())["backup"].(string)
	if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
		t.Fatalf("new backup pruned: %v", err)
	}
	if got := backupFiles(t, s); len(got) != 2 {
		t.Fatalf("backups %v", got)
	}
}

func TestSaveNotApplied(t *testing.T) {
	s, f := testServer(t)
	f.Lock()
	f.DropStoreKey = "general.pre_record_time"
	f.Unlock()
	w := do(newMux(s, RoleLocal), "POST", "/api/settings/record",
		`{"changes":{"general.post_record_time":"20","general.pre_record_time":"3"}}`, jsonHdr)
	m := decode(t, w.Body.Bytes())
	if w.Code != 502 || m["error"] != "DVR did not apply" || m["key"] != "general.pre_record_time" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if a := auditLines(t, s); len(a) != 2 || !strings.Contains(a[0]["result"].(string), "did not apply") {
		t.Fatalf("audit %v", a)
	}
}

func TestRemoteSecretsRedacted(t *testing.T) {
	s, f := testServer(t)
	f.Lock()
	f.Menus["network"] = strings.Replace(f.Menus["network"], "pppoe_password: \n", "pppoe_password: hunter2\n", 1)
	f.Unlock()
	type resp struct {
		Values   map[string]string
		Writable map[string]bool
	}
	get := func(h http.Handler, c ...*http.Cookie) resp {
		w := do(h, "GET", "/api/settings/network", "", nil, c...)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		var r resp
		json.Unmarshal(w.Body.Bytes(), &r)
		return r
	}
	local := get(newMux(s, RoleLocal))
	key := ""
	for k, v := range local.Values {
		if v == "hunter2" {
			key = k
		}
	}
	if key == "" {
		t.Fatal("local view lacks the password value")
	}
	h := newMux(s, RoleRemote)
	c := login(t, h)
	remote := get(h, c)
	secrets := 0
	for k, v := range remote.Values {
		if secretPath(k) {
			secrets++
			if v != "" || remote.Writable[k] {
				t.Errorf("remote %s = %q writable=%v", k, v, remote.Writable[k])
			}
		}
	}
	if secrets < 3 || remote.Values[key] != "" {
		t.Fatalf("secrets=%d %s=%q", secrets, key, remote.Values[key])
	}
	for _, p := range []string{"a.pppoe_password", "x.user_id", "snmp[1].community", "b.api_key", "c.PassWD", "d.secret_x"} {
		if !secretPath(p) {
			t.Errorf("secretPath(%q) = false", p)
		}
	}
	for _, p := range []string{"general.stream_mode", "keypad_model", "key_frame.x"} {
		if secretPath(p) {
			t.Errorf("secretPath(%q) = true", p)
		}
	}
}

func TestRemoteAuditRedacted(t *testing.T) {
	s, _ := testServer(t)
	s.audit(RoleLocal, "network", "ddns.password", "old-pw", "new-pw", "ok")
	s.audit(RoleLocal, "record", "general.post_record_time", "10", "15", "ok")
	entries := func(h http.Handler, c ...*http.Cookie) map[string]auditEntry {
		w := do(h, "GET", "/api/audit", "", nil, c...)
		var list []auditEntry
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		out := map[string]auditEntry{}
		for _, e := range list {
			out[e.Key] = e
		}
		return out
	}
	if e := entries(newMux(s, RoleLocal))["ddns.password"]; e.Old != "old-pw" || e.New != "new-pw" {
		t.Errorf("local audit %+v", e)
	}
	h := newMux(s, RoleRemote)
	got := entries(h, login(t, h))
	if e := got["ddns.password"]; e.Old != "" || e.New != "" || e.Result != "ok" {
		t.Errorf("remote audit %+v", e)
	}
	if e := got["general.post_record_time"]; e.Old != "10" || e.New != "15" {
		t.Errorf("remote audit non-secret %+v", e)
	}
}

// restartSave posts a save that needs stop -> store -> start, with hook installed on the fake.
func restartSave(t *testing.T, ctx context.Context, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest("POST", "/api/settings/record",
		strings.NewReader(`{"changes":{"general.post_record_time":"15"},"restartRecording":true}`)).WithContext(ctx)
	r.Host = "127.0.0.1:8090"
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// The request's context ending during the restart must not turn a successful
// save into an error: the verify runs on its own budget.
func TestVerifyAfterRestartSurvivesRequestDeadline(t *testing.T) {
	s, f := testServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.Lock()
	f.Recording, f.RefuseWhileRecording = true, true
	f.OnRequest = func(r *http.Request) {
		f.Lock()
		restarted := len(f.Controls) > 0 && f.Controls[len(f.Controls)-1] == "RecordStart"
		f.Unlock()
		if restarted && r.URL.Query().Get("Cmd") == "State" {
			cancel() // the request's deadline passes while recording restarts
		}
	}
	f.Unlock()
	w := restartSave(t, ctx, newMux(s, RoleLocal))
	m := decode(t, w.Body.Bytes())
	if w.Code != 200 || m["saved"] != true || m["restarted"] != true || m["warning"] != nil {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if a := auditLines(t, s); len(a) != 1 || a[0]["result"] != "ok" {
		t.Errorf("audit %v", a)
	}
}

// A verify failure after a good restart reports both: stored, restarted, and the verify error.
func TestVerifyFailsAfterGoodRestart(t *testing.T) {
	s, f := testServer(t)
	stateSeen := false
	f.Lock()
	f.Recording, f.RefuseWhileRecording = true, true
	f.OnRequest = func(r *http.Request) {
		f.Lock()
		defer f.Unlock()
		restarted := len(f.Controls) > 0 && f.Controls[len(f.Controls)-1] == "RecordStart"
		switch {
		case restarted && r.URL.Query().Get("Cmd") == "State":
			stateSeen = true
		case stateSeen && r.URL.Path == "/info.cgi":
			f.Down = true
		}
	}
	f.Unlock()
	w := restartSave(t, context.Background(), newMux(s, RoleLocal))
	m := decode(t, w.Body.Bytes())
	if w.Code != 502 || m["stored"] != true || m["restarted"] != true || m["warning"] != nil ||
		!strings.Contains(fmt.Sprint(m["error"]), "re-reading") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	f.Lock()
	rec := f.Recording
	f.Unlock()
	if !rec {
		t.Error("recording not restarted")
	}
}

func TestBoxTZ(t *testing.T) {
	loc := time.FixedZone("XST", 3*3600+1800)
	if got := boxTZ(time.Date(2026, 12, 25, 0, 0, 0, 0, loc)); got != "XST (UTC+03:30)" {
		t.Errorf("fixed zone: %q", got)
	}
	if ny, err := time.LoadLocation("America/New_York"); err == nil {
		if got := boxTZ(time.Date(2026, 12, 25, 0, 0, 0, 0, ny)); got != "America/New_York, EST (UTC-05:00)" {
			t.Errorf("named zone: %q", got)
		}
	}
}

// Device, 2026-12-30: RecordStart without an HDD locks the DVR's setup, so it
// is refused before it reaches the DVR.
func TestRecordStartRefusedWithoutDisk(t *testing.T) {
	s, f := testServer(t)
	f.Lock()
	f.NoDiskStartLocks = true
	f.Unlock()
	w := do(newMux(s, RoleLocal), "POST", "/api/control", `{"action":"record_start"}`, jsonHdr)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "no hard disk") || !strings.Contains(w.Body.String(), `HardDiskOK \"NO\"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	f.Lock()
	defer f.Unlock()
	if len(f.Controls) != 0 || f.SetupLocked {
		t.Errorf("controls %v locked %v", f.Controls, f.SetupLocked)
	}
	if a := auditLines(t, s); len(a) != 1 || a[0]["result"] != `refused: no hard disk (HardDiskOK=NO)` {
		t.Errorf("audit %v", a)
	}
}

// A locked setup while not recording is not "recording": no stop/restart offer.
func TestSaveSetupLockedNotRecording(t *testing.T) {
	s, f := testServer(t)
	f.Lock()
	f.SetupLocked = true
	f.Unlock()
	w := do(newMux(s, RoleLocal), "POST", "/api/settings/record", `{"changes":{"general.post_record_time":"15"}}`, jsonHdr)
	m := decode(t, w.Body.Bytes())
	if w.Code != http.StatusConflict || m["canRestart"] != nil || !strings.Contains(fmt.Sprint(m["error"]), "setup is locked") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	f.Lock()
	defer f.Unlock()
	if len(f.Controls) != 0 {
		t.Errorf("controls %v", f.Controls)
	}
	if a := auditLines(t, s); len(a) != 1 || a[0]["result"] != "refused: DVR setup locked" {
		t.Errorf("audit %v", a)
	}
}

// An unusual zone (GMT+05:45) cannot match the box's zone by accident.
func TestClockSyncUsesDVRZone(t *testing.T) {
	s, f := testServer(t)
	f.Lock()
	f.Menus["system"] = strings.Replace(f.Menus["system"], "time_zone_data: GMT+00:00 (Standard)", "time_zone_data: GMT+05:45 (Standard)", 1)
	f.Unlock()
	zone := time.FixedZone("", 5*3600+45*60)
	before := time.Now().In(zone)
	if w := do(newMux(s, RoleLocal), "POST", "/api/control", `{"action":"clock_sync"}`, jsonHdr); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	f.Lock()
	st := f.Stores[len(f.Stores)-1]
	f.Unlock()
	got, err := time.ParseInLocation("2006/01/02 15:04:05", st.Values.Get("time.date")+" "+st.Values.Get("time.time"), zone)
	if err != nil || got.Before(before.Truncate(time.Second)) || got.Sub(before) > 5*time.Second {
		t.Fatalf("sent %v (%v), want about %v", got, err, before)
	}
}

// Daylight-saving zones change offset by rules we do not know: no sync.
func TestClockSyncRefusesDSTZone(t *testing.T) {
	s, f := testServer(t)
	f.Lock()
	f.Menus["system"] = strings.Replace(f.Menus["system"], "time_zone_data: GMT+00:00 (Standard)", "time_zone_data: GMT+01:00 (European DST)", 1)
	f.Unlock()
	w := do(newMux(s, RoleLocal), "POST", "/api/control", `{"action":"clock_sync"}`, jsonHdr)
	if w.Code == 200 || !strings.Contains(w.Body.String(), "daylight-saving") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	f.Lock()
	defer f.Unlock()
	if len(f.Stores) != 0 {
		t.Errorf("stores %v", f.Stores)
	}
}

// A system save that changes the zone is seen by the next sync and display.
func TestZoneCacheForgottenAfterSystemSave(t *testing.T) {
	s, _ := testServer(t)
	h := newMux(s, RoleLocal)
	if w := do(h, "GET", "/api/control", "", nil); !strings.Contains(w.Body.String(), "GMT+00:00") {
		t.Fatalf("%s", w.Body)
	}
	w := do(h, "POST", "/api/settings/system", `{"changes":{"time.time_zone_data":"GMT+03:00 (Standard)"}}`, jsonHdr)
	if w.Code != 200 {
		t.Fatalf("save %d %s", w.Code, w.Body)
	}
	if w := do(h, "GET", "/api/control", "", nil); !strings.Contains(w.Body.String(), "GMT+03:00") {
		t.Fatalf("display still old zone: %s", w.Body)
	}
}

func TestClockSyncSetupLocked(t *testing.T) {
	s, f := testServer(t)
	f.Lock()
	f.SetupLocked = true
	f.Unlock()
	w := do(newMux(s, RoleLocal), "POST", "/api/control", `{"action":"clock_sync"}`, jsonHdr)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "setup is locked") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

// If the recording state cannot be read after a refusal, never claim "locked,
// restart the DVR": the DVR may be recording.
func TestSaveRefusedStateUnknown(t *testing.T) {
	s, f := testServer(t)
	f.Lock()
	f.SetupLocked = true
	f.OnRequest = func(r *http.Request) {
		if r.URL.Query().Get("Cmd") == "State" {
			f.Lock()
			f.Down = true
			f.Unlock()
		}
	}
	f.Unlock()
	w := do(newMux(s, RoleLocal), "POST", "/api/settings/record", `{"changes":{"general.post_record_time":"15"}}`, jsonHdr)
	if w.Code != http.StatusBadGateway || strings.Contains(w.Body.String(), "restart the DVR") || !strings.Contains(w.Body.String(), "could not be read") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if a := auditLines(t, s); len(a) != 1 || a[0]["result"] != "refused; recording state unknown" {
		t.Errorf("audit %v", a)
	}
}

// A Start the DVR "accepts" but does not act on is an error, not "Done".
func TestRecordStartNotConfirmed(t *testing.T) {
	s, f := testServer(t)
	f.Lock()
	f.HDD, f.IgnoreRecordStart = true, true
	f.Unlock()
	w := do(newMux(s, RoleLocal), "POST", "/api/control", `{"action":"record_start"}`, jsonHdr)
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "recording OFF") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestParseDVRZone(t *testing.T) {
	for in, want := range map[string]int{
		"GMT+08:00 (Standard)": 8 * 3600, "GMT-03:30 (Standard)": -(3*3600 + 1800), "GMT+05:45 (Standard)": 5*3600 + 45*60,
		"GMT+00:00 (Standard)": 0, " GMT+14:00 (Standard) ": 14 * 3600,
	} {
		loc, _, err := parseDVRZone(in)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if _, off := time.Date(2026, 1, 1, 0, 0, 0, 0, loc).Zone(); off != want {
			t.Errorf("%q: offset %d want %d", in, off, want)
		}
	}
	for _, bad := range []string{"", "Berlin", "GMT+0800", "GMT+8", "GMT+8:00 (Standard)", "GMT+08:00", "GMT+99:00 (Standard)",
		"GMT+09:75 (Standard)", "GMT+01:00 (European DST)"} {
		if _, _, err := parseDVRZone(bad); err == nil {
			t.Errorf("%q: want error", bad)
		}
	}
}
