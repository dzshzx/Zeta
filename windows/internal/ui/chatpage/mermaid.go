package chatpage

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

const mermaidRenderTimeout = 15 * time.Second

// mermaidRenderer 持有窗口内复用的单个离屏沙盒 WebView，通过离线 mermaid.min.js 串行渲染图表为 2x PNG。
// 仅在首次遇到闭合 mermaid 代码块时惰性创建，并在 Page.Close() 时销毁。
type mermaidRenderer struct {
	renderMu sync.Mutex // 仅串行化渲染调用，close() 绝不等待该锁，避免与 UI 线程 AB-BA 死锁。
	stateMu  sync.Mutex
	ctx      context.Context
	cancel   context.CancelFunc
	sess     *previewSession
	ready    chan error
	closed   bool
}

func (r *mermaidRenderer) baseContext() (context.Context, error) {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	if r.closed {
		return nil, context.Canceled
	}
	if r.ctx == nil {
		r.ctx, r.cancel = context.WithCancel(context.Background())
	}
	return r.ctx, nil
}

func (r *mermaidRenderer) isClosed() bool {
	r.stateMu.Lock()
	closed := r.closed
	r.stateMu.Unlock()
	return closed
}

func (r *mermaidRenderer) resetSession(target *previewSession) {
	r.stateMu.Lock()
	var destroy *previewSession
	if target == nil || r.sess == target {
		destroy = r.sess
		r.sess = nil
		r.ready = nil
	}
	r.stateMu.Unlock()
	if destroy != nil {
		destroy.Destroy()
	} else if target != nil {
		target.Destroy()
	}
}

func (r *mermaidRenderer) close() {
	r.stateMu.Lock()
	r.closed = true
	cancel := r.cancel
	r.cancel = nil
	sess := r.sess
	r.sess = nil
	r.ready = nil
	r.stateMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if sess != nil {
		sess.Destroy()
	}
}

func (a *Page) renderMermaidDiagram(code string, dark bool) ([]byte, error) {
	if a.renderMermaidFn != nil {
		return a.renderMermaidFn(code, dark)
	}
	if a.mermaid == nil {
		return nil, errors.ErrUnsupported
	}
	return a.mermaid.render(a, code, dark)
}

func (r *mermaidRenderer) ensureSession(a *Page, baseCtx context.Context) (*previewSession, chan error, error) {
	r.stateMu.Lock()
	if r.closed {
		r.stateMu.Unlock()
		return nil, nil, context.Canceled
	}
	if r.sess != nil {
		sess, ready := r.sess, r.ready
		r.stateMu.Unlock()
		return sess, ready, nil
	}
	r.stateMu.Unlock()

	ready := make(chan error, 1)
	var initErr error
	done := make(chan struct{})
	a.post(func() {
		defer close(done)
		if r.isClosed() {
			initErr = context.Canceled
			return
		}
		var once sync.Once
		finish := func(err error) { once.Do(func() { ready <- err }) }
		s, err := a.openPreviewSession(previewDocument{kind: previewKindMermaid}, false, false, func(sess *previewSession) {
			sess.wireEvents(func(string) {}, finish)
			sess.OnDidFinishLoad(func() { finish(nil) })
		})
		if err != nil {
			initErr = err
			return
		}
		r.stateMu.Lock()
		if r.closed {
			r.stateMu.Unlock()
			s.Destroy()
			initErr = context.Canceled
			return
		}
		r.sess = s
		r.ready = ready
		r.stateMu.Unlock()
	})

	select {
	case <-done:
	case <-baseCtx.Done():
		return nil, nil, context.Canceled
	}
	if initErr != nil {
		return nil, nil, initErr
	}
	r.stateMu.Lock()
	if r.closed {
		r.stateMu.Unlock()
		return nil, nil, context.Canceled
	}
	sess, sessReady := r.sess, r.ready
	r.stateMu.Unlock()
	if sess == nil {
		return nil, nil, errors.ErrUnsupported
	}
	return sess, sessReady, nil
}

