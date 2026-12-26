package com.dzshzx.zeta.devicetest

import android.os.SystemClock
import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
import androidx.test.uiautomator.Direction
import androidx.test.uiautomator.StaleObjectException
import androidx.test.uiautomator.UiObject2
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeAgy
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.Nodes
import com.dzshzx.zeta.devicetest.kit.RemoteHost
import com.dzshzx.zeta.devicetest.kit.SETTINGS_APP
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.WindowFrame
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.tap
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import com.dzshzx.zeta.devicetest.kit.within
import kotlin.math.abs
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 手机快速操作主机多端点设置与后台视觉执行闭环（模拟器端到端）：在隔离远端测试主机拉起本地极简假 OpenAI 服务，覆盖两条端到端真链路：
 * 1. 多端点主机设置页闭环：实拍初始/已配双态截图、新增 2 套厂商中立端点配置、校验测试连接失败脱敏与成功反馈、开启总开关与 MaxTurns、
 *    一键切换激活端点、编辑并删除激活端点确认清空激活态不静默切源、重新激活供链路 2 使用；
 * 2. 真实后台虚拟屏 `run_gui_task` + 实时胶囊 + 中途取消穿透：经 `FakeAgy` 显式开启 `emitToolCall: true` 跑通 1 次多步后台虚拟屏
 *    `run_gui_task`（验证工具卡片、后台胶囊实时子步不退化为裸 `"run_gui_task"`、纯文本汇总入对话与释屏），再跑 1 次阻塞 `wait`
 *    中途停止取消，验证取消穿透、回包零泄漏 `bridgedInFlight`/`phoneInFlight` 与兜底 `release_gui` 收尾。
 */
class FastGUITest {
    @get:Rule val zeta = ZetaRule(timeoutSec = 240)

    private fun zeta(): BySelector = By.displayId(0).pkg(Zeta.PKG)

    private inline fun <T> ignoreStale(default: T, block: () -> T): T =
        try {
            block()
        } catch (_: StaleObjectException) {
            default
        }

    private fun topScrollable(): UiObject2? =
        Device.ui.findObjects(zeta().scrollable(true)).lastOrNull()

    private fun findByTagIn(root: UiObject2?, tag: String): UiObject2? =
        ignoreStale(null) {
            if (root != null) {
                root.findObject(By.res(tag)) ?: root.findObject(By.res("${Zeta.PKG}:id/$tag"))
            } else {
                Device.ui.findObject(zeta().res(tag))
                    ?: Device.ui.findObject(zeta().res("${Zeta.PKG}:id/$tag"))
            }
        }

    private fun findTextInPage(text: String): UiObject2? =
        Device.ui.findObjects(zeta().text(text)).lastOrNull()

    private fun findTextContainsInPage(sub: String): UiObject2? =
        Device.ui.findObjects(zeta().textContains(sub)).lastOrNull()

    private fun findDescInPage(desc: String): UiObject2? =
        Device.ui.findObjects(zeta().desc(desc)).lastOrNull()

    private fun findByTagOrText(list: UiObject2?, tag: String, text: String): UiObject2? =
        ignoreStale(null) {
            findByTagIn(list, tag) ?: list?.findObject(By.text(text)) ?: findTextInPage(text)
        }

    /** 在当前页面（内容满屏时走最顶层可滚动容器，内容未满一屏 scrollable=false 时直查整屏）查找节点。 */
    private fun scrollToNode(
        what: String,
        timeoutMs: Long = UI_MS,
        finder: (UiObject2?) -> UiObject2?,
    ): UiObject2 {
        val initial =
            waitFor("$what 或可滚动列表", timeoutMs) {
                ignoreStale(null) {
                    val list = topScrollable()
                    finder(list) ?: list
                }
            }
        ignoreStale(null) { finder(topScrollable()) }
            ?.let {
                return it
            }
        val canScroll = ignoreStale(false) { (topScrollable() ?: initial).isScrollable }
        if (canScroll) {
            for (i in 0 until 6) {
                val moved =
                    ignoreStale(false) {
                        topScrollable()?.scroll(Direction.DOWN, 0.7f) ?: false
                    }
                ignoreStale(null) { finder(topScrollable()) }
                    ?.let {
                        return it
                    }
                if (!moved) break
            }
            for (i in 0 until 8) {
                val moved =
                    ignoreStale(false) {
                        topScrollable()?.scroll(Direction.UP, 0.7f) ?: false
                    }
                ignoreStale(null) { finder(topScrollable()) }
                    ?.let {
                        return it
                    }
                if (!moved) break
            }
        }
        return waitFor(what, 5_000) { ignoreStale(null) { finder(topScrollable()) } }
    }

    private fun scrollToText(text: String, timeoutMs: Long = UI_MS): UiObject2 =
        scrollToNode("页面项「$text」", timeoutMs) { list ->
            ignoreStale(null) { list?.findObject(By.text(text)) ?: findTextInPage(text) }
        }

    private fun scrollToDesc(desc: String, timeoutMs: Long = UI_MS): UiObject2 =
        scrollToNode("按钮「$desc」", timeoutMs) { list ->
            ignoreStale(null) { list?.findObject(By.desc(desc)) ?: findDescInPage(desc) }
        }

    /** 在最顶层列表中滚动扫描指定无障碍说明按钮，整页扫描后仍不存在则返回 null（用于清理阶段防漏删）。 */
    private fun findDescInTopListOrNull(desc: String): UiObject2? {
        findDescInPage(desc)?.let {
            return it
        }
        if (!ignoreStale(false) { topScrollable()?.isScrollable == true }) return null
        for (i in 0 until 6) {
            val moved =
                ignoreStale(false) { topScrollable()?.scroll(Direction.DOWN, 0.7f) ?: false }
            findDescInPage(desc)?.let {
                return it
            }
            if (!moved) break
        }
        for (i in 0 until 8) {
            val moved = ignoreStale(false) { topScrollable()?.scroll(Direction.UP, 0.7f) ?: false }
            findDescInPage(desc)?.let {
                return it
            }
            if (!moved) break
        }
        return findDescInPage(desc)
    }

    /** 等待端点编辑页「测试连接」回包并在必要时向下滚动以露出动态插入的 test-outcome 横幅，返回横幅文本。 */
    private fun waitTestOutcomeText(
        what: String,
        timeoutMs: Long = UI_MS,
        finder: (UiObject2?) -> UiObject2?,
    ): String =
        waitFor(what, timeoutMs, pollMs = 300) {
            ignoreStale(null) {
                val list = topScrollable()
                finder(list)?.let { node ->
                    return@ignoreStale node.text.orEmpty()
                }
                if (list != null && !Device.ui.hasObject(zeta().text(LABEL_TESTING))) {
                    list.scroll(Direction.DOWN, 0.5f)
                    finder(topScrollable())?.text.orEmpty().ifEmpty { null }
                } else {
                    null
                }
            }
        }

    /** 等胶囊窗口满足 [condition] 且连续两次采样帧坐标一致（入场/变形动画放完）。 */
    private fun settledCapsule(
        what: String,
        timeoutMs: Long,
        condition: (WindowFrame) -> Boolean = { true },
    ): WindowFrame {
        var last: WindowFrame? = null
        return waitFor(what, timeoutMs, seen = { "胶囊窗口 $last" }) {
            val now = WindowFrame.of("ZetaCapsule")
            val same = now == last
            last = now
            now?.takeIf { same && condition(it) }
        }
    }

