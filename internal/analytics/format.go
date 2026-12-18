package analytics

import (
	"fmt"
	"strconv"
	"time"
)

func pct(v float64) string { return strconv.Itoa(int(v*100+0.5)) + "%" }
func f1(v float64) string  { return strconv.FormatFloat(v, 'f', 1, 64) }
func itoa(n int) string    { return strconv.Itoa(n) }

// Pct formats a 0..1 ratio as a percentage.
func Pct(v float64) string { return pct(v) }

// Clock formats seconds as m:ss.
func Clock(sec float64) string {
	s := int(sec)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// Ago formats a time as "5m ago", "3h ago", "2d ago".
func Ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}
