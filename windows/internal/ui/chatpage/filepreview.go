package chatpage

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dzshzx/Zeta/client/hostlink"
	"github.com/dzshzx/Zeta/helper/coreapi"
	"github.com/dzshzx/Zeta/hub"
	"github.com/dzshzx/Zeta/hub/attach"
	"github.com/dzshzx/Zeta/hub/chat/items"
	clientlocales "github.com/dzshzx/Zeta/hub/locales"
	"github.com/dzshzx/Zeta/windows/internal/locales"
	"github.com/dzshzx/Zeta/windows/internal/ui/chatview"
	"github.com/dzshzx/Zeta/windows/internal/ui/viewstate"
	"github.com/dzshzx/Zeta/windows/internal/ui/widget"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const filePreviewReadTimeout = 30 * time.Second
const fileDownloadTimeout = 30 * time.Minute

// previewWebView 抽象沙盒 WebView，使生产端 *mygo.WebView 与无头测试替身共用导航拦截与销毁逻辑。
type previewWebView interface {
	Native() ui.NativeWebView
	ReloadIgnoringCache()
	OnWillNavigate(fn func(e *mygo.NavigateEvent)) (off func())
	SetWindowOpenHandler(fn func(req mygo.WindowOpenRequest) *mygo.WindowOptions)
	OnDidFailLoad(fn func(err *mygo.LoadError)) (off func())
	Destroy()
}

type realPreviewWebView struct {
	wv *mygo.WebView
}

func (r *realPreviewWebView) Native() ui.NativeWebView {
	if r == nil || r.wv == nil {
		return nil
	}
	return r.wv
}

func (r *realPreviewWebView) ReloadIgnoringCache() {
	r.wv.Page().ReloadIgnoringCache()
}

func (r *realPreviewWebView) OnWillNavigate(fn func(e *mygo.NavigateEvent)) func() {
	return r.wv.Page().OnWillNavigate(fn)
}

func (r *realPreviewWebView) SetWindowOpenHandler(fn func(req mygo.WindowOpenRequest) *mygo.WindowOptions) {
	r.wv.Page().SetWindowOpenHandler(fn)
}

func (r *realPreviewWebView) OnDidFailLoad(fn func(err *mygo.LoadError)) func() {
	return r.wv.Page().OnDidFailLoad(fn)
}

func (r *realPreviewWebView) Destroy() {
	if r != nil && r.wv != nil {
		r.wv.Destroy()
		r.wv = nil
	}
}

// webPreview 是 HTML / PDF 沙盒预览子页的状态。
type webPreview struct {
	kind    previewKind
	name    string
	path    string
	size    int64
	backend string

	loading bool
	failed  error

	raw      []byte
	source   string
	chunks   []string
	mode     int  // 0: 渲染预览，1: 源码（仅 HTML）
	allowExt bool // 允许加载外部资源（仅 HTML 预览模式）
	copiedAt time.Time

	sess    *previewSession
	web     previewWebView
	webErr  error
	unavail bool

	round uint64
	busy  bool
}

type downloadConfirm struct {
	name     string
	path     string
	size     int64
	tooLarge bool
}

type svgWebViewAdapter struct {
	wv   previewWebView
	sess *previewSession
}

func (s *svgWebViewAdapter) Native() ui.NativeWebView {
	if s == nil || s.wv == nil {
		return nil
	}
	return s.wv.Native()
}

func (s *svgWebViewAdapter) Destroy() {
	if s == nil {
		return
	}
	if s.wv != nil {
		s.wv.Destroy()
		s.wv = nil
	}
	if s.sess != nil {
		s.sess.Close()
		s.sess = nil
	}
}

func (a *Page) ensurePreviewServer() *previewServer {
	if a.previewSrv == nil {
		a.previewSrv = newPreviewServer()
	}
	return a.previewSrv
}

