package ingest

import (
	"strconv"
	"strings"
)

// obj is a decoded JSON object with forgiving accessors. Each accessor takes
// one or more keys and uses the first one present, so renamed fields can be
// supported side by side.
type obj map[string]any

func (o obj) get(keys ...string) (any, bool) {
	for _, k := range keys {
		if v, ok := o[k]; ok && v != nil {
			return v, true
		}
	}
	return nil, false
}

func (o obj) str(keys ...string) string {
	v, ok := o.get(keys...)
	if !ok {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	return ""
}

func (o obj) num(keys ...string) float64 {
	v, ok := o.get(keys...)
	if !ok {
		return 0
	}
	switch x := v.(type) {
	case float64:
		return x
	case bool:
		if x {
			return 1
		}
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	}
	return 0
}

func (o obj) int(keys ...string) int     { return int(o.num(keys...)) }
func (o obj) int64(keys ...string) int64 { return int64(o.num(keys...)) }

// bool understands true/false, 1/0 and the client's "Win"/"Fail" strings.
func (o obj) bool(keys ...string) bool {
	v, ok := o.get(keys...)
	if !ok {
		return false
	}
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		s := strings.ToLower(x)
		return s == "win" || s == "true" || s == "1"
	}
	return false
}

func (o obj) obj(keys ...string) obj {
	v, _ := o.get(keys...)
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return obj{}
}

func (o obj) list(keys ...string) []obj {
	v, _ := o.get(keys...)
	arr, _ := v.([]any)
	var out []obj
	for _, x := range arr {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// lists reads an array of arrays of objects, like champion-select actions.
func (o obj) lists(keys ...string) [][]obj {
	v, _ := o.get(keys...)
	arr, _ := v.([]any)
	var out [][]obj
	for _, inner := range arr {
		ia, _ := inner.([]any)
		var group []obj
		for _, x := range ia {
			if m, ok := x.(map[string]any); ok {
				group = append(group, m)
			}
		}
		out = append(out, group)
	}
	return out
}
