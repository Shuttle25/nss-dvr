package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"nssdvr/pkg/dvr"
)

const (
	subBuffer    = 90               // frames queued per browser stream before dropping
	stallTimeout = 10 * time.Second // no frame for this long => reconnect
	idleTimeout  = 15 * time.Second // no viewers for this long => close the DVR connection
	maxGOP       = 120              // cap on cached frames since the last keyframe
)

// ---- server: shared DVR facts --------------------------------------------------

type server struct {
	client  *dvr.Client
	chans   string
	cameras map[int]string // display-name overrides from the config file
	hubs    map[string]*hub
	auth    *auth  // remote-listener sessions and password hash
	listen  string // local listen address; its host is accepted in Host headers

	dataDir     string     // backups/ and audit.log live here
	backupsKeep int        // config backups kept after pruning
	saveMu      sync.Mutex // one settings save / restore / control action at a time
	auditMu     sync.Mutex // serializes audit.log appends

	mu          sync.Mutex
	mask        uint16
	names       []string
	status      *dvr.Status
	lastErr     string
	alert       string         // sticky "SITE NOT RECORDING" warning, cleared once recording is seen ON
	alertN      uint64         // bumped by every setAlert; see sawRecording
	dvrLoc      *time.Location // the DVR's configured time zone, cached; see dvrZoneCached
	dvrTZ       string         // its name as the DVR shows it, e.g. "GMT+01:00"
	zoneErr     error          // last failure to read/parse the zone, cached until zoneErrT+zoneRetry
	zoneErrT    time.Time
	zoneGen     uint64      // bumped by forgetZone; a read started before the bump is not cached
	statusFresh *dvr.Status // last good status and when; see statusCtx
	statusAt    time.Time
	statusFetch *statusFetch // the status.cgi request in flight, if any
}

// pickMask returns the channel mask to stream: -channels, or the DVR's connected cameras.
func (s *server) pickMask() uint16 {
	if s.chans != "auto" {
		if v, err := strconv.ParseUint(s.chans, 16, 16); err == nil && v != 0 {
			return uint16(v)
		}
		log.Printf("bad -channels %q, using auto", s.chans)
	}
	st, err := s.client.Status()
	if err != nil {
		log.Printf("status: %v (streaming all 4 channels)", err)
		return 0x000F
	}
	s.mu.Lock()
	s.status = st
	s.mu.Unlock()
	if st.VideoConnected == 0 {
		return 0x000F
	}
	return st.VideoConnected
}

func (s *server) setStream(mask uint16, names []string) {
	s.mu.Lock()
	s.mask, s.lastErr = mask, ""
	if len(names) > 0 {
		s.names = names
	}
	s.mu.Unlock()
}

// displayNames: titles from the DVR, overridden by the config file. Caller holds s.mu.
func (s *server) displayNames() []string {
	names := append([]string(nil), s.names...)
	for ch, n := range s.cameras {
		for len(names) <= ch {
			names = append(names, "")
		}
		names[ch] = n
	}
	return names
}

func (s *server) setErr(err error) {
	s.mu.Lock()
	s.lastErr = fmt.Sprint(err)
	s.mu.Unlock()
}

// ---- hub: one DVR stream (one quality) fanned out to browsers ------------------

type subscriber struct {
	ch      int
	out     chan []byte
	needKey bool // dropped a frame: skip deltas until the next keyframe
}

type chanStats struct {
	Frames int     `json:"frames"`
	FPS    float64 `json:"fps"`
	KBps   float64 `json:"kbps"`
	Last   string  `json:"last"` // DVR clock of the latest frame (DVR stores local time as UTC)
	bytes  int
}

type hub struct {
	name string
	st   dvr.StreamType
	wake chan struct{} // signalled when a viewer arrives

	mu        sync.Mutex
	subs      map[*subscriber]struct{}
	gop       map[int][][]byte // per channel: encoded messages since last keyframe
	connected bool
	lastSub   time.Time // last moment someone was watching
	stats     map[int]*chanStats
}

func newHub(name string, st dvr.StreamType) *hub {
	return &hub{name: name, st: st, wake: make(chan struct{}, 1),
		subs: map[*subscriber]struct{}{}, gop: map[int][][]byte{}, stats: map[int]*chanStats{}}
}

func (h *hub) viewers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// run connects to the DVR while anyone watches this quality, reconnecting with backoff.
func (h *hub) run(s *server) {
	go h.statsLoop()
	backoff := time.Second
	for {
		if h.viewers() == 0 {
			<-h.wake
			continue
		}
		mask := s.pickMask()
		err := h.streamOnce(s, mask)
		h.mu.Lock()
		h.connected = false
		h.gop = map[int][][]byte{}
		h.mu.Unlock()
		if err == errIdle {
			log.Printf("[%s] no viewers, DVR stream closed", h.name)
			backoff = time.Second
			continue
		}
		s.setErr(err)
		log.Printf("[%s] stream ended: %v — reconnecting in %s", h.name, err, backoff)
		time.Sleep(backoff)
		if backoff < 10*time.Second {
			backoff *= 2
		}
	}
}

var errIdle = fmt.Errorf("idle")

