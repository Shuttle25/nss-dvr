package dvr

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// RecordState is the DVR's recording status from /control.cgi?Cmd=State.
type RecordState struct{ NormalRecord, AutoBackup bool }

// RecordState reports whether the DVR is recording.
func (c *Client) RecordState(ctx context.Context) (RecordState, error) {
	resp, err := c.do(ctx, c.http, http.MethodGet, "/control.cgi?Cmd=State", nil)
	if err != nil {
		return RecordState{}, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		return RecordState{}, fmt.Errorf("dvr: record state: status %d", resp.StatusCode)
	}
	var st RecordState
	for _, ln := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(ln), ":")
		if !ok {
			continue
		}
		on := strings.EqualFold(strings.TrimSpace(v), "ON")
		switch strings.TrimSpace(k) {
		case "NormalRecord":
			st.NormalRecord = on
		case "AutoBackup":
			st.AutoBackup = on
		}
	}
	return st, nil
}

// RecordStart starts manual recording.
func (c *Client) RecordStart(ctx context.Context) error { return c.control(ctx, "RecordStart") }

// RecordStop stops recording.
func (c *Client) RecordStop(ctx context.Context) error { return c.control(ctx, "RecordStop") }

func (c *Client) control(ctx context.Context, cmd string) error {
	body := bytes.NewReader([]byte("Cmd=" + cmd))
	resp, err := c.doType(ctx, c.http, http.MethodPost, "/control.cgi", "application/x-www-form-urlencoded", body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	// 304 Not Modified: nothing to change, e.g. RecordStop while already
	// stopped (verified on the device). RecordStart's 200 does not prove
	// recording started: without an HDD it answers 200 and stays off, so
	// callers confirm with RecordState.
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotModified {
		return fmt.Errorf("dvr: %s: status %d", cmd, resp.StatusCode)
	}
	return nil
}

// SetClock sets the DVR clock to t's wall-clock reading.
func (c *Client) SetClock(ctx context.Context, t time.Time) error {
	return c.Store(ctx, "system", map[string]string{
		"time.date": t.Format("2006/01/02"),
		"time.time": t.Format("15:04:05"),
	})
}
