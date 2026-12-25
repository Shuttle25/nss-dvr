package main

// Settings, control, config backup/restore and audit JSON API.
//
// Every settings save runs the pipeline from the design, in order:
// policy -> validate -> conflict check -> config backup -> store -> verify -> audit.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"nssdvr/pkg/dvr"
	"nssdvr/pkg/policy"
)

const (
	dvrTimeout         = 8 * time.Second // whole DVR call chain of one request; < the 10 s promise
	restartTimeout     = 10 * time.Second
	defaultBackupsKeep = 50
	defaultTitleMax    = 20
	backupTimeLayout   = "20060102-150405"
)

var (
	menuSections = map[string]bool{"record": true, "network": true, "display": true, "device": true,
		"camera": true, "system": true, "disk": true, "backup": true}
	backupNameRe = regexp.MustCompile(`^pdr_config_\d{8}-\d{6}\.dat$`)
	// secretLeafRe matches setting names that hold credentials; remote viewers
	// never see their values.
	secretLeafRe = regexp.MustCompile(`(?i)password|passwd|community|user_id|secret|key$`)
)

// secretPath reports whether the leaf of a dotted settings path (index suffix
// ignored) names a credential.
func secretPath(path string) bool {
	leaf := path
	if i := strings.LastIndexByte(leaf, '.'); i >= 0 {
		leaf = leaf[i+1:]
	}
	if i := strings.IndexByte(leaf, '['); i >= 0 {
		leaf = leaf[:i]
	}
	return secretLeafRe.MatchString(leaf)
}

// registerSettingsAPI adds the API routes to a listener's mux. Local-only
// routes are registered only on the local listener and are wrapped in localOnly.
func (s *server) registerSettingsAPI(mux *http.ServeMux, role Role) {
	mux.HandleFunc("GET /api/settings/{section}", s.getSettings)
	mux.Handle("POST /api/settings/{section}", requireJSON(s.postSettings))
	mux.HandleFunc("GET /api/control", s.getControl)
	mux.Handle("POST /api/control", requireJSON(s.postControl))
	mux.HandleFunc("GET /api/config/backups", s.listBackups)
	mux.HandleFunc("GET /api/audit", s.getAudit)
	if role == RoleLocal {
		mux.Handle("GET /api/config/backup/{name}", localOnly(http.HandlerFunc(s.downloadBackup)))
		mux.Handle("POST /api/config/restore/{name}", localOnly(requireJSON(s.restoreBackup)))
	}
}

// ---- helpers -------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, code int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		code, b = http.StatusInternalServerError, []byte(`{"error":"encode"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	w.Write(b)
}

// requireJSON refuses state-changing requests that are not application/json.
// A cross-site form cannot send that type without a CORS preflight, which we never grant.
func requireJSON(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mt != "application/json" {
			writeJSON(w, http.StatusUnsupportedMediaType, map[string]any{"error": "Content-Type must be application/json"})
			return
		}
		h(w, r)
	})
}

func roleName(r Role) string {
	if r == RoleLocal {
		return "local"
	}
	return "remote"
}

// unreachable reports whether err is a transport failure (connection refused,
// reset, timeout) rather than an answer from the DVR.
func unreachable(err error) bool {
	var ue *url.Error
	var ne net.Error
	return errors.As(err, &ue) || errors.As(err, &ne) ||
		errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF)
}

// dvrFail answers 502 for a failed DVR call; extra fields are merged in.
func dvrFail(w http.ResponseWriter, err error, extra map[string]any) {
	body := map[string]any{"error": "DVR unreachable"}
	if !unreachable(err) {
		body["error"] = err.Error()
	}
	for k, v := range extra {
		body[k] = v
	}
	writeJSON(w, http.StatusBadGateway, body)
}

// isSystemPath: everything under <system> is capability data, never writable.
func isSystemPath(path string) bool {
	first := path
	if i := strings.IndexAny(path, ".["); i >= 0 {
		first = path[:i]
	}
	return first == "system"
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// setAlert raises the sticky alert and bumps its generation, so that a
// RecordState read which began earlier cannot clear it.
func (s *server) setAlert(msg string) {
	s.mu.Lock()
	s.alert = msg
	s.alertN++
	s.mu.Unlock()
}

// alertGen is taken just before a RecordState read starts.
func (s *server) alertGen() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.alertN
}

// sawRecording clears the sticky alert when recording was observed ON by a read
// that started (gen) after the alert was last set.
func (s *server) sawRecording(gen uint64, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if on && gen == s.alertN {
		s.alert = ""
	}
}

