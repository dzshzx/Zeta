package hub

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/dzshzx/Zeta/hub/locales"
)

// imageData 是核心取来的图（sessions.image、images.file）的内容；空的算没取到。
func imageData(im coreapi.Image, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	if len(im.Data) == 0 {
		return nil, errors.New(locales.HubImageMissing())
	}
	return im.Data, nil
}

// InlineImageLoader 是聊天列表取对话 conv 里实时收到的图的办法：核心推来的条目里它们只有 key（options.image_refs），
// 原文经核心的 conv.image 按对话的 key 取，走取大块数据的连接（见 bulk.go；在后台 goroutine 上调用）。
func (h *Hub) InlineImageLoader(backend string, conv *chat.Conversation) func(key string) ([]byte, error) {
	core := h.bulkCall(backend)
	return func(key string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), imageTimeout)
		defer cancel()
		return imageData(core.ConvImage(ctx, conv.State().Key, key))
	}
}

// maxDownload 是网络图片最大多少（同手机版 ImageStore 的 MAX_DOWNLOAD）。
const maxDownload = 12 << 20

// imageHTTP 是下载网络图片用的客户端。
var imageHTTP = &http.Client{Timeout: imageTimeout}

// LinkedImageLoader 是不带对话回退的回答图片读取办法（用于无对话上下文的调用）；
// 传入对话时用 MarkdownImageLoader，在主机文件被删或移走时自动回退到最近一次 ReadFrom 同路径的工具图。
func (h *Hub) LinkedImageLoader(backend string) func(url string) ([]byte, error) {
	return h.MarkdownImageLoader(backend, nil, "")
}

// MarkdownImageLoader 是聊天列表（主对话或子代理）取回答内 Markdown 图片的办法（在后台 goroutine 上调用）：
// http、https 的网址从本机下载（超过 maxDownload 的不要）；其余是设备 backend 上的路径，经核心的 images.file 读取，
// 读取失败且 conv 非空时，在对话主列表或 subagentID 对应的子代理列表里找最近一次 ReadFrom 同路径的工具图回退。
func (h *Hub) MarkdownImageLoader(backend string, conv *chat.Conversation, subagentID string) func(url string) ([]byte, error) {
	core := h.bulkCall(backend)
	x, _ := h.Host(backend)
	home := x.Home
	return func(url string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), imageTimeout)
		defer cancel()
		if strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://") {
			return download(ctx, url)
		}
		data, err := imageData(core.FileImage(ctx, url))
		if err == nil || conv == nil {
			return data, err
		}
		fb, ok := conv.FindReadImage(url, subagentID, home)
		if !ok {
			return nil, err
		}
		if fbData, fbErr := loadFallbackImage(ctx, core, conv, fb); fbErr == nil {
			return fbData, nil
		}
		return nil, err
	}
}

func loadFallbackImage(ctx context.Context, core *coreapi.Client, conv *chat.Conversation, im items.Image) ([]byte, error) {
	switch im.Kind {
	case items.Inline:
		if im.Data != "" {
			data, err := base64.StdEncoding.DecodeString(im.Data)
			if err != nil || len(data) == 0 {
				return nil, errors.New(locales.HubImageMissing())
			}
			return data, nil
		}
		if im.Key != "" {
			return imageData(core.ConvImage(ctx, conv.State().Key, im.Key))
		}
	case items.Session:
		return imageData(core.SessionImage(ctx, im.File, im.Ref, 0))
	}
	return nil, errors.New(locales.HubImageMissing())
}

// download 下载一张网络图片：要 2xx 的应答，超过 maxDownload 的不要。
func download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "image/*")
	resp, err := imageHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, errors.New(locales.HubImageStatus(resp.Status))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDownload {
		return nil, errors.New(locales.HubImageTooLarge())
	}
	return data, nil
}
