package coreapi

import (
	"context"
	"encoding/json"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

func structParams(v any) (params, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var p params
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, err
	}
	return p, nil
}

// 这一组是 system.* 方法：这台主机的负载、闲置超时和 CLI 版本。

// CPU 是这台主机整机的 CPU 负载（helper/cpu.go）。
type CPU struct {
	Percent *int `json:"percent"` // 忙碌百分比（0～100），读不了 /proc/stat 时为 nil
	Cores   int  `json:"cores"`   // 逻辑核数
}

// CPU 读这台主机的 CPU 负载，最多等 0.1 秒（system.cpu）。
func (cl *Client) CPU(ctx context.Context) (CPU, error) {
	return get[CPU](ctx, cl.c, "system.cpu", nil)
}

// Settings 读这台主机核心持有的主机级设置（system.settings）。
func (cl *Client) Settings(ctx context.Context) (sessionproto.CoreSettings, error) {
	return get[sessionproto.CoreSettings](ctx, cl.c, "system.settings", nil)
}

// SetSettings 按补丁改这台主机核心持有的主机级设置，返回改后的快照并推送给订阅客户端（system.set_settings）。
func (cl *Client) SetSettings(ctx context.Context, patch sessionproto.CoreSettingsPatch) (sessionproto.CoreSettings, error) {
	p, err := structParams(patch)
	if err != nil {
		return sessionproto.CoreSettings{}, err
	}
	return get[sessionproto.CoreSettings](ctx, cl.c, "system.set_settings", p)
}

// SaveFastGUIEndpointRequest 是新增或更新单套 FastGUI 端点配置的参数（system.save_fastgui_endpoint）。
// 顶层标识字段统一使用 endpoint_id，绝不使用顶层 id。
type SaveFastGUIEndpointRequest struct {
	EndpointID      string  `json:"endpoint_id,omitempty"`
	Name            string  `json:"name"`
	BaseURL         string  `json:"base_url"`
	Model           string  `json:"model"`
	ReasoningEffort string  `json:"reasoning_effort,omitempty"`
	APIKey          *string `json:"api_key,omitempty"`
	Activate        bool    `json:"activate,omitempty"`
	AllowFailover   bool    `json:"allow_failover,omitempty"`
}

// SaveFastGUIEndpoint 在远端主机新增或编辑单套 FastGUI 端点配置，返回最新 CoreSettings 并推送订阅客户端（system.save_fastgui_endpoint）。
func (cl *Client) SaveFastGUIEndpoint(ctx context.Context, req SaveFastGUIEndpointRequest) (sessionproto.CoreSettings, error) {
	p, err := structParams(req)
	if err != nil {
		return sessionproto.CoreSettings{}, err
	}
	return get[sessionproto.CoreSettings](ctx, cl.c, "system.save_fastgui_endpoint", p)
}

// DeleteFastGUIEndpoint 删除远端主机指定的 FastGUI 端点配置及版本密钥文件，返回最新 CoreSettings（system.delete_fastgui_endpoint）。
func (cl *Client) DeleteFastGUIEndpoint(ctx context.Context, endpointID string) (sessionproto.CoreSettings, error) {
	return get[sessionproto.CoreSettings](ctx, cl.c, "system.delete_fastgui_endpoint", params{
		"endpoint_id": endpointID,
	})
}

// FastGUITestRequest 是测试远端主机 FastGUI 端点的参数（system.test_fastgui）。
// 顶层标识字段统一使用 endpoint_id：传 endpoint_id 按该端点已存配置与版本密钥做三态 api_key + SameOrigin 校验，不传按新建草稿直测。
type FastGUITestRequest struct {
	EndpointID      string  `json:"endpoint_id,omitempty"`
	BaseURL         *string `json:"base_url,omitempty"`
	APIKey          *string `json:"api_key,omitempty"`
	Model           *string `json:"model,omitempty"`
	ReasoningEffort *string `json:"reasoning_effort,omitempty"`
}

// FastGUITestResult 是 system.test_fastgui 的应答。
type FastGUITestResult struct {
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
	LatencyMs int64  `json:"latency_ms,omitempty"`
}

// TestFastGUI 在远端主机上测试 FastGUI 端点连通性与思考配置（system.test_fastgui）。
func (cl *Client) TestFastGUI(ctx context.Context, req FastGUITestRequest) (FastGUITestResult, error) {
	p, err := structParams(req)
	if err != nil {
		return FastGUITestResult{}, err
	}
	return get[FastGUITestResult](ctx, cl.c, "system.test_fastgui", p)
}

