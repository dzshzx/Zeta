// Package items 是聊天列表的条目：serve 推来的条目 JSON（格式见 helper/transcript/items.go）
// 解码成的结构体。只依赖 JSON：没写出的字段、写成 null 的字段都按零值处理。
package items

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/helper/transcript"
)

// Kind 是条目的种类。
type Kind string

const (
	User   Kind = "user"   // 用户发的一条消息
	Answer Kind = "answer" // 一段回答
	Notice Kind = "notice" // Zeta 自己加的提示（出错、已停止等）
	Work   Kind = "work"   // 连续的思考与工具调用折成的一组
	// Thought 是写给用户看的中间说明：带文字的思考块（模型在工具调用之间说它在做什么），不折进工作组（见 helper/transcript 的 KindThought）
	Thought Kind = "thought"
)

// Item 是聊天列表的一项。各种类只用到其中几个字段，没用到的是零值。
type Item struct {
	Kind Kind   `json:"kind"`
	ID   string `json:"id"`
	// Text：user、answer、notice、thought 的文字。
	Text string `json:"text"`
	// Images、Files、UUID、TurnID：user 随消息带的图、附带的路径（见 Kotlin 的 AttachedPaths）、在会话记录里的 uuid、所属稳定轮次标识（Codex 原生 turn_id）。
	Images []Image  `json:"images"`
	Files  []string `json:"files"`
	UUID   string   `json:"uuid"`
	TurnID string   `json:"turn_id,omitempty"`
	// Peer：user 是另一个对话发来的（会话互通）时，发信对话的名字（核心的 peer），Text 是不带外壳的正文。
	Peer        string `json:"peer"`
	PeerSession string `json:"peer_session,omitempty"`
	PeerHarness string `json:"peer_harness,omitempty"`
	// Forkable、RoundLast：user 这一轮能做什么，核心算好的（docs/core.md 的 conv.items）。Forkable 是能从这一轮之后分支；
	// RoundLast 是这一轮的操作排挂在哪一项下面，这一轮除了用户消息只有灰色提示时为空。
	Forkable  bool   `json:"forkable"`
	RoundLast string `json:"round_last"`
	// Streaming：answer、thought 还在逐字送来。
	Streaming bool `json:"streaming"`
	// Error：notice 是出错的提示。
	Error bool `json:"error"`
	// Code、Args：notice 的种类码和参数（核心文字表的键，docs/i18n.md），有码时按界面语言出字，Text 是给不认识码时用的源语言文字。
	Code string         `json:"code"`
	Args map[string]any `json:"args"`
	// Compaction：仅上下文压缩成功提示携带的轻量元信息（不含摘要正文；摘要正文经 conv.notice_detail 按需懒加载）。
	Compaction *Compaction `json:"compaction,omitempty"`
	// Steps：work 里的各步。
	Steps []Step `json:"steps"`
	// AnswerImages：answer 定稿后核心拆解好的 Markdown 图片（展示正文与按空行分组的图片列表）；无图时为 nil。
	AnswerImages *AnswerImages `json:"answer_images,omitempty"`
	// RenderedText：answer / thought 定稿后经核心改写文件和会话链接得到的展示正文；无改写时为空。
	RenderedText string `json:"rendered_text,omitempty"`
	// ConversationLinks：answer / thought 定稿后核心识别出的 conversation:// 会话引用及存在性标记。
	ConversationLinks []ConversationLink `json:"conversation_links,omitempty"`
}

// ConversationLink 记录核心从回答或思考中提取的一条 conversation:// 会话引用（对应 helper/sessionproto.ConversationLink）。
type ConversationLink struct {
	ID     string `json:"id"`
	Label  string `json:"label,omitempty"`
	Exists bool   `json:"exists"`
}

// AnswerImages 是回答正文里用 Markdown 引用的图片拆解结果（对应 helper/sessionproto.MarkdownImages）。
type AnswerImages struct {
	Text   string    `json:"text"`
	Groups [][]Image `json:"groups,omitempty"`
}

// Flat 返回各组图片顺序展开后的完整列表（看大图左右翻页用）。
func (a *AnswerImages) Flat() []Image {
	if a == nil {
		return nil
	}
	var all []Image
	for _, g := range a.Groups {
		all = append(all, g...)
	}
	return all
}

