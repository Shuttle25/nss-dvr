package dvr

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
)

// LiveStream opens a live video stream from /monitor.cgi for the given channel.
// The caller must close the returned ReadCloser when done.
func (c *Client) LiveStream(channel int, stream StreamType) (io.ReadCloser, error) {
	mask := fmt.Sprintf("%04X", 1<<channel)
	st := 0
	if stream == StreamSub {
		st = 1
	}

	path := fmt.Sprintf("/monitor.cgi?channel=%s&stream=%d", mask, st)
	resp, err := c.doRequest("GET", path, nil)
	if err != nil {
		return nil, fmt.Errorf("dvr: live stream: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("dvr: live stream: status %d", resp.StatusCode)
	}
	return resp.Body, nil
}

// LiveProxyHandler returns an http.Handler that proxies a live stream
// to local HTTP clients (e.g. VLC, browser). Listens on the given channel.
func (c *Client) LiveProxyHandler(channel int, stream StreamType) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc, err := c.LiveStream(channel, stream)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer rc.Close()

		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Transfer-Encoding", "chunked")
		w.WriteHeader(http.StatusOK)

		// Read first chunk to detect stream format.
		buf := make([]byte, 32*1024)
		n, err := rc.Read(buf)
		if n > 0 {
			if DetectIMF(buf[:n]) {
				log.Println("IMF detected, proxying raw stream")
			} else {
				log.Println("Unknown stream format, proxying raw")
			}
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}
		if err != nil {
			return
		}

		// Stream until client disconnects or DVR closes.
		for {
			n, err := rc.Read(buf)
			if n > 0 {
				if _, werr := w.Write(buf[:n]); werr != nil {
					return
				}
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
			}
			if err != nil {
				return
			}
		}
	})
}

// OpenLive opens /monitor.cgi for all channels in mask (e.g. 0x0007 = cameras 1-3)
// over a single connection and returns a demuxer plus the body to close.
// st selects MAIN (1080p) or SUB (low-res; needs DVR network stream_mode=dual).
// The StreamType parameter must be explicit: in dual mode a multi-channel request
// without it gets SUB. Cancel ctx (or close the body) to stop the stream.
func (c *Client) OpenLive(ctx context.Context, mask uint16, st StreamType) (*PDVRReader, io.Closer, error) {
	path := fmt.Sprintf("/monitor.cgi?Channel=%04X&Audio=0000&ImageQuality=HHHHHHHHHHHHHHHH&StreamType=%s", mask, st.Param())
	resp, err := c.do(ctx, c.stream, "GET", path, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("dvr: live: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, nil, fmt.Errorf("dvr: live: HTTP %d", resp.StatusCode)
	}
	pr, err := NewPDVRReader(resp.Body)
	if err != nil {
		resp.Body.Close()
		return nil, nil, err
	}
	return pr, resp.Body, nil
}
