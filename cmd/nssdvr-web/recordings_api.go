package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"nssdvr/pkg/dvr"
	"nssdvr/pkg/mp4"
)

const (
	dvrTimeFormat = "20060102150405" // DVR wall clock, parsed as UTC (see plan conventions)
	maxClip       = time.Hour        // longest downloadable clip
	clipSlack     = 2 * time.Minute  // download deadline = clip length + this
	minClipFree   = 2 << 30          // bytes that must be free in DataDir/tmp before a download
	noVideoMsg    = "no video at this time"
)

var (
	// downloadSlot allows one download at a time: a 1 h main-stream clip is
	// 1-2 GB on disk and holds a DVR playback connection. Shared by both listeners.
	downloadSlot = make(chan struct{}, 1)
	// clipOpenTimeout bounds opening playback (up to its first byte), apart from the clip deadline.
	clipOpenTimeout = 15 * time.Second
	// clipStall: no frame for this long => the clip ends here (marked truncated).
	clipStall = stallTimeout
	// freeSpace reports the bytes available to us on the filesystem holding path.
	freeSpace = statfsFree
	// onClipTemp, when set, is told the temp file path (tests).
	onClipTemp func(path string)
)

// clipTempPattern names download temp files in DataDir/tmp.
const clipTempPattern = "nssdvr-clip-*.mp4"

// sweepClipTemps removes clip temp files left in dir by a crash or kill.
// Called once at startup, before any download can run.
func sweepClipTemps(dir string) {
	matches, _ := filepath.Glob(filepath.Join(dir, "nssdvr-clip-*"))
	for _, m := range matches {
		if err := os.Remove(m); err != nil {
			log.Printf("remove stale clip temp: %v", err)
		} else {
			log.Printf("removed stale clip temp %s", filepath.Base(m))
		}
	}
}

// registerRecordings adds the recordings API. Every route is read-only and
// available on both listeners (the remote one behind the login).
func registerRecordings(mux *http.ServeMux, s *server, _ Role) {
	mux.HandleFunc("GET /api/recordings/search", s.searchRecordings)
	mux.HandleFunc("GET /api/recordings/stream", s.streamRecording)
	mux.HandleFunc("GET /api/recordings/download", s.downloadRecording)
}

func badRequest(w http.ResponseWriter, msg string) {
	writeJSON(w, http.StatusBadRequest, map[string]any{"error": msg})
}

// searchResponse is the DVR SearchResult plus the disk state, so the page can
// tell "no recordings" from "no hard disk".
type searchResponse struct {
	*dvr.SearchResult
	HDDOK *bool `json:"hdd_ok"` // null when status could not be read
}

// GET /api/recordings/search?year=&month=&day=&hour=
func (s *server) searchRecordings(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	parts := []struct {
		name     string
		min, max int
		v        int
	}{{"year", 2000, 2099, 0}, {"month", 1, 12, 0}, {"day", 1, 31, 0}, {"hour", 0, 23, 0}}
	for i := range parts {
		p := &parts[i]
		raw := q.Get(p.name)
		if raw == "" {
			if i == 0 {
				badRequest(w, "year is required")
				return
			}
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < p.min || n > p.max {
			badRequest(w, fmt.Sprintf("%s must be %d..%d", p.name, p.min, p.max))
			return
		}
		p.v = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), dvrTimeout)
	defer cancel()
	res, err := s.client.Search(ctx, parts[0].v, parts[1].v, parts[2].v, parts[3].v)
	if err != nil {
		dvrFail(w, err, nil)
		return
	}
	out := searchResponse{SearchResult: res}
	if st, err := s.statusCtx(ctx); err == nil {
		out.HDDOK = &st.HardDiskOK
	} else {
		log.Printf("recordings search: status: %v", err)
	}
	writeJSON(w, http.StatusOK, out)
}

// parseChannel reads ch (0..15).
func parseChannel(r *http.Request) (int, bool) {
	ch, err := strconv.Atoi(r.URL.Query().Get("ch"))
	return ch, err == nil && ch >= 0 && ch <= 15
}

