package agystore

import (
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 身份照抄交办里的原话并归类；只说了名字、没写身份的留空，也说不出负责什么的是普通成员。
func TestSwarmMemberIdentity(t *testing.T) {
	for _, tc := range []struct{ name, role, brief, identity, kind string }{
		{"coordinator", "coordinator", "你是作者，写代码", "", sessionproto.SwarmKindCoordinator},
		{"monitor", "monitor", "You are this swarm's stall monitor. Post only to break a stall.", "", sessionproto.SwarmKindMonitor},
		{"a", "worker", "你是只读调研员，不要修改任何文件。", "只读调研员", sessionproto.SwarmKindResearch},
		{"b", "worker", "你是本次架构重构 swarm 的只读审查与验证员（b）。", "只读审查与验证员", sessionproto.SwarmKindReview},
		{"c", "worker", "你是一名核心修复工程师。\n负责审查意见的返修", "核心修复工程师", sessionproto.SwarmKindBuild},
		{"d", "", "你是「视觉验收引擎」总负责人——最高优先级", "视觉验收引擎总负责人", sessionproto.SwarmKindBuild},
		{"e", "worker", "你是测试环境的部署员，先看文档", "测试环境的部署员", sessionproto.SwarmKindOps},
		{"f", "worker", "You are the docs reviewer. Read only.", "docs reviewer", sessionproto.SwarmKindReview},
		{"cache-fix", "worker", "你是 cache-fix，负责修复缓存没失效的问题，改完交审查。", "", sessionproto.SwarmKindBuild},
		{"verifier", "worker", "你是 Verifier，负责审查 6 位作者的改动。", "", sessionproto.SwarmKindReview},
		{"g", "worker", "你的任务是只读梳理接口清单。", "", sessionproto.SwarmKindResearch},
		{"h", "worker", "你在独立 worktree `/w/task-fix-review` 里干活。\n你负责修复", "", sessionproto.SwarmKindMember},
		{"p1-verifier", "worker", "你在独立 worktree 里干活", "", sessionproto.SwarmKindReview},
		{"i", "worker", "", "", sessionproto.SwarmKindMember},
		{"j", "worker", "你是" + strings.Repeat("长", 80), strings.Repeat("长", 60) + "…", sessionproto.SwarmKindMember},
	} {
		if identity, kind := swarmMemberIdentity(tc.name, tc.role, tc.brief); identity != tc.identity || kind != tc.kind {
			t.Errorf("%s：%q %q，要 %q %q", tc.name, identity, kind, tc.identity, tc.kind)
		}
	}
}
