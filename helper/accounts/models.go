package accounts

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// RelayModel 是中转或模型目录报的一个模型。
type RelayModel = sessionproto.RelayModel

// ModelCatalog 是生效中转的名称、默认模型和上游模型列表。没有生效中转时三个字段都为空；中转没设默认模型时 Model 为空，
// 由调用方填上继承的用户级默认值。
type ModelCatalog = sessionproto.ModelCatalog

// ModelsQuery 是拉模型列表的参数：编辑页里还没保存的地址、密钥；Key 为空时用已保存的中转 Name 的密钥文件。
type ModelsQuery struct {
	Name    string
	BaseURL string
	Key     string
}

// FilterReflectedModels 过滤掉 ID 或 DisplayName 回显了任意非空密钥的模型条目。
func FilterReflectedModels(models []RelayModel, secrets ...string) []RelayModel {
	out := make([]RelayModel, 0, len(models))
	for _, m := range models {
		reflected := false
		for _, secret := range secrets {
			if secret != "" && (strings.Contains(m.ID, secret) || strings.Contains(m.DisplayName, secret)) {
				reflected = true
				break
			}
		}
		if !reflected {
			out = append(out, m)
		}
	}
	return out
}

const (
	modelsLimit   = 4 << 20
	modelsTimeout = 20 * time.Second
)

// modelsClient 是拉模型列表用的 HTTP 客户端：代理照环境变量，跨源的重定向不跟。
var modelsClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		first := via[0].URL
		if req.URL.Scheme != first.Scheme || req.URL.Host != first.Host {
			return locales.Err("errModelsRedirect", "host", req.URL.Host)
		}
		if len(via) >= 5 {
			return locales.Err("errModelsRedirect", "host", req.URL.Host)
		}
		return nil
	},
}

// ReadKeyFile 安全读取中转密钥文件：非阻塞打开普通文件，限制 64 KiB，读不到或为空时返回 errModelsNoKey。
func ReadKeyFile(path string) (string, error) {
	// 自动拉取时可能持有锁：不能让特殊文件或过大的文件挡住其他配置操作。
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", locales.Err("errModelsNoKey")
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", locales.Err("errModelsNoKey")
	}
	const keyLimit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(f, keyLimit+1))
	key := strings.TrimSpace(string(data))
	if err != nil || len(data) > keyLimit || key == "" {
		return "", locales.Err("errModelsNoKey")
	}
	return key, nil
}

// FetchModelsJSON 安全地以 GET 请求中转模型列表接口：20s 超时、4MB 响应限流、禁止跨源重定向并统一映射错误。
func FetchModelsJSON(ctx context.Context, endpoint string, headers map[string]string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, modelsTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, locales.Err("errRelayURL")
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := modelsClient.Do(req)
	if err != nil {
		return nil, requestError(ctx, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, modelsLimit+1))
	if err != nil {
		return nil, requestError(ctx, err)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, locales.Err("errModelsAuth", "status", strconv.Itoa(resp.StatusCode))
	case resp.StatusCode == http.StatusNotFound:
		return nil, locales.Err("errModelsNotFound")
	case resp.StatusCode/100 != 2:
		return nil, locales.Err("errModelsStatus", "status", strconv.Itoa(resp.StatusCode))
	case len(body) > modelsLimit:
		return nil, locales.Err("errModelsTooLarge")
	}
	return body, nil
}

// requestError 把请求没成的原因说成一句：超时、连不上。Go 的出错里有地址，没有请求头，所以不会带出密钥。
func requestError(ctx context.Context, err error) error {
	var said *locales.Error
	var netErr net.Error
	switch {
	case errors.As(err, &said):
		return said
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return locales.Err("errModelsTimeout")
	}
	return locales.Err("errModelsNetwork", "detail", err.Error())
}