    /**
     * 前台查看同会话且有后台虚拟屏时，`ZetaCapsule` 自动退避为不渲染 `StepText` 的 `SideMini`；
     * 展开胶囊面板以读取实时子步文字（并可选截图），再点顶栏「点按收起」还原避免遮挡聊天页操作。
     */
    private fun verifyCapsuleLiveStepAndCollapse(
        expectedStep: String,
        screenshotName: String? = null,
    ) {
        val frame = settledCapsule("后台胶囊挂出并停稳", 15_000)
        if (Nodes.matching("点按收起").isEmpty()) {
            Device.ui.click(frame.centerX, frame.centerY)
        }
        var capsuleNodes = emptyList<String>()
        var capsuleHeaderNodes = emptyList<String>()
        waitUntil(
            "展开后台胶囊实时展示子步「$expectedStep」",
            10_000,
            pollMs = 250,
            seen = {
                "窗口=${WindowFrame.of("ZetaCapsule")}，胶囊头=$capsuleHeaderNodes，节点=$capsuleNodes"
            },
        ) {
            if (!Zeta.hasWindow("ZetaCapsule")) return@waitUntil false
            val nodes = Nodes.on()
            capsuleNodes = nodes.map { "${it.text}|${it.desc}" }
            val expanded = nodes.any { it.desc.contains("点按收起") }
            if (expanded) {
                val expandedFrame = WindowFrame.of("ZetaCapsule")
                capsuleHeaderNodes =
                    nodes
                        .filter { n ->
                            n.desc.contains("点按收起") ||
                                (expandedFrame != null &&
                                    n.x in expandedFrame.left..expandedFrame.right &&
                                    n.y in expandedFrame.top..(expandedFrame.top + 260))
                        }
                        .map { "${it.text}|${it.desc}" }
                if (capsuleHeaderNodes.any { it.contains(expectedStep) }) {
                    return@waitUntil true
                }
            } else {
                WindowFrame.of("ZetaCapsule")?.let { Device.ui.click(it.centerX, it.centerY) }
            }
            false
        }
        assertTrue(
            "后台胶囊绝不能退化显示裸 \"run_gui_task\"：$capsuleHeaderNodes",
            capsuleHeaderNodes.none { it.contains("run_gui_task") },
        )
        if (screenshotName != null) {
            Device.artifactScreenshot(screenshotName)
        }
        val collapse = Nodes.matching("点按收起").firstOrNull()
        collapse?.tap()
        waitUntil("收起展开的胶囊面板以免遮挡聊天页", 8_000) {
            !Zeta.hasWindow("ZetaCapsule") ||
                Nodes.matching("点按收起").isEmpty().also { collapsed ->
                    if (!collapsed) {
                        Nodes.matching("点按收起").firstOrNull()?.tap()
                    }
                }
        }
    }

    private fun diagEventsSinceMs(sinceMs: Long): List<String> =
        Zeta.events(200).lines().mapNotNull { line ->
            val e = runCatching { JSONObject(line) }.getOrNull() ?: return@mapNotNull null
            if (e.optLong("t") >= sinceMs) line else null
        }

    private fun diagLogcatSinceSec(sinceSec: Long): String =
        Device.run("logcat -d -t '${sinceSec}.000' -s Zeta 2>/dev/null || true").out

    /** 定位最顶层页面内字段标题 [title] 正下方最近的输入框（若已映射 [tag] 为资源标识则优先命中），避免多页嵌套与滚屏错位。 */
    private fun findFieldBelow(title: String, tag: String): UiObject2 {
        fun searchInTop(): UiObject2? =
            ignoreStale(null) {
                val list = topScrollable()
                val listOwnsTitle = list?.hasObject(By.text(title)) == true
                val scope = if (listOwnsTitle) list else null
                findByTagIn(scope, tag)?.let { tagged ->
                    if (tagged.className == EDIT_TEXT) return@ignoreStale tagged
                    tagged.findObject(By.clazz(EDIT_TEXT))?.let {
                        return@ignoreStale it
                    }
                }
                val label =
                    scope?.findObject(By.text(title))
                        ?: findTextInPage(title)
                        ?: return@ignoreStale null
                val bottom = label.visibleBounds.bottom
                val edits =
                    scope?.findObjects(By.clazz(EDIT_TEXT))
                        ?: Device.ui.findObjects(zeta().clazz(EDIT_TEXT))
                edits
                    .filter { it.visibleBounds.top >= bottom - 16 }
                    .minByOrNull { it.visibleBounds.top }
            }
        scrollToText(title)
        searchInTop()?.let {
            return it
        }
        ignoreStale(false) { topScrollable()?.scroll(Direction.DOWN, 0.35f) ?: false }
        return waitFor("「$title」下方输入框", 5_000) { searchInTop() }
    }

    private fun setFieldText(
        title: String,
        tag: String,
        value: String,
        isPassword: Boolean = false,
    ) {
        var before = ""
        waitUntil("写入输入框「$title」", 5_000) {
            ignoreStale(false) {
                val field = findFieldBelow(title, tag)
                before = field.text.orEmpty()
                field.text = value
                true
            }
        }
        if (isPassword) {
            if (value.isNotEmpty()) {
                // Android 无障碍可能对密码框返回掩码或空串，仅等待占位符消失/内容变动，最终以 mock 收到 Authorization 头兜底验证
                within("密码框「$title」完成写入", 1_500) {
                    ignoreStale(false) {
                        val cur = findFieldBelow(title, tag).text.orEmpty()
                        cur != before || cur.length == value.length
                    }
                }
            }
        } else {
            waitUntil("输入框「$title」内容变为「$value」", 5_000) {
                ignoreStale(false) { findFieldBelow(title, tag).text.orEmpty() == value }
            }
        }
    }

    private fun tapTopSave(what: String = "保存") {
        waitUntil("点击顶层已启用的「$what」按钮", UI_MS) {
            ignoreStale(false) {
                val btn =
                    Device.ui.findObjects(zeta().desc(LABEL_SAVE)).lastOrNull { it.isEnabled }
                        ?: return@ignoreStale false
                btn.tap(what)
                true
            }
        }
    }

    private fun endpointEditorVisible(): Boolean =
        Device.ui.hasObject(zeta().text(LABEL_EDIT_EP_TITLE)) ||
            Device.ui.hasObject(zeta().text(LABEL_BASE_URL)) ||
            Device.ui.hasObject(zeta().text(LABEL_MODEL)) ||
            Device.ui.hasObject(zeta().text(LABEL_TEST)) ||
            Device.ui.hasObject(zeta().text(LABEL_DELETE_ENDPOINT))

    private fun fastGuiMainPageVisible(): Boolean =
        Device.ui.hasObject(zeta().text(LABEL_ENABLE)) ||
            Device.ui.hasObject(zeta().text(LABEL_MAX_TURNS)) ||
            Device.ui.hasObject(zeta().text(LABEL_ENDPOINTS_GROUP)) ||
            Device.ui.hasObject(zeta().text(LABEL_ADD_ENDPOINT))

    private fun waitEndpointEditorClosed(what: String, timeoutMs: Long = UI_MS) {
        waitUntil(what, timeoutMs) { !endpointEditorVisible() }
    }

    private fun waitBadgeOnRow(rowTitle: String, badgeText: String = LABEL_CURRENT) {
        scrollToText(rowTitle)
        waitUntil("「$badgeText」徽章位于「$rowTitle」行", UI_MS) {
            ignoreStale(false) {
                val row = findTextInPage(rowTitle) ?: return@ignoreStale false
                val badge = findTextInPage(badgeText) ?: return@ignoreStale false
                abs(row.visibleBounds.centerY() - badge.visibleBounds.centerY()) < 180
            }
        }
    }

    private fun audioFocus(): String =
        Device.sh("cmd appops get --user 0 $SETTINGS_APP TAKE_AUDIO_FOCUS").trim()

