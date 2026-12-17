package wintoast

import (
	"encoding/xml"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestGUIDRoundTripAndErrors(t *testing.T) {
	raw := "{53e31837-6600-4a81-9395-75cffe746f94}"
	g, err := ParseGUID(raw)
	if err != nil {
		t.Fatalf("ParseGUID failed: %v", err)
	}
	want := "{53E31837-6600-4A81-9395-75CFFE746F94}"
	if got := g.String(); got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
	if g.Data1 != 0x53E31837 || g.Data2 != 0x6600 || g.Data3 != 0x4A81 || g.Data4[0] != 0x93 || g.Data4[7] != 0x94 {
		t.Fatalf("unexpected GUID layout: %+v", g)
	}
	gNoBraces, err := ParseGUID("53E31837-6600-4A81-9395-75CFFE746F94")
	if err != nil || !g.Equal(gNoBraces) {
		t.Fatalf("ParseGUID without braces failed: err=%v equal=%v", err, g.Equal(gNoBraces))
	}

	for _, bad := range []string{"", "not-a-guid", "{53E31837-6600-4A81-9395-75CFFE746F9}", "{ZZZZ1837-6600-4A81-9395-75CFFE746F94}"} {
		if _, err := ParseGUID(bad); err == nil {
			t.Errorf("ParseGUID(%q) unexpectedly succeeded", bad)
		}
	}
}

func TestIdentityIsolation(t *testing.T) {
	rel := IdentityFor(true)
	dev := IdentityFor(false)

	if rel.AppName != "Zeta" || dev.AppName != "Zeta Dev" {
		t.Fatalf("AppName mismatch: rel=%q dev=%q", rel.AppName, dev.AppName)
	}
	if rel.AUMID == "" || dev.AUMID == "" || strings.EqualFold(rel.AUMID, dev.AUMID) {
		t.Fatalf("AUMID not isolated: rel=%q dev=%q", rel.AUMID, dev.AUMID)
	}
	if rel.CLSID == "" || dev.CLSID == "" || strings.EqualFold(rel.CLSID, dev.CLSID) || rel.CLSIDBytes.Equal(dev.CLSIDBytes) {
		t.Fatalf("CLSID not isolated: rel=%q dev=%q", rel.CLSID, dev.CLSID)
	}
	if rel.ShortcutName == dev.ShortcutName {
		t.Fatalf("ShortcutName not isolated: %q", rel.ShortcutName)
	}
	if rel.CLSIDBytes.String() != rel.CLSID {
		t.Fatalf("release CLSIDBytes mismatch: %s != %s", rel.CLSIDBytes.String(), rel.CLSID)
	}
	if dev.CLSIDBytes.String() != dev.CLSID {
		t.Fatalf("dev CLSIDBytes mismatch: %s != %s", dev.CLSIDBytes.String(), dev.CLSID)
	}

	// 不得与 Zeta.wxs 既有 UpgradeCode / ShortcutGuid 冲突。
	reserved := []string{
		"{D73FE446-DDAD-4182-B6F1-FC4F8AC025FB}",
		"{0E6F0C7A-5A43-4D1E-9A52-3F0A8F6C2B71}",
		"{B2AA700B-0F79-4508-B34A-BBF2039D05CA}",
		"{32869AF5-C651-479C-8841-4B215F906F38}",
	}
	for _, r := range reserved {
		if strings.EqualFold(rel.CLSID, r) || strings.EqualFold(dev.CLSID, r) {
			t.Fatalf("CLSID collided with MSI GUID %s", r)
		}
	}
}

func TestHasEmbeddingArgAndLocalServerCommand(t *testing.T) {
	if !HasEmbeddingArg([]string{"-Embedding"}) {
		t.Fatal("expected -Embedding to match")
	}
	if !HasEmbeddingArg([]string{"--foo", "/embedding"}) {
		t.Fatal("expected /embedding to match")
	}
	if HasEmbeddingArg([]string{"--open", "session"}) {
		t.Fatal("unexpected match")
	}

	cmd, err := LocalServerCommand(`C:\Users\Alice\AppData\Local\Programs\Zeta Dev\Zeta Dev.exe`)
	if err != nil {
		t.Fatalf("LocalServerCommand failed: %v", err)
	}
	want := `"C:\Users\Alice\AppData\Local\Programs\Zeta Dev\Zeta Dev.exe" -Embedding`
	if cmd != want {
		t.Fatalf("got %q, want %q", cmd, want)
	}
	for _, bad := range []string{"", `C:\bad"path\Zeta.exe`, "C:\\bad\nZeta.exe"} {
		if _, err := LocalServerCommand(bad); err == nil {
			t.Errorf("LocalServerCommand(%q) should fail", bad)
		}
	}
}

func TestArgsEncodeDecodeAndValidation(t *testing.T) {
	cases := []ActivationArgs{
		{Action: ActionOpen, NoteID: "zeta-box/s1", Token: "tok123"},
		{Action: ActionApprove, NoteID: "zeta-box/s1", RequestID: "req-42", Token: "tok123"},
		{Action: ActionDeny, NoteID: "zeta-new", RequestID: "req-99", Token: "tok456"},
	}
	for _, in := range cases {
		enc, err := EncodeArgs(in)
		if err != nil {
			t.Fatalf("EncodeArgs(%+v) error: %v", in, err)
		}
		got, err := DecodeArgs(enc)
		if err != nil {
			t.Fatalf("DecodeArgs(%q) error: %v", enc, err)
		}
		if got != in {
			t.Fatalf("roundtrip mismatch: got %+v, want %+v", got, in)
		}
	}

	// 非法编码输入
	badEncode := []ActivationArgs{
		{Action: "exec", NoteID: "zeta-1", RequestID: "r1"},
		{Action: ActionApprove, NoteID: "zeta-1"}, // 缺少 RequestID
		{Action: ActionDeny, NoteID: "zeta-1"},    // 缺少 RequestID
		{Action: ActionOpen, NoteID: ""},
		{Action: ActionApprove, NoteID: "zeta-1", RequestID: "r1\x00evil"},
		{Action: ActionApprove, NoteID: "zeta-1", RequestID: strings.Repeat("a", maxArgsLen+1)},
	}
	for _, in := range badEncode {
		if _, err := EncodeArgs(in); err == nil {
			t.Errorf("EncodeArgs(%+v) should fail", in)
		}
	}

	// 篡改/非法解码输入
	badDecode := []string{
		"",
		"v=2&a=approve&n=zeta-1&r=p1",
		"v=1&a=approve&n=zeta-1",
		"v=1&a=approve&n=zeta-1&r=p1&extra=injected",
		"v=1&a=approve&a=deny&n=zeta-1&r=p1",
		"v=1&a=unknown&n=zeta-1&r=p1",
		"v=1&a=open&n=zeta-1&t=bad%00tok",
		"%zz",
	}
	for _, raw := range badDecode {
		if _, err := DecodeArgs(raw); err == nil {
			t.Errorf("DecodeArgs(%q) should fail", raw)
		}
	}
}

func TestBuildXMLAndEscaping(t *testing.T) {
	launch, err := EncodeArgs(ActivationArgs{Action: ActionOpen, NoteID: "zeta-b/s1", Token: "t1"})
	if err != nil {
		t.Fatal(err)
	}
	approve, err := EncodeArgs(ActivationArgs{Action: ActionApprove, NoteID: "zeta-b/s1", RequestID: "p1", Token: "t1"})
	if err != nil {
		t.Fatal(err)
	}
	deny, err := EncodeArgs(ActivationArgs{Action: ActionDeny, NoteID: "zeta-b/s1", RequestID: "p1", Token: "t1"})
	if err != nil {
		t.Fatal(err)
	}

	rawXML, err := BuildXML(Toast{
		Title:  `Fix <script> & "quotes" 'single'` + "\x00\x07",
		Body:   "Run rm -rf & check <tag> > output",
		Launch: launch,
		Actions: []Action{
			{Label: `允许 <ok> & "yes"`, Arguments: approve},
			{Label: "拒绝", Arguments: deny},
		},
	})
	if err != nil {
		t.Fatalf("BuildXML failed: %v", err)
	}

	// 用标准库 XML 解析器严格验证可解析且还原值完全一致。
	var parsed struct {
		XMLName xml.Name `xml:"toast"`
		Launch  string   `xml:"launch,attr"`
		Visual  struct {
			Binding struct {
				Template string   `xml:"template,attr"`
				Texts    []string `xml:"text"`
			} `xml:"binding"`
		} `xml:"visual"`
		Actions struct {
			List []struct {
				Content        string `xml:"content,attr"`
				Arguments      string `xml:"arguments,attr"`
				ActivationType string `xml:"activationType,attr"`
			} `xml:"action"`
		} `xml:"actions"`
	}
	if err := xml.Unmarshal([]byte(rawXML), &parsed); err != nil {
		t.Fatalf("generated XML invalid: %v\n%s", err, rawXML)
	}
	if parsed.Launch != launch {
		t.Fatalf("launch = %q, want %q", parsed.Launch, launch)
	}
	if parsed.Visual.Binding.Template != "ToastGeneric" {
		t.Fatalf("template = %q", parsed.Visual.Binding.Template)
	}
	if len(parsed.Visual.Binding.Texts) != 2 {
		t.Fatalf("texts = %q", parsed.Visual.Binding.Texts)
	}
	if parsed.Visual.Binding.Texts[0] != `Fix <script> & "quotes" 'single'` {
		t.Fatalf("title = %q", parsed.Visual.Binding.Texts[0])
	}
	if len(parsed.Actions.List) != 2 {
		t.Fatalf("actions count = %d", len(parsed.Actions.List))
	}
	if parsed.Actions.List[0].Content != `允许 <ok> & "yes"` || parsed.Actions.List[0].Arguments != approve || parsed.Actions.List[0].ActivationType != "background" {
		t.Fatalf("action[0] = %+v", parsed.Actions.List[0])
	}
	if parsed.Actions.List[1].Content != "拒绝" || parsed.Actions.List[1].Arguments != deny || parsed.Actions.List[1].ActivationType != "background" {
		t.Fatalf("action[1] = %+v", parsed.Actions.List[1])
	}

	// ToastTag 稳定性与长度上限
	tag1 := ToastTag("zeta-very-long-backend-name/" + strings.Repeat("会话", 40))
	tag2 := ToastTag("zeta-other/s2")
	if len(tag1) != 16 || tag1 == tag2 || tag1 != ToastTag("zeta-very-long-backend-name/"+strings.Repeat("会话", 40)) {
		t.Fatalf("unexpected ToastTag: tag1=%q tag2=%q", tag1, tag2)
	}

	if _, err := BuildXML(Toast{}); err == nil {
		t.Fatal("empty toast should return error")
	}
}

func TestClipRunesBoundary(t *testing.T) {
	exact200 := strings.Repeat("汉", maxToastTitleRunes)
	over201 := strings.Repeat("汉", maxToastTitleRunes+1)
	want201 := strings.Repeat("汉", maxToastTitleRunes-1) + "…"

	// 通过 BuildXML 端到端验证 200 汉字标题不截断、201 汉字标题精确截断为 199 字+…
	rawExact, err := BuildXML(Toast{Title: exact200})
	if err != nil {
		t.Fatal(err)
	}
	rawOver, err := BuildXML(Toast{Title: over201})
	if err != nil {
		t.Fatal(err)
	}
	var pExact, pOver struct {
		Texts []string `xml:"visual>binding>text"`
	}
	if err := xml.Unmarshal([]byte(rawExact), &pExact); err != nil || len(pExact.Texts) != 1 || pExact.Texts[0] != exact200 {
		t.Fatalf("BuildXML exact 200 mismatch: err=%v texts=%q", err, pExact.Texts)
	}
	if err := xml.Unmarshal([]byte(rawOver), &pOver); err != nil || len(pOver.Texts) != 1 || pOver.Texts[0] != want201 {
		t.Fatalf("BuildXML over 201 mismatch: err=%v texts=%q", err, pOver.Texts)
	}
}

type fakeBackend struct {
	mu      sync.Mutex
	initErr error
	showErr error
	onRaw   func(appID, args string)
	shown   []shownToast
	removed []string
	closed  int
	id      Identity
}

type shownToast struct {
	tag, group, xml string
}

func (b *fakeBackend) Init(id Identity, onRaw func(appID, args string)) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.id = id
	b.onRaw = onRaw
	return b.initErr
}

