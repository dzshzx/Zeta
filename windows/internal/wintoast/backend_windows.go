//go:build windows

package wintoast

import (
	"fmt"
	"os"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const (
	rtClassXmlDocument              = "Windows.Data.Xml.Dom.XmlDocument"
	rtClassToastNotification        = "Windows.UI.Notifications.ToastNotification"
	rtClassToastNotificationManager = "Windows.UI.Notifications.ToastNotificationManager"
)

type workerCmdKind int

const (
	cmdShow workerCmdKind = iota
	cmdRemove
	cmdClose
)

type workerCmd struct {
	kind  workerCmdKind
	tag   string
	group string
	xml   string
	reply chan error
}

type winBackend struct {
	mu      sync.Mutex
	cmdCh   chan workerCmd
	done    chan struct{}
	started bool
	closed  bool
}

// NewNativeBackend 返回 Windows 原生 WinRT/COM Toast 后端。
func NewNativeBackend() Backend {
	return &winBackend{}
}

func (b *winBackend) Init(id Identity, onRawActivate func(appID, invokedArgs string)) error {
	b.mu.Lock()
	if b.started {
		b.mu.Unlock()
		return fmt.Errorf("wintoast: already initialized")
	}
	b.cmdCh = make(chan workerCmd, 16)
	b.done = make(chan struct{})
	b.started = true
	b.mu.Unlock()

	initDone := make(chan error, 1)
	go b.runWorker(id, onRawActivate, initDone)
	if err := <-initDone; err != nil {
		b.mu.Lock()
		b.closed = true
		b.mu.Unlock()
		return err
	}
	return nil
}

func (b *winBackend) Show(tag, group, xml string) error {
	return b.send(workerCmd{kind: cmdShow, tag: tag, group: group, xml: xml})
}

func (b *winBackend) Remove(tag, group string) error {
	return b.send(workerCmd{kind: cmdRemove, tag: tag, group: group})
}

func (b *winBackend) Close() error {
	b.mu.Lock()
	if !b.started || b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	ch := b.cmdCh
	done := b.done
	b.mu.Unlock()

	reply := make(chan error, 1)
	select {
	case ch <- workerCmd{kind: cmdClose, reply: reply}:
	case <-done:
		return nil
	}
	select {
	case err := <-reply:
		return err
	case <-done:
		return nil
	}
}

func (b *winBackend) send(cmd workerCmd) error {
	b.mu.Lock()
	if !b.started || b.closed {
		b.mu.Unlock()
		return fmt.Errorf("wintoast: backend not running")
	}
	ch := b.cmdCh
	done := b.done
	b.mu.Unlock()

	cmd.reply = make(chan error, 1)
	select {
	case ch <- cmd:
	case <-done:
		return fmt.Errorf("wintoast: backend closed")
	}
	select {
	case err := <-cmd.reply:
		return err
	case <-done:
		return fmt.Errorf("wintoast: backend closed")
	}
}

func (b *winBackend) runWorker(id Identity, onRawActivate func(appID, invokedArgs string), initDone chan<- error) {
	defer close(b.done)
	// 专用 MTA 线程：不与 mygo 的 STA 主线程冲突，COM RPC 直接在线程池派发 Activate，且保证 Show/Remove 严格有序。
	runtime.LockOSThread()

	p, err := loadWinProcs()
	if err != nil {
		initDone <- err
		return
	}

	hr, _, _ := syscall.SyscallN(p.roInitialize, roInitMultithreaded)
	needRoUninit := hr == sOK || hr == sFalse
	if hrFailed(hr) && uint32(hr) != rpcEChangedMode {
		initDone <- hrErr("RoInitialize", hr)
		return
	}
	if needRoUninit {
		defer syscall.SyscallN(p.roUninitialize)
	}

	_ = SetProcessAUMID(id.AUMID)
	if exePath, exeErr := os.Executable(); exeErr == nil && exePath != "" {
		// 快捷方式/注册表写入失败时仍尝试继续（例如开始菜单目录受限但 AppUserModelId 已可用）；若下方 WinRT 失败则会整体降级。
		_ = ensureRegistration(p, id, exePath)
	}

	targetID := registerTarget(onRawActivate)
	cf := newComObject(&cfVtbl, targetID)
	var cookie uint32
	clsid := id.CLSIDBytes
	hr, _, _ = syscall.SyscallN(
		p.coRegisterClassObject,
		uintptr(unsafe.Pointer(&clsid)),
		uintptr(unsafe.Pointer(cf)),
		clsctxLocalServer,
		regclsMultipleUse,
		uintptr(unsafe.Pointer(&cookie)),
	)
	runtime.KeepAlive(&clsid)
	if hrFailed(hr) {
		unregisterTarget(targetID)
		releaseComObject(cf)
		initDone <- hrErr("CoRegisterClassObject", hr)
		return
	}

	cleanupCOM := func() {
		_, _, _ = syscall.SyscallN(p.coRevokeClassObject, uintptr(cookie))
		unregisterTarget(targetID)
		releaseComObject(cf)
	}

	notifier, err := createToastNotifier(p, id.AUMID)
	if err != nil {
		cleanupCOM()
		initDone <- err
		return
	}
	defer func() {
		comRelease(notifier)
		cleanupCOM()
	}()

	initDone <- nil

	for cmd := range b.cmdCh {
		switch cmd.kind {
		case cmdShow:
			cmd.reply <- showToast(p, notifier, cmd.tag, cmd.group, cmd.xml)
		case cmdRemove:
			cmd.reply <- removeToast(p, id.AUMID, cmd.tag, cmd.group)
		case cmdClose:
			cmd.reply <- nil
			return
		}
	}
}

func createToastNotifier(p *winProcs, aumid string) (*comIface, error) {
	mgrClassH, err := newHString(p, rtClassToastNotificationManager)
	if err != nil {
		return nil, err
	}
	defer deleteHString(p, mgrClassH)

	var statics *comIface
	hr, _, _ := syscall.SyscallN(
		p.roGetActivationFactory,
		uintptr(mgrClassH),
		uintptr(unsafe.Pointer(&iidIToastNotificationManagerStatics)),
		uintptr(unsafe.Pointer(&statics)),
	)
	runtime.KeepAlive(&iidIToastNotificationManagerStatics)
	if hrFailed(hr) || statics == nil {
		return nil, hrErr("RoGetActivationFactory(ToastNotificationManager)", hr)
	}
	defer comRelease(statics)

	aumidH, err := newHString(p, aumid)
	if err != nil {
		return nil, err
	}
	defer deleteHString(p, aumidH)

	// IToastNotificationManagerStatics: CreateToastNotifier(6), CreateToastNotifierWithId(7)
	var notifier *comIface
	hr, _, _ = syscall.SyscallN(statics.vtbl[7], uintptr(unsafe.Pointer(statics)), uintptr(aumidH), uintptr(unsafe.Pointer(&notifier)))
	if hrFailed(hr) || notifier == nil {
		return nil, hrErr("CreateToastNotifierWithId", hr)
	}
	return notifier, nil
}

func showToast(p *winProcs, notifier *comIface, tag, group, xmlStr string) error {
	xmlClassH, err := newHString(p, rtClassXmlDocument)
	if err != nil {
		return err
	}
	defer deleteHString(p, xmlClassH)

	var insp *comIface
	hr, _, _ := syscall.SyscallN(p.roActivateInstance, uintptr(xmlClassH), uintptr(unsafe.Pointer(&insp)))
	if hrFailed(hr) || insp == nil {
		return hrErr("RoActivateInstance(XmlDocument)", hr)
	}
	defer comRelease(insp)

	xmlIO, err := comQueryInterface(insp, &iidIXmlDocumentIO)
	if err != nil {
		return err
	}
	defer comRelease(xmlIO)

	xmlH, err := newHString(p, xmlStr)
	if err != nil {
		return err
	}
	defer deleteHString(p, xmlH)

	// IXmlDocumentIO: LoadXml(6)
	if hr, _, _ := syscall.SyscallN(xmlIO.vtbl[6], uintptr(unsafe.Pointer(xmlIO)), uintptr(xmlH)); hrFailed(hr) {
		return hrErr("IXmlDocumentIO.LoadXml", hr)
	}

	xmlDoc, err := comQueryInterface(insp, &iidIXmlDocument)
	if err != nil {
		return err
	}
	defer comRelease(xmlDoc)

	toastClassH, err := newHString(p, rtClassToastNotification)
	if err != nil {
		return err
	}
	defer deleteHString(p, toastClassH)

	var factory *comIface
	hr, _, _ = syscall.SyscallN(
		p.roGetActivationFactory,
		uintptr(toastClassH),
		uintptr(unsafe.Pointer(&iidIToastNotificationFactory)),
		uintptr(unsafe.Pointer(&factory)),
	)
	if hrFailed(hr) || factory == nil {
		return hrErr("RoGetActivationFactory(ToastNotification)", hr)
	}
	defer comRelease(factory)

	// IToastNotificationFactory: CreateToastNotification(6)
	var toast *comIface
	hr, _, _ = syscall.SyscallN(factory.vtbl[6], uintptr(unsafe.Pointer(factory)), uintptr(unsafe.Pointer(xmlDoc)), uintptr(unsafe.Pointer(&toast)))
	if hrFailed(hr) || toast == nil {
		return hrErr("CreateToastNotification", hr)
	}
	defer comRelease(toast)

	if tag != "" || group != "" {
		toast2, err := comQueryInterface(toast, &iidIToastNotification2)
		if err != nil {
			return err
		}
		defer comRelease(toast2)
		if tag != "" {
			tagH, err := newHString(p, tag)
			if err != nil {
				return err
			}
			defer deleteHString(p, tagH)
			// IToastNotification2: put_Tag(6)
			if hr, _, _ := syscall.SyscallN(toast2.vtbl[6], uintptr(unsafe.Pointer(toast2)), uintptr(tagH)); hrFailed(hr) {
				return hrErr("IToastNotification2.put_Tag", hr)
			}
		}
		if group != "" {
			groupH, err := newHString(p, group)
			if err != nil {
				return err
			}
			defer deleteHString(p, groupH)
			// IToastNotification2: put_Group(8)
			if hr, _, _ := syscall.SyscallN(toast2.vtbl[8], uintptr(unsafe.Pointer(toast2)), uintptr(groupH)); hrFailed(hr) {
				return hrErr("IToastNotification2.put_Group", hr)
			}
		}
	}

	// IToastNotifier: Show(6)
	if hr, _, _ := syscall.SyscallN(notifier.vtbl[6], uintptr(unsafe.Pointer(notifier)), uintptr(unsafe.Pointer(toast))); hrFailed(hr) {
		return hrErr("IToastNotifier.Show", hr)
	}
	return nil
}

func removeToast(p *winProcs, aumid, tag, group string) error {
	mgrClassH, err := newHString(p, rtClassToastNotificationManager)
	if err != nil {
		return err
	}
	defer deleteHString(p, mgrClassH)

	var statics2 *comIface
	hr, _, _ := syscall.SyscallN(
		p.roGetActivationFactory,
		uintptr(mgrClassH),
		uintptr(unsafe.Pointer(&iidIToastNotificationManagerStatic2)),
		uintptr(unsafe.Pointer(&statics2)),
	)
	if hrFailed(hr) || statics2 == nil {
		return hrErr("RoGetActivationFactory(ToastNotificationManager2)", hr)
	}
	defer comRelease(statics2)

	// IToastNotificationManagerStatics2: get_History(6)
	var history *comIface
	hr, _, _ = syscall.SyscallN(statics2.vtbl[6], uintptr(unsafe.Pointer(statics2)), uintptr(unsafe.Pointer(&history)))
	if hrFailed(hr) || history == nil {
		return hrErr("IToastNotificationManagerStatics2.get_History", hr)
	}
	defer comRelease(history)

	tagH, err := newHString(p, tag)
	if err != nil {
		return err
	}
	defer deleteHString(p, tagH)

	groupH, err := newHString(p, group)
	if err != nil {
		return err
	}
	defer deleteHString(p, groupH)

	aumidH, err := newHString(p, aumid)
	if err != nil {
		return err
	}
	defer deleteHString(p, aumidH)

	// IToastNotificationHistory: RemoveGroup(6), RemoveGroupWithId(7), RemoveGroupedTagWithId(8)
	if hr, _, _ := syscall.SyscallN(history.vtbl[8], uintptr(unsafe.Pointer(history)), uintptr(tagH), uintptr(groupH), uintptr(aumidH)); hrFailed(hr) {
		return hrErr("IToastNotificationHistory.RemoveGroupedTagWithId", hr)
	}
	return nil
}