func (a *Page) createWebView(opts mygo.WebViewOptions) (previewWebView, error) {
	if a.newWebView != nil {
		return a.newWebView(opts)
	}
	if a.shell == nil || a.shell.Window() == nil {
		return nil, errors.ErrUnsupported
	}
	wv, err := a.shell.Window().NewWebView(opts)
	if err != nil {
		return nil, err
	}
	if wv == nil {
		return nil, errors.ErrUnsupported
	}
	return &realPreviewWebView{wv: wv}, nil
}

func (a *Page) enqueueOpenURL(raw string) {
	if !ui.SafeToOpen(raw) {
		return
	}
	a.post(func() {
		a.pendingOpenURLs = append(a.pendingOpenURLs, raw)
	})
}

func (a *Page) enqueueToast(t ui.Toast) {
	a.post(func() {
		a.toasts = append(a.toasts, t)
	})
}

func wirePreviewWebViewEvents(wv previewWebView, sess *previewSession, onOpenExternal func(string), onFail func(error)) {
	if wv == nil || sess == nil {
		return
	}
	wv.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if e == nil || sess.SameSessionURL(e.URL) {
			return
		}
		e.PreventDefault()
		if e.UserInitiated && ui.SafeToOpen(e.URL) && onOpenExternal != nil {
			onOpenExternal(e.URL)
		}
	})
	wv.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		if !sess.SameSessionURL(req.URL) && req.UserInitiated && ui.SafeToOpen(req.URL) && onOpenExternal != nil {
			onOpenExternal(req.URL)
		}
		return nil
	})
	if onFail != nil {
		wv.OnDidFailLoad(func(err *mygo.LoadError) {
			if err == nil {
				return
			}
			// 外部跳转被 OnWillNavigate.PreventDefault 拦截时会中止目标请求，不能因此判定整个预览加载失败。
			if err.URL == "" || err.URL == sess.url || sess.SameSessionURL(err.URL) {
				onFail(err)
			}
		})
	}
}

func (a *Page) newSVGWebView(data []byte) (chatview.ViewerWebView, error) {
	if len(data) == 0 {
		return nil, errors.New("empty svg")
	}
	sess, err := a.ensurePreviewServer().register(previewKindSVG, "", "preview.svg", data, nil)
	if err != nil {
		return nil, err
	}
	wv, err := a.createWebView(mygo.WebViewOptions{
		URL: sess.url,
		Page: mygo.PageOptions{
			Untrusted:   true,
			ZoomControl: true,
			PinchZoom:   true,
		},
	})
	if err != nil {
		sess.Close()
		return nil, err
	}
	wirePreviewWebViewEvents(wv, sess, a.enqueueOpenURL, nil)
	return &svgWebViewAdapter{wv: wv, sess: sess}, nil
}

