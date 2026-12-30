# DVR Setup + Recordings in nssdvr-web — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers-extended-cc:subagent-driven-development (recommended) or superpowers-extended-cc:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Extend nssdvr-web with DVR settings (a Basic page plus an auto-generated Advanced tab, with risky settings local-only) and DVR-recording browsing (calendar, timeline, playback, MP4 download), all built and tested offline against a fake DVR.

**Architecture:** `pkg/dvr` gets protocol code for settings, control, search and playback. A new `pkg/policy` decides which settings are remote-safe. `cmd/nssdvr-web` runs two listeners: local (full rights, localhost only) and remote (login, policy-filtered). The frontend stays vanilla JS with no build step, split into ES modules under `web/js/`. Tests run against an `httptest` fake DVR that serves **sanitized** copies of real DVR responses.

**Tech Stack:** Go 1.25+, the standard library (`net/http`, `httptest`), `gopkg.in/yaml.v3` (already present), `golang.org/x/crypto/bcrypt` (new; remote password hashing), vanilla JS + WebCodecs. No cgo. It must cross-compile with `GOOS=linux GOARCH=arm64`.

**Spec:** `docs/design/2026-12-25-web-setup-and-recordings-design.md` (read it first). Protocol facts: `docs/protocol.md`, the "Verified on the device" section.

## Global Constraints

- **The DVR is offline until ~2026-12-30.** Nothing in this plan may contact the real DVR's address. All tests use the fake DVR (Task 1). Real-DVR checks are listed in Task 13 and run only after the owner reconnects.
- **Open source:** no site data in code, tests, fixtures or public docs. That means no camera names, serial, DVR address, MAC or real footage. Fixtures use `CAM 1/CAM 2/CAM 3`, `TESTDVR1`, `192.0.2.10` (TEST-NET), and MAC `02:00:00:00:00:01`.
- DVR settings wire format: read `GET /info.cgi?mode=menu_<section>_t`; write `POST /info.cgi?mode=store.menu_<section>_t` with a form body `a.b.c=value&…` (dotted path, URL-encoded). Send **only changed keys**.
- Sections: `record, network, display, device, camera, system, disk, backup`.
- Time format to the DVR: `YYYYMMDDhhmmss`, DVR local time. Frame timestamps are local time stored as if they were UTC: always format them with `.UTC()`.
- Live/playback query parameters must include `StreamType=MAIN|SUB` explicitly.
- Browser frame wire format (existing, unchanged): `u32 BE len | u8 ch | u8 flags(1=key) | u16 0 | u64 BE ts µs | payload`.
- Local listener: `127.0.0.1:8090` (`listen`). Remote listener: `127.0.0.1:8091` (`remote_listen`). A request with a `Cf-Connecting-IP` or `X-Forwarded-For` header is treated as remote, even on the local listener.
- Remote-safe rule: **allow-list.** Anything not explicitly safe is local-only.
- Every settings save: backup `pdr_config.dat` → POST → re-read → compare → audit log line.
- Git: local repo on branch `feature/web-setup-recordings` (no remote, never push). Commit at the end of each task, with `go vet ./... && go test ./...` green. Commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

**User decisions (already made):**
- "C + risky settings we do not touch remotely at all, only locally. (Like, no network or firmware update)"
- DVR records, Pi is a gateway — "A yes".
- Saves refused while recording → "b": offer stop → save → restart, which the user confirms. If the restart fails, show a loud warning.
- Remote access: "start with cloudflare but before implementing update me how it works". **Cloudflare/Pi deployment is NOT in this plan.**
- The owner's camera names live only in `~/.nssdvr.yaml` (`cameras:`), already done.
- Firmware upgrade and disk format: not built. Config restore: built, local-only, labelled "untested on device".

## Review Focus

