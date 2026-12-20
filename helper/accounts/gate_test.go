package accounts

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestGateCloseWaitsForActiveAndCancelsContext(t *testing.T) {
	g := NewGate()
	ctx, leave, err := g.Enter(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	closed := make(chan struct{})
	go func() {
		g.Close()
		close(closed)
	}()

	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("Close 应取消已进入者的 ctx")
	}
	if !errors.Is(context.Cause(ctx), ErrClosing) {
		t.Fatalf("cause = %v, want ErrClosing", context.Cause(ctx))
	}
	select {
	case <-closed:
		t.Fatal("未调用 leave 前 Close 不应返回")
	case <-time.After(20 * time.Millisecond):
	}

	if _, _, err := g.Enter(context.Background()); !errors.Is(err, ErrClosing) {
		t.Fatalf("关闭中 Enter = %v, want ErrClosing", err)
	}

	leave()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("leave 后 Close 应返回")
	}
	if _, _, err := g.Enter(context.Background()); !errors.Is(err, ErrClosing) {
		t.Fatalf("关闭后 Enter = %v, want ErrClosing", err)
	}
}