// parseDVRTime reads a YYYYMMDDhhmmss wall-clock parameter.
func parseDVRTime(r *http.Request, name string) (time.Time, bool) {
	v := r.URL.Query().Get(name)
	if len(v) != len(dvrTimeFormat) {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation(dvrTimeFormat, v, time.UTC)
	return t, err == nil
}

// playbackQuality reads q; the default is sub for remote viewers, main locally.
func playbackQuality(r *http.Request) (dvr.StreamType, bool) {
	switch r.URL.Query().Get("q") {
	case "main":
		return dvr.StreamMain, true
	case "sub":
		return dvr.StreamSub, true
	case "":
		if RoleFrom(r) == RoleRemote {
			return dvr.StreamSub, true
		}
		return dvr.StreamMain, true
	}
	return 0, false
}

// GET /api/recordings/stream?ch=N&t=YYYYMMDDhhmmss&speed=1&q=main|sub
// Frames go out in the /stream wire format; ts is the frame's DVR time minus t
// (clamped at 0), so the page shows X-Start + ts as the current time.
func (s *server) streamRecording(w http.ResponseWriter, r *http.Request) {
	ch, ok := parseChannel(r)
	if !ok {
		badRequest(w, "ch must be 0..15")
		return
	}
	start, ok := parseDVRTime(r, "t")
	if !ok {
		badRequest(w, "t must be YYYYMMDDhhmmss")
		return
	}
	speed := 1
	if v := r.URL.Query().Get("speed"); v != "" {
		speed, _ = strconv.Atoi(v)
		switch speed {
		case 1, 2, 4, 8, 16:
		default:
			badRequest(w, "speed must be 1, 2, 4, 8 or 16")
			return
		}
	}
	st, ok := playbackQuality(r)
	if !ok {
		badRequest(w, "q must be main or sub")
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "streaming unsupported"})
		return
	}

	// r.Context() ends when the browser disconnects, which tears down the DVR connection.
	pr, body, err := s.client.OpenPlayback(r.Context(), 1<<ch, start, speed, st)
	if errors.Is(err, dvr.ErrNoVideo) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": noVideoMsg})
		return
	}
	if err != nil {
		dvrFail(w, err, nil)
		return
	}
	defer body.Close()

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Start", start.Format(dvrTimeFormat))
	w.WriteHeader(http.StatusOK)
	fl.Flush()

	for {
		f, err := pr.Next()
		if err != nil {
			if err != io.EOF && r.Context().Err() == nil {
				log.Printf("recordings stream ch%d %s: %v", ch, start.Format(dvrTimeFormat), err)
			}
			return
		}
		if f.Magic != dvr.FrameMagicH264 || f.Channel != ch {
			continue
		}
		ts := max(f.Time.Sub(start), 0)
		if _, err := w.Write(encode(f, ts)); err != nil {
			return
		}
		fl.Flush()
	}
}

