package com.dzshzx.zeta.phone.browser

import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * 注入页面的脚本。每段都是 `(function (A) { … })(参数)`，参数是 Kotlin 这边编码好的 JSON，不拼字符串； 返回
 * `JSON.stringify(结果)`，出错时结果里带 `error`。扫描都有条数和时间上限，大页面也不会卡住界面线程太久。
 *
 * 元素编号放在页面自己的 window 上（WeakMap，不改 DOM）：同一个文档里同一个元素编号不变， 换了文档从 Kotlin 给的起点接着编，旧页面的编号不会对上新页面的元素。
 */
internal object BrowserScripts {
    /** 页面概况：可交互元素（按离视口远近，最多 250 个）和视口里的文字。 */
    fun snapshot(start: Int, textMax: Int): String =
        run(SNAPSHOT) {
            put("start", start)
            put("textMax", textMax)
        }

    /** 全文（正文区，没有就是整页）。 */
    fun read(): String = run(READ) {}

    /** 点按编号为 [id] 的元素，或视口里比例位置 ([fx], [fy]) 上的元素。 */
    fun click(id: Int?, fx: Double?, fy: Double?): String =
        run(CLICK) {
            if (id != null) put("id", id)
            if (fx != null && fy != null) {
                put("fx", fx)
                put("fy", fy)
            }
        }

    /**
     * 输入分几步走，步与步之间要让页面喘口气：富文本编辑器要等 selectionchange 才认选区，受控的输入框（React 这类）下一拍才决定留不留改动。
     *
     * 第一步：找到元素 [id]（没给就是当前焦点）对应的输入框，聚焦并选中全部内容。下拉框和日期、颜色这类定了格式的框当场填好。
     */
    fun typeStart(id: Int?, text: String): String =
        run(TYPE_START) {
            if (id != null) put("id", id)
            put("text", text)
        }

    /** 第二步：像键盘那样用 [text] 换掉选中的内容，页面自己的格式化、校验照常起作用。 */
    fun typeInsert(text: String): String = run(TYPE_INSERT) { put("text", text) }

    /** 第三步：看输入进去没有。内容一点没变时换个办法再填一次（`retried`），隔一会儿要再看一遍。 */
    fun typeCheck(text: String, retry: Boolean): String =
        run(TYPE_CHECK) {
            put("text", text)
            put("retry", retry)
        }

    /** 最后一步：报 change 事件；[submit] 时再按回车提交。 */
    fun typeFinish(submit: Boolean): String = run(TYPE_FINISH) { put("submit", submit) }

    /** 把页面排版的宽度固定成 [width] 个 CSS 像素，页面自己写的 viewport 也改掉；后加进来的由它盯着改到加载完。重复执行没有关系。 */
    fun fixWidth(width: Int): String = run(FIX_WIDTH) { put("width", width) }

    /** 向上、向下滚大半屏；给了 [id] 就把那个元素滚到视口中间。 */
    fun scroll(id: Int?, down: Boolean): String =
        run(SCROLL) {
            if (id != null) put("id", id)
            put("down", down)
        }

    /** 页面上有没有这段文字。 */
    fun contains(text: String): String = run(CONTAINS) { put("text", text) }

    /** 一个开销小的页面指纹：加载状态、文字量、元素数。连续两次一样就当页面停下来了。 */
    fun signature(): String = run(SIGNATURE) {}

    private fun run(body: String, args: JsonObjectBuilder.() -> Unit): String {
        val json: JsonObject = buildJsonObject(args)
        return "(function (A) {\n$PRELUDE\ntry {\n$body\n} catch (e) { return JSON.stringify({ error: String((e && e.message) || e) }); }\n})($json);"
    }