func (b *fakeBackend) Show(tag, group, xmlStr string, done func(error)) {
	b.mu.Lock()
	err := b.showErr
	if err == nil {
		b.shown = append(b.shown, shownToast{tag: tag, group: group, xml: xmlStr})
	}
	b.mu.Unlock()
	done(err)
}

func (b *fakeBackend) Remove(tag, group string, done func(error)) {
	b.mu.Lock()
	b.removed = append(b.removed, group+":"+tag)
	b.mu.Unlock()
	done(nil)
}

func (b *fakeBackend) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed++
	return nil
}

func (b *fakeBackend) fire(args string) {
	b.mu.Lock()
	fn := b.onRaw
	aumid := b.id.AUMID
	b.mu.Unlock()
	if fn != nil {
		fn(aumid, args)
	}
}

type fakeFallback struct {
	mu        sync.Mutex
	shown     []Request
	withdrawn []string
}

func (f *fakeFallback) Show(req Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shown = append(f.shown, req)
}

func (f *fakeFallback) Withdraw(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.withdrawn = append(f.withdrawn, id)
}

func startManager(id Identity, backend Backend, fallback FallbackNotifier, cb Callbacks) *Manager {
	m := NewManager(id, fallback, cb, nil)
	m.Start(backend)
	return m
}

