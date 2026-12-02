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
		return sessionproto.HarnessesReply{Harnesses: *c.harnessesIn(p.Backend, i18n.Locale())}, nil
	})
}

// saidHarnesses 是一份描述按一种语言说好的结果，按设备缓存（Core.said，只在核心的 goroutine 上读写）。
type saidHarnesses struct {
	src  *sessionproto.HarnessInfo // 说的是哪一份（hub.Harnesses 给的切片的头一项；同一份描述给的总是同一个切片）
	lang string
	out  *[]sessionproto.HarnessInfo
}

// harnessesIn 是设备 backend（空是中枢编进去的那份）的工具描述按语言 lang 说好的。描述和语言都没变时给上次的同一个指针，
// 所以带着它的 Device 仍能用 == 比较（state.delta 靠它判断设备变了没有），也不用每次出状态都重说一遍。
func (c *Core) harnessesIn(backend, lang string) *[]sessionproto.HarnessInfo {
	src := hub.BuiltinHarnesses()
	if backend != "" {
		src = c.hub.Harnesses(backend)
	}
	if c.said == nil {
		c.said = map[string]saidHarnesses{}
	}
	if s, ok := c.said[backend]; ok && s.lang == lang && len(src) > 0 && s.src == &src[0] {
		return s.out
	}
	out := make([]sessionproto.HarnessInfo, len(src))
	for i, h := range src {
		out[i] = h.In(lang)
	}
	s := saidHarnesses{lang: lang, out: &out}
	if len(src) > 0 {
		s.src = &src[0]
	}
	c.said[backend] = s
	return s.out
}
