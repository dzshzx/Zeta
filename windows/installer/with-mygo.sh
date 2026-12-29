#!/bin/bash
# 在当前版本的临时副本里打上 Windows 原生后端补丁。打包和 Windows 原生测试共用：
# 1. internal/windows/app.go：createEnvironmentWith 为默认 WebView2 环境加了一次引用，Exiting 时提前释放，防止进程卸载 DLL 阶段输入法访问失效句柄。
# 2. internal/windows/dmanip.go：directmanipulation.dll 后台线程会与 UI 主线程并发调用 dmHandler 的 COM 接口（QueryInterface / AddRef / Release），
#    为 dmHandlers 与引用计数加互斥锁和判空保护，并将非 UI 线程回调投递回主线程执行，防止引用计数竞态归零后触发空指针崩溃。
set -euo pipefail

module=github.com/egoist/mygo
version=$(go list -m -f '{{if not .Replace}}{{.Version}}{{end}}' "$module")
if [[ -z $version ]]; then
  exec "$@"
fi
if [[ $version != v1.0.0-beta.18 ]]; then
  echo "with-mygo.sh: mygo 版本已变为 $version（当前补丁仅核对过 v1.0.0-beta.18），请检查新版本 internal/windows/app.go 的 Exiting() 与 internal/windows/dmanip.go 的 dmHandlers 并发保护是否已合入，再更新补丁" >&2
  exit 1
fi

go mod download "$module"
src=$(go list -m -f '{{.Dir}}' "$module")
root=$(dirname "$(go env GOMOD)")
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
cp -R --no-preserve=mode "$src" "$work/mygo"
patch --silent --fuzz=0 -d "$work/mygo" -p1 <<'PATCH'
--- a/internal/windows/app.go
+++ b/internal/windows/app.go
@@ -454,6 +454,8 @@
 	b.postMu.Lock()
 	b.appHwnd = 0
 	b.postMu.Unlock()
+	release(b.env)
+	b.env = 0
 }
 
 // ownClass reports whether hwnd is of one of the window classes that
--- a/internal/windows/dmanip.go
+++ b/internal/windows/dmanip.go
@@ -40,6 +40,7 @@
 	// whose callbacks are made once.
 	dmVtbl            [6]uintptr
 	dmInteractionVtbl [4]uintptr
+	dmMu              sync.Mutex
 	dmHandlers        = map[uintptr]*dmHandler{}
 	// dmZoomToRect calls IDirectManipulationViewport::ZoomToRect, which
 	// takes floats.
@@ -218,66 +219,112 @@
 	pending atomic.Bool
 }
 
