package agybridge

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgekit"
)

func TestCloudCodeProxyCompressesLargeBody(t *testing.T) {
	payload := strings.Repeat(`{"role":"user","text":"antigravity gzip proxy test payload"}`, 64)

	var gotEncoding, gotPath, gotQuery, gotCustom, gotExpect string
	var gotCompressedLen int
	var gotDecoded []byte

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotEncoding = r.Header.Get("Content-Encoding")
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotCustom = r.Header.Get("X-Test-Header")
		gotExpect = r.Header.Get("Expect")
		wire, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read upstream body: %v", err)
			return
		}
		gotCompressedLen = len(wire)
		gr, err := gzip.NewReader(bytes.NewReader(wire))
		if err != nil {
			t.Errorf("gzip.NewReader: %v", err)
			return
		}
		defer func() { _ = gr.Close() }()
		gotDecoded, err = io.ReadAll(gr)
		if err != nil {
			t.Errorf("gunzip upstream body: %v", err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Upstream-Echo", "ok")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()

	proxy, err := startCloudCodeProxy(upstream.URL)
	if err != nil {
		t.Fatalf("startCloudCodeProxy: %v", err)
	}
	defer proxy.Close()

	req, err := http.NewRequest(http.MethodPost, proxy.URL()+"/v1internal:streamGenerateContent?alt=sse", strings.NewReader(payload))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Header", "keep-me")
	req.Header.Set("Expect", "100-continue")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("proxy request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if string(respBody) != `{"ok":true}` || resp.Header.Get("X-Upstream-Echo") != "ok" {
		t.Fatalf("unexpected response body=%q header=%q", string(respBody), resp.Header.Get("X-Upstream-Echo"))
	}
	if gotEncoding != "gzip" {
		t.Fatalf("upstream Content-Encoding = %q, want gzip", gotEncoding)
	}
	if gotExpect != "" {
		t.Fatalf("upstream Expect = %q, want empty", gotExpect)
	}
	if gotCompressedLen >= len(payload) {
		t.Fatalf("compressed len %d should be smaller than raw %d", gotCompressedLen, len(payload))
	}
	if string(gotDecoded) != payload {
		t.Fatalf("decoded payload mismatch: got %d bytes, want %d bytes", len(gotDecoded), len(payload))
	}
	if gotPath != "/v1internal:streamGenerateContent" || gotQuery != "alt=sse" || gotCustom != "keep-me" {
		t.Fatalf("forwarded metadata mismatch: path=%q query=%q custom=%q", gotPath, gotQuery, gotCustom)
	}
}

func TestCloudCodeProxySkipsSmallIncompressibleAndPreEncodedBodies(t *testing.T) {
	highEntropy := make([]byte, 4096)
	if _, err := rand.Read(highEntropy); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}

	var preGzip bytes.Buffer
	gw := gzip.NewWriter(&preGzip)
	_, _ = gw.Write([]byte(strings.Repeat("already-compressed-", 100)))
	_ = gw.Close()

	cases := []struct {
		name         string
		body         []byte
		inEncoding   string
		wantEncoding string
	}{
		{
			name:         "small body below threshold",
			body:         []byte(`{"metadata":{"ideType":"ANTIGRAVITY"}}`),
			wantEncoding: "",
		},
		{
			name:         "high entropy body not worth gzip",
			body:         highEntropy,
			wantEncoding: "",
		},
		{
			name:         "already gzip encoded passthrough",
			body:         preGzip.Bytes(),
			inEncoding:   "gzip",
			wantEncoding: "gzip",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotEncoding string
			var gotBody []byte
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotEncoding = r.Header.Get("Content-Encoding")
				gotBody, _ = io.ReadAll(r.Body)
				w.WriteHeader(http.StatusOK)
			}))
			defer upstream.Close()

			proxy, err := startCloudCodeProxy(upstream.URL)
			if err != nil {
				t.Fatalf("startCloudCodeProxy: %v", err)
			}
			defer proxy.Close()

			req, err := http.NewRequest(http.MethodPost, proxy.URL()+"/v1internal:loadCodeAssist", bytes.NewReader(tc.body))
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			if tc.inEncoding != "" {
				req.Header.Set("Content-Encoding", tc.inEncoding)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("do request: %v", err)
			}
			_ = resp.Body.Close()

			if gotEncoding != tc.wantEncoding {
				t.Fatalf("Content-Encoding = %q, want %q", gotEncoding, tc.wantEncoding)
			}
			if !bytes.Equal(gotBody, tc.body) {
				t.Fatalf("body mismatch: got %d bytes, want %d bytes", len(gotBody), len(tc.body))
			}
		})
	}
}

