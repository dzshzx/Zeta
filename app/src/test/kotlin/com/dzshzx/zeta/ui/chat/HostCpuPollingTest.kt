package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Column
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.ContextLevel
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.conv.HostCpu
import com.dzshzx.zeta.core.core
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.Fixtures.showChat
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 锁定 A1 核心功耗与按需轮询不变量：
 * 1. `rememberHostCpu(active = false)` 发出 0 次 `system.cpu` RPC，切为 `true -> false` 立即取消协程并清零；
 * 2. 聊天页正常对话（即使已有消息）在 `UsageSheet` 未展开时 0 次 `system.cpu` 轮询；
 * 3. 展开 `UsageSheet` 后立刻按需拉取并在顶部渲染 `HostCpuSection`，关闭后停止轮询。
 */
class HostCpuPollingTest : ComposeUiTest() {
    @Test
    fun rememberHostCpuPollsOnlyWhileActiveAndStopsOnDeactivate() {
        val calls = AtomicInteger(0)
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCore("system.cpu") {
                val n = calls.incrementAndGet()
                Json.parseToJsonElement("""{"percent":${30 + n},"cores":8}""")
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val active = mutableStateOf(false)
        lateinit var cpuState: androidx.compose.runtime.State<HostCpu?>

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    cpuState = rememberHostCpu(Fixtures.workstation.id, active = active.value)
                }
            }
        }
        compose.waitForIdle()
        assertEquals("active=false 时不应发出任何 system.cpu RPC", 0, calls.get())
        assertNull("active=false 时读数应为 null", cpuState.value)

        // 开启按需轮询：立即请求一次并更新状态
        compose.runOnUiThread { active.value = true }
        compose.waitForIdle()
        awaitMain {
            compose.waitForIdle()
            cpuState.value != null
        }
        val countWhileOpen = calls.get()
        assertTrue("active=true 应立即发出 system.cpu RPC", countWhileOpen >= 1)
        assertEquals(8, cpuState.value?.cores)
        assertTrue((cpuState.value?.percent ?: 0) >= 31)

        // 关闭按需轮询：立刻取消协程、清零读数，且不再发出后续请求
        compose.runOnUiThread { active.value = false }
        compose.waitForIdle()
        assertNull("active 切回 false 后应清空读数", cpuState.value)
        val countAfterClose = calls.get()
        compose.mainClock.advanceTimeBy(HOST_CPU_POLL_MS * 3)
        compose.waitForIdle()
        assertEquals(
            "active=false 后推进时钟不应产生任何额外 system.cpu RPC",
            countAfterClose,
            calls.get(),
        )
    }

    @Test
    fun chatScreenPollsHostCpuOnlyWhileUsageSheetIsExpandedAndPlacesItAtTop() {
        val calls = AtomicInteger(0)
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCore("system.cpu") {
                calls.incrementAndGet()
                Json.parseToJsonElement("""{"percent":47,"cores":12}""")
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.showChat(
            "排查性能",
            listOf(UserItem("u1", "查一下负载"), AnswerItem("a1", "好的。", streaming = false)),
        )
        runtime.conversations.current.core {
            it.copy(
                usage =
                    UsageView(
                        fraction = 0.25f,
                        level = ContextLevel.Normal,
                        context = "50K / 200K · 25.0%",
                        contextKnown = true,
                    ),
            )
        }

        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme { ChatScreen(onOpenPane = {}, onOpenSettings = {}) }
            }
        }
        compose.waitForIdle()
        // 聊天有消息但未展开用量面板时：推进超过 2 个轮询周期也必须保持 0 次 system.cpu
        compose.mainClock.advanceTimeBy(HOST_CPU_POLL_MS * 2 + 500L)
        compose.waitForIdle()
        assertEquals("UsageSheet 关闭时不应常驻轮询 system.cpu", 0, calls.get())

        // 点击底栏用量按钮展开 UsageSheet：立刻按需拉取并把设备负载渲染在上下文区块之上
        compose.onNodeWithContentDescription(Strings.composerContextUsagePercent(25)).performClick()
        val cpuUsageMatcher = hasText(Strings.chatCpuUsage(47, 12), substring = true)
        awaitMain { compose.onAllNodes(cpuUsageMatcher).fetchSemanticsNodes().isNotEmpty() }
        assertTrue("展开 UsageSheet 后应发起按需 system.cpu 轮询", calls.get() >= 1)

        val loadBounds = compose.onNode(hasText(Strings.chatDeviceLoad())).getBoundsInRoot()
        val contextBounds = compose.onNode(hasText(Strings.composerContext())).getBoundsInRoot()
        assertTrue(
            "HostCpuSection 应位于 UsageSheet 顶部（上下文区块之上）：load=$loadBounds context=$contextBounds",
            loadBounds.top < contextBounds.top,
        )

        // 流式更新 usage 在关闭态不应触发任何额外 system.cpu 轮询
        compose.onAllNodes(hasText(Strings.chatDeviceLoad())).assertCountEquals(1)
    }

    @Test
    fun hostCpuSectionRendersConciseCopyWithoutVerboseExplanation() {
        UiLanguage.within(UiLanguage.SOURCE) {
            assertEquals("CPU 80% · 18 核", Strings.chatCpuUsage(80, 18))
            assertEquals("暂未获取到数据", Strings.chatCpuNotRead())
            assertEquals("无法读取主机 CPU", Strings.chatCpuNoAccess())
        }
        UiLanguage.within(UiLanguage.ENGLISH) {
            assertEquals("CPU 80% · 18 cores", Strings.chatCpuUsage(80, 18))
            assertEquals("CPU 80% · 1 core", Strings.chatCpuUsage(80, 1))
            assertEquals("No reading yet", Strings.chatCpuNotRead())
            assertEquals("Unable to read host CPU", Strings.chatCpuNoAccess())
        }

        val cpuState = mutableStateOf<HostCpu?>(HostCpu(percent = 80, cores = 18))
        compose.setContent {
            ZetaTheme {
                Column { HostCpuSection(host = "CpuHost", cpu = cpuState.value) }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatDeviceLoad()).assertExists()
        compose.onNodeWithText("CpuHost").assertExists()
        compose.onNodeWithText(Strings.chatCpuUsage(80, 18)).assertExists()
        compose.onAllNodes(hasText("/proc/stat", substring = true)).assertCountEquals(0)

        compose.runOnUiThread { cpuState.value = null }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatCpuNotRead()).assertExists()

        compose.runOnUiThread { cpuState.value = HostCpu(percent = null, cores = 18) }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.chatCpuNoAccess()).assertExists()
    }
}
