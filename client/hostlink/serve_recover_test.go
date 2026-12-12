package hostlink

import (
	"context"
	"encoding/json"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
)

func TestServeRecoversFromCallbackPanics(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	errR, errW := io.Pipe()
	done := make(chan struct{})

	var handled atomic.Int32
	secondReceived := make(chan string, 1)

	srv := StartServe(ServeOptions{
		Open: func(context.Context) (*sshlink.Process, error) {
			return sshlink.NewProcess(inW, outR, errR, func() int {
				<-done
				return 0
			}, func() {
				_ = inW.Close()
				_ = outW.Close()
				_ = errW.Close()
				select {
				case <-done:
				default:
					close(done)
				}
			}), nil
		},
		Ping: time.Hour,
		Message: func(kind string, _ []byte) {
			if handled.Add(1) == 1 {
				panic("message callback boom")
			}
			secondReceived <- kind
		},
		Problem: func(string) {},
	})
	defer func() { _ = srv.Close() }()

	// 消费客户端写来的 core.client，同时回复一条后续 Call
	go func() {
		dec := json.NewDecoder(inR)
		for {
			var req struct {
				ID     int64  `json:"id"`
				Method string `json:"method"`
			}
			if err := dec.Decode(&req); err != nil {
				return
			}
			if req.Method == "ping_test" {
				line, _ := json.Marshal(map[string]any{"type": "zeta_reply", "id": req.ID, "ok": true, "result": map[string]bool{"ok": true}})
				_, _ = outW.Write(append(line, '\n'))
			}
		}
	}()

	_, _ = outW.Write([]byte(`{"type":"zeta_hello","protocol":2,"hostname":"box"}` + "\n"))
	_, _ = outW.Write([]byte(`{"type":"boom_event"}` + "\n"))
	_, _ = outW.Write([]byte(`{"type":"second_event"}` + "\n"))

	select {
	case kind := <-secondReceived:
		if kind != "second_event" {
			t.Fatalf("got kind %q, want second_event", kind)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not survive callback panic")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, err := srv.Call(ctx, "ping_test", nil)
	if err != nil {
		t.Fatalf("Call after callback panic failed: %v", err)
	}
	if string(raw) != `{"ok":true}` {
		t.Fatalf("unexpected Call result: %s", raw)
	}
}