-func initDM() {
-	handler := func(this uintptr) *dmHandler { return dmHandlers[this] }
-	// The interaction interface is the handler's second word.
-	second := func(this uintptr) uintptr { return this - unsafe.Sizeof(uintptr(0)) }
-	query := func(h *dmHandler, riid, out uintptr) uintptr {
-		switch *(*GUID)(native(riid)) {
-		case iidIUnknown, iidDirectManipulationViewportHandler:
-			*(*uintptr)(native(out)) = uintptr(unsafe.Pointer(h))
-		case iidDirectManipulationInteractionEvent:
-			*(*uintptr)(native(out)) = uintptr(unsafe.Pointer(&h.interaction))
-		default:
-			*(*uintptr)(native(out)) = 0
-			return eNoInterface
-		}
-		h.refs++
+func dmViewportOf(this uintptr) *dmViewport {
+	dmMu.Lock()
+	defer dmMu.Unlock()
+	if h := dmHandlers[this]; h != nil {
+		return h.d
+	}
+	return nil
+}
+
+func dmDispatch(this uintptr, fn func(*dmViewport)) uintptr {
+	d := dmViewportOf(this)
+	if d == nil {
 		return sOK
 	}
-	addRef := func(h *dmHandler) uintptr {
-		h.refs++
-		return uintptr(h.refs)
+	if !onUIThread() {
+		d.s.w.b.post(func() {
+			if d := dmViewportOf(this); d != nil {
+				fn(d)
+			}
+		})
+		return sOK
+	}
+	fn(d)
+	return sOK
+}
+
+func dmQuery(this, riid, out uintptr) uintptr {
+	if out == 0 {
+		return ePointer
+	}
+	if riid == 0 {
+		*(*uintptr)(native(out)) = 0
+		return ePointer
+	}
+	iid := *(*GUID)(native(riid))
+	dmMu.Lock()
+	defer dmMu.Unlock()
+	h := dmHandlers[this]
+	if h == nil {
+		*(*uintptr)(native(out)) = 0
+		return eNoInterface
+	}
+	switch iid {
+	case iidIUnknown, iidDirectManipulationViewportHandler:
+		*(*uintptr)(native(out)) = uintptr(unsafe.Pointer(h))
+	case iidDirectManipulationInteractionEvent:
+		*(*uintptr)(native(out)) = uintptr(unsafe.Pointer(&h.interaction))
+	default:
+		*(*uintptr)(native(out)) = 0
+		return eNoInterface
+	}
+	h.refs++
+	return sOK
+}
+
+func dmRef(this uintptr, delta int32) uintptr {
+	dmMu.Lock()
+	defer dmMu.Unlock()
+	h := dmHandlers[this]
+	if h == nil {
+		return 0
+	}
+	h.refs += delta
+	if h.refs <= 0 {
+		delete(dmHandlers, this)
+		return 0
 	}
+	return uintptr(h.refs)
+}
+
+func initDM() {
+	// The interaction interface is the handler's second word.
+	second := func(this uintptr) uintptr { return this - unsafe.Sizeof(uintptr(0)) }
 	dmVtbl = [6]uintptr{
-		syscall.NewCallback(func(this, riid, out uintptr) uintptr { return query(handler(this), riid, out) }),
-		syscall.NewCallback(func(this uintptr) uintptr { return addRef(handler(this)) }),
-		syscall.NewCallback(func(this uintptr) uintptr { return handler(this).release() }),
+		syscall.NewCallback(dmQuery),
+		syscall.NewCallback(func(this uintptr) uintptr { return dmRef(this, 1) }),
+		syscall.NewCallback(func(this uintptr) uintptr { return dmRef(this, -1) }),
 		// OnViewportStatusChanged(viewport, current, previous)
 		syscall.NewCallback(func(this, viewport, current, previous uintptr) uintptr {
-			if h := handler(this); h != nil && h.d != nil {
-				h.d.statusChanged(int32(uint32(current)), int32(uint32(previous)))
-			}
-			return sOK
+			cur, prev := int32(uint32(current)), int32(uint32(previous))
+			return dmDispatch(this, func(d *dmViewport) { d.statusChanged(cur, prev) })
 		}),
 		// OnViewportUpdated(viewport)
 		syscall.NewCallback(func(this, viewport uintptr) uintptr { return sOK }),
 		// OnContentUpdated(viewport, content)
 		syscall.NewCallback(func(this, viewport, content uintptr) uintptr {
-			if h := handler(this); h != nil && h.d != nil && content != 0 {
-				h.d.contentUpdated(content)
+			if content == 0 || dmViewportOf(this) == nil {
+				return sOK
 			}
-			return sOK
+			var m [6]float32
+			if failed(comCall(content, dmContentGetContentTransform, uintptr(unsafe.Pointer(&m[0])), 6)) {
+				return sOK
+			}
+			return dmDispatch(this, func(d *dmViewport) { d.contentTransform(m) })
 		}),
 	}
 	dmInteractionVtbl = [4]uintptr{
 		syscall.NewCallback(func(this, riid, out uintptr) uintptr {
-			return query(handler(second(this)), riid, out)
+			return dmQuery(second(this), riid, out)
 		}),
-		syscall.NewCallback(func(this uintptr) uintptr { return addRef(handler(second(this))) }),
-		syscall.NewCallback(func(this uintptr) uintptr { return handler(second(this)).release() }),
+		syscall.NewCallback(func(this uintptr) uintptr { return dmRef(second(this), 1) }),
+		syscall.NewCallback(func(this uintptr) uintptr { return dmRef(second(this), -1) }),
 		// OnInteraction(viewport, interaction)
 		syscall.NewCallback(func(this, viewport, interaction uintptr) uintptr {
-			if h := handler(second(this)); h != nil && h.d != nil {
-				switch int32(uint32(interaction)) {
-				case dmInteractionBegin:
-					h.d.interacting = true
-				case dmInteractionEnd:
-					h.d.interacting = false
-				}
-				h.d.tick()
-			}
-			return sOK
+			kind := int32(uint32(interaction))
+			return dmDispatch(second(this), func(d *dmViewport) { d.interactionChanged(kind) })
 		}),
 	}
 }
@@ -315,9 +362,12 @@
 		return nil
 	}
 	h := &dmHandler{vtbl: &dmVtbl, interaction: &dmInteractionVtbl, refs: 1, d: d}
-	dmHandlers[uintptr(unsafe.Pointer(h))] = h
+	p := uintptr(unsafe.Pointer(h))
+	dmMu.Lock()
+	dmHandlers[p] = h
+	dmMu.Unlock()
 	d.handler = h
-	if failed(comCall(d.viewport, dmViewportAddEventHandler, s.hwnd, uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(&d.cookie)))) {
+	if failed(comCall(d.viewport, dmViewportAddEventHandler, s.hwnd, p, uintptr(unsafe.Pointer(&d.cookie)))) {
 		d.cookie = 0
 		return nil
 	}
@@ -351,8 +401,11 @@
 		}
 	}
 	if h := d.handler; h != nil {
+		p := uintptr(unsafe.Pointer(h))
+		dmMu.Lock()
 		h.d = nil
-		h.release() // newDMViewport's reference
+		dmMu.Unlock()
+		dmRef(p, -1) // newDMViewport's reference
 		d.handler = nil
 	}
 	release(d.viewport)
@@ -361,14 +414,6 @@
 	d.viewport, d.update, d.manager = 0, 0, 0
 }
 
