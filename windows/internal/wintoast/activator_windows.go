//go:build windows

package wintoast

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// comVtbl 是暴露给 Windows COM 运行时的虚函数表（IClassFactory 5 项，INotificationActivationCallback 4 项）。
type comVtbl struct {
	queryInterface uintptr
	addRef         uintptr
	release        uintptr
	method3        uintptr
	method4        uintptr
}

// comObject 不含任何 Go 指针，并通过 runtime.Pinner 固定地址，直到 COM 引用计数归零时解除固定。
type comObject struct {
	vtbl     uintptr
	refCount atomic.Int32
	id       uint64
}

var (
	vtblOnce   sync.Once
	vtblPinner runtime.Pinner
	cfVtbl     comVtbl
	actVtbl    comVtbl

	pinnedMu      sync.Mutex
	pinnedObjects = map[*comObject]*runtime.Pinner{}

	targetsMu  sync.RWMutex
	nextTarget atomic.Uint64
	targetsMap = map[uint64]func(appID, invokedArgs string){}
)

func initVtables() {
	vtblOnce.Do(func() {
		cfVtbl = comVtbl{
			queryInterface: syscall.NewCallback(cfQueryInterface),
			addRef:         syscall.NewCallback(comObjAddRef),
			release:        syscall.NewCallback(comObjRelease),
			method3:        syscall.NewCallback(cfCreateInstance),
			method4:        syscall.NewCallback(cfLockServer),
		}
		actVtbl = comVtbl{
			queryInterface: syscall.NewCallback(actQueryInterface),
			addRef:         syscall.NewCallback(comObjAddRef),
			release:        syscall.NewCallback(comObjRelease),
			method3:        syscall.NewCallback(actActivate),
		}
		vtblPinner.Pin(&cfVtbl)
		vtblPinner.Pin(&actVtbl)
	})
}

func newComObject(vtbl *comVtbl, targetID uint64) *comObject {
	initVtables()
	obj := &comObject{
		vtbl: uintptr(unsafe.Pointer(vtbl)),
		id:   targetID,
	}
	obj.refCount.Store(1)

	var p runtime.Pinner
	p.Pin(obj)
	pinnedMu.Lock()
	pinnedObjects[obj] = &p
	pinnedMu.Unlock()
	return obj
}

func releaseComObject(obj *comObject) {
	if obj != nil {
		comObjRelease(obj)
	}
}

func registerTarget(fn func(appID, invokedArgs string)) uint64 {
	id := nextTarget.Add(1)
	targetsMu.Lock()
	targetsMap[id] = fn
	targetsMu.Unlock()
	return id
}

func unregisterTarget(id uint64) {
	targetsMu.Lock()
	delete(targetsMap, id)
	targetsMu.Unlock()
}

func lookupTarget(id uint64) func(appID, invokedArgs string) {
	targetsMu.RLock()
	fn := targetsMap[id]
	targetsMu.RUnlock()
	return fn
}

func comObjAddRef(this *comObject) uintptr {
	defer func() { _ = recover() }()
	if this == nil {
		return 0
	}
	return uintptr(this.refCount.Add(1))
}

func comObjRelease(this *comObject) uintptr {
	defer func() { _ = recover() }()
	if this == nil {
		return 0
	}
	n := this.refCount.Add(-1)
	if n <= 0 {
		pinnedMu.Lock()
		p := pinnedObjects[this]
		delete(pinnedObjects, this)
		pinnedMu.Unlock()
		if p != nil {
			p.Unpin()
		}
		return 0
	}
	return uintptr(n)
}

func cfQueryInterface(this *comObject, riid *GUID, ppv *uintptr) uintptr {
	defer func() { _ = recover() }()
	if ppv == nil {
		return ePointer
	}
	*ppv = 0
	if this == nil || riid == nil {
		return ePointer
	}
	if riid.Equal(iidIUnknown) || riid.Equal(iidIClassFactory) {
		this.refCount.Add(1)
		*ppv = uintptr(unsafe.Pointer(this))
		return sOK
	}
	return eNoInterface
}

func cfCreateInstance(this *comObject, pUnkOuter uintptr, riid *GUID, ppv *uintptr) uintptr {
	defer func() { _ = recover() }()
	if ppv == nil {
		return ePointer
	}
	*ppv = 0
	if pUnkOuter != 0 {
		return classENoAggregation
	}
	if this == nil || riid == nil {
		return ePointer
	}
	if !riid.Equal(iidIUnknown) && !riid.Equal(iidINotificationActivationCallback) {
		return eNoInterface
	}
	act := newComObject(&actVtbl, this.id)
	*ppv = uintptr(unsafe.Pointer(act))
	return sOK
}

func cfLockServer(_ *comObject, _ uintptr) uintptr {
	return sOK
}

func actQueryInterface(this *comObject, riid *GUID, ppv *uintptr) uintptr {
	defer func() { _ = recover() }()
	if ppv == nil {
		return ePointer
	}
	*ppv = 0
	if this == nil || riid == nil {
		return ePointer
	}
	if riid.Equal(iidIUnknown) || riid.Equal(iidINotificationActivationCallback) {
		this.refCount.Add(1)
		*ppv = uintptr(unsafe.Pointer(this))
		return sOK
	}
	return eNoInterface
}

func actActivate(this *comObject, appUserModelId, invokedArgs *uint16, _, _ uintptr) uintptr {
	defer func() { _ = recover() }()
	if this == nil {
		return sOK
	}
	// 在返回给 Windows Shell 前立即将 UTF-16 指针拷贝为 Go 字符串，避免悬空指针。
	appID := utf16PtrToString(appUserModelId)
	args := utf16PtrToString(invokedArgs)
	if fn := lookupTarget(this.id); fn != nil {
		// 异步派发，不阻塞 Windows COM RPC 线程。
		go fn(appID, args)
	}
	return sOK
}