// openFileLink 响应聊天正文、文档页与计划弹窗里的 file:// 链接点击。
func (a *Page) openFileLink(p *chatPane, filePath string) {
	if p == nil || p.src == nil || a.hub == nil {
		return
	}
	if strings.TrimSpace(filePath) == "" {
		return
	}
	backend := p.src.Backend
	if backend == "" {
		return
	}
	if a.hub.Off(backend) {
		a.toast = clientlocales.HubOffline(a.hub.Name(backend))
		return
	}
	files := a.hub.FileClient(backend)
	a.async(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), filePreviewReadTimeout)
		st, err := files.Stat(ctx, filePath)
		cancel()
		if err != nil {
			msg := formatFileOpenError(filePath, err)
			return func() {
				if p != a.pane {
					return
				}
				a.toast = msg
			}
		}
		targetPath := st.Path
		if targetPath == "" {
			targetPath = filePath
		}
		targetName := st.Name
		if targetName == "" {
			targetName = remoteBaseName(targetPath)
		}
		if st.Dir {
			return func() {
				if p != a.pane {
					return
				}
				a.pendingCopy = targetPath
				a.toast = locales.PreviewDirectoryUnsupported()
			}
		}

		switch st.Kind {
		case coreapi.ArtifactImage, coreapi.ArtifactSVG:
			if st.Size > hub.MaxPreviewFileBytes {
				return func() {
					if p != a.pane {
						return
					}
					a.openDownloadConfirm(p, targetName, targetPath, st.Size, true)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), filePreviewReadTimeout)
			data, err := files.ReadBytes(ctx, targetPath, hub.MaxPreviewFileBytes)
			cancel()
			if err != nil {
				if errors.Is(err, hostlink.ErrTooLarge) {
					return func() {
						if p != a.pane {
							return
						}
						a.openDownloadConfirm(p, targetName, targetPath, st.Size, true)
					}
				}
				msg := formatFileOpenError(targetPath, err)
				return func() {
					if p != a.pane {
						return
					}
					a.toast = msg
				}
			}
			encoded := base64.StdEncoding.EncodeToString(data)
			key := previewContentKey(targetPath, data)
			return func() {
				if p != a.pane {
					return
				}
				a.openImages(p.list, []items.Image{{Kind: items.Inline, Key: key, Path: targetPath, Data: encoded}}, 0)
			}

		case coreapi.ArtifactMarkdown, coreapi.ArtifactText:
			kind := st.Kind
			return func() {
				if p != a.pane {
					return
				}
				a.openTextFile(p, targetName, targetPath, kind)
			}

		case coreapi.ArtifactHTML, coreapi.ArtifactPDF:
			return func() {
				if p == a.pane {
					a.openWebPreview(p, st.Kind, targetName, targetPath, st.Size)
				}
			}

		default:
			return func() {
				if p != a.pane {
					return
				}
				a.openDownloadConfirm(p, targetName, targetPath, st.Size, false)
			}
		}
	})
}

func (a *Page) openTextFile(p *chatPane, name, remotePath, kind string) {
	if p == nil || p.src == nil {
		return
	}
	if name == "" {
		name = remoteBaseName(remotePath)
	}
	d := &artifactDoc{
		name:    name,
		path:    remotePath,
		kind:    kind,
		backend: p.src.Backend,
		byFile:  true,
		md:      a.newDocRenderer(p),
	}
	p.pages.stack = append(p.pages.stack, subpage{doc: d})
	a.loadArtifactDoc(p, d)
}

func (a *Page) newDocRenderer(p *chatPane) *chatview.Document {
	md := chatview.NewDocument()
	md.WrapLines = a.wrapLines
	md.SetWrapLines = a.setWrapLines
	md.OnOpenFile = func(path string) { a.openFileLink(p, path) }
	return md
}

func (a *Page) openWebPreview(p *chatPane, fileKind string, name, remotePath string, size int64) {
	if p == nil || p.src == nil {
		return
	}
	if name == "" {
		name = remoteBaseName(remotePath)
	}
	if size > hub.MaxPreviewFileBytes {
		a.openDownloadConfirm(p, name, remotePath, size, true)
		return
	}
	kind := previewKindHTML
	if fileKind == coreapi.ArtifactPDF {
		kind = previewKindPDF
	}
	wp := &webPreview{
		kind:    kind,
		name:    name,
		path:    remotePath,
		size:    size,
		backend: p.src.Backend,
		loading: true,
	}
	p.pages.stack = append(p.pages.stack, subpage{web: wp})
	a.loadWebPreview(p, wp)
}

func (a *Page) loadWebPreview(p *chatPane, wp *webPreview) {
	if p == nil || wp == nil || a.hub == nil {
		return
	}
	wp.close()
	wp.round++
	round := wp.round
	wp.loading = true
	wp.failed = nil
	wp.webErr = nil
	wp.unavail = false

	backend := wp.backend
	if backend == "" && p.src != nil {
		backend = p.src.Backend
		wp.backend = backend
	}
	files := a.hub.FileClient(backend)
	remotePath := wp.path
	kind := wp.kind
	name := wp.name

	a.async(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), filePreviewReadTimeout)
		data, err := files.ReadBytes(ctx, remotePath, hub.MaxPreviewFileBytes)
		cancel()
		var source string
		var chunks []string
		if err == nil && kind == previewKindHTML {
			source = string(data)
			chunks = textChunks(source)
		}
		return func() {
			if wp.round != round || !paneHasWebPreview(p, wp) {
				return
			}
			wp.loading = false
			if err != nil {
				wp.failed = err
				return
			}
			wp.raw = data
			if wp.size <= 0 {
				wp.size = int64(len(data))
			}
			wp.source, wp.chunks = source, chunks
			a.mountPreviewWebView(p, wp, kind, name, remotePath, data, files)
		}
	})
}

