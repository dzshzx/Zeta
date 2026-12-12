package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/dzshzx/Zeta/windows/internal/locales"
)

// ghProxy 是 GitHub 连不上时的中转（地址前面加上它），和 assets/zeta_setup_debian.sh 下载 GitHub 文件的做法一样。
// 它是第三方的：从它取的清单照样要过发版密钥的签名核对，安装包照样核对大小和 sha256（对已核对过的清单）。
const ghProxy = "https://gh-proxy.com/"

// GitHubMirrors 给出一个地址该依次从哪几处取：GitHub 上的先直连，不通再走 gh-proxy；别的地址只有它自己。
func GitHubMirrors(u string) []string {
	if strings.HasPrefix(u, "https://github.com/") {
		return []string{u, ghProxy + u}
	}
	return []string{u}
}

// Client 取更新清单、下载 MSI：每个地址按 Mirrors 给的顺序试，前一个连不上、超时、HTTP 出错或内容不对就换下一个；
// 都不行时返回的错误里每个地址各一句原因，界面照原样显示。零值可用。
type Client struct {
	URL       string                // 清单地址，空时是 LatestURL
	UserAgent string                // 空时是 "Zeta-Desktop"
	HTTP      *http.Client          // 空时是 http.DefaultClient（跟随跳转：GitHub 的下载地址会跳到 objects.githubusercontent.com）
	Mirrors   func(string) []string // 空时是 GitHubMirrors
	Key       ed25519.PublicKey     // 核对清单签名的公钥，空时是内置的发版公钥 releaseKey
}

const stallLimit = 20 * time.Second

var errStalled = errors.New("stalled")

// Manifest 取清单，核对签名后解析。每一处都从同一处取清单和旁边的签名（地址加 .sig）：签名不对就换下一处。
func (c *Client) Manifest(ctx context.Context) (*Manifest, error) {
	src := c.URL
	if src == "" {
		src = LatestURL
	}
	key := c.Key
	if key == nil {
		key = releasePub
	}
	var m *Manifest
	err := c.each(ctx, src, func(ctx context.Context, u string) error {
		data, err := c.read(ctx, u, maxManifestBytes)
		if err != nil {
			return err
		}
		if len(data) > maxManifestBytes {
			return errors.New(locales.UpdateManifestTooLarge(host(u), maxManifestBytes>>10))
		}
		sig, err := c.read(ctx, u+".sig", maxSigBytes)
		if err != nil {
			return err
		}
		if len(sig) > maxSigBytes || !signedBy(key, data, sig) {
			return errors.New(locales.UpdateManifestBadSignature(host(u)))
		}
		if m, err = ParseManifest(data); err != nil {
			return &localized{locales.UpdateFromHost(host(u), err.Error()), err}
		}
		return nil
	})
	return m, err
}

func (c *Client) read(ctx context.Context, u string, limit int) ([]byte, error) {
	var data []byte
	err := c.get(ctx, u, func(body io.Reader) error {
		var err error
		data, err = io.ReadAll(io.LimitReader(body, int64(limit)+1))
		return err
	})
	return data, err
}

// Download 把 p 下载到 dest：先写到旁边的 .part，大小和 sha256 都对上清单才改名成 dest；对不上就删掉，换下一个地址重下。
// progress 报已下载的字节数，在下载的 goroutine 上调。
func (c *Client) Download(ctx context.Context, p Package, dest string, progress func(done int64)) error {
	part := dest + ".part"
	defer os.Remove(part)
	return c.each(ctx, p.URL, func(ctx context.Context, u string) error {
		if err := c.get(ctx, u, func(body io.Reader) error { return save(body, part, p, u, progress) }); err != nil {
			return err
		}
		if err := os.Rename(part, dest); err != nil {
			return saveFailed(err)
		}
		return nil
	})
}

func save(body io.Reader, part string, p Package, u string, progress func(int64)) error {
	f, err := os.Create(part)
	if err != nil {
		return saveFailed(err)
	}
	defer f.Close()
	sum := sha256.New()
	w := &counter{w: io.MultiWriter(f, sum), progress: progress}
	if _, err := io.Copy(w, io.LimitReader(body, p.Size+1)); err != nil {
		if pe := (*fs.PathError)(nil); errors.As(err, &pe) {
			return saveFailed(err)
		}
		return err
	}
	switch {
	case w.n > p.Size:
		return errors.New(locales.UpdateDownloadTooLarge(host(u), int(p.Size)))
	case w.n < p.Size:
		return errors.New(locales.UpdateDownloadTooSmall(host(u), int(w.n), int(p.Size)))
	case hex.EncodeToString(sum.Sum(nil)) != p.SHA256:
		return errors.New(locales.UpdateDownloadBadHash(host(u)))
	}
	return f.Close()
}

func saveFailed(err error) error { return &localized{locales.UpdateSaveFailed(err.Error()), err} }

type localized struct {
	text string
	err  error
}

func (e *localized) Error() string { return e.text }
func (e *localized) Unwrap() error { return e.err }

type counter struct {
	w        io.Writer
	n        int64
	progress func(int64)
}

func (c *counter) Write(b []byte) (int, error) {
	n, err := c.w.Write(b)
	c.n += int64(n)
	if c.progress != nil && n > 0 {
		c.progress(c.n)
	}
	return n, err
}

func (c *Client) each(ctx context.Context, src string, try func(context.Context, string) error) error {
	mirrors := c.Mirrors
	if mirrors == nil {
		mirrors = GitHubMirrors
	}
	var reasons []string
	for _, u := range mirrors(src) {
		err := try(ctx, u)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		reasons = append(reasons, reason(u, err))
	}
	return errors.New(strings.Join(reasons, locales.UpdateReasonSeparator()))
}

func (c *Client) get(ctx context.Context, u string, read func(io.Reader) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := time.AfterFunc(stallLimit, func() { cancel(errStalled) })
	defer timer.Stop()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	ua := c.UserAgent
	if ua == "" {
		ua = "Zeta-Desktop"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Cache-Control", "no-cache")
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return stalled(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(locales.UpdateHTTPStatus(host(u), resp.StatusCode))
	}
	return stalled(ctx, read(&resetReader{r: resp.Body, timer: timer, after: stallLimit}))
}

func stalled(ctx context.Context, err error) error {
	if err != nil && errors.Is(context.Cause(ctx), errStalled) {
		return errStalled
	}
	return err
}

type resetReader struct {
	r     io.Reader
	timer *time.Timer
	after time.Duration
}

func (r *resetReader) Read(b []byte) (int, error) {
	n, err := r.r.Read(b)
	if n > 0 {
		r.timer.Reset(r.after)
	}
	return n, err
}

func reason(u string, err error) string {
	var dns *net.DNSError
	var ne net.Error
	switch {
	case errors.Is(err, errStalled), errors.As(err, &ne) && ne.Timeout():
		return locales.UpdateHostTimeout(host(u))
	case errors.As(err, &dns):
		return locales.UpdateHostNotFound(host(u))
	case isNetwork(err):
		return locales.UpdateHostUnreachable(host(u))
	}
	return err.Error()
}

func isNetwork(err error) bool {
	var ue *url.Error
	var oe *net.OpError
	return errors.As(err, &ue) || errors.As(err, &oe) || errors.Is(err, io.ErrUnexpectedEOF)
}

func host(u string) string {
	if p, err := url.Parse(u); err == nil && p.Host != "" {
		return p.Host
	}
	return u
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}
