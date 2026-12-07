package claudecfg

import (
	"context"

	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
)

// loadState 管配置子页首次读取与重试的状态：用单飞槽挡住晚到的旧请求，首次失败原地留错和重试，
// 已有数据时再读失败走弹窗提示，不抹掉已有列表。
type loadState struct {
	slot     *async.Slot
	writeGen uint64
	loaded   bool
	err      string
}

// bind 把读取槽绑定到当前子页的作用域，离页关闭时自动取消在途读取。
func (s *loadState) bind(sc *async.Scope) {
	s.slot = sc.Slot()
}

// goLoad 开始一次只读读取：清掉上次原地错误并经单飞槽执行。
func (s *loadState) goLoad(work func(ctx context.Context) func()) {
	s.writeGen++
	s.err = ""
	s.slot.GoTimeout(timeout, work)
}

// replace 取消在途读取并返回两个守卫：inView 守卫子页字段更新（离页或有更新读/写时失效），
// reportErr 守卫离页后仍向 Page 报告该次已提交写操作的失败（仅在页关闭或被同页更新操作覆盖时失效）。
func (s *loadState) replace(p *Page) (inView func() bool, reportErr func() bool) {
	s.writeGen++
	g := s.writeGen
	s.slot.Cancel()
	return s.slot.Pin(), func() bool { return s.writeGen == g && p.scope.Alive() }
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

// pendingRow 在尚未读到数据时画失败行（带重试）或加载行。
func pendingRow(l *widget.List, failTitle, errMsg string, onRetry func()) {
	if errMsg != "" {
		widget.ErrorRow(l, failTitle, errMsg, onRetry)
		return
	}
	loadingRow(l, locales.CommonLoading())
}

// render 在尚未读到数据时画加载行或原地失败行（带重试），返回 true 表示已画完占位。
func (s *loadState) render(l *widget.List, failTitle string, onRetry func()) bool {
	if s.loaded {
		return false
	}
	pendingRow(l, failTitle, s.err, onRetry)
	return true
}
