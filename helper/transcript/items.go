// Package transcript 把中性总线事件（helper/bridgeproto）和会话记录归并成聊天列表的条目。
// 条目的 JSON 就是 zeta-helper serve 推给客户端的格式（见 docs/core.md），客户端照字段名读，没写出的字段是它的零值。
package transcript

import (
	"encoding/json"
	"reflect"

	"github.com/dzshzx/Zeta/helper/bridgeproto"
	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// Kind 是条目的种类。
type Kind string

const (
	KindUser   Kind = "user"   // 用户发的一条消息
	KindAnswer Kind = "answer" // 一段回答文字
	KindNotice Kind = "notice" // Zeta 自己加的提示（出错、已停止等）
	KindWork   Kind = "work"   // 连续的思考与工具调用折成的一组
	// KindThought 表示独立的中间说明，不用于工具的推理块。
	KindThought Kind = "thought"
)

// Item 是聊天列表的一项。各种类只用到自己那几个字段。
type Item struct {
	Kind Kind   `json:"kind"`
	ID   string `json:"id"`
	Text string `json:"text,omitempty"` // user、answer、notice、thought

	Images      []Image  `json:"images,omitempty"`       // user
	Files       []string `json:"files,omitempty"`        // user：随消息附带的路径（附件行，见 SplitAttachedFiles）
	UUID        string   `json:"uuid,omitempty"`         // user：这条消息在会话记录里的 uuid
	TurnID      string   `json:"turn_id,omitempty"`      // user：本轮对应的稳定轮次标识（Codex 为原生 turn_id，缺省时按 ID 对应）
	Peer        string   `json:"peer,omitempty"`         // user：另一个对话发来的（会话互通）时，发信对话的名字
	PeerSession string   `json:"peer_session,omitempty"` // user：发信对话的会话号（已知时用于点击跳转）
	PeerHarness string   `json:"peer_harness,omitempty"` // user：发信对话的工具标识（跨 CLI 互通时标明来源工具）

	// user：这一轮能做什么。归约器不管，由核心按对话的规则算好（SetRound，见 docs/core.md 的 conv.items）
	Rewindable bool   `json:"rewindable,omitempty"`
	Forkable   bool   `json:"forkable,omitempty"`
	RoundLast  string `json:"round_last,omitempty"`
	// ForkAnchor：user 这一轮末尾的分叉锚点（如 Antigravity 的 "step-<N>"），仅核心内部使用，不下发客户端。
	ForkAnchor string `json:"-"`

	Streaming bool `json:"streaming,omitempty"` // answer、thought：还在逐字送来
	Error     bool `json:"error,omitempty"`     // notice

	// AnswerImages：answer 定稿后拆出的 Markdown 图片（去掉图片语法后的展示正文与分组图片，含文件版本）；无图或流式输出中为 nil。
	AnswerImages *sessionproto.MarkdownImages `json:"answer_images,omitempty"`

	// RenderedText：answer / thought 定稿后经主机解析文件和会话链接改写后的展示正文；与展示原串相同时省略。
	RenderedText string `json:"rendered_text,omitempty"`
	// ConversationLinks：answer / thought 定稿后提取出的 conversation:// 会话引用及存在性标记。
	ConversationLinks []sessionproto.ConversationLink `json:"conversation_links,omitempty"`

	// notice：核心文字表里的种类码和参数（docs/i18n.md），客户端按自己的语言出字；Text 是源语言。
	Code string         `json:"code,omitempty"`
	Args map[string]any `json:"args,omitempty"`
	// Compaction：仅上下文压缩成功提示携带的轻量元信息（不含摘要正文；摘要正文经 conv.notice_detail 按需懒加载）。
	Compaction *Compaction `json:"compaction,omitempty"`

	Steps []*Step `json:"steps,omitempty"` // work

	rev       int
	appendRev int
}

// Rev 是这一项改过几次：归约器每改一次加一，推送时据此只送变了的项。
func (it *Item) Rev() int { return it.rev }

// AppendRev 是这一项经纯流式文本追加（回答、中间说明、折叠思考）改过几次；
// 两次发布间 Rev 与 AppendRev 增量一致时，说明没有任何其他字段或步骤被改过。
func (it *Item) AppendRev() int { return it.appendRev }

// Round 是用户消息所在这一轮能做什么（Item 的 Rewindable、Forkable、RoundLast）。
type Round struct {
	Rewindable bool
	Forkable   bool
	Last       string
}

// SetCompactionSummary 在实时流收到 isCompactSummary 时回填摘要并推进条目修订号，仅核心内部使用。
func (it *Item) SetCompactionSummary(summary, summaryAnchor string, truncated bool) bool {
	if it == nil || it.Compaction == nil {
		return false
	}
	changed := !it.Compaction.HasSummary || it.Compaction.SummaryTruncated != truncated
	it.Compaction.Summary = summary
	it.Compaction.HasSummary = true
	it.Compaction.SummaryTruncated = truncated
	if summaryAnchor != "" {
		it.Compaction.SummaryAnchor = summaryAnchor
	}
	if changed {
		touch(it)
	}
	return changed
}

// SetTurnID 记下用户消息所属的稳定轮次标识；变了才推进修订号以便增量推送。
func (it *Item) SetTurnID(id string) {
	if it.TurnID == id {
		return
	}
	it.TurnID = id
	touch(it)
}

// SetRound 记下这一轮能做什么；变了才算改过一次，推送时据此重推这一项。
func (it *Item) SetRound(r Round) {
	if it.Rewindable == r.Rewindable && it.Forkable == r.Forkable && it.RoundLast == r.Last {
		return
	}
	it.Rewindable, it.Forkable, it.RoundLast = r.Rewindable, r.Forkable, r.Last
	touch(it)
}

// SetAnswerImages 写入回答的 Markdown 图片拆解结果；有变化时推进修订号以便增量推送，返回是否发生变化。
func (it *Item) SetAnswerImages(m *sessionproto.MarkdownImages) bool {
	if reflect.DeepEqual(it.AnswerImages, m) {
		return false
	}
	it.AnswerImages = m
	touch(it)
	return true
}

// SetConversationLinks 写入已定稿条目的展示正文和会话引用；有变化时推进修订号以便增量推送，返回是否发生变化。
func (it *Item) SetConversationLinks(rendered string, links []sessionproto.ConversationLink) bool {
	if it.RenderedText == rendered && reflect.DeepEqual(it.ConversationLinks, links) {
		return false
	}
	it.RenderedText = rendered
	it.ConversationLinks = links
	touch(it)
	return true
}

// DisplayText 返回回答或思考在界面上排版的正文：优先返回经主机解析改写后的 RenderedText，
// 其次返回拆出 Markdown 图片后的正文，否则返回原 Text。
func (it *Item) DisplayText() string {
	if it.RenderedText != "" {
		return it.RenderedText
	}
	if it.AnswerImages != nil {
		return it.AnswerImages.Text
	}
	return it.Text
}

// Running：工作组里还有在跑的一步。
func (it *Item) Running() bool {
	for _, s := range it.Steps {
		if s.Running || s.Status == ToolRunning {
			return true
		}
	}
	return false
}

// StepKind 是工作组里一步的种类。
type StepKind string

const (
	StepThinking StepKind = "thinking"
	StepTool     StepKind = "tool"
)

// ToolStatus 是工具调用的状态。
type ToolStatus string

const (
	ToolRunning ToolStatus = "running"
	ToolSuccess ToolStatus = "success"
	ToolFailed  ToolStatus = "failed"
)

// Step 是工作组里的一步：一段思考，或一次工具调用。
type Step struct {
	Kind StepKind `json:"kind"`
	ID   string   `json:"id"`

	Text          string `json:"text,omitempty"`           // thinking
	Running       bool   `json:"running,omitempty"`        // thinking：还在想
	Seconds       int    `json:"seconds,omitempty"`        // thinking：想了几秒，只有实时看着它想完的才知道
	ThoughtTokens int64  `json:"thought_tokens,omitempty"` // thinking：独立思考 token 数（实时与磁盘一致）

	Name  string          `json:"name,omitempty"`  // tool
	Input json.RawMessage `json:"input,omitempty"` // tool：调用的参数（对象），还没收到时没有
	// Clipped：tool 的参数里有长字符串被截断了（会话记录里读来的，截断处是 "\n…"），改文件的对比只能画出一部分
	Clipped bool       `json:"clipped,omitempty"`
	Status  ToolStatus `json:"status,omitempty"` // tool
	Result  string     `json:"result,omitempty"` // tool：结果的文字，status 不是 running 时才有意义
	// ResultCode、ResultArgs：结果是核心自己写的（已中断、已跳过、! 命令没有输出或退出码不为 0）时，核心文字表里的种类码和参数
	// （docs/i18n.md），客户端按自己的语言出字；Result 是源语言
	ResultCode string         `json:"result_code,omitempty"`
	ResultArgs map[string]any `json:"result_args,omitempty"`
	Images     []Image        `json:"images,omitempty"` // tool：结果里的图
	// Patch：tool 是改文件的工具时 Claude Code 在结果里给的改动（tool_use_result 的 structuredPatch），带文件里的真实行号。
	// 仅在核心内部作为 diffOf 的输入，不下发给客户端（客户端统一画 Diff）。
	Patch *Patch `json:"-"`
	// Diff：tool 是改文件的工具时客户端该怎么画它改了什么，核心算好的（diff.go 的 diffOf），客户端照着画、不认工具名；
	// 名字、参数、结果变了跟着重算，没改成（failed）时没有
	Diff *Diff `json:"diff,omitempty"`
	// Diffs：工具单次调用产生多份文件变更时完整保留全部 Diff（能力 3）。
	Diffs []Diff `json:"diffs,omitempty"`
	// Locations：工具调用涉及的完整文件与行号位置列表（能力 3）。
	Locations []bridgeproto.ToolLocation `json:"locations,omitempty"`
	// Terminals：工具调用携带的实时或终态终端块列表（能力 3）。
	Terminals []bridgeproto.ToolTerminalBlock `json:"terminals,omitempty"`
	// Subagent：tool 这一步起了子代理，客户端让它能点进子代理查看页。发起子代理的工具（Agent 一类）一开始就是；
	// 别的工具要等 Claude Code 报了才知道，比如在子代理里跑的技能（Skill 的结果是 forked）
	Subagent bool `json:"subagent,omitempty"`
	// StartedAt、EndedAt：tool 这一步开始和结束的时刻（Unix 毫秒），0 表示未知（或还没结束）。
	StartedAt int64 `json:"started_at,omitempty"`
	EndedAt   int64 `json:"ended_at,omitempty"`
	// Look：tool 这一步在列表里的样子（图标类别、标题、手机工具），核心按工具名和参数算好（present.go），名字或参数变了跟着重算。
	// 标题是源语言，另带种类码；展开后的详情不在这里，客户端要看时另取（docs/core.md 的 conv.items）
	Look
	// FileActivityPreview 是只读文件工具在步骤内联携带结果（Result != "" && !ResultInDetail）时
	// 由核心预解析的头尾预览（<=10 行）；精简推送剥离 Result 时置 nil，改由 conv.tool_detail 下发。
	FileActivityPreview *FileActivityView `json:"file_activity_preview,omitempty"`
	// agent 是那个子代理的 id，Claude Code 报了才有。技能起的子代理，记录的 meta 里没有调用 id，要靠它找记录
	agent string
	// exitCode 是命令步骤的结构化退出码源字段（来自 ToolUseResult 或 finishShell），与 Patch/agent 同级避免 derive 重建 Look 时丢失。
	exitCode *int
	// fileMeta 是文件工具的截断前富计数源字段（来自 ToolUseResult），与 Patch/exitCode 同级仅核心内部使用。
	fileMeta *ToolUseResult
	rev      int
}

// Compaction 是上下文压缩成功提示携带的轻量元信息（不含摘要 Markdown 正文，正文经 conv.notice_detail 懒加载）。
type Compaction struct {
	// Trigger 是触发方式（"auto" / "manual"），未知时为空。
	Trigger string `json:"trigger,omitempty"`
	// PreTokens 是压缩前的实测上下文 token 数；未知时为 nil。
	PreTokens *int64 `json:"pre_tokens,omitempty"`
	// PostTokens 是压缩后的 token 数；Claude Code 此值不含系统提示和工具定义（PostTokensExcludesSystem 为真）。
	PostTokens *int64 `json:"post_tokens,omitempty"`
	// PostTokensExcludesSystem 为真表示 PostTokens 不含系统提示与工具定义，界面展示须标注以免误解。
	PostTokensExcludesSystem bool `json:"post_tokens_excludes_system,omitempty"`
	// CoveredTurns 是本次压缩覆盖的历史对话轮数（跨分页统计）；未知时为 0。
	CoveredTurns int `json:"covered_turns,omitempty"`
	// HasSummary 为真表示可经 conv.notice_detail 拉取本次压缩的 Markdown 摘要正文。
	HasSummary bool `json:"has_summary,omitempty"`
	// Anchor、SummaryAnchor、Summary、SummaryTruncated 仅核心内部用于精准回读与防止多次压缩串台，不随 conv.items 下发。
	Anchor           string `json:"-"`
	SummaryAnchor    string `json:"-"`
	Summary          string `json:"-"`
	SummaryTruncated bool   `json:"-"`
}

// UpstreamTruncated 报告工具上游（Read 未读完整个文件，或 Grep/Glob 命中 toolUseResult.truncated/appliedLimit）
// 是否已截断结果；不含 Zeta 自身的预览字符裁剪。
func (s *Step) UpstreamTruncated() bool {
	if s == nil || s.FileActivity == nil {
		return false
	}
	fa := s.FileActivity
	if fa.TotalLines > 0 && fa.EndLine > 0 && fa.EndLine < fa.TotalLines {
		return true
	}
	if m := s.fileMeta; m != nil && (fa.Kind == FileActivityGrep || fa.Kind == FileActivityGlob) {
		if m.Truncated {
			return true
		}
		if m.AppliedLimit > 0 && (fa.FileCount >= m.AppliedLimit || fa.MatchCount >= m.AppliedLimit) {
			return true
		}
	}
	return false
}

// Rev 返回这步被归约器改动过的次数。
func (s *Step) Rev() int { return s.rev }

// SetStepLiveOutput 更新工作组内工具步骤的实时尾日志能力标志；值变化时递增步骤与所属条目版本号并返回 true。
func (it *Item) SetStepLiveOutput(s *Step, on bool) bool {
	if it == nil || s == nil || s.Kind != StepTool || s.Look.LiveOutput == on {
		return false
	}
	s.Look.LiveOutput = on
	touchStep(it, s)
	return true
}

// Image 是聊天里的一张图：实时收到的带着数据，会话记录里的只有位置。
type Image struct {
	Kind string `json:"kind"`           // inline 或 session
	Key  string `json:"key,omitempty"`  // inline：缓存键
	Data string `json:"data,omitempty"` // inline：base64
	File string `json:"file,omitempty"` // session：会话记录
	Ref  string `json:"ref,omitempty"`  // session：在记录里的位置（核心读历史时给的）
	// Original 是这张图对应的原文件（消息里的一个附件说明）：它是那个图片文件的缩小图，客户端把两者画成一张。
	Original string `json:"original,omitempty"`
	// ReadFrom 是读图片的工具（Read 一类）读的那个文件：回答里写的图片路径读不到时，客户端拿它找这张图代替
	ReadFrom string `json:"read_from,omitempty"`
}

// Patch 是 Claude Code 在改文件的工具结果里给的改动（tool_use_result 的 structuredPatch；Antigravity 实时对话里桥按 ACP 的
// diff 块补的也算，见 agybridge 的 buildToolPatch）：Created 是新建了文件，Hunks 带文件里的真实行号。
type Patch struct {
	Created bool   `json:"created,omitempty"`
	Hunks   []Hunk `json:"hunks"`
}

// Diff 是一次改文件的工具调用改了什么、客户端该怎么画。Claude Code 在结果里给了 structuredPatch 时照它（带文件里的真实行号），
// 没给时（会话记录里读来的、还在跑的、Antigravity 的）核心按工具名和参数里的新旧内容对比出来（diff.go 的 diffOf）。
type Diff struct {
	// Path 是改的那个文件。
	Path string `json:"path,omitempty"`
	// Created：画成新文件，Hunks 是整份内容。Claude Code 说新建了文件，或是还不知道是不是新建的 Write（结果还没到、没给）。
	Created bool `json:"created,omitempty"`
	// Overwrite：Write 整份重写了已有的文件。Created、Overwrite 都不是时是改了其中几处。
	Overwrite bool `json:"overwrite,omitempty"`
	// Numbered：行号是文件里的真实行号。按新旧字符串对比出来的只是这两段文字里的行号，不知道在文件第几行，客户端不显示行号。
	Numbered bool `json:"numbered,omitempty"`
	// Truncated：参数被截断过（Step 的 Clipped），对比只到截断处。
	Truncated bool `json:"truncated,omitempty"`
	// ReplaceAll：文件里所有相同的片段都换了（Edit 的 replace_all 一类）。
	ReplaceAll bool `json:"replace_all,omitempty"`
	// Added、Removed、LineCount：Delayed 摘要模式下由核心预填的统计行数；内联 Hunks 下可为零由端侧现算。
	Added     int    `json:"added,omitempty"`
	Removed   int    `json:"removed,omitempty"`
	LineCount int    `json:"line_count,omitempty"`
	Deferred  bool   `json:"deferred,omitempty"`
	Hunks     []Hunk `json:"hunks"`
}

// Hunk 是一段连续的改动连同上下文。
type Hunk struct {
	Lines []DiffLine `json:"lines"`
}

// DiffLine 是对比里的一行。Old、New 是它在原文件、新文件里的行号（从 1 起），不适用时为 0。
type DiffLine struct {
	Kind string `json:"kind"` // context、added、removed
	Text string `json:"text"`
	Old  int    `json:"old,omitempty"`
	New  int    `json:"new,omitempty"`
}

func (s *Step) setResult(m locales.Msg) {
	s.Result, s.ResultCode, s.ResultArgs = m.String(), m.Key, m.Args
}