    private fun audioFocusIgnored(): Boolean = "TAKE_AUDIO_FOCUS: ignore" in audioFocus()

    private fun stopKey(): UiObject2? =
        ignoreStale(null) {
            Device.ui.findObject(zeta().desc(LABEL_STOP))?.takeIf { node ->
                generateSequence(node) { it.parent }.take(3).any { it.isClickable && it.isEnabled }
            }
        }

    private class MockServer(
        val port: Int,
        val baseDir: String,
        val pidFile: String,
        val eventsFile: String,
    ) {
        fun url(route: String): String = "http://127.0.0.1:$port/$route/v1"

        fun events(): List<JSONObject> =
            RemoteHost.run("cat ${Device.q(eventsFile)} 2>/dev/null || true")
                .out
                .lines()
                .filter { it.startsWith("{") }
                .map(::JSONObject)
    }

    private fun backupRemoteFastGuiSettings(): String {
        val base = "${RemoteHost.home}/.cache/zeta-dev/mock-fastgui"
        val cfgDir = "${RemoteHost.home}/.config/zeta-dev"
        val settingsPath = "$cfgDir/settings.json"
        val keysDir = "$cfgDir/fastgui-keys"
        val backupSettings = "$base/settings.json.bak"
        val hadSettings = "$base/settings.json.had"
        val backupKeys = "$base/fastgui-keys.bak"
        val hadKeys = "$base/fastgui-keys.had"
        RemoteHost.sh(
            """
            mkdir -p ${Device.q(base)}
            rm -rf ${Device.q(backupSettings)} ${Device.q(hadSettings)} ${Device.q(backupKeys)} ${Device.q(hadKeys)}
            if [ -f ${Device.q(settingsPath)} ]; then
              cp -p ${Device.q(settingsPath)} ${Device.q(backupSettings)}
              printf '1\n' > ${Device.q(hadSettings)}
            fi
            if [ -d ${Device.q(keysDir)} ]; then
              cp -a ${Device.q(keysDir)} ${Device.q(backupKeys)}
              printf '1\n' > ${Device.q(hadKeys)}
            fi
            """
                .trimIndent(),
        )
        return base
    }

    private fun startMockOpenAiServer(baseDir: String): MockServer {
        val scriptPath = "$baseDir/server.py"
        val portFile = "$baseDir/port"
        val pidFile = "$baseDir/pid"
        val eventsFile = "$baseDir/events.jsonl"
        val serverPy =
            """
            import json, os, sys, threading, time
            from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

            events_path = sys.argv[3]
            log_lock = threading.Lock()

            def record(entry):
                with log_lock:
                    with open(events_path, "a", encoding="utf-8") as f:
                        f.write(json.dumps(entry, ensure_ascii=False) + "\n")

            def extract_text(content):
                if isinstance(content, str):
                    return content
                if isinstance(content, list):
                    parts = []
                    for item in content:
                        if isinstance(item, dict) and item.get("type") == "text":
                            parts.append(str(item.get("text") or ""))
                    return "\n".join(parts)
                return ""

            def make_tool_call(call_id, name, args):
                return {
                    "id": call_id,
                    "type": "function",
                    "function": {
                        "name": name,
                        "arguments": json.dumps(args, ensure_ascii=False),
                    },
                }

            class Handler(BaseHTTPRequestHandler):
                protocol_version = "HTTP/1.1"

                def log_message(self, format, *args):
                    pass

                def send_json(self, code, payload):
                    body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
                    self.send_response(code)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)

                def do_POST(self):
                    length = int(self.headers.get("Content-Length", "0"))
                    raw = self.rfile.read(length).decode("utf-8", "replace")
                    req = json.loads(raw) if raw else {}
                    auth = self.headers.get("Authorization", "")
                    token = auth[7:].strip() if auth.lower().startswith("bearer ") else ""
                    msgs = req.get("messages") or []
                    system_text = "\n".join(extract_text(m.get("content")) for m in msgs if m.get("role") == "system")
                    user_text = "\n".join(extract_text(m.get("content")) for m in msgs if m.get("role") == "user")
                    tool_done = sum(1 for m in msgs if m.get("role") == "tool")
                    route = self.path.strip("/").split("/")[0] if self.path.strip("/") else ""
                    model = str(req.get("model") or "")
                    effort = str(req.get("reasoning_effort") or "")

                    if route == "fail-auth":
                        record({
                            "route": route,
                            "kind": "fail_auth",
                            "model": model,
                            "effort": effort,
                            "has_auth": bool(token),
                            "ts": time.time(),
                        })
                        self.send_json(401, {
                            "error": {
                                "code": "invalid_api_key",
                                "message": f"rejected test token {token or 'missing'} on mock endpoint",
                            },
                        })
                        return

                    if not req.get("tools") and ("Reply with OK only." in system_text or user_text.strip() == "ping"):
                        record({
                            "route": route,
                            "kind": "probe",
                            "model": model,
                            "effort": effort,
                            "has_auth": bool(token),
                            "ts": time.time(),
                        })
                        self.send_json(200, {
                            "id": "chatcmpl-probe",
                            "choices": [{
                                "index": 0,
                                "message": {"role": "assistant", "content": "OK"},
                                "finish_reason": "stop",
                            }],
                        })
                        return

                    scenario = "unknown"
                    if "FASTGUI_COMPLETE" in user_text:
                        scenario = "complete"
                    elif "FASTGUI_CANCEL" in user_text:
                        scenario = "cancel"
                    elif "FASTGUI_HEALTH" in user_text:
                        scenario = "health"

                    record({
                        "route": route,
                        "kind": "chat",
                        "scenario": scenario,
                        "tool_done": tool_done,
                        "model": model,
                        "effort": effort,
                        "has_auth": bool(token),
                        "ts": time.time(),
                    })

                    if scenario == "complete":
                        if tool_done == 0:
                            tc = make_tool_call("tc-c-1", "open_app", {"app": "com.android.settings", "display": "background"})
                            self.send_json(200, {"id": "cmpl-c-1", "choices": [{"index": 0, "message": {"role": "assistant", "content": "", "tool_calls": [tc]}, "finish_reason": "tool_calls"}]})
                            return
                        if tool_done == 1:
                            tc = make_tool_call("tc-c-2", "wait", {"duration_ms": 12000})
                            self.send_json(200, {"id": "cmpl-c-2", "choices": [{"index": 0, "message": {"role": "assistant", "content": "", "tool_calls": [tc]}, "finish_reason": "tool_calls"}]})
                            return
                        if tool_done == 2:
                            tc = make_tool_call("tc-c-3", "screen", {"observe_mode": "tree"})
                            self.send_json(200, {"id": "cmpl-c-3", "choices": [{"index": 0, "message": {"role": "assistant", "content": "", "tool_calls": [tc]}, "finish_reason": "tool_calls"}]})
                            return
                        if tool_done == 3:
                            tc = make_tool_call("tc-c-4", "tap", {"x": 500, "y": 650, "coordinate_space": "normalized"})
                            self.send_json(200, {"id": "cmpl-c-4", "choices": [{"index": 0, "message": {"role": "assistant", "content": "", "tool_calls": [tc]}, "finish_reason": "tool_calls"}]})
                            return
                        self.send_json(200, {
                            "id": "cmpl-c-done",
                            "choices": [{
                                "index": 0,
                                "message": {"role": "assistant", "content": "FASTGUI_DONE_SUMMARY: 后台虚拟屏已打开系统设置并完成读屏与点按。"},
                                "finish_reason": "stop",
                            }],
                        })
                        return

                    if scenario == "cancel":
                        if tool_done == 0:
                            tc = make_tool_call("tc-x-1", "open_app", {"app": "com.android.settings", "display": "background"})
                            self.send_json(200, {"id": "cmpl-x-1", "choices": [{"index": 0, "message": {"role": "assistant", "content": "", "tool_calls": [tc]}, "finish_reason": "tool_calls"}]})
                            return
                        if tool_done == 1:
                            tc = make_tool_call("tc-x-2", "wait", {"duration_ms": 25000})
                            self.send_json(200, {"id": "cmpl-x-2", "choices": [{"index": 0, "message": {"role": "assistant", "content": "", "tool_calls": [tc]}, "finish_reason": "tool_calls"}]})
                            return
                        self.send_json(200, {
                            "id": "cmpl-x-unexpected",
                            "choices": [{
                                "index": 0,
                                "message": {"role": "assistant", "content": "UNEXPECTED_AFTER_CANCEL"},
                                "finish_reason": "stop",
                            }],
                        })
                        return

                    if scenario == "health":
                        if tool_done == 0:
                            tc = make_tool_call("tc-h-1", "screen", {"observe_mode": "tree"})
                            self.send_json(200, {"id": "cmpl-h-1", "choices": [{"index": 0, "message": {"role": "assistant", "content": "", "tool_calls": [tc]}, "finish_reason": "tool_calls"}]})
                            return
                        self.send_json(200, {
                            "id": "cmpl-h-done",
                            "choices": [{
                                "index": 0,
                                "message": {"role": "assistant", "content": "FASTGUI_HEALTH_OK"},
                                "finish_reason": "stop",
                            }],
                        })
                        return

                    self.send_json(200, {
                        "id": "cmpl-fallback",
                        "choices": [{
                            "index": 0,
                            "message": {"role": "assistant", "content": "OK"},
                            "finish_reason": "stop",
                        }],
                    })

            srv = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
            port = srv.server_address[1]
            with open(sys.argv[2], "w", encoding="utf-8") as f:
                f.write(str(os.getpid()))
            tmp_port = sys.argv[1] + ".tmp"
            with open(tmp_port, "w", encoding="utf-8") as f:
                f.write(str(port))
            os.replace(tmp_port, sys.argv[1])
            srv.serve_forever()
            """
                .trimIndent()
        RemoteHost.writeFile(scriptPath, serverPy.toByteArray())
        RemoteHost.sh(
            """
            rm -f ${Device.q(portFile)} ${Device.q("$portFile.tmp")} ${Device.q(pidFile)} ${Device.q(eventsFile)}
            nohup python3 ${Device.q(scriptPath)} ${Device.q(portFile)} ${Device.q(pidFile)} ${Device.q(eventsFile)} >/dev/null 2>&1 &
            echo $! > ${Device.q(pidFile)}
            for i in $(seq 1 50); do
              [ -s ${Device.q(portFile)} ] && break
              sleep 0.1
            done
            test -s ${Device.q(portFile)}
            """
                .trimIndent(),
        )
        val port = RemoteHost.sh("cat ${Device.q(portFile)}").trim().toInt()
        return MockServer(
            port = port,
            baseDir = baseDir,
            pidFile = pidFile,
            eventsFile = eventsFile,
        )
    }

