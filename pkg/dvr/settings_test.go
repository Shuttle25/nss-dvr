package dvr_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"nssdvr/pkg/dvr"
	"nssdvr/pkg/dvr/fakedvr"
)

func settingsClient(t *testing.T) (*dvr.Client, *fakedvr.DVR) {
	t.Helper()
	d := fakedvr.New(t)
	h, p := d.Host()
	c, err := dvr.New(dvr.Config{Host: h, Port: p, Username: fakedvr.Username, Password: fakedvr.Password})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c, d
}

func TestMenuRead(t *testing.T) {
	c, _ := settingsClient(t)
	m, err := c.Menu(context.Background(), "record")
	if err != nil {
		t.Fatal(err)
	}
	if m.Values["general.pre_record_time"] != "5" {
		t.Errorf("got %q", m.Values["general.pre_record_time"])
	}
}

func TestStoreSendsOnlyGiven(t *testing.T) {
	c, d := settingsClient(t)
	if err := c.Store(context.Background(), "record", map[string]string{"general.pre_record_time": "3"}); err != nil {
		t.Fatal(err)
	}
	d.Lock()
	defer d.Unlock()
	if len(d.Stores) != 1 || d.Stores[0].Section != "record" {
		t.Fatalf("stores %+v", d.Stores)
	}
	want := url.Values{"general.pre_record_time": {"3"}}
	if len(d.Stores[0].Values) != 1 || d.Stores[0].Values.Get("general.pre_record_time") != "3" {
		t.Errorf("got %v want %v", d.Stores[0].Values, want)
	}
}

func TestStoreRecordingRefused(t *testing.T) {
	c, d := settingsClient(t)
	d.Lock()
	d.Recording, d.RefuseWhileRecording = true, true
	d.Unlock()
	err := c.Store(context.Background(), "record", map[string]string{"general.pre_record_time": "3"})
	if !errors.Is(err, dvr.ErrRecording) {
		t.Fatalf("err %v", err)
	}
}

// Device, 2026-12-30: a locked setup answers 406 "Current OSD Setup Entered".
func TestStoreSetupLocked406(t *testing.T) {
	c, d := settingsClient(t)
	d.Lock()
	d.SetupLocked = true
	d.Unlock()
	err := c.Store(context.Background(), "system", map[string]string{"time.ntp_sync": "false"})
	if !errors.Is(err, dvr.ErrRecording) {
		t.Fatalf("err %v", err)
	}
}

func TestConfigBackup(t *testing.T) {
	c, _ := settingsClient(t)
	var buf bytes.Buffer
	if err := c.ConfigBackup(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "<Config>") {
		t.Errorf("backup %q", buf.String())
	}
}

// do must re-send a POST body on the digest retry.
func TestDoResendsBodyOnDigestRetry(t *testing.T) {
	c, d := settingsClient(t)
	if err := c.Store(context.Background(), "record", map[string]string{"general.pre_record_time": "4"}); err != nil {
		t.Fatal(err)
	}
	d.Lock()
	defer d.Unlock()
	if len(d.Stores) != 1 || d.Stores[0].Values.Get("general.pre_record_time") != "4" {
		t.Errorf("body lost on retry: %+v", d.Stores)
	}
}

func TestConfigRestoreMultipart(t *testing.T) {
	var gotField, gotMode, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			w.WriteHeader(400)
			return
		}
		gotMode = r.FormValue("Mode")
		for name, fh := range r.MultipartForm.File {
			gotField = name
			f, _ := fh[0].Open()
			b, _ := io.ReadAll(f)
			gotBody = string(b)
		}
	}))
	defer srv.Close()
	h, ps, _ := net.SplitHostPort(srv.Listener.Addr().String())
	p, _ := strconv.Atoi(ps)
	c, _ := dvr.New(dvr.Config{Host: h, Port: p})
	if err := c.ConfigRestore(context.Background(), strings.NewReader("<Config/>")); err != nil {
		t.Fatal(err)
	}
	if gotField != "configfile" || gotMode != "Write" || gotBody != "<Config/>" {
		t.Errorf("field=%q mode=%q body=%q", gotField, gotMode, gotBody)
	}
}
