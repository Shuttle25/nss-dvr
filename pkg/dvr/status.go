package dvr

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Status is parsed from /status.cgi.
//
// The real device answers with "Key: Value" text lines, not JSON. The response
// never ends: after the full block it keeps pushing CurrentTime/OperationTime
// once a second, so we read only until HardDiskOK (the last key of the block).
type Status struct {
	DeviceInfo DeviceInfo
	Channels   []Channel
	Recording  bool
	Uptime     int // seconds (OperationTime)

	VideoConnected uint16 // channel masks
	AudioConnected uint16
	VideoRecord    uint16
	Motion         uint16
	Alarm          uint16
	HardDiskOK     bool
	Raw            map[string]string
}

// Status queries the DVR for its current status via /status.cgi.
func (c *Client) Status() (*Status, error) {
	resp, err := c.doRequest("GET", "/status.cgi", nil)
	if err != nil {
		return nil, fmt.Errorf("dvr: status: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("dvr: status: HTTP %d", resp.StatusCode)
	}
	s, err := parseStatus(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("dvr: status: %w", err)
	}
	s.DeviceInfo.Serial = c.cfg.Serial
	return s, nil
}

func parseStatus(r io.Reader) (*Status, error) {
	s := &Status{Raw: map[string]string{}}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if _, seen := s.Raw[k]; !seen {
			s.Raw[k] = v
		}
		if k == "HardDiskOK" {
			break
		}
	}
	if err := sc.Err(); err != nil && len(s.Raw) == 0 {
		return nil, err
	}
	if len(s.Raw) == 0 {
		return nil, fmt.Errorf("empty status")
	}

	mask := func(k string) uint16 { v, _ := strconv.ParseUint(s.Raw[k], 16, 16); return uint16(v) }
	s.VideoConnected = mask("VideoConnectedChannel")
	s.AudioConnected = mask("AudioConnectedChannel")
	s.VideoRecord = mask("VideoRecordChannel")
	s.Motion = mask("MotionDetection")
	s.Alarm = mask("AlarmChannel")
	s.Recording = s.Raw["RecordOn"] == "YES"
	s.HardDiskOK = s.Raw["HardDiskOK"] == "YES"
	s.Uptime = parseHMS(s.Raw["OperationTime"])

	for i := 0; i < 16; i++ {
		if s.VideoConnected&(1<<i) != 0 {
			s.Channels = append(s.Channels, Channel{ID: i, Mask: fmt.Sprintf("%04X", 1<<i)})
		}
	}
	s.DeviceInfo.Channels = len(s.Channels)
	return s, nil
}

// parseHMS parses "H:MM:SS" (hours may exceed 24).
func parseHMS(v string) int {
	parts := strings.Split(v, ":")
	if len(parts) != 3 {
		return 0
	}
	total := 0
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return 0
		}
		total = total*60 + n
	}
	return total
}
