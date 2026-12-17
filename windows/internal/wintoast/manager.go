package wintoast

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
)

// Backend 抽象底层系统 Toast 能力（Windows 上为 WinRT/COM 实现，测试与非 Windows 可注入替身或空实现）。
type Backend interface {
	Init(id Identity, onRawActivate func(appID, invokedArgs string)) error
	Show(tag, group, xml string) error
	Remove(tag, group string) error
	Close() error
}

// FallbackNotifier 是 WinRT Toast 不可用或发送失败时的回退通道（如 mygo 托盘气泡）。
type FallbackNotifier interface {
	Show(req Request)
	Withdraw(noteID string)
}

// Button 是通知上的一个快捷按钮及其点击回调。
type Button struct {
	ID      string // ActionApprove 或 ActionDeny
	Label   string
	OnClick func()
}

// Request 是交给 Manager 发出的一条通知请求。
type Request struct {
	ID        string
	Title     string
	Body      string
	Backend   string
	SessionID string
	RequestID string
	Buttons   []Button
	OnOpen    func()
}

type activeNote struct {
	requestID string
	onOpen    func()
	buttons   map[string]func()
	usedFall  bool
}

// Callbacks 是 Manager 在初始化底层 COM 类厂前绑定好的不可变回调，避免冷启动（如 -Embedding）竞态与丢事件。
type Callbacks struct {
	// OnOpen 在用户点击通知本体时调用（参数为该通知对应的打开会话回调，可能为 nil）。
	OnOpen func(open func())
	// OnFallbackOpen 在收到空参数或旧进程遗留 open 参数时调用，仅把窗口带到前台。
	OnFallbackOpen func()
}

// Manager 统一管理 WinRT Toast 发送、撤回、COM 激活回调分派（含令牌与 requestID 校验）以及降级回退。
type Manager struct {
	id             Identity
	backend        Backend
	fallback       FallbackNotifier
	logf           func(string, ...any)
	token          string
	onOpen         func(open func())
	onFallbackOpen func()

	mu     sync.Mutex
	native bool
	closed bool
	notes  map[string]*activeNote
}

// NewManager 初始化 Toast 管理器；回调在 backend.Init 之前完成绑定，若底层 WinRT 初始化失败或为 nil，自动降级为 fallback 且不报错崩溃。
func NewManager(id Identity, backend Backend, fallback FallbackNotifier, cb Callbacks, logf func(string, ...any)) *Manager {
	m := &Manager{
		id:             id,
		backend:        backend,
		fallback:       fallback,
		logf:           logf,
		token:          newSessionToken(),
		onOpen:         cb.OnOpen,
		onFallbackOpen: cb.OnFallbackOpen,
		notes:          map[string]*activeNote{},
	}
	if backend != nil {
		if err := backend.Init(id, m.handleRawActivation); err != nil {
			m.log("wintoast: native toast unavailable, falling back: %v", err)
		} else {
			m.mu.Lock()
			m.native = true
			m.mu.Unlock()
		}
	}
	return m
}

// Native 报告当前管理器是否正在使用原生 WinRT Toast（false 表示已降级回退）。
func (m *Manager) Native() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.native && !m.closed
}

