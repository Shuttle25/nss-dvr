package dvr_test

import (
	"context"
	"reflect"
	"testing"
	"time"
)

const emptyDay = "[Storage]\n  MAIN\n[/Storage]\n<Day>\n  Year: 2026\n  Month: 12\n  Day: 25\n  Dst: +255\n</Day>\n"

func TestSearchEmpty(t *testing.T) {
	c, d := settingsClient(t)
	d.Lock()
	d.Search["year=2026&month=12&day=25"] = emptyDay
	d.Unlock()
	r, err := c.Search(context.Background(), 2026, 12, 25, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.Storage, []string{"MAIN"}) || len(r.Days)+len(r.Hours)+len(r.Spans) != 0 || r.Raw != emptyDay {
		t.Errorf("got %+v", r)
	}
}

func TestSearchQueryString(t *testing.T) {
	c, d := settingsClient(t)
	d.Lock()
	d.Search["year=2026&month=12&day=25"] = "[Storage]\n  MAIN\n[/Storage]\n[Data]\n  7\n[/Data]\n"
	d.Unlock()
	r, err := c.Search(context.Background(), 2026, 12, 25, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.Hours, []int{7}) {
		t.Errorf("hours %v (query string not exact?)", r.Hours)
	}
}

func TestSearchProvisionalDays(t *testing.T) {
	c, d := settingsClient(t)
	d.Lock()
	d.Search["year=2026&month=12"] = "[Storage]\n  MAIN\n[/Storage]\n[Data]\n  25\n[/Data]\n"
	d.Unlock()
	r, err := c.Search(context.Background(), 2026, 12, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.Days, []int{25}) {
		t.Errorf("got %+v", r)
	}
}

func TestSearchProvisionalSpans(t *testing.T) {
	c, d := settingsClient(t)
	d.Lock()
	d.Search["year=2026&month=12&day=25&hour=7"] = "[Data]\n  1,070000,071500\n  2,071500,072000,E\n[/Data]\n"
	d.Unlock()
	r, err := c.Search(context.Background(), 2026, 12, 25, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Spans) != 2 || r.Spans[0].Channel != 1 || r.Spans[0].Event || !r.Spans[1].Event ||
		r.Spans[1].Start.Location() != time.UTC || r.Spans[1].Start.Format("2006-01-02 15:04:05") != "2026-12-25 07:15:00" || r.Spans[1].End.Minute() != 20 {
		t.Errorf("got %+v", r.Spans)
	}
}

func TestSearchNormalizesArgs(t *testing.T) {
	c, d := settingsClient(t)
	d.Lock()
	d.Search["year=2026"] = "[Data]\n  9\n[/Data]\n"
	d.Unlock()
	r, err := c.Search(context.Background(), 2026, 0, 25, 7)
	if err != nil {
		t.Fatalf("%+v %v", r, err)
	}
	if r.Raw != "[Data]\n  9\n[/Data]\n" {
		t.Errorf("query not normalized: %q", r.Raw)
	}
}
