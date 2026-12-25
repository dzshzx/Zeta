package com.dzshzx.zeta.devicetest

import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
import androidx.test.uiautomator.Direction
import androidx.test.uiautomator.UiObject2
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeAgy
import com.dzshzx.zeta.devicetest.kit.FakeLog
import com.dzshzx.zeta.devicetest.kit.RemoteHost
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.tap
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 思维链展开懒翻译与单主机设置子页（模拟器端到端）：在远端测试主机拉起本地假 OpenAI 兼容端点， 经设备页进入「思维链翻译」子页完成配置、测试连接与保存并截屏，随后在聊天页验证：
 * 1. 单步完成思考块展开自动懒翻译、原文/译文单点切换；
 * 2. 多步工作组中思考步首次失败静默回退原文并展示「重试」，点「重试」后译文替换展示。
 */
class ThinkingTranslateTest {
    @get:Rule val zeta = ZetaRule(timeoutSec = 150)

    private fun zeta(): BySelector = By.displayId(0).pkg(Zeta.PKG)

    private fun scrollToText(text: String, timeoutMs: Long = UI_MS): UiObject2 {
        val initial =
            waitFor("页面项「$text」或可滚动列表", timeoutMs) {
                Device.ui.findObject(zeta().text(text))
                    ?: Device.ui.findObject(zeta().scrollable(true))
            }
        Device.ui.findObject(zeta().text(text))?.let {
            return it
        }
        if (initial.isScrollable) {
            repeat(6) {
                initial.scroll(Direction.DOWN, 0.7f)
                Device.ui.findObject(zeta().text(text))?.let {
                    return it
                }
            }
            repeat(6) {
                initial.scroll(Direction.UP, 0.7f)
                Device.ui.findObject(zeta().text(text))?.let {
                    return it
                }
            }
        }
        return waitFor("列表项「$text」", 5_000) { Device.ui.findObject(zeta().text(text)) }
    }

    private fun startMockOpenAiServer(): Pair<Int, String> {
        val base = "${RemoteHost.home}/.cache/zeta-dev/mock-think-translate"
        val scriptPath = "$base/server.py"
        val portFile = "$base/port"
        val pidFile = "$base/pid"
        val serverPy =
            """
            import json, os, sys
            from http.server import BaseHTTPRequestHandler, HTTPServer

            state = {"fail_once_hit": False}

            class Handler(BaseHTTPRequestHandler):
                def log_message(self, format, *args):
                    pass

                def do_POST(self):
                    length = int(self.headers.get("Content-Length", "0"))
                    raw = self.rfile.read(length).decode("utf-8", "replace")
                    req = json.loads(raw) if raw else {}
                    msgs = req.get("messages") or []
                    user_text = ""
                    for m in msgs:
                        if m.get("role") == "user":
                            user_text = str(m.get("content") or "")
                    if "FAIL_ONCE_MARKER" in user_text and not state["fail_once_hit"]:
                        state["fail_once_hit"] = True
                        self.send_response(500)
                        self.send_header("Content-Type", "application/json")
                        self.end_headers()
                        self.wfile.write(b'{"error":{"message":"simulated upstream failure"}}')
                        return
                    if "SINGLE_THINKING_MARKER" in user_text:
                        reply = "这是单步思考块的自动中文译文结果。"
                    elif "FAIL_ONCE_MARKER" in user_text:
                        reply = "这是多步思考块重试成功后的中文译文。"
                    else:
                        reply = "OK"
                    body = json.dumps({
                        "id": "chatcmpl-test",
                        "choices": [{"index": 0, "message": {"role": "assistant", "content": reply}}],
                    }).encode("utf-8")
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)

            srv = HTTPServer(("127.0.0.1", 0), Handler)
            port = srv.server_address[1]
            with open(sys.argv[1], "w") as f:
                f.write(str(port))
            with open(sys.argv[2], "w") as f:
                f.write(str(os.getpid()))
            srv.serve_forever()
            """
                .trimIndent()
        RemoteHost.writeFile(scriptPath, serverPy.toByteArray())
        RemoteHost.sh(
            """
            rm -f ${Device.q(portFile)} ${Device.q(pidFile)}
            nohup python3 ${Device.q(scriptPath)} ${Device.q(portFile)} ${Device.q(pidFile)} >/dev/null 2>&1 &
            for i in $(seq 1 50); do
              [ -s ${Device.q(portFile)} ] && break
              sleep 0.1
            done
            cat ${Device.q(portFile)}
            """
                .trimIndent(),
        )
        val port = RemoteHost.sh("cat ${Device.q(portFile)}").trim().toInt()
        return port to pidFile
    }

