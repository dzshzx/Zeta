package hub

import (
	"cmp"
	"context"
	"log"
	"slices"
	"strings"

	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/helper/harnessdef"
	"github.com/dzshzx/Zeta/helper/sessionproto"
)

// 工具描述（docs/core.md「工具描述」）：每台设备连上时问它的核心要一份（system.harnesses），存在那台的连接上；
// 没连上过、或核心没答成时用中枢编进去的那份（BuiltinHarnesses）。核心不比中枢旧（客户端起的是自己带的 serve），
// 所以连上以后的那份只会多、不会少。核心下发的里面中枢不认识的工具（比本版新的）存的时候就去掉：中枢和各端是同一份构建，
// 中枢认得的就是这一端画得了的，各端不再各自过滤。各端和中枢里要看「这种工具能不能、叫什么」的地方都查这里，不按工具名分支。

// builtinHarnesses 是中枢编进去的描述，和同一份源码构建的核心下发的一样，按 byTitle 排好。
var builtinHarnesses = byTitle(harnessdef.Infos())

// BuiltinHarnesses 是中枢编进去的描述（源语言），还没有设备、或不看具体哪台时用。结果只读。
func BuiltinHarnesses() []sessionproto.HarnessInfo { return builtinHarnesses }

// Harnesses 是设备 id 上的工具描述（源语言，按界面语言说用 HarnessInfo.In），按 byTitle 的先后：连上过、问到了的是那台核心下发的，
// 否则是 BuiltinHarnesses。不会是空的；结果只读。主线程上调用。
func (h *Hub) Harnesses(id string) []sessionproto.HarnessInfo {
	if c := h.conns[id]; c != nil && c.harnesses != nil {
		return c.harnesses
	}
	return builtinHarnesses
}

// Harness 是设备 id 上名字为 name 的工具的描述（空串是默认工具，见 sessionproto.FindHarness）；那台的核心没下发这种工具时是零值：
// 什么能力都没有、表都是空的。主线程上调用。
func (h *Hub) Harness(id, name string) sessionproto.HarnessInfo {
	info, _ := sessionproto.FindHarness(h.Harnesses(id), name)
	return info
}

// fetchHarnesses 问连接 c 的核心要工具描述，去掉中枢不认识的工具后交回主线程存在 c 上；没问成（或一种认识的都没有）时 c 上的不动。
// 连上后在后台调（runConnected），gen 是那一次连上的代次：答复晚到、连接已经又重连过时不存。
func (h *Hub) fetchHarnesses(ctx context.Context, c *chatConn, api *coreapi.Client, gen uint64) {
	list, err := api.Harnesses(ctx)
	if err != nil {
		log.Printf("hub: conn[%s] system.harnesses failed, keeping the descriptors it had: %v", c.id, err)
		return
	}
	if list = known(list); len(list) == 0 {
		log.Printf("hub: conn[%s] system.harnesses named no harness this build knows, keeping the descriptors it had", c.id)
		return
	}
	h.post(func() {
		if h.conns[c.id] == c && c.isCurrentGen(gen) {
			c.harnesses = list
			h.revs.Devices++
		}
	})
}

// known 是 list 里中枢编进去的描述也有的工具（中枢认得、各端画得了的），按 byTitle 排好。
func known(list []sessionproto.HarnessInfo) []sessionproto.HarnessInfo {
	var out []sessionproto.HarnessInfo
	for _, info := range list {
		if _, ok := sessionproto.FindHarness(builtinHarnesses, info.Name); ok && info.Name != "" {
			out = append(out, info)
		}
	}
	return byTitle(out)
}

// byTitle 是 list 按界面名（源语言的 Names.Title，不分大小写）字母序排好的副本。各端列工具的地方（设备页的工具列表、
// 新对话默认工具、对话的工具菜单）都照中枢给的先后画，加了新工具哪一端都不用改。核心里 harnessdef.All 的先后另有用处
// （谁先认领钩子输入、探测时推荐哪个当默认），不跟着改。
func byTitle(list []sessionproto.HarnessInfo) []sessionproto.HarnessInfo {
	out := slices.Clone(list)
	slices.SortStableFunc(out, compareTitle)
	return out
}

// compareTitle 是 byTitle 的先后：界面名（源语言）不分大小写比。
func compareTitle(a, b sessionproto.HarnessInfo) int {
	return cmp.Compare(strings.ToLower(a.Names.Title), strings.ToLower(b.Names.Title))
}
