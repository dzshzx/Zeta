package mobile

import (
	"github.com/dzshzx/Zeta/helper/sessionproto"
	"github.com/dzshzx/Zeta/hub"
	"github.com/egoist/mygo/i18n"
)

// 工具描述（docs/core.md「工具描述」）：state 里每台设备带着那台的（Device.Harnesses，连上核心、换了语言时随增量推来），
// 方法 harnesses 按需取一份，不给 backend 时是中枢编进去的那份（还没有设备、本机 Debian 还没装好时用）。叫法都已按界面语言说好。

type harnessesParams struct {
	// Backend 是哪台设备；空是中枢编进去的那份
	Backend string `json:"backend"`
}

func init() {
	reading("harnesses", func(c *Core, p harnessesParams) (any, error) {
		return sessionproto.HarnessesReply{Harnesses: *c.harnesses(p.Backend)}, nil
	})
}

// saidHarnesses 是一份描述按一种语言说好的结果，按设备缓存（Core.said，只在核心的 goroutine 上读写）。
type saidHarnesses struct {
	src  *sessionproto.HarnessInfo // 说的是哪一份：那份切片的头一项（中枢给的同一份描述总是同一个切片，换了一份才换）
	lang string
	out  *[]sessionproto.HarnessInfo
}

// harnesses 是设备 backend（空是中枢编进去的那份）的工具描述，按现在的界面语言说好。描述和语言都没变时给上次的同一个指针，
// 所以带着它的 Device 仍能用 == 比较（state.delta 靠它判断设备变了没有），也不用每次出状态都重说一遍。
func (c *Core) harnesses(backend string) *[]sessionproto.HarnessInfo {
	src, lang := hub.BuiltinHarnesses(), i18n.Locale()
	if backend != "" {
		src = c.hub.Harnesses(backend)
	}
	head := &src[0] // 中枢给的描述不会是空的（编进去的那份不空，核心答空的不存）
	if s, ok := c.said[backend]; ok && s.src == head && s.lang == lang {
		return s.out
	}
	out := make([]sessionproto.HarnessInfo, len(src))
	for i, h := range src {
		out[i] = h.In(lang)
	}
	c.said[backend] = saidHarnesses{src: head, lang: lang, out: &out}
	return &out
}

// forgetRemovedHarnesses 丢掉已经删掉的设备的缓存（state 里调）。
func (c *Core) forgetRemovedHarnesses() {
	for id := range c.said {
		if _, ok := c.hub.Host(id); id != "" && !ok {
			delete(c.said, id)
		}
	}
}
