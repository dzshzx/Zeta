package harnesscfg

import (
	"context"
	"time"
)

func OverrideDefaultsRetryWaitForTest(fn func(context.Context, time.Duration) bool) func() {
	prev := defaultsRetryWait
	defaultsRetryWait = fn
	return func() { defaultsRetryWait = prev }
}