// DisplayText 返回回答或思考在界面上排版的正文：优先返回经核心解析改写后的 RenderedText，
// 其次返回拆出 Markdown 图片后的正文，否则返回原 Text。
func (it Item) DisplayText() string {
	if it.RenderedText != "" {
		return it.RenderedText
	}
	if it.AnswerImages != nil {
		return it.AnswerImages.Text
	}
	return it.Text
}

// Running 报告工作组里还有没有在跑的一步。
func (it Item) Running() bool {
	for _, s := range it.Steps {
		if s.Running() {
			return true
		}
	}
	return false
}

// Said 是 notice 用界面语言 locale 说出来的文字，取字规则见 `locales.Msg.InOr`。
func (it Item) Said(locale string) string {
	return locales.Msg{Key: it.Code, Args: it.Args}.InOr(locale, it.Text)
}

func isCompactionCode(code string) bool {
	switch code {
	case "noticeCompacted", "noticeAutoCompacted", "noticeCompactedFrom", "noticeAutoCompactedFrom":
		return true
	}
	return false
}

// IsCompactionNotice 报告条目是否为纯成功态上下文压缩提示（失败走普通出错提示，进行中留在状态栏）。
func (it Item) IsCompactionNotice() bool {
	return it.Kind == Notice && !it.Error && (it.Compaction != nil || isCompactionCode(it.Code))
}

// StepKind 是工作组里一步的种类。
type StepKind string

const (
	Thinking StepKind = "thinking"
	Tool     StepKind = "tool"
)

// ToolStatus 是工具调用的状态。
type ToolStatus string

const (
	ToolRunning    ToolStatus = "running"
	ToolInProgress ToolStatus = "in_progress"
	ToolSuccess    ToolStatus = "success"
	ToolFailed     ToolStatus = "failed"
)

// ToolLocation 表示工具调用涉及的精确文件位置（含可选 1-based 行号）。
type ToolLocation struct {
	Path string `json:"path"`
	Line *int   `json:"line,omitempty"`
}

// ToolTerminalBlock 表示工具调用携带的实时或终态终端块。
type ToolTerminalBlock struct {
	TerminalID  string `json:"terminal_id"`
	Command     string `json:"command,omitempty"`
	Cwd         string `json:"cwd,omitempty"`
	Output      string `json:"output,omitempty"`
	OutputDelta string `json:"output_delta,omitempty"`
	Truncated   bool   `json:"truncated,omitempty"`
	ExitCode    *int   `json:"exit_code,omitempty"`
	Signal      string `json:"signal,omitempty"`
	Running     bool   `json:"running,omitempty"`
}

