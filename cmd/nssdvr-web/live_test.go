package main

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"nssdvr/pkg/dvr"
)

// Per-camera quality: camera 1 on High and camera 2 on Low at the same time.
// Both hubs hold their own DVR connection and each tile gets frames of its
// own channel (device check 2026-12-30: the DVR serves MAIN and SUB together).
func TestMixedQualityStreams(t *testing.T) {
	s, f := testServer(t)
	s.hubs = map[string]*hub{"main": newHub("main", dvr.StreamMain), "sub": newHub("sub", dvr.StreamSub)}
	for _, h := range s.hubs {
		go h.run(s)
	}
	srv := httptest.NewServer(newMux(s, RoleLocal))
	defer srv.Close()

	got := make(chan int, 2)
	open := func(q string, ch int) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/stream?ch="+strconv.Itoa(ch)+"&q="+q, nil)
		req.Host = "127.0.0.1:8090"
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Error(err)
			got <- -1
			return
		}
		defer resp.Body.Close()
		hdr := make([]byte, 16) // u32 len | u8 ch | u8 flags | u16 | u64 ts
		frames := 0
		for frames < 3 {
			if _, err := io.ReadFull(resp.Body, hdr); err != nil {
				t.Errorf("%s ch%d after %d frames: %v", q, ch, frames, err)
				got <- -1
				return
			}
			n := binary.BigEndian.Uint32(hdr[0:4])
			if int(hdr[4]) != ch {
				t.Errorf("%s: frame for ch%d on the ch%d stream", q, hdr[4], ch)
			}
			if _, err := io.CopyN(io.Discard, resp.Body, int64(n)); err != nil {
				t.Errorf("%s payload: %v", q, err)
				got <- -1
				return
			}
			frames++
		}
		got <- frames
	}
	go open("main", 0)
	go open("sub", 1)
	for range 2 {
		if n := <-got; n != 3 {
			t.Fatalf("a stream delivered %d frames", n)
		}
	}
	f.Lock()
	m := append([]string(nil), f.Monitors...)
	f.Unlock()
	sort.Strings(m)
	if len(m) < 2 || m[0] != "MAIN" || m[len(m)-1] != "SUB" {
		t.Errorf("DVR connections %v, want one MAIN and one SUB", m)
	}
}

// Device: the first status.cgi after a pause can take 5-10 s. A caller that
// gives up must not waste that answer: the next caller gets it at once,
// without a second DVR request.
func TestSlowStatusIsKeptForTheNextCaller(t *testing.T) {
	s, f := testServer(t)
	var mu sync.Mutex
	n, slow := 0, true
	f.OnRequest = func(r *http.Request) {
		if r.URL.Path != "/status.cgi" {
			return
		}
		mu.Lock()
		n++
		sleep := slow
		mu.Unlock()
		if sleep {
			time.Sleep(300 * time.Millisecond)
		}
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return n }
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := s.statusCtx(ctx); err == nil {
		t.Fatal("first call should time out")
	}
	time.Sleep(1200 * time.Millisecond) // the abandoned fetch (digest retry included) completes
	mu.Lock()
	slow = false
	mu.Unlock()
	before := count()
	t0 := time.Now()
	st, err := s.statusCtx(context.Background())
	if err != nil || st == nil || time.Since(t0) > 50*time.Millisecond {
		t.Fatalf("second call: %v %v after %v", st, err, time.Since(t0))
	}
	if count() != before {
		t.Errorf("second call went to the DVR (%d -> %d requests)", before, count())
	}
	// Start recording always asks the DVR afresh.
	if _, err := s.statusMaxAge(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	if count() == before {
		t.Error("a fresh read did not reach the DVR")
	}
}
