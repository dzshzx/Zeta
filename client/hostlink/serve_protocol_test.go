package hostlink

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
)

func pipeProcess(lines ...string) *sshlink.Process {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	errR, errW := io.Pipe()
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, inR)
	}()
	go func() {
		defer close(done)
		for _, l := range lines {
			_, _ = io.WriteString(outW, l+"\n")
		}
		_ = outW.Close()
		_ = errW.Close()
	}()
	return sshlink.NewProcess(inW, outR, errR, func() int {
		<-done
		return 0
	}, func() {
		_ = inW.Close()
		_ = outW.Close()
		_ = errW.Close()
	})
}

func TestServeStopsReconnectingOnProtocolMismatch(t *testing.T) {
	cases := []struct {
		name  string
		lines []string
	}{
		{
			name:  "v8_hello_mismatch_with_retry_initial",
			lines: []string{fmt.Sprintf(`{"type":"zeta_hello","protocol":%d,"hostname":"old"}`, Protocol-1)},
		},
		{
			name:  "v10_hello_mismatch_with_retry_initial",
			lines: []string{fmt.Sprintf(`{"type":"zeta_hello","protocol":%d,"hostname":"new"}`, Protocol+1)},
		},
		{
			name:  "hello_error_with_protocol_mismatch_code",
			lines: []string{fmt.Sprintf(`{"type":"zeta_hello","protocol":0,"code":%q,"error":"协议版本不一致"}`, CodeProtocolMismatch)},
		},
		{
			name:  "hello_empty_error_with_protocol_mismatch_code",
			lines: []string{fmt.Sprintf(`{"type":"zeta_hello","protocol":0,"code":%q,"error":""}`, CodeProtocolMismatch)},
		},
		{
			name: "reply_protocol_mismatch_after_hello",
			lines: []string{
				fmt.Sprintf(`{"type":"zeta_hello","protocol":%d,"hostname":"box"}`, Protocol),
				fmt.Sprintf(`{"type":"zeta_reply","id":1,"ok":false,"code":%q,"error":"协议版本不一致"}`, CodeProtocolMismatch),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var opens atomic.Int32
			problems := make(chan string, 4)
			srv := StartServe(ServeOptions{
				RetryInitial: true,
				Backoff:      func(int) time.Duration { return 5 * time.Millisecond },
				Ping:         time.Hour,
				Open: func(context.Context) (*sshlink.Process, error) {
					opens.Add(1)
					return pipeProcess(tc.lines...), nil
				},
				Message: func(string, []byte) {},
				Problem: func(why string) {
					if why != "" {
						problems <- why
					}
				},
			})
			defer func() { _ = srv.Close() }()

			select {
			case <-srv.loopDone:
			case <-time.After(3 * time.Second):
				t.Fatalf("遇到 protocol_mismatch 后未终止重连（opens=%d）", opens.Load())
			}
			if !srv.Ended() {
				t.Fatal("Serve.Ended() 应为 true")
			}
			if got := opens.Load(); got != 1 {
				t.Fatalf("protocol_mismatch 应立即停连不再重试，实测 Open 次数=%d", got)
			}
			select {
			case why := <-problems:
				if !strings.Contains(why, "协议") {
					t.Fatalf("Problem 原因应提示协议不一致，got=%q", why)
				}
			default:
				t.Fatal("未收到 Problem 回调")
			}
		})
	}
}

func TestServeStopsReconnectingAfterUpgradeToV10(t *testing.T) {
	var opens atomic.Int32
	srv := StartServe(ServeOptions{
		RetryInitial: true,
		Backoff:      func(int) time.Duration { return 5 * time.Millisecond },
		Ping:         time.Hour,
		Open: func(context.Context) (*sshlink.Process, error) {
			n := opens.Add(1)
			if n == 1 {
				// 首次正常连上 v9 后断开（模拟对端升级重启）
				return pipeProcess(fmt.Sprintf(`{"type":"zeta_hello","protocol":%d,"hostname":"box"}`, Protocol)), nil
			}
			// 重连后对端已升级为 v10
			return pipeProcess(fmt.Sprintf(`{"type":"zeta_hello","protocol":%d,"hostname":"box"}`, Protocol+1)), nil
		},
		Message: func(string, []byte) {},
		Problem: func(string) {},
	})
	defer func() { _ = srv.Close() }()

	select {
	case <-srv.loopDone:
	case <-time.After(3 * time.Second):
		t.Fatalf("升级至 v10 后重连未在 protocol_mismatch 处终态停止（opens=%d）", opens.Load())
	}
	if !srv.Ended() || opens.Load() != 2 {
		t.Fatalf("ended=%v opens=%d, want true / 2", srv.Ended(), opens.Load())
	}
}
