# Execution summary — web setup & recordings (2026-12-25)

Branch feature/web-setup-recordings (local). Published scrubbed copy: github.com/Shuttle25/nss-dvr main 84845dc.
Tasks 1–12 done and reviewed; final whole-branch review: ready to merge. Task 13 (on-device tests) pending until the DVR is reconnected.

## Rulings made during execution
- Ruling R1: fakedvr records control POSTs in `Controls []string` (Cmd values, in order) and a combined `Calls []string` ("store:<section>","control:<Cmd>") — needed for order asserts — cost: trivial.
- Ruling R2: fakedvr exposes `Start(dataDir string) (*DVR, error)` (no testing.TB) and `New(t)` wraps it; T1 adds `cmd/fakedvr/main.go` (-listen addr) for headless checks — cost: one small dev binary.
- Ruling R3: fake monitor.cgi loops `Live` forever, pacing one channel-group per 200 ms until client disconnect; playback serves its stream once — cost: none.
- Ruling R4: T2 adds `func (m *Menu) RangeFor(path string) (Range, bool)` (longest range name that prefixes the leaf); T6 GET returns `ranges` keyed by dotted path — cost: none.
- Ruling R5: provisional search format = lines inside the observed `[Data]…[/Data]` block: month query → day numbers; day query → hour numbers; hour query → `ch,HHMMSS,HHMMSS[,E]` spans. Marked FORMAT UNKNOWN, fixed in T13 — cost: rework once real data seen.
- Ruling R6: T9 stream endpoint sets header `X-Start: <t>` (requested YYYYMMDDhhmmss) — cost: none.
- Ruling R7: T7 adds `tools/headless/check.mjs` (Chrome via CDP, node 22) reused by T8/T10/T11 — cost: small.
- Ruling R8: execute T1–T12 now; T13 stays pending (user gate, needs DVR) — cost: none.
- Ruling R9: commit per task on feature/web-setup-recordings (local only, no push) — cost: none.
- Ruling R10: pre-existing site strings (types.go, mock.go, client.go, cmd/nssdvr, cmd/nssdvr-gui) → added to Task 12 scope; T1 grep judged on new files — cost: none.
- Ruling R11: legacy GUI/CLI search semantics changed (day of start; old Download stub kept) — design non-goal keeps legacy GUI unmaintained — cost: legacy GUI search view may break.
- Ruling R12: fold cheap security minors (Secure cookie on remote, empty -hash-password rejected, remote server timeouts) into fix round 1 — low cost, closes real exposure before tunnel — cost: slightly larger fix diff.
- Ruling R13: T6 POSTs require Content-Type application/json (CSRF, from T5 minor); backup names regex-validated; audit user local/remote — cost: clients must send JSON CT.
- Ruling R14: fold Minor 1 (verify-mismatch test via fake knob) and Minor 3 (confirm RecordState after RecordStart) into fix round 1 — same code path as the Critical — cost: slightly larger diff.
- Ruling R15: fold minor "alert header must wrap, not clip" into fix round 1 — owner safety rule — cost: trivial CSS.
- Ruling R16: 1-hour clip download captured at speed 1 (slow, may hit tunnel timeouts) accepted for now — revisit in Task 13 with real device (download.cgi / speed) — cost: long downloads may fail remotely.
- Ruling R17: fold Minor 4 (short open timeout) and Minor 5 (X-Truncated header) into fix round — same handler — cost: small diff.
- Ruling R18: per owner publish rule, T12 writes README.en.md (published as README.md) and leaves local Russian README.md untouched; translates RU strings in code files; protocol.md/claude.md/skills translated by controller into the publish export only — cost: two READMEs locally.
- Ruling R19: fold minors (disable control buttons in flight; per-Section save lock; refresh control + prominent banner after a warning) — owner never-silently-not-recording rule — cost: small diff.
- Ruling R20: T11 must not modify index.html (styles via existing classes or a <style> injected by log.js) so T10 and T11 run in parallel — cost: log styles live in JS.
- Ruling R21: redact credential leaves (password|community|user_id|passwd) in remote GET settings + remote audit — spec gap, safer default — cost: remote user can't see those values (can't edit them anyway).
- Ruling R22: tunnel-proof async clip download deferred to Task 13/tunnel design; this wave only adds a fetch probe so errors show — cost: remote clip download not usable through Cloudflare until then (owner informed).
- Ruling R23: park residual minor — remote `base`/`changes` with secret keys could reveal value via 409 conflict `dvr` in remote-writable sections; not exploitable with current menus (all credentials in network/backup, remote-refused) — cost: leak if a firmware puts credentials in device/record/camera/display/system; fix later by excluding secretPath from remote base/changes.

