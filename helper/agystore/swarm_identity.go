package agystore

import (
	"cmp"
	"regexp"
	"strings"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// swarm 的名册只登记协调者和成员两种角色，成员是干什么的写在交办帖开头（「你是只读调研员，……」）。
// 这里照抄那个身份，并归成 sessionproto.SwarmKind 的几类给头像用；没写明的不猜，留作普通成员。

const maxSwarmIdentityRunes = 60

var (
	swarmIdentityRes = []*regexp.Regexp{
		regexp.MustCompile(`^你是([^，,。；;（(：:\n]+)`),
		regexp.MustCompile(`(?i)^you are ([^,.;(:\n]+)`),
	}
	swarmIdentityLead = regexp.MustCompile(`(?i)^(?:本[^的]{0,24}的|一[名位个]|纯|this swarm's |the |an? )\s*`)
	swarmQuoted       = regexp.MustCompile(`「[^」]*」`)
	swarmDuty         = regexp.MustCompile(`(?i)^[^\n]{0,80}?(?:负责|任务是|只读|you own |responsible for )([^，。\n]+)`)
)

var swarmKindWords = []struct {
	kind  string
	words []string
}{
	{sessionproto.SwarmKindBuild, []string{"作者", "工程师", "开发", "developer", "engineer", "author"}},
	{sessionproto.SwarmKindReview, []string{"审查", "审阅", "核验", "核对", "验收", "验证", "review", "verif", "audit"}},
	{sessionproto.SwarmKindResearch, []string{"调研", "研究", "探索", "盘点", "梳理", "排查", "research", "scout", "explor"}},
	{sessionproto.SwarmKindOps, []string{"运维", "部署", "devops", "deploy", "operations"}},
	{sessionproto.SwarmKindBuild, []string{"实现", "修复", "迁移", "升级", "重构", "负责人", "implement", "build", "fix", "owner"}},
}

func swarmMemberIdentity(name, role, brief string) (identity, kind string) {
	switch role {
	case "coordinator":
		return "", sessionproto.SwarmKindCoordinator
	case "monitor", "narrator":
		return "", sessionproto.SwarmKindMonitor
	}
	brief = strings.TrimSpace(brief)
	for _, re := range swarmIdentityRes {
		if m := re.FindStringSubmatch(brief); m != nil {
			identity = strings.TrimSpace(m[1])
			break
		}
	}
	identity, _, _ = strings.Cut(identity, "——")
	for lead := swarmIdentityLead.FindString(identity); lead != ""; lead = swarmIdentityLead.FindString(identity) {
		identity = identity[len(lead):]
	}
	title := swarmQuoted.ReplaceAllString(identity, "")
	identity = strings.TrimSpace(strings.NewReplacer("「", "", "」", "", "`", "").Replace(identity))
	if strings.EqualFold(identity, name) {
		identity = "" // 「你是 cache-fix，负责修复……」：说的是名字
	}
	if identity != "" {
		kind = swarmKindOf(title, false)
	} else if m := swarmDuty.FindStringSubmatch(brief); m != nil {
		kind = swarmKindOf(m[1], true)
	}
	if n := strings.ToLower(name); kind == "" && (strings.HasPrefix(n, "verifier") || strings.HasSuffix(n, "-verifier")) {
		kind = sessionproto.SwarmKindReview // agy 自己的约定名
	}
	return fsutil.TruncateRunes(identity, maxSwarmIdentityRunes), cmp.Or(kind, sessionproto.SwarmKindMember)
}

func swarmKindOf(text string, first bool) string {
	text = strings.ToLower(text)
	kind, at := "", len(text)
	for _, g := range swarmKindWords {
		for _, w := range g.words {
			i := strings.Index(text, w)
			if i < 0 {
				continue
			}
			if !first {
				return g.kind
			}
			if i < at {
				kind, at = g.kind, i
			}
		}
	}
	return kind
}
