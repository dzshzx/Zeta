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
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 思维链流式分段翻译与思考强度调节（模拟器端到端）：在远端测试主机拉起本地假 OpenAI 兼容端点， 经设备页进入「思维链翻译」子页完成配置、选择思考强度「不思考」、测试连接与保存并截屏，
 * 随后在聊天页验证：
 * 1. 折叠态预览严格零翻译请求；
 * 2. 运行中实时思考展开后，已闭合首段立即可见中文译文而末尾未闭合段保留原文，思考结束后 `running -> finished` 首段零重翻并自动补翻尾段，支持原文/译文切换；
 * 3. 多步工作组多段思考中，首段成功而次段首次失败时保留首段译文并显示严格单按钮「重试」，点「重试」仅补翻次段（首段零重翻），且全部请求均携带 `reasoning_effort =
 *    "none"`。
 */
class ThinkingTranslateTest {
    @get:Rule val zeta = ZetaRule(timeoutSec = 180)

    private fun zeta(): BySelector = By.displayId(0).pkg(Zeta.PKG)

    private fun topScrollable(): UiObject2? =
        Device.ui.findObjects(zeta().scrollable(true)).lastOrNull()

    private fun scrollToText(text: String, timeoutMs: Long = UI_MS): UiObject2 {
        val initial =
            waitFor("页面项「$text」或可滚动列表", timeoutMs) {
                val list = topScrollable()
                list?.findObject(By.text(text)) ?: Device.ui.findObject(zeta().text(text)) ?: list
            }
        topScrollable()?.findObject(By.text(text))?.let {
            return it
        }
        Device.ui.findObject(zeta().text(text))?.let {
            return it
        }
        val list = topScrollable() ?: initial
        if (list.isScrollable) {
            for (i in 0 until 6) {
                val moved = list.scroll(Direction.DOWN, 0.7f)
                topScrollable()?.findObject(By.text(text))?.let {
                    return it
                }
                Device.ui.findObject(zeta().text(text))?.let {
                    return it
                }
                if (!moved) break
            }
            for (i in 0 until 6) {
                val moved = list.scroll(Direction.UP, 0.7f)
                topScrollable()?.findObject(By.text(text))?.let {
                    return it
                }
                Device.ui.findObject(zeta().text(text))?.let {
                    return it
                }
                if (!moved) break
            }
        }
        return waitFor("列表项「$text」", 5_000) {
            topScrollable()?.findObject(By.text(text)) ?: Device.ui.findObject(zeta().text(text))
        }
    }

    private fun waitTestSuccess(timeoutMs: Long = UI_MS) {
        waitFor("测试连接返回成功", timeoutMs, pollMs = 300) {
            val list = topScrollable()
            list?.findObject(By.text("连接成功"))?.let {
                return@waitFor it
            }
            Device.ui.findObject(zeta().text("连接成功"))?.let {
                return@waitFor it
            }
            list?.scroll(Direction.DOWN, 0.7f)
            topScrollable()?.findObject(By.text("连接成功"))
                ?: Device.ui.findObject(zeta().text("连接成功"))
        }
    }

    private data class MockServerHandle(
        val port: Int,
        val pidFile: String,
        val statsFile: String,
    )