type chunkedBody struct {
	r io.Reader
}

func (c chunkedBody) Read(p []byte) (int, error) { return c.r.Read(p) }

func TestCloudCodeProxyChunkedHeadAndGzipResponsePassthrough(t *testing.T) {
	largeChunked := strings.Repeat("chunked-json-context-line-", 120)

	var gzipRespBuf bytes.Buffer
	gw := gzip.NewWriter(&gzipRespBuf)
	_, _ = gw.Write([]byte(`{"compressed_by_upstream":true}`))
	_ = gw.Close()
	rawGzipResp := gzipRespBuf.Bytes()

	t.Run("chunked large small empty", func(t *testing.T) {
		cases := []struct {
			name     string
			body     string
			wantGzip bool
		}{
			{name: "large chunked", body: largeChunked, wantGzip: true},
			{name: "small chunked", body: `{"small":1}`, wantGzip: false},
			{name: "empty chunked", body: "", wantGzip: false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var gotCE string
				var gotPlain []byte
				var gotTE []string
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					gotCE = r.Header.Get("Content-Encoding")
					gotTE = r.TransferEncoding
					wire, _ := io.ReadAll(r.Body)
					if gotCE == "gzip" {
						gr, err := gzip.NewReader(bytes.NewReader(wire))
						if err != nil {
							t.Errorf("gzip reader: %v", err)
							return
						}
						gotPlain, _ = io.ReadAll(gr)
						_ = gr.Close()
					} else {
						gotPlain = wire
					}
					w.WriteHeader(http.StatusOK)
				}))
				defer upstream.Close()

				proxy, err := startCloudCodeProxy(upstream.URL)
				if err != nil {
					t.Fatalf("startCloudCodeProxy: %v", err)
				}
				defer proxy.Close()

				// 使用不暴露 Len() 的 chunkedBody 迫使 http.Client 发送 ContentLength=-1 的分块请求。
				req, err := http.NewRequest(http.MethodPost, proxy.URL()+"/v1internal:streamGenerateContent", chunkedBody{r: strings.NewReader(tc.body)})
				if err != nil {
					t.Fatalf("new request: %v", err)
				}
				req.ContentLength = -1
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatalf("do request: %v", err)
				}
				_ = resp.Body.Close()

				if tc.wantGzip && gotCE != "gzip" {
					t.Fatalf("got Content-Encoding=%q, want gzip", gotCE)
				}
				if !tc.wantGzip && gotCE != "" {
					t.Fatalf("got Content-Encoding=%q, want empty", gotCE)
				}
				if len(gotTE) != 0 {
					t.Fatalf("expected cleared TransferEncoding, got %v", gotTE)
				}
				if string(gotPlain) != tc.body {
					t.Fatalf("body mismatch: got %d bytes, want %d bytes", len(gotPlain), len(tc.body))
				}
			})
		}
	})

	t.Run("HEAD and upstream gzip response passthrough", func(t *testing.T) {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodHead {
				w.Header().Set("X-Head-OK", "1")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(rawGzipResp)
		}))
		defer upstream.Close()

		proxy, err := startCloudCodeProxy(upstream.URL)
		if err != nil {
			t.Fatalf("startCloudCodeProxy: %v", err)
		}
		defer proxy.Close()

		headReq, _ := http.NewRequest(http.MethodHead, proxy.URL()+"/healthz", nil)
		headResp, err := http.DefaultClient.Do(headReq)
		if err != nil {
			t.Fatalf("HEAD: %v", err)
		}
		_ = headResp.Body.Close()
		if headResp.StatusCode != http.StatusNoContent || headResp.Header.Get("X-Head-OK") != "1" {
			t.Fatalf("HEAD mismatch: status=%d header=%q", headResp.StatusCode, headResp.Header.Get("X-Head-OK"))
		}

		// 关闭测试客户端自动解压，核实代理透传上游 Content-Encoding: gzip 原始字节而非代为解压。
		noAutoDecompClient := &http.Client{Transport: &http.Transport{DisableCompression: true}}
		getReq, _ := http.NewRequest(http.MethodGet, proxy.URL()+"/v1internal:fetchUserInfo", nil)
		getReq.Header.Set("Accept-Encoding", "gzip")
		getResp, err := noAutoDecompClient.Do(getReq)
		if err != nil {
			t.Fatalf("GET: %v", err)
		}
		defer func() { _ = getResp.Body.Close() }()
		wireResp, _ := io.ReadAll(getResp.Body)
		if getResp.Header.Get("Content-Encoding") != "gzip" || !bytes.Equal(wireResp, rawGzipResp) {
			t.Fatalf("upstream gzip response was altered: ce=%q len=%d want=%d", getResp.Header.Get("Content-Encoding"), len(wireResp), len(rawGzipResp))
		}
	})
}

