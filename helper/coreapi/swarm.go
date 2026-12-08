package coreapi

import (
	"context"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// conv.swarm 与 conv.swarm_earlier 的方法名及推送事件名。
const (
	MethodConvSwarm        = "conv.swarm"
	MethodConvSwarmEarlier = "conv.swarm_earlier"
	EventConvSwarm         = "conv.swarm"
)

// 协同工作板看板协议类型与 helper/sessionproto 共用。
type (
	SwarmControl     = sessionproto.SwarmControl
	SwarmMessage     = sessionproto.SwarmMessage
	SwarmChannel     = sessionproto.SwarmChannel
	SwarmPlanGoal    = sessionproto.SwarmPlanGoal
	SwarmPlanThread  = sessionproto.SwarmPlanThread
	SwarmPlan        = sessionproto.SwarmPlan
	SwarmFailure     = sessionproto.SwarmFailure
	SwarmAlert       = sessionproto.SwarmAlert
	SwarmBoardMember = sessionproto.SwarmBoardMember
	SwarmPush        = sessionproto.SwarmPush
	SwarmEarlier     = sessionproto.SwarmEarlier
)

// SwarmEarlierSpec 是 conv.swarm_earlier 的参数。
type SwarmEarlierSpec struct {
	// BeforeSeq 取严格早于该序号的帖子（必填，>0）。
	BeforeSeq int `json:"beforeSeq"`
	// Limit 单次拉取条数，<=0 时取默认 200，最大 500。
	Limit int `json:"limit,omitempty"`
	// FromSeq 可选：定位到省略区间内的 #序号 时，一次拉取 [FromSeq, BeforeSeq) 的全部帖子。
	FromSeq int `json:"fromSeq,omitempty"`
	// BoardEpoch 可选：客户端持有的 boardEpoch 基线；若磁盘文件已重写导致不一致，返回的 Stale 为真。
	BoardEpoch int `json:"boardEpoch,omitempty"`
}

// WatchSwarm 开始（watch 为真）或停止给这个客户端推协同工作板实时状态（conv.swarm）。
func (v Conv) WatchSwarm(ctx context.Context, watch bool) error {
	return call(ctx, v.c, "conv.swarm", v.p(params{"watch": watch}))
}

// SwarmEarlier 拉取协同工作板中严格早于 s.BeforeSeq 的更早帖子（conv.swarm_earlier）。
func (v Conv) SwarmEarlier(ctx context.Context, s SwarmEarlierSpec) (SwarmEarlier, error) {
	p := v.p(params{"beforeSeq": s.BeforeSeq})
	if s.Limit > 0 {
		p["limit"] = s.Limit
	}
	if s.FromSeq > 0 {
		p["fromSeq"] = s.FromSeq
	}
	if s.BoardEpoch > 0 {
		p["boardEpoch"] = s.BoardEpoch
	}
	return get[SwarmEarlier](ctx, v.c, "conv.swarm_earlier", p)
}
