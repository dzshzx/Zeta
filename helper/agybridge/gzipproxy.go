package agybridge

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync"
	"time"
)

const (
	defaultCloudCodeUpstream = "https://daily-cloudcode-pa.googleapis.com"
	gzipMinBodyBytes         = 1024
	gzipMaxRatioNum          = 95
	gzipMaxRatioDen          = 100
	maxPreallocBodyBytes     = 64 << 20
	proxyCopyBufSize         = 32 * 1024
)

var (
	gzipWriterPool = sync.Pool{
		New: func() any {
			gw, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
			return gw
		},
	}
	sharedProxyBufPool = &proxyBufferPool{}
)

type proxyBufferPool struct {
	pool sync.Pool
}

func (p *proxyBufferPool) Get() []byte {
	if bp, ok := p.pool.Get().(*[]byte); ok {
		return *bp
	}
	return make([]byte, proxyCopyBufSize)
}

func (p *proxyBufferPool) Put(b []byte) {
	if cap(b) < proxyCopyBufSize {
		return
	}
	b = b[:proxyCopyBufSize]
	p.pool.Put(&b)
}

// releaseReader 在 Close 后立即清空底层 Reader 引用，避免大请求体在 SSE 长流响应期间滞留堆中。
type releaseReader struct {
	r *bytes.Reader
}

func (rr *releaseReader) Read(p []byte) (int, error) {
	if rr.r == nil {
		return 0, io.EOF
	}
	return rr.r.Read(p)
}

func (rr *releaseReader) Close() error {
	rr.r = nil
	return nil
}

// cloudCodeProxy 是挂在本地回环地址上的透明反向代理，供 agy acp 的 --cloud_code_endpoint 指向。
// 它把未压缩的大请求体按 gzip 压缩后再发往 Cloud Code 上游，小包、高熵载荷及已带 Content-Encoding 的请求原样透传；
// 响应流逐块刷出不缓冲，确保 SSE 与流式输出零延迟。
type cloudCodeProxy struct {
	url        string
	srv        *http.Server
	rp         *httputil.ReverseProxy
	tr         *http.Transport
	baseCancel context.CancelFunc
	closeOnce  sync.Once
}

func startCloudCodeProxy(upstream string) (*cloudCodeProxy, error) {
	if upstream == "" {
		upstream = defaultCloudCodeUpstream
	}
	target, err := url.Parse(upstream)
	if err != nil || target.Scheme == "" || target.Host == "" {
		return nil, fmt.Errorf("invalid cloud code upstream %q", upstream)
	}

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
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
		},
		Transport:     tr,
		FlushInterval: -1,
		BufferPool:    sharedProxyBufPool,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil {
				return
			}
			http.Error(w, "upstream request failed: "+err.Error(), http.StatusBadGateway)
		},
	}

	p := &cloudCodeProxy{
		url:        "http://" + ln.Addr().String(),
		rp:         rp,
		tr:         tr,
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
	return p.url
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
	// 已带 Content-Encoding 或已知体积小于阈值时直接流式透传，避免无谓读入内存。
	if r.Header.Get("Content-Encoding") != "" || (r.ContentLength >= 0 && r.ContentLength < gzipMinBodyBytes) {
		p.rp.ServeHTTP(w, r)
		return
	}

	rawBody, err := readBodyWithHint(r)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		http.Error(w, "read request body failed", http.StatusBadRequest)
		return
	}

	sendBody := rawBody
	if len(rawBody) >= gzipMinBodyBytes {
		if compressed, ok := tryGzipBody(rawBody); ok {
			sendBody = compressed
			r.Header.Set("Content-Encoding", "gzip")
		}
	}
	if len(sendBody) == 0 {
		r.Body = http.NoBody
	} else {
		r.Body = &releaseReader{r: bytes.NewReader(sendBody)}
	}
	r.ContentLength = int64(len(sendBody))
	r.TransferEncoding = nil
	r.Header.Del("Content-Length")

	p.rp.ServeHTTP(w, r)
}

func readBodyWithHint(r *http.Request) ([]byte, error) {
	defer func() { _ = r.Body.Close() }()
	if r.ContentLength > 0 && r.ContentLength <= maxPreallocBodyBytes {
		var buf bytes.Buffer
		buf.Grow(int(r.ContentLength) + bytes.MinRead)
		if _, err := buf.ReadFrom(r.Body); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	return io.ReadAll(r.Body)
}

func tryGzipBody(raw []byte) ([]byte, bool) {
	var buf bytes.Buffer
	buf.Grow(max(len(raw)/4, gzipMinBodyBytes))

	gw := gzipWriterPool.Get().(*gzip.Writer)
	gw.Reset(&buf)
	if _, err := gw.Write(raw); err != nil {
		_ = gw.Close()
		return nil, false
	}
	if err := gw.Close(); err != nil {
		return nil, false
	}
	gw.Reset(io.Discard)
	gzipWriterPool.Put(gw)

	if buf.Len()*gzipMaxRatioDen >= len(raw)*gzipMaxRatioNum {
		return nil, false
	}
	return buf.Bytes(), true
}