// Step 是工作组里的一步：一段思考，或一次工具调用。
type Step struct {
	Kind StepKind `json:"kind"`
	ID   string   `json:"id"`
	// 思考：Text 是想的内容，Thinking 是还在想，Live 表示该步由当前实时流创建（历史回放恒为 false），
	// Seconds 是想了几秒（只有实时看着它想完的才知道，否则为 nil），ThoughtTokens 是独立思考 token 数（实时与磁盘口径一致）。
	Text          string `json:"text"`
	Thinking      bool   `json:"running"`
	Live          bool   `json:"live,omitempty"`
	Seconds       *int   `json:"seconds"`
	ThoughtTokens int64  `json:"thought_tokens,omitempty"`
	// Preview 是还在想时折叠起来的那一行（见 LivePreview），交给手机版时才填。
	Preview string `json:"preview,omitempty"`
	// 工具调用：Name 是工具名，Input 是原始参数 JSON（还没收到时为 nil，有没有参数用 HasInput 判断），Result 是结果的文字，Images 是结果里的图，
	// Diff / Diffs 是改文件的工具改了什么、该怎么画（核心算好的），Locations / Terminals 完整透传文件位置与终端块。
	Name      string              `json:"name"`
	Input     json.RawMessage     `json:"input"`
	Status    ToolStatus          `json:"status"`
	Result    string              `json:"result"`
	Images    []Image             `json:"images"`
	Diff      *Diff               `json:"diff"`
	Diffs     []Diff              `json:"diffs,omitempty"`
	Locations []ToolLocation      `json:"locations,omitempty"`
	Terminals []ToolTerminalBlock `json:"terminals,omitempty"`
	// Clipped：参数里有长字符串被核心截断了（会话记录里读来的，截断处是 "\n…"），改文件的对比只画得出一部分。
	Clipped bool `json:"clipped"`
	// Subagent：这一步起了子代理（发起子代理的工具，或在子代理里跑的技能），点了进子代理查看页。核心定的，界面不看工具名。
	Subagent bool `json:"subagent"`
	// StartedAt、EndedAt：工具调用开始和结束的时刻（Unix 毫秒），0 表示未知或还没结束。
	StartedAt int64 `json:"started_at"`
	EndedAt   int64 `json:"ended_at"`
	// ResultCode、ResultArgs：结果是核心自己写的（已中断、已跳过、! 命令没有输出或退出码不为 0）时它的种类码和参数，
	// 按界面语言出字（ResultSaid）；Result 是源语言
	ResultCode string         `json:"result_code"`
	ResultArgs map[string]any `json:"result_args"`
	// Icon、Title、TitleCode、TitleArgs、PhoneTool、PhoneArgs：工具调用在列表里的样子，核心算的（helper/transcript 的 Look），
	// 界面照着画、不认工具名。Icon 是图标类别；Title 是源语言的一行标题，有种类码时按界面语言出字（TitleSaid）；
	// PhoneTool 是手机工具去掉前缀后的名字，PhoneArgs 是它的参数不在 Input 顶层时的那份。
	Icon      string         `json:"icon"`
	Title     string         `json:"title"`
	TitleCode string         `json:"title_code"`
	TitleArgs map[string]any `json:"title_args"`
	PhoneTool string         `json:"phone_tool"`
	PhoneArgs map[string]any `json:"phone_args"`
	// Path 是读写文件工具操作的文件路径（Read、Write、Edit、MultiEdit 等），别的不填。
	Path string `json:"path"`
	// HasDetail 为真表示核心里保留着展开后的详情文本，客户端点开时再按 conv.tool_detail 懒加载。
	HasDetail bool `json:"has_detail,omitempty"`
	// ResultInDetail 表示详情包含最终结果，加载成功后替换预览。
	ResultInDetail bool `json:"result_in_detail,omitempty"`
	// DetailVer 是精简推送下工具详情与延迟 Diff 的版本指纹，用于区分同步骤同状态的中间更新与终稿。
	DetailVer string `json:"detail_ver,omitempty"`
	// Act 是这一步属于哪类操作，Timeline 按它合并相邻的同类步骤；Hint 是标题旁的小字（命令有说明时是命令本身）；
	// Outcome 是结果的一句话，取字用 OutcomeSaid。
	Act     string `json:"act,omitempty"`
	Hint    string `json:"hint,omitempty"`
	Outcome string `json:"outcome,omitempty"`
	// Swarm：这一步给协同工作板加了成员（核心定的），对话里第一次出现的地方留一行记录。
	Swarm bool `json:"swarm,omitempty"`
	// LiveOutput：这一步此刻可通过 conv.task_output 旁路实时查看尾日志（核心定的）。
	LiveOutput bool `json:"live_output,omitempty"`
	// ExitCode：命令非零退出时的退出码；成功、运行中或非命令步骤为 nil。
	ExitCode *int `json:"exit_code,omitempty"`
	// FileActivity：5 类只读文件工具（read/grep/glob/list_directory/stat）的轻量计数元数据（<120B）。
	FileActivity *FileActivity `json:"file_activity,omitempty"`
	// FileActivityPreview：只读文件工具在步骤内联携带结果（Result != "" && !ResultInDetail）时由核心预解析的头尾预览（<=10 行）。
	FileActivityPreview *FileActivityView `json:"file_activity_preview,omitempty"`
	// GuiNeedsUser、GuiStandbyID、GuiStandbyName：run_gui_task 精简推送下保留的终态与备用视觉端点字段（对应 helper/transcript.Look）。
	GuiNeedsUser   bool   `json:"gui_needs_user,omitempty"`
	GuiStandbyID   string `json:"gui_standby_id,omitempty"`
	GuiStandbyName string `json:"gui_standby_name,omitempty"`
}

// FileActivityKind 标识 5 类只读文件工具（stat 协议预留）。
type FileActivityKind string

const (
	FileActivityRead    FileActivityKind = "read"
	FileActivityGrep    FileActivityKind = "grep"
	FileActivityGlob    FileActivityKind = "glob"
	FileActivityListDir FileActivityKind = "list_directory"
	FileActivityStat    FileActivityKind = "stat"
)

