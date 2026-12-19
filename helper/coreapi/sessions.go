package coreapi

import (
	"context"
	"encoding/json"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 会话列表的订阅和侧栏对会话的操作（sessions.*）。出错时认得出的 code
// （sessionproto.CodeNoSession、CodeActive）在错误里，客户端照它连接的写法取（hostlink.ReplyCode）。

// WatchSessions 订阅会话列表（sessions.watch）：之后推来的 zeta_sessions 由客户端自己解；已经订阅着时再要一份整份的。
func (cl *Client) WatchSessions(ctx context.Context) error {
	return call(ctx, cl.c, "sessions.watch", nil)
}

// UnwatchSessions 退订会话列表（sessions.unwatch），同一条连接上可以接着做别的。
func (cl *Client) UnwatchSessions(ctx context.Context) error {
	return call(ctx, cl.c, "sessions.unwatch", nil)
}

// SessionSummary 是会话列表里的一项：sessions.lookup 的每一项，和 zeta_sessions 推送里 upsert 的一项相同。
type SessionSummary struct {
	ID      string `json:"id"`
	File    string `json:"file"`
	Harness string `json:"harness"`
	// Cwd 照会话记录原样：一般是字符串，也可能是 null 或别的值
	Cwd         any    `json:"cwd"`
	Title       string `json:"title"`
	Preview     string `json:"preview"`
	PreviewCode string `json:"preview_code"`
	// Updated 是记录的修改时刻（Unix 毫秒）
	Updated int64   `json:"updated"`
	Created int64   `json:"created"`
	Replied int64   `json:"replied"`
	Rank    float64 `json:"rank"`
	RankRev uint64  `json:"rank_rev"`
	// External：正被 Zeta 之外的进程占着（比如终端或共享服务里开着）
	External bool `json:"external"`
	// Shared：由同时托管多个对话的共享服务占用，Zeta 无法单独结束它
	Shared         bool   `json:"shared,omitempty"`
	SharedNoteCode string `json:"shared_note_code,omitempty"`
	SharedNote     string `json:"shared_note,omitempty"`
	Archived       bool   `json:"archived"`
	Pinned         bool   `json:"pinned"`
	// Live：有还活着的 Claude Code 进程登记着它；为假是已结束的会话
	Live bool `json:"live"`
}

// RenameSession 给会话改名（sessions.rename），返回实际写下的标题（sessionproto.CleanTitle 清理过的）。
func (cl *Client) RenameSession(ctx context.Context, session, title string) (string, error) {
	r, err := get[struct {
		Title string `json:"title"`
	}](ctx, cl.c, "sessions.rename", params{"session": session, "title": title})
	return r.Title, err
}

// ArchiveSession 归档（archived 为真）或取消归档会话（sessions.archive）。
func (cl *Client) ArchiveSession(ctx context.Context, session string, archived bool) error {
	return call(ctx, cl.c, "sessions.archive", params{"session": session, "archived": archived})
}

// PinSession 置顶（pinned 为真）或取消置顶会话（sessions.pin）。
func (cl *Client) PinSession(ctx context.Context, session string, pinned bool) error {
	return call(ctx, cl.c, "sessions.pin", params{"session": session, "pinned": pinned})
}

// OrderSession 保存手动位置，返回主机确认的版本。
func (cl *Client) OrderSession(ctx context.Context, session string, rank float64) (uint64, error) {
	r, err := get[struct {
		Rev uint64 `json:"rank_rev"`
	}](ctx, cl.c, "sessions.order", params{"session": session, "rank": rank})
	return r.Rev, err
}

// DeletedRecord 是删掉的一份会话记录：Dir 是它的同名目录删没删掉。
type DeletedRecord struct {
	File string `json:"file"`
	Dir  bool   `json:"dir"`
}

// Deletion 是 sessions.delete 的结果：删掉的各份记录（已经没有记录时为空）。
type Deletion struct {
	Deleted []DeletedRecord `json:"deleted"`
}

// DeleteSession 删掉会话（sessions.delete）。会话正在进行时不删，答出错，code 为 sessionproto.CodeActive。
func (cl *Client) DeleteSession(ctx context.Context, session string) (Deletion, error) {
	return get[Deletion](ctx, cl.c, "sessions.delete", params{"session": session})
}

// Export 是 sessions.export 的结果：合成的一份和建议的文件名，另有导出成的、没导出成的会话号和各自的导出（按给的先后）。
type Export struct {
	Title    string                    `json:"title"`
	Markdown string                    `json:"markdown"`
	FileName string                    `json:"file_name"`
	Exported []string                  `json:"exported"`
	Failed   []string                  `json:"failed"`
	Parts    []sessionproto.ExportPart `json:"parts"`
}

// ExportSessions 把同一台主机上的几个会话导出成 Markdown（sessions.export，总是带 sessions）。utcOffset 是客户端所在时区
// 比 UTC 快多少分钟，文件名里的时刻照它。几台设备的怎么合成见 sessionproto.CombineExports。
func (cl *Client) ExportSessions(ctx context.Context, sessions []string, utcOffset int) (Export, error) {
	return get[Export](ctx, cl.c, "sessions.export", params{"sessions": sessions, "utc_offset": utcOffset})
}

// LookupSessions 按会话号查列表项（sessions.lookup），按请求的先后，找不到的不在里面。
func (cl *Client) LookupSessions(ctx context.Context, sessions []string) ([]SessionSummary, error) {
	return get[[]SessionSummary](ctx, cl.c, "sessions.lookup", params{"sessions": sessions})
}

// SearchSummary 是一次搜索找完的汇总；Complete 为假是到了时限、个数被截断，或被取消。
type SearchSummary struct {
	Scanned  int  `json:"scanned"`
	Total    int  `json:"total"`
	Matched  int  `json:"matched"`
	Complete bool `json:"complete"`
}

// SearchSessions 在最近的会话里找 query（sessions.search），找完返回汇总。命中只经推送 sessions.match 给，带着 search
// （客户端给这次搜索起的名字，任意能写成 JSON 的值），由客户端自己解；同一条连接再搜时核心取消上一个。
func (cl *Client) SearchSessions(ctx context.Context, query string, search any) (SearchSummary, error) {
	return get[SearchSummary](ctx, cl.c, "sessions.search", params{"query": query, "search": search})
}

// Image 是一张图片：取回的（sessions.image、images.file），也是随消息发的、排队和撤回的消息里的（conv.send 等的 images）。
// 线上是 {media_type, data}，data 是 base64；Data 是解开后的内容。
type Image struct {
	MediaType string `json:"media_type"`
	Data      []byte `json:"data"`
	// Original：这张图是消息 Files 里这一项（复制进主机的图片文件）的缩小图；单独的图是空的。
	Original string `json:"original,omitempty"`
}

// SessionImage 取会话记录 file 里 ref 处的图片（sessions.image）。maxEdge 大于 0 时要缩略图：最长边不超过这么多像素
// （核心按比例缩小，缩不了的给原图）。记录已经不在时 code 为 sessionproto.CodeNoSession。
func (cl *Client) SessionImage(ctx context.Context, file, ref string, maxEdge int) (Image, error) {
	return cl.SessionImageSized(ctx, file, ref, maxEdge, 0)
}

// SessionImageSized 同 SessionImage，可同时指定短边下限 minEdge 与最长边上限 maxEdge。
func (cl *Client) SessionImageSized(ctx context.Context, file, ref string, maxEdge, minEdge int) (Image, error) {
	p := params{"file": file, "ref": ref}
	if maxEdge > 0 {
		p["max_edge"] = maxEdge
	}
	if minEdge > 0 {
		p["min_edge"] = minEdge
	}
	return get[Image](ctx, cl.c, "sessions.image", p)
}

// ConvImage 取核心里标识为 convKey 的对话（conv.state 的 key）条目里键为 key 的实时图片（conv.image，options.image_refs 时条目里只有 key）。
// 不用拿着那个对话，从哪条连接取都行。对话已经不在核心里时 code 为 conversation_gone。
func (cl *Client) ConvImage(ctx context.Context, convKey, key string) (Image, error) {
	return get[Image](ctx, cl.c, "conv.image", params{"key": convKey, "image": key})
}

// ToolDetail 是 conv.tool_detail 返回的步骤或待确认请求展开详情（文本与按需延迟的 Diff 原文）。
type ToolDetail struct {
	Text             string          `json:"text"`
	Head             string          `json:"head,omitempty"`               // Text 里排在结果前面的那段
	Result           string          `json:"result,omitempty"`             // 纯工具输出正文
	FileActivityView json.RawMessage `json:"file_activity_view,omitempty"` // 5 类只读文件工具结构化解析视图
	Diff             json.RawMessage `json:"diff,omitempty"`
	Truncated        bool            `json:"truncated,omitempty"`
	TotalLines       int             `json:"total_lines,omitempty"`
	TotalBytes       int             `json:"total_bytes,omitempty"`
}

// ConvToolDetail 取核心里标识为 convKey 的对话中指定工具步骤或待确认请求的展开详情（conv.tool_detail）。
// subagentID 为空时查主对话工作组步骤；promptID 非空时查待确认请求；lang 为空时沿用当前连接语言。
func (cl *Client) ConvToolDetail(ctx context.Context, convKey, stepID, subagentID, promptID, lang string) (ToolDetail, error) {
	return cl.ConvToolDetailFull(ctx, convKey, stepID, subagentID, promptID, lang, false)
}

// ConvToolDetailFull 同 ConvToolDetail，full=true 时按需回读远端原始会话记录并施加 256 KiB / 2000 行硬护栏。
func (cl *Client) ConvToolDetailFull(ctx context.Context, convKey, stepID, subagentID, promptID, lang string, full bool) (ToolDetail, error) {
	p := params{"key": convKey}
	if stepID != "" {
		p["step_id"] = stepID
	}
	if subagentID != "" {
		p["subagent_id"] = subagentID
	}
	if promptID != "" {
		p["prompt_id"] = promptID
	}
	if lang != "" {
		p["lang"] = lang
	}
	if full {
		p["full"] = true
	}
	return get[ToolDetail](ctx, cl.c, "conv.tool_detail", p)
}

// NoticeDetail 是 conv.notice_detail 返回的上下文压缩详情（64 KiB 懒加载 Markdown 摘要与统计元信息）。
type NoticeDetail struct {
	Summary                  string `json:"summary,omitempty"`
	Available                bool   `json:"available"`
	Truncated                bool   `json:"truncated,omitempty"`
	Trigger                  string `json:"trigger,omitempty"`
	PreTokens                *int64 `json:"pre_tokens,omitempty"`
	PostTokens               *int64 `json:"post_tokens,omitempty"`
	PostTokensExcludesSystem bool   `json:"post_tokens_excludes_system,omitempty"`
	CoveredTurns             int    `json:"covered_turns,omitempty"`
}

// ConvNoticeDetail 按需拉取核心对话 convKey 中指定压缩提示（noticeID）的 Markdown 摘要与统计详情（conv.notice_detail）。
func (cl *Client) ConvNoticeDetail(ctx context.Context, convKey, noticeID, lang string) (NoticeDetail, error) {
	p := params{"key": convKey, "notice_id": noticeID}
	if lang != "" {
		p["lang"] = lang
	}
	return get[NoticeDetail](ctx, cl.c, "conv.notice_detail", p)
}

// HandOffSession 把会话从别处接过来（sessions.handoff），最多十几秒。
func (cl *Client) HandOffSession(ctx context.Context, session string) (sessionproto.Handoff, error) {
	return get[sessionproto.Handoff](ctx, cl.c, "sessions.handoff", params{"session": session})
}

// EndSession 结束本包占着会话的 Claude Code 进程（sessions.end，等于终端里 /exit），返回结束了几个；
// 对话内容留着，下次发消息时 --resume 接上。Zeta 之外占着的不管，那是 EndElsewhere。
func (cl *Client) EndSession(ctx context.Context, session string) (int, error) {
	r, err := get[struct {
		Ended int `json:"ended"`
	}](ctx, cl.c, "sessions.end", params{"session": session})
	return r.Ended, err
}

// EndElsewhere 结束 Zeta 之外占着会话的 Claude Code 进程（sessions.end_elsewhere），不管那边闲不闲，返回结束了几个。
func (cl *Client) EndElsewhere(ctx context.Context, session string) (int, error) {
	r, err := get[struct {
		Ended int `json:"ended"`
	}](ctx, cl.c, "sessions.end_elsewhere", params{"session": session})
	return r.Ended, err
}
