// Package spin draws the busy indicator: a spinner that turns while a query
// runs, and the time it has been running.
package spin

import (
	"fmt"
	"time"
)

// Interval is the time between two frames.
const Interval = 80 * time.Millisecond

var frames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Frame is the spinner frame to draw at time t.
func Frame(t time.Time) string {
	return frames[int(t.UnixMilli()/Interval.Milliseconds())%len(frames)]
}

// Elapsed renders a running time: "0.4s", "12.3s", "2m05s".
func Elapsed(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}
