package agystore

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// SwarmMainChannel 是 swarm 共享消息板默认的主频道名。
	SwarmMainChannel = "main"
	// SwarmAllChannels 表示订阅全部频道的通配符。
	SwarmAllChannels = "*"
)

var (
	swarmRoleWorkerRe = regexp.MustCompile(`^(?:narrator|monitor)(?:-\d+)?$`)
	swarmRolePrefixRe = regexp.MustCompile(`^(narrator|monitor)(?:-\d+)?$`)
	swarmChannelRe    = regexp.MustCompile(`^[a-z][a-z0-9-]{0,23}$`)
	swarmReservedCh   = map[string]bool{"main": true, "all": true, "here": true}
)

// SwarmRoleOf 归一化成员角色：显式非 worker 角色原样返回，旧看板中名为 narrator/monitor(-N) 的成员归入对应观察者角色。
func SwarmRoleOf(name, role string) string {
	if role != "" && role != "worker" {
		return role
	}
	if m := swarmRolePrefixRe.FindStringSubmatch(name); len(m) == 2 {
		return m[1]
	}
	return role
}

// IsSwarmRoleWorker 判断成员是否为系统观察者角色（如 narrator、monitor），这类成员不计入任务团队统计和关系图。
func IsSwarmRoleWorker(name, role string) bool {
	r := SwarmRoleOf(name, role)
	return (r != "" && r != "worker" && r != "coordinator") || swarmRoleWorkerRe.MatchString(name)
}

func isSwarmNameRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.In(r, unicode.Nd) || r == '_' || r == '-'
}

func namedToken(lowerText, lowerName string) bool {
	if lowerName == "" {
		return false
	}
	for off := 0; off < len(lowerText); {
		rel := strings.IndexByte(lowerText[off:], '@')
		if rel < 0 {
			return false
		}
		i := off + rel
		off = i + 1
		if i > 0 {
			before, _ := utf8.DecodeLastRuneInString(lowerText[:i])
			if isSwarmNameRune(before) {
				continue
			}
		}
		rest := lowerText[i+1:]
		if !strings.HasPrefix(rest, lowerName) {
			continue
		}
		j := i + 1 + len(lowerName)
		if j >= len(lowerText) {
			return true
		}
		next, _ := utf8.DecodeRuneInString(lowerText[j:])
		if !isSwarmNameRune(next) {
			return true
		}
	}
	return false
}

// splitCopyPrefix 拆分 "<prefix>-<digits>" 形式的成员副本名；不匹配时返回空串。
func splitCopyPrefix(lowerName string) string {
	dash := strings.LastIndexByte(lowerName, '-')
	if dash <= 0 || dash == len(lowerName)-1 {
		return ""
	}
	for i := dash + 1; i < len(lowerName); i++ {
		if lowerName[i] < '0' || lowerName[i] > '9' {
			return ""
		}
	}
	return lowerName[:dash]
}

func namedMention(lowerText, lowerName string) bool {
	if namedToken(lowerText, lowerName) {
		return true
	}
	if prefix := splitCopyPrefix(lowerName); prefix != "" {
		return namedToken(lowerText, prefix)
	}
	return false
}

// ParseSwarmMentions 按官方看板规则（channels.mjs / board/mentions.go）解析帖子中的 @名字（含 <prefix>-<digits> 前缀匹配）与 @all。
func ParseSwarmMentions(text string, names []string) (mentions []string, all bool) {
	lower := strings.ToLower(text)
	for _, n := range names {
		if namedMention(lower, strings.ToLower(n)) {
			mentions = append(mentions, n)
		}
	}
	return mentions, namedMention(lower, "all")
}

func mentionsMember(text, name string) bool {
	lower := strings.ToLower(text)
	return namedMention(lower, strings.ToLower(name)) || namedMention(lower, "all")
}