func extractActionArg(t *testing.T, rawXML, wantLabel string) string {
	t.Helper()
	var parsed struct {
		Actions struct {
			List []struct {
				Content   string `xml:"content,attr"`
				Arguments string `xml:"arguments,attr"`
			} `xml:"action"`
		} `xml:"actions"`
	}
	if err := xml.Unmarshal([]byte(rawXML), &parsed); err != nil {
		t.Fatalf("unmarshal toast xml: %v", err)
	}
	for _, a := range parsed.Actions.List {
		if a.Content == wantLabel {
			return a.Arguments
		}
	}
	t.Fatalf("action %q not found in %s", wantLabel, rawXML)
	return ""
}

func extractLaunchArg(t *testing.T, rawXML string) string {
	t.Helper()
	var parsed struct {
		Launch string `xml:"launch,attr"`
	}
	if err := xml.Unmarshal([]byte(rawXML), &parsed); err != nil {
		t.Fatalf("unmarshal toast xml: %v", err)
	}
	return parsed.Launch
}

func TestManagerApproveDenyAndStaleRequest(t *testing.T) {
	fb := &fakeBackend{}
	fall := &fakeFallback{}
	var opened, fallbackOpened, approvedP1, deniedP1, approvedP2 int
	mgr := startManager(DevIdentity, fb, fall, Callbacks{
		OnOpen: func(fn func()) {
			opened++
			if fn != nil {
				fn()
			}
		},
		OnFallbackOpen: func() { fallbackOpened++ },
	})

	sessionOpened := 0
	mgr.Show(Request{
		ID:        "zeta-box/s1",
		Title:     "对话一",
		Body:      "需要你确认：ls",
		RequestID: "p1",
		OnOpen:    func() { sessionOpened++ },
		Buttons: []Button{
			{ID: ActionApprove, Label: "允许", OnClick: func() { approvedP1++ }},
			{ID: ActionDeny, Label: "拒绝", OnClick: func() { deniedP1++ }},
		},
	})
	if len(fb.shown) != 1 {
		t.Fatalf("shown = %d, want 1", len(fb.shown))
	}
	p1ApproveArgs := extractActionArg(t, fb.shown[0].xml, "允许")
	p1DenyArgs := extractActionArg(t, fb.shown[0].xml, "拒绝")
	p1LaunchArgs := extractLaunchArg(t, fb.shown[0].xml)

	// 伪造/跨进程旧令牌的 approve 必须被拦截
	forged, err := EncodeArgs(ActivationArgs{Action: ActionApprove, NoteID: "zeta-box/s1", RequestID: "p1", Token: "wrong-token"})
	if err != nil {
		t.Fatal(err)
	}
	fb.fire(forged)
	if approvedP1 != 0 || opened != 0 || fallbackOpened != 0 {
		t.Fatalf("forged approve should be ignored: approvedP1=%d opened=%d fallbackOpened=%d", approvedP1, opened, fallbackOpened)
	}

	// 旧进程遗留 open 仅触发 OnFallbackOpen，不执行当前进程回调
	staleOpen, err := EncodeArgs(ActivationArgs{Action: ActionOpen, NoteID: "zeta-box/s1", Token: "old-proc-token"})
	if err != nil {
		t.Fatal(err)
	}
	fb.fire(staleOpen)
	if fallbackOpened != 1 || sessionOpened != 0 {
		t.Fatalf("stale open: fallbackOpened=%d sessionOpened=%d", fallbackOpened, sessionOpened)
	}

	// 正常点击「允许」：不强拉主窗口，仅触发一次
	fb.fire(p1ApproveArgs)
	fb.fire(p1ApproveArgs) // 重复点击应忽略
	fb.fire(p1DenyArgs)    // 已消费后点拒绝应忽略
	if approvedP1 != 1 || deniedP1 != 0 || opened != 0 {
		t.Fatalf("after approve: approvedP1=%d deniedP1=%d opened=%d", approvedP1, deniedP1, opened)
	}

	// 同一会话来了新请求 p2：再次点击旧的 p1 参数必须被拦截，只有 p2 参数生效
	mgr.Show(Request{
		ID:        "zeta-box/s1",
		Title:     "对话一",
		Body:      "需要你确认：git status",
		RequestID: "p2",
		OnOpen:    func() { sessionOpened++ },
		Buttons: []Button{
			{ID: ActionApprove, Label: "允许", OnClick: func() { approvedP2++ }},
		},
	})
	p2ApproveArgs := extractActionArg(t, fb.shown[1].xml, "允许")
	fb.fire(p1ApproveArgs)
	if approvedP1 != 1 || approvedP2 != 0 {
		t.Fatalf("stale p1 leaked into p2: p1=%d p2=%d", approvedP1, approvedP2)
	}
	fb.fire(p2ApproveArgs)
	if approvedP2 != 1 {
		t.Fatalf("p2 approve = %d, want 1", approvedP2)
	}

	// 点通知本体打开对应会话
	fb.fire(p1LaunchArgs)
	if opened != 1 || sessionOpened != 1 {
		t.Fatalf("body open: opened=%d sessionOpened=%d", opened, sessionOpened)
	}

	// 撤回后，新发的 p3 按钮回调也失效，且底层收到 Remove
	approvedP3 := 0
	mgr.Show(Request{
		ID:        "zeta-box/s1",
		Title:     "对话一",
		Body:      "需要你确认：pwd",
		RequestID: "p3",
		Buttons:   []Button{{ID: ActionApprove, Label: "允许", OnClick: func() { approvedP3++ }}},
	})
	p3ApproveArgs := extractActionArg(t, fb.shown[2].xml, "允许")
	mgr.Withdraw("zeta-box/s1")
	fb.fire(p3ApproveArgs)
	if approvedP3 != 0 {
		t.Fatalf("withdrawn note fired: %d", approvedP3)
	}
	if len(fb.removed) != 1 || fb.removed[0] != "zeta:"+ToastTag("zeta-box/s1") {
		t.Fatalf("removed = %q", fb.removed)
	}

	// Close 幂等
	if err := mgr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := mgr.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if fb.closed != 1 {
		t.Fatalf("backend closed %d times, want 1", fb.closed)
	}
}