    private fun stopMockAndRestoreRemote(mock: MockServer?, backupBase: String) {
        if (!RemoteHost.configured) return
        val cfgDir = "${RemoteHost.home}/.config/zeta-dev"
        val settingsPath = "$cfgDir/settings.json"
        val keysDir = "$cfgDir/fastgui-keys"
        val backupSettings = "$backupBase/settings.json.bak"
        val hadSettings = "$backupBase/settings.json.had"
        val backupKeys = "$backupBase/fastgui-keys.bak"
        val hadKeys = "$backupBase/fastgui-keys.had"
        val pidFile = mock?.pidFile ?: "$backupBase/pid"
        val killCmd =
            """
            if [ -f ${Device.q(pidFile)} ]; then
              pid=${'$'}(cat ${Device.q(pidFile)})
              if [ -n "${'$'}pid" ]; then
                kill "${'$'}pid" 2>/dev/null || true
                for i in 1 2 3 4 5; do
                  kill -0 "${'$'}pid" 2>/dev/null || break
                  sleep 0.1
                done
                kill -9 "${'$'}pid" 2>/dev/null || true
              fi
            fi
            """
                .trimIndent()
        RemoteHost.run(
            """
            $killCmd
            if [ -f ${Device.q(hadSettings)} ] && [ -f ${Device.q(backupSettings)} ]; then
              mkdir -p ${Device.q(cfgDir)}
              mv -f ${Device.q(backupSettings)} ${Device.q(settingsPath)}
            else
              rm -f ${Device.q(settingsPath)}
            fi
            rm -rf ${Device.q(keysDir)}
            if [ -f ${Device.q(hadKeys)} ] && [ -d ${Device.q(backupKeys)} ]; then
              mkdir -p ${Device.q(cfgDir)}
              mv -f ${Device.q(backupKeys)} ${Device.q(keysDir)}
            fi
            rm -rf ${Device.q(backupBase)}
            true
            """
                .trimIndent(),
        )
    }

    private fun resetFastGuiViaUi(): Boolean {
        return try {
            Zeta.launch(EXTRA_SETTINGS_HOST to RemoteHost.DEFAULT_ID)
            openFastGuiSettings(timeoutMs = 8_000)
            // 先滚动至端点配置分组并逐个扫描删除残留测试端点，避免视口外漏删；再关闭总开关与清空最大执行轮数
            within("滚动至端点配置分组", 5_000) {
                Device.ui.hasObject(zeta().text(LABEL_ENDPOINTS_GROUP)) ||
                    run {
                        topScrollable()?.scroll(Direction.DOWN, 0.7f)
                        Device.ui.hasObject(zeta().text(LABEL_ENDPOINTS_GROUP))
                    }
            }
            for (epName in listOf(EP_A_NAME, EP_B_NAME, EP_B_RENAMED)) {
                val editBtn = findDescInTopListOrNull("编辑 $epName") ?: continue
                editBtn.tap("编辑 $epName")
                waitUntil("进入编辑页清理 $epName", 8_000) {
                    Device.ui.hasObject(zeta().text(LABEL_BASE_URL))
                }
                scrollToText(LABEL_DELETE_ENDPOINT, 8_000).tap(LABEL_DELETE_ENDPOINT)
                waitFor("确认删除", 8_000) { Device.ui.findObject(zeta().text(LABEL_DELETE)) }
                    .tap(LABEL_DELETE)
                waitEndpointEditorClosed("删除 $epName 后返回 FastGUI 主设置页", 8_000)
                waitUntil("主设置页已移除 $epName", 8_000) {
                    !Device.ui.hasObject(zeta().text(epName))
                }
            }
            val sw =
                scrollToNode("启用手机快速操作开关", 8_000) { list ->
                    list?.findObject(By.checkable(true).hasDescendant(By.text(LABEL_ENABLE)))
                        ?: Device.ui.findObject(
                            zeta().checkable(true).hasDescendant(zeta().text(LABEL_ENABLE)),
                        )
                }
            if (sw.isChecked) sw.tap("关闭手机快速操作")
            val maxTurns = findFieldBelow(LABEL_MAX_TURNS, TAG_MAX_TURNS_FIELD)
            val currentMaxTurns = maxTurns.text.orEmpty().trim()
            if (currentMaxTurns.isNotEmpty() && currentMaxTurns.all { it.isDigit() }) {
                maxTurns.text = ""
            }
            val saveBtn = Device.ui.findObjects(zeta().desc(LABEL_SAVE)).lastOrNull { it.isEnabled }
            if (saveBtn != null) {
                saveBtn.tap("保存重置")
                waitUntil("返回主机设置页并恢复已关闭", 8_000) {
                    !fastGuiMainPageVisible() &&
                        Device.ui.hasObject(zeta().text(LABEL_ENTRY)) &&
                        Device.ui.hasObject(zeta().text(LABEL_OFF))
                }
            }
            true
        } catch (_: Throwable) {
            false
        }
    }