// ThinkingTranslateRequest 是请求远端主机翻译单块思维链的参数（system.translate_thinking）。
type ThinkingTranslateRequest struct {
	Text   string `json:"text"`
	Lang   string `json:"lang,omitempty"`
	Manual bool   `json:"manual,omitempty"`
}

// ThinkingTranslateResult 是 system.translate_thinking 的应答。
// Status 取值为 "translated" | "skipped" | "disabled" | "too_long" | "error"。
type ThinkingTranslateResult struct {
	Status      string `json:"status"`
	Translation string `json:"translation,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

// TranslateThinking 请求远端主机翻译单块思维链正文（system.translate_thinking）。
func (cl *Client) TranslateThinking(ctx context.Context, req ThinkingTranslateRequest) (ThinkingTranslateResult, error) {
	p, err := structParams(req)
	if err != nil {
		return ThinkingTranslateResult{}, err
	}
	return get[ThinkingTranslateResult](ctx, cl.c, "system.translate_thinking", p)
}

// ThinkingTranslateTestRequest 是测试远端主机思维链翻译端点的参数（system.test_thinking_translate）。
// 各字段均可选：省略表示沿用已存配置；APIKey 为 nil 时仅在同源站下沿用已存密钥，指向 "" 时按无密钥探测，非空时用草稿密钥。
type ThinkingTranslateTestRequest struct {
	BaseURL         *string `json:"base_url,omitempty"`
	APIKey          *string `json:"api_key,omitempty"`
	Model           *string `json:"model,omitempty"`
	ReasoningEffort *string `json:"reasoning_effort,omitempty"`
}

// ThinkingTranslateTestResult 是 system.test_thinking_translate 的应答。
type ThinkingTranslateTestResult struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// TestThinkingTranslate 在远端主机上测试思维链翻译端点连通性与配置（system.test_thinking_translate）。
func (cl *Client) TestThinkingTranslate(ctx context.Context, req ThinkingTranslateTestRequest) (ThinkingTranslateTestResult, error) {
	p, err := structParams(req)
	if err != nil {
		return ThinkingTranslateTestResult{}, err
	}
	return get[ThinkingTranslateTestResult](ctx, cl.c, "system.test_thinking_translate", p)
}

// WatchSettings 订阅（watch 为真）或退订这台主机核心设置的变更推送（system.settings_watch）。
func (cl *Client) WatchSettings(ctx context.Context, watch bool) error {
	return call(ctx, cl.c, "system.settings_watch", params{"watch": watch})
}

// CLIUpdate 是在主机上跑一次 CLI 安装或更新的结果。
type CLIUpdate struct {
	OK      bool   `json:"ok"`             // 命令退出码为 0
	Before  string `json:"before"`         // 更新前的版本，没装时为空串
	Version string `json:"version"`        // 更新后的版本，没装时为空串
	Output  string `json:"output"`         // 输出的最后 8 行
	Note    string `json:"note,omitempty"` // 核心按客户端语言生成的结果说明文案
}

// CLIVersion 按当前 Client 绑定的 harness 查询对应 CLI 版本（system.cli），没装或跑不起来时为空串。
func (cl *Client) CLIVersion(ctx context.Context) (string, error) {
	type versionReply struct {
		Version string `json:"version"` // null 解成空串
	}
	r, err := get[versionReply](ctx, cl.c, "system.cli", nil)
	return r.Version, err
}

// UpdateCLI 按当前 Client 绑定的 harness 更新对应 CLI（system.cli_update，最多 5 分钟）；
// 同一工具已有安装或更新在跑时出错。
func (cl *Client) UpdateCLI(ctx context.Context) (CLIUpdate, error) {
	return get[CLIUpdate](ctx, cl.c, "system.cli_update", nil)
}

// InstallCLI 按当前 Client 绑定的 harness 安装对应 CLI（system.cli_install，最多 5 分钟）；
// 同一工具已有安装或更新在跑时出错。
func (cl *Client) InstallCLI(ctx context.Context) (CLIUpdate, error) {
	return get[CLIUpdate](ctx, cl.c, "system.cli_install", nil)
}

// Harnesses 是这台主机的核心认得的每种工具的描述，按界面名字母序（system.harnesses，先后见 harnessdef.Infos）。叫法是源语言，
// 按界面语言说用 sessionproto.HarnessInfo.In。
func (cl *Client) Harnesses(ctx context.Context) ([]sessionproto.HarnessInfo, error) {
	r, err := get[sessionproto.HarnessesReply](ctx, cl.c, "system.harnesses", nil)
	return r.Harnesses, err
}
