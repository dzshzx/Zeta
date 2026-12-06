package com.dzshzx.zeta.shots

import androidx.compose.runtime.Composable
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performSemanticsAction
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.diag.DiagLog
import com.dzshzx.zeta.core.diag.DiagTopic
import com.dzshzx.zeta.core.diag.HubExit
import com.dzshzx.zeta.core.diag.HubExitLog
import com.dzshzx.zeta.core.diag.LinuxProbe
import com.dzshzx.zeta.core.diag.LogFile
import com.dzshzx.zeta.core.diag.LogKind
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.settings.DiagnosticsScreen
import com.dzshzx.zeta.ui.settings.PhoneScreen
import org.junit.Test

class DiagnosticsShots : ShotTest() {
    private val now = ShotNow

    private val probe = LinuxProbe(claude = "2.1.330", node = "22.11.0", debian = "13.1")

    private val files =
        listOf(
            LogFile(
                LogKind.Running,
                "/home/dzshzx/.cache/zeta-dev/hosts/k1/err.log",
                2_048,
                now - 60_000,
                "整理下载目录",
            ),
            LogFile(
                LogKind.Finished,
                "/home/dzshzx/.cache/zeta-dev/stderr/20261119-095950-0a1b2c3d.log",
                312,
                now - 3_600_000,
            ),
            LogFile(
                LogKind.Debug,
                "/home/dzshzx/.claude/debug/0a1b2c3d-0000-4000-8000-000000000001.txt",
                182_000,
                now - 7_200_000,
            ),
        )

    private val tail =
        """
        # zeta: claude 退出码 1，2026-11-19 09:59:50 +0800
        [ERROR] MCP server "github" connection failed: Authorization: Bearer fake-token-1
        Error: spawn npx ENOENT
            at ChildProcess._handle.onexit (node:internal/child_process:285:19)
        """
            .trimIndent()

    private fun seedLog() {
        DiagLog.clear()
        DiagLog.info(DiagTopic.Env, "Linux 环境可用（/data/local/zeta/debian/rootfs，dzshzx）")
        DiagLog.info(DiagTopic.App, "已通知中枢断开旧连接并触发重连（耗时 42ms）")
        DiagLog.warn(DiagTopic.Accessibility, "无障碍服务不在系统的启用列表里了（Zeta 启动）")
        DiagLog.info(DiagTopic.Accessibility, "已通过 root 把无障碍服务加回启用列表")
        DiagLog.warn(DiagTopic.Phone, "手机工具 tap 失败：没找到「确定」")
        DiagLog.error(
            DiagTopic.Helper,
            "helper read 出错（退出码 1）：Traceback (most recent call last):\n  File \"<stdin>\", line 401\nSystemExit: no such line",
        )
        DiagLog.info(DiagTopic.Schedule, "定时任务到点：每天早上的新闻摘要")
        DiagLog.warn(DiagTopic.Helper, "helper ls 出错（退出码 1）\nError: spawn npx ENOENT")
    }

    // 一次被系统杀掉、一次 Go 崩溃
    private val hubExits =
        HubExitLog().apply {
            record(
                HubExit(
                    at = now - 5_400_000,
                    pid = 4123,
                    uptimeMs = 7_920_000,
                    exitCode = 137,
                    killedByZeta = false,
                    started = true,
                    reason = "zeta: 连上 local",
                    stderr = "zeta: 连上 local",
                ),
            )
            record(
                HubExit(
                    at = now - 600_000,
                    pid = 5210,
                    uptimeMs = 192_000,
                    exitCode = 2,
                    killedByZeta = false,
                    started = true,
                    reason = "panic: runtime error: index out of range [3] with length 3",
                    stderr =
                        """
                        panic: runtime error: index out of range [3] with length 3

                        goroutine 41 [running]:
                        github.com/dzshzx/Zeta/hub.(*Hub).handleStateEvent(0xc000180000, {0xc0001a2000, 0x5})
                        	/src/hub/events.go:212 +0x6c4
                        github.com/dzshzx/Zeta/hub.(*Hub).loop(0xc000180000)
                        	/src/hub/hub.go:301 +0x1b8
                        created by github.com/dzshzx/Zeta/hub.New in goroutine 1
                        	/src/hub/hub.go:188 +0x5a5
                        """
                            .trimIndent(),
                ),
            )
        }

    @Composable
    private fun Screen(runtime: ZetaRuntime) {
        ProvideAppModules(runtime) {
            DiagnosticsScreen(
                onBack = {},
                probeLoader = { probe },
                filesLoader = { Result.success(files) },
                tailLoader = { _, _ -> tail },
                hubExitLog = hubExits,
            )
        }
    }

    @Test
    fun diagnostics() {
        diagnostics("diagnostics")
    }

    /** 英文界面的诊断页（每个用例新建 Application，语言随之回到简体中文）。 */
    @Test
    fun diagnosticsEnglish() {
        UiLanguage.current = UiLanguage.ENGLISH
        diagnostics("diagnostics-en")
    }

    private fun diagnostics(name: String) {
        val runtime = Fixtures.readyRuntime(app)
        seedLog()
        shoot(name) { Screen(runtime) }
    }

    @Test
    fun runLog() {
        val runtime = Fixtures.readyRuntime(app)
        seedLog()
        shoot(
            "diagnostics-log",
            prepare = { onNodeWithText(Strings.diagViewRunLog()).performClick() },
        ) {
            Screen(runtime)
        }
    }

    @Test
    fun stderrTail() {
        val runtime = Fixtures.readyRuntime(app)
        // 那一行在屏幕下面，列表是懒加载的：先把那一组（第 6 项）直接跳进屏幕（不动画、顶栏不折叠），再触发点击
        shoot(
            "diagnostics-tail",
            prepare = {
                onNode(hasScrollToIndexAction()).performScrollToIndex(5)
                mainClock.advanceTimeBy(100)
                waitForIdle()
                onNodeWithText("整理下载目录").performSemanticsAction(SemanticsActions.OnClick)
            },
        ) {
            Screen(runtime)
        }
    }

    @Test
    fun hubExit() {
        val runtime = Fixtures.readyRuntime(app)
        shoot(
            "diagnostics-hub-exit",
            prepare = {
                onNode(hasScrollToIndexAction()).performScrollToIndex(1)
                mainClock.advanceTimeBy(100)
                waitForIdle()
                onNodeWithText(Strings.diagHubKindPanic())
                    .performSemanticsAction(SemanticsActions.OnClick)
            },
        ) {
            Screen(runtime)
        }
    }

    @Test
    fun phoneScreen() {
        val runtime = Fixtures.readyRuntime(app)
        shoot("phone") { ProvideAppModules(runtime) { PhoneScreen(onBack = {}) } }
    }
}
