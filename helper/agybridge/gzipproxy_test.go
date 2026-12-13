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
	"testing"
	"time"

	"github.com/dzshzx/Zeta/helper/bridgekit"
)

func TestCloudCodeProxyCompressesLargeBody(t *testing.T) {
	payload := strings.Repeat(`{"role":"user","text":"antigravity gzip proxy test payload"}`, 64)

	var gotEncoding, gotPath, gotQuery, gotCustom string
	var gotCompressedLen int
	var gotDecoded []byte

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotEncoding = r.Header.Get("Content-Encoding")
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotCustom = r.Header.Get("X-Test-Header")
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
	defer upstream.Close()

	proxy, err := startCloudCodeProxy(upstream.URL)
	if err != nil {
		t.Fatalf("startCloudCodeProxy: %v", err)
	}
	defer proxy.Close()

	req, err := http.NewRequest(http.MethodPost, proxy.URL()+"/v1internal:streamGenerateContent", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Connection", "keep-alive, X-Custom-Hop")
	req.Header.Set("Keep-Alive", "timeout=5")
	req.Header.Set("X-Custom-Hop", "should-not-forward")
	req.Header.Set("X-Real-Header", "forward-me")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)

	if gotSecretHop != "" || gotKeepAlive != "" || gotForward != "forward-me" {
		t.Fatalf("request header filtering mismatch: hop=%q keepAlive=%q forward=%q", gotSecretHop, gotKeepAlive, gotForward)
	}
	if resp.StatusCode != http.StatusTooManyRequests || string(body) != `{"error":"rate limited"}` {
		t.Fatalf("error passthrough mismatch: status=%d body=%q", resp.StatusCode, string(body))
	}
	if resp.Header.Get("X-Resp-Hop") != "" || resp.Header.Get("X-Error-Code") != "E429" {
		t.Fatalf("response header filtering mismatch: hop=%q errCode=%q", resp.Header.Get("X-Resp-Hop"), resp.Header.Get("X-Error-Code"))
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

func TestBridgeStartsAndClosesCloudCodeProxy(t *testing.T) {
	tmpDir := t.TempDir()
	argsFile := filepath.Join(tmpDir, "argv.txt")
	fakeAgy := filepath.Join(tmpDir, "fake-agy.sh")
	script := `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$@" > "` + argsFile + `"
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

	// 发一条 initialize 控制请求并等待桥返回应答，证明 fake agy 已启动并完成握手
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

	raw, err := os.ReadFile(argsFile)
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

	connAfter, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
	if err == nil {
		_ = connAfter.Close()
		t.Fatalf("cloud proxy %s still listening after bridge exited", addr)
	}
}