    private fun openFastGuiSettings(timeoutMs: Long = UI_MS) {
        val entry =
            scrollToNode("「$LABEL_ENTRY」入口", timeoutMs) { list ->
                findByTagIn(list, TAG_ENTRY)
                    ?: list?.findObject(By.text(LABEL_ENTRY))
                    ?: Device.ui.findObject(zeta().text(LABEL_ENTRY))
            }
        entry.tap(LABEL_ENTRY)
        waitUntil("进入手机快速操作主设置页", timeoutMs) {
            Device.ui.hasObject(zeta().text(LABEL_ENABLE))
        }
    }

    private fun fastGuiCallStep(task: String): JSONObject =
        JSONObject()
            .put(
                "mcpCall",
                JSONObject()
                    .put("toolName", "run_gui_task")
                    .put("arguments", JSONObject().put("task", task).put("display", "auto"))
                    .put("emitToolCall", true),
            )

    /** 链路 1：多端点主机设置页闭环 + 实拍初始/已配双态截图。 */
    private fun runSettingsMultiEndpointLifecycle(mock: MockServer) {
        Zeta.launch(EXTRA_SETTINGS_HOST to RemoteHost.DEFAULT_ID)
        openFastGuiSettings()
        waitUntil("初始设置页显示空端点提示", UI_MS) {
            Device.ui.hasObject(zeta().text(LABEL_ENDPOINTS_EMPTY))
        }
        Device.artifactScreenshot("FastGUITest-settings-initial.png")

        // 1. 新增第 1 套端点（先指向失败脱敏路由验证测试连接失败脱敏，再改正常路由验证测试成功并保存）
        scrollToNode("添加端点配置", UI_MS) { list ->
                findByTagOrText(list, TAG_ADD_ENDPOINT, LABEL_ADD_ENDPOINT)
            }
            .tap(LABEL_ADD_ENDPOINT)
        waitUntil("进入新增端点配置页", UI_MS) { Device.ui.hasObject(zeta().text(LABEL_BASE_URL)) }

        setFieldText(LABEL_EP_NAME, TAG_NAME_FIELD, EP_A_NAME)
        setFieldText(LABEL_BASE_URL, TAG_BASE_URL_FIELD, mock.url("fail-auth"))
        setFieldText(LABEL_API_KEY, TAG_API_KEY_FIELD, MOCK_TOKEN_A, isPassword = true)
        setFieldText(LABEL_MODEL, TAG_MODEL_FIELD, EP_A_MODEL)

        // 思考强度下拉排除协议不接受的 "max"（最高），并选择「低」
        scrollToNode("思考强度下拉", UI_MS) { list ->
                findByTagOrText(list, TAG_EFFORT_DROPDOWN, LABEL_EFFORT)
            }
            .tap(LABEL_EFFORT)
        val lowOption =
            waitFor("思考强度下拉项「低」", UI_MS) { Device.ui.findObject(zeta().text(LABEL_EFFORT_LOW)) }
        assertFalse(
            "FastGUI 思考强度下拉不得包含协议不接受的「最高」(max)",
            Device.ui.hasObject(zeta().text(LABEL_EFFORT_MAX)),
        )
        lowOption.tap("选择思考强度低")
        waitUntil("思考强度下拉菜单收起并选中「$LABEL_EFFORT_LOW」", 5_000) {
            !Device.ui.hasObject(zeta().text("高")) &&
                !Device.ui.hasObject(zeta().text("中")) &&
                Device.ui.hasObject(zeta().text(LABEL_EFFORT_LOW))
        }

        // 测试连接失败脱敏校验：含状态码中文说明与 JSON 错误码，绝不泄露假密钥原文
        scrollToNode("测试连接按钮", UI_MS) { list ->
                findByTagOrText(list, TAG_TEST_BUTTON, LABEL_TEST)
            }
            .tap(LABEL_TEST)
        val failText =
            waitTestOutcomeText("测试连接失败脱敏提示") { list ->
                list?.findObject(By.textContains(PREFIX_TEST_FAILED))
                    ?: findTextContainsInPage(PREFIX_TEST_FAILED)
            }
        assertTrue(
            "失败反馈应含 HTTP 401 与脱敏错误码：$failText",
            failText.contains("HTTP 401") &&
                failText.contains("鉴权失败") &&
                failText.contains("invalid_api_key"),
        )
        assertFalse("失败反馈绝不能泄露原始 API Key：$failText", failText.contains(MOCK_TOKEN_A))
        assertTrue(
            "失败探针应已携带密码框填入的 Authorization 请求头",
            mock.events().any { it.optString("route") == "fail-auth" && it.optBoolean("has_auth") },
        )

        // 改回正常端点 A 地址：旧测试结果应自动清空，重新测试连接成功
        setFieldText(LABEL_BASE_URL, TAG_BASE_URL_FIELD, mock.url("primary"))
        waitUntil("修改字段后旧测试失败横幅清除", 5_000) {
            !Device.ui.hasObject(zeta().textContains(PREFIX_TEST_FAILED))
        }
        scrollToText(LABEL_TEST).tap(LABEL_TEST)
        waitTestOutcomeText("测试连接成功") { list ->
            list?.findObject(By.text(LABEL_TEST_OK)) ?: findTextInPage(LABEL_TEST_OK)
        }

        tapTopSave("保存端点甲")
        waitEndpointEditorClosed("保存端点甲后关闭编辑子页")
        waitUntil("主设置页展示自动激活的端点甲", UI_MS) { Device.ui.hasObject(zeta().text(EP_A_NAME)) }
        waitBadgeOnRow(EP_A_NAME)

        // 2. 新增第 2 套厂商中立端点配置（端点乙，思考强度跟随默认）
        scrollToText(LABEL_ADD_ENDPOINT).tap(LABEL_ADD_ENDPOINT)
        waitUntil("进入新增端点乙编辑页", UI_MS) { Device.ui.hasObject(zeta().text(LABEL_BASE_URL)) }
        setFieldText(LABEL_EP_NAME, TAG_NAME_FIELD, EP_B_NAME)
        setFieldText(LABEL_BASE_URL, TAG_BASE_URL_FIELD, mock.url("backup"))
        setFieldText(LABEL_API_KEY, TAG_API_KEY_FIELD, MOCK_TOKEN_B, isPassword = true)
        setFieldText(LABEL_MODEL, TAG_MODEL_FIELD, EP_B_MODEL)
        scrollToText(LABEL_TEST).tap(LABEL_TEST)
        waitTestOutcomeText("端点乙测试连接成功") { list ->
            list?.findObject(By.text(LABEL_TEST_OK)) ?: findTextInPage(LABEL_TEST_OK)
        }
        tapTopSave("保存端点乙")
        waitEndpointEditorClosed("保存端点乙后关闭编辑子页")
        waitUntil("保存端点乙后列表同时展示两套端点", UI_MS) {
            Device.ui.hasObject(zeta().text(EP_A_NAME)) &&
                Device.ui.hasObject(zeta().text(EP_B_NAME))
        }
        waitBadgeOnRow(EP_A_NAME)

        // 3. 开启总开关并设置 MaxTurns = 12，实拍已配双态截图并保存回主机设置页核对单行摘要
        val enableSwitch =
            scrollToNode("启用手机快速操作总开关", UI_MS) { list ->
                list?.findObject(By.checkable(true).hasDescendant(By.text(LABEL_ENABLE)))
                    ?: Device.ui.findObject(
                        zeta().checkable(true).hasDescendant(zeta().text(LABEL_ENABLE)),
                    )
            }
        if (!enableSwitch.isChecked) {
            enableSwitch.tap("开启总开关")
        }
        setFieldText(LABEL_MAX_TURNS, TAG_MAX_TURNS_FIELD, TEST_MAX_TURNS)
        Device.artifactScreenshot("FastGUITest-settings-configured.png")

        tapTopSave("保存总开关与 MaxTurns")
        waitUntil("返回主机设置页并显示「已开启 · 端点甲」摘要", UI_MS) {
            !fastGuiMainPageVisible() && Device.ui.hasObject(zeta().text("已开启 · $EP_A_NAME"))
        }

        // 4. 重进子页验证持久化回显，一键切换激活端点至「端点乙」
        openFastGuiSettings()
        waitUntil("最大执行轮数持久化回显为 $TEST_MAX_TURNS", UI_MS) {
            ignoreStale(false) {
                findFieldBelow(LABEL_MAX_TURNS, TAG_MAX_TURNS_FIELD).text.orEmpty() ==
                    TEST_MAX_TURNS
            }
        }
        scrollToText(EP_B_NAME).tap("一键切换至端点乙")
        waitBadgeOnRow(EP_B_NAME)

        // 5. 编辑当前激活端点（改名保存）并删除，验证清空激活态不静默切源
        scrollToDesc("编辑 $EP_B_NAME").tap("编辑端点乙")
        waitUntil("进入编辑端点乙页面", UI_MS) { Device.ui.hasObject(zeta().text(LABEL_EDIT_EP_TITLE)) }
        setFieldText(LABEL_EP_NAME, TAG_NAME_FIELD, EP_B_RENAMED)
        tapTopSave("保存重命名后的端点乙")
        waitEndpointEditorClosed("保存重命名后关闭编辑子页")
        waitUntil("列表更新为重命名后的激活端点", UI_MS) { Device.ui.hasObject(zeta().text(EP_B_RENAMED)) }
        waitBadgeOnRow(EP_B_RENAMED)

        scrollToDesc("编辑 $EP_B_RENAMED").tap("重新进入编辑端点乙以删除")
        waitUntil("进入编辑端点乙删除流程", UI_MS) { Device.ui.hasObject(zeta().text(LABEL_EDIT_EP_TITLE)) }
        scrollToNode("删除端点配置按钮", UI_MS) { list ->
                findByTagOrText(list, TAG_DELETE_BUTTON, LABEL_DELETE_ENDPOINT)
            }
            .tap(LABEL_DELETE_ENDPOINT)
        waitUntil("弹出激活端点删除二次确认（说明清空激活态不静默切源）", UI_MS) {
            Device.ui.hasObject(zeta().text(LABEL_DELETE_ACTIVE_SUMMARY))
        }
        waitFor("确认删除按钮", UI_MS) { Device.ui.findObject(zeta().text(LABEL_DELETE)) }.tap("确认删除激活端点")

        waitEndpointEditorClosed("删除激活端点后关闭编辑子页")
        waitUntil("删除激活端点后返回列表且清空激活态", UI_MS) {
            Device.ui.hasObject(zeta().text(EP_A_NAME)) &&
                !Device.ui.hasObject(zeta().text(EP_B_RENAMED)) &&
                !Device.ui.hasObject(zeta().text(LABEL_CURRENT)) &&
                Device.ui.hasObject(zeta().textContains("尚未选择完整的激活端点"))
        }

        // 6. 重新激活端点甲供链路 2 使用，并核对远端密钥隔离落盘
        scrollToText(EP_A_NAME).tap("重新激活端点甲")
        waitBadgeOnRow(EP_A_NAME)
        waitUntil("重新激活后未配置警告消失", UI_MS) {
            !Device.ui.hasObject(zeta().textContains("尚未选择完整的激活端点"))
        }
        Device.back()
        waitUntil("返回主机设置页并显示「已开启 · 端点甲」", UI_MS) {
            !fastGuiMainPageVisible() && Device.ui.hasObject(zeta().text("已开启 · $EP_A_NAME"))
        }

        // 核对远端 settings.json 零密钥泄露且仅存 1 份 0600 密钥文件（端点乙密钥已随删除清理）
        val settingsRaw =
            RemoteHost.sh("cat ${Device.q("${RemoteHost.home}/.config/zeta-dev/settings.json")}")
        assertFalse("settings.json 绝不能包含端点甲密钥", settingsRaw.contains(MOCK_TOKEN_A))
        assertFalse("settings.json 绝不能包含端点乙密钥", settingsRaw.contains(MOCK_TOKEN_B))
        val keyFiles =
            RemoteHost.sh(
                    "find ${Device.q("${RemoteHost.home}/.config/zeta-dev/fastgui-keys")} -maxdepth 1 -type f -printf '%m %f\\n' 2>/dev/null || true",
                )
                .lines()
                .filter { it.isNotBlank() }
        assertEquals("删除端点乙后 fastgui-keys 应仅剩端点甲 1 份密钥文件：$keyFiles", 1, keyFiles.size)
        assertTrue("端点密钥文件权限必须为 600：$keyFiles", keyFiles.single().startsWith("600 "))
    }

