package dvr

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func parseFixture(t *testing.T, name string) *Menu {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "menus", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseMenu(name, string(b))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestParseRecordMenu(t *testing.T) {
	m := parseFixture(t, "record")
	for k, want := range map[string]string{
		"general.pre_record_time":                     "5",
		"mode_00.channel_00.normal_use":               "false",
		"mode_00.channel_00.event_source.motion_flag": "",
	} {
		got, ok := m.Values[k]
		if !ok || got != want {
			t.Errorf("Values[%q]=%q,%v want %q", k, got, ok, want)
		}
	}
	if r := m.Ranges["post_record"]; r != (Range{5, 300, 5}) {
		t.Errorf("post_record range %+v", r)
	}
	if r, ok := m.RangeFor("general.post_record_time"); !ok || r != (Range{5, 300, 5}) {
		t.Errorf("RangeFor=%+v,%v", r, ok)
	}
	if _, ok := m.RangeFor("general.overwrite"); ok {
		t.Error("unexpected range")
	}
	if len(m.Options["preserve_limit"]) != 13 || m.Options["preserve_limit"][0] != "none" {
		t.Errorf("preserve_limit %v", m.Options["preserve_limit"])
	}
	if m.Leaf("mode_00.channel_00.normal_use") != "normal_use" || m.Leaf("x") != "x" {
		t.Error("Leaf")
	}
	if len(m.Order) == 0 || len(m.Order) != len(m.Values) {
		t.Errorf("order %d values %d", len(m.Order), len(m.Values))
	}
}

func TestParseCameraMenu(t *testing.T) {
	m := parseFixture(t, "camera")
	if m.Values["channel_00.title"] != "CAM 1" {
		t.Errorf("title %q", m.Values["channel_00.title"])
	}
	if r := m.Ranges["motion_level"]; r != (Range{1, 20, 1}) {
		t.Errorf("motion_level %+v", r)
	}
	if v, ok := m.Values["general.ch_vfmt[00]"]; ok && v != "afhd" {
		t.Errorf("ch_vfmt %q", v)
	}
	found := false
	for k, v := range m.Values {
		if v == "afhd" && len(k) > 8 && k[len(k)-4:] == "[00]" {
			found = true
		}
	}
	if !found {
		t.Error("ch_vfmt[00] key not preserved verbatim")
	}
}

func TestParseNetworkOptions(t *testing.T) {
	m := parseFixture(t, "network")
	if !reflect.DeepEqual(m.Options["stream_mode"], []string{"dual", "optimized"}) {
		t.Errorf("stream_mode %v", m.Options["stream_mode"])
	}
}

func TestEncodeStore(t *testing.T) {
	got := EncodeStore(map[string]string{"general.pre_record_time": "5", "general.overwrite": "true"})
	if got != "general.overwrite=true&general.pre_record_time=5" {
		t.Errorf("got %q", got)
	}
}

func TestSystemRangeLeavesKeptInValues(t *testing.T) {
	m := parseFixture(t, "camera")
	if got := m.Values["system.max_camera_name_length"]; got != "20" {
		t.Errorf("got %q", got)
	}
	if m.Ranges["camera_name_length"].Max != 20 {
		t.Errorf("range %+v", m.Ranges["camera_name_length"])
	}
}
