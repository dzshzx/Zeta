package claudecfg

import (
	"context"
	"time"
)

// OverrideDefaultsRetryWaitForTest 在单元测试中替换退避等待函数，并返回恢复原函数的清理回调。
func OverrideDefaultsRetryWaitForTest(fn func(context.Context, time.Duration) bool) func() {
	prev := defaultsRetryWait
	defaultsRetryWait = fn
	return func() { defaultsRetryWait = prev }
}