func TestCloudCodeProxyStreamsSSEWithoutBuffering(t *testing.T) {
	releaseSecondChunk := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		_, _ = io.WriteString(w, "data: chunk-1\n\n")
		flusher.Flush()

		select {
		case <-releaseSecondChunk:
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, "data: chunk-2\n\n")
		flusher.Flush()
	}))
	defer upstream.Close()

	proxy, err := startCloudCodeProxy(upstream.URL)
	if err != nil {
		t.Fatalf("startCloudCodeProxy: %v", err)
	}
	defer proxy.Close()

	resp, err := http.Get(proxy.URL() + "/v1internal:streamGenerateContent?alt=sse")
	if err != nil {
		t.Fatalf("GET stream: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	br := bufio.NewReader(resp.Body)
	firstLineCh := make(chan string, 1)
	go func() {
		line, _ := br.ReadString('\n')
		firstLineCh <- line
	}()

	select {
	case line := <-firstLineCh:
		if strings.TrimSpace(line) != "data: chunk-1" {
			t.Fatalf("first chunk = %q, want %q", line, "data: chunk-1")
		}
	case <-time.After(3 * time.Second):
		close(releaseSecondChunk)
		t.Fatal("first SSE chunk was buffered instead of flushed immediately")
	}

	close(releaseSecondChunk)
	rest, err := io.ReadAll(br)
	if err != nil {
		t.Fatalf("read remaining SSE: %v", err)
	}
	if !strings.Contains(string(rest), "data: chunk-2") {
		t.Fatalf("missing second SSE chunk in %q", string(rest))
	}
}

func TestCloudCodeProxyStripsHopByHopAndForwardsErrors(t *testing.T) {
	if _, err := startCloudCodeProxy("://bad-url"); err == nil {
		t.Fatal("expected error for invalid upstream URL")
	}
	if _, err := startCloudCodeProxy("/relative/only"); err == nil {
		t.Fatal("expected error for scheme-less upstream URL")
	}

	var gotSecretHop, gotKeepAlive, gotForward string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSecretHop = r.Header.Get("X-Custom-Hop")
		gotKeepAlive = r.Header.Get("Keep-Alive")
		gotForward = r.Header.Get("X-Real-Header")
		w.Header().Set("Connection", "X-Resp-Hop")
		w.Header().Set("X-Resp-Hop", "drop")
		w.Header().Set("X-Error-Code", "E429")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":"rate limited"}`)
	}))
	upstreamURL := upstream.URL

	proxy, err := startCloudCodeProxy(upstreamURL)
	if err != nil {
		upstream.Close()
		t.Fatalf("startCloudCodeProxy: %v", err)
	}
	defer proxy.Close()

	req, err := http.NewRequest(http.MethodPost, proxy.URL()+"/v1internal:streamGenerateContent", strings.NewReader(`{}`))
	if err != nil {
		upstream.Close()
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Connection", "keep-alive, X-Custom-Hop")
	req.Header.Set("Keep-Alive", "timeout=5")
	req.Header.Set("X-Custom-Hop", "should-not-forward")
	req.Header.Set("X-Real-Header", "forward-me")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		upstream.Close()
		t.Fatalf("do request: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()

	if gotSecretHop != "" || gotKeepAlive != "" || gotForward != "forward-me" {
		upstream.Close()
		t.Fatalf("request header filtering mismatch: hop=%q keepAlive=%q forward=%q", gotSecretHop, gotKeepAlive, gotForward)
	}
	if resp.StatusCode != http.StatusTooManyRequests || string(body) != `{"error":"rate limited"}` {
		upstream.Close()
		t.Fatalf("error passthrough mismatch: status=%d body=%q", resp.StatusCode, string(body))
	}
	if resp.Header.Get("X-Resp-Hop") != "" || resp.Header.Get("X-Error-Code") != "E429" {
		upstream.Close()
		t.Fatalf("response header filtering mismatch: hop=%q errCode=%q", resp.Header.Get("X-Resp-Hop"), resp.Header.Get("X-Error-Code"))
	}

	// 关闭上游后应返回 502 Bad Gateway。
	upstream.Close()
	badResp, err := http.Post(proxy.URL()+"/v1internal:streamGenerateContent", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("request to closed upstream: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadGateway {
		t.Fatalf("closed upstream status = %d, want 502", badResp.StatusCode)
	}
}

func TestCloudCodeProxyReleaseReaderConcurrentEarlyReject(t *testing.T) {
	// 单元直接压测 releaseReader 并发 Read 与 Close，以及经过真实反向代理时上游提前返回 413 断连。
	rr := newReleaseReader(bytes.Repeat([]byte("a"), 256*1024))
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		buf := make([]byte, 64)
		for {
			if _, err := rr.Read(buf); err != nil {
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		_ = rr.Close()
	}()
	wg.Wait()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 不读完请求体即提前返回 413 并结束处理，触发 Transport 写入协程与 ReverseProxy defer Close 的并发窗口。
		w.Header().Set("Connection", "close")
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_, _ = io.WriteString(w, `{"error":"too large"}`)
	}))
	defer upstream.Close()

	proxy, err := startCloudCodeProxy(upstream.URL)
	if err != nil {
		t.Fatalf("startCloudCodeProxy: %v", err)
	}
	defer proxy.Close()

	bigPayload := bytes.Repeat([]byte("0123456789abcdef"), 128*1024)
	for range 5 {
		resp, err := http.Post(proxy.URL()+"/v1internal:streamGenerateContent", "application/json", bytes.NewReader(bigPayload))
		if err != nil {
			continue
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}
}

func TestCloudCodeProxyCloseCancelsInFlightUpstream(t *testing.T) {
	var nilProxy *cloudCodeProxy
	nilProxy.Close() // 允许 nil 接收者安全调用

	upstreamEntered := make(chan struct{})
	upstreamCanceled := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(upstreamEntered)
		<-r.Context().Done()
		close(upstreamCanceled)
	}))
	defer upstream.Close()

	proxy, err := startCloudCodeProxy(upstream.URL)
	if err != nil {
		t.Fatalf("startCloudCodeProxy: %v", err)
	}

	reqDone := make(chan struct{})
	go func() {
		defer close(reqDone)
		resp, err := http.Get(proxy.URL() + "/v1internal:streamGenerateContent")
		if err == nil {
			_ = resp.Body.Close()
		}
	}()

	select {
	case <-upstreamEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("upstream did not receive request in time")
	}

	proxy.Close()
	proxy.Close() // 幂等

	select {
	case <-upstreamCanceled:
	case <-time.After(3 * time.Second):
		t.Fatal("upstream context was not canceled after proxy.Close()")
	}
	select {
	case <-reqDone:
	case <-time.After(3 * time.Second):
		t.Fatal("in-flight proxy request did not return after proxy.Close()")
	}
}

