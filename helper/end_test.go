package main

import (
	"testing"
	"time"
)

func exited(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	case <-time.After(30 * time.Second): // 只防卡死：一退出就返回
		return false
	}
}

func TestEndWithNothingToEndReportsZero(t *testing.T) {
	e := testEnv(t)
	if ended, err := e.EndElsewhere("dddddddd-1111-4222-8333-444444444444"); ended != 0 || err != nil {
		t.Fatalf("ended %d, want 0", ended)
	}
}