    /** 链路 2 ①：真实后台虚拟屏 `run_gui_task` + 工具卡片 + 实时胶囊子步 + 纯文本汇总 + 释屏。 */
    private fun runBackgroundGuiTaskFlow(mock: MockServer, log: FakeLog) {
        Zeta.send("fastgui-run-complete")

        // 等待进入第 2 步 wait(12s) 观测窗口：先在主屏核对工具卡片与后台虚拟屏，再展开 SideMini 核对胶囊实时子步文字并收起
        waitUntil("后台胶囊挂出且 mock 已下发 wait(12s) 观测步骤", 30_000) {
            Zeta.hasWindow("ZetaCapsule") &&
                mock.events().any {
                    it.optString("scenario") == "complete" && it.optInt("tool_done") == 1
                }
        }
        assertTrue("后台任务执行期间 Zeta 应保留在主屏前台（不得抢主屏）", Zeta.resumed())
        val bgDisplays = Zeta.displaysWith("$SETTINGS_APP/")
        assertTrue(
            "系统设置必须运行在真实后台虚拟屏而非主屏：开在屏 $bgDisplays",
            bgDisplays.isNotEmpty() && 0 !in bgDisplays,
        )
        waitUntil("对话内实时卡片呈现「手机 · 快速操作」标题且不裸露 run_gui_task", 10_000) {
            Device.ui.hasObject(zeta().textContains("手机 · 快速操作")) &&
                !Device.ui.hasObject(zeta().textContains("run_gui_task"))
        }
        verifyCapsuleLiveStepAndCollapse(
            expectedStep = "等待 12 秒",
            screenshotName = "FastGUITest-live-running.png",
        )

        // 等待整轮任务完成并校验纯文本回交、卡片展示与自动释屏
        val turn1 = log.awaitResult(1, TURN_MS)
        assertFalse(
            "run_gui_task 正常轮不应出错：$turn1",
            turn1.getJSONObject("payload").optBoolean("is_error"),
        )
        val rawToolFrames = log.lines("tool_result")
        assertTrue("未记录到 emitToolCall 产出的 tool_result 帧", rawToolFrames.isNotEmpty())
        val firstToolFrame = rawToolFrames.first()
        val toolImages = firstToolFrame.optJSONObject("payload")?.optJSONArray("images")
        assertFalse(
            "run_gui_task 回交契约严禁携带图片块：$firstToolFrame",
            firstToolFrame.toString().contains("\"type\":\"image\"") ||
                (toolImages != null && toolImages.length() > 0),
        )
        val toolRes = log.toolResults().first()
        assertFalse("run_gui_task 工具结果不应出错：$toolRes", toolRes.error)
        assertTrue(
            "run_gui_task 应返回完整纯文本结构化摘要：$toolRes",
            toolRes.text.contains("status: completed") &&
                toolRes.text.contains("endpoint: $EP_A_NAME") &&
                toolRes.text.contains("released_gui: true") &&
                toolRes.text.contains(DONE_SUMMARY_MARKER),
        )

        waitUntil("对话内呈现任务完成后的助手纯文本汇总", UI_MS) {
            Device.ui.hasObject(zeta().textContains(ASSISTANT_DONE_TEXT))
        }
        // 单步工作组在聊天时间轴直接呈现独立 `run_gui_task` 工具卡片，校验标题与展开纯文本详情
        val cardRow =
            waitFor("独立 run_gui_task 工具卡片", UI_MS) {
                Device.ui.findObject(zeta().textContains("手机 · 快速操作 · $TASK_COMPLETE"))
            }
        assertFalse(
            "聊天页工具卡片不应出现裸 \"run_gui_task\"",
            Device.ui.hasObject(zeta().textContains("run_gui_task")),
        )
        cardRow.tap("展开 run_gui_task 工具卡片详情")
        waitUntil("工具卡片详情呈现纯文本汇总内容", UI_MS) {
            if (
                Device.ui.hasObject(zeta().textContains(DONE_SUMMARY_MARKER)) ||
                    Device.ui.hasObject(zeta().textContains("status: completed"))
            ) {
                return@waitUntil true
            }
            ignoreStale(false) {
                Device.ui.findObject(zeta().scrollable(true))?.scroll(Direction.DOWN, 0.5f) ?: false
            }
            Device.ui.hasObject(zeta().textContains(DONE_SUMMARY_MARKER)) ||
                Device.ui.hasObject(zeta().textContains("status: completed"))
        }
        // 收起工具卡片详情，避免后续轮次聊天页底层展开态干扰视图
        ignoreStale(false) {
            Device.ui
                .findObject(zeta().textContains("手机 · 快速操作 · $TASK_COMPLETE"))
                ?.tap("收起 run_gui_task 工具卡片详情")
            true
        }

        // 后台虚拟屏自动释屏：胶囊收起、后台应用进入 STOPPED、音频焦点归还
        waitUntil("任务完成后悬浮胶囊自动收起", UI_MS) { !Zeta.hasWindow("ZetaCapsule") }
        waitUntil("任务完成后后台虚拟屏休眠释屏（系统设置 STOPPED）", UI_MS) {
            Zeta.activityState("$SETTINGS_APP/") == "STOPPED"
        }
        waitUntil("任务完成后音频焦点归还", UI_MS, seen = ::audioFocus) { !audioFocusIgnored() }

        val completeEvents =
            mock.events().filter {
                it.optString("kind") == "chat" && it.optString("scenario") == "complete"
            }
        assertTrue(
            "Mock 端点应收到完整多步对话请求（含 model=$EP_A_MODEL、effort=low 与鉴权头）：$completeEvents",
            completeEvents.size >= 5 &&
                completeEvents.all {
                    it.optString("route") == "primary" &&
                        it.optString("model") == EP_A_MODEL &&
                        it.optString("effort") == "low" &&
                        it.optBoolean("has_auth")
                },
        )
    }

