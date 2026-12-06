package mobile

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/client/sshlink"
	"github.com/dzshzx/Zeta/hub/dirpicker"
	"github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/hub/settings"
)

// 远程主机目录选择器会话控制接口（托管 hub/dirpicker.State）：
//   - dirpicker.open：纯本地即时创建会话并返回 picker_id、state_seq、初始路径、本地 shortcuts 与加载中态
//   - dirpicker.go：驱动状态机前往路径/进入子目录/返回上级/刷新，拉取远端目录并返回最新快照
//   - dirpicker.set：同步路径栏文本与「显示隐藏文件夹」开关，返回带未提交标记、变淡与可确认判断的快照
//   - dirpicker.confirm：先用传入的本地最新 input 同步路径栏，再校验并确认当前目录；默认工作目录模式通过时自动保存
//   - dirpicker.close：关闭会话并取消在途请求
// 快照里的 entries 已按「显示隐藏文件夹」开关过滤，dirty、dim_list、can_confirm 都由 hub/dirpicker.State 算出，各端直接读。
// 非选择器路径仍保留既有的 device.checkcwd 与 device.setcwd。

const (
	dirListRPCTimeout = 20 * time.Second
	maxDirPickers     = 32

	dirConfirmAccept  = "accept"
	dirConfirmBlocked = "blocked"
	dirConfirmAskSave = "ask_save"
)

// DirPickerSnapshot 是 dirpicker.open、dirpicker.go、dirpicker.confirm 的统一快照应答。
// Entries（已按 ShowHidden 过滤）与 Shortcuts 始终是非 nil 数组（编码为 []），包括 stale / closed 应答。
type DirPickerSnapshot struct {
	PickerID string `json:"picker_id"`
	StateSeq uint64 `json:"state_seq"`
	Stale    bool   `json:"stale,omitempty"`
	Closed   bool   `json:"closed,omitempty"`

	Path        string               `json:"path"`
	Parent      string               `json:"parent"`
	Input       string               `json:"input"`
	Status      string               `json:"status"`
	Loading     bool                 `json:"loading"`
	Checking    bool                 `json:"checking"`
	Entries     []dirpicker.Entry    `json:"entries"`
	Total       int                  `json:"total"`
	Truncated   bool                 `json:"truncated"`
	ProblemKind string               `json:"problem_kind,omitempty"`
	Problem     string               `json:"problem,omitempty"`
	Unreachable string               `json:"unreachable,omitempty"`
	Shortcuts   []dirpicker.Shortcut `json:"shortcuts"`
	CanConfirm  bool                 `json:"can_confirm"`
	Dirty       bool                 `json:"dirty"`
	DimList     bool                 `json:"dim_list"`
	ShowHidden  bool                 `json:"show_hidden"`

	ConfirmOutcome  string `json:"confirm_outcome,omitempty"`
	ConfirmPath     string `json:"confirm_path,omitempty"`
	UncheckedReason string `json:"unchecked_reason,omitempty"`
	Off             bool   `json:"off,omitempty"`
}

type dirPickerOpenParams struct {
	ID      string `json:"id"`
	Mode    string `json:"mode"`
	Current string `json:"current"`
}

type dirPickerGoParams struct {
	PickerID string  `json:"picker_id"`
	Action   string  `json:"action,omitempty"`
	Path     string  `json:"path,omitempty"`
	Name     string  `json:"name,omitempty"`
	Input    *string `json:"input,omitempty"`
}

type dirPickerSetParams struct {
	PickerID   string  `json:"picker_id"`
	Input      *string `json:"input,omitempty"`
	ShowHidden *bool   `json:"show_hidden,omitempty"`
}

type dirPickerConfirmParams struct {
	PickerID string  `json:"picker_id"`
	Input    *string `json:"input,omitempty"`
}

type dirPickerCloseParams struct {
	PickerID string `json:"picker_id"`
}

type dirPickerPool struct {
	mu       sync.Mutex
	nextID   uint64
	sessions map[string]*dirPickerSession
	order    []string
}

type dirPickerSession struct {
	mu         sync.Mutex
	id         string
	deviceID   string
	state      *dirpicker.State
	stateSeq   uint64
	closed     bool
	listCancel context.CancelFunc
}