// FileActivity 是 5 类只读文件工具的轻量计数元数据（对应 helper/transcript.FileActivity）。
type FileActivity struct {
	Kind       FileActivityKind `json:"kind"`
	StartLine  int              `json:"start_line,omitempty"`
	EndLine    int              `json:"end_line,omitempty"`
	TotalLines int              `json:"total_lines,omitempty"`
	MatchCount int              `json:"match_count,omitempty"`
	FileCount  int              `json:"file_count,omitempty"`
	EntryCount int              `json:"entry_count,omitempty"`
	Truncated  bool             `json:"truncated,omitempty"`
}

// FileActivityReadLine 是 read 工具输出解析出的一行源码及行号（对应 helper/transcript.FileActivityReadLine）。
type FileActivityReadLine = transcript.FileActivityReadLine

// FileActivityGrepEntry 是 grep 工具输出解析出的一条命中（对应 helper/transcript.FileActivityGrepEntry）。
type FileActivityGrepEntry = transcript.FileActivityGrepEntry

// FileActivityDirEntry 是 list_directory 输出解析出的单个目录或文件项（对应 helper/transcript.FileActivityDirEntry）。
type FileActivityDirEntry = transcript.FileActivityDirEntry

// FileActivityStatField 是 stat 工具输出解析出的一行键值对（对应 helper/transcript.FileActivityStatField）。
type FileActivityStatField = transcript.FileActivityStatField

// FileActivityView 是 5 类只读文件工具输出经核心统一解析后的结构化视图（对应 helper/transcript.FileActivityView）。
// Omitted == 0 表示完整列表；Omitted > 0 表示切片 [:HeadCount] 为头部、[HeadCount:] 为尾部，中间省略 Omitted 项。
type FileActivityView struct {
	Kind        FileActivityKind        `json:"kind"`
	Empty       bool                    `json:"empty,omitempty"`
	ReadLines   []FileActivityReadLine  `json:"read_lines,omitempty"`
	GrepEntries []FileActivityGrepEntry `json:"grep_entries,omitempty"`
	GlobPaths   []string                `json:"glob_paths,omitempty"`
	DirEntries  []FileActivityDirEntry  `json:"dir_entries,omitempty"`
	StatFields  []FileActivityStatField `json:"stat_fields,omitempty"`
	HeadCount   int                     `json:"head_count,omitempty"`
	Omitted     int                     `json:"omitted,omitempty"`
}

// Clone 深拷贝 FileActivityView 及其全部切片；nil 时返回 nil。
func (v *FileActivityView) Clone() *FileActivityView {
	if v == nil {
		return nil
	}
	return &FileActivityView{
		Kind:        v.Kind,
		Empty:       v.Empty,
		ReadLines:   slices.Clone(v.ReadLines),
		GrepEntries: slices.Clone(v.GrepEntries),
		GlobPaths:   slices.Clone(v.GlobPaths),
		DirEntries:  slices.Clone(v.DirEntries),
		StatFields:  slices.Clone(v.StatFields),
		HeadCount:   v.HeadCount,
		Omitted:     v.Omitted,
	}
}

// EstimateBytes 估算 FileActivityView 占用的近似内存字节数，供跨会话缓存预算淘汰使用；nil 时返回 0。
func (v *FileActivityView) EstimateBytes() int {
	if v == nil {
		return 0
	}
	n := 64 + len(v.Kind)
	for _, ln := range v.ReadLines {
		n += len(ln.Text) + 24
	}
	for _, e := range v.GrepEntries {
		n += len(e.Path) + len(e.Text) + 32
	}
	for _, p := range v.GlobPaths {
		n += len(p) + 16
	}
	for _, e := range v.DirEntries {
		n += len(e.Name) + len(e.Meta) + len(e.Raw) + 32
	}
	for _, f := range v.StatFields {
		n += len(f.Key) + len(f.Value) + 24
	}
	return n
}

// ParseFileActivityView 委托核心 transcript.ParseFileActivityView 解析 5 类只读文件工具输出，
// 避免在 hub 或桌面端重复维护 CLI 输出正则与头部剥离逻辑。
func ParseFileActivityView(kind FileActivityKind, body string, startLine int, previewOnly bool) *FileActivityView {
	tv := transcript.ParseFileActivityView(transcript.FileActivityKind(kind), body, startLine, previewOnly)
	if tv == nil {
		return nil
	}
	return &FileActivityView{
		Kind:        FileActivityKind(tv.Kind),
		Empty:       tv.Empty,
		ReadLines:   tv.ReadLines,
		GrepEntries: tv.GrepEntries,
		GlobPaths:   tv.GlobPaths,
		DirEntries:  tv.DirEntries,
		StatFields:  tv.StatFields,
		HeadCount:   tv.HeadCount,
		Omitted:     tv.Omitted,
	}
}

