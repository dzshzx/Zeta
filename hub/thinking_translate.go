package hub

import (
	"context"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

const thinkingTranslateTimeout = sessionproto.ThinkingTranslateTimeout

// ThinkingTranslateCaller 经 serve[bulk] 在后台调用远端主机的 system.translate_thinking。
// 须在 Hub 主线程通过 Hub.ThinkingTranslateCaller 构造，之后可在后台 goroutine 并发安全调用，单次请求受 30s 超时约束。
type ThinkingTranslateCaller func(ctx context.Context, req coreapi.ThinkingTranslateRequest) (coreapi.ThinkingTranslateResult, error)

// ThinkingTranslateTestCaller 经 serve[bulk] 在后台调用远端主机的 system.test_thinking_translate。
// 须在 Hub 主线程通过 Hub.ThinkingTranslateTestCaller 构造，之后可在后台 goroutine 并发安全调用，单次请求受 30s 超时约束。
type ThinkingTranslateTestCaller func(ctx context.Context, req coreapi.ThinkingTranslateTestRequest) (coreapi.ThinkingTranslateTestResult, error)

// ThinkingTranslateCaller 构造针对指定主机的思维链翻译线程安全调用器（经 serve[bulk] + 30s 超时）。
// 仅限 Hub 主线程调用；设备离线或已删除时返回不可用错误，不在 h.bulks 留下脏键。
func (h *Hub) ThinkingTranslateCaller(backend string) (ThinkingTranslateCaller, error) {
	core, err := h.BulkCaller(backend)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, req coreapi.ThinkingTranslateRequest) (coreapi.ThinkingTranslateResult, error) {
		if ctx == nil {
			ctx = context.Background()
		}
		ctx, cancel := context.WithTimeout(ctx, thinkingTranslateTimeout)
		defer cancel()
		return core.TranslateThinking(ctx, req)
	}, nil
}

// ThinkingTranslateTestCaller 构造针对指定主机的思维链翻译端点连通性测试线程安全调用器（经 serve[bulk] + 30s 超时）。
// 仅限 Hub 主线程调用；设备离线或已删除时返回不可用错误，不在 h.bulks 留下脏键。
func (h *Hub) ThinkingTranslateTestCaller(backend string) (ThinkingTranslateTestCaller, error) {
	core, err := h.BulkCaller(backend)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, req coreapi.ThinkingTranslateTestRequest) (coreapi.ThinkingTranslateTestResult, error) {
		if ctx == nil {
			ctx = context.Background()
		}
		ctx, cancel := context.WithTimeout(ctx, thinkingTranslateTimeout)
		defer cancel()
		return core.TestThinkingTranslate(ctx, req)
	}, nil
}