// ParseSwarmChannelMentions 按官方看板规则解析帖子中的 @#频道 提及（小写、去重、按首次出现顺序，含 main）。
func ParseSwarmChannelMentions(text string) []string {
	lower := strings.ToLower(text)
	var out []string
	seen := map[string]bool{}
	for off := 0; off < len(lower); {
		rel := strings.Index(lower[off:], "@#")
		if rel < 0 {
			break
		}
		i := off + rel
		off = i + 2
		if i > 0 {
			before, _ := utf8.DecodeLastRuneInString(lower[:i])
			if isSwarmNameRune(before) {
				continue
			}
		}
		j := i + 2
		for j < len(lower) {
			r, size := utf8.DecodeRuneInString(lower[j:])
			if !isSwarmNameRune(r) {
				break
			}
			j += size
		}
		name := lower[i+2 : j]
		if (name == SwarmMainChannel || (swarmChannelRe.MatchString(name) && !swarmReservedCh[name])) && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func isSeqRefPrevExcluded(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' || r == '&' || r == '#' || r == '/' || r == '-'
}

func isSeqRefNextExcluded(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' || r == '-'
}

// ParseSwarmSeqRefs 按官方看板规则（app.js CITATION_RE）解析帖子中的 #序号 引用，去重并保持首次出现顺序。
func ParseSwarmSeqRefs(text string) []int {
	var out []int
	seen := map[int]bool{}
	for off := 0; off < len(text); {
		rel := strings.IndexByte(text[off:], '#')
		if rel < 0 {
			break
		}
		i := off + rel
		off = i + 1
		if i > 0 {
			before, _ := utf8.DecodeLastRuneInString(text[:i])
			if isSeqRefPrevExcluded(before) {
				continue
			}
		}
		start := i + 1
		if start >= len(text) || text[start] < '1' || text[start] > '9' {
			continue
		}
		end := start + 1
		for end < len(text) && end-start < 9 && text[end] >= '0' && text[end] <= '9' {
			end++
		}
		if end < len(text) {
			next, _ := utf8.DecodeRuneInString(text[end:])
			if isSeqRefNextExcluded(next) {
				continue
			}
		}
		seq, err := strconv.Atoi(text[start:end])
		if err != nil || seq <= 0 || seen[seq] {
			continue
		}
		seen[seq] = true
		out = append(out, seq)
	}
	return out
}

func messageChannel(m rawBoardMsg) string {
	if m.Channel != "" {
		return m.Channel
	}
	return SwarmMainChannel
}

func effectiveChannels(role string, set *[]string, name string) []string {
	if set != nil {
		return *set
	}
	switch role {
	case "coordinator", "narrator", "monitor":
		return []string{SwarmAllChannels}
	}
	if (role == "" || role == "worker") && swarmRoleWorkerRe.MatchString(name) {
		return []string{SwarmAllChannels}
	}
	return nil
}

func controlTouches(c *SwarmControl, name string) bool {
	if c == nil || (c.Op != "subscribe" && c.Op != "unsubscribe") {
		return false
	}
	return slices.Contains(c.Members, name)
}

func storedChannelSet(m map[string]*[]string, name string) *[]string {
	if m == nil {
		return nil
	}
	return m[name]
}

// buildChannelRegistry 从 board.jsonl 的控制消息重建频道注册表（保持创建顺序）。
func buildChannelRegistry(msgs []rawBoardMsg) []SwarmChannel {
	var order []string
	byName := map[string]*SwarmChannel{}
	for _, m := range msgs {
		c := m.Control
		if c == nil || c.Channel == "" {
			continue
		}
		switch c.Op {
		case "create":
			if _, ok := byName[c.Channel]; !ok {
				order = append(order, c.Channel)
				byName[c.Channel] = &SwarmChannel{
					Name:      c.Channel,
					Topic:     c.Topic,
					CreatedBy: m.Agent,
					Archived:  false,
				}
			}
		case "archive":
			e, ok := byName[c.Channel]
			if !ok {
				order = append(order, c.Channel)
				e = &SwarmChannel{Name: c.Channel}
				byName[c.Channel] = e
			}
			e.Archived = true
		}
	}
	if len(order) == 0 {
		return nil
	}
	out := make([]SwarmChannel, 0, len(order))
	for _, name := range order {
		out = append(out, *byName[name])
	}
	return out
}

// currentMemberChannels 还原成员当前存储的频道集合：以日志中最后一条涉及该成员的控制消息为准，否则沿用 members.json 缓存。
func currentMemberChannels(name string, stored *[]string, msgs []rawBoardMsg) *[]string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if controlTouches(msgs[i].Control, name) {
			return storedChannelSet(msgs[i].Control.Next, name)
		}
	}
	return stored
}