// GET /api/recordings/download?ch=N&from=YYYYMMDDhhmmss&to=YYYYMMDDhhmmss
// Reads playback at speed 1 from "from" until a frame at or after "to" (or the
// end of the stream), muxes the channel into an MP4 temp file, then sends it.
func (s *server) downloadRecording(w http.ResponseWriter, r *http.Request) {
	ch, ok := parseChannel(r)
	if !ok {
		badRequest(w, "ch must be 0..15")
		return
	}
	from, ok1 := parseDVRTime(r, "from")
	to, ok2 := parseDVRTime(r, "to")
	if !ok1 || !ok2 {
		badRequest(w, "from and to must be YYYYMMDDhhmmss")
		return
	}
	if !to.After(from) || to.Sub(from) > maxClip {
		badRequest(w, fmt.Sprintf("to must be after from, at most %d s later", int(maxClip/time.Second)))
		return
	}

	select {
	case downloadSlot <- struct{}{}:
		defer func() { <-downloadSlot }()
	default:
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "another download is in progress"})
		return
	}

	// Clips go to DataDir/tmp, not os.TempDir() (tmpfs, i.e. RAM, on Raspberry Pi OS).
	tmpDir := filepath.Join(s.dataDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "temp dir: " + err.Error()})
		return
	}
	if free, err := freeSpace(tmpDir); err != nil || free < minClipFree {
		// The path stays in the server log: it is not for the browser.
		msg := fmt.Sprintf("not enough disk space for a clip (%d MiB free in data_dir/tmp, need %d MiB)", free>>20, minClipFree>>20)
		if err != nil {
			log.Printf("recordings download: free space of %s: %v", tmpDir, err)
			msg = "cannot check disk space for a clip"
		} else {
			log.Printf("recordings download refused: %d MiB free in %s", free>>20, tmpDir)
		}
		writeJSON(w, http.StatusInsufficientStorage, map[string]any{"error": msg})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), to.Sub(from)+clipSlack)
	defer cancel()
	openTimer := time.AfterFunc(clipOpenTimeout, cancel)
	pr, body, err := s.client.OpenPlayback(ctx, 1<<ch, from, 1, dvr.StreamMain)
	if !openTimer.Stop() && r.Context().Err() == nil {
		if err == nil {
			body.Close()
		}
		log.Printf("recordings download ch%d %s: playback did not start within %s", ch, from.Format(dvrTimeFormat), clipOpenTimeout)
		writeJSON(w, http.StatusGatewayTimeout, map[string]any{"error": "DVR did not start playback"})
		return
	}
	if errors.Is(err, dvr.ErrNoVideo) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": noVideoMsg})
		return
	}
	if err != nil {
		dvrFail(w, err, nil)
		return
	}
	defer body.Close()

	tmp, err := os.CreateTemp(tmpDir, clipTempPattern)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "temp file: " + err.Error()})
		return
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if onClipTemp != nil {
		onClipTemp(tmp.Name())
	}

	frames, truncated, err := captureClip(ctx, cancel, pr, ch, to, mp4.NewWriter(tmp))
	body.Close()
	if r.Context().Err() != nil {
		return // browser gone
	}
	if errors.Is(err, mp4.ErrNoKeyframe) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": noVideoMsg})
		return
	}
	if err != nil {
		log.Printf("recordings download ch%d %s: %v", ch, from.Format(dvrTimeFormat), err)
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "clip failed: " + err.Error()})
		return
	}
	st, err := tmp.Stat()
	if err == nil {
		_, err = tmp.Seek(0, io.SeekStart)
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	log.Printf("recordings download ch%d %s..%s: %d frames, %d bytes", ch,
		from.Format(dvrTimeFormat), to.Format(dvrTimeFormat), frames, st.Size())
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="ch%d_%s.mp4"`, ch+1, from.Format(dvrTimeFormat)))
	w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	w.Header().Set("Cache-Control", "no-store")
	if truncated {
		log.Printf("WARNING: recordings download ch%d %s..%s cut short (deadline, stall or read error) after %d frames",
			ch, from.Format(dvrTimeFormat), to.Format(dvrTimeFormat), frames)
		w.Header().Set("X-Truncated", "1")
	}
	w.WriteHeader(http.StatusOK)
	io.Copy(w, tmp)
}

// captureClip feeds channel ch's frames to m until a frame time >= to or the
// end of the stream. A stall (no frame for clipStall, then cancel is called), the
// deadline or a read error also ends the clip, with the frames so far, and sets
// truncated. It returns the number of frames read and m.Close's error.
func captureClip(ctx context.Context, cancel context.CancelFunc, pr *dvr.PDVRReader, ch int, to time.Time, m *mp4.Writer) (n int, truncated bool, err error) {
	stall := time.AfterFunc(clipStall, cancel)
	defer stall.Stop()
	var t0 time.Time
	for {
		f, err := pr.Next()
		if err != nil {
			if err != io.EOF {
				truncated = true
				if ctx.Err() == nil {
					log.Printf("recordings download: stream: %v (keeping %d frames)", err, n)
				}
			}
			break
		}
		stall.Reset(clipStall)
		if f.Magic != dvr.FrameMagicH264 || f.Channel != ch {
			continue
		}
		if !f.Time.Before(to) {
			break
		}
		if n == 0 {
			t0 = f.Time
		}
		if err := m.WriteFrame(f.Data, f.Key, f.Time.Sub(t0)); err != nil {
			return n, truncated, err
		}
		n++
	}
	return n, truncated, m.Close()
}