    private const val PRELUDE =
        """
var SEL = 'a[href],button,input,textarea,select,summary,[role=button],[role=link],[role=checkbox],[role=radio],[role=switch],[role=tab],[role=menuitem],[role=menuitemcheckbox],[role=menuitemradio],[role=option],[role=combobox],[role=textbox],[role=searchbox],[role=slider],[contenteditable=""],[contenteditable=true],[onclick],[tabindex]:not([tabindex="-1"]),label';
var OUTER = 'a[href],button,[role=button],[role=link]';
function clean(v, n) {
  var s = String(v == null ? '' : v).replace(/\s+/g, ' ').trim();
  return s.length > n ? s.slice(0, n) + '…' : s;
}
function vis(el) {
  try {
    if (el.checkVisibility) return el.checkVisibility({ opacityProperty: true, visibilityProperty: true, checkOpacity: true, checkVisibilityCSS: true });
  } catch (e) {}
  var s = getComputedStyle(el);
  return s.display !== 'none' && s.visibility !== 'hidden' && s.opacity !== '0';
}
function state() {
  var Z = window.__zetaBrowser;
  if (!Z || Z.doc !== document) Z = window.__zetaBrowser = { doc: document, next: 1, els: new Map(), ids: new WeakMap() };
  return Z;
}
function idOf(el) {
  var Z = state(), id = Z.ids.get(el);
  if (!id) { id = Z.next++; Z.ids.set(el, id); Z.els.set(id, new WeakRef(el)); }
  return id;
}
function find(id) {
  var Z = state(), ref = Z.els.get(id), el = ref && ref.deref();
  return el && el.isConnected ? el : null;
}
function textOf(el) { return el.innerText || el.textContent || ''; }
function nameOf(el) {
  var t = el.getAttribute('aria-label'), tag = el.tagName;
  if (!t) {
    var ids = el.getAttribute('aria-labelledby');
    if (ids) t = ids.split(/\s+/).map(function (i) { var e = document.getElementById(i); return e ? textOf(e) : ''; }).join(' ');
  }
  if (!t && el.labels && el.labels.length) t = textOf(el.labels[0]);
  if (!t && tag !== 'INPUT' && tag !== 'TEXTAREA' && tag !== 'SELECT') t = textOf(el);
  if (!t && tag === 'INPUT' && /^(submit|button|reset)$/i.test(el.type)) t = el.value;
  if (!t) t = el.getAttribute('title') || el.getAttribute('alt') || '';
  if (!t && el.querySelector) { var img = el.querySelector('img[alt]'); if (img) t = img.getAttribute('alt'); }
  return clean(t, 100);
}
function hiddenControl(label) {
  var c = label.control;
  if (!c || c.type === 'hidden') return null;
  var r = c.getBoundingClientRect();
  return (!vis(c) || r.width < 4 || r.height < 4) ? c : null;
}
function plain(el) { return el.tagName === 'INPUT' || el.tagName === 'TEXTAREA'; }
function isField(el) {
  if (el.isContentEditable || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT') return true;
  return el.tagName === 'INPUT' && !/^(checkbox|radio|submit|button|reset|file|image|hidden)$/i.test(el.type || '');
}
function secret(el) {
  return el.tagName === 'INPUT' && (el.type === 'password' || /(current|new)-password/.test(el.autocomplete || ''));
}
// 绕过框架挂在元素上的 value，它才看得出值变了
function setValue(el, v) {
  var proto = el.tagName === 'TEXTAREA' ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
  Object.getOwnPropertyDescriptor(proto, 'value').set.call(el, v);
  el.dispatchEvent(new InputEvent('input', { bubbles: true, inputType: 'insertText', data: v }));
}
function contentOf(el) { return plain(el) ? el.value : textOf(el); }
function info(el, r) {
  var tag = el.tagName.toLowerCase(), type = (el.getAttribute('type') || '').toLowerCase();
  var o = { id: idOf(el), tag: tag, name: nameOf(el), top: Math.round(r.top), bottom: Math.round(r.bottom) };
  if (tag === 'label') {
    // 藏起来的复选框、单选项由它的 label 代替出现在列表里，点 label 就是点它
    var c = hiddenControl(el);
    if (c) {
      o.tag = c.tagName.toLowerCase();
      if (c.type) o.type = String(c.type).toLowerCase();
      if (c.type === 'checkbox' || c.type === 'radio') o.checked = !!c.checked;
      if (c.disabled) o.disabled = true;
    }
    return o;
  }
  var role = el.getAttribute('role');
  if (role) o.role = role;
  if (type) o.type = type;
  if (tag === 'a' && el.href) o.href = clean(el.href, 200);
  if (tag === 'input' || tag === 'textarea') {
    if (el.placeholder) o.placeholder = clean(el.placeholder, 80);
    if (type === 'checkbox' || type === 'radio') o.checked = !!el.checked;
    else if (secret(el)) o.value = el.value ? '••••' : '';
    else if (type !== 'submit' && type !== 'button' && type !== 'reset') o.value = clean(el.value, 80);
  }
  if (tag === 'select') {
    var opt = el.options[el.selectedIndex];
    o.value = opt ? clean(opt.text, 60) : '';
    o.options = el.options.length;
  }
  var aria = el.getAttribute('aria-checked');
  if (aria === 'true' || aria === 'false') o.checked = aria === 'true';
  var exp = el.getAttribute('aria-expanded');
  if (exp === 'true' || exp === 'false') o.expanded = exp === 'true';
  if (el.disabled || el.getAttribute('aria-disabled') === 'true') o.disabled = true;
  if (el.isContentEditable && tag !== 'input' && tag !== 'textarea') o.editable = true;
  return o;
}
function describe(el) {
  var r = el.getBoundingClientRect();
  return info(el, r);
}
"""

