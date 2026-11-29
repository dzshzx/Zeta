package hub

import (
	"context"
	"errors"
	"time"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub/chat"
	"github.com/dzshzx/Zeta/hub/chat/items"
	"github.com/egoist/mygo/i18n"
)

// 模型目录查询的跨端共享超时与缓存周期。
const (
	ModelsTimeout = time.Minute
	ModelsTTL     = 5 * time.Minute
	ModelsRetry   = 30 * time.Second
)

// ModelListKey 返回设备与工具对应的模型缓存键，统一规范化 harness。
func ModelListKey(backend, tool string) string {
	return backend + ":" + sessionproto.NormalizeHarness(tool)
}

// ModelCatalogReady 判断一次 ModelCatalog 拉取结果是否可用（无错，或已识别出中转名）。
func ModelCatalogReady(catalog coreapi.ModelCatalog, err error) bool {
	return err == nil || catalog.Relay != ""
}

// ModelCatalogTTL 返回本次模型目录结果的有效期：未就绪或中转未返回模型列表时短间隔重试。
func ModelCatalogTTL(ready bool, catalog coreapi.ModelCatalog) time.Duration {
	if !ready || (catalog.Relay != "" && len(catalog.Models) == 0) {
		return ModelsRetry
	}
	return ModelsTTL
}

// ModelCatalogFresh 判断缓存的模型目录在 now 时刻是否仍在有效期内。
func ModelCatalogFresh(ready bool, catalog coreapi.ModelCatalog, readAt, now time.Time) bool {
	if readAt.IsZero() {
		return false
	}
	return now.Sub(readAt) < ModelCatalogTTL(ready, catalog)
}

// Models 问这台设备上的 Claude Code 有哪些模型（设置里默认模型的下拉用）。阻塞，在后台 goroutine 上调用。
func (r *Remote) Models(ctx context.Context, cwd string) ([]chat.ModelOption, error) {
	return r.ModelsFor(ctx, cwd, sessionproto.HarnessClaude)
}

// ModelsFor 问这台设备上指定 harness（"claude" 或 "agy"）有哪些模型：开一个不发消息的临时对话调 conv.prepare 等清单推来。
func (r *Remote) ModelsFor(ctx context.Context, cwd, harness string) ([]chat.ModelOption, error) {
	conv, err := r.conn.client.Open(ctx, chat.Spec{Cwd: cwd, Harness: sessionproto.NormalizeHarness(harness)})
	if err != nil {
		return nil, err
	}
	defer func() {
		// 等清单的 ctx 可能已经到期，收尾另给时限
		done, cancel := context.WithTimeout(context.WithoutCancel(ctx), chat.OpenTimeout)
		defer cancel()
		_ = conv.End(done)
		_ = conv.Close(done)
	}()
	if err := conv.Prepare(ctx); err != nil {
		return nil, err
	}
	var failed string
	err = conv.Wait(ctx, func(s chat.State, list []items.Item) bool {
		for _, it := range list {
			if it.Kind == items.Notice && it.Code == "noticeStartFailed" {
				failed = it.Said(i18n.Locale())
			}
		}
		return len(s.Models) > 0 || failed != ""
	})
	switch {
	case err != nil:
		return nil, err
	case failed != "":
		return nil, errors.New(failed)
	}
	return conv.State().Models, nil
}