func TestMergeNoProxyList(t *testing.T) {
	if got := mergeNoProxyList("", "127.0.0.1", "localhost"); got != "127.0.0.1,localhost" {
		t.Fatalf("empty merge = %q", got)
	}
	if got := mergeNoProxyList("corp.local, LOCALHOST ", "127.0.0.1", "localhost"); got != "corp.local,LOCALHOST,127.0.0.1" {
		t.Fatalf("existing merge = %q", got)
	}
}

func TestBridgeStartsAndClosesCloudCodeProxy(t *testing.T) {
	t.Setenv("NO_PROXY", "corp.internal")
	t.Setenv("no_proxy", "corp.internal")

	tmpDir := t.TempDir()
	fakeAgy := filepath.Join(tmpDir, "fake-agy.sh")
	script := `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$@" > argv.txt
printf 'NO_PROXY=%s\nno_proxy=%s\n' "${NO_PROXY:-}" "${no_proxy:-}" > env.txt
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  if [[ "$line" == *'"method":"initialize"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentInfo":{"name":"fake","version":"1.5.30"}}}\n' "$id"
  elif [[ "$line" == *'"method":"session/new"'* ]]; then
    printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"11111111-2222-3333-4444-555555555555","configOptions":[]}}\n' "$id"
  fi
done
`
	if err := os.WriteFile(fakeAgy, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake agy: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	defer func() {
		_ = inW.Close()
		_ = inR.Close()
		_ = outR.Close()
	}()
	done := make(chan int, 1)
	go func() {
		done <- RunWithOptions(ctx, RunOptions{
			Options: bridgekit.Options{
				Home: tmpDir,
				Cwd:  tmpDir,
			},
			AgyBin: fakeAgy,
		}, inR, outW, io.Discard)
		_ = outW.Close()
	}()

	_, _ = io.WriteString(inW, `{"type":"control_request","request_id":"i1","request":{"subtype":"initialize"}}`+"\n")
	initDone := make(chan struct{})
	go func() {
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			if strings.Contains(sc.Text(), `"request_id":"i1"`) {
				close(initDone)
				break
			}
		}
		_, _ = io.Copy(io.Discard, outR)
	}()
	select {
	case <-initDone:
	case <-time.After(5 * time.Second):
		t.Fatal("bridge did not reply to initialize")
	}

	raw, err := os.ReadFile(filepath.Join(tmpDir, "argv.txt"))
	if err != nil {
		t.Fatalf("read argv file: %v", err)
	}
	argvLines := strings.Split(strings.TrimSpace(string(raw)), "\n")

	var sawDisableTelemetry bool
	var endpoint string
	for _, a := range argvLines {
		if a == "--disable-telemetry" {
			sawDisableTelemetry = true
		}
		if v, ok := strings.CutPrefix(a, "--cloud_code_endpoint="); ok {
			endpoint = v
		}
	}
	if !sawDisableTelemetry {
		t.Fatalf("missing --disable-telemetry in argv: %v", argvLines)
	}
	addr, ok := strings.CutPrefix(endpoint, "http://")
	if !ok || !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Fatalf("unexpected --cloud_code_endpoint=%q (argv=%v)", endpoint, argvLines)
	}

	envRaw, err := os.ReadFile(filepath.Join(tmpDir, "env.txt"))
	if err != nil {
		t.Fatalf("read env file: %v", err)
	}
	if !strings.Contains(string(envRaw), "NO_PROXY=corp.internal,127.0.0.1,localhost") ||
		!strings.Contains(string(envRaw), "no_proxy=corp.internal,127.0.0.1,localhost") {
		t.Fatalf("loopback NO_PROXY not merged into child env: %q", string(envRaw))
	}

	// 运行期间回环端口可连
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatalf("cloud proxy %s not reachable while bridge running: %v", addr, err)
	}
	_ = conn.Close()

	// 关闭后回环端口应随桥一起释放
	cancel()
	_ = inW.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("RunWithOptions did not exit after cancel")
	}

	assertAddrClosed(t, addr)
}

