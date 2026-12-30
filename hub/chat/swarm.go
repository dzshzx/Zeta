package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dzshzx/Zeta/helper/coreapi"
	corelocales "github.com/dzshzx/Zeta/helper/locales"
	"github.com/dzshzx/Zeta/hub/locales"
)

// 协同工作板告警严重度取值（供两端统一着色与状态归类；stuck 表示长时间无进展，橙点提示但不计入额度用完）。
const (
	SwarmAlertSeverityError   = "error"
	SwarmAlertSeverityWarning = "warning"
	SwarmAlertSeverityStuck   = "stuck"
)

// 协同工作板消息正文词法片段种类（行内代码、@提及、有效 #序号引用、普通文本）。
const (
	SwarmTokenPlain      = "plain"
	SwarmTokenInlineCode = "code"
	SwarmTokenMention    = "mention"
	SwarmTokenSeqRef     = "seq_ref"
)

// SwarmTextToken 是协同工作板消息正文拆出的单个词法片段。
type SwarmTextToken struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
	Seq  int    `json:"seq,omitempty"`
}

// SwarmBoardMessage 是看板快照中的单条帖子，在核心结构上附带预切分好的正文词法片段与短时间。
type SwarmBoardMessage struct {
	coreapi.SwarmMessage
	Tokens    []SwarmTextToken `json:"tokens,omitempty"`
	ShortTime string           `json:"shortTime,omitempty"`
}

// SwarmBoardAlert 是看板快照中的单条告警，附带归并严重度并补齐可跳转成员会话号。
type SwarmBoardAlert struct {
	coreapi.SwarmAlert
	Severity string `json:"severity,omitempty"`
}

// SwarmBoardMember 是协同工作板中的单个成员视图，在核心结构上补充已终止标记与归并告警严重度。
type SwarmBoardMember struct {
	coreapi.SwarmBoardMember
	Terminated    bool   `json:"terminated,omitempty"`
	AlertSeverity string `json:"alertSeverity,omitempty"`
}

// SwarmBoard 是 conv.swarm 推送与 conv.swarm_earlier 分页合并后的协同工作板快照，
// 供桌面端直接读取，也供移动端中枢序列化下发。每次更新都会生成新的切片，拿到的快照只读且不会被后续推送改写。
type SwarmBoard struct {
	Watched           bool                   `json:"watched"`
	Loaded            bool                   `json:"loaded"`
	Rev               int                    `json:"rev"`
	ID                string                 `json:"id,omitempty"`
	Title             string                 `json:"title,omitempty"`
	Backend           string                 `json:"backend,omitempty"`
	RemoteUnsupported bool                   `json:"remoteUnsupported,omitempty"`
	Head              int                    `json:"head"`
	BoardEpoch        int                    `json:"boardEpoch,omitempty"`
	WorkingCount      int                    `json:"workingCount,omitempty"`
	AlertCount        int                    `json:"alertCount,omitempty"`
	Omitted           int                    `json:"omitted"`
	Total             int                    `json:"total"`
	ReadError         string                 `json:"readError,omitempty"`
	Stale             bool                   `json:"stale,omitempty"`
	LastPostTime      string                 `json:"lastPostTime,omitempty"`
	Plan              *coreapi.SwarmPlan     `json:"plan,omitempty"`
	Channels          []coreapi.SwarmChannel `json:"channels,omitempty"`
	Alerts            []SwarmBoardAlert      `json:"alerts,omitempty"`
	Members           []SwarmBoardMember     `json:"members"`
	Messages          []SwarmBoardMessage    `json:"messages"`
}

// SwarmAlertSeverity 把告警种类归并为成员告警严重度：error -> error，quota -> warning，stuck -> stuck，其余为空串。
func SwarmAlertSeverity(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "error":
		return SwarmAlertSeverityError
	case "quota":
		return SwarmAlertSeverityWarning
	case "stuck":
		return SwarmAlertSeverityStuck
	default:
		return ""
	}
}

// IsSwarmTerminated 报告成员状态是否为已终止（killed / stopped）。
func IsSwarmTerminated(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "killed", "stopped":
		return true
	}
	return false
}