// Compaction 是上下文压缩成功提示携带的轻量元信息（对应 helper/transcript.Compaction）。
type Compaction struct {
	Trigger                  string `json:"trigger,omitempty"`
	PreTokens                *int64 `json:"pre_tokens,omitempty"`
	PostTokens               *int64 `json:"post_tokens,omitempty"`
	PostTokensExcludesSystem bool   `json:"post_tokens_excludes_system,omitempty"`
	CoveredTurns             int    `json:"covered_turns,omitempty"`
	HasSummary               bool   `json:"has_summary,omitempty"`
}

// LivePreview 是还在想的这一步折叠起来时露出的最新一句，已去掉 Markdown 标记；想完了或不是思考时为空。
func (s Step) LivePreview() string {
	if s.Kind != Thinking || !s.Thinking {
		return ""
	}
	return sessionproto.ThinkingPreviewLine(s.Text)
}

// ResultSaid 是结果用界面语言 locale 说出来的文字：工具的原文没有种类码，取字规则见 `locales.Msg.InOr`。
func (s Step) ResultSaid(locale string) string {
	return locales.Msg{Key: s.ResultCode, Args: s.ResultArgs}.InOr(locale, s.Result)
}

// TitleSaid 是工具调用的标题用界面语言 locale 说出来的文字：命令说明、MCP 工具名这类原文没有种类码，取字规则见 `locales.Msg.InOr`。
func (s Step) TitleSaid(locale string) string {
	return locales.Msg{Key: s.TitleCode, Args: s.TitleArgs}.InOr(locale, s.Title)
}

// Running 报告这一步还在进行：思考还在想，或工具还在跑（含实时 in_progress）。
func (s Step) Running() bool {
	if s.Kind == Thinking {
		return s.Thinking
	}
	return s.Status == ToolRunning || s.Status == ToolInProgress
}

// LastRunningStep 扫描工作组步骤，返回最后一个仍在进行的步骤指针（无则为 nil）与工具步骤总数。
func LastRunningStep(steps []Step) (running *Step, toolCount int) {
	for i := range steps {
		if steps[i].Kind == Tool {
			toolCount++
		}
		if steps[i].Running() {
			running = &steps[i]
		}
	}
	return running, toolCount
}

// ElapsedMs 返回步骤的已执行或总耗时（毫秒）：工具与思考还在跑时算到 now，已完成工具算到 EndedAt；没有起止时刻时 ok 为假。
func (s Step) ElapsedMs(now int64) (int64, bool) {
	if s.StartedAt <= 0 {
		return 0, false
	}
	if s.Running() {
		return max(now-s.StartedAt, 0), true
	}
	if s.Kind != Tool || s.EndedAt <= 0 || s.EndedAt < s.StartedAt {
		return 0, false
	}
	return s.EndedAt - s.StartedAt, true
}

// HasInput 报告工具参数是否为非空 JSON 对象（排除 nil、null 与含任意空白的空对象 {}）。
func (s Step) HasInput() bool {
	trimmed := bytes.TrimSpace(s.Input)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return false
	}
	if len(trimmed) >= 2 && trimmed[0] == '{' && trimmed[len(trimmed)-1] == '}' &&
		len(bytes.TrimSpace(trimmed[1:len(trimmed)-1])) == 0 {
		return false
	}
	return true
}

// ImageKind 是图片从哪来。
type ImageKind string

const (
	Inline  ImageKind = "inline"  // 实时收到的，带着数据
	Session ImageKind = "session" // 会话记录里的，只有位置，要另外取
	// File 是回答的 Markdown 里写的主机本地图片路径（核心拆出并附带文件版本 Version）。
	File ImageKind = "file"
	// Remote 是回答的 Markdown 里写的网络图片（http/https 网址）。
	Remote ImageKind = "remote"
	// Linked 保留给调用方直接按网址/路径构造的场景（等价于 Remote 或 File）。
	Linked ImageKind = "linked"
)

