package dvr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
)

// ErrRecording is returned when the DVR refuses a settings change.
var ErrRecording = errors.New("dvr: refused, setup busy or recording")

// isRecordingRefusal is the single place that recognises the DVR's refusal.
// Verified on the device (2026-12-30): HTTP 406 with body
// "Current OSD Setup Entered" while the DVR considers its setup busy. The
// wording while recording is still unverified (needs an HDD); the OCX's
// message texts are kept as a fallback.
func isRecordingRefusal(body string) bool {
	return strings.Contains(body, "OSD Setup Entered") ||
		strings.Contains(body, "is recording") || strings.Contains(body, "currently being accessed")
}

// Menu reads and parses menu_<section>_t.
func (c *Client) Menu(ctx context.Context, section string) (*Menu, error) {
	resp, err := c.do(ctx, c.http, http.MethodGet, "/info.cgi?mode=menu_"+section+"_t", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("dvr: menu %s: status %d", section, resp.StatusCode)
	}
	return ParseMenu(section, string(b))
}

// Store writes only the given dotted keys to a section.
func (c *Client) Store(ctx context.Context, section string, changes map[string]string) error {
	body := bytes.NewReader([]byte(EncodeStore(changes)))
	resp, err := c.doType(ctx, c.http, http.MethodPost, "/info.cgi?mode=store.menu_"+section+"_t", "application/x-www-form-urlencoded", body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if isRecordingRefusal(string(b)) { // the device answers 406, older wording 200
		return ErrRecording
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("dvr: store %s: status %d", section, resp.StatusCode)
	}
	return nil
}

// ConfigBackup streams /pdr_config.dat to w.
func (c *Client) ConfigBackup(ctx context.Context, w io.Writer) error {
	resp, err := c.do(ctx, c.http, http.MethodGet, "/pdr_config.dat", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("dvr: config backup: status %d", resp.StatusCode)
	}
	_, err = io.Copy(w, resp.Body)
	return err
}

// ConfigRestore uploads a config file to /config.cgi.
func (c *Client) ConfigRestore(ctx context.Context, r io.Reader) error {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("Mode", "Write")
	fw, err := mw.CreateFormFile("configfile", "pdr_config.dat")
	if err != nil {
		return err
	}
	if _, err := io.Copy(fw, r); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}
	resp, err := c.doType(ctx, c.http, http.MethodPost, "/config.cgi", mw.FormDataContentType(), bytes.NewReader(buf.Bytes()))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("dvr: config restore: status %d", resp.StatusCode)
	}
	if isRecordingRefusal(string(b)) {
		return ErrRecording
	}
	return nil
}