func TestManagerFallbackOnInitAndShowError(t *testing.T) {
	// 场景 1：WinRT 初始化失败，自动降级为 fallback
	fbFailInit := &fakeBackend{initErr: errors.New("winrt unsupported")}
	fall1 := &fakeFallback{}
	mgr1 := startManager(ReleaseIdentity, fbFailInit, fall1, Callbacks{})
	mgr1.Show(Request{ID: "zeta-box/s1", Title: "T", Body: "B"})
	mgr1.Withdraw("zeta-box/s1")
	if len(fall1.shown) != 1 || len(fall1.withdrawn) != 1 || fall1.withdrawn[0] != "zeta-box/s1" {
		t.Fatalf("fallback1 shown=%d withdrawn=%q", len(fall1.shown), fall1.withdrawn)
	}

	// 场景 2：Init 成功但 Show 失败，单条自动回退并在 Withdraw 时两边都撤回
	fbFailShow := &fakeBackend{showErr: errors.New("notifier failed")}
	fall2 := &fakeFallback{}
	mgr2 := startManager(ReleaseIdentity, fbFailShow, fall2, Callbacks{})
	mgr2.Show(Request{ID: "zeta-box/s2", Title: "T2", Body: "B2"})
	mgr2.Withdraw("zeta-box/s2")
	if len(fall2.shown) != 1 || len(fall2.withdrawn) != 1 || fall2.withdrawn[0] != "zeta-box/s2" {
		t.Fatalf("fallback2 shown=%d withdrawn=%q", len(fall2.shown), fall2.withdrawn)
	}
	if len(fbFailShow.removed) != 1 {
		t.Fatalf("expected native Remove on Withdraw, got %q", fbFailShow.removed)
	}
	_ = mgr2.Close()
}