func (p *dirPickerPool) open(deviceID string, st *dirpicker.State) *dirPickerSession {
	p.mu.Lock()
	if p.sessions == nil {
		p.sessions = map[string]*dirPickerSession{}
	}
	p.nextID++
	id := fmt.Sprintf("dp-%d", p.nextID)
	sess := &dirPickerSession{
		id:       id,
		deviceID: deviceID,
		state:    st,
		stateSeq: 1,
	}
	p.sessions[id] = sess
	p.order = append(p.order, id)
	var evicted []*dirPickerSession
	for len(p.sessions) > maxDirPickers && len(p.order) > 0 {
		oldID := p.order[0]
		p.order = p.order[1:]
		if old, ok := p.sessions[oldID]; ok {
			delete(p.sessions, oldID)
			evicted = append(evicted, old)
		}
	}
	p.mu.Unlock()
	for _, old := range evicted {
		old.markClosed()
	}
	return sess
}

func (p *dirPickerPool) get(id string) *dirPickerSession {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sessions[id]
}

func (p *dirPickerPool) close(id string) {
	p.mu.Lock()
	sess := p.sessions[id]
	delete(p.sessions, id)
	p.mu.Unlock()
	if sess != nil {
		sess.markClosed()
	}
}

func (p *dirPickerPool) closeAll() {
	p.mu.Lock()
	sessions := make([]*dirPickerSession, 0, len(p.sessions))
	for _, sess := range p.sessions {
		sessions = append(sessions, sess)
	}
	clear(p.sessions)
	p.order = nil
	p.mu.Unlock()
	for _, sess := range sessions {
		sess.markClosed()
	}
}

func (s *dirPickerSession) markClosed() {
	s.mu.Lock()
	s.closed = true
	cancel := s.listCancel
	s.listCancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *dirPickerSession) cancelListLocked() {
	if s.listCancel != nil {
		s.listCancel()
		s.listCancel = nil
	}
}

func (s *dirPickerSession) snapshotLocked(outcome, confirmPath, uncheckedReason string, off bool) DirPickerSnapshot {
	st := s.state
	entries := slices.Clone(st.VisibleEntries())
	if entries == nil {
		entries = []dirpicker.Entry{}
	}
	shortcuts := slices.Clone(st.Shortcuts)
	if shortcuts == nil {
		shortcuts = []dirpicker.Shortcut{}
	}
	return DirPickerSnapshot{
		PickerID:        s.id,
		StateSeq:        s.stateSeq,
		Path:            st.Path,
		Parent:          st.Parent(),
		Input:           st.Input,
		Status:          dirPickerStatusString(st.Status()),
		Loading:         st.Loading,
		Checking:        st.Checking,
		Entries:         entries,
		Total:           st.Total,
		Truncated:       st.Truncated,
		ProblemKind:     string(st.ProblemKind),
		Problem:         st.Problem,
		Unreachable:     st.Unreachable,
		Shortcuts:       shortcuts,
		CanConfirm:      st.CanConfirm(),
		Dirty:           st.HasUncommittedInput(),
		DimList:         st.DimList(),
		ShowHidden:      st.ShowHidden,
		ConfirmOutcome:  outcome,
		ConfirmPath:     confirmPath,
		UncheckedReason: uncheckedReason,
		Off:             off,
	}
}

func closedDirPickerSnapshot(id string) DirPickerSnapshot {
	return DirPickerSnapshot{
		PickerID:  id,
		Closed:    true,
		Entries:   []dirpicker.Entry{},
		Shortcuts: []dirpicker.Shortcut{},
	}
}

func staleDirPickerSnapshot(id string, seq uint64) DirPickerSnapshot {
	return DirPickerSnapshot{
		PickerID:  id,
		StateSeq:  seq,
		Stale:     true,
		Entries:   []dirpicker.Entry{},
		Shortcuts: []dirpicker.Shortcut{},
	}
}

func dirPickerStatusString(s dirpicker.Status) string {
	switch s {
	case dirpicker.StatusEditing:
		return "editing"
	case dirpicker.StatusProblem:
		return "problem"
	case dirpicker.StatusUnreachable:
		return "unreachable"
	default:
		return "ready"
	}
}

func parseDirPickerMode(raw string) (dirpicker.Mode, error) {
	switch raw {
	case "", "new_chat":
		return dirpicker.ModeNewChat, nil
	case "default_cwd":
		return dirpicker.ModeDefaultCwd, nil
	default:
		return 0, fmt.Errorf("unknown dirpicker mode: %s", raw)
	}
}