func TestCloudCodeProxyClosesOnStartupAndCrashFailures(t *testing.T) {
	t.Run("startACP missing binary", func(t *testing.T) {
		tmp := t.TempDir()
		_, err := startACP(acpStartConfig{
			Bin:            filepath.Join(tmp, "does-not-exist"),
			Home:           tmp,
			Cwd:            tmp,
			CloudCodeProxy: true,
			Stderr:         io.Discard,
		})
		if err == nil {
			t.Fatal("expected startACP error for missing binary")
		}
	})

	t.Run("initialize version too old closes proxy", func(t *testing.T) {
		tmp := t.TempDir()
		fakeAgy := filepath.Join(tmp, "old-agy.sh")
		script := `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$@" > argv.txt
while IFS= read -r line; do
  if [[ "$line" == *'"method":"initialize"'* ]]; then
    id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
    printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentInfo":{"name":"fake","version":"1.0.0"}}}\n' "$id"
  fi
done
`
		if err := os.WriteFile(fakeAgy, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		inR, inW := io.Pipe()
		defer func() {
			_ = inW.Close()
			_ = inR.Close()
		}()
		code := RunWithOptions(context.Background(), RunOptions{
			Options: bridgekit.Options{Home: tmp, Cwd: tmp},
			AgyBin:  fakeAgy,
		}, inR, io.Discard, io.Discard)
		if code == 0 {
			t.Fatal("expected non-zero exit when initialize rejects old agy version")
		}
		assertAddrClosed(t, extractEndpointAddr(t, filepath.Join(tmp, "argv.txt")))
	})

	t.Run("child crash mid-session closes proxy", func(t *testing.T) {
		tmp := t.TempDir()
		fakeAgy := filepath.Join(tmp, "crash-agy.sh")
		script := `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$@" > argv.txt
while IFS= read -r line; do
  if [[ "$line" == *'"method":"initialize"'* ]]; then
    id=$(printf '%s' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
    printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentInfo":{"name":"fake","version":"1.5.30"}}}\n' "$id"
    exit 42
  fi
done
`
		if err := os.WriteFile(fakeAgy, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		inR, inW := io.Pipe()
		defer func() {
			_ = inW.Close()
			_ = inR.Close()
		}()
		code := RunWithOptions(context.Background(), RunOptions{
			Options: bridgekit.Options{Home: tmp, Cwd: tmp},
			AgyBin:  fakeAgy,
		}, inR, io.Discard, io.Discard)
		if code == 0 {
			t.Fatal("expected non-zero exit after child crash")
		}
		assertAddrClosed(t, extractEndpointAddr(t, filepath.Join(tmp, "argv.txt")))
	})
}

func extractEndpointAddr(t *testing.T, argvPath string) string {
	t.Helper()
	raw, err := os.ReadFile(argvPath)
	if err != nil {
		t.Fatalf("read %s: %v", argvPath, err)
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
		if v, ok := strings.CutPrefix(line, "--cloud_code_endpoint=http://"); ok {
			return v
		}
	}
	t.Fatalf("missing --cloud_code_endpoint in %q", string(raw))
	return ""
}

func assertAddrClosed(t *testing.T, addr string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		t.Fatalf("cloud proxy %s still listening after shutdown", addr)
	}
}
