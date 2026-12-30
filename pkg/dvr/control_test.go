package dvr_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"nssdvr/pkg/dvr"
)

func TestRecordState(t *testing.T) {
	c, d := settingsClient(t)
	st, err := c.RecordState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.NormalRecord || st.AutoBackup {
		t.Errorf("got %+v", st)
	}
	d.Lock()
	d.Recording = true
	d.Unlock()
	st, err = c.RecordState(context.Background())
	if err != nil || !st.NormalRecord {
		t.Errorf("got %+v %v", st, err)
	}
}

func TestRecordStartBody(t *testing.T) {
	c, d := settingsClient(t)
	if err := c.RecordStart(context.Background()); err != nil {
		t.Fatal(err)
	}
	d.Lock()
	if len(d.Controls) != 1 || d.Controls[0] != "RecordStart" || !d.Recording {
		t.Errorf("controls %v recording %v", d.Controls, d.Recording)
	}
	d.Unlock()
	if err := c.RecordStop(context.Background()); err != nil {
		t.Fatal(err)
	}
	d.Lock()
	defer d.Unlock()
	if d.Recording || d.Controls[1] != "RecordStop" {
		t.Errorf("controls %v recording %v", d.Controls, d.Recording)
	}
}

func TestSetClock(t *testing.T) {
	c, d := settingsClient(t)
	at := time.Date(2026, 12, 25, 8, 9, 10, 0, time.FixedZone("x", 3600))
	if err := c.SetClock(context.Background(), at); err != nil {
		t.Fatal(err)
	}
	d.Lock()
	defer d.Unlock()
	s := d.Stores[len(d.Stores)-1]
	if s.Section != "system" || s.Values.Get("time.date") != "2026/12/25" || s.Values.Get("time.time") != "08:09:10" {
		t.Errorf("got %+v", s)
	}
}

// Device, 2026-12-30: RecordStop while already stopped answers 304.
func TestRecordStopWhileStoppedIsOK(t *testing.T) {
	c, _ := settingsClient(t)
	if err := c.RecordStop(context.Background()); err != nil {
		t.Fatalf("304 must not be an error: %v", err)
	}
}

// Device, 2026-12-30: RecordStart without an HDD answers 200 but recording
// stays off, and later stores are refused with 406 "Current OSD Setup Entered".
func TestRecordStartWithoutDiskLocksSetup(t *testing.T) {
	c, d := settingsClient(t)
	d.Lock()
	d.NoDiskStartLocks = true
	d.Unlock()
	ctx := context.Background()
	if err := c.RecordStart(ctx); err != nil {
		t.Fatal(err)
	}
	if st, err := c.RecordState(ctx); err != nil || st.NormalRecord {
		t.Fatalf("state %+v %v", st, err)
	}
	if err := c.Store(ctx, "record", map[string]string{"general.pre_record_time": "5"}); !errors.Is(err, dvr.ErrRecording) {
		t.Fatalf("store after locking start: %v", err)
	}
}