    private const val SNAPSHOT =
        """
var Z = state();
if (Z.next < A.start) Z.next = A.start;
var vh = window.innerHeight, vw = window.innerWidth;
var deadline = Date.now() + 400;
var all = document.querySelectorAll(SEL), list = [];
for (var i = 0; i < all.length && i < 3000; i++) {
  if ((i & 31) === 0 && Date.now() > deadline) break;
  var el = all[i], tag = el.tagName;
  if (tag === 'INPUT' && el.type === 'hidden') continue;
  if (tag === 'LABEL' && !hiddenControl(el)) continue;
  if (tag !== 'INPUT' && tag !== 'TEXTAREA' && tag !== 'SELECT' && el.parentElement && el.parentElement.closest(OUTER)) continue;
  var r = el.getBoundingClientRect();
  if (r.width < 1 || r.height < 1) continue;
  if (!vis(el)) continue;
  list.push({ el: el, r: r, d: r.bottom < 0 ? -r.bottom : (r.top > vh ? r.top - vh : 0) });
}
list.sort(function (a, b) { return a.d - b.d; });
var elements = list.slice(0, 250).map(function (x) { return info(x.el, x.r); });

var parts = [], size = 0, cut = false, last = null;
var root = document.body || document.documentElement;
var walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
var range = document.createRange(), seen = new Map(), displays = new Map();
var textDeadline = Date.now() + 350, node;
function blockOf(el) {
  var e = el;
  while (e && e !== root) {
    var d = displays.get(e);
    if (d === undefined) { d = getComputedStyle(e).display; displays.set(e, d); }
    if (d && d.indexOf('inline') !== 0 && d !== 'contents') return e;
    e = e.parentElement;
  }
  return root;
}
while ((node = walker.nextNode())) {
  if (Date.now() > textDeadline) { cut = true; break; }
  var v = node.nodeValue;
  if (!v || !/\S/.test(v)) continue;
  var p = node.parentElement;
  if (!p) continue;
  var pt = p.tagName;
  if (pt === 'SCRIPT' || pt === 'STYLE' || pt === 'NOSCRIPT' || pt === 'TEMPLATE') continue;
  range.selectNodeContents(node);
  var b = range.getBoundingClientRect();
  if (b.bottom <= 0 || b.top >= vh || b.right <= 0 || b.left >= vw || (b.width === 0 && b.height === 0)) continue;
  var ok = seen.get(p);
  if (ok === undefined) { ok = vis(p); seen.set(p, ok); }
  if (!ok) continue;
  var block = blockOf(p), t = v.replace(/\s+/g, ' ').trim();
  parts.push(block === last ? ' ' : '\n');
  parts.push(t);
  last = block;
  size += t.length + 1;
  if (size > A.textMax) { cut = true; break; }
}
var de = document.documentElement;
return JSON.stringify({
  url: location.href, title: document.title,
  scrollY: Math.round(window.scrollY), vw: vw, vh: vh,
  height: Math.round(Math.max(de ? de.scrollHeight : 0, document.body ? document.body.scrollHeight : 0)),
  elements: elements, total: list.length, text: parts.join(''), textCut: cut, next: Z.next
});
"""

