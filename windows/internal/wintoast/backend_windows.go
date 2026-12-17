//go:build windows

package wintoast

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

const (
	rtClassXmlDocument              = "Windows.Data.Xml.Dom.XmlDocument"
	rtClassToastNotification        = "Windows.UI.Notifications.ToastNotification"
	rtClassToastNotificationManager = "Windows.UI.Notifications.ToastNotificationManager"
)

const closeTimeout = 2 * time.Second

var errCloseTimeout = errors.New("wintoast: close timed out")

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
	done  func(error)
}

type winBackend struct {
	cmdCh  chan workerCmd
	exited chan struct{}
}

// NewNativeBackend 返回 Windows 原生 WinRT/COM Toast 后端。
func NewNativeBackend() Backend {
	return &winBackend{cmdCh: make(chan workerCmd, 16), exited: make(chan struct{})}
}

func (b *winBackend) Init(id Identity, onRawActivate func(appID, invokedArgs string)) error {
	initDone := make(chan error, 1)
	go b.runWorker(id, onRawActivate, initDone)
	return <-initDone
}

func (b *winBackend) Show(tag, group, xml string, done func(error)) {
	b.send(workerCmd{kind: cmdShow, tag: tag, group: group, xml: xml, done: done})
}

func (b *winBackend) Remove(tag, group string, done func(error)) {
	b.send(workerCmd{kind: cmdRemove, tag: tag, group: group, done: done})
}

// Close 等排在前面的命令做完、COM 类厂反注册后返回；COM 调用卡住时等满 closeTimeout 就放弃：
// 它在退出流程里跑在主线程上，一直等会留下没有窗口却占着单实例锁的进程，类厂由系统随进程回收。
func (b *winBackend) Close() error {
	timeout := time.After(closeTimeout)
	select {
	case b.cmdCh <- workerCmd{kind: cmdClose}:
	case <-timeout:
		return errCloseTimeout
	}
	select {
	case <-b.exited:
		return nil
	case <-timeout:
		return errCloseTimeout
	}
}

// send 只排队：COM 调用卡住时队列会满，这时直接报错，不让界面主线程等。
func (b *winBackend) send(cmd workerCmd) {
	select {
	case b.cmdCh <- cmd:
	default:
		cmd.done(errors.New("wintoast: command queue full"))
	}
}

func (b *winBackend) runWorker(id Identity, onRawActivate func(appID, invokedArgs string), initDone chan<- error) {
	defer close(b.exited)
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

	if exePath, exeErr := os.Executable(); exeErr == nil && exePath != "" {
		// 快捷方式/注册表写入失败时仍尝试继续（例如开始菜单目录受限但 AppUserModelId 已可用）；若下方 WinRT 失败则会整体降级。
		_ = ensureRegistration(p, id, exePath)
	}

	targetID := registerTarget(onRawActivate)
	cf := newComObject(&cfVtbl, targetID)
	// 这次调用里 COM 会回调 cf 的方法，回调期间协程栈可能搬走：传给它的两个地址要在堆上、钉住。
	reg := &struct {
		clsid  GUID
		cookie uint32
	}{clsid: id.CLSIDBytes}
	var pin runtime.Pinner
	pin.Pin(reg)
	hr, _, _ = syscall.SyscallN(
		p.coRegisterClassObject,
		uintptr(unsafe.Pointer(&reg.clsid)),
		uintptr(unsafe.Pointer(cf)),
		clsctxLocalServer,
		regclsMultipleUse,
		uintptr(unsafe.Pointer(&reg.cookie)),
	)
	pin.Unpin()
	if hrFailed(hr) {
		unregisterTarget(targetID)
		releaseComObject(cf)
		initDone <- hrErr("CoRegisterClassObject", hr)
		return
	}

	cleanupCOM := func() {
		_, _, _ = syscall.SyscallN(p.coRevokeClassObject, uintptr(reg.cookie))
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
			cmd.done(showToast(p, notifier, cmd.tag, cmd.group, cmd.xml))
		case cmdRemove:
			cmd.done(removeToast(p, id.AUMID, cmd.tag, cmd.group))
		case cmdClose:
			return
		}
	}
}

func roGetActivationFactory(p *winProcs, className, label string, iid *GUID) (*comIface, error) {
	classH, err := newHString(p, className)
	if err != nil {
		return nil, err
	}
	defer deleteHString(p, classH)

	var out *comIface
	hr, _, _ := syscall.SyscallN(
		p.roGetActivationFactory,
		uintptr(classH),
		uintptr(unsafe.Pointer(iid)),
		uintptr(unsafe.Pointer(&out)),
	)
	runtime.KeepAlive(iid)
	if hrFailed(hr) || out == nil {
		return nil, hrErr("RoGetActivationFactory("+label+")", hr)
	}
	return out, nil
}

func createToastNotifier(p *winProcs, aumid string) (*comIface, error) {
	statics, err := roGetActivationFactory(p, rtClassToastNotificationManager, "ToastNotificationManager", &iidIToastNotificationManagerStatics)
	if err != nil {
		return nil, err
	}
	defer comRelease(statics)

	aumidH, err := newHString(p, aumid)
	if err != nil {
		return nil, err
	}
	defer deleteHString(p, aumidH)

	// IToastNotificationManagerStatics: CreateToastNotifier(6), CreateToastNotifierWithId(7)
	var notifier *comIface
	hr, _, _ := syscall.SyscallN(statics.vtbl[7], uintptr(unsafe.Pointer(statics)), uintptr(aumidH), uintptr(unsafe.Pointer(&notifier)))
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

	factory, err := roGetActivationFactory(p, rtClassToastNotification, "ToastNotification", &iidIToastNotificationFactory)
	if err != nil {
		return err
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
	statics2, err := roGetActivationFactory(p, rtClassToastNotificationManager, "ToastNotificationManager2", &iidIToastNotificationManagerStatic2)
	if err != nil {
		return err
	}
	defer comRelease(statics2)

	// IToastNotificationManagerStatics2: get_History(6)
	var history *comIface
	hr, _, _ := syscall.SyscallN(statics2.vtbl[6], uintptr(unsafe.Pointer(statics2)), uintptr(unsafe.Pointer(&history)))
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
