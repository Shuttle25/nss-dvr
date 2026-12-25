// Package policy decides which DVR settings and actions may be changed
// remotely. The rule is an allow-list: anything not explicitly safe is denied.
package policy

import (
	"regexp"
	"strings"
)

// validPath matches well-formed DVR settings paths: lowercase segments of
// [a-z0-9_] with an optional numeric index, joined by single dots.
var validPath = regexp.MustCompile(`^[a-z0-9_]+(\[[0-9]+\])?(\.[a-z0-9_]+(\[[0-9]+\])?)*$`)

// RemoteWritable reports whether the settings path within the given section
// may be written remotely. Paths are dotted DVR settings keys such as
// "mode_00.channel_00.normal_use". Unknown sections are denied.
func RemoteWritable(section, path string) bool {
	// Reject anything that is not a canonical path before applying rules.
	if !validPath.MatchString(path) {
		return false
	}
	switch section {
	case "record":
		return !isSystem(path)
	case "camera":
		if isSystem(path) {
			return false
		}
		for _, seg := range strings.Split(path, ".") {
			if strings.HasPrefix(seg, "ptz_") || strings.HasPrefix(seg, "baud") {
				return false
			}
		}
		return true
	case "display":
		return !isSystem(path)
	case "device":
		if isSystem(path) ||
			strings.HasPrefix(path, "general.keypad_") ||
			path == "general.extend_device" {
			return false
		}
		return true
	case "system":
		switch path {
		case "time.date", "time.time", "time.ntp_sync", "time.ntp_server",
			"time.date_order", "general.time_zone":
			return true
		}
		return false
	default:
		// network, disk, backup and any unknown section: local only.
		return false
	}
}

// RemoteAction reports whether the named action may be triggered remotely.
// Unknown actions are denied.
func RemoteAction(action string) bool {
	switch action {
	case "record_start", "record_stop", "clock_sync", "config_backup":
		return true
	default:
		// config_restore and anything unrecognised stay local-only.
		return false
	}
}

// isSystem reports whether the first segment of path is "system", ignoring
// any numeric index suffix such as "system[0]".
func isSystem(path string) bool {
	first := path
	if i := strings.IndexAny(path, ".["); i >= 0 {
		first = path[:i]
	}
	return first == "system"
}