1. **DVR unreachable or slow while the Settings/Recordings pages are open**: the API answers within ~10 s with a clear `{"error": "DVR unreachable"}` (HTTP 502). The page shows it and nothing hangs. → Task 6 test `TestSettingsDVRDown`.
2. **A remote client bypasses the UI** and POSTs a local-only key (e.g. `network`, `general.access_port`) or calls `/api/config/restore` → 403, and the fake DVR received no store request. → Task 5 test `TestRemoteCannotWriteLocalOnly`, Task 6 test `TestRemoteRestoreNotRegistered`.
3. **Stale page**: the value on the DVR changed after the page loaded (another tab, or the DVR's own menu) → the save is rejected with 409 `conflict` and nothing is written. → Task 6 test `TestSaveConflict`.
4. **Camera title not accepted by the DVR**: non-ASCII, or over `max_camera_name_length` (20) → 400 with a message, and nothing is sent. → Task 6 test `TestValidateTitle`.
5. **No HDD or no recordings**: Recordings shows "No recordings — DVR reports no hard disk" or "No recordings on this day". Playback of an empty time gives a clean "no video at this time", not a spinner. → Task 9 test `TestPlaybackEmpty`, Task 3 test `TestSearchEmpty`.

---

## File Structure

| File | Responsibility |
|---|---|
| `pkg/dvr/testdata/menus/*.txt` | sanitized `menu_*_t` responses (fixtures) |
| `pkg/dvr/testdata/synthetic_live_0007.bin` | synthetic PDVR stream: 3 channels, test pattern, names CAM 1..3 |
| `tools/mkfixture/main.go` | generates the synthetic PDVR fixture (dev-time ffmpeg; not used by tests) |
| `pkg/dvr/fakedvr/fakedvr.go` | `httptest` fake DVR: digest auth, menus, store, control, search, monitor, playback |
| `pkg/dvr/menu.go` | parse a `menu_*_t` response into options, ranges and values; diff; encode a store body |
| `pkg/dvr/settings.go` | `Client.Menu`, `Client.Store`, `Client.ConfigBackup`, `Client.ConfigRestore` |
| `pkg/dvr/control.go` | record state, start/stop, DVR clock read/set |
| `pkg/dvr/search.go` | `search.cgi` calendar queries (provisional parser) |
| `pkg/dvr/playback.go` | `OpenPlayback` (replaces the old stub) |
| `pkg/mp4/mp4.go` | minimal MP4 writer for H.264 Annex-B frames (pure Go) |
| `pkg/policy/policy.go` | remote-safe allow-list |
| `pkg/config/config.go` | + `RemoteListen`, `RemotePasswordHash`, `DataDir`, `BackupsKeep` |
| `cmd/nssdvr-web/main.go` | wiring: config, two listeners |
| `cmd/nssdvr-web/live.go` | the existing hub code, moved out of main.go unchanged |
| `cmd/nssdvr-web/auth.go` | roles, remote login and sessions |
| `cmd/nssdvr-web/settings_api.go` | settings/control/backup/audit endpoints |
| `cmd/nssdvr-web/recordings_api.go` | search, playback stream, download MP4 endpoints |
| `cmd/nssdvr-web/web/index.html` | shell with tabs Live / Recordings / Settings / Log |
| `cmd/nssdvr-web/web/js/{player,live,recordings,settings,advanced,api}.js` | frontend modules |

The old guessed-protocol files (`imf.go`, `mock.go`, old `download.go`/`ptz.go`, `cmd/nssdvr-gui`) are left untouched unless they block compilation. `playback.go` is rewritten in Task 3. Its old `Search`/`Playback` signatures are used by `cmd/nssdvr`, `cmd/nssdvr-gui` and `mock.go`; update those callers minimally so `go build ./...` passes.

---

### Task 1: Sanitized fixtures + fake DVR

**Goal:** An `httptest` fake DVR, fed by sanitized real responses and a synthetic video fixture, so every later task can be tested offline.

**Files:**
- Create: `pkg/dvr/testdata/menus/{record,network,display,device,camera,system,disk,backup}.txt`
- Create: `tools/mkfixture/main.go`, `pkg/dvr/testdata/synthetic_live_0007.bin`
- Create: `pkg/dvr/fakedvr/fakedvr.go`, `pkg/dvr/fakedvr/fakedvr_test.go`
- Modify: `pkg/dvr/pdvr_test.go` (switch to the synthetic fixture). Delete `pkg/dvr/testdata/live_0007_6frames.bin` (real footage) only after the new test passes, by moving it to `backups/` rather than deleting it.

**Preflight rulings (binding):**
- The fake also records `Controls []string` (Cmd values of control.cgi POSTs, in order) and `Calls []string` (`"store:<section>"`, `"control:<Cmd>"`, in order).
- Expose `func Start(dataDir string) (*DVR, error)` (no testing.TB; `dataDir` = the `pkg/dvr/testdata` directory) and `func New(t testing.TB) *DVR` wrapping it. Add `cmd/fakedvr/main.go` (`-listen 127.0.0.1:7070 -data pkg/dvr/testdata`) to run it standalone for browser checks.
- `monitor.cgi` loops `Live` forever, one channel-group (3 frames) per 200 ms, until the client disconnects. It honours `StreamType` (both MAIN and SUB serve the same fixture). `playback.cgi` serves its mapped stream once.
- `search.cgi` returns `Search[rawQuery]` if set, otherwise the empty-response body from Task 3.

**Acceptance Criteria:**
- [ ] The fixtures contain none of the site's values (camera names, serial, LAN addresses, MAC, DNS servers).
- [ ] `TestPDVRReaderRealCapture` is renamed `TestPDVRReaderSynthetic` and passes on the synthetic file: names `CAM 1..3`, mask 0007, 6 frames (3 key, 3 delta), Annex-B payloads.
- [ ] The fake DVR passes digest auth with realm `Control` (admin/000000) and serves `menu_*_t`. Store applies dotted keys to its in-memory menus and records every store request.

**Verify:** `go test ./pkg/dvr/... -run 'Synthetic|Fake' -v` → PASS; `grep -rlE '<site camera names|serial|LAN|MAC>' pkg/ cmd/ tools/` → no output

**Steps:**

- [ ] **Step 1: Create the sanitized menus.** Copy `backups/menus_2026-12-25_original/*.txt` → `pkg/dvr/testdata/menus/` with these replacements: each site camera name → `CAM 1..3`, the serial → `TESTDVR1`, the DVR's address → `192.0.2.10`, the gateway → `192.0.2.1`, DNS servers → `0.0.0.0`, the MAC → `02:00:00:00:00:01`. Then run the grep from Verify.
- [ ] **Step 2: Write `tools/mkfixture`.** It runs `ffmpeg -f lavfi -i testsrc2=size=320x240:rate=5 -t 2 -c:v libx264 -profile:v baseline -g 5 -bf 0 -f h264 -` once per channel and wraps 2 frames per channel (key + delta), interleaved ch0,1,2,0,1,2, into PDVR: a header of length 0x478 with names at 0x78+i·0x20, then 56-byte H26P frame headers with the layout in `pkg/dvr/pdvr.go` (type 0/2, ch at 0x10, mask at 0x12, unix time `1798182639`, payload length at 0x34). Write the output to `pkg/dvr/testdata/synthetic_live_0007.bin`. The generated `.bin` is committed; tests never run ffmpeg.
- [ ] **Step 3: Write the fake DVR API**

```go
package fakedvr
type DVR struct {
    Server   *httptest.Server
    Menus    map[string]string          // section -> raw menu text (mutated by store)
    Stores   []Store                    // every store request, in order
    Recording bool                       // control.cgi state
    RefuseWhileRecording bool            // store returns the DVR's refusal when Recording
    Live     []byte                     // PDVR stream served by monitor.cgi (looped once)
    Playback map[string][]byte          // Time param (YYYYMMDDhhmmss) -> PDVR stream; missing => 200 + 0 bytes
    Search   map[string]string          // raw query string -> response body
    Down     bool                       // when true, close connections immediately
}
type Store struct{ Section string; Values url.Values }
func New(t testing.TB) *DVR            // loads ../testdata/menus/*.txt and synthetic_live_0007.bin
func (d *DVR) Host() (string, int)
```

The refusal body is the DVR text `The DVR's setup is currently being accessed, or is recording at this time.` with HTTP 200. **Assumption:** the real refusal format is unknown, so keep it in one constant `RecordingRefusal`; Task 13 replaces it with the real one.

- [ ] **Step 4: Tests.** `TestFakeDigestRequired` (no auth → 401 with realm "Control"). `TestFakeStoreApplies` (POST `general.border_color=blue` to display → `Menus["display"]` contains `border_color: blue`, `len(Stores)==1`).
- [ ] **Step 5: Run Verify.**

```json:metadata
{"files": ["pkg/dvr/testdata/menus/", "tools/mkfixture/main.go", "pkg/dvr/testdata/synthetic_live_0007.bin", "pkg/dvr/fakedvr/fakedvr.go", "pkg/dvr/fakedvr/fakedvr_test.go", "pkg/dvr/pdvr_test.go"], "verifyCommand": "go test ./pkg/dvr/... -run 'Synthetic|Fake' -v", "acceptanceCriteria": ["fixtures contain no site data (grep clean)", "TestPDVRReaderSynthetic passes", "fake DVR digest auth + store apply tested"], "modelTier": "standard"}
```

---

### Task 2: Menu parser + settings client

**Goal:** Parse any `menu_*_t` response into option lists, ranges and flattened dotted values; compute changed keys; read and store via the client.

**Files:**
- Create: `pkg/dvr/menu.go`, `pkg/dvr/menu_test.go`, `pkg/dvr/settings.go`, `pkg/dvr/settings_test.go`

**Interfaces:**
```go
type Menu struct {
    Section string
    Options map[string][]string   // leaf name -> allowed values, from [key]…[/key]
    Ranges  map[string]Range      // leaf name -> from min_X/max_X/step_X in <system>
    Values  map[string]string     // dotted path -> value, e.g. "mode_00.channel_00.normal_use"
    Order   []string              // dotted paths in document order (for rendering)
}
type Range struct{ Min, Max, Step int }
func ParseMenu(section, text string) (*Menu, error)
func (m *Menu) Leaf(path string) string                 // "a.b.c" -> "c"
func EncodeStore(changes map[string]string) string      // sorted, url-encoded "a.b=v&…"
func (c *Client) Menu(ctx context.Context, section string) (*Menu, error)
func (c *Client) Store(ctx context.Context, section string, changes map[string]string) error // returns ErrRecording if the DVR refuses
func (c *Client) ConfigBackup(ctx context.Context, w io.Writer) error   // GET /pdr_config.dat
func (c *Client) ConfigRestore(ctx context.Context, r io.Reader) error  // multipart POST /config.cgi field "configfile", Mode=Write
var ErrRecording = errors.New("dvr: refused, setup busy or recording")
```

**Preflight ruling:** also add `func (m *Menu) RangeFor(path string) (Range, bool)`, which returns the range whose name is the longest prefix of the path's leaf (e.g. `post_record` for `general.post_record_time`). Test: `RangeFor("general.post_record_time")=={5,300,5}`.

**Acceptance Criteria:**
- [ ] Parsing `testdata/menus/record.txt` gives `Values["general.pre_record_time"]=="5"`, `Values["mode_00.channel_00.normal_use"]=="false"`, `Values["mode_00.channel_00.event_source.motion_flag"]==""`, and `Ranges["post_record"]=={5,300,5}` (from `min_post_record/max_post_record/step_post_record`).
- [ ] Parsing `camera.txt` gives `Values["channel_00.title"]=="CAM 1"` and `Ranges["motion_level"]=={1,20,1}`. Parsing `network.txt` gives `Options["stream_mode"]==["dual","optimized"]`.
- [ ] Keys like `ch_vfmt[00]` are preserved verbatim in paths.
- [ ] `EncodeStore(map{"general.overwrite":"true","general.pre_record_time":"5"})=="general.overwrite=true&general.pre_record_time=5"`.
- [ ] `Store` against the fake DVR sends exactly the given keys. When `Recording && RefuseWhileRecording`, it returns `ErrRecording`.

**Verify:** `go test ./pkg/dvr/ -run 'Menu|Store|Config' -v` → PASS

**Steps:**
- [ ] **Step 1: Write the tests** with the assertions above (`TestParseRecordMenu`, `TestParseCameraMenu`, `TestParseNetworkOptions`, `TestEncodeStore`, `TestStoreSendsOnlyGiven`, `TestStoreRecordingRefused`, `TestConfigBackup`) → run, FAIL.
- [ ] **Step 2: Implement.** Parser: a line-based state machine. `[key]` opens an option list until `[/key]`; `<name>` pushes a path segment and `</name>` pops it; `key: value` is a leaf (split on the first `": "`, value may be empty). Ranges come from `<system>` leaves with `min_`/`max_`/`step_` prefixes; the range name is the suffix. Note `post_record` vs the leaf `post_record_time`: map a range to a leaf when the leaf starts with the range name.
- [ ] **Step 3: Run Verify.**

```json:metadata
{"files": ["pkg/dvr/menu.go", "pkg/dvr/menu_test.go", "pkg/dvr/settings.go", "pkg/dvr/settings_test.go"], "verifyCommand": "go test ./pkg/dvr/ -run 'Menu|Store|Config' -v", "acceptanceCriteria": ["record/camera/network menus parse to the asserted values", "EncodeStore exact output", "Store sends only given keys; ErrRecording on refusal"], "modelTier": "standard"}
```

---

### Task 3: Control, clock, search, playback client

**Goal:** Client calls for record state/start/stop, the DVR clock, calendar search and the playback stream.

**Files:**
- Create: `pkg/dvr/control.go`, `pkg/dvr/search.go`, `pkg/dvr/control_test.go`, `pkg/dvr/search_test.go`
- Rewrite: `pkg/dvr/playback.go` (+ `playback_test.go`); update its callers in `cmd/nssdvr`, `cmd/nssdvr-gui/app.go`, `pkg/dvr/mock.go` so `go build ./...` passes.

**Interfaces:**
```go
type RecordState struct{ NormalRecord, AutoBackup bool }
func (c *Client) RecordState(ctx context.Context) (RecordState, error)   // GET /control.cgi?Cmd=State
func (c *Client) RecordStart(ctx context.Context) error                  // POST /control.cgi body "Cmd=RecordStart"
func (c *Client) RecordStop(ctx context.Context) error                   // POST /control.cgi body "Cmd=RecordStop"
func (c *Client) SetClock(ctx context.Context, t time.Time) error        // Store("system", {"time.date": "2006/01/02", "time.time": "15:04:05"}) using t's wall clock

type SearchResult struct {
    Storage []string            // e.g. ["MAIN"]
    Days    []int               // days with data (month query)
    Hours   []int               // hours with data (day query)
    Spans   []Span              // recorded spans if the response provides them
    Raw     string              // full body, kept until the real format is known
}
type Span struct{ Channel int; Start, End time.Time; Event bool }
func (c *Client) Search(ctx context.Context, year, month, day, hour int) (*SearchResult, error) // 0 = omit that and later params
func (c *Client) OpenPlayback(ctx context.Context, mask uint16, at time.Time, speed int, st StreamType) (*PDVRReader, io.Closer, error)
var ErrNoVideo = errors.New("dvr: no recorded video at this time")
```

`OpenPlayback` URL: `/playback.cgi?Channel=%04X&Audio=0000&Time=YYYYMMDDhhmmss&Position=0&ImageQuality=HHHHHHHHHHHHHHHH&Speed=%d&StreamType=MAIN|SUB`. A 200 response with an empty body returns `ErrNoVideo`.

**Preflight ruling (provisional search format):** parse the lines inside a `[Data]` … `[/Data]` block, where present.
- month query (`year&month`) → each line is a day number → `Days`
- day query → each line is an hour number → `Hours`
- hour query → each line is `ch,HHMMSS,HHMMSS[,E]` → `Spans` (`E` = event)

Mark it `// FORMAT UNKNOWN until HDD: provisional (Task 13)`. Test `TestSearchProvisionalDays`: body `[Storage]\n  MAIN\n[/Storage]\n[Data]\n  25\n[/Data]\n` for a month query → `Days==[25]`.

**Acceptance Criteria:**
- [ ] `TestSearchEmpty`: the body `[Storage]\n  MAIN\n[/Storage]\n<Day>\n  Year: 2026\n  Month: 12\n  Day: 25\n  Dst: +255\n</Day>\n` parses to `Storage==["MAIN"]`, with no days, hours or spans, and `Raw` set.
- [ ] `TestSearchQueryString`: `Search(ctx,2026,12,25,0)` requests exactly `/search.cgi?year=2026&month=12&day=25`.
- [ ] `TestPlaybackEmpty`: the fake serves 0 bytes → `errors.Is(err, ErrNoVideo)`. `TestPlaybackStream`: with the synthetic fixture mapped to the time → 6 frames are read.
- [ ] `TestRecordState` parses `<Status>\n  NormalRecord: OFF\n  AutoBackup: OFF\n</Status>`. `TestRecordStartBody` checks that the fake received a POST with body `Cmd=RecordStart`.

**Verify:** `go test ./pkg/dvr/ -run 'Search|Playback|Record|Clock' -v && go build ./...` → PASS, build OK

**Steps:**
- [ ] **Step 1: Write the tests** → FAIL. **Step 2: Implement.** The search parser keeps unknown blocks in `Raw`, and parses `Days`/`Hours`/`Spans` only from blocks it recognizes. Leave a `// FORMAT UNKNOWN until HDD: see Task 13` comment at the single spot to extend. **Step 3: Run Verify.**

```json:metadata
{"files": ["pkg/dvr/control.go", "pkg/dvr/search.go", "pkg/dvr/playback.go", "pkg/dvr/control_test.go", "pkg/dvr/search_test.go", "pkg/dvr/playback_test.go"], "verifyCommand": "go test ./pkg/dvr/ -run 'Search|Playback|Record|Clock' -v && go build ./...", "acceptanceCriteria": ["empty search parsed", "exact search query string", "ErrNoVideo on empty playback; 6 frames on fixture", "record state parsed; RecordStart POST body"], "modelTier": "standard"}
```

---

### Task 4: Remote-safe policy

**Goal:** One function decides whether a settings key or an action may be used remotely.

**Files:** Create: `pkg/policy/policy.go`, `pkg/policy/policy_test.go`

**Interfaces:**
```go
func RemoteWritable(section, path string) bool
func RemoteAction(action string) bool   // actions: "record_start","record_stop","clock_sync","config_backup" → true; "config_restore" → false; unknown → false
```

**Allow-list (exact):**
- `record`: every path except those starting with `system.`.
- `camera`: every path except `system.*`, `*.ptz_*`, and `*.baud*`.
- `display`: every path except `system.*`.
- `device`: every path except `system.*`, `general.keypad_*`, and `general.extend_device`.
- `system`: only `time.date`, `time.time`, `time.ntp_sync`, `time.ntp_server`, `time.date_order`, and `general.time_zone` (if present).
- `network`, `disk`, `backup`, and any unknown section: none.

**Acceptance Criteria:**
- [ ] `RemoteWritable("record","mode_00.channel_00.normal_use")==true`; `("record","system.on_record")==false`.
- [ ] `("network","general.stream_mode")==false`; `("system","general.hostname")==false`; `("system","time.time")==true`; `("camera","channel_00.title")==true`; `("backup","ftp.password")==false`; `("newsection","x")==false`.

**Verify:** `go test ./pkg/policy/ -v` → PASS

**Steps:** - [ ] Write `TestRemoteWritable` (table with the cases above) and `TestRemoteAction` → FAIL → implement → PASS.

```json:metadata
{"files": ["pkg/policy/policy.go", "pkg/policy/policy_test.go"], "verifyCommand": "go test ./pkg/policy/ -v", "acceptanceCriteria": ["allow-list table cases pass", "unknown sections/actions are local-only"], "modelTier": "mechanical"}
```

---

### Task 5: Two listeners, roles, remote login

**Goal:** nssdvr-web serves a local listener (full rights) and a remote listener (login required, policy applied), with the role fixed per listener.

**Files:**
- Modify: `pkg/config/config.go` (+ test): add `RemoteListen string` (yaml `remote_listen`, default `127.0.0.1:8091`), `RemotePasswordHash string` (`remote_password_hash`, bcrypt; the remote listener refuses to start if it's empty and logs why), `DataDir string` (`data_dir`, default `~/.local/share/nssdvr`), `BackupsKeep int` (`backups_keep`, default 50).
- Create: `cmd/nssdvr-web/auth.go`, `cmd/nssdvr-web/auth_test.go`, `cmd/nssdvr-web/live.go` (move the hub/server code from main.go unchanged)
- Modify: `cmd/nssdvr-web/main.go`

**Interfaces:**
```go
type Role int; const (RoleLocal Role = iota; RoleRemote)
func RoleFrom(r *http.Request) Role                          // from context; Cf-Connecting-IP / X-Forwarded-For ⇒ RoleRemote
func withRole(role Role, h http.Handler) http.Handler
func (a *auth) requireLogin(h http.Handler) http.Handler     // remote only: session cookie "nssdvr_s" (random 32 bytes, 30-day expiry, in memory) or redirect to /login.html
// POST /api/login {password} → bcrypt compare, sets cookie; POST /api/logout
// CLI: nssdvr-web -hash-password  (reads a password from stdin, prints the bcrypt hash, exits)
func newMux(s *server, role Role) *http.ServeMux             // registers routes; local-only routes only when role==RoleLocal
```

**Acceptance Criteria:**
- [ ] `TestRemoteNeedsLogin`: an unauthenticated GET `/api/info` on the remote mux → 401 JSON. After `/api/login` with the right password → 200.
- [ ] `TestForwardedHeaderIsRemote`: on the local mux, a request with `Cf-Connecting-IP` → treated as remote (401 without a session).
- [ ] `TestRemoteCannotWriteLocalOnly` (written here; it passes after Task 6 adds the endpoint): logged-in remote POST `/api/settings/network {"changes":{"general.stream_mode":"optimized"}}` → 403, and the fake DVR has `len(Stores)==0`.
- [ ] Wrong password → 401 with a delay of ≥500 ms.

**Verify:** `go test ./cmd/nssdvr-web/ ./pkg/config/ -v` → PASS (except `TestRemoteCannotWriteLocalOnly`, which is marked `t.Skip("until Task 6")` and has the skip removed in Task 6)

**Steps:** - [ ] Tests → FAIL → implement (`bcrypt` via `go get golang.org/x/crypto/bcrypt`) → PASS. Run `GOOS=linux GOARCH=arm64 go build ./cmd/nssdvr-web` to confirm it cross-compiles.

```json:metadata
{"files": ["pkg/config/config.go", "cmd/nssdvr-web/auth.go", "cmd/nssdvr-web/auth_test.go", "cmd/nssdvr-web/live.go", "cmd/nssdvr-web/main.go"], "verifyCommand": "go test ./cmd/nssdvr-web/ ./pkg/config/ -v && GOOS=linux GOARCH=arm64 go build ./cmd/nssdvr-web", "acceptanceCriteria": ["remote needs login", "forwarded header => remote", "wrong password 401 with delay", "arm64 build ok"], "modelTier": "standard"}
```

---

### Task 6: Settings, control, backup and audit API

**Goal:** JSON endpoints behind which the Basic and Advanced pages work, implementing the save pipeline from the spec.

**Files:** Create: `cmd/nssdvr-web/settings_api.go`, `cmd/nssdvr-web/settings_api_test.go`

**Endpoints:**
| Method + path | Role | Behaviour |
|---|---|---|
| `GET /api/settings/{section}` | both | `{"section","options","ranges","values","order","writable":{path:bool}}`. `writable` = local ? true : `policy.RemoteWritable`; `system.*` capability paths are always false |
| `POST /api/settings/{section}` body `{"base":{path:value}, "changes":{path:value}, "restartRecording":bool}` | both | pipeline below |
| `GET /api/control` | both | `{"recording":bool, "hdd_ok":bool, "dvr_time":"…", "box_time":"…"}` |
| `POST /api/control` body `{"action":"record_start"\|"record_stop"\|"clock_sync"}` | both (`policy.RemoteAction`) | runs the action, then audits it |
| `GET /api/config/backups` | both | list of backups (name, time, size) |
| `GET /api/config/backup/{name}` | local | download a backup file |
| `POST /api/config/restore/{name}` | **local only (not registered on remote)** | backup the current config first, then `ConfigRestore`; response includes `"warning":"untested on device"` |
| `GET /api/audit?limit=200` | both | last audit entries |

**Save pipeline (in order):**
1. Policy: remote and any key not `RemoteWritable` → 403 `{"error":"local-only setting","key":…}`.
2. Validate each change against `Options` (must be a member) and the leaf's `Range` (an integer in range on step). Camera `title`: printable ASCII and ≤ `max_camera_name_length` (default 20). On failure → 400 `{"error":…,"key":…}`.
3. Re-read the menu. If any `base[path]` ≠ the current DVR value → 409 `{"error":"conflict","key":…,"dvr":…}`.
4. Backup: `ConfigBackup` → `DataDir/backups/pdr_config_<YYYYMMDD-hhmmss>.dat`; prune to `BackupsKeep`.
5. `Store`. If it returns `ErrRecording`: when `restartRecording` is false → 409 `{"error":"recording","canRestart":true}`. When it's true → `RecordStop` → `Store` → `RecordStart`. If `RecordStart` fails → 200 `{"saved":true,"warning":"SITE NOT RECORDING — restart failed: …"}`, and the server keeps a sticky `alert` that `/api/info` returns until recording is seen ON again.
6. Re-read and compare every changed path. Any mismatch → 502 `{"error":"DVR did not apply","key":…}`.
7. Append a JSONL line to `DataDir/audit.log`: `{"time","role","user","section","key","old","new","result"}`.

DVR errors: a connection failure or timeout → 502 `{"error":"DVR unreachable"}` within 10 s.

**Preflight ruling:** the GET response's `ranges` is keyed by **dotted path**, resolved with `Menu.RangeFor`. The fake DVR's `Calls` gives the stop/store/start order assert.

**Acceptance Criteria:** the tests `TestSaveHappyPath` (1 store with only changed keys, a backup file created, an audit line), `TestSaveConflict`, `TestValidateTitle` (`"玄関"` → 400; a 21-char string → 400; no store), `TestValidateOptionAndRange` (`post_record_time=7` → 400, because the step is 5), `TestSaveRecordingRefusedThenRestart` (first 409 `recording`, then with `restartRecording` → the fake's call order is stop, store, start), `TestRestartFailureAlert`, `TestSettingsDVRDown` (fake `Down` → 502 within 10 s), `TestRemoteRestoreNotRegistered` (remote → 404), and the un-skipped `TestRemoteCannotWriteLocalOnly`.

**Verify:** `go test ./cmd/nssdvr-web/ -v` → PASS

**Steps:** - [ ] Tests → FAIL → implement → PASS.

```json:metadata
{"files": ["cmd/nssdvr-web/settings_api.go", "cmd/nssdvr-web/settings_api_test.go"], "verifyCommand": "go test ./cmd/nssdvr-web/ -v", "acceptanceCriteria": ["save pipeline order: policy, validate, conflict, backup, store, verify, audit", "recording refusal -> 409 then stop/store/start", "restart failure sticky alert", "DVR down -> 502 within 10s", "restore not registered on remote"], "modelTier": "frontier"}
```

---

### Task 7: Frontend shell + shared player module

**Goal:** Split the single page into a tabbed shell (Live / Recordings / Settings / Log) with ES modules, keeping Live behaviour identical (including the Low/High switch).

**Files:**
- Modify: `cmd/nssdvr-web/web/index.html` (shell, header, tabs; the header shows the sticky alert in red if `/api/info.alert` is set)
- Create: `web/js/api.js` (fetch helpers; a 401 redirects to `/login.html`), `web/js/player.js` (exports `createTile(container, {label}) → {feed(key,ts,data), reset(), destroy()}` and `readFrames(response, onFrame)`, moved from the current inline code), `web/js/live.js`, `web/login.html`

**Preflight ruling:** create `tools/headless/check.mjs`. It's a reusable Node 22 script that drives `google-chrome --headless=new` over CDP (remote debugging port, the global `WebSocket`). Usage: `node tools/headless/check.mjs <url> <expressions.json>`, where `expressions.json` is a list of `{wait_ms, eval}` steps. It prints each eval result as JSON and writes `shot.png`. Browser checks run against `go run ./cmd/fakedvr` plus `nssdvr-web -host 127.0.0.1 -port 7070`.

**Acceptance Criteria:**
- [ ] Live works as before. Headless check with the CDP script pattern from this session (`node cdp.mjs`, adapted): 3 tiles draw frames; Low gives 352×240 and High gives 1920×1080. Use the fake DVR's synthetic stream for this check: its fixture is 320×240, so assert on `drawn>0` instead of the resolution.
- [ ] Switching tabs stops live streams (no `/stream` connections while on Settings).
- [ ] The remote login page works: a wrong password shows an error, and the right one lands on Live.

**Verify:** `go test ./cmd/nssdvr-web/ && go build -o /tmp/nssdvr-web ./cmd/nssdvr-web` then the headless check script → `drawn>0` for all tiles

**Steps:** - [ ] Move the code into modules without behaviour changes → add tabs → run the headless check.

```json:metadata
{"files": ["cmd/nssdvr-web/web/index.html", "cmd/nssdvr-web/web/js/api.js", "cmd/nssdvr-web/web/js/player.js", "cmd/nssdvr-web/web/js/live.js", "cmd/nssdvr-web/web/login.html"], "verifyCommand": "go test ./cmd/nssdvr-web/ && go build ./cmd/nssdvr-web", "acceptanceCriteria": ["live unchanged incl. Low/High", "tab switch stops streams", "login page works"], "modelTier": "standard"}
```

---

### Task 8: Settings UI — Basic + Advanced

**Goal:** The Basic page (hand-made groups from the spec table) and the Advanced tab (generic renderer), both using Task 6's API.

**Files:** Create: `web/js/settings.js` (Basic), `web/js/advanced.js` (generic renderer). Modify: `index.html` (the Settings tab container).

**Basic groups and keys** (labels in English):
- **Recording status:** `GET /api/control` + `disk`: Start/Stop buttons and HDD status.
- **Per camera (record):** `mode_00.channel_NN.{normal_use,normal_fps,normal_quality,event_use,event_fps,event_quality,resolution,event_source.motion_flag}`.
- **General (record):** `general.{overwrite,preserve_limit,pre_record_time,post_record_time,bootup_record,schedule_use}`.
- **Cameras (camera):** `channel_NN.{title,brightness,contrast,color,saturation,motion_level}` + the motion grid (Task 10).
- **Clock (system):** DVR time vs box time, the drift in seconds, a "Sync now" button (`clock_sync`), and `time.ntp_sync` + `time.ntp_server`.

Only channels present in `/api/info.channels` are shown.

**Advanced:** one sub-tab per section. The control type comes from the data: an `options` list → `<select>`; `true/false` → checkbox; a `ranges` leaf → number input with min/max/step; otherwise text. When `writable[path]` is false → disabled, with the tooltip "change on site". Raw path shown in small grey text.

**Both:** the "Save" button sends `{base, changes}` with only the edited fields.
- `409 recording` → confirm dialog "The DVR is recording. Stop recording, save, then restart recording?" → re-POST with `restartRecording:true`.
- `409 conflict` → "Changed on the DVR meanwhile — reloaded", then reload.
- Errors are shown inline next to the field (by `key`).

**Acceptance Criteria:**
- [ ] Headless check against the fake DVR: change post-record to 30 → Save → the fake's `Stores` contains exactly `general.post_record_time=30`.
- [ ] On the remote role, the Network sub-tab renders, but every control is disabled.
- [ ] With the fake set to recording + refusing: the confirm dialog appears, accepting it gives the stop/store/start order, and the success message is shown.

**Verify:** `go test ./cmd/nssdvr-web/` plus a headless script asserting the three criteria

**Steps:** - [ ] Implement `advanced.js` first (generic), then `settings.js`, reusing its field widgets.

```json:metadata
{"files": ["cmd/nssdvr-web/web/js/settings.js", "cmd/nssdvr-web/web/js/advanced.js", "cmd/nssdvr-web/web/index.html"], "verifyCommand": "go test ./cmd/nssdvr-web/", "acceptanceCriteria": ["save sends exactly changed key", "remote network tab disabled", "recording refusal confirm flow"], "modelTier": "standard"}
```

---

### Task 9: Recordings API + MP4 muxer

**Goal:** Server endpoints for calendar search, a playback stream and an MP4 clip download.

**Files:** Create: `pkg/mp4/mp4.go`, `pkg/mp4/mp4_test.go`, `cmd/nssdvr-web/recordings_api.go`, `cmd/nssdvr-web/recordings_api_test.go`

**Interfaces / endpoints:**
```go
// pkg/mp4
type Writer struct{ /* … */ }
func NewWriter(w io.WriteSeeker) *Writer
func (m *Writer) WriteFrame(annexB []byte, key bool, pts time.Duration) error  // SPS/PPS taken from the first keyframe
func (m *Writer) Close() error                                                   // writes moov (mdat first, moov last)
```
- `GET /api/recordings/search?year=&month=&day=&hour=` → `SearchResult` JSON, plus `{"hdd_ok":bool}` from status.
- `GET /api/recordings/stream?ch=N&t=YYYYMMDDhhmmss&speed=1&q=main|sub` → the same frame wire format as `/stream`. One DVR playback connection per request, closed when the client disconnects. `ErrNoVideo` → 404 `{"error":"no video at this time"}`. Default `q`: remote=sub, local=main.
- `GET /api/recordings/download?ch=N&from=…&to=…` (max 3600 s; otherwise 400) → `video/mp4` attachment `ch<N+1>_<from>.mp4`. Built by reading `OpenPlayback` at speed 1 from `from` until a frame time ≥ `to`, passing the frames to `mp4.Writer` via a temp file, then streaming it. **Decision:** don't use `download.cgi` (its SAFE format is unknown). Revisit in Task 13.

**Preflight ruling:** the stream endpoint sets the response header `X-Start: <t>` (the requested `YYYYMMDDhhmmss`).

**Acceptance Criteria:**
- [ ] `TestMP4Playable`: write the synthetic channel-0 frames, then the output parses with `ffprobe` (skip if ffprobe is missing) as h264 320×240. Without ffprobe, assert the box order `ftyp, mdat, moov` and that `avcC` contains the SPS bytes.
- [ ] `TestPlaybackEmpty` (API): the fake has no mapping → 404 JSON.
- [ ] `TestDownloadTooLong` → 400. `TestDownloadClip`: the fixture mapped → 200, `Content-Type: video/mp4`, body starts with an `ftyp` box.
- [ ] `TestSearchProxy`: returns `hdd_ok:false` with the fixture status.

**Verify:** `go test ./pkg/mp4/ ./cmd/nssdvr-web/ -run 'MP4|Playback|Download|Search' -v` → PASS

**Steps:** - [ ] Tests → FAIL → implement → PASS. The MP4 writer: `ftyp` (isom/avc1), `mdat` (frames converted from Annex-B to 4-byte length prefixes, SPS/PPS NALs stripped from samples), and `moov` with one `trak` (`avc1`+`avcC`, `stts` from pts deltas with timescale 90000, `stss` for keyframes, `stsz`, `stco` with 32-bit offsets; clips are ≤1 h, so <4 GB).

```json:metadata
{"files": ["pkg/mp4/mp4.go", "pkg/mp4/mp4_test.go", "cmd/nssdvr-web/recordings_api.go", "cmd/nssdvr-web/recordings_api_test.go"], "verifyCommand": "go test ./pkg/mp4/ ./cmd/nssdvr-web/ -run 'MP4|Playback|Download|Search' -v", "acceptanceCriteria": ["MP4 playable/box order", "empty playback 404", "download limits and ftyp", "search proxy hdd_ok"], "modelTier": "frontier"}
```

---

### Task 10: Recordings UI + motion grid editor

**Goal:** The Recordings tab (calendar, day timeline, player with speed, download) and the motion-area grid in Basic settings.

**Files:** Create: `web/js/recordings.js`, `web/js/motiongrid.js`. Modify: `index.html`, `web/js/settings.js`.

**Recordings behaviour:**
- **Calendar:** month grid. Days in `Days` are highlighted. If `hdd_ok` is false, a banner reads "No recordings — DVR reports no hard disk".
- **Day:** for each channel, a 24 h bar from `Spans` (if empty but `Hours` exist, fill whole hours). Clicking a bar sets the time and starts playback.
- **Player:** `createTile` from player.js per channel (one channel or all). Controls: ▶/❚❚ (pause = abort the fetch), speed 1/2/4/8/16, jump −5m/−30s/+30s/+5m (re-request at the new time). Low/High applies (default Low when remote).
- **Current time display** = the last frame's DVR time (taken from `ts`; the server adds a header `X-Start` with the DVR start time so the page can compute it).
- **Download:** "from/to" inputs (prefilled current time ±5 min) → link to `/api/recordings/download`.

**Motion grid:** an 8×8 overlay on the camera's live snapshot (the last decoded frame of a Low live tile). The `motion_areaN` rows are hex; bit order and the meaning of the 8 hex digits are **unknown**. Implement a decode/encode pair in one function `rowToCells(hex)` / `cellsToRow(cells)`, assuming 8 cells = the lowest 8 bits with the MSB on the left, and mark it `// VERIFY ON DEVICE (Task 13)`. Save goes through the normal save pipeline.

**Acceptance Criteria:**
- [ ] With no HDD (fixture), the headless check shows the banner text.
- [ ] With the fake search returning `Days:[25]` (a raw response the test injects in the provisional format the parser accepts), day 25 is highlighted, and clicking it then the timeline starts a playback stream request with `t=20261225…`.
- [ ] The motion grid round-trips: `cellsToRow(rowToCells("000000ff"))=="000000ff"`, as a JS unit test run with `node --test web/js/motiongrid.test.js`.

**Verify:** `node --test cmd/nssdvr-web/web/js/` and the headless script → criteria pass

```json:metadata
{"files": ["cmd/nssdvr-web/web/js/recordings.js", "cmd/nssdvr-web/web/js/motiongrid.js", "cmd/nssdvr-web/web/js/motiongrid.test.js", "cmd/nssdvr-web/web/index.html", "cmd/nssdvr-web/web/js/settings.js"], "verifyCommand": "node --test cmd/nssdvr-web/web/js/", "acceptanceCriteria": ["no-HDD banner", "calendar->timeline->playback request", "motion grid round-trip"], "modelTier": "standard"}
```

---

### Task 11: Log tab

**Goal:** The Log tab shows the audit log and backups. Locally, each backup has a "Restore" button behind a typed confirmation ("type RESTORE").

**Files:** Create: `web/js/log.js`. Modify: `index.html`.

**Acceptance Criteria:**
- [ ] Remote: there's no Restore button in the DOM, and the backups list shows names only.
- [ ] Local: Restore requires typing `RESTORE`, then calls `/api/config/restore/{name}` and shows the "untested on device" warning.

**Verify:** a headless script on both listeners → criteria pass

```json:metadata
{"files": ["cmd/nssdvr-web/web/js/log.js", "cmd/nssdvr-web/web/index.html"], "verifyCommand": "go test ./cmd/nssdvr-web/", "acceptanceCriteria": ["remote has no restore button", "local restore needs typed confirmation"], "modelTier": "mechanical"}
```

---

### Task 12: Docs + README

**Goal:** Public-facing docs describe setup, both listeners, the config keys and the safety model, with no site data.

**Files:** Also scrub pre-existing site strings (`the real DVR's address`, the serial, the camera names) from `pkg/dvr/types.go`, `pkg/dvr/mock.go`, `pkg/dvr/client.go`, `cmd/nssdvr/main.go`, and `cmd/nssdvr-gui/**` sources (replace them with generic examples like `192.168.1.100`). Modify: `README.md` (add an English section "nssdvr-web": install, `~/.nssdvr.yaml` keys, `-hash-password`, local vs remote, what is local-only), `nssdvr.example.yaml` (add `remote_listen`, `remote_password_hash`, `data_dir`, `backups_keep`).

**Acceptance Criteria:**
- [ ] `grep -rnE '<site camera names|serial|DVR IP>' README.md nssdvr.example.yaml pkg cmd tools --exclude-dir=node_modules --exclude-dir=dist --exclude-dir=build` → no output.
- [ ] Every config key in `pkg/config` is documented in `nssdvr.example.yaml`.

**Verify:** the grep above, plus `go test ./...`

```json:metadata
{"files": ["README.md", "nssdvr.example.yaml"], "verifyCommand": "go test ./...", "acceptanceCriteria": ["no site data in public docs", "all config keys documented"], "modelTier": "mechanical"}
```

---

### Task 13: On-device verification (after the owner reconnects, ~2026-12-30)

**Goal:** Run the owner-approved real-DVR tests, and fix every provisional assumption found in Tasks 1–10.

> **USER-ORDERED GATE — NON-SKIPPABLE.** This task was requested by the user in the current conversation. It MUST NOT be closed by walking around it, by declaring it "verified inline", or by substituting a cheaper check. Close only after every item in `acceptanceCriteria` has been re-validated independently, with output captured.

**Files:** Modify as findings require: `pkg/dvr/fakedvr/fakedvr.go` (`RecordingRefusal`), `pkg/dvr/search.go`, `web/js/motiongrid.js`, `docs/protocol.md`

**Approved by the owner ("run all tests"):** the four tests listed below. Before each one: `ConfigBackup` to `backups/`. After each one: re-read and diff.
1. No-op writes: `record general.pre_record_time=5`, `camera channel_00.brightness=50`, `system time.ntp_sync=false`, `record mode_00.channel_00.normal_use=false` → the diff is empty (this proves nested dotted paths work).
2. Change and revert on channel 3 (no camera): `camera channel_03.title` `CAM 4→TEST→CAM 4`; `record mode_00.channel_03.normal_fps` changed and then restored → the diff is empty at the end.
3. `RecordStart` without an HDD → capture the response text and status, then `RecordStop`. Put the real refusal text into `RecordingRefusal` and `ErrRecording` detection.
4. Clock sync → DVR time within 2 s of the box (JST).

**NOT approved remotely** (only with the owner on site, after the HDD is in): config restore, saves while recording, stop-save-restart, search/playback/download with real data, motion grid bit order.

**Acceptance Criteria:**
- [ ] Tests 1–4 run, with the diff outputs captured in `docs/protocol.md` (a new "verified" subsection).
- [ ] `go test ./...` is still green after the fixes.

**Verify:** `go test ./...`; protocol.md contains a dated "Verified writes" subsection

```json:metadata
{"files": ["pkg/dvr/fakedvr/fakedvr.go", "pkg/dvr/search.go", "cmd/nssdvr-web/web/js/motiongrid.js", "docs/protocol.md"], "verifyCommand": "go test ./...", "acceptanceCriteria": ["tests 1-4 executed with captured diffs in protocol.md", "go test ./... green"], "userGate": true, "tags": ["user-gate"], "gateScope": "real DVR writes approved by owner", "modelTier": "frontier"}
```