func (h *hub) streamOnce(s *server, mask uint16) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pr, body, err := s.client.OpenLive(ctx, mask, h.st)
	if err != nil {
		return err
	}
	defer body.Close()

	s.setStream(mask, pr.Header.Names)
	h.mu.Lock()
	h.connected, h.lastSub = true, time.Now()
	h.mu.Unlock()
	log.Printf("[%s] streaming mask %04X", h.name, mask)

	// Watchdogs: stalled DVR stream, and nobody watching any more.
	var stalled, idle bool
	var wmu sync.Mutex
	last := time.Now()
	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				h.mu.Lock()
				if len(h.subs) > 0 {
					h.lastSub = time.Now()
				}
				noViewers := time.Since(h.lastSub) > idleTimeout
				h.mu.Unlock()
				wmu.Lock()
				stall := time.Since(last) > stallTimeout
				stalled, idle = stall, noViewers
				wmu.Unlock()
				if stall || noViewers {
					cancel()
					return
				}
			}
		}
	}()

	start := time.Now()
	for {
		f, err := pr.Next()
		if err != nil {
			wmu.Lock()
			defer wmu.Unlock()
			switch {
			case idle:
				return errIdle
			case stalled:
				return fmt.Errorf("no video for %s", stallTimeout)
			}
			return err
		}
		wmu.Lock()
		last = time.Now()
		wmu.Unlock()
		if f.Magic != dvr.FrameMagicH264 {
			continue // audio/other frames: not handled yet
		}
		h.publish(f, time.Since(start))
	}
}

// Wire format to the browser, per frame:
// u32 BE payload length | u8 channel | u8 flags (1 = key) | u16 0 | u64 BE timestamp µs | payload
func encode(f *dvr.Frame, ts time.Duration) []byte {
	m := make([]byte, 16+len(f.Data))
	binary.BigEndian.PutUint32(m[0:], uint32(len(f.Data)))
	m[4] = byte(f.Channel)
	if f.Key {
		m[5] = 1
	}
	binary.BigEndian.PutUint64(m[8:], uint64(ts.Microseconds()))
	copy(m[16:], f.Data)
	return m
}

func (h *hub) publish(f *dvr.Frame, ts time.Duration) {
	msg := encode(f, ts)
	h.mu.Lock()
	defer h.mu.Unlock()

	st := h.stats[f.Channel]
	if st == nil {
		st = &chanStats{}
		h.stats[f.Channel] = st
	}
	st.Frames++
	st.bytes += len(f.Data)
	st.Last = f.Time.UTC().Format("2006-01-02 15:04:05")

	if f.Key {
		h.gop[f.Channel] = [][]byte{msg}
	} else if g := h.gop[f.Channel]; len(g) > 0 && len(g) < maxGOP {
		h.gop[f.Channel] = append(g, msg)
	}

	for s := range h.subs {
		if s.ch != f.Channel {
			continue
		}
		if s.needKey && !f.Key {
			continue
		}
		select {
		case s.out <- msg:
			s.needKey = false
		default:
			s.needKey = true // browser too slow: drop until next keyframe
		}
	}
}

func (h *hub) statsLoop() {
	prev := map[int][2]int{}
	for range time.Tick(2 * time.Second) {
		h.mu.Lock()
		for ch, st := range h.stats {
			p := prev[ch]
			st.FPS = float64(st.Frames-p[0]) / 2
			st.KBps = float64(st.bytes-p[1]) / 2 / 1024
			prev[ch] = [2]int{st.Frames, st.bytes}
		}
		h.mu.Unlock()
	}
}

// ---- HTTP ------------------------------------------------------------------

// GET /stream?ch=N&q=main|sub
func (s *server) serveStream(w http.ResponseWriter, r *http.Request) {
	ch, err := strconv.Atoi(r.URL.Query().Get("ch"))
	if err != nil || ch < 0 || ch > 15 {
		http.Error(w, "ch must be 0..15", http.StatusBadRequest)
		return
	}
	q := r.URL.Query().Get("q")
	if q == "" {
		q = "main"
	}
	h, ok := s.hubs[q]
	if !ok {
		http.Error(w, "q must be main or sub", http.StatusBadRequest)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	sub := &subscriber{ch: ch, out: make(chan []byte, subBuffer)}

	h.mu.Lock()
	for _, m := range h.gop[ch] { // start instantly from the last keyframe
		select {
		case sub.out <- m:
		default:
		}
	}
	h.subs[sub] = struct{}{}
	h.lastSub = time.Now()
	h.mu.Unlock()
	select {
	case h.wake <- struct{}{}:
	default:
	}
	defer func() {
		h.mu.Lock()
		delete(h.subs, sub)
		h.lastSub = time.Now()
		h.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	fl.Flush()

	for {
		select {
		case <-r.Context().Done():
			return
		case m := <-sub.out:
			if _, err := w.Write(m); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

func (s *server) serveInfo(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	var chans []int
	for i := 0; i < 16; i++ {
		if s.mask&(1<<i) != 0 {
			chans = append(chans, i)
		}
	}
	info := map[string]any{
		"error":    s.lastErr,
		"mask":     fmt.Sprintf("%04X", s.mask),
		"channels": chans,
		"names":    s.displayNames(),
		"alert":    s.alert,
		"role":     roleName(RoleFrom(r)),
	}
	if s.status != nil {
		info["status"] = s.status.Raw
	}
	s.mu.Unlock()

	connected, active := false, false
	streams := map[string]any{}
	for name, h := range s.hubs {
		h.mu.Lock()
		connected = connected || h.connected
		active = active || len(h.subs) > 0
		stats := map[int]chanStats{}
		for ch, st := range h.stats {
			stats[ch] = *st
		}
		streams[name] = map[string]any{"connected": h.connected, "viewers": len(h.subs), "stats": stats}
		h.mu.Unlock()
	}
	info["connected"] = connected
	info["streams"] = streams
	b, _ := json.Marshal(info) // marshal outside the hub locks
	w.Header().Set("Content-Type", "application/json")
	w.Write(b)
}