// BoardShortTime 以查看消息的设备时区显示汇报和帖子。优先使用事件毫秒时间戳，
// 没有时间戳时只换算带时区的时间，旧记录中没有时区的钟点保留原意。
func BoardShortTime(timestamp int64, raw string, zone *time.Location) string {
	raw = strings.TrimSpace(raw)
	clockOnly := (len(raw) == 5 || len(raw) == 8) && raw[2] == ':'
	if zone == nil {
		zone = time.Local
	}
	if timestamp > 0 {
		t := time.UnixMilli(timestamp).In(zone)
		if clockOnly {
			return t.Format("15:04")
		}
		return t.Format("01-02 15:04")
	}
	if clockOnly && len(raw) == 8 && raw[5] == ':' {
		return raw[:5]
	}
	if len(raw) >= 16 && raw[4] == '-' && raw[7] == '-' && (raw[10] == ' ' || raw[10] == 'T') && raw[13] == ':' {
		stamp := raw
		if raw[10] == ' ' {
			stamp = raw[:10] + "T" + raw[11:]
		}
		if t, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
			return t.In(zone).Format("01-02 15:04")
		}
		return raw[5:10] + " " + raw[11:16]
	}
	return raw
}

// SwarmBoardFromState 在首次 conv.swarm 推送尚未到达时，用 conv.state.swarm 构出初始占位看板快照。
func SwarmBoardFromState(s *coreapi.SwarmState) SwarmBoard {
	if s == nil {
		return SwarmBoard{}
	}
	rawMembers := make([]coreapi.SwarmBoardMember, len(s.Members))
	var alerts []coreapi.SwarmAlert
	for i, m := range s.Members {
		if m.AlertKind != "" {
			alerts = append(alerts, coreapi.SwarmAlert{Kind: m.AlertKind, Member: m.Name})
		}
		rawMembers[i] = coreapi.SwarmBoardMember{
			Name:           m.Name,
			Role:           m.Role,
			Identity:       m.Identity,
			Kind:           m.Kind,
			Model:          m.Model,
			Status:         m.Status,
			ConversationID: m.ConversationID,
		}
	}
	members, boardAlerts := organizeSwarmRoster(rawMembers, alerts)
	return SwarmBoard{
		Title:             s.Title,
		Backend:           s.Backend,
		RemoteUnsupported: s.RemoteUnsupported,
		WorkingCount:      s.WorkingCount,
		AlertCount:        s.AlertCount,
		ReadError:         s.ReadError,
		Alerts:            boardAlerts,
		Members:           members,
	}
}

// SwarmRemoteNotice 返回非本机后端不支持查看看板时的本地化说明（按 lang 出字）。
func SwarmRemoteNotice(backend, lang string) string {
	msgs := locales.In(lang)
	if b := strings.TrimSpace(backend); b != "" {
		return msgs.SwarmRemoteUnsupportedBackend(b)
	}
	return msgs.SwarmRemoteUnsupported()
}

// SwarmReadNotice 返回读取协同工作板磁盘文件出错时的本地化提示；readError 为空时返回空串。
func SwarmReadNotice(readError string, stale, hasData bool, lang string) string {
	detail := strings.TrimSpace(readError)
	if detail == "" {
		return ""
	}
	msgs := locales.In(lang)
	if stale && hasData {
		return msgs.SwarmReadErrorStale(detail)
	}
	return msgs.SwarmReadError(detail)
}

// RemoteNotice 在成员分布在非本机后端（RemoteUnsupported 为真）时返回按 lang 本地化的说明，否则返回空串。
func (b SwarmBoard) RemoteNotice(lang string) string {
	if !b.RemoteUnsupported {
		return ""
	}
	return SwarmRemoteNotice(b.Backend, lang)
}

// ReadNotice 在读取磁盘文件出错（ReadError 非空）时返回按 lang 本地化的提示，否则返回空串。
func (b SwarmBoard) ReadNotice(lang string) string {
	return SwarmReadNotice(b.ReadError, b.Stale, len(b.Members) > 0 || len(b.Messages) > 0, lang)
}

// Subtitle 返回看板大标题下方的顶栏副摘要行（按 lang 出字），与名册采用同一套状态与告警归并口径：
// 已终止成员只计入已终止（旧告警不计入出错/额度用完）；活跃成员有告警的归入出错或额度用完，其余按工作中/等待计数。
func (b SwarmBoard) Subtitle(lang string) string {
	return b.SubtitleIn(lang, time.Local)
}