type immediateActivateBackend struct {
	fakeBackend
	wg sync.WaitGroup
}

func (b *immediateActivateBackend) Init(id Identity, onRaw func(appID, args string)) error {
	if err := b.fakeBackend.Init(id, onRaw); err != nil {
		return err
	}
	// 模拟 -Embedding 冷启动：CoRegisterClassObject 返回瞬间 COM RPC 线程即并发派发激活事件。
	staleOpen, _ := EncodeArgs(ActivationArgs{Action: ActionOpen, NoteID: "zeta-box/old", Token: "prev-proc"})
	for _, args := range []string{"", staleOpen} {
		b.wg.Add(1)
		go func(a string) {
			defer b.wg.Done()
			onRaw(id.AUMID, a)
		}(args)
	}
	return nil
}

func TestManagerImmediateActivationDuringInit(t *testing.T) {
	b := &immediateActivateBackend{}
	var fallbackOpened atomic.Int32
	mgr := startManager(DevIdentity, b, &fakeFallback{}, Callbacks{
		OnFallbackOpen: func() { fallbackOpened.Add(1) },
	})
	b.wg.Wait()
	defer mgr.Close()

	if got := fallbackOpened.Load(); got != 2 {
		t.Fatalf("cold-start fallback opens = %d, want 2", got)
	}
}