    private fun startMockOpenAiServer(): MockServerHandle {
        val base = "${RemoteHost.home}/.cache/zeta-dev/mock-think-translate"
        val scriptPath = "$base/server.py"
        val portFile = "$base/port"
        val pidFile = "$base/pid"
        val statsFile = "$base/stats.json"
        val serverPy =
            """
            import json, os, sys
            from http.server import BaseHTTPRequestHandler, HTTPServer

            stats_path = sys.argv[3]
            state = {
                "fail_once_hit": False,
                "probe_efforts": [],
                "translate_efforts": [],
                "counts": {},
            }

            def flush_stats():
                tmp = stats_path + ".tmp"
                with open(tmp, "w", encoding="utf-8") as f:
                    json.dump(state, f, ensure_ascii=False)
                os.replace(tmp, stats_path)

            class Handler(BaseHTTPRequestHandler):
                def log_message(self, format, *args):
                    pass

                def do_POST(self):
                    length = int(self.headers.get("Content-Length", "0"))
                    raw = self.rfile.read(length).decode("utf-8", "replace")
                    req = json.loads(raw) if raw else {}
                    effort = req.get("reasoning_effort", "")
                    msgs = req.get("messages") or []
                    user_text = ""
                    for m in msgs:
                        if m.get("role") == "user":
                            user_text = str(m.get("content") or "")

                    if user_text.strip() == "ping":
                        state["probe_efforts"].append(effort)
                        flush_stats()
                        reply = "OK"
                    else:
                        state["translate_efforts"].append(effort)
                        for marker in (
                            "LIVE_SEG1_MARKER",
                            "LIVE_TAIL_MARKER",
                            "SEG1_OK_MARKER",
                            "SEG2_FAIL_ONCE_MARKER",
                        ):
                            if marker in user_text:
                                state["counts"][marker] = state["counts"].get(marker, 0) + 1
                        if "SEG2_FAIL_ONCE_MARKER" in user_text and not state["fail_once_hit"]:
                            state["fail_once_hit"] = True
                            flush_stats()
                            self.send_response(500)
                            self.send_header("Content-Type", "application/json")
                            self.end_headers()
                            self.wfile.write(b'{"error":{"message":"simulated upstream failure"}}')
                            return
                        flush_stats()
                        if "LIVE_SEG1_MARKER" in user_text:
                            reply = "这是运行中首段的实时中文译文。"
                        elif "LIVE_TAIL_MARKER" in user_text:
                            reply = "这是思考结束后的尾段中文译文。"
                        elif "SEG1_OK_MARKER" in user_text:
                            reply = "这是多段思考首段渐进中文译文。"
                        elif "SEG2_FAIL_ONCE_MARKER" in user_text:
                            reply = "这是多段思考次段重试中文译文。"
                        else:
                            reply = "OK"

                    body = json.dumps({
                        "id": "chatcmpl-test",
                        "choices": [{"index": 0, "finish_reason": "stop", "message": {"role": "assistant", "content": reply}}],
                    }).encode("utf-8")
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)

            flush_stats()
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
            rm -f ${Device.q(portFile)} ${Device.q(pidFile)} ${Device.q(statsFile)}
            nohup python3 ${Device.q(scriptPath)} ${Device.q(portFile)} ${Device.q(pidFile)} ${Device.q(statsFile)} >/dev/null 2>&1 &
            for i in $(seq 1 50); do
              [ -s ${Device.q(portFile)} ] && break
              sleep 0.1
            done
            cat ${Device.q(portFile)}
            """
                .trimIndent(),
        )
        val port = RemoteHost.sh("cat ${Device.q(portFile)}").trim().toInt()
        return MockServerHandle(port = port, pidFile = pidFile, statsFile = statsFile)
    }

    private fun readMockStats(statsFile: String): JSONObject =
        JSONObject(RemoteHost.sh("cat ${Device.q(statsFile)}").trim())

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
    fun settingsSubpageAndStreamingSegmentedTranslationWorkEndToEnd() {
        assertTrue("本测试需要远程测试主机夹具（请经 tools/devicetest 运行）", RemoteHost.configured)
        val backupBase = backupRemoteCoreSettings()
        val server = startMockOpenAiServer()
        val mockUrl = "http://127.0.0.1:${server.port}/v1"
        var uiCleaned = false
        try {
            // 1. 打开主机设置页并进入「思维链翻译」子页：启用、填地址/模型、设思考强度「不思考」、测试连接并保存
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

            val urlBox =
                waitFor("Base URL 输入框", UI_MS) {
                    Device.ui.findObject(zeta().clazz("android.widget.EditText"))
                }
            urlBox.text = mockUrl

            scrollToText("模型")
            val fields = Device.ui.findObjects(zeta().clazz("android.widget.EditText"))
            assertTrue("未找到模型输入框（当前 ${fields.size} 个）", fields.isNotEmpty())
            fields.last().text = "test-mini"

            // 选择思考强度：不思考（reasoning_effort = "none"），等待下拉菜单彻底关闭再点「测试连接」
            scrollToText("思考强度").tap("思考强度")
            waitFor("思考强度菜单项「不思考」", UI_MS) { Device.ui.findObject(zeta().text("不思考")) }.tap("不思考")
            waitUntil("思考强度下拉关闭并回显「不思考」", UI_MS) {
                !Device.ui.hasObject(zeta().text("低")) &&
                    !Device.ui.hasObject(zeta().text("中")) &&
                    Device.ui.hasObject(zeta().text("不思考"))
            }
            Device.ui.waitForIdle(2_000)

            // 测试连接并核实探针携带 reasoning_effort = "none"
            scrollToText("测试连接").tap("测试连接")
            waitTestSuccess()
            val probeStats = readMockStats(server.statsFile)
            val probeEfforts = probeStats.getJSONArray("probe_efforts")
            assertTrue("探针未收到任何请求", probeEfforts.length() >= 1)
            assertEquals("none", probeEfforts.getString(probeEfforts.length() - 1))
            Device.artifactScreenshot("ThinkingTranslateTest-settings.png")

            // 保存并返回设备页，确认状态摘要已更新
            waitFor("保存按钮", UI_MS) { Device.ui.findObject(zeta().desc("保存")) }.tap("保存")
            waitUntil("返回设备页并显示已开启摘要", UI_MS) {
                Device.ui.hasObject(zeta().text("已开启 · test-mini"))
            }

            // 退回空新对话
            Zeta.newChat()

            val liveSeg1 =
                "LIVE_SEG1_MARKER Component inspection confirms that streaming thinking blocks split deterministically once the first paragraph reaches one hundred and sixty characters and closes with a blank line."
            val liveTailPart1 =
                "LIVE_TAIL_MARKER Second paragraph is still streaming and must stay in English before thinking completes."
            val seg1Ok =
                "SEG1_OK_MARKER First finished paragraph is long enough to flush cleanly on its own segment boundary so progressive translation displays it immediately while the next segment runs."
            val seg2FailOnce =
                "SEG2_FAIL_ONCE_MARKER Second finished paragraph simulates a transient upstream failure on the first attempt and should recover cleanly on single-segment retry."

            FakeAgy.play(
                turn(
                    "假 AGY · 运行中实时分段翻译",
                    Step.thinking("$liveSeg1\n\n$liveTailPart1", chunk = 16, delayMs = 0),
                    Step.wait(LIVE_THINKING_MARK),
                    Step.thinking(" Finished thinking cleanly.", chunk = 16, delayMs = 0),
                    Step.text("实时分段测试回答完成。"),
                ),
                turn(
                    "假 AGY · 多段思考部分失败重试",
                    Step.thinking("$seg1Ok\n\n$seg2FailOnce", chunk = 32, delayMs = 0),
                    Step.tool(
                        name = "Read",
                        title = "读取 main.go",
                        kind = "read",
                        outputText = "package main",
                    ),
                    Step.text("多步分段测试回答完成。"),
                ),
            )
            val log = FakeLog()

            // Turn 1：运行中折叠态零请求 → 展开后首段实时出译文、尾段保原文 → 结束后零重翻首段并补翻尾段
            Zeta.send("thinking-translate-live-turn-1")
            waitUntil("运行中折叠态预览出现原文", TURN_MS) {
                Device.ui.hasObject(zeta().textContains("正在思考")) &&
                    Device.ui.hasObject(zeta().textContains("LIVE_TAIL_MARKER"))
            }
            val collapsedStats = readMockStats(server.statsFile)
            assertEquals(
                "折叠态预览绝不能发起翻译请求",
                0,
                collapsedStats.getJSONObject("counts").optInt("LIVE_SEG1_MARKER", 0),
            )

            // 展开正在思考的行
            waitFor("运行中思考行", UI_MS) { Device.ui.findObject(zeta().textContains("正在思考")) }
                .tap("运行中思考行")
            waitUntil("运行中首段自动实时译出且尾段保持原文", UI_MS) {
                Device.ui.hasObject(zeta().textContains("这是运行中首段的实时中文译文")) &&
                    Device.ui.hasObject(zeta().textContains("LIVE_TAIL_MARKER"))
            }
            Device.artifactScreenshot("ThinkingTranslateTest-live-streaming.png")

            // 放行门控，等思考结束后尾段补翻，同时校验首段零重翻
            FakeAgy.mark(LIVE_THINKING_MARK)
            log.awaitResult(1, TURN_MS)
            waitUntil("思考结束后尾段补翻且单按钮可切原文", UI_MS) {
                Device.ui.hasObject(zeta().textContains("这是运行中首段的实时中文译文")) &&
                    Device.ui.hasObject(zeta().textContains("这是思考结束后的尾段中文译文")) &&
                    Device.ui.hasObject(zeta().text("原文"))
            }
            val afterTurn1Stats = readMockStats(server.statsFile).getJSONObject("counts")
            assertEquals(
                "running -> finished 首段必须零重翻",
                1,
                afterTurn1Stats.optInt("LIVE_SEG1_MARKER", 0),
            )
            assertEquals(
                "尾段结束后应翻译 1 次",
                1,
                afterTurn1Stats.optInt("LIVE_TAIL_MARKER", 0),
            )

            // 原文/译文切换验证
            waitFor("原文切换按钮", UI_MS) { Device.ui.findObject(zeta().text("原文")) }.tap("原文")
            waitUntil("切换回英文原文", UI_MS) {
                Device.ui.hasObject(zeta().textContains("LIVE_SEG1_MARKER"))
            }
            waitFor("译文切换按钮", UI_MS) { Device.ui.findObject(zeta().text("译文")) }.tap("译文")
            waitUntil("切回中文译文", UI_MS) {
                Device.ui.hasObject(zeta().textContains("这是运行中首段的实时中文译文"))
            }

            // Turn 2：多步工作组多段思考部分失败 → 首段保译文 + 严格单按钮「重试」→ 点「重试」仅补翻次段
            Zeta.send("thinking-translate-multi-turn-2")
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
            waitUntil("首段保留译文、次段静默回退原文且单按钮显示重试", UI_MS) {
                Device.ui.hasObject(zeta().textContains("这是多段思考首段渐进中文译文")) &&
                    Device.ui.hasObject(zeta().textContains("SEG2_FAIL_ONCE_MARKER")) &&
                    Device.ui.hasObject(zeta().text("重试"))
            }
            waitFor("重试按钮", UI_MS) { Device.ui.findObject(zeta().text("重试")) }.tap("重试")
            waitUntil("重试后次段译出且两段均为中文译文", UI_MS) {
                Device.ui.hasObject(zeta().textContains("这是多段思考首段渐进中文译文")) &&
                    Device.ui.hasObject(zeta().textContains("这是多段思考次段重试中文译文"))
            }
            Device.artifactScreenshot("ThinkingTranslateTest-multi-retried.png")

            // 核实服务端调用统计：首段零重翻、次段恰 2 次、全部请求均带 reasoning_effort = "none"
            val finalStats = readMockStats(server.statsFile)
            val counts = finalStats.getJSONObject("counts")
            assertEquals("单段重试不得重翻已成功首段", 1, counts.optInt("SEG1_OK_MARKER", 0))
            assertEquals("失败次段重试后应累计调用 2 次", 2, counts.optInt("SEG2_FAIL_ONCE_MARKER", 0))
            val translateEfforts = finalStats.getJSONArray("translate_efforts")
            assertTrue("翻译请求数不足", translateEfforts.length() >= 4)
            for (i in 0 until translateEfforts.length()) {
                assertEquals(
                    "第 $i 次翻译请求未透传 reasoning_effort=none",
                    "none",
                    translateEfforts.getString(i),
                )
            }
        } catch (t: Throwable) {
            runCatching { Device.artifactScreenshot("ThinkingTranslateTest-failure-live.png") }
            throw t
        } finally {
            // 关闭开关并清空临时端点/模型与思考强度，确保复用的运行中进程及时收到重置广播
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
                scrollToText("思考强度", 5_000).tap("思考强度")
                waitFor("思考强度菜单项「跟随默认」", 5_000) {
                        Device.ui.findObject(zeta().text("跟随默认"))
                    }
                    .tap("跟随默认")
                waitUntil("思考强度下拉关闭", 5_000) { !Device.ui.hasObject(zeta().text("低")) }
                Device.ui.waitForIdle(2_000)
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
            stopMockOpenAiServerAndRestoreSettings(server.pidFile, backupBase)
            if (!uiCleaned) {
                Zeta.forceStop()
            }
        }
    }

    private companion object {
        const val EXTRA_SETTINGS_HOST = "com.dzshzx.zeta.extra.SETTINGS_HOST"
        const val LIVE_THINKING_MARK = "finish-live-thinking"
        const val TURN_MS = 25_000L
        const val UI_MS = 15_000L
    }
}