// SubtitleIn 使最新消息的时间和同一设备看到的帖子一致。
func (b SwarmBoard) SubtitleIn(lang string, zone *time.Location) string {
	msgs := locales.In(lang)
	if !b.Loaded && len(b.Members) == 0 && !b.RemoteUnsupported {
		return corelocales.In(lang).SwarmLoading()
	}
	var working, waiting, errored, outOfQuota, terminated int
	for _, m := range b.Members {
		if m.Terminated {
			terminated++
			continue
		}
		switch m.AlertSeverity {
		case SwarmAlertSeverityError:
			errored++
		case SwarmAlertSeverityWarning:
			outOfQuota++
		default:
			switch strings.ToLower(strings.TrimSpace(m.Status)) {
			case "working":
				working++
			case "waiting":
				waiting++
			}
		}
	}
	if len(b.Members) == 0 {
		working = b.WorkingCount
	}
	var parts []string
	if working > 0 {
		parts = append(parts, msgs.SwarmSummaryWorking(working))
	}
	if waiting > 0 {
		parts = append(parts, msgs.SwarmSummaryWaiting(waiting))
	}
	if errored > 0 {
		parts = append(parts, msgs.SwarmSummaryErrored(errored))
	}
	if outOfQuota > 0 {
		parts = append(parts, msgs.SwarmSummaryOutOfQuota(outOfQuota))
	}
	if terminated > 0 {
		parts = append(parts, msgs.SwarmSummaryTerminated(terminated))
	}
	if t := BoardShortTime(b.lastPostTimestamp(), b.LastPostTime, zone); t != "" {
		parts = append(parts, msgs.SwarmSummaryLastPost(t))
	}
	return strings.Join(parts, " · ")
}

// 顶栏的时间对应最后一条普通帖子，只有整页都是控制消息时才取控制消息。
// 分页可能没有这条记录，不能借用别的帖子的时间戳。
func (b SwarmBoard) lastPostTimestamp() int64 {
	if b.LastPostTime == "" {
		return 0
	}
	var fallback int64
	for _, m := range slices.Backward(b.Messages) {
		if m.Time != b.LastPostTime {
			continue
		}
		if m.Control == nil {
			return m.Timestamp
		}
		if fallback == 0 {
			fallback = m.Timestamp
		}
	}
	return fallback
}

