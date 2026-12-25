package policy

import "testing"

func TestRemoteWritable(t *testing.T) {
	tests := []struct {
		name    string
		section string
		path    string
		want    bool
	}{
		// record
		{"record normal_use", "record", "mode_00.channel_00.normal_use", true},
		{"record system excluded", "record", "system.on_record", false},
		{"record bare system denied", "record", "system", false},

		// malformed / adversarial paths: always denied
		{"empty path record", "record", "", false},
		{"empty path camera", "camera", "", false},
		{"empty path display", "display", "", false},
		{"empty path device", "device", "", false},
		{"leading dot", "record", ".system.on_record", false},
		{"empty segment", "record", "system..on_record", false},
		{"trailing dot bypasses ptz", "camera", "channel_00.ptz_speed.", false},
		{"ptz parent segment", "camera", "ptz_00.model", false},
		{"baud parent segment", "camera", "channel_00.baud_rate[1].x", false},
		{"uppercase system", "record", "System.x", false},
		{"leading space", "record", " system.x", false},
		{"equals", "record", "a=b", false},
		{"ampersand", "record", "a&b", false},
		{"slash", "record", "a/b", false},
		{"percent encoding", "record", "a%2e", false},
		{"unicode", "record", "\u4e16\u754c", false},
		{"bare system open section", "display", "system", false},
		{"bare system device", "device", "system", false},
		{"nul byte", "record", "a\x00b", false},
		{"uppercase segment", "record", "mode_00.Channel_00.normal_use", false},
		{"index allowed but malformed", "record", "ch_vfmt[00", false},

		// indexed system segments must still count as system
		{"indexed system record", "record", "system[0].on_record", false},
		{"indexed system bare", "record", "system[0]", false},
		{"indexed system display", "display", "system[12].x", false},
		{"indexed system camera", "camera", "system[3].max_len", false},
		{"indexed system device", "device", "system[1].reboot", false},

		// well-formed indexed path stays allowed
		{"indexed segment", "record", "ch_vfmt[00].normal_use", true},
		{"canonical record path", "record", "mode_00.channel_00.normal_use", true},

		// camera
		{"camera title", "camera", "channel_00.title", true},
		{"camera system excluded", "camera", "system.max_camera_name_length", false},
		{"camera ptz excluded", "camera", "channel_00.ptz_speed", false},
		{"camera ptz nested excluded", "camera", "channel_01.ptz_preset_1", false},
		{"camera baud excluded", "camera", "channel_00.baud_rate", false},
		{"camera baud prefix excluded", "camera", "channel_00.baudrate", false},
		{"camera ptz in parent segment denied", "camera", "ptz_group.channel_00.title", false},

		// display
		{"display normal", "display", "mode_00.channel_00.split", true},
		{"display system excluded", "display", "system.language", false},

		// device
		{"device normal", "device", "general.beep", true},
		{"device system excluded", "device", "system.reboot", false},
		{"device keypad excluded", "device", "general.keypad_lock", false},
		{"device extend_device excluded", "device", "general.extend_device", false},
		{"device keypad other not in list", "device", "general.keypad", true},

		// system: explicit allow-list only
		{"system time.date", "system", "time.date", true},
		{"system time.time", "system", "time.time", true},
		{"system time.ntp_sync", "system", "time.ntp_sync", true},
		{"system time.ntp_server", "system", "time.ntp_server", true},
		{"system time.date_order", "system", "time.date_order", true},
		{"system general.time_zone", "system", "general.time_zone", true},
		{"system general.hostname denied", "system", "general.hostname", false},
		{"system time.other denied", "system", "time.dst", false},
		{"system empty path denied", "system", "", false},

		// network, disk, backup: nothing
		{"network stream_mode", "network", "general.stream_mode", false},
		{"network any", "network", "eth0.ip", false},
		{"disk any", "disk", "hdd.format", false},
		{"backup ftp password", "backup", "ftp.password", false},

		// unknown section
		{"unknown section", "newsection", "x", false},
		{"empty section", "", "channel_00.title", false},
		{"case sensitive section", "Record", "mode_00.channel_00.normal_use", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RemoteWritable(tt.section, tt.path); got != tt.want {
				t.Errorf("RemoteWritable(%q, %q) = %v, want %v", tt.section, tt.path, got, tt.want)
			}
		})
	}
}

func TestRemoteAction(t *testing.T) {
	tests := []struct {
		action string
		want   bool
	}{
		{"record_start", true},
		{"record_stop", true},
		{"clock_sync", true},
		{"config_backup", true},
		{"config_restore", false},
		{"firmware_update", false},
		{"reboot", false},
		{"", false},
	}

	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			if got := RemoteAction(tt.action); got != tt.want {
				t.Errorf("RemoteAction(%q) = %v, want %v", tt.action, got, tt.want)
			}
		})
	}
}
