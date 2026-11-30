package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"log"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub/locales"
)

// SwarmBoardMember 是协同工作板中的单个成员视图，在核心结构上补充按界面语言出字的方法。
type SwarmBoardMember struct {
	coreapi.SwarmBoardMember
}

// StatusText 返回该成员状态按界面语言 lang 展示的文案。
func (m SwarmBoardMember) StatusText(lang string) string {
	return SwarmStatusText(m.Status, lang)
}

// RoleText 返回该成员角色按界面语言 lang 展示的文案。
func (m SwarmBoardMember) RoleText(lang string) string {
	return SwarmRoleText(m.Role, lang)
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
	Alerts            []coreapi.SwarmAlert   `json:"alerts,omitempty"`
	Members           []SwarmBoardMember     `json:"members"`
	Messages          []coreapi.SwarmMessage `json:"messages"`
}

// SwarmRemoteNotice 返回非本机后端不支持查看看板时的本地化说明（按 lang 出字）。
func SwarmRemoteNotice(backend, lang string) string {
	msgs := locales.In(lang)
	if b := strings.TrimSpace(backend); b != "" {
		return msgs.SwarmRemoteUnsupportedBackend(b)
	}
	return msgs.SwarmRemoteUnsupported()
}

// SwarmReadNotice 返回读取协同工作板落盘出错时的本地化提示；readError 为空时返回空串。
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

// ReadNotice 在读取落盘出错（ReadError 非空）时返回按 lang 本地化的提示，否则返回空串。
func (b SwarmBoard) ReadNotice(lang string) string {
	return SwarmReadNotice(b.ReadError, b.Stale, len(b.Members) > 0 || len(b.Messages) > 0, lang)
}

// AlertText 返回一条告警按 lang 本地化的展示文案。
func (b SwarmBoard) AlertText(a coreapi.SwarmAlert, lang string) string {
	return SwarmAlertText(a, lang)
}

// FilterMessages 按成员名筛选当前看板已加载的帖子；member 为空时返回全部帖子。
func (b SwarmBoard) FilterMessages(member string) []coreapi.SwarmMessage {
	return FilterSwarmMessages(b.Messages, member)
}

// FindSwarmSeq 在升序帖子切片中查找指定 #序号 的下标，未找到时返回 -1。
func FindSwarmSeq(msgs []coreapi.SwarmMessage, seq int) int {
	if seq <= 0 || len(msgs) == 0 {
		return -1
	}
	idx, found := slices.BinarySearchFunc(msgs, seq, func(m coreapi.SwarmMessage, target int) int {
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
func FilterSwarmMessages(msgs []coreapi.SwarmMessage, member string) []coreapi.SwarmMessage {
	target := strings.TrimSpace(member)
	if target == "" {
		if len(msgs) == 0 {
			return []coreapi.SwarmMessage{}
		}
		return slices.Clone(msgs)
	}
	out := make([]coreapi.SwarmMessage, 0, len(msgs))
	for _, m := range msgs {
		if swarmMsgMatchesMember(m, target) {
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

// applySwarm 合并一条 conv.swarm 推送，有变化时返回 true。未订阅看板时的推送忽略。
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
	return true
}

func buildSwarmBoardFromPush(cur *SwarmBoard, push coreapi.SwarmPush) SwarmBoard {
	members := make([]SwarmBoardMember, len(push.Members))
	for i, m := range push.Members {
		members[i] = SwarmBoardMember{SwarmBoardMember: m}
	}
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
		Alerts:            push.Alerts,
		Members:           members,
	}
	if push.Full {
		next.Omitted = max(0, push.Omitted)
		next.Messages = mergeSwarmMessages(nil, push.Messages)
		return next
	}
	if cur.Loaded {
		next.Omitted = cur.Omitted
	} else {
		next.Omitted = max(0, push.Omitted)
	}
	if len(push.Messages) > 0 {
		next.Messages = mergeSwarmMessages(cur.Messages, push.Messages)
	} else if cur.Messages != nil {
		next.Messages = cur.Messages
	} else {
		next.Messages = []coreapi.SwarmMessage{}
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
	c.mu.Lock()
	_, watched := c.watched[SwarmTarget()]
	c.mu.Unlock()
	if !watched {
		return
	}
	_ = c.do(func(v coreapi.Conv) error { return v.WatchSwarm(ctx, true) })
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
	next.Messages = mergeSwarmMessages(res.Messages, next.Messages)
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

// isStrictlyOrderedSwarmMsgs 判断切片内每条帖子均为正序号且严格递增。
func isStrictlyOrderedSwarmMsgs(msgs []coreapi.SwarmMessage) bool {
	prev := 0
	for _, m := range msgs {
		if m.Seq <= prev {
			return false
		}
		prev = m.Seq
	}
	return true
}

// mergeSwarmMessages 合并两段帖子并按 Seq 去重升序排列，同 Seq 时保留 incoming 中的版本。
func mergeSwarmMessages(base, incoming []coreapi.SwarmMessage) []coreapi.SwarmMessage {
	if len(base) == 0 && len(incoming) == 0 {
		return []coreapi.SwarmMessage{}
	}
	if len(base) == 0 && isStrictlyOrderedSwarmMsgs(incoming) {
		return slices.Clone(incoming)
	}
	if len(incoming) == 0 && isStrictlyOrderedSwarmMsgs(base) {
		return slices.Clone(base)
	}
	// 快路径：两段均已按正序号严格递增且区间不重叠时直接拷贝拼接，免去建 map 与排序。
	if len(base) > 0 && len(incoming) > 0 && isStrictlyOrderedSwarmMsgs(base) && isStrictlyOrderedSwarmMsgs(incoming) {
		if base[len(base)-1].Seq < incoming[0].Seq {
			out := make([]coreapi.SwarmMessage, len(base)+len(incoming))
			copy(out, base)
			copy(out[len(base):], incoming)
			return out
		}
		if incoming[len(incoming)-1].Seq < base[0].Seq {
			out := make([]coreapi.SwarmMessage, len(incoming)+len(base))
			copy(out, incoming)
			copy(out[len(incoming):], base)
			return out
		}
	}
	bySeq := make(map[int]coreapi.SwarmMessage, len(base)+len(incoming))
	var unindexed []coreapi.SwarmMessage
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
	out := make([]coreapi.SwarmMessage, 0, len(bySeq)+len(unindexed))
	out = append(out, unindexed...)
	for _, m := range bySeq {
		out = append(out, m)
	}
	slices.SortStableFunc(out, func(a, b coreapi.SwarmMessage) int {
		return cmp.Compare(a.Seq, b.Seq)
	})
	return out
}