-// release lets go of a reference to h: once none is left, of h.
-func (h *dmHandler) release() uintptr {
-	if h.refs--; h.refs == 0 {
-		delete(dmHandlers, uintptr(unsafe.Pointer(h)))
-	}
-	return uintptr(h.refs)
-}
-
 // resize gives the viewport the surface's size, in pixels.
 func (d *dmViewport) resize(width, height int32) {
 	if d == nil || d.viewport == 0 || width <= 0 || height <= 0 || width == d.width && height == d.height {
@@ -440,11 +485,17 @@
 	dmZoomToRect(d.viewport, x, y, x+float32(d.width), y+float32(d.height), a)
 }
 
-func (d *dmViewport) contentUpdated(content uintptr) {
-	var m [6]float32
-	if failed(comCall(content, dmContentGetContentTransform, uintptr(unsafe.Pointer(&m[0])), 6)) {
-		return
+func (d *dmViewport) interactionChanged(interaction int32) {
+	switch interaction {
+	case dmInteractionBegin:
+		d.interacting = true
+	case dmInteractionEnd:
+		d.interacting = false
 	}
+	d.tick()
+}
+
+func (d *dmViewport) contentTransform(m [6]float32) {
 	g, phase, dx, dy, ratio := d.tracker.content(m[0], m[4], m[5])
 	if g == dmIdle {
 		return
@@ -503,7 +554,7 @@
 }
 
 // updateNow moves the viewport's content to where the fingers and its
-// inertia have it now, which calls back contentUpdated.
+// inertia have it now, which calls back OnContentUpdated.
 func (d *dmViewport) updateNow() {
 	d.pending.Store(false)
 	if d.stop != nil && d.update != 0 {
--- a/internal/windows/dmanip_test.go
+++ b/internal/windows/dmanip_test.go
@@ -3,7 +3,10 @@
 package windows
 
 import (
+	"runtime"
+	"sync"
 	"testing"
+	"unsafe"
 
 	"github.com/egoist/mygo/internal/platform"
 )
@@ -79,3 +82,81 @@
 	status(dmReady, dmInertia, true, false)
 	content(1, 0, 1, want{dmScroll, began, 0, 1, 1})
 }
+
+func TestDMHandlerConcurrent(t *testing.T) {
+	dmOnce.Do(initDM)
+	stubPostAppMessage(t, func(uintptr, uint32, uintptr, uintptr) {})
+
+	b := New()
+	b.appHwnd = 1
+	w := &window{b: b}
+	s := &surface{w: w}
+	d := &dmViewport{s: s, tracker: newDMTracker()}
+	h := &dmHandler{vtbl: &dmVtbl, interaction: &dmInteractionVtbl, refs: 1, d: d}
+	p := uintptr(unsafe.Pointer(h))
+	dmMu.Lock()
+	dmHandlers[p] = h
+	dmMu.Unlock()
+
+	const workers = 8
+	const iters = 2000
+	var wg sync.WaitGroup
+	wg.Add(workers)
+	for range workers {
+		go func() {
+			defer wg.Done()
+			runtime.LockOSThread()
+			defer runtime.UnlockOSThread()
+			for range iters {
+				var inter uintptr
+				if hr := comCall(p, 0, uintptr(unsafe.Pointer(&iidDirectManipulationInteractionEvent)), uintptr(unsafe.Pointer(&inter))); failed(hr) || inter == 0 {
+					t.Errorf("QueryInterface interaction failed: %#x", hr)
+					return
+				}
+				var unk uintptr
+				if hr := comCall(inter, 0, uintptr(unsafe.Pointer(&iidIUnknown)), uintptr(unsafe.Pointer(&unk))); failed(hr) || unk != p {
+					t.Errorf("QueryInterface IUnknown = %#x (hr=%#x), want %#x", unk, hr, p)
+					return
+				}
+				comCall(unk, 1)
+				comCall(unk, 2)
+				comCall(inter, 3, 0, dmInteractionBegin)
+				comCall(inter, 3, 0, dmInteractionEnd)
+				comCall(unk, 2)
+				comCall(inter, 2)
+			}
+		}()
+	}
+	wg.Wait()
+
+	// Off-UI-thread OnInteraction posts must have been queued onto b.posted instead of mutating d off-thread.
+	b.postedMu.Lock()
+	queued := len(b.posted)
+	b.posted = nil
+	b.postedMu.Unlock()
+	if queued == 0 || d.interacting || d.stop != nil {
+		t.Fatalf("off-UI-thread OnInteraction: queued=%d interacting=%v stop=%v", queued, d.interacting, d.stop)
+	}
+
+	// Final owner release removes h from dmHandlers; subsequent stray COM calls must fail closed without panicking.
+	if r := comCall(p, 2); r != 0 {
+		t.Fatalf("final Release = %d, want 0", r)
+	}
+	var stray uintptr = 123
+	if hr := comCall(p, 0, uintptr(unsafe.Pointer(&iidIUnknown)), uintptr(unsafe.Pointer(&stray))); hr != eNoInterface || stray != 0 {
+		t.Fatalf("stray QueryInterface = (%#x, %#x), want (%#x, 0)", hr, stray, uintptr(eNoInterface))
+	}
+	if hr := comCall(p, 0, uintptr(unsafe.Pointer(&iidIUnknown)), 0); hr != ePointer {
+		t.Fatalf("null out QueryInterface = %#x, want %#x", hr, uintptr(ePointer))
+	}
+	var stray2 uintptr = 456
+	if hr := comCall(p, 0, 0, uintptr(unsafe.Pointer(&stray2))); hr != ePointer || stray2 != 0 {
+		t.Fatalf("null riid QueryInterface = (%#x, %#x), want (%#x, 0)", hr, stray2, uintptr(ePointer))
+	}
+	if r := comCall(p, 1); r != 0 {
+		t.Fatalf("stray AddRef = %d, want 0", r)
+	}
+	if r := comCall(p, 2); r != 0 {
+		t.Fatalf("stray Release = %d, want 0", r)
+	}
+}
PATCH

cp "$root/go.mod" "$work/build.mod"
cp "$root/go.sum" "$work/build.sum"
go mod edit -modfile="$work/build.mod" -replace="$module=$work/mygo"
GOFLAGS="$(go env GOFLAGS) '-modfile=$work/build.mod'" "$@"