    private const val READ =
        """
var body = document.body || document.documentElement;
var total = (body.innerText || '').length, root = body, best = 0;
['article', 'main', '[role=main]'].forEach(function (sel) {
  var found = document.querySelectorAll(sel);
  for (var i = 0; i < found.length && i < 20; i++) {
    var n = (found[i].innerText || '').length;
    if (n > best) { best = n; root = found[i]; }
  }
});
if (best < total * 0.4) root = body;
return JSON.stringify({ url: location.href, title: document.title, text: (root.innerText || '').slice(0, 300000), part: root !== body });
"""

    private const val CLICK =
        """
var el, x, y;
if (A.id != null) {
  el = find(A.id);
  if (!el) return JSON.stringify({ error: 'gone' });
  el.scrollIntoView({ block: 'center', inline: 'center', behavior: 'instant' });
  var r = el.getBoundingClientRect();
  x = r.left + r.width / 2; y = r.top + r.height / 2;
} else {
  var vv = window.visualViewport;
  x = (vv ? vv.offsetLeft : 0) + A.fx * (vv ? vv.width : window.innerWidth);
  y = (vv ? vv.offsetTop : 0) + A.fy * (vv ? vv.height : window.innerHeight);
  el = document.elementFromPoint(x, y);
  if (!el) return JSON.stringify({ error: 'nothing' });
  var target = el.closest(SEL);
  if (target) el = target;
}
var hit = document.elementFromPoint(x, y);
var covered = !!(hit && hit !== el && !el.contains(hit) && !hit.contains(el));
var o = { bubbles: true, cancelable: true, composed: true, view: window, clientX: x, clientY: y, button: 0, buttons: 1, pointerId: 1, pointerType: 'touch', isPrimary: true };
el.dispatchEvent(new PointerEvent('pointerdown', o));
el.dispatchEvent(new MouseEvent('mousedown', o));
if (el.focus) el.focus({ preventScroll: true });
o.buttons = 0;
el.dispatchEvent(new PointerEvent('pointerup', o));
el.dispatchEvent(new MouseEvent('mouseup', o));
el.click();
return JSON.stringify({ ok: true, what: describe(el), covered: covered });
"""

