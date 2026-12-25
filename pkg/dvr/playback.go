package dvr

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ErrNoVideo means the DVR has no recorded video at the requested time.
var ErrNoVideo = errors.New("dvr: no recorded video at this time")

// OpenPlayback opens /playback.cgi at the given time for all channels in mask.
// The time is formatted as its wall clock. The caller must close the Closer.
func (c *Client) OpenPlayback(ctx context.Context, mask uint16, at time.Time, speed int, st StreamType) (*PDVRReader, io.Closer, error) {
	path := fmt.Sprintf("/playback.cgi?Channel=%04X&Audio=0000&Time=%s&Position=0&ImageQuality=HHHHHHHHHHHHHHHH&Speed=%d&StreamType=%s",
		mask, at.Format("20060102150405"), speed, st.Param())
	resp, err := c.do(ctx, c.stream, http.MethodGet, path, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("dvr: playback: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, nil, fmt.Errorf("dvr: playback: HTTP %d", resp.StatusCode)
	}
	br := bufio.NewReader(resp.Body)
	if _, err := br.Peek(1); err != nil {
		resp.Body.Close()
		if errors.Is(err, io.EOF) {
			return nil, nil, ErrNoVideo
		}
		return nil, nil, fmt.Errorf("dvr: playback: %w", err)
	}
	pr, err := NewPDVRReader(br)
	if err != nil {
		resp.Body.Close()
		return nil, nil, err
	}
	return pr, resp.Body, nil
}