// FilterChoices 返回消息板成员筛选芯片名称列表（协调者优先 → 未终止优先 → 按名称不区分大小写排序）；
// 名册为空时从已加载帖子发件人兜底提取。
func (b SwarmBoard) FilterChoices() []string {
	if len(b.Members) == 0 {
		seen := make(map[string]bool, len(b.Messages))
		out := make([]string, 0, len(b.Messages))
		for _, m := range b.Messages {
			name := strings.TrimSpace(m.Agent)
			if name == "" {
				continue
			}
			low := strings.ToLower(name)
			if !seen[low] {
				seen[low] = true
				out = append(out, name)
			}
		}
		return out
	}
	ordered := slices.Clone(b.Members)
	slices.SortStableFunc(ordered, func(a, b SwarmBoardMember) int {
		aCoord := strings.EqualFold(strings.TrimSpace(a.Role), "coordinator")
		bCoord := strings.EqualFold(strings.TrimSpace(b.Role), "coordinator")
		if aCoord != bCoord {
			if aCoord {
				return -1
			}
			return 1
		}
		if a.Terminated != b.Terminated {
			if !a.Terminated {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	names := make([]string, 0, len(ordered))
	for _, m := range ordered {
		if strings.TrimSpace(m.Name) != "" {
			names = append(names, m.Name)
		}
	}
	return names
}

// VisibleChannels 过滤出非 main 且未归档的自定义频道（按名称不区分大小写去重）。
func (b SwarmBoard) VisibleChannels() []coreapi.SwarmChannel {
	var out []coreapi.SwarmChannel
	seen := map[string]bool{}
	for _, ch := range b.Channels {
		name := strings.TrimSpace(ch.Name)
		if name == "" || strings.EqualFold(name, "main") || ch.Archived {
			continue
		}
		low := strings.ToLower(name)
		if !seen[low] {
			seen[low] = true
			out = append(out, ch)
		}
	}
	return out
}

// AlertText 返回一条告警按 lang 本地化的展示文案。
func (b SwarmBoard) AlertText(a coreapi.SwarmAlert, lang string) string {
	return SwarmAlertText(a, lang)
}

// FilterMessages 按成员名筛选当前看板已加载的帖子；member 为空时返回全部帖子。
func (b SwarmBoard) FilterMessages(member string) []SwarmBoardMessage {
	return FilterSwarmMessages(b.Messages, member)
}

// FindSwarmSeq 在升序帖子切片中查找指定 #序号 的下标，未找到时返回 -1。
func FindSwarmSeq(msgs []SwarmBoardMessage, seq int) int {
	if seq <= 0 || len(msgs) == 0 {
		return -1
	}
	idx, found := slices.BinarySearchFunc(msgs, seq, func(m SwarmBoardMessage, target int) int {
		return cmp.Compare(m.Seq, target)
	})
	if !found {
		return -1
	}
	return idx
}

// FindSeq 在当前已加载的升序帖子中查找指定 #序号 的下标，未找到时返回 -1。
func (b SwarmBoard) FindSeq(seq int) int {
	return FindSwarmSeq(b.Messages, seq)
}

// SwarmStatusText 把成员状态码（working、waiting、killed、stopped）转为界面语言 lang 的文案。
func SwarmStatusText(status, lang string) string {
	msgs := locales.In(lang)
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "working":
		return msgs.SwarmStatusWorking()
	case "waiting":
		return msgs.SwarmStatusWaiting()
	case "killed":
		return msgs.SwarmStatusKilled()
	case "stopped":
		return msgs.SwarmStatusStopped()
	default:
		return status
	}
}

// SwarmRoleText 把成员角色（coordinator、worker、narrator、monitor）转为界面语言 lang 的文案；自定义角色原样返回。
func SwarmRoleText(role, lang string) string {
	msgs := locales.In(lang)
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "coordinator":
		return msgs.SwarmRoleCoordinator()
	case "worker":
		return msgs.SwarmRoleWorker()
	case "narrator":
		return msgs.SwarmRoleNarrator()
	case "monitor":
		return msgs.SwarmRoleMonitor()
	default:
		return role
	}
}

// SwarmAlertText 把一条协同工作板系统告警转为界面语言 lang 的展示文案。
func SwarmAlertText(a coreapi.SwarmAlert, lang string) string {
	msgs := locales.In(lang)
	member := strings.TrimSpace(a.Member)
	detail := strings.TrimSpace(a.Detail)
	switch strings.ToLower(strings.TrimSpace(a.Kind)) {
	case "quota":
		if detail != "" {
			return msgs.SwarmAlertQuotaDetail(member, detail)
		}
		return msgs.SwarmAlertQuota(member)
	case "error":
		if detail != "" {
			return msgs.SwarmAlertErrorDetail(member, detail)
		}
		return msgs.SwarmAlertError(member)
	case "stuck":
		return msgs.SwarmAlertStuck(member)
	default:
		if detail != "" {
			return msgs.SwarmAlertOtherDetail(member, detail)
		}
		if kind := strings.TrimSpace(a.Kind); kind != "" {
			return msgs.SwarmAlertOtherDetail(member, kind)
		}
		return member
	}
}

// FilterSwarmMessages 按成员名筛选共享消息板帖子：
// member 为空时返回全部帖子；非空时保留该成员发出的帖、直接 @ 提及它的帖，以及 @all 或经 @#频道 触达它的帖。
func FilterSwarmMessages(msgs []SwarmBoardMessage, member string) []SwarmBoardMessage {
	target := strings.TrimSpace(member)
	if target == "" {
		if len(msgs) == 0 {
			return []SwarmBoardMessage{}
		}
		return msgs
	}
	out := make([]SwarmBoardMessage, 0, len(msgs))
	for _, m := range msgs {
		if swarmMsgMatchesMember(m.SwarmMessage, target) {
			out = append(out, m)
		}
	}
	return out
}

// FilterSwarmMessagesByChannel 按频道名筛选帖子（保留该频道内或提及该频道的帖子）；channel 为空时返回全部。
func FilterSwarmMessagesByChannel(msgs []SwarmBoardMessage, channel string) []SwarmBoardMessage {
	target := strings.TrimSpace(channel)
	if target == "" {
		return msgs
	}
	out := make([]SwarmBoardMessage, 0, len(msgs))
	for _, m := range msgs {
		ch := strings.TrimSpace(m.Channel)
		if ch == "" {
			ch = "main"
		}
		if strings.EqualFold(ch, target) || slices.ContainsFunc(m.ChannelMentions, func(cm string) bool {
			return strings.EqualFold(strings.TrimSpace(cm), target)
		}) {
			out = append(out, m)
		}
	}
	return out
}

func swarmMsgMatchesMember(m coreapi.SwarmMessage, member string) bool {
	if strings.EqualFold(m.Agent, member) || m.All {
		return true
	}
	for _, n := range m.Mentions {
		if strings.EqualFold(n, member) {
			return true
		}
	}
	for _, n := range m.ViaChannel {
		if strings.EqualFold(n, member) {
			return true
		}
	}
	return false
}

// TokenizeSwarmBody 把协同工作板帖子正文拆分为普通文本、行内代码（`...`）、@提及（@name/@all/@#channel）
// 与有效的 #序号 引用（仅当序号存在于 seqRefs 中）。相邻普通文本会合并为同一段。
func TokenizeSwarmBody(text string, seqRefs []int) []SwarmTextToken {
	if text == "" {
		return nil
	}
	hasTick := strings.IndexByte(text, '`') >= 0
	hasAt := strings.IndexByte(text, '@') >= 0
	hasHash := len(seqRefs) > 0 && strings.IndexByte(text, '#') >= 0
	if !hasTick && !hasAt && !hasHash {
		return []SwarmTextToken{{Kind: SwarmTokenPlain, Text: text}}
	}
	var refSet map[int]bool
	if hasHash {
		refSet = make(map[int]bool, len(seqRefs))
		for _, s := range seqRefs {
			if s > 0 {
				refSet[s] = true
			}
		}
	}
	var out []SwarmTextToken
	plainStart := 0
	flush := func(end int) {
		if end > plainStart {
			out = append(out, SwarmTextToken{Kind: SwarmTokenPlain, Text: text[plainStart:end]})
		}
	}
	for i := 0; i < len(text); {
		switch text[i] {
		case '`':
			if end := scanSwarmInlineCode(text, i); end > i {
				flush(i)
				out = append(out, SwarmTextToken{Kind: SwarmTokenInlineCode, Text: text[i+1 : end]})
				i, plainStart = end+1, end+1
				continue
			}
		case '@':
			if end := scanSwarmMention(text, i); end > i {
				flush(i)
				out = append(out, SwarmTextToken{Kind: SwarmTokenMention, Text: text[i:end]})
				i, plainStart = end, end
				continue
			}
		case '#':
			if len(refSet) > 0 {
				if end, seq := scanSwarmSeqRef(text, i, refSet); end > i {
					flush(i)
					out = append(out, SwarmTextToken{Kind: SwarmTokenSeqRef, Text: text[i:end], Seq: seq})
					i, plainStart = end, end
					continue
				}
			}
		}
		i++
	}
	flush(len(text))
	return out
}

func scanSwarmInlineCode(text string, open int) int {
	for j := open + 1; j < len(text); j++ {
		if text[j] == '\n' {
			return open
		}
		if text[j] == '`' {
			if j > open+1 {
				return j
			}
			return open
		}
	}
	return open
}

func scanSwarmMention(text string, at int) int {
	if at > 0 {
		prev, _ := utf8.DecodeLastRuneInString(text[:at])
		if unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' || prev == '-' || prev == '.' {
			return at
		}
	}
	j := at + 1
	if j < len(text) && text[j] == '#' {
		j++
	}
	if j >= len(text) || !isSwarmIdentStart(text[j]) {
		return at
	}
	for j < len(text) && isSwarmIdentCont(text[j]) {
		j++
	}
	for j > at+1 && (text[j-1] == '.' || text[j-1] == '-') {
		j--
	}
	if j == at+1 || (j == at+2 && text[at+1] == '#') {
		return at
	}
	return j
}

func isSwarmIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func isSwarmIdentCont(b byte) bool {
	return isSwarmIdentStart(b) || b == '-' || b == '.'
}

func scanSwarmSeqRef(text string, hash int, allowed map[int]bool) (int, int) {
	if hash > 0 {
		prev, _ := utf8.DecodeLastRuneInString(text[:hash])
		if unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' || prev == '@' || prev == '/' || prev == '#' {
			return hash, 0
		}
	}
	start := hash + 1
	if start >= len(text) || text[start] < '1' || text[start] > '9' {
		return hash, 0
	}
	end := start + 1
	for end < len(text) && end-start < 9 && text[end] >= '0' && text[end] <= '9' {
		end++
	}
	if end < len(text) {
		next, _ := utf8.DecodeRuneInString(text[end:])
		if unicode.IsLetter(next) || unicode.IsDigit(next) || next == '_' {
			return hash, 0
		}
	}
	seq, err := strconv.Atoi(text[start:end])
	if err != nil || !allowed[seq] {
		return hash, 0
	}
	return end, seq
}