    private fun backupRemoteCoreSettings(): String {
        val base = "${RemoteHost.home}/.cache/zeta-dev/mock-think-translate"
        val settingsPath = "${RemoteHost.home}/.config/zeta-dev/settings.json"
        val backupPath = "$base/settings.json.bak"
        val markerPath = "$base/settings.json.had"
        RemoteHost.sh(
            """
            mkdir -p ${Device.q(base)}
            rm -f ${Device.q(backupPath)} ${Device.q(markerPath)}
            if [ -f ${Device.q(settingsPath)} ]; then
              cp -p ${Device.q(settingsPath)} ${Device.q(backupPath)}
              printf '1\n' > ${Device.q(markerPath)}
            fi
            """
                .trimIndent(),
        )
        return base
    }

    private fun stopMockOpenAiServerAndRestoreSettings(pidFile: String, backupBase: String) {
        if (!RemoteHost.configured) return
        val settingsPath = "${RemoteHost.home}/.config/zeta-dev/settings.json"
        val backupPath = "$backupBase/settings.json.bak"
        val markerPath = "$backupBase/settings.json.had"
        RemoteHost.run(
            """
            if [ -f ${Device.q(pidFile)} ]; then
              pid=$(cat ${Device.q(pidFile)})
              kill "${'$'}pid" 2>/dev/null || true
            fi
            if [ -f ${Device.q(markerPath)} ] && [ -f ${Device.q(backupPath)} ]; then
              mkdir -p ${Device.q("${RemoteHost.home}/.config/zeta-dev")}
              mv -f ${Device.q(backupPath)} ${Device.q(settingsPath)}
            else
              rm -f ${Device.q(settingsPath)}
            fi
            rm -f ${Device.q("${RemoteHost.home}/.config/zeta-dev/thinking-translate-key")}
            rm -rf ${Device.q(backupBase)}
            true
            """
                .trimIndent(),
        )
    }