    /** 链路 2 ②：中途取消穿透 + 零泄漏 `bridgedInFlight`/`phoneInFlight` + 兜底 `release_gui` 收尾 + 活体健康复验。 */
    private fun runCancelPenetrationFlow(mock: MockServer, log: FakeLog) {
        val diagSinceMs = System.currentTimeMillis()
        val diagSinceSec = Device.sh("date +%s").trim().toLongOrNull() ?: (diagSinceMs / 1000L)
        Zeta.send("fastgui-run-cancel")

        // 等到 mock 下发 25s 阻塞 wait，再展开 SideMini 确证手机侧 PhoneTools.waitFor(25s) 已真正阻塞后收起
        waitUntil("后台胶囊挂出且 mock 已下发 wait(25s) 阻塞步骤", 30_000) {
            Zeta.hasWindow("ZetaCapsule") &&
                mock.events().any {
                    it.optString("scenario") == "cancel" && it.optInt("tool_done") == 1
                }
        }
        verifyCapsuleLiveStepAndCollapse(expectedStep = "等待 25 秒")
        val cancelBgDisplays = Zeta.displaysWith("$SETTINGS_APP/")
        assertTrue(
            "取消测试前系统设置仍须运行在后台虚拟屏：开在屏 $cancelBgDisplays",
            cancelBgDisplays.isNotEmpty() && 0 !in cancelBgDisplays,
        )
        assertTrue("取消测试前 Zeta 应留在主屏前台", Zeta.resumed())

        val cancelStartedAt = SystemClock.uptimeMillis()
        waitFor("聊天页底栏停止按钮", 10_000) { stopKey() }.tap("停止")

        // 必须在远短于 25 秒阻塞时长内完成取消穿透并收尾
        val cancelTurn = log.awaitResult(2, 15_000)
        val cancelElapsedMs = SystemClock.uptimeMillis() - cancelStartedAt
        assertTrue(
            "中途取消应在远短于 25s 阻塞时长内穿透中断（实际耗时 ${cancelElapsedMs}ms）",
            cancelElapsedMs < 15_000L,
        )
        val cancelPayload = cancelTurn.getJSONObject("payload")
        assertEquals(
            "中途取消的 turn_result outcome 应为 cancelled：$cancelTurn",
            "cancelled",
            cancelPayload.optString("outcome"),
        )
        assertFalse(
            "取消后不应继续输出后续剧本正文",
            log.assistantText().contains(CANCEL_UNEXPECTED_TEXT),
        )

        // 兜底 release_gui 正常收尾
        waitUntil("中途取消后兜底 release_gui 收起悬浮胶囊", UI_MS) {
            !Zeta.hasWindow("ZetaCapsule")
        }
        waitUntil("中途取消后后台虚拟屏休眠释屏（系统设置 STOPPED）", UI_MS) {
            Zeta.activityState("$SETTINGS_APP/") == "STOPPED"
        }
        waitUntil("中途取消后音频焦点归还", UI_MS, seen = ::audioFocus) { !audioFocusIgnored() }

        // 回发回包与零泄漏核对：按时间戳过滤诊断日志并同步复核 logcat（防前序用例旧日志误报与压缩丢行）、远端模型未继续推进
        val newDiagEvents = diagEventsSinceMs(diagSinceMs).joinToString("\n")
        val newLogcat = diagLogcatSinceSec(diagSinceSec)
        assertFalse(
            "取消后 HubPhoneBridge 回发 phone.reply 不得失败（防 phoneInFlight 泄漏）：events=$newDiagEvents logcat=$newLogcat",
            newDiagEvents.contains("回送 phone.reply 失败") ||
                newDiagEvents.contains("手机工具调度失败") ||
                newLogcat.contains("回送 phone.reply 失败") ||
                newLogcat.contains("手机工具调度失败"),
        )
        val postCancelAdvance =
            mock.events().filter {
                it.optString("scenario") == "cancel" && it.optInt("tool_done") >= 2
            }
        assertTrue("取消穿透后 FastGUI 不得再推进下一轮模型请求：$postCancelAdvance", postCancelAdvance.isEmpty())

        // Turn 3：取消后同会话立即可再次执行 run_gui_task，验证 bridgedInFlight / phoneInFlight / 互斥槽位零泄漏
        Zeta.send("fastgui-post-cancel-health")
        val healthTurn = log.awaitResult(3, TURN_MS)
        assertFalse(
            "取消后的健康复验轮不应出错：$healthTurn",
            healthTurn.getJSONObject("payload").optBoolean("is_error"),
        )
        val healthResult = log.toolResults().last()
        assertFalse("取消后的 run_gui_task 复验不应出错：$healthResult", healthResult.error)
        assertTrue(
            "取消后的 run_gui_task 应立即可用并正常释屏：$healthResult",
            healthResult.text.contains("status: completed") &&
                healthResult.text.contains("FASTGUI_HEALTH_OK"),
        )
        waitUntil("健康复验结束后胶囊收起", UI_MS) { !Zeta.hasWindow("ZetaCapsule") }
        waitUntil("健康复验结束后助手回复到达", UI_MS) {
            Device.ui.hasObject(zeta().textContains(HEALTH_DONE_TEXT))
        }
        // Turn 3 完成后再复核一次 events.jsonl 以覆盖异步落盘窗口
        val settledDiagEvents = diagEventsSinceMs(diagSinceMs).joinToString("\n")
        assertFalse(
            "取消及健康复验窗口内 HubPhoneBridge 回发 phone.reply 不得失败：$settledDiagEvents",
            settledDiagEvents.contains("回送 phone.reply 失败") ||
                settledDiagEvents.contains("手机工具调度失败"),
        )
    }