func init() {
	reading("dirpicker.open", func(c *Core, p dirPickerOpenParams) (any, error) { return c.dirPickerOpen(p) })
	blocking("dirpicker.go", func(c *Core, p dirPickerGoParams) (any, error) { return c.dirPickerGo(p) })
	blocking("dirpicker.set", func(c *Core, p dirPickerSetParams) (any, error) { return c.dirPickerSet(p), nil })
	blocking("dirpicker.confirm", func(c *Core, p dirPickerConfirmParams) (any, error) { return c.dirPickerConfirm(p) })
	blocking("dirpicker.close", func(c *Core, p dirPickerCloseParams) (any, error) { return c.dirPickerClose(p) })
}

func (c *Core) dirPickerOpen(p dirPickerOpenParams) (DirPickerSnapshot, error) {
	mode, err := parseDirPickerMode(p.Mode)
	if err != nil {
		return DirPickerSnapshot{}, err
	}
	x, found := c.hub.Host(p.ID)
	if !found {
		return DirPickerSnapshot{}, locales.Err(locales.MobileDeviceGone)
	}
	st := dirpicker.New(dirpicker.Config{
		Mode:       mode,
		Current:    p.Current,
		DefaultCwd: x.DefaultCwd,
		Home:       x.Home,
		Recent:     c.hub.RecentDirs(p.ID),
	})
	st.BeginLoad(st.Path)
	sess := c.dirPickers.open(p.ID, st)
	sess.mu.Lock()
	snap := sess.snapshotLocked("", "", "", false)
	sess.mu.Unlock()
	return snap, nil
}

func (c *Core) dirPickerGo(p dirPickerGoParams) (DirPickerSnapshot, error) {
	sess := c.dirPickers.get(p.PickerID)
	if sess == nil {
		return closedDirPickerSnapshot(p.PickerID), nil
	}

	var (
		norm     string
		seq      uint64
		ok       bool
		deviceID string
		ctx      context.Context
		cancel   context.CancelFunc
	)
	sess.mu.Lock()
	if sess.closed {
		sess.mu.Unlock()
		return closedDirPickerSnapshot(p.PickerID), nil
	}
	sess.cancelListLocked()
	switch p.Action {
	case "", "path":
		sess.state.SetInput(p.Path)
		norm, seq, ok = sess.state.SubmitInput()
	case "enter":
		norm, seq, ok = sess.state.Enter(p.Name)
	case "up":
		norm, seq, ok = sess.state.GoUp()
	case "reload":
		if p.Input != nil && sess.state.Status() == dirpicker.StatusUnreachable {
			sess.state.SetInput(*p.Input)
		}
		norm, seq, ok = sess.state.Reload()
	default:
		sess.mu.Unlock()
		return DirPickerSnapshot{}, fmt.Errorf("unknown dirpicker action: %s", p.Action)
	}
	if !ok {
		sess.stateSeq++
		snap := sess.snapshotLocked("", "", "", false)
		sess.mu.Unlock()
		return snap, nil
	}
	ctx, cancel = context.WithTimeout(context.Background(), dirListRPCTimeout)
	sess.listCancel = cancel
	deviceID = sess.deviceID
	sess.mu.Unlock()
	defer cancel()

	var (
		found     bool
		lister    func(context.Context, string) dirpicker.ListResult
		shortcuts []dirpicker.Shortcut
	)
	c.Do(func() {
		_, found = c.hub.Host(deviceID)
		lister = c.hub.DirLister(deviceID)
		if found {
			shortcuts = c.hub.DirShortcuts(deviceID)
		}
	})
	res := lister(ctx, norm)

	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.closed {
		return closedDirPickerSnapshot(p.PickerID), nil
	}
	if !sess.state.ApplyList(seq, res) {
		return staleDirPickerSnapshot(p.PickerID, sess.stateSeq), nil
	}
	if found && len(shortcuts) > 0 {
		sess.state.Shortcuts = shortcuts
	}
	sess.stateSeq++
	return sess.snapshotLocked("", "", "", false), nil
}

