package hostlink

import "encoding/json"

// ReadStateEntry 记录单个会话由主机权威维护的单调回复/已读水位（对应 helper/sessionproto.ReadStateEntry）。
// 因 scripts/check.sh 禁止 client/ 依赖 helper/，此处保留独立镜像类型。
type ReadStateEntry struct {
	TurnEnd     int64  `json:"turn_end,omitempty"`
	TurnOutcome string `json:"turn_outcome,omitempty"`
	TurnPreview string `json:"turn_preview,omitempty"`
	SeenAt      int64  `json:"seen_at,omitempty"`
}

// IsUnread 返回该会话是否存在尚未阅读的已完成回合。
func (e ReadStateEntry) IsUnread() bool {
	return e.TurnEnd > 0 && e.TurnEnd > e.SeenAt
}

// Empty 返回该条目是否不含任何有效状态字段。
func (e ReadStateEntry) Empty() bool {
	return e.TurnEnd == 0 && e.SeenAt == 0 && e.TurnOutcome == "" && e.TurnPreview == ""
}

// ReadStateUpdate 是核心推送的一行 readstate.update 消息（Full 为真时是整份快照，否则是增量变更/删除）。
type ReadStateUpdate struct {
	Type    string                    `json:"type"`
	Full    bool                      `json:"full,omitempty"`
	Entries map[string]ReadStateEntry `json:"entries,omitempty"`
	Remove  []string                  `json:"remove,omitempty"`
}

// ParseReadState 解一行 readstate.update 推送。
func ParseReadState(line []byte) (ReadStateUpdate, error) {
	var msg ReadStateUpdate
	if err := json.Unmarshal(line, &msg); err != nil {
		return ReadStateUpdate{}, err
	}
	if msg.Entries == nil {
		msg.Entries = map[string]ReadStateEntry{}
	}
	return msg, nil
}