// Image 是聊天里的一张图。
type Image struct {
	Kind    ImageKind `json:"kind"`
	Key     string    `json:"key,omitempty"`     // inline：缓存键
	Data    string    `json:"data,omitempty"`    // inline：base64
	File    string    `json:"file,omitempty"`    // session：会话记录的路径
	Ref     string    `json:"ref,omitempty"`     // session：在记录里的位置
	Path    string    `json:"path,omitempty"`    // file：主机上的路径
	URL     string    `json:"url,omitempty"`     // remote / linked：网址或路径
	Version string    `json:"version,omitempty"` // file：文件修改时刻与大小版本
	// Original：用户消息里这张图是 Files 里这一项（传上去的图片文件）的缩小图，两者画成一张；单独的图是空的。
	Original string `json:"original,omitempty"`
	// ReadFrom：这张图是读图片的工具（Read 一类）读到的，读的是这个文件（核心标的）。回答里写的图片路径读不到时拿它找这张图代替。
	ReadFrom string `json:"read_from,omitempty"`
	// MaxEdge：session 图只要缩略图时最长边最多多少像素（sessions.image 的 max_edge），核心推来的条目里没有；0 是原图。
	MaxEdge int `json:"max_edge,omitempty"`
	// MinEdge：session 图只要缩略图时短边至少多少像素（sessions.image 的 min_edge），核心推来的条目里没有；0 表示不按短边限制。
	MinEdge int `json:"min_edge,omitempty"`
}

// Thumbnail 是这张会话或主机图片最长边不超过 maxEdge 像素的缩略图（别的种类原样）：和原图分开取、分开缓存。
func (im Image) Thumbnail(maxEdge int) Image {
	if im.Kind == Session || im.Kind == File {
		im.MaxEdge = maxEdge
	}
	return im
}

// ThumbnailMinEdge 是这张会话或主机图片短边不少于 minEdge、最长边不超过 maxEdge 像素的缩略图（别的种类原样）。
func (im Image) ThumbnailMinEdge(minEdge, maxEdge int) Image {
	if im.Kind == Session || im.Kind == File {
		im.MinEdge = minEdge
		im.MaxEdge = maxEdge
	}
	return im
}

func appendThumbEdgeKey(base string, minEdge, maxEdge int) string {
	if minEdge > 0 {
		if maxEdge > 0 {
			return base + "@min" + strconv.Itoa(minEdge) + "-max" + strconv.Itoa(maxEdge)
		}
		return base + "@min" + strconv.Itoa(minEdge)
	}
	if maxEdge > 0 {
		return base + "@" + strconv.Itoa(maxEdge)
	}
	return base
}

// CacheKey 是认这张图的键：同一张图在列表里出现几次、条目被整份换掉，都只取一次；
// file 类型带 Version 时纳入缓存键，文件被覆写后自动失效刷新。
func (im Image) CacheKey() string {
	switch im.Kind {
	case Inline:
		return "inline:" + im.Key
	case File:
		base := "file:" + im.Path
		if im.Version != "" {
			base += "@" + im.Version
		}
		return appendThumbEdgeKey(base, im.MinEdge, im.MaxEdge)
	case Remote:
		return "remote:" + im.URL
	case Linked:
		if im.Version != "" {
			return "linked:" + im.URL + "@" + im.Version
		}
		return "linked:" + im.URL
	}
	return appendThumbEdgeKey("session:"+im.File+"#"+im.Ref, im.MinEdge, im.MaxEdge)
}

// Remote：网络上的图（remote，或 linked 的 http、https 网址）。取它会把这台设备的 IP 交给对方服务器，显示前先等用户点一下。
func (im Image) Remote() bool {
	if im.Kind == Remote {
		return true
	}
	return im.Kind == Linked && (strings.HasPrefix(im.URL, "https://") || strings.HasPrefix(im.URL, "http://"))
}

// FilePath 返回这张图对应的主机文件路径（file 类型为 Path，本地 linked 类型为 URL）；其余种类返回空串。
func (im Image) FilePath() string {
	if im.Kind == File {
		return im.Path
	}
	if im.Kind == Linked && !im.Remote() {
		return im.URL
	}
	return ""
}

