// Package dvr provides a client for NSS NSD5000AHD-H (Raysharp PDR-M800) DVR devices.
package dvr

import "time"

// Config holds connection parameters for a DVR device.
type Config struct {
	Host     string // e.g. "192.168.1.100"
	Port     int    // e.g. 7000
	Username string // e.g. "admin"
	Password string // e.g. "000000"
	Serial   string // optional, informational (e.g. "SN0000001")
}

// DeviceInfo describes the DVR hardware and firmware.
type DeviceInfo struct {
	Serial   string // e.g. "SN0000001"
	VendorID int    // e.g. 7
	Channels int    // number of video channels
	Firmware string
}

// Channel represents a single video channel on the DVR.
// ChannelMask is a hex string like "0001" (channel 0) through "000F" (all 4).
type Channel struct {
	ID   int    // 0-based index
	Mask string // 4-char hex, e.g. "0001"
	Name string
}

// StreamType selects main or sub stream.
type StreamType int

const (
	StreamMain StreamType = iota
	StreamSub
)

// Param is the value of the DVR's StreamType query parameter.
func (s StreamType) Param() string {
	if s == StreamSub {
		return "SUB"
	}
	return "MAIN"
}

// RecordFile describes a recorded file available on the DVR.
type RecordFile struct {
	Channel   int
	Start     time.Time
	End       time.Time
	Size      int64
	FileIndex int
}

// PTZCommand represents a PTZ (Pan-Tilt-Zoom) action.
type PTZCommand string

const (
	PTZUp        PTZCommand = "up"
	PTZDown      PTZCommand = "down"
	PTZLeft      PTZCommand = "left"
	PTZRight     PTZCommand = "right"
	PTZZoomIn    PTZCommand = "zoom_in"
	PTZZoomOut   PTZCommand = "zoom_out"
	PTZStop      PTZCommand = "stop"
	PTZPresetSet PTZCommand = "preset_set"
	PTZPresetGo  PTZCommand = "preset_go"
)
