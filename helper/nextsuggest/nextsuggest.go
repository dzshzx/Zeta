// Package nextsuggest 提供净室实现的「下一句建议」隐藏注释协议、系统提示词、
// 建议清洗器与逐字节等价的整段/流式 Markdown 剥离器。
package nextsuggest

import "strings"

const (
	// MarkerPrefix 是单行隐藏建议注释的前缀。
	MarkerPrefix = "<!--zeta-next:"
	// MarkerSuffix 是单行隐藏建议注释的后缀。
	MarkerSuffix = "-->"
	// MaxSuggestionRunes 是清洗后建议文本的最大 rune 长度。
	MaxSuggestionRunes = 240
)

const systemPrompt = `At the very end of your final reply for a turn, outside all code blocks, you may append one single-line HTML comment predicting the user's most likely next message:
<!--zeta-next: MESSAGE-->

Rules:
- Write MESSAGE from the user's perspective in the same language as the conversation, concise (one line, ideally under 120 characters), actionable, and natural to send as-is.
- Place the comment on its own final line with no text after it, and never inside a fenced or inline code block.
- Omit the comment completely when in Plan mode, when asking the user a question or waiting for a decision/confirmation, during conversation compaction, or when there is no clear useful next step.`

// SystemPrompt 返回注入给主会话的系统提示词，指导模型在合适时机于回复末尾输出单行建议注释。
func SystemPrompt() string {
	return systemPrompt
}

const samplePrompt = `Predict the user's single most likely next message in this conversation.

Rules:
- Write from the user's perspective in the same language as the conversation.
- Output only one concise, actionable line (ideally under 120 characters) that is natural to send as-is.
- Do not include quotes, labels, prefixes, HTML comments, markdown wrappers, or any explanation.
- Do not call any tools.
- Output NONE only if the assistant just asked the user a question, is waiting for a decision or confirmation, or there is no clear useful next step.`

// SamplePrompt 返回用于独立采样接口（如 Codex thread/sample）的提示词，不依赖隐藏注释标记。
func SamplePrompt() string {
	return samplePrompt
}

// Strip 从完整 Markdown 文本中剥离代码块之外的合法单行建议注释及其紧邻前置换行，
// 返回清洗后的可见正文与经 Sanitize 处理的最后一条建议（无有效建议时为空串）。
// 其输出与经 Stream.Write + Stream.Flush 任意分片流式处理的结果逐字节严格等价。
func Strip(markdown string) (clean string, suggestion string) {
	if !strings.Contains(markdown, MarkerPrefix) {
		return markdown, ""
	}
	s := Stream{canStartIndentedCode: true}
	var b strings.Builder
	b.Grow(len(markdown))
	s.writeTo(markdown, &b)
	s.flushTo(&b)
	return b.String(), s.Suggestion()
}