    private const val TYPE_START =
        """
var el = A.id != null ? find(A.id) : document.activeElement;
if (!el || el === document.body || el === document.documentElement) return JSON.stringify({ error: A.id != null ? 'gone' : 'nofocus' });
if (!isField(el)) {
  // 外壳（label、组合框、搜索框的外层）：用它里面的输入框
  var inner = el.tagName === 'LABEL' && el.control && isField(el.control) ? el.control : null;
  var found = inner ? [] : el.querySelectorAll('input,textarea,select,[contenteditable]');
  for (var n = 0; n < found.length && !inner; n++) if (isField(found[n]) && vis(found[n])) inner = found[n];
  if (!inner) return JSON.stringify({ error: 'noteditable', what: describe(el) });
  el = inner;
}
if (el.matches(':disabled') || el.readOnly) return JSON.stringify({ error: 'readonly', what: describe(el) });
var tag = el.tagName, i;
if (tag === 'SELECT') {
  var want = String(A.text).trim().toLowerCase(), pick = -1;
  for (i = 0; i < el.options.length; i++) {
    var op = el.options[i];
    if (op.text.trim().toLowerCase() === want || String(op.value).toLowerCase() === want) { pick = i; break; }
  }
  if (pick < 0 && want) for (i = 0; i < el.options.length; i++) {
    if (el.options[i].text.toLowerCase().indexOf(want) >= 0) { pick = i; break; }
  }
  if (pick < 0) {
    var names = [];
    for (i = 0; i < el.options.length && i < 40; i++) names.push(clean(el.options[i].text, 40));
    return JSON.stringify({ error: 'option', options: names, what: describe(el) });
  }
  el.selectedIndex = pick;
  el.dispatchEvent(new Event('input', { bubbles: true }));
  el.dispatchEvent(new Event('change', { bubbles: true }));
  return JSON.stringify({ ok: true, what: describe(el), selected: clean(el.options[pick].text, 60) });
}
el.scrollIntoView({ block: 'center', inline: 'nearest', behavior: 'instant' });
el.focus();
// 有的页面一聚焦就换上真正的输入框
var now = document.activeElement;
if (now && now !== el && now !== document.body && isField(now) && now.tagName !== 'SELECT' && (!el.isConnected || el.contains(now))) el = now;
var Z = state();
Z.typing = { el: el, before: contentOf(el) };
if (tag === 'INPUT' && /^(date|time|datetime-local|month|week|color|range)$/i.test(el.type)) {
  var old = el.value;
  setValue(el, A.text);
  var kept = el.type === 'range' ? Number(el.value) === Number(A.text) : el.value.toLowerCase() === String(A.text).toLowerCase();
  if (!kept && !(el.type !== 'range' && el.value && el.value.indexOf(A.text) === 0)) {
    var got = el.value;
    setValue(el, old);
    return JSON.stringify({ error: 'format', type: el.type, got: got, min: el.min, max: el.max, step: el.step, what: describe(el) });
  }
  return JSON.stringify({ ok: true, what: describe(el), fixed: true });
}
if (plain(el)) el.select();
else {
  var sel = window.getSelection(), rg = document.createRange();
  rg.selectNodeContents(el); sel.removeAllRanges(); sel.addRange(rg);
}
return JSON.stringify({ ok: true, what: describe(el), secret: secret(el) });
"""

    private const val TYPE_INSERT =
        """
var T = state().typing;
if (!T || !T.el.isConnected) return JSON.stringify({ error: 'lost' });
try {
  if (A.text === '') document.execCommand('delete', false);
  else document.execCommand('insertText', false, A.text);
} catch (e) {}
return JSON.stringify({ ok: true });
"""

    private const val TYPE_CHECK =
        """
var T = state().typing, el = T && T.el;
if (el && !el.isConnected) {
  // 页面重画时换掉了这个输入框，焦点通常在新的那个上
  var a = document.activeElement;
  el = a && isField(a) ? (T.el = a) : null;
}
if (!el) return JSON.stringify({ error: 'lost' });
function flat(v) { return String(v).replace(/\s+/g, ' ').trim(); }
var now = contentOf(el), same = plain(el) ? now === A.text : flat(now) === flat(A.text);
// 只差空格、横线这些的是页面自己排的格式（卡号、电话），算输进去了
function bare(v) { return String(v).replace(/[^\p{L}\p{N}]+/gu, ''); }
var unchanged = !same && now === T.before && !(bare(A.text) && bare(now) === bare(A.text));
if (unchanged && A.retry) {
  if (plain(el)) setValue(el, A.text);
  else {
    // 编辑器自己管内容、不认直接插字：当成粘贴交给它；它不处理才直接改
    var data = new DataTransfer();
    data.setData('text/plain', A.text);
    var ignored = el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }));
    if (ignored && contentOf(el) === T.before) {
      el.textContent = A.text;
      el.dispatchEvent(new InputEvent('input', { bubbles: true, inputType: 'insertText', data: A.text }));
    }
  }
  return JSON.stringify({ ok: true, retried: true });
}
return JSON.stringify({ ok: true, same: same, unchanged: unchanged, length: now.length, value: secret(el) ? '' : clean(now, 200), secret: secret(el), what: describe(el) });
"""

