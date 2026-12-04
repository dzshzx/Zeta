package claudecfg

import (
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
)

// loadState 管配置子页首次读取与重试的状态：用流水号挡住晚到的旧请求，首次失败原地留错和重试，
// 已有数据时再读失败走弹窗提示，不抹掉已有列表。
type loadState struct {
	round  uint64
	loaded bool
	err    string
}

// begin 开始一次读取：占下最新流水号并清掉上次原地错误。
func (s *loadState) begin(p *Page) func() bool {
	s.err = ""
	return p.latest(&s.round)
}

// succeed 标记已读到数据并清掉原地错误。
func (s *loadState) succeed() {
	s.loaded = true
	s.err = ""
}

// fail 结束一次失败的读取：尚未读出过数据时原地记错，已有数据时弹窗。
func (s *loadState) fail(p *Page, title string, err error) {
	if !s.loaded {
		s.err = err.Error()
		return
	}
	p.failed(title, err)
}

// hasError 报告首次读取是否处于原地失败态。
func (s *loadState) hasError() bool {
	return !s.loaded && s.err != ""
}

// render 在尚未读到数据时画加载行或原地失败行（带重试），返回 true 表示已画完占位。
func (s *loadState) render(l *widget.List, failTitle string, onRetry func()) bool {
	if s.loaded {
		return false
	}
	if s.err != "" {
		widget.ErrorRow(l, failTitle, s.err, onRetry)
		return true
	}
	loadingRow(l, locales.CommonLoading())
	return true
}