func (r *mermaidRenderer) render(a *Page, code string, dark bool) ([]byte, error) {
	r.renderMu.Lock()
	defer r.renderMu.Unlock()

	baseCtx, err := r.baseContext()
	if err != nil {
		return nil, err
	}
	sess, ready, err := r.ensureSession(a, baseCtx)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(baseCtx, mermaidRenderTimeout)
	defer cancel()

	if ready != nil {
		select {
		case loadErr := <-ready:
			r.stateMu.Lock()
			if r.sess == sess {
				r.ready = nil
			}
			r.stateMu.Unlock()
			if loadErr != nil {
				r.resetSession(sess)
				if baseCtx.Err() != nil {
					return nil, context.Canceled
				}
				return nil, loadErr
			}
		case <-ctx.Done():
			r.resetSession(sess)
			if baseCtx.Err() != nil {
				return nil, context.Canceled
			}
			return nil, ctx.Err()
		}
	}

	pg := sess.callerPage()
	if pg == nil {
		return nil, errors.ErrUnsupported
	}
	codeJSON, err := json.Marshal(code)
	if err != nil {
		return nil, err
	}
	theme := "default"
	if dark {
		theme = "dark"
	}
	script := `return window.__zetaRenderMermaid(` + string(codeJSON) + `, ` + `"` + theme + `"` + `);`
	res, err := pg.EvalContext(ctx, script)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || ctx.Err() != nil {
			r.resetSession(sess)
			if baseCtx.Err() != nil {
				return nil, context.Canceled
			}
		}
		return nil, err
	}
	dataURL, ok := res.(string)
	if !ok {
		return nil, errors.New("mermaid render returned non-string")
	}
	b64, ok := strings.CutPrefix(dataURL, "data:image/png;base64,")
	if !ok || b64 == "" {
		return nil, errors.New("mermaid render returned invalid png")
	}
	return base64.StdEncoding.DecodeString(b64)
}

const mermaidHarnessHTML = `<!doctype html>
<html>
<head>
<meta charset="utf-8">
<script src="mermaid.min.js"></script>
</head>
<body>
<div id="stage"></div>
<script>
let __seq = 0;
function __zetaParseCssPx(raw) {
  if (!raw) return 0;
  const s = String(raw).trim();
  if (!s || s.endsWith("%")) return 0;
  const n = parseFloat(s);
  return Number.isFinite(n) && n > 0 ? n : 0;
}
window.__zetaRenderMermaid = async function(code, theme) {
  if (!window.mermaid) throw new Error("mermaid unavailable");
  const bg = theme === "dark" ? "#1a1a1a" : "#ffffff";
  window.mermaid.initialize({
    startOnLoad: false,
    theme: theme,
    themeVariables: { background: bg },
    output: { cssVariables: false },
    securityLevel: "strict",
    htmlLabels: false,
    flowchart: { htmlLabels: false },
    class: { htmlLabels: false }
  });
  const id = "m" + (++__seq);
  const res = await window.mermaid.render(id, code);
  const svgText = res && res.svg ? res.svg : "";
  if (!svgText) throw new Error("empty svg");
  const parser = new DOMParser();
  const doc = parser.parseFromString(svgText, "image/svg+xml");
  const svgEl = doc.documentElement;
  if (!svgEl || svgEl.nodeName.toLowerCase() !== "svg") throw new Error("invalid svg");
  const vb = (svgEl.getAttribute("viewBox") || "").trim().split(/[\s,]+/).map(Number);
  const hasVb = vb.length === 4 && Number.isFinite(vb[2]) && Number.isFinite(vb[3]) && vb[2] > 0 && vb[3] > 0;
  let w = __zetaParseCssPx(svgEl.getAttribute("width"));
  let h = __zetaParseCssPx(svgEl.getAttribute("height"));
  if (hasVb) {
    if (!w) w = vb[2];
    if (!h) h = vb[3];
  }
  if (!w) w = 640;
  if (!h) h = 360;
  const maxDim = 2048;
  const scale = Math.min(2, maxDim / Math.max(w, h));
  const cw = Math.min(maxDim, Math.max(1, Math.round(w * scale)));
  const ch = Math.min(maxDim, Math.max(1, Math.round(h * scale)));
  if (!hasVb) svgEl.setAttribute("viewBox", "0 0 " + w + " " + h);
  if (svgEl.style) svgEl.style.removeProperty("max-width");
  svgEl.setAttribute("width", String(cw));
  svgEl.setAttribute("height", String(ch));
  if (!svgEl.getAttribute("xmlns")) svgEl.setAttribute("xmlns", "http://www.w3.org/2000/svg");
  const serialized = new XMLSerializer().serializeToString(svgEl);
  const blob = new Blob([serialized], { type: "image/svg+xml;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  try {
    const img = await new Promise((resolve, reject) => {
      const i = new Image();
      i.onload = () => resolve(i);
      i.onerror = () => reject(new Error("svg rasterize failed"));
      i.src = url;
    });
    const canvas = document.createElement("canvas");
    canvas.width = cw;
    canvas.height = ch;
    const ctx = canvas.getContext("2d");
    ctx.fillStyle = bg;
    ctx.fillRect(0, 0, cw, ch);
    ctx.drawImage(img, 0, 0, cw, ch);
    return canvas.toDataURL("image/png");
  } finally {
    URL.revokeObjectURL(url);
  }
};
</script>
</body>
</html>`