func TestManagerConcurrentRace(t *testing.T) {
	fb := &fakeBackend{}
	mgr := startManager(DevIdentity, fb, &fakeFallback{}, Callbacks{})
	defer mgr.Close()

	var fired atomic.Int32
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			reqID := "req-" + string(rune('a'+n))
			mgr.Show(Request{
				ID:        "zeta-box/race",
				Title:     "并发测试",
				Body:      "需要你确认",
				RequestID: reqID,
				Buttons: []Button{
					{ID: ActionApprove, Label: "允许", OnClick: func() { fired.Add(1) }},
				},
			})
			args, _ := EncodeArgs(ActivationArgs{
				Action:    ActionApprove,
				NoteID:    "zeta-box/race",
				RequestID: reqID,
				Token:     mgr.token,
			})
			fb.fire(args)
			mgr.Withdraw("zeta-box/race")
		}(i)
	}
	wg.Wait()
	if fired.Load() > 8 {
		t.Fatalf("unexpected fire count: %d", fired.Load())
	}
}

type closeDuringShowBackend struct {
	fakeBackend
	mgr *Manager
}

func (b *closeDuringShowBackend) Show(_, _, _ string, done func(error)) {
	_ = b.mgr.Close()
	done(errors.New("backend closed"))
}

func TestManagerFallbackWithdrawAndCloseRaces(t *testing.T) {
	// 1. 系统通知接上之前走 fallback 的通知，接上之后 Withdraw 仍通知 fallback 清理
	fb := &fakeBackend{}
	fall := &fakeFallback{}
	mgr := NewManager(ReleaseIdentity, fall, Callbacks{}, nil)
	mgr.Show(Request{ID: "zeta-box/pre-init", Title: "T0", Body: "B0"})
	mgr.Start(fb)
	mgr.Withdraw("zeta-box/pre-init")
	if len(fall.shown) != 1 || len(fall.withdrawn) != 1 || fall.withdrawn[0] != "zeta-box/pre-init" {
		t.Fatalf("fallback shown=%d withdrawn=%q", len(fall.shown), fall.withdrawn)
	}
	fall.shown, fall.withdrawn = nil, nil

	// 2. 同 ID 上次走 fallback，下次原生成功时自动撤回旧 fallback 通知
	fb.showErr = errors.New("temporary error")
	mgr.Show(Request{ID: "zeta-box/flip", Title: "T1", Body: "B1"})
	if len(fall.shown) != 1 {
		t.Fatalf("expected fallback show, got %d", len(fall.shown))
	}
	fb.showErr = nil
	fall.withdrawn = nil
	mgr.Show(Request{ID: "zeta-box/flip", Title: "T2", Body: "B2"})
	if len(fall.withdrawn) != 1 || fall.withdrawn[0] != "zeta-box/flip" {
		t.Fatalf("expected stale fallback withdrawn on native recovery, got %q", fall.withdrawn)
	}
	_ = mgr.Close()

	// 3. backend.Show 与 Close 并发导致失败时，不再向 fallback 投递新通知
	fall3 := &fakeFallback{}
	cb := &closeDuringShowBackend{}
	mgr3 := startManager(ReleaseIdentity, cb, fall3, Callbacks{})
	cb.mgr = mgr3
	mgr3.Show(Request{ID: "zeta-box/closing", Title: "T3", Body: "B3"})
	if len(fall3.shown) != 0 {
		t.Fatalf("closed manager must not invoke fallback.Show, got %d", len(fall3.shown))
	}
}