// Show 发送或替换一条通知。若原生 WinRT 失败，自动回退到 fallback。
func (m *Manager) Show(req Request) {
	if m == nil || req.ID == "" {
		return
	}
	entry := &activeNote{
		requestID: req.RequestID,
		onOpen:    req.OnOpen,
	}
	if len(req.Buttons) > 0 && req.RequestID != "" {
		entry.buttons = make(map[string]func(), len(req.Buttons))
		for _, b := range req.Buttons {
			if b.ID == ActionApprove || b.ID == ActionDeny {
				if b.OnClick != nil {
					entry.buttons[b.ID] = b.OnClick
				}
			}
		}
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	native := m.native
	m.notes[req.ID] = entry
	m.mu.Unlock()

	if !native {
		m.showFallback(req, entry)
		return
	}

	xmlPayload, err := m.buildPayload(req)
	if err != nil {
		m.log("wintoast: build payload failed, falling back: %v", err)
		m.showFallback(req, entry)
		return
	}
	if err := m.backend.Show(ToastTag(req.ID), m.id.Group, xmlPayload); err != nil {
		m.log("wintoast: show failed, falling back: %v", err)
		m.showFallback(req, entry)
	}
}

// Withdraw 撤回指定编号的通知，并立即失效其挂起快捷按钮回调。
func (m *Manager) Withdraw(noteID string) {
	if m == nil || noteID == "" {
		return
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	entry := m.notes[noteID]
	delete(m.notes, noteID)
	native := m.native
	usedFall := entry != nil && entry.usedFall
	m.mu.Unlock()

	if native {
		if err := m.backend.Remove(ToastTag(noteID), m.id.Group); err != nil {
			m.log("wintoast: remove failed: %v", err)
		}
	}
	if m.fallback != nil && (!native || usedFall) {
		m.fallback.Withdraw(noteID)
	}
}

// Close 反注册底层 COM 类厂并释放资源，可安全重复调用。
func (m *Manager) Close() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	native := m.native
	m.notes = nil
	m.mu.Unlock()

	if native && m.backend != nil {
		return m.backend.Close()
	}
	return nil
}

func (m *Manager) buildPayload(req Request) (string, error) {
	launch, err := EncodeArgs(ActivationArgs{
		Action:    ActionOpen,
		NoteID:    req.ID,
		Backend:   req.Backend,
		SessionID: req.SessionID,
		Token:     m.token,
	})
	if err != nil {
		return "", err
	}
	var actions []Action
	if req.RequestID != "" {
		for _, b := range req.Buttons {
			if b.ID != ActionApprove && b.ID != ActionDeny {
				continue
			}
			encoded, err := EncodeArgs(ActivationArgs{
				Action:    b.ID,
				NoteID:    req.ID,
				Backend:   req.Backend,
				SessionID: req.SessionID,
				RequestID: req.RequestID,
				Token:     m.token,
			})
			if err != nil {
				return "", err
			}
			actions = append(actions, Action{Label: b.Label, Arguments: encoded})
		}
	}
	return BuildXML(Toast{
		Tag:     ToastTag(req.ID),
		Group:   m.id.Group,
		Title:   req.Title,
		Body:    req.Body,
		Launch:  launch,
		Actions: actions,
	})
}

func (m *Manager) handleRawActivation(_ string, invokedArgs string) {
	if invokedArgs == "" {
		m.triggerFallbackOpen()
		return
	}
	args, err := DecodeArgs(invokedArgs)
	if err != nil {
		m.log("wintoast: ignoring malformed activation args: %v", err)
		return
	}
	if args.Token != m.token {
		// 跨进程残留或伪造的 approve/deny 严禁执行；open 仅温和呼出主窗口而不执行旧回调。
		if args.Action == ActionOpen {
			m.triggerFallbackOpen()
		}
		return
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	entry := m.notes[args.NoteID]
	if args.Action == ActionOpen {
		var openFn func()
		if entry != nil {
			openFn = entry.onOpen
		}
		m.mu.Unlock()
		m.triggerOpen(openFn)
		return
	}

	// approve / deny：必须精确匹配当前挂起的 requestID，并一次性消费防止重复触发。
	if entry == nil || entry.requestID == "" || entry.requestID != args.RequestID {
		m.mu.Unlock()
		return
	}
	fn := entry.buttons[args.Action]
	if fn == nil {
		m.mu.Unlock()
		return
	}
	entry.buttons = nil
	entry.requestID = ""
	m.mu.Unlock()
	fn()
}

func (m *Manager) triggerOpen(openFn func()) {
	if m.onOpen != nil {
		m.onOpen(openFn)
		return
	}
	if openFn != nil {
		openFn()
	} else {
		m.triggerFallbackOpen()
	}
}

func (m *Manager) triggerFallbackOpen() {
	if m.onFallbackOpen != nil {
		m.onFallbackOpen()
	}
}

func (m *Manager) showFallback(req Request, entry *activeNote) {
	m.mu.Lock()
	if !m.closed && m.notes[req.ID] == entry {
		entry.usedFall = true
	}
	m.mu.Unlock()
	if m.fallback != nil {
		m.fallback.Show(req)
	}
}

func (m *Manager) log(format string, args ...any) {
	if m.logf != nil {
		m.logf(format, args...)
	}
}

func newSessionToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "fallback-token"
	}
	return hex.EncodeToString(b[:])
}
