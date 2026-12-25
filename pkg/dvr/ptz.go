package dvr

import (
	"fmt"
	"net/http"
)

// PTZ sends a PTZ command to the given channel via /ptz.cgi.
func (c *Client) PTZ(channel int, cmd PTZCommand, speed int) error {
	mask := fmt.Sprintf("%04X", 1<<channel)
	path := fmt.Sprintf("/ptz.cgi?channel=%s&command=%s&speed=%d", mask, cmd, speed)

	resp, err := c.doRequest("GET", path, nil)
	if err != nil {
		return fmt.Errorf("dvr: ptz: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("dvr: ptz: status %d", resp.StatusCode)
	}
	return nil
}

// PTZPreset sends a preset command (set or goto) for the given preset number.
func (c *Client) PTZPreset(channel int, cmd PTZCommand, preset int) error {
	mask := fmt.Sprintf("%04X", 1<<channel)
	path := fmt.Sprintf("/ptz.cgi?channel=%s&command=%s&preset=%d", mask, cmd, preset)

	resp, err := c.doRequest("GET", path, nil)
	if err != nil {
		return fmt.Errorf("dvr: ptz preset: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("dvr: ptz preset: status %d", resp.StatusCode)
	}
	return nil
}