    @Test
    fun settingsMultiEndpointAndBackgroundGuiTaskWithCancelWorkEndToEnd() {
        assertTrue("本测试需要远程测试主机夹具（请经 tools/devicetest 运行）", RemoteHost.configured)
        Device.run("am force-stop $SETTINGS_APP")
        val backupBase = backupRemoteFastGuiSettings()
        var mock: MockServer? = null
        var uiCleaned = false
        try {
            mock = startMockOpenAiServer(backupBase)
            // 链路 1：多端点主机设置页闭环 + 实拍初始/已配双态截图
            runSettingsMultiEndpointLifecycle(mock)

            // 切回空新对话准备链路 2
            Zeta.newChat()
            FakeAgy.play(
                turn(
                    "假 AGY · FastGUI 后台执行",
                    fastGuiCallStep(TASK_COMPLETE),
                    Step.text(ASSISTANT_DONE_TEXT),
                ),
                turn(
                    "假 AGY · FastGUI 中途取消",
                    fastGuiCallStep(TASK_CANCEL),
                    Step.text(CANCEL_UNEXPECTED_TEXT),
                ),
                turn(
                    "假 AGY · 取消后健康复验",
                    fastGuiCallStep(TASK_HEALTH),
                    Step.text(HEALTH_DONE_TEXT),
                ),
            )
            val log = FakeLog()

            // 链路 2 ①：多步后台虚拟屏 run_gui_task + 实时胶囊 + 纯文本汇总 + 释屏
            runBackgroundGuiTaskFlow(mock, log)
            // 链路 2 ②：中途取消穿透 + 零泄漏 + 兜底 release_gui 收尾
            runCancelPenetrationFlow(mock, log)

            uiCleaned = resetFastGuiViaUi()
        } finally {
            if (!uiCleaned) {
                uiCleaned = resetFastGuiViaUi()
            }
            stopMockAndRestoreRemote(mock, backupBase)
            Device.run("am force-stop $SETTINGS_APP")
            if (!uiCleaned) {
                Zeta.forceStop()
            }
        }
    }

    private companion object {
        const val EXTRA_SETTINGS_HOST = "com.dzshzx.zeta.extra.SETTINGS_HOST"
        const val EDIT_TEXT = "android.widget.EditText"
        const val TURN_MS = 45_000L
        const val UI_MS = 15_000L

        // 与 app 侧 FastGuiTestTags 保持一致的稳定语义标记
        const val TAG_ENTRY = "fastgui_entry"
        const val TAG_MAX_TURNS_FIELD = "fastgui_max_turns_field"
        const val TAG_ADD_ENDPOINT = "fastgui_add_endpoint"
        const val TAG_NAME_FIELD = "fastgui_endpoint_name"
        const val TAG_BASE_URL_FIELD = "fastgui_endpoint_base_url"
        const val TAG_API_KEY_FIELD = "fastgui_endpoint_api_key"
        const val TAG_MODEL_FIELD = "fastgui_endpoint_model"
        const val TAG_EFFORT_DROPDOWN = "fastgui_endpoint_effort"
        const val TAG_TEST_BUTTON = "fastgui_endpoint_test"
        const val TAG_DELETE_BUTTON = "fastgui_endpoint_delete"

        // 设置页中文词条（与 app/src/main/locales/zh-Hans.json 对齐）
        const val LABEL_ENTRY = "手机快速操作（FastGUI）"
        const val LABEL_OFF = "已关闭"
        const val LABEL_ENABLE = "启用手机快速操作"
        const val LABEL_MAX_TURNS = "最大执行轮数"
        const val LABEL_ENDPOINTS_GROUP = "端点配置"
        const val LABEL_ENDPOINTS_EMPTY = "尚未添加端点配置"
        const val LABEL_ADD_ENDPOINT = "添加端点配置"
        const val LABEL_EDIT_EP_TITLE = "编辑端点配置"
        const val LABEL_EP_NAME = "名称"
        const val LABEL_BASE_URL = "Base URL"
        const val LABEL_API_KEY = "API Key"
        const val LABEL_MODEL = "模型"
        const val LABEL_EFFORT = "思考强度"
        const val LABEL_EFFORT_LOW = "低"
        const val LABEL_EFFORT_MAX = "最高"
        const val LABEL_TEST = "测试连接"
        const val LABEL_TESTING = "正在测试连接…"
        const val LABEL_TEST_OK = "连接成功"
        const val PREFIX_TEST_FAILED = "测试失败："
        const val LABEL_DELETE_ENDPOINT = "删除端点配置"
        const val LABEL_DELETE_ACTIVE_SUMMARY = "该端点当前处于激活状态。删除后将清空激活端点，不会静默切换至其他端点。"
        const val LABEL_DELETE = "删除"
        const val LABEL_SAVE = "保存"
        const val LABEL_CURRENT = "当前"
        const val LABEL_STOP = "停止"

        // 100% 厂商中立本地测试数据（严禁包含任何真实生产密钥）
        const val EP_A_NAME = "端点甲"
        const val EP_A_MODEL = "vision-alpha"
        const val MOCK_TOKEN_A = "mock-token-alpha-42"

        const val EP_B_NAME = "端点乙"
        const val EP_B_RENAMED = "端点乙-已改"
        const val EP_B_MODEL = "vision-beta"
        const val MOCK_TOKEN_B = "mock-token-beta-99"

        const val TEST_MAX_TURNS = "12"

        // 链路 2 剧本标识（首行 <= 40 runes，避免卡片标题截断）
        const val TASK_COMPLETE = "FASTGUI_COMPLETE 后台打开设置并校验"
        const val TASK_CANCEL = "FASTGUI_CANCEL 后台等待并测试取消"
        const val TASK_HEALTH = "FASTGUI_HEALTH 取消后复验读屏"
        const val DONE_SUMMARY_MARKER = "FASTGUI_DONE_SUMMARY"
        const val ASSISTANT_DONE_TEXT = "快速操作任务已完成并汇总结果。"
        const val CANCEL_UNEXPECTED_TEXT = "不应到达这里"
        const val HEALTH_DONE_TEXT = "取消后健康复验完成。"
    }
}
