package dvr

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Range is a numeric limit published in a menu's <system> block.
type Range struct{ Min, Max, Step int }

// Menu is a parsed menu_*_t response.
type Menu struct {
	Section string
	Options map[string][]string // leaf name -> allowed values, from [key]...[/key]
	Ranges  map[string]Range    // name -> from min_X/max_X/step_X in <system>
	Values  map[string]string   // dotted path -> value
	Order   []string            // dotted paths in document order
}

// ParseMenu parses the text of a menu_<section>_t response.
func ParseMenu(section, text string) (*Menu, error) {
	m := &Menu{
		Section: section,
		Options: map[string][]string{},
		Ranges:  map[string]Range{},
		Values:  map[string]string{},
	}
	var path []string
	var optKey string // non-empty while inside [key]...[/key]
	type partial struct{ min, max, step int }
	parts := map[string]*partial{}

	for n, raw := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if optKey != "" {
			if line == "[/"+optKey+"]" {
				optKey = ""
			} else {
				m.Options[optKey] = append(m.Options[optKey], line)
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "[/"):
			return nil, fmt.Errorf("menu %s line %d: unexpected %s", section, n+1, line)
		case strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]"):
			optKey = line[1 : len(line)-1]
			m.Options[optKey] = nil
		case strings.HasPrefix(line, "</") && strings.HasSuffix(line, ">"):
			if len(path) == 0 || path[len(path)-1] != line[2:len(line)-1] {
				return nil, fmt.Errorf("menu %s line %d: unbalanced %s", section, n+1, line)
			}
			path = path[:len(path)-1]
		case strings.HasPrefix(line, "<") && strings.HasSuffix(line, ">"):
			path = append(path, line[1:len(line)-1])
		default:
			key, val, ok := strings.Cut(line, ": ")
			if !ok {
				key, val, ok = strings.Cut(line, ":") // "key:" with empty value
				if !ok {
					continue
				}
			}
			val = strings.TrimSpace(val)
			if len(path) == 1 && path[0] == "system" {
				if kind, name, ok := rangeKey(key); ok {
					p := parts[name]
					if p == nil {
						p = &partial{}
						parts[name] = p
					}
					v, _ := strconv.Atoi(val)
					switch kind {
					case "min":
						p.min = v
					case "max":
						p.max = v
					case "step":
						p.step = v
					}
				}
			}
			full := strings.Join(append(append([]string{}, path...), key), ".")
			if _, dup := m.Values[full]; !dup {
				m.Order = append(m.Order, full)
			}
			m.Values[full] = val
		}
	}
	if optKey != "" {
		return nil, fmt.Errorf("menu %s: unterminated [%s]", section, optKey)
	}
	if len(path) != 0 {
		return nil, fmt.Errorf("menu %s: unclosed <%s>", section, path[len(path)-1])
	}
	for name, p := range parts {
		m.Ranges[name] = Range{p.min, p.max, p.step}
	}
	return m, nil
}

func rangeKey(k string) (kind, name string, ok bool) {
	for _, p := range []string{"min", "max", "step"} {
		if strings.HasPrefix(k, p+"_") {
			return p, k[len(p)+1:], true
		}
	}
	return "", "", false
}

// Leaf returns the last dotted segment of path.
func (m *Menu) Leaf(path string) string {
	if i := strings.LastIndexByte(path, '.'); i >= 0 {
		return path[i+1:]
	}
	return path
}

// RangeFor returns the range whose name is the longest prefix of path's leaf,
// e.g. "post_record" for "general.post_record_time".
func (m *Menu) RangeFor(path string) (Range, bool) {
	leaf := m.Leaf(path)
	best, found := "", false
	for name := range m.Ranges {
		if strings.HasPrefix(leaf, name) && (!found || len(name) > len(best)) {
			best, found = name, true
		}
	}
	if !found {
		return Range{}, false
	}
	return m.Ranges[best], true
}

// EncodeStore renders changes as a sorted, url-encoded form body.
func EncodeStore(changes map[string]string) string {
	keys := make([]string, 0, len(changes))
	for k := range changes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = url.QueryEscape(k) + "=" + url.QueryEscape(changes[k])
	}
	return strings.Join(parts, "&")
}