// heldBackend 把发送结果攒着，由测试决定什么时候报告。
type heldBackend struct {
	fakeBackend
	dones []func(error)
}

func (b *heldBackend) Show(_, _, _ string, done func(error)) { b.dones = append(b.dones, done) }

func TestManagerLateResults(t *testing.T) {
	b := &heldBackend{}
	fall := &fakeFallback{}
	mgr := NewManager(ReleaseIdentity, fall, Callbacks{}, nil)
	show := func(title string) { mgr.Show(Request{ID: "zeta-box/s1", Title: title}) }
	show("启动前")
	mgr.Start(b)

	// 已被下一条换掉的通知，结果晚到也不动回退通道；气泡由最后一条的结果撤掉
	show("旧")
	show("新")
	b.dones[0](errors.New("failed"))
	if len(fall.shown) != 1 || len(fall.withdrawn) != 0 {
		t.Fatalf("旧通知的结果：shown=%d withdrawn=%q", len(fall.shown), fall.withdrawn)
	}
	b.dones[1](nil)
	if len(fall.shown) != 1 || len(fall.withdrawn) != 1 {
		t.Fatalf("新通知发出后：shown=%d withdrawn=%q", len(fall.shown), fall.withdrawn)
	}

	// 撤回之后才报失败：不再弹气泡
	show("撤回")
	mgr.Withdraw("zeta-box/s1")
	b.dones[2](errors.New("failed"))
	if len(fall.shown) != 1 {
		t.Fatalf("撤回后又弹了气泡：shown=%d", len(fall.shown))
	}

	// 初始化还没完就退出：后端接上时立刻关掉
	closing := NewManager(ReleaseIdentity, fall, Callbacks{}, nil)
	if err := closing.Close(); err != nil {
		t.Fatal(err)
	}
	late := &fakeBackend{}
	closing.Start(late)
	if late.closed != 1 {
		t.Fatalf("退出后接上的后端没关：closed=%d", late.closed)
	}
}
