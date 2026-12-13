package agybridge

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	defaultCloudCodeUpstream = "https://daily-cloudcode-pa.googleapis.com"
	gzipMinBodyBytes         = 1024
	gzipMaxRatioNum          = 95
	gzipMaxRatioDen          = 100
)

// cloudCodeProxy 是挂在本地回环地址上的透明反向代理，供 agy acp 的 --cloud_code_endpoint 指向。
// 它把未压缩的大请求体按 gzip 压缩后再发往 Cloud Code 上游，高熵或过小载荷及已带 Content-Encoding 的请求原样透传；
// 响应流逐块刷出不缓冲，确保 SSE 与流式输出零延迟。
type cloudCodeProxy struct {
	upstream   string
	ln         net.Listener
	srv        *http.Server
	tr         *http.Transport
	client     *http.Client
	baseCancel context.CancelFunc
	closeOnce  sync.Once
}

func startCloudCodeProxy(upstream string) (*cloudCodeProxy, error) {
	if upstream == "" {
		upstream = defaultCloudCodeUpstream
	}
	upstream = strings.TrimRight(upstream, "/")

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}

	baseCtx, baseCancel := context.WithCancel(context.Background())
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		DisableCompression:    true,
		MaxIdleConns:          16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   20 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	p := &cloudCodeProxy{
		upstream:   upstream,
		ln:         ln,
		tr:         tr,
		client:     &http.Client{Transport: tr},
		baseCancel: baseCancel,
	}
	p.srv = &http.Server{
		Handler:           p,
		ReadHeaderTimeout: 30 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return baseCtx
		},
	}
	go func() {
		_ = p.srv.Serve(ln)
	}()
	return p, nil
}

func (p *cloudCodeProxy) URL() string {
	if p == nil {
		return ""
	}
	return "http://" + p.ln.Addr().String()
}

// Close 立即取消在途上游请求、关闭回环监听并释放空闲连接，可重复调用且允许 nil 接收者。
func (p *cloudCodeProxy) Close() {
	if p == nil {
		return
	}
	p.closeOnce.Do(func() {
		p.baseCancel()
		_ = p.srv.Close()
		p.tr.CloseIdleConnections()
	})
}

func (p *cloudCodeProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rawBody, err := io.ReadAll(r.Body)
	_ = r.Body.Close()
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		http.Error(w, "read request body failed", http.StatusBadRequest)
		return
	}

	sentCE := r.Header.Get("Content-Encoding")
	sendBody := rawBody
	if sentCE == "" && len(rawBody) >= gzipMinBodyBytes {
		if compressed, ok := tryGzipBody(rawBody); ok {
			sendBody = compressed
			sentCE = "gzip"
		}
	}

	reqURI := r.URL.RequestURI()
	if !strings.HasPrefix(reqURI, "/") {
		reqURI = "/" + reqURI
	}
	var bodyReader io.Reader = http.NoBody
	if len(sendBody) > 0 {
		bodyReader = bytes.NewReader(sendBody)
	}
	outReq, err := http.NewRequestWithContext(r.Context(), r.Method, p.upstream+reqURI, bodyReader)
	if err != nil {
		http.Error(w, "build upstream request failed", http.StatusBadGateway)
		return
	}
	copyHeadersWithoutHopByHop(outReq.Header, r.Header, true)
	if sentCE != "" {
		outReq.Header.Set("Content-Encoding", sentCE)
	}
	outReq.ContentLength = int64(len(sendBody))

	resp, err := p.client.Do(outReq)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		http.Error(w, "upstream request failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	copyHeadersWithoutHopByHop(w.Header(), resp.Header, false)
	w.WriteHeader(resp.StatusCode)

	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 32*1024)
	for {
		n, rErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := w.Write(buf[:n]); wErr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if rErr != nil {
			return
		}
	}
}

func tryGzipBody(raw []byte) ([]byte, bool) {
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.DefaultCompression)
	if err != nil {
		return nil, false
	}
	if _, err := gw.Write(raw); err != nil {
		_ = gw.Close()
		return nil, false
	}
	if err := gw.Close(); err != nil {
		return nil, false
	}
	if buf.Len()*gzipMaxRatioDen >= len(raw)*gzipMaxRatioNum {
		return nil, false
	}
	return buf.Bytes(), true
}

func copyHeadersWithoutHopByHop(dst, src http.Header, isRequest bool) {
	extraSkip := connectionHeaderTokens(src)
	for k, vals := range src {
		lower := strings.ToLower(k)
		if isHopByHopHeader(lower) {
			continue
		}
		if _, ok := extraSkip[lower]; ok {
			continue
		}
		if isRequest {
			switch lower {
			case "host", "content-length", "content-encoding":
				continue
			}
		}
		for _, v := range vals {
			dst.Add(k, v)
		}
	}
}

func connectionHeaderTokens(h http.Header) map[string]struct{} {
	vals := h.Values("Connection")
	if len(vals) == 0 {
		return nil
	}
	tokens := make(map[string]struct{}, len(vals))
	for _, v := range vals {
		for part := range strings.SplitSeq(v, ",") {
			if name := strings.ToLower(strings.TrimSpace(part)); name != "" {
				tokens[name] = struct{}{}
			}
		}
	}
	return tokens
}

func isHopByHopHeader(lower string) bool {
	switch lower {
	case "connection",
		"proxy-connection",
		"keep-alive",
		"proxy-authenticate",
		"proxy-authorization",
		"te",
		"trailer",
		"transfer-encoding",
		"upgrade":
		return true
	default:
		return false
	}
}
