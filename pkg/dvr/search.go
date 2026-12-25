package dvr

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// SearchResult is the parsed /search.cgi response.
type SearchResult struct {
	Storage []string // e.g. ["MAIN"]
	Days    []int    // days with data (month query)
	Hours   []int    // hours with data (day query)
	Spans   []Span   // recorded spans (hour query)
	Raw     string   // full body, kept until the real format is known
}

// Span is one recorded span on a channel.
type Span struct {
	Channel    int
	Start, End time.Time
	Event      bool
}

// Search queries the calendar. A zero value omits that parameter and all later ones.
func (c *Client) Search(ctx context.Context, year, month, day, hour int) (*SearchResult, error) {
	// Once a param is 0, later ones are ignored.
	if month == 0 {
		day, hour = 0, 0
	} else if day == 0 {
		hour = 0
	}
	q := fmt.Sprintf("year=%d", year)
	for _, p := range []struct {
		n string
		v int
	}{{"month", month}, {"day", day}, {"hour", hour}} {
		if p.v == 0 {
			break
		}
		q += fmt.Sprintf("&%s=%d", p.n, p.v)
	}
	resp, err := c.do(ctx, c.http, http.MethodGet, "/search.cgi?"+q, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("dvr: search: status %d", resp.StatusCode)
	}
	return parseSearch(string(b), year, month, day, hour), nil
}

// parseSearch keeps unknown blocks only in Raw.
// FORMAT UNKNOWN until HDD: provisional (Task 13). Extend the [Data] handling below.
func parseSearch(body string, year, month, day, hour int) *SearchResult {
	r := &SearchResult{Raw: body}
	block := ""
	for _, ln := range strings.Split(body, "\n") {
		t := strings.TrimSpace(ln)
		switch {
		case t == "":
		case strings.HasPrefix(t, "[/"):
			block = ""
		case strings.HasPrefix(t, "["):
			block = strings.Trim(t, "[]")
		case strings.HasPrefix(t, "<"):
			block = "" // e.g. <Day> echo block: not data
		case block == "Storage":
			r.Storage = append(r.Storage, t)
		case block == "Data":
			switch {
			case hour != 0 && day != 0:
				if s, ok := parseSpan(t, year, month, day); ok {
					r.Spans = append(r.Spans, s)
				}
			case day != 0:
				if n, err := strconv.Atoi(t); err == nil {
					r.Hours = append(r.Hours, n)
				}
			case month != 0:
				if n, err := strconv.Atoi(t); err == nil {
					r.Days = append(r.Days, n)
				}
			}
		}
	}
	return r
}

func parseSpan(line string, year, month, day int) (Span, bool) {
	f := strings.Split(line, ",")
	if len(f) < 3 {
		return Span{}, false
	}
	ch, err := strconv.Atoi(strings.TrimSpace(f[0]))
	if err != nil {
		return Span{}, false
	}
	base := fmt.Sprintf("%04d%02d%02d", year, month, day)
	st, e1 := time.ParseInLocation("20060102150405", base+strings.TrimSpace(f[1]), time.UTC)
	en, e2 := time.ParseInLocation("20060102150405", base+strings.TrimSpace(f[2]), time.UTC)
	if e1 != nil || e2 != nil {
		return Span{}, false
	}
	return Span{Channel: ch, Start: st, End: en, Event: len(f) > 3 && strings.TrimSpace(f[3]) == "E"}, true
}