func organizeSwarmRoster(rawMembers []coreapi.SwarmBoardMember, rawAlerts []coreapi.SwarmAlert) (
	members []SwarmBoardMember,
	alerts []SwarmBoardAlert,
) {
	sevByMember := swarmSeveritiesByMember(rawAlerts)
	convByMember := make(map[string]string, len(rawMembers))
	members = make([]SwarmBoardMember, 0, len(rawMembers))
	for _, m := range rawMembers {
		key := strings.ToLower(strings.TrimSpace(m.Name))
		if id := strings.TrimSpace(m.ConversationID); id != "" && convByMember[key] == "" {
			convByMember[key] = id
		}
		terminatedFlag := IsSwarmTerminated(m.Status)
		sev := ""
		if !terminatedFlag {
			sev = memberAlertSeverity(sevByMember[key], m.Failure)
		}
		members = append(members, SwarmBoardMember{SwarmBoardMember: m, Terminated: terminatedFlag, AlertSeverity: sev})
	}
	return members, enrichSwarmAlerts(rawAlerts, convByMember)
}

func swarmSeveritiesByMember(rawAlerts []coreapi.SwarmAlert) map[string]string {
	out := make(map[string]string, len(rawAlerts))
	for _, a := range rawAlerts {
		if key := strings.ToLower(strings.TrimSpace(a.Member)); key != "" {
			out[key] = mergeSwarmSeverity(out[key], SwarmAlertSeverity(a.Kind))
		}
	}
	return out
}

