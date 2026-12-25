package dvr_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"nssdvr/pkg/dvr"
	"nssdvr/pkg/dvr/fakedvr"
)

func TestPlaybackEmpty(t *testing.T) {
	c, _ := settingsClient(t)
	_, _, err := c.OpenPlayback(context.Background(), 0x0007, time.Date(2026, 12, 25, 7, 0, 0, 0, time.UTC), 1, dvr.StreamMain)
	if !errors.Is(err, dvr.ErrNoVideo) {
		t.Fatalf("got %v", err)
	}
}

func TestPlaybackStream(t *testing.T) {
	c, d := settingsClient(t)
	b, err := os.ReadFile(filepath.Join(fakedvr.TestdataDir(), "synthetic_live_0007.bin"))
	if err != nil {
		t.Fatal(err)
	}
	d.Lock()
	d.Playback["20261225070000"] = b
	d.Unlock()
	pr, cl, err := c.OpenPlayback(context.Background(), 0x0007, time.Date(2026, 12, 25, 7, 0, 0, 0, time.UTC), 1, dvr.StreamMain)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	n := 0
	for {
		_, err := pr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 6 {
		t.Errorf("frames %d", n)
	}
}