// dirPickerSet 把路径栏文本与「显示隐藏文件夹」开关交给状态机，不发起列目录。
func (c *Core) dirPickerSet(p dirPickerSetParams) DirPickerSnapshot {
	sess := c.dirPickers.get(p.PickerID)
	if sess == nil {
		return closedDirPickerSnapshot(p.PickerID)
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.closed {
		return closedDirPickerSnapshot(p.PickerID)
	}
	if p.Input != nil {
		sess.state.SetInput(*p.Input)
	}
	if p.ShowHidden != nil {
		sess.state.SetShowHidden(*p.ShowHidden)
	}
	sess.stateSeq++
	return sess.snapshotLocked("", "", "", false)
}

type confirmStart struct {
	target   string
	seq      uint64
	mode     dirpicker.Mode
	deviceID string
	done     bool
	reply    DirPickerSnapshot
}

func (s *dirPickerSession) beginConfirm(input *string) confirmStart {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return confirmStart{done: true, reply: closedDirPickerSnapshot(s.id)}
	}
	if s.state.Loading || s.state.Checking {
		return confirmStart{done: true, reply: s.snapshotLocked("", "", "", false)}
	}
	if input != nil {
		// 客户端点「使用」时带上路径栏的最新文本，免得 dirpicker.set 还在路上时按旧文本判断
		s.state.SetInput(*input)
	}
	target, seq, ok := s.state.BeginCheck()
	if !ok {
		if input != nil {
			s.stateSeq++
		}
		if input != nil && s.state.Status() == dirpicker.StatusUnreachable {
			s.cancelListLocked()
			s.state.BeginLoad(*input)
			return confirmStart{done: true, reply: s.snapshotLocked(dirConfirmBlocked, "", "", false)}
		}
		return confirmStart{done: true, reply: s.snapshotLocked("", "", "", false)}
	}
	return confirmStart{
		target:   target,
		seq:      seq,
		mode:     s.state.Mode,
		deviceID: s.deviceID,
	}
}

func (c *Core) runDirCheck(deviceID string, mode dirpicker.Mode, target string) (dirpicker.CheckResult, bool) {
	var (
		x        sshlink.Host
		found    bool
		savedCwd string
		check    func(string) dirpicker.CheckResult
	)
	c.Do(func() {
		x, found = c.hub.Host(deviceID)
		if found {
			savedCwd = x.DefaultCwd
			if deviceID == settings.Local {
				savedCwd = c.hub.LocalCwd()
			}
			check = c.hub.DirCheck(deviceID)
		}
	})
	if !found {
		return dirpicker.CheckResult{Path: target, Unchecked: locales.HubDeletedDevice()}, false
	}
	if mode == dirpicker.ModeDefaultCwd && target == savedCwd {
		return dirpicker.CheckResult{Path: target}, false
	}
	res := check(target)
	needsSave := mode == dirpicker.ModeDefaultCwd && res.Problem == "" && res.Unchecked == "" && !res.Off
	return res, needsSave
}

func (s *dirPickerSession) finishConfirm(seq uint64, target string, res dirpicker.CheckResult) (DirPickerSnapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return closedDirPickerSnapshot(s.id), false
	}
	action, applied := s.state.ApplyCheck(seq, res)
	if !applied {
		return staleDirPickerSnapshot(s.id, s.stateSeq), false
	}
	resolved := cmp.Or(res.Path, target)
	s.stateSeq++
	switch action {
	case dirpicker.ConfirmAccept:
		return s.snapshotLocked(dirConfirmAccept, resolved, "", false), true
	case dirpicker.ConfirmAskSave:
		return s.snapshotLocked(dirConfirmAskSave, resolved, res.Unchecked, res.Off), false
	default:
		return s.snapshotLocked(dirConfirmBlocked, "", "", false), false
	}
}

func (c *Core) dirPickerConfirm(p dirPickerConfirmParams) (DirPickerSnapshot, error) {
	sess := c.dirPickers.get(p.PickerID)
	if sess == nil {
		return closedDirPickerSnapshot(p.PickerID), nil
	}
	start := sess.beginConfirm(p.Input)
	if start.done {
		return start.reply, nil
	}
	res, needsSave := c.runDirCheck(start.deviceID, start.mode, start.target)
	snap, accepted := sess.finishConfirm(start.seq, start.target, res)
	if accepted && needsSave {
		var saveErr error
		c.Do(func() {
			if _, exists := c.hub.Host(start.deviceID); exists {
				saveErr = c.hub.SetHostCwd(start.deviceID, snap.ConfirmPath)
			}
		})
		if saveErr != nil {
			return DirPickerSnapshot{}, saveErr
		}
	}
	return snap, nil
}

func (c *Core) dirPickerClose(p dirPickerCloseParams) (OKReply, error) {
	c.dirPickers.close(p.PickerID)
	return ok, nil
}