    private const val TYPE_FINISH =
        """
var T = state().typing, el = T && T.el;
state().typing = null;
if (!el || !el.isConnected) return JSON.stringify({ error: 'lost' });
el.dispatchEvent(new Event('change', { bubbles: true }));
var submitted = false;
if (A.submit) {
  var k = { key: 'Enter', code: 'Enter', keyCode: 13, which: 13, bubbles: true, cancelable: true };
  var go = el.dispatchEvent(new KeyboardEvent('keydown', k));
  go = el.dispatchEvent(new KeyboardEvent('keypress', k)) && go;
  el.dispatchEvent(new KeyboardEvent('keyup', k));
  var form = el.tagName === 'TEXTAREA' ? null : (el.form || (el.closest && el.closest('form')));
  if (go && form) {
    if (form.requestSubmit) form.requestSubmit(); else form.submit();
    submitted = true;
  }
}
return JSON.stringify({ ok: true, submitted: submitted });
"""

    private const val FIX_WIDTH =
        """
var want = 'width=' + A.width;
function fix() {
  var all = document.querySelectorAll('meta[name=viewport i]');
  for (var i = 0; i < all.length; i++) if (all[i].content !== want) all[i].content = want;
  if (!all.length && document.head) {
    var m = document.createElement('meta');
    m.name = 'viewport'; m.content = want;
    document.head.appendChild(m);
  }
}
fix();
if (document.readyState !== 'complete' && !window.__zetaWidth) {
  window.__zetaWidth = true;
  var watch = new MutationObserver(fix);
  watch.observe(document.documentElement, { childList: true, subtree: true });
  window.addEventListener('load', function () { fix(); watch.disconnect(); }, { once: true });
}
return JSON.stringify({ ok: true });
"""

    private const val SCROLL =
        """
if (A.id != null) {
  var target = find(A.id);
  if (!target) return JSON.stringify({ error: 'gone' });
  target.scrollIntoView({ block: 'center', inline: 'nearest', behavior: 'instant' });
  return JSON.stringify({ ok: true, what: describe(target) });
}
var dy = Math.round(window.innerHeight * 0.8) * (A.down ? 1 : -1);
var before = window.scrollY;
window.scrollBy({ top: dy, behavior: 'instant' });
var moved = window.scrollY - before, inner = false;
if (moved === 0) {
  var c = document.elementFromPoint(window.innerWidth / 2, window.innerHeight / 2);
  while (c && c !== document.body && c !== document.documentElement) {
    var s = getComputedStyle(c);
    if (/(auto|scroll|overlay)/.test(s.overflowY) && c.scrollHeight > c.clientHeight + 1) break;
    c = c.parentElement;
  }
  if (c && c !== document.body && c !== document.documentElement) {
    var b0 = c.scrollTop;
    c.scrollBy({ top: Math.round(c.clientHeight * 0.8) * (A.down ? 1 : -1), behavior: 'instant' });
    moved = c.scrollTop - b0;
    inner = true;
  }
}
return JSON.stringify({ ok: true, moved: Math.round(moved), inner: inner });
"""

    private const val CONTAINS =
        """
var body = document.body || document.documentElement;
return JSON.stringify({ found: (body.innerText || '').indexOf(A.text) >= 0 });
"""

    private const val SIGNATURE =
        """
var body = document.body;
return JSON.stringify({ sig: document.readyState + '|' + (body ? (body.innerText || '').length : 0) + '|' + document.getElementsByTagName('*').length });
"""
}