    @Test
    fun settingsSubpageAndSingleAndMultiStepLazyTranslationWorkEndToEnd() {
        assertTrue("本测试需要远程测试主机夹具（请经 tools/devicetest 运行）", RemoteHost.configured)
        val backupBase = backupRemoteCoreSettings()
        val (port, pidFile) = startMockOpenAiServer()
        val mockUrl = "http://127.0.0.1:$port/v1"
        var uiCleaned = false
        try {
            // 1. 打开主机设置页并进入「思维链翻译」子页
            Zeta.launch(EXTRA_SETTINGS_HOST to RemoteHost.DEFAULT_ID)
            scrollToText("思维链翻译").tap("思维链翻译")
            val enableSwitch =
                waitFor("思维链翻译配置页的「启用自动翻译」开关", UI_MS) {
                    Device.ui.findObject(
                        zeta().checkable(true).hasDescendant(zeta().text("启用自动翻译")),
                    )
                }
            if (!enableSwitch.isChecked) {
                enableSwitch.tap("启用自动翻译")
            }

            // 填写 Base URL 与模型（测试主机本地假端点无鉴权，API Key 留空）
            val urlBox =
                waitFor("Base URL 输入框", UI_MS) {
                    Device.ui.findObject(zeta().clazz("android.widget.EditText"))
                }
            urlBox.text = mockUrl

            scrollToText("模型")
            val fields = Device.ui.findObjects(zeta().clazz("android.widget.EditText"))
            assertTrue("未找到模型输入框（当前 ${fields.size} 个）", fields.isNotEmpty())
            fields.last().text = "test-mini"

            // 测试连接
            scrollToText("测试连接").tap("测试连接")
            waitUntil("测试连接返回成功", UI_MS) {
                Device.ui.hasObject(zeta().text("连接成功"))
            }
            Device.artifactScreenshot("ThinkingTranslateTest-settings.png")

            // 保存并返回设备页，确认状态摘要已更新
            waitFor("保存按钮", UI_MS) { Device.ui.findObject(zeta().desc("保存")) }.tap("保存")
            waitUntil("返回设备页并显示已开启摘要", UI_MS) {
                Device.ui.hasObject(zeta().text("已开启 · test-mini"))
            }

            // 退回空新对话
            Zeta.newChat()

            // 2. 单步完成思考块 + 多步失败重试思考块
            FakeAgy.play(
                turn(
                    "假 AGY · 单步思考翻译",
                    Step.thinking(
                        "SINGLE_THINKING_MARKER First let us inspect the architecture, verify all boundaries, and check timeout settings carefully.",
                    ),
                    Step.text("单步测试回答完成。"),
                ),
                turn(
                    "假 AGY · 多步思考失败重试",
                    Step.thinking(
                        "FAIL_ONCE_MARKER Next we inspect the build graph and verify why the first translation request returned an error.",
                    ),
                    Step.tool(
                        name = "Read",
                        title = "读取 main.go",
                        kind = "read",
                        outputText = "package main",
                    ),
                    Step.text("多步测试回答完成。"),
                ),
            )
            val log = FakeLog()

            // Turn 1：单步思考展开自动懒翻译与原文/译文切换
            Zeta.send("thinking-translate-turn-1")
            log.awaitResult(1, TURN_MS)
            waitFor("单步思考折叠行", UI_MS) {
                    Device.ui.findObject(zeta().textContains("思考已完成"))
                }
                .tap("单步思考折叠行")
            waitUntil("单步思考自动展示中文译文", UI_MS) {
                Device.ui.hasObject(zeta().textContains("这是单步思考块的自动中文译文结果"))
            }
            Device.artifactScreenshot("ThinkingTranslateTest-single-translated.png")

            waitFor("原文切换按钮", UI_MS) { Device.ui.findObject(zeta().text("原文")) }.tap("原文")
            waitUntil("切换回英文原文", UI_MS) {
                Device.ui.hasObject(zeta().textContains("SINGLE_THINKING_MARKER"))
            }
            waitFor("译文切换按钮", UI_MS) { Device.ui.findObject(zeta().text("译文")) }.tap("译文")
            waitUntil("切回中文译文", UI_MS) {
                Device.ui.hasObject(zeta().textContains("这是单步思考块的自动中文译文结果"))
            }

            // Turn 2：多步工作组思考块首次失败静默回退原文，点「重试」成功
            Zeta.send("thinking-translate-turn-2")
            log.awaitResult(2, TURN_MS)
            waitFor("多步工作组摘要行", UI_MS) {
                    Device.ui.findObject(zeta().textContains("思考 1 次"))
                }
                .tap("多步工作组摘要行")
            val stepRow =
                waitFor("多步时间轴里的思考行", UI_MS) {
                    val found = Device.ui.findObjects(zeta().textContains("思考已完成"))
                    if (found.size >= 2) found.last() else null
                }
            stepRow.tap("多步思考行")
            waitUntil("首次失败静默回退原文并展示重试按钮", UI_MS) {
                Device.ui.hasObject(zeta().textContains("FAIL_ONCE_MARKER")) &&
                    Device.ui.hasObject(zeta().text("重试"))
            }
            waitFor("重试按钮", UI_MS) { Device.ui.findObject(zeta().text("重试")) }.tap("重试")
            waitUntil("重试后展示多步译文", UI_MS) {
                Device.ui.hasObject(zeta().textContains("这是多步思考块重试成功后的中文译文"))
            }
            Device.artifactScreenshot("ThinkingTranslateTest-multi-retried.png")
        } finally {
            // 关闭开关并清空临时端点/模型，确保复用的运行中进程及时收到重置广播
            try {
                Zeta.launch(EXTRA_SETTINGS_HOST to RemoteHost.DEFAULT_ID)
                scrollToText("思维链翻译", 8_000).tap("思维链翻译")
                val sw =
                    waitFor("启用自动翻译开关", 8_000) {
                        Device.ui.findObject(
                            zeta().checkable(true).hasDescendant(zeta().text("启用自动翻译")),
                        )
                    }
                if (sw.isChecked) {
                    sw.tap("关闭自动翻译")
                }
                val urlBox = Device.ui.findObject(zeta().clazz("android.widget.EditText"))
                if (urlBox != null && urlBox.text.orEmpty().isNotEmpty()) {
                    urlBox.text = ""
                }
                scrollToText("模型", 5_000)
                val fields = Device.ui.findObjects(zeta().clazz("android.widget.EditText"))
                if (fields.isNotEmpty() && fields.last().text.orEmpty().isNotEmpty()) {
                    fields.last().text = ""
                }
                val saveBtn = Device.ui.findObject(zeta().desc("保存"))
                if (saveBtn != null && saveBtn.isEnabled) {
                    saveBtn.tap("保存")
                    waitUntil("恢复为已关闭摘要", 8_000) {
                        Device.ui.hasObject(zeta().text("已关闭"))
                    }
                }
                uiCleaned = true
            } catch (_: Throwable) {
                // 清理失败不覆盖主测试结果，下方无条件恢复远端配置并停掉脏进程
            }
            stopMockOpenAiServerAndRestoreSettings(pidFile, backupBase)
            if (!uiCleaned) {
                Zeta.forceStop()
            }
        }
    }

    private companion object {
        const val EXTRA_SETTINGS_HOST = "com.dzshzx.zeta.extra.SETTINGS_HOST"
        const val TURN_MS = 25_000L
        const val UI_MS = 15_000L
    }
}
