package prompt

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

var recommendedPrefixRe = regexp.MustCompile(`(?i)^\s*[(\x{FF08}]\s*(?:Recommended|推荐)\s*[)\x{FF09}]\s*`)

const maxHeadlineRunesBeforeColon = 36

// parseOptionPresentation 从原始选项文案拆出展示用的短标题、副说明与推荐标记，不改动回传给上游的原始 Label。
// 当原文既无推荐前缀也无「短标题：长说明」结构时返回零值，由客户端直接显示 Label / Description。
func parseOptionPresentation(rawLabel, rawDescription string) (title, detail string, recommended bool) {
	trimmed := strings.TrimSpace(rawLabel)
	body := trimmed
	if loc := recommendedPrefixRe.FindStringIndex(trimmed); loc != nil {
		recommended = true
		body = strings.TrimSpace(trimmed[loc[1]:])
	}

	explicitDesc := strings.TrimSpace(rawDescription)
	if explicitDesc != "" {
		if recommended {
			return body, explicitDesc, true
		}
		return "", "", false
	}

	if idx := strings.Index(body, "："); idx > 0 {
		head := strings.TrimSpace(body[:idx])
		tail := strings.TrimSpace(body[idx+len("："):])
		headRunes := utf8.RuneCountInString(head)
		if headRunes >= 2 && headRunes <= maxHeadlineRunesBeforeColon && tail != "" {
			return head, tail, recommended
		}
	}

	if recommended {
		return body, "", true
	}
	return "", "", false
}

// DisplayTitle 返回界面展示用的短标题；未拆分时回退原始 Label。
func (o Option) DisplayTitle() string {
	if o.Title != "" {
		return o.Title
	}
	return o.Label
}

// DisplayDetail 返回界面展示用的副说明；未拆分时回退原始 Description。
func (o Option) DisplayDetail() string {
	if o.Detail != "" {
		return o.Detail
	}
	return o.Description
}