// Diff 是一次改文件的工具调用改了什么、该怎么画，核心算好的（helper/transcript 的 Diff）：工具给了 structuredPatch 时照它，
// 没给时核心按工具名和参数对比出来。界面照着画，不认工具名。
type Diff struct {
	// Path 是改的那个文件。
	Path string `json:"path"`
	// Created：画成新文件，Hunks 是整份内容；Overwrite：整份重写了已有的文件；都不是时是改了其中几处。
	Created   bool `json:"created"`
	Overwrite bool `json:"overwrite"`
	// Numbered：行号是文件里的真实行号；为假时行号只是两段新旧文字里的，不显示。
	Numbered bool `json:"numbered"`
	// Truncated：参数被截断过，对比只到截断处。ReplaceAll：文件里所有相同的片段都换了。
	Truncated  bool `json:"truncated"`
	ReplaceAll bool `json:"replace_all"`
	// Added、Removed、LineCount：核心在摘要模式下预填的统计行数；Deferred 为真时 Hunks 为空，展开时经 tool_detail 按需拉取。
	Added     int    `json:"added"`
	Removed   int    `json:"removed"`
	LineCount int    `json:"line_count"`
	Deferred  bool   `json:"deferred"`
	Hunks     []Hunk `json:"hunks"`
}

// Clone 深拷贝 Diff 及其全部 Hunks 与行切片；nil 时返回 nil。
func (d *Diff) Clone() *Diff {
	if d == nil {
		return nil
	}
	cp := *d
	if len(d.Hunks) > 0 {
		hunks := make([]Hunk, len(d.Hunks))
		for i, hk := range d.Hunks {
			hk.Lines = slices.Clone(hk.Lines)
			hunks[i] = hk
		}
		cp.Hunks = hunks
	}
	return &cp
}

// EstimateBytes 估算 Diff 占用的近似内存字节数，供跨会话缓存预算淘汰使用；nil 时返回 0。
func (d *Diff) EstimateBytes() int {
	if d == nil {
		return 0
	}
	n := len(d.Path) + 64
	for _, hk := range d.Hunks {
		for _, ln := range hk.Lines {
			n += len(ln.Text) + 32
		}
	}
	return n
}

// Hunk 是一段连续的改动连同上下文。
type Hunk struct {
	Lines []Line `json:"lines"`
}

func hunkGapBy(prev, next Hunk, lineNo func(Line) int) (int, bool) {
	p := 0
	for i := len(prev.Lines) - 1; i >= 0; i-- {
		if n := lineNo(prev.Lines[i]); n > 0 {
			p = n
			break
		}
	}
	n := 0
	for i := range next.Lines {
		if ln := lineNo(next.Lines[i]); ln > 0 {
			n = ln
			break
		}
	}
	if p > 0 && n > 0 {
		return max(n-p-1, 0), true
	}
	return 0, false
}

// HunkGapLines 计算两个相邻 hunk 之间被省略的未改动行数（跨端纯函数）：
// 仅在 numbered 为真时计算；优先用新文件行号（New），若任一段为纯删除 hunk（无 New>0 行）则回退旧文件行号（Old）。
func HunkGapLines(prev, next Hunk, numbered bool) int {
	if !numbered || len(prev.Lines) == 0 || len(next.Lines) == 0 {
		return 0
	}
	if gap, ok := hunkGapBy(prev, next, func(l Line) int { return l.New }); ok {
		return gap
	}
	gap, _ := hunkGapBy(prev, next, func(l Line) int { return l.Old })
	return gap
}

// LineKind 是对比里一行的种类。
type LineKind string

const (
	Context LineKind = "context"
	Added   LineKind = "added"
	Removed LineKind = "removed"
)

// Line 是对比里的一行。Old、New 是它在原文件、新文件里的行号（从 1 起），不适用时为 0。
type Line struct {
	Kind LineKind `json:"kind"`
	Text string   `json:"text"`
	Old  int      `json:"old"`
	New  int      `json:"new"`
}

// Decode 解码一份条目列表（JSON 数组）。
func Decode(data []byte) ([]Item, error) {
	var list []Item
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("解码聊天条目：%w", err)
	}
	return list, nil
}

// Append 是单条流式文本/思考的追加增量（conv.items 的 append 字段）：
// 把下标 at 处 ID 一致的条目的 Text 追加 Text；StepID 非空时追加到该工作组对应思考步骤的 Text。
type Append struct {
	ID     string `json:"id"`
	StepID string `json:"step_id,omitempty"`
	Text   string `json:"text"`
	// Preview 是追加到 StepID 那一步思考以后的 Step.Preview，同样只在交给手机版时填。
	Preview string `json:"preview,omitempty"`
}

