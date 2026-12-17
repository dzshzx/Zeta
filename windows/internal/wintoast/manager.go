package wintoast

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
)

// Backend 抽象底层系统 Toast 能力（Windows 上为 WinRT/COM 实现，测试与非 Windows 可注入替身或空实现）。
type Backend interface {
	// Init 可能要等 COM 就绪，在后台调用；成功之后才会用到下面几个方法。
	Init(id Identity, onRawActivate func(appID, invokedArgs string)) error
	// Show 和 Remove 按调用顺序排队后立刻返回，结果经 done 报告（在哪个 goroutine 上不定）；Close 之后不再报告。
	Show(tag, group, xml string, done func(error))
	Remove(tag, group string, done func(error))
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
	RequestID string
	Buttons   []Button
	OnOpen    func()
}

type activeNote struct {
	requestID string
	onOpen    func()
	buttons   map[string]func()
	usedFall  bool // 这个编号在回退通道上还挂着一条（同编号的上一条留下的也算）
}

// Callbacks 是 Manager 在初始化底层 COM 类厂前绑定好的不可变回调，避免冷启动（如 -Embedding）竞态与丢事件。
type Callbacks struct {
	// Post 把发送结果的处理排回界面主线程；nil 时就地处理。
	Post func(func())
	// OnOpen 在用户点击通知本体时调用（参数为该通知对应的打开会话回调，可能为 nil）。
	OnOpen func(open func())
	// OnFallbackOpen 在收到空参数或旧进程遗留 open 参数时调用，仅把窗口带到前台。
	OnFallbackOpen func()
}

// Manager 统一管理 WinRT Toast 发送、撤回、COM 激活回调分派（含令牌与 requestID 校验）以及降级回退。
type Manager struct {
	id       Identity
	fallback FallbackNotifier
	logf     func(string, ...any)
	token    string
	cb       Callbacks

	mu      sync.Mutex
	backend Backend // Start 成功之前是 nil，通知走 fallback
	closed  bool
	notes   map[string]*activeNote
}

// NewManager 建一个先走 fallback 的 Toast 管理器；系统通知由 Start 接上。
func NewManager(id Identity, fallback FallbackNotifier, cb Callbacks, logf func(string, ...any)) *Manager {
	return &Manager{
		id:       id,
		fallback: fallback,
		logf:     logf,
		token:    newSessionToken(),
		cb:       cb,
		notes:    map[string]*activeNote{},
	}
}

// Start 初始化 backend（会阻塞，在后台调用），成功后新的通知改走它；失败时照旧走 fallback。
func (m *Manager) Start(backend Backend) {
	if err := backend.Init(m.id, m.handleRawActivation); err != nil {
		m.log("wintoast: native toast unavailable, falling back: %v", err)
		return
	}
	m.mu.Lock()
	closed := m.closed
	if !closed {
		m.backend = backend
	}
	m.mu.Unlock()
	if closed {
		_ = backend.Close()
	}
}

// Show 发送或替换一条通知，不等系统通知的结果；系统通知没接上或没发出去时走 fallback。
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
	if prev := m.notes[req.ID]; prev != nil {
		entry.usedFall = prev.usedFall
	}
	backend := m.backend
	m.notes[req.ID] = entry
	m.mu.Unlock()

	if backend == nil {
		m.showFallback(req, entry)
		return
	}
	xmlPayload, err := m.buildPayload(req)
	if err != nil {
		m.sent(req, entry, err)
		return
	}
	backend.Show(ToastTag(req.ID), m.id.Group, xmlPayload, func(err error) {
		m.post(func() { m.sent(req, entry, err) })
	})
}

// sent 收系统通知的发送结果：没发出去就回退，发出去了就撤掉同编号还挂在回退通道上的那条。
func (m *Manager) sent(req Request, entry *activeNote, err error) {
	if err != nil {
		m.log("wintoast: show failed, falling back: %v", err)
		m.showFallback(req, entry)
		return
	}
	m.mu.Lock()
	stale := m.notes[req.ID] == entry && entry.usedFall
	if stale {
		entry.usedFall = false
	}
	m.mu.Unlock()
	if stale && m.fallback != nil {
		m.fallback.Withdraw(req.ID)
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
	backend := m.backend
	usedFall := entry != nil && entry.usedFall
	m.mu.Unlock()

	if backend != nil {
		backend.Remove(ToastTag(noteID), m.id.Group, func(err error) {
			if err != nil {
				m.log("wintoast: remove failed: %v", err)
			}
		})
	}
	if m.fallback != nil && (backend == nil || usedFall) {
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
	backend := m.backend
	m.notes = nil
	m.mu.Unlock()

	if backend != nil {
		return backend.Close()
	}
	return nil
}

func (m *Manager) buildPayload(req Request) (string, error) {
	launch, err := EncodeArgs(ActivationArgs{
		Action: ActionOpen,
		NoteID: req.ID,
		Token:  m.token,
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
	if m.cb.OnOpen != nil {
		m.cb.OnOpen(openFn)
		return
	}
	if openFn != nil {
		openFn()
	} else {
		m.triggerFallbackOpen()
	}
}

func (m *Manager) triggerFallbackOpen() {
	if m.cb.OnFallbackOpen != nil {
		m.cb.OnFallbackOpen()
	}
}

func (m *Manager) showFallback(req Request, entry *activeNote) {
	m.mu.Lock()
	if m.closed || m.notes[req.ID] != entry {
		m.mu.Unlock()
		return
	}
	entry.usedFall = true
	m.mu.Unlock()
	if m.fallback != nil {
		m.fallback.Show(req)
	}
}

func (m *Manager) post(fn func()) {
	if m.cb.Post != nil {
		m.cb.Post(fn)
		return
	}
	fn()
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
