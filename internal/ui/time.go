package ui

import (
	"strconv"
	"time"
)

// itoa is a tiny shorthand to keep call sites concise.
func itoa(i int) string { return strconv.Itoa(i) }

// nowPlus returns time.Now + s seconds.
func nowPlus(s int) time.Time {
	return time.Now().Add(time.Duration(s) * time.Second)
}

// since renders a compact relative time string:
//
//	just now · 5m ago · 2h ago · 3d ago · 5w ago · 4mo ago · 2y ago
//
// We never switch to absolute dates — it's harder to compare a row
// that says "2025-12-23" with one that says "5m ago" at a glance.
func since(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := time.Since(t)
	if d < 0 {
		// clock skew between us and Azure DevOps — treat as "just now"
		d = 0
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return formatInt(int(d/time.Minute)) + "m ago"
	case d < 24*time.Hour:
		return formatInt(int(d/time.Hour)) + "h ago"
	case d < 14*24*time.Hour:
		return formatInt(int(d/(24*time.Hour))) + "d ago"
	case d < 60*24*time.Hour:
		return formatInt(int(d/(7*24*time.Hour))) + "w ago"
	case d < 365*24*time.Hour:
		return formatInt(int(d/(30*24*time.Hour))) + "mo ago"
	default:
		return formatInt(int(d/(365*24*time.Hour))) + "y ago"
	}
}

// duration renders elapsed time between start and finish.
// If finish is zero, falls back to since(start).
func duration(start, finish time.Time) string {
	if start.IsZero() {
		return "—"
	}
	if finish.IsZero() {
		return formatDur(time.Since(start)) + " (running)"
	}
	return formatDur(finish.Sub(start))
}

func formatDur(d time.Duration) string {
	if d < time.Second {
		return "<1s"
	}
	if d < time.Minute {
		return formatInt(int(d/time.Second)) + "s"
	}
	if d < time.Hour {
		m := int(d / time.Minute)
		s := int((d % time.Minute) / time.Second)
		return formatInt(m) + "m" + formatInt(s) + "s"
	}
	h := int(d / time.Hour)
	m := int((d % time.Hour) / time.Minute)
	return formatInt(h) + "h" + formatInt(m) + "m"
}

func formatInt(i int) string {
	if i < 0 {
		i = 0
	}
	const digits = "0123456789"
	if i == 0 {
		return "0"
	}
	var buf [20]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = digits[i%10]
		i /= 10
	}
	return string(buf[pos:])
}
