// Command fakedvr runs the in-process fake DVR standalone, for browser checks
// of the web UI without a real device.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"time"

	"nssdvr/pkg/dvr/fakedvr"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:7070", "listen address")
	data := flag.String("data", "pkg/dvr/testdata", "testdata directory")
	recording := flag.Bool("recording", false, "start with recording on")
	refuse := flag.Bool("refuse", false, "refuse stores while recording")
	hdd := flag.Bool("hdd", false, "report a working hard disk")
	noDiskLocks := flag.Bool("no-disk-locks", true, "without -hdd, RecordStart does not record and locks the setup (like the device)")
	searchDay := flag.Int("search-day", 0, "answer the search for the current month with this day recorded (hour 10) for browser checks")
	playbackAt := flag.String("playback-at", "", "serve the synthetic fixture as playback for this YYYYMMDDhhmmss time (e.g. 20261225071039)")
	flag.Parse()
	d, err := fakedvr.StartOn(*data, *listen)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakedvr:", err)
		os.Exit(1)
	}
	d.Lock()
	d.Recording, d.RefuseWhileRecording = *recording, *refuse
	d.HDD, d.NoDiskStartLocks = *hdd, *noDiskLocks
	if *searchDay > 0 {
		now := time.Now()
		q := fmt.Sprintf("year=%d&month=%d", now.Year(), int(now.Month()))
		d.Search[q] = fmt.Sprintf("[Storage]\n  MAIN\n[/Storage]\n[Data]\n  %d\n[/Data]\n", *searchDay)
		d.Search[fmt.Sprintf("%s&day=%d", q, *searchDay)] = "[Storage]\n  MAIN\n[/Storage]\n[Data]\n  10\n[/Data]\n"
	}
	if *playbackAt != "" {
		d.Playback[*playbackAt] = d.Live
	}
	d.Unlock()
	// Read-only debug view for browser checks: what the fake received.
	inner := d.Server.Config.Handler
	d.Server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/_fake/state" {
			inner.ServeHTTP(w, r)
			return
		}
		d.Lock()
		defer d.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"stores": d.Stores, "calls": d.Calls, "recording": d.Recording})
	})
	fmt.Printf("fake DVR on http://%s (admin/000000)\n", d.Server.Listener.Addr())
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt)
	<-c
	d.Close()
}