func (a *Page) mountPreviewWebView(p *chatPane, wp *webPreview, kind previewKind, name, remotePath string, data []byte, files hub.FileClient) {
	sess, err := a.ensurePreviewServer().register(kind, remotePath, name, data, files.HTMLAssets(remotePath).ReadBytes)
	if err != nil {
		wp.webErr = err
		return
	}
	sess.SetAllowExternal(wp.allowExt)
	wv, err := a.createWebView(mygo.WebViewOptions{
		URL: sess.url,
		Page: mygo.PageOptions{
			Untrusted:   true,
			ZoomControl: true,
			PinchZoom:   true,
		},
	})
	if err != nil {
		sess.Close()
		wp.webErr = err
		wp.unavail = true
		return
	}
	wp.sess = sess
	wp.web = wv
	wirePreviewWebViewEvents(wv, sess, a.enqueueOpenURL, func(loadErr error) {
		a.post(func() {
			if !paneHasWebPreview(p, wp) {
				return
			}
			wp.webErr = loadErr
		})
	})
}

func paneHasWebPreview(p *chatPane, wp *webPreview) bool {
	if p == nil || wp == nil {
		return false
	}
	return slices.ContainsFunc(p.pages.stack, func(s subpage) bool { return s.web == wp })
}

func (wp *webPreview) close() {
	if wp == nil {
		return
	}
	wp.round++
	if wp.web != nil {
		wp.web.Destroy()
		wp.web = nil
	}
	if wp.sess != nil {
		wp.sess.Close()
		wp.sess = nil
	}
	wp.raw = nil
	wp.source = ""
	wp.chunks = nil
}

func (a *Page) webPreviewPage(p *chatPane, wp *webPreview) {
	ui.Shortcut(0, ui.KeyEscape, viewstate.Action(func() { a.back(p) }))
	wrapped := a.wrapLines()

	subtitle := ""
	if wp.kind == previewKindPDF {
		sz := wp.size
		if sz <= 0 && len(wp.raw) > 0 {
			sz = int64(len(wp.raw))
		}
		if sz > 0 {
			subtitle = attach.FormatBytes(sz)
		}
	}

	var right func()
	if wp.path != "" || wp.raw != nil {
		right = func() {
			if wp.kind == previewKindHTML && wp.raw != nil {
				widget.Segmented("preview-mode", locales.PreviewModeLabel(), &wp.mode,
					locales.PreviewModeRender(), locales.PreviewModeSource()).OnChange(func() {
					if wp.mode == 0 && wp.sess != nil && wp.web != nil {
						wp.sess.SetAllowExternal(wp.allowExt)
					}
				})
				if wp.mode == 0 {
					ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
						ui.Text(locales.PreviewAllowExternal()).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(widget.Of().Secondary), style.SingleLine(true))
						widget.Switch(&wp.allowExt).Label(locales.PreviewAllowExternal()).OnChange(func() {
							if wp.sess != nil {
								wp.sess.SetAllowExternal(wp.allowExt)
							}
							if wp.web != nil {
								wp.webErr = nil
								wp.web.ReloadIgnoringCache()
							}
						})
					})
				} else {
					wrapLabel := locales.ChatWrapLines()
					if wrapped {
						wrapLabel = locales.ChatUnwrapLines()
					}
					widget.ToggleIconButton(widget.IconWrapText, wrapLabel, wrapped).OnClick(viewstate.Action(func() {
						wrapped = !wrapped
						a.setWrapLines(wrapped)
					}))
					widget.CopyIconButton(&wp.copiedAt, locales.ChatCopyAll(), func() string { return wp.source }, true)
				}
			}
			if wp.path != "" {
				widget.IconButton(widget.IconFile, locales.ChatCopyFilePath()).Tooltip(wp.path).
					OnClick(func() { chatview.CopyFilePath(wp.path) })
			}
			if wp.raw != nil {
				widget.IconButton(widget.IconDownload, locales.PreviewSaveToLocal()).Disabled(wp.busy).
					OnClick(viewstate.Action(func() { a.saveBytesToLocal(wp.name, wp.raw, &wp.busy) }))
				widget.IconButton(widget.IconExternal, locales.PreviewOpenDefault()).Disabled(wp.busy).
					OnClick(viewstate.Action(func() { a.openWebPreviewDefault(wp) }))
			}
		}
	}

	widget.HeaderSubtitle(wp.name, subtitle, func() { a.back(p) }, right)

	switch {
	case wp.failed != nil:
		ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			widget.PageMessage(locales.PreviewLoadFailed(formatErrText(wp.path, wp.failed)), "", locales.CommonRetry(), func() {
				a.loadWebPreview(p, wp)
			})
		})
	case wp.loading:
		ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			widget.LoadingCenter("")
		})
	case wp.kind == previewKindHTML && wp.mode == 1:
		renderMonospaceChunks("html-source", wp.chunks, wrapped, "")
	case wp.webErr != nil || wp.web == nil:
		a.webPreviewFallback(wp)
	default:
		ui.Box().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			ui.WebView(wp.web.Native()).Style(style.Width(style.Fill), style.Height(style.Fill))
		})
	}
}