## Deferred minors (from task reviews)
- Task 1: minor (deferred): stale CMSID+valid digest gets no fresh cookie
- Task 1: minor (deferred): digest uri not compared to RequestURI; nc/nonce expiry untracked
- Task 1: minor (deferred): no negative auth test; authed helper circular
- Task 1: minor (deferred): control records only RecordStart/Stop (others 400, unrecorded)
- Task 1: minor (deferred): monitor doesn't record requested StreamType/mask
- Task 1: minor (deferred): listener leak if net.Listen fails
- Task 1: minor (deferred): store ignores unknown keys silently
- Task 1: minor (deferred): mkfixture dead code `_ = k`
- Task 1: minor (deferred): no test for mode_NN.channel_NN nested store path
- Task 1: minor (deferred): TestFakeCloseWithLiveStream lacks t.Cleanup; 2s bound may flake under load
- Task 2: minor (deferred): ":" fallback mis-splits "ip:1.2.3.4"; colon-less lines dropped silently
- Task 2: minor (deferred): Atoi errors in ranges ignored
- Task 2: minor (deferred): RangeFor prefix may over-match (color_mode vs color)
- Task 2: minor (deferred): ErrRecording only checked on HTTP 200
- Task 2: minor (deferred): tests: ch_vfmt conditional assert; TestStoreSendsOnlyGiven unused want; no negative parser tests; no restore-through-digest test
- Task 2: minor (deferred): Values now include system.min_/max_/step_ — UI/diff must treat system.* read-only (T4/T6 cover)
- Task 4: minor (deferred): extend_device exact match; ptz_ only checked on leaf
- Task 3: minor (deferred): parseSearch branches on raw args not effective query (year,0,25,7)
- Task 3: minor (deferred): no tests for param omission / non-200 search / playback close+cancel
- Task 3: minor (deferred): TestSearchNormalizesArgs not discriminating (should assert no Spans with a comma Data line); year==0 not normalized
- Task 5: minor (deferred): logout cookie attrs; CSRF Origin/Content-Type check (→ T6 POSTs); tests for cookie attrs/expiry; DataDir relative if no HOME
- Task 5: minor (deferred): successful logins queue behind failing attempts (accepted single-user); no test for -hash-password / logout cookie
- Task 6: minor (deferred): restart path >10s (comment); per-key verify audit; audit-failed flag; base optional; frontend must send string values (→ T7/T8)
- Task 6: minor (deferred): storeWhileStopped confirmed-ON doesn't clear older alert; manual record_start OFF read doesn't alert; restore safety-backup prune untested
- Task 7: minor (deferred): 401 shows "not reachable" before redirect; api() string body no CT; getJSON drops error body; mount throw leaves current; window.__nss test hook (→ T12 scrub note); check.mjs port collision/shot.png cwd
- Task 7: minor (deferred): check.mjs second cleanup caller doesn't await in-flight cleanup; ENOENT waits 4s; ws open has no timeout
- Task 9: minor (deferred): mid-stream SPS change; avcC High-profile ext; search JSON field naming + Raw leak; ch vs real channel count
- Task 9: minor (deferred → final wave): Statfs breaks Windows build of nssdvr-web — add build-tagged freeSpace (windows: GetDiskFreeSpaceEx or skip)
- Task 9: minor (deferred → final wave): sweep stale nssdvr-clip-* in DataDir/tmp at startup; 507 message leaks absolute path
- Task 8: minor (deferred): conflict doesn't mark field; setErr clears other groups; fakedvr handler swap race
- Task 12: minor (deferred → final wave): README: one-download + free-space note; explicit warning never bind/forward local listener; disk local-only vs format/reset not implemented wording; protocol.md link (translate in export); --pass <password>
- Task 8: minor (deferred): warning+reload-fail shows only warning; conflict path swallows reload error
- Task 11: minor (deferred → final wave): remote backups list should show names only (spec literal); no proxied-header test for role; mount re-entry token; dialog Esc
- Task 10: minor (deferred → final wave): download via plain link can't show 503/507/X-Truncated (use fetch probe); initial month uses local getters; multi-channel playing state; touch drag-paint; requests[]/debugState test hooks