// ---- settings ------------------------------------------------------------------

type rangeJSON struct {
	Min  int `json:"min"`
	Max  int `json:"max"`
	Step int `json:"step"`
}

func (s *server) getSettings(w http.ResponseWriter, r *http.Request) {
	section := r.PathValue("section")
	if !menuSections[section] {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "unknown section"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dvrTimeout)
	defer cancel()
	m, err := s.client.Menu(ctx, section)
	if err != nil {
		dvrFail(w, err, nil)
		return
	}
	local := RoleFrom(r) == RoleLocal
	values := m.Values
	if !local {
		values = make(map[string]string, len(m.Values))
		for path, v := range m.Values {
			if secretPath(path) {
				v = ""
			}
			values[path] = v
		}
	}
	writable := make(map[string]bool, len(m.Values))
	ranges := map[string]rangeJSON{}
	for path := range m.Values {
		writable[path] = !isSystemPath(path) && (local || (policy.RemoteWritable(section, path) && !secretPath(path)))
		if isSystemPath(path) {
			continue
		}
		if rg, ok := m.RangeFor(path); ok {
			ranges[path] = rangeJSON{rg.Min, rg.Max, rg.Step}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"section": section, "options": m.Options, "ranges": ranges,
		"values": values, "order": m.Order, "writable": writable,
	})
}

// validate checks one change against the menu; it returns "" when the value is acceptable.
func validate(m *dvr.Menu, section, path, v string) string {
	if isSystemPath(path) {
		return "read-only setting"
	}
	cur, ok := m.Values[path]
	if !ok {
		return "unknown setting"
	}
	for _, c := range v {
		if c < 0x20 || c == 0x7f {
			return "invalid characters"
		}
	}
	leaf := m.Leaf(path)
	if opts := m.Options[leaf]; len(opts) > 0 {
		for _, o := range opts {
			if o == v {
				return ""
			}
		}
		return "not an allowed value"
	}
	if rg, ok := m.RangeFor(path); ok {
		n, err := strconv.Atoi(v)
		if err != nil {
			return "not a number"
		}
		if n < rg.Min || n > rg.Max {
			return fmt.Sprintf("must be between %d and %d", rg.Min, rg.Max)
		}
		if rg.Step > 0 && (n-rg.Min)%rg.Step != 0 {
			return fmt.Sprintf("must be a multiple of %d from %d", rg.Step, rg.Min)
		}
		return ""
	}
	if (cur == "true" || cur == "false") && v != "true" && v != "false" {
		return "must be true or false"
	}
	if section == "camera" && leaf == "title" {
		max := defaultTitleMax
		if n, err := strconv.Atoi(m.Values["system.max_camera_name_length"]); err == nil && n > 0 {
			max = n
		}
		for i := 0; i < len(v); i++ {
			if v[i] < 0x20 || v[i] > 0x7e {
				return "camera name must be plain ASCII"
			}
		}
		if len(v) > max {
			return fmt.Sprintf("camera name longer than %d characters", max)
		}
	}
	return ""
}