func (a *Page) webPreviewFallback(wp *webPreview) {
	k := widget.Of()
	title := locales.PreviewWebViewUnavailableTitle()
	detail := locales.PreviewWebViewUnavailableSummary()
	if !wp.unavail && wp.webErr != nil {
		title = locales.PreviewWebViewLoadFailed(clientlocales.ErrorText(wp.webErr))
	}
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Padding(32), style.Gap(16)).Children(func() {
		ui.Column().Style(style.MaxWidth(460), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(title).Style(style.FontSize(widget.SizeHeadlineXS), style.FontWeight(style.Weight(widget.WeightSectionTitle)), style.TextColor(k.Text), style.TextAlign(style.Center))
			ui.Text(detail).Style(style.FontSize(widget.SizeBodyS), style.LineHeight(1.45), style.TextColor(k.Secondary), style.TextAlign(style.Center))
		})
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			widget.DialogButton(locales.PreviewSaveToLocal(), widget.Plain).Disabled(wp.busy).
				OnClick(viewstate.Action(func() { a.saveBytesToLocal(wp.name, wp.raw, &wp.busy) }))
			widget.PrimaryButton(locales.PreviewOpenDefault()).Disabled(wp.busy).
				OnClick(viewstate.Action(func() { a.openWebPreviewDefault(wp) }))
		})
	})
}

func renderMonospaceChunks(keyPrefix string, chunks []string, wrapLines bool, footer string) {
	k := widget.Of()
	renderBody := func() {
		for i, chunk := range chunks {
			el := ui.Text(chunk).Key(i).Style(style.Font(widget.Mono), style.FontSize(widget.SizeBodyS), style.LineHeight(1.5), style.TextColor(k.Text))
			if !wrapLines {
				el.Style(style.NoWrap(true))
			}
		}
		if footer != "" {
			ui.Text(footer).Style(style.FontSize(widget.SizeBodyXS), style.TextColor(k.Secondary), style.Padding(12, 0, 0, 0)).Unselectable()
		}
	}
	ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.MaxWidth(widget.PageWidth), style.AlignSelf(style.Center), style.Padding(8, 16, 16, 16)).Children(func() {
		var box ui.Element
		if wrapLines {
			box = ui.ScrollView().Key(keyPrefix).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Selectable()
		} else {
			box = ui.ScrollView().Style(style.Overflow(style.ScrollBoth), style.Grow(1), style.MinHeight(0), style.Width(style.Fill)).Key(keyPrefix + "-nowrap").Selectable()
		}
		widget.CardSurface(k).Paint(box)
		box.Children(func() {
			col := ui.Column().Style(style.Padding(16, 20))
			if wrapLines {
				col.Style(style.Width(style.Fill))
			}
			col.Children(renderBody)
		})
	})
}