// Splice 把 list 从下标 at 起的 remove 项换成 add，返回新的列表；不改 list 本身。
// at、remove 超出列表时返回错误（推送和本地的列表对不上了，调用方该整份重取）。
func Splice(list []Item, at, remove int, add []Item) ([]Item, error) {
	if at < 0 || remove < 0 || at > len(list) || remove > len(list)-at {
		return nil, fmt.Errorf("聊天条目的替换越界：从 %d 起去掉 %d 项，列表只有 %d 项", at, remove, len(list))
	}
	out := make([]Item, 0, len(list)-remove+len(add))
	out = append(out, list[:at]...)
	out = append(out, add...)
	return append(out, list[at+remove:]...), nil
}

// ApplyAppend 把单条流式文本/思考追加增量 ap 套到 list[at] 上，返回新的列表；不改 list 本身。
// 下标越界、条目 ID 或步骤不匹配时返回错误（调用方整份重取）。
func ApplyAppend(list []Item, at int, ap Append) ([]Item, error) {
	if at < 0 || at >= len(list) {
		return nil, fmt.Errorf("item append out of range: at=%d len=%d", at, len(list))
	}
	target := list[at]
	if target.ID != ap.ID {
		return nil, fmt.Errorf("item append id mismatch at %d: got %q want %q", at, target.ID, ap.ID)
	}
	if ap.StepID == "" {
		if target.Kind != Answer && target.Kind != Thought {
			return nil, fmt.Errorf("item append invalid kind: %q", target.Kind)
		}
		target.Text += ap.Text
	} else {
		if target.Kind != Work {
			return nil, fmt.Errorf("step append target not work: %q", target.Kind)
		}
		idx := -1
		for i := len(target.Steps) - 1; i >= 0; i-- {
			if target.Steps[i].ID == ap.StepID {
				idx = i
				break
			}
		}
		if idx < 0 || target.Steps[idx].Kind != Thinking {
			return nil, fmt.Errorf("step append missing thinking step %q", ap.StepID)
		}
		steps := slices.Clone(target.Steps)
		steps[idx].Text += ap.Text
		steps[idx].Preview = ap.Preview
		target.Steps = steps
	}
	out := slices.Clone(list)
	out[at] = target
	return out, nil
}

// StepPatchUpdate 描述工作组里单步的整步更新：用 Index 定位已有 Steps 下标并替换为 Step。
type StepPatchUpdate struct {
	Index int  `json:"index"`
	Step  Step `json:"step"`
}

// StepPatch 描述单个工作组条目的增量变更：先按 Updates 替换已有步骤，再把 Append 追加到尾部。
type StepPatch struct {
	ID      string            `json:"id"`
	Updates []StepPatchUpdate `json:"updates,omitempty"`
	Append  []Step            `json:"append,omitempty"`
}

// ApplyStepPatch 把工作组条目内的单步更新与尾部追加 sp 套到 list[at] 上，返回新列表；不改 list 本身。
// 下标越界、条目不是 work、ID 不一致或任一步骤下标越界时在修改前返回错误（调用方整份重取）。
func ApplyStepPatch(list []Item, at int, sp StepPatch) ([]Item, error) {
	if at < 0 || at >= len(list) {
		return nil, fmt.Errorf("step patch out of range: at=%d len=%d", at, len(list))
	}
	target := list[at]
	if target.Kind != Work {
		return nil, fmt.Errorf("step patch target not work: %q", target.Kind)
	}
	if target.ID != sp.ID {
		return nil, fmt.Errorf("step patch id mismatch at %d: got %q want %q", at, target.ID, sp.ID)
	}
	for _, u := range sp.Updates {
		if u.Index < 0 || u.Index >= len(target.Steps) {
			return nil, fmt.Errorf("step patch update index out of range: index=%d len=%d", u.Index, len(target.Steps))
		}
	}
	steps := make([]Step, len(target.Steps), len(target.Steps)+len(sp.Append))
	copy(steps, target.Steps)
	for _, u := range sp.Updates {
		steps[u.Index] = u.Step
	}
	steps = append(steps, sp.Append...)
	target.Steps = steps
	out := slices.Clone(list)
	out[at] = target
	return out, nil
}
