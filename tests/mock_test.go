package tests

import (
	"testing"

	"nssdvr/pkg/dvr"
)

func TestMockStatus(t *testing.T) {
	m := dvr.NewMock()
	s, err := m.Status()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.DeviceInfo.Serial != "SN0000001" {
		t.Errorf("expected serial SN0000001, got %s", s.DeviceInfo.Serial)
	}
	if s.DeviceInfo.Channels != 4 {
		t.Errorf("expected 4 channels, got %d", s.DeviceInfo.Channels)
	}
}

func TestMockLiveStream(t *testing.T) {
	m := dvr.NewMock()
	rc, err := m.LiveStream(0, dvr.StreamMain)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer rc.Close()

	buf := make([]byte, 1024)
	n, _ := rc.Read(buf)
	if n == 0 {
		t.Error("expected data from mock stream")
	}
}