func memberAlertSeverity(fromAlerts string, failure *coreapi.SwarmFailure) string {
	if failure == nil {
		return fromAlerts
	}
	fSev := SwarmAlertSeverity(failure.Kind)
	if fSev == "" {
		fSev = SwarmAlertSeverityError
	}
	return mergeSwarmSeverity(fromAlerts, fSev)
}

func enrichSwarmAlerts(rawAlerts []coreapi.SwarmAlert, convByMember map[string]string) []SwarmBoardAlert {
	if len(rawAlerts) == 0 {
		return nil
	}
	alerts := make([]SwarmBoardAlert, len(rawAlerts))
	for i, a := range rawAlerts {
		if strings.TrimSpace(a.ConversationID) == "" {
			a.ConversationID = convByMember[strings.ToLower(strings.TrimSpace(a.Member))]
		}
		alerts[i] = SwarmBoardAlert{
			SwarmAlert: a,
			Severity:   SwarmAlertSeverity(a.Kind),
		}
	}
	return alerts
}

func mergeSwarmSeverity(cur, next string) string {
	if cur == SwarmAlertSeverityError || next == SwarmAlertSeverityError {
		return SwarmAlertSeverityError
	}
	if cur == SwarmAlertSeverityWarning || next == SwarmAlertSeverityWarning {
		return SwarmAlertSeverityWarning
	}
	if cur == SwarmAlertSeverityStuck || next == SwarmAlertSeverityStuck {
		return SwarmAlertSeverityStuck
	}
	return ""
}

// ToSwarmBoardMessages 把核心帖子切片包装为带词法切分与短时间的看板帖子切片；
// 对无正文但带频道控制信息的帖子统一生成标准控制文本，供各端直接渲染。
func ToSwarmBoardMessages(raw []coreapi.SwarmMessage) []SwarmBoardMessage {
	if len(raw) == 0 {
		return []SwarmBoardMessage{}
	}
	out := make([]SwarmBoardMessage, len(raw))
	for i, m := range raw {
		if strings.TrimSpace(m.Text) == "" && m.Control != nil {
			m.Text = formatSwarmControlText(m.Control)
		}
		out[i] = SwarmBoardMessage{
			SwarmMessage: m,
			Tokens:       TokenizeSwarmBody(m.Text, m.SeqRefs),
			ShortTime:    BoardShortTime(m.Timestamp, m.Time, time.Local),
		}
	}
	return out
}

func formatSwarmControlText(ctrl *coreapi.SwarmControl) string {
	if ctrl == nil {
		return ""
	}
	op := strings.TrimSpace(ctrl.Op)
	ch := strings.TrimSpace(ctrl.Channel)
	if op != "" && ch != "" {
		return op + " #" + ch
	}
	if ch != "" {
		return "#" + ch
	}
	return op
}

// SwarmLocateResult 是 LocateSwarmSeq 的定位结果：Found 表示 seq 是否在已加载帖子中，
// Index 为其在 Board.Messages 中的下标（未找到时为 -1），Board 为定位后的最新看板快照。
type SwarmLocateResult struct {
	Found bool       `json:"found"`
	Seq   int        `json:"seq"`
	Index int        `json:"index"`
	Board SwarmBoard `json:"board"`
}

// SwarmBoard 返回当前对话正在看着的协同工作板合并快照；未订阅时 Watched 为假，尚未收到首推时 Loaded 为假。
func (c *Conversation) SwarmBoard() SwarmBoard {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := watchedAs[SwarmBoard](c, SwarmTarget())
	if !ok {
		return SwarmBoard{}
	}
	if p == nil {
		return SwarmBoard{Watched: true}
	}
	return *p
}

