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

type saidHarnesses struct {
	src  *sessionproto.HarnessInfo
	lang string
	out  *[]sessionproto.HarnessInfo
}

func (c *Core) harnesses(backend string) *[]sessionproto.HarnessInfo {
	src, lang := hub.BuiltinHarnesses(), i18n.Locale()
	if backend != "" {
		src = c.hub.Harnesses(backend)
	}
	head := &src[0]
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