func (a *Page) saveBytesToLocal(name string, data []byte, busy *bool) {
	if data == nil || (busy != nil && *busy) {
		return
	}
	if busy != nil {
		*busy = true
	}
	sys := a.sys
	safeName := safeSaveFileName(name)
	a.run(func() {
		savedPath, err := sys.SaveFile(locales.PreviewSaveDialogTitle(), safeName, fileFiltersForName(safeName), data)
		a.post(func() {
			if busy != nil {
				*busy = false
			}
			if err != nil {
				a.toast = locales.PreviewSaveFailed(clientlocales.ErrorText(err))
				return
			}
			if savedPath == "" {
				return
			}
			a.toasts = append(a.toasts, ui.Toast{
				Title:    locales.PreviewSaved(savedPath),
				Action:   locales.ChatShowInFolder(),
				OnAction: func() { sys.Reveal(savedPath) },
			})
		})
	})
}

func (a *Page) saveArtifactDocToLocal(p *chatPane, d *artifactDoc) {
	if d == nil || d.content == nil || d.saving {
		return
	}
	d.saving = true
	truncated := d.content.Truncated
	content := d.content.Content
	remotePath := d.path
	if remotePath == "" {
		remotePath = d.content.Path
	}
	name := safeSaveFileName(d.name)
	var files hub.FileClient
	hasFiles := false
	if a.hub != nil {
		backend := d.backend
		if backend == "" && p != nil && p.src != nil {
			backend = p.src.Backend
		}
		if backend != "" {
			files = a.hub.FileClient(backend)
			hasFiles = true
		}
	}
	sys := a.sys
	a.run(func() {
		var savedPath string
		var err error
		if hasFiles && remotePath != "" {
			savedPath, err = sys.SavePath(locales.PreviewSaveDialogTitle(), name, fileFiltersForName(name))
			if err == nil && savedPath != "" {
				ctx, cancel := context.WithTimeout(context.Background(), fileDownloadTimeout)
				_, err = files.DownloadTo(ctx, remotePath, savedPath, 0, nil)
				cancel()
			}
		} else if truncated {
			err = errors.New(locales.PreviewFileMissing(remotePath))
		} else {
			savedPath, err = sys.SaveFile(locales.PreviewSaveDialogTitle(), name, fileFiltersForName(name), []byte(content))
		}
		a.post(func() {
			d.saving = false
			if err != nil {
				a.toast = locales.PreviewSaveFailed(clientlocales.ErrorText(err))
				return
			}
			if savedPath == "" {
				return
			}
			a.toasts = append(a.toasts, ui.Toast{
				Title:    locales.PreviewSaved(savedPath),
				Action:   locales.ChatShowInFolder(),
				OnAction: func() { sys.Reveal(savedPath) },
			})
		})
	})
}

func previewContentKey(name string, data []byte) string {
	return fmt.Sprintf("preview:%x:%s", sha256.Sum256(data), name)
}

func previewOpenName(name string, kind previewKind) string {
	name = safeSaveFileName(name)
	ext := strings.ToLower(path.Ext(name))
	if kind == previewKindPDF {
		if ext != ".pdf" {
			return name + ".pdf"
		}
	} else if ext != ".html" && ext != ".htm" {
		return name + ".html"
	}
	return name
}

