package fakedvr

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"nssdvr/pkg/dvr"
)

func TestFakeDigestRequired(t *testing.T) {
	d := New(t)
	resp, err := http.Get(d.Server.URL + "/info.cgi?mode=menu_display_t")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("status %d, want 401", resp.StatusCode)
	}
	realm, nonce, qop := dvr.ParseWWWAuthenticate(resp.Header.Get("WWW-Authenticate"))
	if realm != "Control" || nonce == "" || qop != "auth" {
		t.Fatalf("challenge realm=%q nonce=%q qop=%q", realm, nonce, qop)
	}
}

func authed(t *testing.T, d *DVR, method, path, body string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, d.Server.URL+path, strings.NewReader(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	realm, nonce, qop := dvr.ParseWWWAuthenticate(resp.Header.Get("WWW-Authenticate"))
	ha1 := md5hex("admin:" + realm + ":000000")
	ha2 := md5hex(method + ":" + path)
	r := md5hex(ha1 + ":" + nonce + ":00000001:abc:" + qop + ":" + ha2)
	req, _ = http.NewRequest(method, d.Server.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", fmt.Sprintf(`Digest username="admin", realm="%s", nonce="%s", uri="%s", qop=auth, nc=00000001, cnonce="abc", response="%s"`, realm, nonce, path, r))
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestFakeDigestAndMenu(t *testing.T) {
	d := New(t)
	resp, body := authed(t, d, "GET", "/info.cgi?mode=menu_display_t", "")
	if resp.StatusCode != 200 || !strings.Contains(body, "border_color: white") {
		t.Fatalf("status %d body %.80q", resp.StatusCode, body)
	}
	var cookie string
	for _, c := range resp.Cookies() {
		if c.Name == "CMSID" {
			cookie = c.Value
		}
	}
	if len(cookie) != 32 {
		t.Fatalf("CMSID %q", cookie)
	}
	req, _ := http.NewRequest("GET", d.Server.URL+"/pdr_config.dat", nil)
	req.AddCookie(&http.Cookie{Name: "CMSID", Value: cookie})
	r2, err := http.DefaultClient.Do(req)
	if err != nil || r2.StatusCode != 200 {
		t.Fatalf("cookie auth: %v %v", err, r2)
	}
	r2.Body.Close()
}

func TestFakeStoreApplies(t *testing.T) {
	d := New(t)
	path := "/info.cgi?mode=store.menu_display_t"
	resp, _ := authed(t, d, "POST", path, url.Values{"general.border_color": {"blue"}}.Encode())
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if !strings.Contains(d.Menus["display"], "border_color: blue") {
		t.Errorf("not applied")
	}
	if len(d.Stores) != 1 || d.Stores[0].Section != "display" || len(d.Calls) != 1 || d.Calls[0] != "store:display" {
		t.Errorf("stores=%v calls=%v", d.Stores, d.Calls)
	}
}

func TestFakeStoreNested(t *testing.T) {
	d := New(t)
	authed(t, d, "POST", "/info.cgi?mode=store.menu_display_t", url.Values{"sequence.device_00.dwell_time": {"9"}}.Encode())
	if !strings.Contains(d.Menus["display"], "dwell_time: 9") || strings.Contains(d.Menus["display"], "dwell_time: 5\n    seq_mode") {
		t.Errorf("nested not applied:\n%s", d.Menus["display"])
	}
}

func TestFakeRefuseWhileRecording(t *testing.T) {
	d := New(t)
	d.Recording, d.RefuseWhileRecording = true, true
	_, body := authed(t, d, "POST", "/info.cgi?mode=store.menu_display_t", "general.border_color=blue")
	if body != RecordingRefusal || strings.Contains(d.Menus["display"], "border_color: blue") {
		t.Errorf("body %q", body)
	}
}

func TestFakeControl(t *testing.T) {
	d := New(t)
	_, body := authed(t, d, "GET", "/control.cgi?Cmd=State", "")
	if !strings.Contains(body, "NormalRecord: OFF") {
		t.Fatalf("%q", body)
	}
	authed(t, d, "POST", "/control.cgi", "Cmd=RecordStart")
	_, body = authed(t, d, "GET", "/control.cgi?Cmd=State", "")
	if !strings.Contains(body, "NormalRecord: ON") || !d.Recording {
		t.Fatalf("%q", body)
	}
	if len(d.Controls) != 1 || d.Controls[0] != "RecordStart" || d.Calls[0] != "control:RecordStart" {
		t.Errorf("%v %v", d.Controls, d.Calls)
	}
}

func TestFakeFailRecordStart(t *testing.T) {
	d := New(t)
	d.FailRecordStart = true
	resp, _ := authed(t, d, "POST", "/control.cgi", "Cmd=RecordStart")
	if resp.StatusCode != 500 || d.Recording {
		t.Fatalf("status %d recording %v", resp.StatusCode, d.Recording)
	}
	if len(d.Calls) != 1 || d.Calls[0] != "control:RecordStart" {
		t.Errorf("calls %v", d.Calls)
	}
}

func TestFakeFailRecordStop(t *testing.T) {
	d := New(t)
	d.Recording, d.FailRecordStop = true, true
	resp, _ := authed(t, d, "POST", "/control.cgi", "Cmd=RecordStop")
	if resp.StatusCode != 500 || d.Recording {
		t.Fatalf("status %d recording %v (want 500, stopped anyway)", resp.StatusCode, d.Recording)
	}
	if len(d.Calls) != 1 || d.Calls[0] != "control:RecordStop" {
		t.Errorf("calls %v", d.Calls)
	}
}

func TestFakeIgnoreRecordStart(t *testing.T) {
	d := New(t)
	d.IgnoreRecordStart = true
	resp, _ := authed(t, d, "POST", "/control.cgi", "Cmd=RecordStart")
	if resp.StatusCode != 200 || d.Recording || len(d.Calls) != 1 {
		t.Fatalf("status %d recording %v calls %v", resp.StatusCode, d.Recording, d.Calls)
	}
}

func TestFakeDropStoreKey(t *testing.T) {
	d := New(t)
	d.DropStoreKey = "general.border_color"
	authed(t, d, "POST", "/info.cgi?mode=store.menu_display_t", "general.border_color=blue")
	if strings.Contains(d.Menus["display"], "border_color: blue") || len(d.Stores) != 1 {
		t.Errorf("dropped key applied; stores %v", d.Stores)
	}
}

func TestFakeStatusUnknownAndSearch(t *testing.T) {
	d := New(t)
	_, body := authed(t, d, "GET", "/status.cgi", "")
	if !strings.HasSuffix(strings.TrimSpace(body), "HardDiskOK: NO") {
		t.Errorf("status %q", body)
	}
	resp, body := authed(t, d, "GET", "/nope.cgi", "")
	if resp.StatusCode != 400 || body != "" {
		t.Errorf("unknown: %d %q", resp.StatusCode, body)
	}
	d.Search["Year=2026"] = "[Data]\n  25\n[/Data]\n"
	_, body = authed(t, d, "GET", "/search.cgi?Year=2026", "")
	if !strings.Contains(body, "25") {
		t.Errorf("search %q", body)
	}
}

func TestFakeLiveStream(t *testing.T) {
	d := New(t)
	host, port := d.Host()
	c, err := dvr.New(dvr.Config{Host: host, Port: port, Username: "admin", Password: "000000"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, body, err := c.OpenLive(ctx, 0x0007, dvr.StreamMain)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	if r.Header.Names[0] != "CAM 1" {
		t.Errorf("names %v", r.Header.Names[:3])
	}
	// more frames than the fixture holds proves it loops
	for i := 0; i < 9; i++ {
		if _, err := r.Next(); err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
	}
}

func TestFakePlayback(t *testing.T) {
	d := New(t)
	d.Playback["20261225120000"] = d.Live
	_, body := authed(t, d, "GET", "/playback.cgi?Channel=0001&Time=20261225120000", "")
	if !strings.HasPrefix(body, "PDVR") {
		t.Errorf("playback %.8q", body)
	}
	_, body = authed(t, d, "GET", "/playback.cgi?Channel=0001&Time=20260101000000", "")
	if body != "" {
		t.Errorf("missing should be empty")
	}
}

func TestFakeCloseWithLiveStream(t *testing.T) {
	d, err := Start(TestdataDir())
	if err != nil {
		t.Fatal(err)
	}
	host, port := d.Host()
	c, _ := dvr.New(dvr.Config{Host: host, Port: port, Username: "admin", Password: "000000"})
	r, body, err := c.OpenLive(context.Background(), 0x0007, dvr.StreamMain)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	if _, err := r.Next(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { d.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Close hung with an open live stream")
	}
}

func TestFakeStartFromAnyDir(t *testing.T) {
	t.Chdir(t.TempDir())
	d := New(t)
	if d.Menus["display"] == "" || len(d.Live) == 0 {
		t.Fatal("fixtures not loaded")
	}
}
