package tun

import (
	"bytes"
	"runtime/pprof"
	"time"

	"faster-net/internal/logx"
)

// traceOff logs how far turning off got, and every goroutine's stack if it takes too long.
func traceOff() (step func(string), done func()) {
	start := time.Now()
	step = func(s string) { logx.Printf("[off] %s after %v\n", s, time.Since(start).Round(time.Millisecond)) }
	t := time.AfterFunc(3*time.Second, func() {
		var b bytes.Buffer
		pprof.Lookup("goroutine").WriteTo(&b, 2)
		logx.Printf("[off] STUCK\n%s\n[off] END OF STACKS\n", b.String())
	})
	return step, func() { t.Stop() }
}
