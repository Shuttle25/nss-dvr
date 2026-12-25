package dvr

import (
	"bytes"
	"io"
	"net/http"
	"time"
)

// MockClient provides a fake DVR client for testing without a real device.
type MockClient struct {
	StatusResp *Status
	SearchResp []RecordFile
	StreamData []byte
	PTZErr     error
}

// NewMock creates a MockClient with sensible defaults.
func NewMock() *MockClient {
	return &MockClient{
		StatusResp: &Status{
			DeviceInfo: DeviceInfo{
				Serial:   "SN0000001",
				VendorID: 7,
				Channels: 4,
				Firmware: "mock-1.0",
			},
			Channels: []Channel{
				{ID: 0, Mask: "0001", Name: "Camera 1"},
				{ID: 1, Mask: "0002", Name: "Camera 2"},
				{ID: 2, Mask: "0004", Name: "Camera 3"},
				{ID: 3, Mask: "0008", Name: "Camera 4"},
			},
			Recording: true,
			Uptime:    86400,
		},
		SearchResp: []RecordFile{
			{Channel: 0, Start: time.Now().Add(-1 * time.Hour), End: time.Now(), Size: 1024 * 1024 * 50},
		},
		StreamData: append(
			[]byte{
				0x49, 0x4D, 0x46, 0x00, // magic: "IMF\x00"
				0x01,                   // frame type: video
				0x00,                   // channel: 0
				0x10, 0x00, 0x00, 0x00, // size: 16 (little-endian)
				0xE8, 0x03, 0x00, 0x00, // timestamp: 1000 (little-endian)
			},
			bytes.Repeat([]byte{0xDE}, 16)..., // 16 bytes fake payload
		),
	}
}

func (m *MockClient) Status() (*Status, error) {
	return m.StatusResp, nil
}

func (m *MockClient) LiveStream(_ int, _ StreamType) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(m.StreamData)), nil
}

func (m *MockClient) Search(_ int, _, _ time.Time) ([]RecordFile, error) {
	return m.SearchResp, nil
}

func (m *MockClient) Playback(_ RecordFile) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(m.StreamData)), nil
}

func (m *MockClient) PTZ(_ int, _ PTZCommand, _ int) error {
	return m.PTZErr
}

func (m *MockClient) LiveProxyHandler(_ int, _ StreamType) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(m.StreamData)
	})
}