func (s *server) postSettings(w http.ResponseWriter, r *http.Request) {
	section := r.PathValue("section")
	if !menuSections[section] {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "unknown section"})
		return
	}
	var req struct {
		Base             map[string]string `json:"base"`
		Changes          map[string]string `json:"changes"`
		RestartRecording bool              `json:"restartRecording"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad request body"})
		return
	}
	if len(req.Changes) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "no changes"})
		return
	}
	role := RoleFrom(r)
	keys := sortedKeys(req.Changes)

	// 1. Policy.
	if role == RoleRemote {
		for _, k := range keys {
			if !policy.RemoteWritable(section, k) {
				writeJSON(w, http.StatusForbidden, map[string]any{"error": "local-only setting", "key": k})
				return
			}
		}
	}

	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), dvrTimeout)
	defer cancel()
	m, err := s.client.Menu(ctx, section)
	if err != nil {
		dvrFail(w, err, nil)
		return
	}

	// 2. Validate.
	for _, k := range keys {
		if msg := validate(m, section, k, req.Changes[k]); msg != "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": msg, "key": k})
			return
		}
	}

	// 3. Conflict: the page's starting values must still be what the DVR has.
	for _, k := range sortedKeys(req.Base) {
		if cur := m.Values[k]; cur != req.Base[k] {
			writeJSON(w, http.StatusConflict, map[string]any{"error": "conflict", "key": k, "dvr": cur})
			return
		}
	}
	changed := map[string]string{}
	for _, k := range keys {
		if m.Values[k] != req.Changes[k] {
			changed[k] = req.Changes[k]
		}
	}
	if len(changed) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"saved": true, "unchanged": true})
		return
	}
	auditAll := func(result string) {
		for _, k := range sortedKeys(changed) {
			s.audit(role, section, k, m.Values[k], changed[k], result)
		}
	}

	// 4. Backup.
	backup, err := s.backupConfig(ctx)
	if err != nil {
		s.backupFail(w, err)
		return
	}

	// 5. Store, with the optional stop -> store -> start dance.
	warning := ""
	restarted := false // stop -> store -> start was used
	err = s.client.Store(ctx, section, changed)
	if errors.Is(err, dvr.ErrRecording) {
		if !req.RestartRecording {
			auditAll("refused: DVR is recording")
			writeJSON(w, http.StatusConflict, map[string]any{"error": "recording", "canRestart": true})
			return
		}
		restarted = true
		warning, err = s.storeWhileStopped(section, changed)
	}
	// outcome carries the restart result into every response from here on.
	outcome := map[string]any{}
	if restarted {
		outcome["restarted"] = warning == ""
	}
	if warning != "" {
		outcome["warning"] = warning
	}
	if err != nil {
		result := err.Error()
		if warning != "" {
			result += "; " + warning
		}
		auditAll(result)
		dvrFail(w, err, outcome)
		return
	}

	// 6. Verify, on a fresh budget: the stop -> store -> start dance may have
	// used up the request's, and the store has happened either way.
	vctx, vcancel := context.WithTimeout(context.Background(), dvrTimeout)
	defer vcancel()
	m2, err := s.client.Menu(vctx, section)
	if err != nil {
		reason := "DVR unreachable"
		if !unreachable(err) {
			reason = err.Error()
		}
		result := "stored, verify failed: " + err.Error()
		if warning != "" {
			result += "; " + warning
		}
		auditAll(result)
		outcome["error"] = "stored, but re-reading the setting failed: " + reason
		outcome["stored"] = true
		writeJSON(w, http.StatusBadGateway, outcome)
		return
	}
	for _, k := range sortedKeys(changed) {
		if strings.TrimSpace(changed[k]) != m2.Values[k] {
			auditAll("DVR did not apply " + k)
			outcome["error"], outcome["key"] = "DVR did not apply", k
			writeJSON(w, http.StatusBadGateway, outcome)
			return
		}
	}

	// 7. Audit.
	outcome["saved"], outcome["backup"] = true, backup
	result := "ok"
	if warning != "" {
		result = "saved; " + warning
	}
	auditAll(result)
	writeJSON(w, http.StatusOK, outcome)
}

// storeWhileStopped runs stop -> store -> start on budgets independent of the
// request, so a cancelled or slow request can never leave the site unrecorded.
// Once RecordStop has been attempted, RecordStart is always attempted and the
// result confirmed with RecordState; if recording is not confirmed ON the
// sticky alert is raised and returned as the warning.
func (s *server) storeWhileStopped(section string, changed map[string]string) (warning string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), dvrTimeout)
	if err = s.client.RecordStop(ctx); err == nil {
		err = s.client.Store(ctx, section, changed)
	}
	cancel()

	sctx, scancel := context.WithTimeout(context.Background(), restartTimeout)
	defer scancel()
	if serr := s.client.RecordStart(sctx); serr != nil {
		warning = "SITE NOT RECORDING — restart failed: " + serr.Error()
	} else if st, serr := s.client.RecordState(sctx); serr != nil {
		warning = "SITE NOT RECORDING — restart not confirmed: " + serr.Error()
	} else if !st.NormalRecord {
		warning = "SITE NOT RECORDING — restart not confirmed: DVR reports recording OFF"
	}
	if warning != "" {
		s.setAlert(warning)
	}
	return warning, err
}

// ---- control -------------------------------------------------------------------

func (s *server) getControl(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dvrTimeout)
	defer cancel()
	gen := s.alertGen()
	st, err := s.client.RecordState(ctx)
	if err != nil {
		dvrFail(w, err, nil)
		return
	}
	s.sawRecording(gen, st.NormalRecord)
	status, err := s.statusCtx(ctx)
	if err != nil {
		dvrFail(w, err, nil)
		return
	}
	s.mu.Lock()
	alert := s.alert
	s.mu.Unlock()
	now := time.Now()
	writeJSON(w, http.StatusOK, map[string]any{
		"recording": st.NormalRecord,
		"hdd_ok":    status.HardDiskOK,
		"dvr_time":  status.Raw["CurrentTime"],
		"box_time":  now.Format("2006/01/02 15:04:05"),
		"box_tz":    boxTZ(now),
		"alert":     alert,
	})
}

// boxTZ names the box's time zone, e.g. "Europe/Berlin, CET (UTC+01:00)".
// Clock sync sets the DVR to this local time.
func boxTZ(t time.Time) string {
	abbr, _ := t.Zone()
	out := abbr + " (UTC" + t.Format("-07:00") + ")"
	if name := t.Location().String(); name != "" && name != "Local" && name != abbr {
		out = name + ", " + out
	}
	return out
}

// statusCtx bounds Client.Status (which takes no context) by ctx.
func (s *server) statusCtx(ctx context.Context) (*dvr.Status, error) {
	type res struct {
		st  *dvr.Status
		err error
	}
	ch := make(chan res, 1)
	go func() { st, err := s.client.Status(); ch <- res{st, err} }()
	select {
	case r := <-ch:
		return r.st, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *server) postControl(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad request body"})
		return
	}
	role := RoleFrom(r)
	switch req.Action {
	case "record_start", "record_stop", "clock_sync":
	default:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "unknown action"})
		return
	}
	if role == RoleRemote && !policy.RemoteAction(req.Action) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "not allowed remotely"})
		return
	}
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), dvrTimeout)
	defer cancel()
	var err error
	newVal := ""
	switch req.Action {
	case "record_start":
		err = s.client.RecordStart(ctx)
	case "record_stop":
		err = s.client.RecordStop(ctx)
	case "clock_sync":
		now := time.Now()
		newVal = now.Format("2006/01/02 15:04:05")
		err = s.client.SetClock(ctx, now)
	}
	if err != nil {
		s.audit(role, "control", req.Action, "", newVal, err.Error())
		dvrFail(w, err, nil)
		return
	}
	s.audit(role, "control", req.Action, "", newVal, "ok")
	if req.Action == "record_start" {
		gen := s.alertGen()
		if st, err := s.client.RecordState(ctx); err == nil {
			s.sawRecording(gen, st.NormalRecord)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- config backups ------------------------------------------------------------

func (s *server) backupDir() string { return filepath.Join(s.dataDir, "backups") }

type dvrErr struct{ error }

func (e dvrErr) Unwrap() error { return e.error }

// backupConfig downloads pdr_config.dat into backups/ and prunes old copies.
// DVR failures come back wrapped in dvrErr.
func (s *server) backupConfig(ctx context.Context) (string, error) {
	var buf bytes.Buffer
	if err := s.client.ConfigBackup(ctx, &buf); err != nil {
		return "", dvrErr{err}
	}
	if s.dataDir == "" {
		return "", errors.New("data_dir not set")
	}
	dir := s.backupDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	t := time.Now()
	for range 120 { // never overwrite: two saves in one second get consecutive names
		name := "pdr_config_" + t.Format(backupTimeLayout) + ".dat"
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			t = t.Add(time.Second)
			continue
		}
		if err != nil {
			return "", err
		}
		_, werr := f.Write(buf.Bytes())
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			os.Remove(f.Name())
			return "", werr
		}
		s.pruneBackups(name)
		return name, nil
	}
	return "", errors.New("no free backup name")
}

func (s *server) backupFail(w http.ResponseWriter, err error) {
	var de dvrErr
	if errors.As(err, &de) {
		dvrFail(w, de.error, nil)
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "backup failed: " + err.Error()})
}

// backupNames returns the backup file names, oldest first.
func (s *server) backupNames() []string {
	ents, _ := os.ReadDir(s.backupDir())
	var names []string
	for _, e := range ents {
		if e.Type().IsRegular() && backupNameRe.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

// pruneBackups deletes the oldest backups beyond backupsKeep, by name. The
// backup just written (keepName) is never deleted, even if the clock went
// backwards and its name sorts first.
func (s *server) pruneBackups(keepName string) {
	keep := s.backupsKeep
	if keep <= 0 {
		keep = defaultBackupsKeep
	}
	var names []string
	for _, n := range s.backupNames() {
		if n != keepName {
			names = append(names, n)
		}
	}
	for i := 0; i < len(names)-(keep-1); i++ {
		if err := os.Remove(filepath.Join(s.backupDir(), names[i])); err != nil {
			log.Printf("prune backup: %v", err)
		}
	}
}

func (s *server) listBackups(w http.ResponseWriter, _ *http.Request) {
	type entry struct {
		Name string `json:"name"`
		Time string `json:"time"`
		Size int64  `json:"size"`
	}
	names := s.backupNames()
	list := []entry{}
	for i := len(names) - 1; i >= 0; i-- {
		n := names[i]
		e := entry{Name: n}
		if t, err := time.ParseInLocation(backupTimeLayout, strings.TrimSuffix(strings.TrimPrefix(n, "pdr_config_"), ".dat"), time.Local); err == nil {
			e.Time = t.Format(time.RFC3339)
		}
		if st, err := os.Stat(filepath.Join(s.backupDir(), n)); err == nil {
			e.Size = st.Size()
		}
		list = append(list, e)
	}
	writeJSON(w, http.StatusOK, list)
}

// backupPath validates {name} and returns the file path, or answers the error itself.
func (s *server) backupPath(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	name := r.PathValue("name")
	if !backupNameRe.MatchString(name) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad backup name"})
		return "", "", false
	}
	p := filepath.Join(s.backupDir(), name)
	if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "no such backup"})
		return "", "", false
	}
	return name, p, true
}

func (s *server) downloadBackup(w http.ResponseWriter, r *http.Request) {
	name, p, ok := s.backupPath(w, r)
	if !ok {
		return
	}
	f, err := os.Open(p)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "no such backup"})
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	io.Copy(w, f)
}

// restoreBackup uploads a stored backup to the DVR, after backing up the
// current config. Local listener only.
func (s *server) restoreBackup(w http.ResponseWriter, r *http.Request) {
	name, p, ok := s.backupPath(w, r)
	if !ok {
		return
	}
	data, err := os.ReadFile(p)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	role := RoleFrom(r)
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), dvrTimeout)
	defer cancel()
	safety, err := s.backupConfig(ctx)
	if err != nil {
		s.backupFail(w, err)
		return
	}
	const warn = "untested on device"
	if err := s.client.ConfigRestore(ctx, bytes.NewReader(data)); err != nil {
		s.audit(role, "config", "restore", safety, name, err.Error())
		if errors.Is(err, dvr.ErrRecording) {
			writeJSON(w, http.StatusConflict, map[string]any{"error": "recording", "backup": safety, "warning": warn})
			return
		}
		dvrFail(w, err, map[string]any{"backup": safety, "warning": warn})
		return
	}
	s.audit(role, "config", "restore", safety, name, "ok")
	writeJSON(w, http.StatusOK, map[string]any{"restored": true, "backup": safety, "warning": warn})
}

// ---- audit ---------------------------------------------------------------------

type auditEntry struct {
	Time    string `json:"time"`
	Role    string `json:"role"`
	User    string `json:"user"`
	Section string `json:"section"`
	Key     string `json:"key"`
	Old     string `json:"old"`
	New     string `json:"new"`
	Result  string `json:"result"`
}

func (s *server) auditPath() string { return filepath.Join(s.dataDir, "audit.log") }

// audit appends one JSONL line to DataDir/audit.log. Failures are logged, not fatal.
func (s *server) audit(role Role, section, key, old, new, result string) {
	e := auditEntry{Time: time.Now().Format(time.RFC3339), Role: roleName(role), User: roleName(role),
		Section: section, Key: key, Old: old, New: new, Result: result}
	b, _ := json.Marshal(e)
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	if s.dataDir == "" {
		log.Printf("audit (no data_dir): %s", b)
		return
	}
	if err := os.MkdirAll(s.dataDir, 0o700); err != nil {
		log.Printf("audit: %v", err)
		return
	}
	f, err := os.OpenFile(s.auditPath(), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		log.Printf("audit: %v", err)
		return
	}
	defer f.Close()
	if _, err := f.Write(append(b, '\n')); err != nil {
		log.Printf("audit: %v", err)
	}
}

// getAudit returns the last ?limit= entries (default 200, max 1000), newest first.
func (s *server) getAudit(w http.ResponseWriter, r *http.Request) {
	remote := RoleFrom(r) == RoleRemote
	limit := 200
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 {
		limit = min(n, 1000)
	}
	s.auditMu.Lock()
	data, err := os.ReadFile(s.auditPath())
	s.auditMu.Unlock()
	out := []auditEntry{}
	if err != nil && !os.IsNotExist(err) {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	for i := len(lines) - 1; i >= 0 && len(out) < limit; i-- {
		var e auditEntry
		if json.Unmarshal([]byte(lines[i]), &e) == nil {
			if remote && secretPath(e.Key) {
				e.Old, e.New = "", ""
			}
			out = append(out, e)
		}
	}
	writeJSON(w, http.StatusOK, out)
}
