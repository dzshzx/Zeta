package hostlink

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/klauspost/compress/zstd"
)

func TestServeZstdClientHandshakeAndImmediateFlush(t *testing.T) {
	t.Run("negotiates_zstd_handles_buffered_boundary_and_immediate_flush", func(t *testing.T) {
		inR, inW := io.Pipe()
		outR, outW := io.Pipe()

		var (
			mu          sync.Mutex
			msgs        []string
			introCount  int
			introSawZst bool
		)
		msgCh := make(chan string, 32)
		connectedCh := make(chan struct{}, 1)

		go func() {
			defer outW.Close()
			br := bufio.NewReader(inR)

			// 1. 发 zeta_hello（声明支持 zstd）
			_, _ = fmt.Fprintf(outW, `{"type":"zeta_hello","protocol":%d,"hostname":"zstd-box","compress":["zstd"]}`+"\n", Protocol)

			// 2. 读客户端发来的 core.client，校验带了 compress:"zstd"
			line, err := br.ReadBytes('\n')
			if err != nil {
				return
			}
			var intro map[string]any
			_ = json.Unmarshal(line, &intro)
			mu.Lock()
			if intro["method"] == "core.client" {
				introCount++
				introSawZst = intro["compress"] == "zstd"
			}
			mu.Unlock()

			// 3. 在同一次写入中连发 zeta_stream 标记 + 首批 zstd 压缩帧，测试 bufio.Reader 预读边界零丢字节！
			//    使用 switchWriter 保持同一条连续的 zstd 帧，再把后续流切换到 outW。
			var burst bytes.Buffer
			burst.WriteString(`{"type":"zeta_stream","compress":"zstd"}` + "\n")
			sw := &switchWriter{w: &burst}
			zw, err := zstd.NewWriter(sw,
				zstd.WithEncoderLevel(zstd.SpeedFastest),
				zstd.WithWindowSize(128<<10),
				zstd.WithEncoderConcurrency(1),
			)
			if err != nil {
				return
			}
			defer zw.Close()
			_, _ = io.WriteString(zw, fmt.Sprintf(`{"type":"zeta_reply","id":%v,"ok":true}`+"\n", intro["id"]))
			_, _ = io.WriteString(zw, `{"type":"conv.state","conv":"w1","full":true,"title":"压缩会话"}`+"\n")
			_ = zw.Flush()
			_, _ = outW.Write(burst.Bytes())
			sw.set(outW)

			for {
				reqLine, err := br.ReadBytes('\n')
				if err != nil {
					return
				}
				var req struct {
					ID     json.RawMessage `json:"id"`
					Method string          `json:"method"`
				}
				if json.Unmarshal(reqLine, &req) != nil {
					continue
				}
				switch req.Method {
				case "core.client":
					mu.Lock()
					introCount++
					mu.Unlock()
					_, _ = fmt.Fprintf(zw, `{"type":"zeta_reply","id":%s,"ok":true}`+"\n", string(req.ID))
					_ = zw.Flush()
				case "echo_large":
					large := strings.Repeat("L", 128*1024)
					_, _ = fmt.Fprintf(zw, `{"type":"conv.items","conv":"w1","full":true,"items":[{"text":%q}]}`+"\n", large)
					_, _ = fmt.Fprintf(zw, `{"type":"zeta_reply","id":%s,"ok":true,"result":{"bytes":%d}}`+"\n", string(req.ID), len(large))
					_ = zw.Flush()
				case "stream_delta":
					_, _ = io.WriteString(zw, `{"type":"conv.items","conv":"w1","at":0,"remove":0,"append":{"id":"a1","text":"即时到达"}}`+"\n")
					_ = zw.Flush()
					_, _ = fmt.Fprintf(zw, `{"type":"zeta_reply","id":%s,"ok":true}`+"\n", string(req.ID))
					_ = zw.Flush()
				default:
					_, _ = fmt.Fprintf(zw, `{"type":"zeta_reply","id":%s,"ok":true}`+"\n", string(req.ID))
					_ = zw.Flush()
				}
			}
		}()

		var opened atomic.Bool
		s := StartServe(ServeOptions{
			Open: func(context.Context) (*sshlink.Process, error) {
				if !opened.CompareAndSwap(false, true) {
					return nil, io.EOF
				}
				return sshlink.NewProcess(inW, outR, io.NopCloser(strings.NewReader("")), func() int { return 0 }, func() {
					_ = inW.Close()
					_ = outR.Close()
				}), nil
			},
			Device: "test-client",
			Message: func(kind string, line []byte) {
				cp := string(line)
				mu.Lock()
				msgs = append(msgs, cp)
				mu.Unlock()
				msgCh <- cp
			},
			Problem: func(why string) {
				if why == "" {
					select {
					case connectedCh <- struct{}{}:
					default:
					}
				}
			},
		})
		defer s.Close()

		select {
		case <-connectedCh:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for connect")
		}

		// 首帧 conv.state 在 zeta_stream 后必须无丢字节立即解出。
		select {
		case m := <-msgCh:
			if !strings.Contains(m, `"压缩会话"`) {
				t.Fatalf("unexpected first message: %s", m)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for first decompressed conv.state")
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		// 中途调用 Introduce() 再报一次 core.client
		s.Introduce()

		// 单帧即时到达测试（无 EOF、未填满 64KiB 读缓冲）
		if _, err := s.Call(ctx, "stream_delta", nil); err != nil {
			t.Fatalf("stream_delta Call: %v", err)
		}
		select {
		case m := <-msgCh:
			if !strings.Contains(m, `"即时到达"`) {
				t.Fatalf("unexpected delta message: %s", m)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("single-frame delta did not arrive immediately")
		}

		// 跨 64KiB readServeLine 缓冲区的大帧（128KiB）解压测试
		res, err := s.Call(ctx, "echo_large", nil)
		if err != nil || !strings.Contains(string(res), `131072`) {
			t.Fatalf("echo_large: res=%s err=%v", string(res), err)
		}
		select {
		case m := <-msgCh:
			if len(m) < 128*1024 {
				t.Fatalf("large decompressed line truncated: len=%d", len(m))
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for large message")
		}

		mu.Lock()
		defer mu.Unlock()
		if !introSawZst || introCount < 2 {
			t.Fatalf("introSawZst=%v introCount=%d (want true, >=2)", introSawZst, introCount)
		}
	})

	t.Run("disable_compress_skips_zstd_negotiation", func(t *testing.T) {
		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		introCh := make(chan map[string]any, 1)

		go func() {
			defer outW.Close()
			br := bufio.NewReader(inR)
			_, _ = fmt.Fprintf(outW, `{"type":"zeta_hello","protocol":%d,"hostname":"plain-box","compress":["zstd"]}`+"\n", Protocol)
			line, err := br.ReadBytes('\n')
			if err != nil {
				return
			}
			var intro map[string]any
			_ = json.Unmarshal(line, &intro)
			introCh <- intro
			_, _ = fmt.Fprintf(outW, `{"type":"zeta_reply","id":%v,"ok":true}`+"\n", intro["id"])
			for {
				if _, err := br.ReadBytes('\n'); err != nil {
					return
				}
			}
		}()

		var opened atomic.Bool
		s := StartServe(ServeOptions{
			DisableCompress: true,
			Open: func(context.Context) (*sshlink.Process, error) {
				if !opened.CompareAndSwap(false, true) {
					return nil, io.EOF
				}
				return sshlink.NewProcess(inW, outR, io.NopCloser(strings.NewReader("")), func() int { return 0 }, func() {
					_ = inW.Close()
					_ = outR.Close()
				}), nil
			},
			Message: func(string, []byte) {},
			Problem: func(string) {},
		})
		defer s.Close()

		select {
		case intro := <-introCh:
			if _, has := intro["compress"]; has {
				t.Fatalf("DisableCompress=true must not send compress in core.client: %v", intro)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for core.client")
		}
	})
}

type switchWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *switchWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	w := s.w
	s.mu.Unlock()
	return w.Write(p)
}

func (s *switchWriter) set(w io.Writer) {
	s.mu.Lock()
	s.w = w
	s.mu.Unlock()
}