func (a *Page) openWebPreviewDefault(wp *webPreview) {
	if wp == nil || wp.raw == nil || wp.busy {
		return
	}
	wp.busy = true
	name := previewOpenName(wp.name, wp.kind)
	raw := wp.raw
	imgs := a.images
	sys := a.sys
	a.run(func() {
		var tempPath string
		var err error
		if imgs != nil {
			tempPath, err = imgs.Temp(previewContentKey(name, raw), name, func() ([]byte, error) { return raw, nil })
		} else {
			tempPath, err = writeAtomicTempFile(name, raw)
		}
		if err == nil {
			err = sys.OpenPath(tempPath)
		}
		a.post(func() {
			wp.busy = false
			if err != nil {
				a.toast = locales.PreviewOpenFailed(clientlocales.ErrorText(err))
			}
		})
	})
}

func writeAtomicTempFile(name string, data []byte) (string, error) {
	dir, err := os.MkdirTemp("", "zeta-preview-*")
	if err != nil {
		return "", err
	}
	dst := filepath.Join(dir, safeSaveFileName(name))
	tmp := dst + ".part"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return dst, nil
}

func (a *Page) openDownloadConfirm(p *chatPane, name, remotePath string, size int64, tooLarge bool) {
	if p == nil || remotePath == "" {
		return
	}
	if name == "" {
		name = remoteBaseName(remotePath)
	}
	p.prepareModal()
	p.dialog.openDownload(&downloadConfirm{
		name:     name,
		path:     remotePath,
		size:     size,
		tooLarge: tooLarge,
	})
}

func (a *Page) downloadDialog(p *chatPane) {
	dc := p.dialog.downloadState()
	if dc == nil {
		return
	}
	open := true
	title := locales.PreviewDownloadTitle()
	summary := ""
	if dc.tooLarge {
		title = locales.PreviewDownloadTooLargeTitle()
		summary = locales.PreviewDownloadTooLargeNote(attach.FormatBytes(hub.MaxPreviewFileBytes))
	}
	sizeText := locales.PreviewDownloadUnknownSize()
	if dc.size > 0 {
		sizeText = attach.FormatBytes(dc.size)
	}

	widget.Dialog(&open, func() {
		widget.DialogTitle(title, summary)
		widget.DialogList(func() {
			downloadMetaRow(locales.PreviewDownloadFileName(), dc.name, true)
			downloadMetaRow(locales.PreviewDownloadFilePath(), dc.path, true)
			downloadMetaRow(locales.PreviewDownloadFileSize(), sizeText, false)
		})
		widget.ButtonBarWith(func() {
			widget.DialogButton(locales.ChatCopyFilePath(), widget.Plain).OnClick(func() { chatview.CopyFilePath(dc.path) })
		}, func() {
			widget.DialogButton(locales.CommonCancel(), widget.Plain).OnClick(viewstate.Action(p.dialog.close))
			widget.DialogButton(locales.PreviewDownloadAction(), widget.Recommend).AutoFocus().OnClick(viewstate.Action(func() {
				p.dialog.close()
				a.downloadRemoteFile(p, dc.name, dc.path, dc.size)
			}))
		})
	}, p.dialog.close)
}

func downloadMetaRow(label, value string, divider bool) {
	k := widget.Of()
	row := ui.Row().Style(style.Width(style.Fill), style.Padding(10, 14), style.Gap(12), style.Align(style.Start))
	if divider {
		row.Style(style.BorderColor(k.Divider), style.BorderWidth(0, 0, 1, 0))
	}
	row.Children(func() {
		ui.Text(label).Style(style.FontSize(widget.SizeBodyS), style.FontWeight(style.Weight(widget.WeightLabel)), style.TextColor(k.Secondary), style.Width(84), style.NoShrink(true))
		ui.Text(value).Style(style.FontSize(widget.SizeBodyS), style.TextColor(k.Text), style.Grow(1), style.MinWidth(0)).Selectable()
	})
}

