package harnesscfg

import (
	"context"

	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/async"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
)

// loadState 管配置子页首次读取与重试的状态：用单飞槽挡住晚到的旧请求，首次失败原地留错和重试，
// 已有数据时再读失败走弹窗提示，不抹掉已有列表。
type loadState struct {
	received uint64 // 成功接受的新数据次数，用于更新当前页的列表
	slot     *async.Slot
	writeGen uint64
	err      error
}

type errorKey struct {
	set  bool
	text string
}

func errorKeyOf(err error) errorKey {
	return errorKey{err != nil, clientlocales.ErrorText(err)}
}

func errorKeyIf(cond bool, err error) errorKey {
	if !cond {
		return errorKey{}
	}
	return errorKeyOf(err)
}

type loadKey struct {
	received uint64
	err      errorKey
}

func (s *loadState) key() loadKey {
	return loadKey{s.received, errorKeyOf(s.err)}
}

func (s *loadState) bind(sc *async.Scope) {
	s.slot = sc.Slot()
}

func (s *loadState) goLoad(work func(ctx context.Context) func()) {
	s.writeGen++
	s.err = nil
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

func (s *loadState) succeed() {
	s.received++
	s.err = nil
}

func (s *loadState) fail(p *Page, title func() string, err error) {
	if s.received == 0 {
		s.err = err
		return
	}
	p.failed(title, err)
}

func (s *loadState) pending() bool {
	return s.received == 0 && s.err == nil
}

func (s *loadState) hasError() bool {
	return s.received == 0 && s.err != nil
}

func pendingRow(l *widget.List, failTitle string, err error, onRetry func()) {
	if err != nil {
		widget.ErrorRow(l, failTitle, clientlocales.ErrorText(err), onRetry)
		return
	}
	widget.LoadingRow(l, locales.CommonLoading())
}

func (s *loadState) render(l *widget.List, failTitle string, onRetry func()) bool {
	if s.received != 0 {
		return false
	}
	pendingRow(l, failTitle, s.err, onRetry)
	return true
}