// memberChannelsAt 返回成员在每条消息时刻生效的存储频道集合（与 msgs 等长）。
func memberChannelsAt(name string, current *[]string, msgs []rawBoardMsg) []*[]string {
	set := current
	for _, m := range msgs {
		if controlTouches(m.Control, name) {
			set = storedChannelSet(m.Control.Prev, name)
			break
		}
	}
	out := make([]*[]string, len(msgs))
	for i, m := range msgs {
		if controlTouches(m.Control, name) {
			set = storedChannelSet(m.Control.Next, name)
		}
		out[i] = set
	}
	return out
}

// activeChannelsAt 返回每条消息时刻某个频道是否处于活跃状态的判定函数切片。
func activeChannelsAt(registry []SwarmChannel, msgs []rawBoardMsg) []func(string) bool {
	out := make([]func(string) bool, len(msgs))
	if len(registry) == 0 {
		return out
	}
	reg := make(map[string]SwarmChannel, len(registry))
	for _, ch := range registry {
		reg[ch.Name] = ch
	}
	created := map[string]int{}
	archived := map[string]int{}
	for _, m := range msgs {
		c := m.Control
		if c == nil || c.Channel == "" {
			continue
		}
		switch c.Op {
		case "create":
			created[c.Channel] = m.Seq
		case "archive":
			archived[c.Channel] = m.Seq
		}
	}
	for i, m := range msgs {
		seq := m.Seq
		out[i] = func(chName string) bool {
			ch, ok := reg[chName]
			if !ok {
				return false
			}
			if cSeq, hasCreate := created[chName]; hasCreate && seq < cSeq {
				return false
			}
			if ch.Archived {
				aSeq, hasArchive := archived[chName]
				return hasArchive && seq < aSeq
			}
			return true
		}
	}
	return out
}

func mentionsInChannel(text, name string, set []string, active func(string) bool) bool {
	if mentionsMember(text, name) {
		return true
	}
	if active == nil {
		return false
	}
	hasAll := slices.Contains(set, SwarmAllChannels)
	for _, c := range ParseSwarmChannelMentions(text) {
		if c != SwarmMainChannel && (hasAll || slices.Contains(set, c)) && active(c) {
			return true
		}
	}
	return false
}

func seesMessageIn(name string, set []string, m rawBoardMsg, active func(string) bool) bool {
	ch := messageChannel(m)
	if ch == SwarmMainChannel || m.Agent == name {
		return true
	}
	if slices.Contains(set, SwarmAllChannels) || slices.Contains(set, ch) {
		return true
	}
	return mentionsInChannel(m.Text, name, set, active)
}

// visibleUnreadCount 按 channels.mjs 的 visibleUnread 规则统计成员在 lastRead 之后可见且计入未读的帖子数。
func visibleUnreadCount(name, role string, current *[]string, msgs []rawBoardMsg, lastRead int, registry []SwarmChannel) int {
	sets := memberChannelsAt(name, current, msgs)
	active := activeChannelsAt(registry, msgs)
	n := 0
	for i, m := range msgs {
		if m.Control != nil || m.Seq <= lastRead {
			continue
		}
		eff := effectiveChannels(role, sets[i], name)
		if seesMessageIn(name, eff, m, active[i]) {
			n++
		}
	}
	return n
}