func (a *Page) downloadRemoteFile(p *chatPane, name, remotePath string, size int64) {
	if p == nil || p.src == nil || a.hub == nil || remotePath == "" {
		return
	}
	backend := p.src.Backend
	if backend == "" {
		return
	}
	if a.hub.Off(backend) {
		a.toast = clientlocales.HubOffline(a.hub.Name(backend))
		return
	}
	files := a.hub.FileClient(backend)
	sys := a.sys
	safeName := safeSaveFileName(name)
	toastID := "dl:" + remotePath

	a.run(func() {
		localPath, err := sys.SavePath(locales.PreviewSaveDialogTitle(), safeName, fileFiltersForName(safeName))
		if err != nil {
			a.enqueueToast(ui.Toast{
				ID:    toastID,
				Title: locales.PreviewDownloadFailed(clientlocales.ErrorText(err)),
				Type:  "error",
			})
			return
		}
		if localPath == "" {
			return
		}
		a.enqueueToast(ui.Toast{
			ID:      toastID,
			Title:   locales.PreviewDownloading(safeName),
			Timeout: -1,
		})

		var mu sync.Mutex
		var lastAt time.Time
		var lastBytes int64
		ctx, cancel := context.WithTimeout(context.Background(), fileDownloadTimeout)
		_, err = files.DownloadTo(ctx, remotePath, localPath, 0, func(done int64) {
			now := time.Now()
			mu.Lock()
			shouldUpdate := done > 0 && (now.Sub(lastAt) >= 150*time.Millisecond || done-lastBytes >= 256<<10)
			if shouldUpdate {
				lastAt = now
				lastBytes = done
			}
			mu.Unlock()
			if shouldUpdate {
				a.enqueueToast(ui.Toast{
					ID:      toastID,
					Title:   locales.PreviewDownloadingProgress(safeName, attach.FormatBytes(done)),
					Timeout: -1,
				})
			}
		})
		cancel()

		if err != nil {
			a.enqueueToast(ui.Toast{
				ID:      toastID,
				Title:   locales.PreviewDownloadFailed(formatErrText(remotePath, err)),
				Type:    "error",
				Timeout: 5 * time.Second,
			})
			return
		}
		a.enqueueToast(ui.Toast{
			ID:       toastID,
			Title:    locales.PreviewDownloaded(localPath),
			Type:     "success",
			Timeout:  8 * time.Second,
			Action:   locales.ChatShowInFolder(),
			OnAction: func() { sys.Reveal(localPath) },
		})
	})
}

func formatFileOpenError(remotePath string, err error) string {
	if code, ok := hostlink.ReplyCode(err); ok {
		switch code {
		case coreapi.FileMissing:
			return locales.PreviewFileMissing(remotePath)
		case coreapi.FileDenied:
			return locales.PreviewFileDenied(remotePath)
		case coreapi.FileNotFile:
			return locales.PreviewFileNotRegular(remotePath)
		}
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		return locales.PreviewFileMissing(remotePath)
	case errors.Is(err, os.ErrPermission):
		return locales.PreviewFileDenied(remotePath)
	}
	return locales.PreviewLoadFailed(clientlocales.ErrorText(err))
}

func formatErrText(remotePath string, err error) string {
	if code, ok := hostlink.ReplyCode(err); ok {
		switch code {
		case coreapi.FileMissing:
			return locales.PreviewFileMissing(remotePath)
		case coreapi.FileDenied:
			return locales.PreviewFileDenied(remotePath)
		case coreapi.FileNotFile:
			return locales.PreviewFileNotRegular(remotePath)
		}
	}
	return clientlocales.ErrorText(err)
}

func fileFiltersForName(name string) []mygo.FileFilter {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	if ext == "" {
		return nil
	}
	return []mygo.FileFilter{{Name: strings.ToUpper(ext), Extensions: []string{ext}}}
}

func safeSaveFileName(name string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(name), "\\", "/")
	base := path.Base(cleaned)
	if base == "" || base == "." || base == "/" || base == ".." {
		return "file"
	}
	return base
}

func remoteBaseName(p string) string {
	return safeSaveFileName(p)
}