func (c *Conversation) applySwarm(line []byte) bool {
	var push coreapi.SwarmPush
	if err := json.Unmarshal(line, &push); err != nil {
		log.Printf("chat: %s 的 conv.swarm 解不开：%v", c.name, err)
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	target := SwarmTarget()
	cur, ok := watchedAs[SwarmBoard](c, target)
	if !ok {
		return false
	}
	if cur == nil {
		cur = &SwarmBoard{}
	}
	next := buildSwarmBoardFromPush(cur, push)
	c.watched[target] = &next
	c.revs.SwarmBoard++
	return true
}

func buildSwarmBoardFromPush(cur *SwarmBoard, push coreapi.SwarmPush) SwarmBoard {
	members, alerts := organizeSwarmRoster(push.Members, push.Alerts)
	next := SwarmBoard{
		Watched:           true,
		Loaded:            true,
		Rev:               cur.Rev + 1,
		ID:                push.ID,
		Title:             push.Title,
		Backend:           push.Backend,
		RemoteUnsupported: push.RemoteUnsupported,
		Head:              push.Head,
		BoardEpoch:        push.BoardEpoch,
		WorkingCount:      push.WorkingCount,
		AlertCount:        push.AlertCount,
		Total:             push.Total,
		ReadError:         push.ReadError,
		Stale:             push.Stale,
		LastPostTime:      push.LastPostTime,
		Plan:              push.Plan,
		Channels:          push.Channels,
		Alerts:            alerts,
		Members:           members,
	}
	incoming := ToSwarmBoardMessages(push.Messages)
	if push.Full {
		next.Omitted = max(0, push.Omitted)
		next.Messages = mergeSwarmMessages(nil, incoming)
		return next
	}
	if cur.Loaded {
		next.Omitted = cur.Omitted
	} else {
		next.Omitted = max(0, push.Omitted)
	}
	if len(incoming) > 0 {
		next.Messages = mergeSwarmMessages(cur.Messages, incoming)
	} else if cur.Messages != nil {
		next.Messages = cur.Messages
	} else {
		next.Messages = []SwarmBoardMessage{}
	}
	return next
}

// LoadSwarmEarlier 向核心拉取严格早于 beforeSeq 的更早帖子并合并到看板头部；
// beforeSeq <= 0 时自动使用当前已加载最早帖子的序号。若核心返回 Stale 为真，自动重新触发 WatchSwarm(ctx, true) 拉取全量快照。
func (c *Conversation) LoadSwarmEarlier(ctx context.Context, beforeSeq, limit, fromSeq int) (coreapi.SwarmEarlier, error) {
	c.mu.Lock()
	cur, _ := watchedAs[SwarmBoard](c, SwarmTarget())
	epoch := 0
	if cur != nil {
		epoch = cur.BoardEpoch
		if beforeSeq <= 0 && len(cur.Messages) > 0 {
			beforeSeq = cur.Messages[0].Seq
		}
	}
	c.mu.Unlock()
	if beforeSeq <= 0 {
		return coreapi.SwarmEarlier{Messages: []coreapi.SwarmMessage{}}, nil
	}
	res, err := doValue(c, func(v coreapi.Conv) (coreapi.SwarmEarlier, error) {
		return v.SwarmEarlier(ctx, coreapi.SwarmEarlierSpec{
			BeforeSeq:  beforeSeq,
			Limit:      limit,
			FromSeq:    fromSeq,
			BoardEpoch: epoch,
		})
	})
	if err != nil {
		return coreapi.SwarmEarlier{}, err
	}
	if res.Stale {
		c.rewatchSwarmIfWatched(ctx)
		return res, nil
	}
	staleEpoch, merged := c.mergeSwarmEarlier(beforeSeq, res)
	if staleEpoch {
		res.Stale = true
		c.rewatchSwarmIfWatched(ctx)
		return res, nil
	}
	if merged {
		c.changed()
		c.client.notify()
	}
	return res, nil
}

func (c *Conversation) rewatchSwarmIfWatched(ctx context.Context) {
	_ = c.syncWatchedStream(ctx, SwarmTarget(), true)
}

func (c *Conversation) mergeSwarmEarlier(beforeSeq int, res coreapi.SwarmEarlier) (staleEpoch, merged bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	target := SwarmTarget()
	cur, watched := watchedAs[SwarmBoard](c, target)
	if !watched {
		return false, false
	}
	if cur != nil && cur.BoardEpoch > 0 && res.BoardEpoch > 0 && cur.BoardEpoch != res.BoardEpoch {
		return true, false
	}
	var next SwarmBoard
	if cur != nil {
		next = *cur
	}
	prevLoaded := next.Loaded
	prevFirstSeq := 0
	if len(next.Messages) > 0 {
		prevFirstSeq = next.Messages[0].Seq
	}
	next.Watched = true
	next.Loaded = true
	next.Rev++
	next.Messages = mergeSwarmMessages(ToSwarmBoardMessages(res.Messages), next.Messages)
	if !prevLoaded || prevFirstSeq == 0 || beforeSeq <= prevFirstSeq {
		next.Omitted = max(0, res.Omitted)
	} else {
		next.Omitted = min(next.Omitted, max(0, res.Omitted))
	}
	next.Total = max(next.Total, res.Total)
	if res.BoardEpoch > 0 {
		next.BoardEpoch = res.BoardEpoch
	}
	c.watched[target] = &next
	c.revs.SwarmBoard++
	return false, true
}

// LocateSwarmSeq 定位共享消息板上的 #序号：若已在已加载帖子中直接返回；
// 若落在省略区间且 Omitted > 0，自动先调 LoadSwarmEarlier 拉取覆盖该序号的更早帖子并合并，再返回定位结果与最新快照。
func (c *Conversation) LocateSwarmSeq(ctx context.Context, seq int) (SwarmLocateResult, error) {
	board := c.SwarmBoard()
	if seq <= 0 {
		return SwarmLocateResult{Found: false, Seq: seq, Index: -1, Board: board}, nil
	}
	if idx := board.FindSeq(seq); idx >= 0 {
		return SwarmLocateResult{Found: true, Seq: seq, Index: idx, Board: board}, nil
	}
	for range 2 {
		if board.Omitted <= 0 || len(board.Messages) == 0 || seq >= board.Messages[0].Seq {
			break
		}
		prevEpoch := board.BoardEpoch
		res, err := c.LoadSwarmEarlier(ctx, board.Messages[0].Seq, 0, seq)
		if err != nil {
			return SwarmLocateResult{Found: false, Seq: seq, Index: -1, Board: c.SwarmBoard()}, err
		}
		board = c.SwarmBoard()
		if idx := board.FindSeq(seq); idx >= 0 {
			return SwarmLocateResult{Found: true, Seq: seq, Index: idx, Board: board}, nil
		}
		if !res.Stale || board.BoardEpoch == prevEpoch {
			break
		}
	}
	return SwarmLocateResult{Found: false, Seq: seq, Index: -1, Board: board}, nil
}

func isStrictlyOrderedSwarmMsgs(msgs []SwarmBoardMessage) bool {
	prev := 0
	for _, m := range msgs {
		if m.Seq <= prev {
			return false
		}
		prev = m.Seq
	}
	return true
}

func mergeSwarmMessages(base, incoming []SwarmBoardMessage) []SwarmBoardMessage {
	if len(base) == 0 && len(incoming) == 0 {
		return []SwarmBoardMessage{}
	}
	if len(base) == 0 && isStrictlyOrderedSwarmMsgs(incoming) {
		return slices.Clone(incoming)
	}
	if len(incoming) == 0 && isStrictlyOrderedSwarmMsgs(base) {
		return slices.Clone(base)
	}
	if len(base) > 0 && len(incoming) > 0 && isStrictlyOrderedSwarmMsgs(base) && isStrictlyOrderedSwarmMsgs(incoming) {
		if base[len(base)-1].Seq < incoming[0].Seq {
			out := make([]SwarmBoardMessage, len(base)+len(incoming))
			copy(out, base)
			copy(out[len(base):], incoming)
			return out
		}
		if incoming[len(incoming)-1].Seq < base[0].Seq {
			out := make([]SwarmBoardMessage, len(incoming)+len(base))
			copy(out, incoming)
			copy(out[len(incoming):], base)
			return out
		}
	}
	bySeq := make(map[int]SwarmBoardMessage, len(base)+len(incoming))
	var unindexed []SwarmBoardMessage
	for _, m := range base {
		if m.Seq > 0 {
			bySeq[m.Seq] = m
		} else {
			unindexed = append(unindexed, m)
		}
	}
	for _, m := range incoming {
		if m.Seq > 0 {
			bySeq[m.Seq] = m
		} else {
			unindexed = append(unindexed, m)
		}
	}
	out := make([]SwarmBoardMessage, 0, len(bySeq)+len(unindexed))
	out = append(out, unindexed...)
	for _, m := range bySeq {
		out = append(out, m)
	}
	slices.SortStableFunc(out, func(a, b SwarmBoardMessage) int {
		return cmp.Compare(a.Seq, b.Seq)
	})
	return out
}
