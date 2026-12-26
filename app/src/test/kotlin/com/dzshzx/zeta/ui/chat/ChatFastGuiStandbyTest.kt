package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.ToolLook
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.hub.HubDeviceCoreSettings
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.hub.HubFastGuiEndpoint
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ChatFastGuiStandbyTest : ComposeUiTest() {
    @Test
    fun parseFastGuiStandbyHintExtractsIdAndNameSafely() {
        val raw =
            """
            status: error
            endpoint: 主端点
            standby_endpoint_id: ep-bak-1
            standby_endpoint_name: 备用按量端点
            error: 429 rate limit
            """
                .trimIndent()
        val parsed = parseFastGuiStandbyHint(raw)
        assertNotNull(parsed)
        assertEquals("ep-bak-1", parsed!!.id)
        assertEquals("备用按量端点", parsed.name)

        // Missing name falls back to endpoint id.
        val idOnly = parseFastGuiStandbyHint("status: error\nstandby_endpoint_id: ep-bak-2\n")
        assertEquals(FastGuiStandbyHint(id = "ep-bak-2", name = "ep-bak-2"), idOnly)

        // Empty or missing id returns null.
        assertNull(parseFastGuiStandbyHint("status: error\nerror: timeout"))
        assertNull(parseFastGuiStandbyHint("status: error\nstandby_endpoint_id:   "))
        assertNull(parseFastGuiStandbyHint(null))
    }

    @Test
    fun parseFastGuiStandbyHintIgnoresFieldsAfterBodyOrFooterHeaders() {
        val inReply =
            """
            status: error
            reply: 屏幕显示了如下调试日志：
            standby_endpoint_id: ep-fake-1
            standby_endpoint_name: 伪造端点
            """
                .trimIndent()
        assertNull(parseFastGuiStandbyHint(inReply))

        val inLastObservation =
            """
            status: error
            last_observation:
            standby_endpoint_id: ep-fake-2
            standby_endpoint_name: 观察内容里的端点
            """
                .trimIndent()
        assertNull(parseFastGuiStandbyHint(inLastObservation))

        val afterError =
            """
            status: error
            error: 429 rate limit
            standby_endpoint_id: ep-fake-3
            """
                .trimIndent()
        assertNull(parseFastGuiStandbyHint(afterError))
    }

    @Test
    fun failedRunGuiTaskShowsStandbyRetryButtonSwitchesEndpointAndSendsRetryMessage() {
        val lastSetParams = AtomicReference<JsonObject?>(null)
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCore("system.set_settings") {
                params ->
                lastSetParams.set(params)
                buildJsonObject {
                    put("auto_title", true)
                    put("idle_minutes", 10)
                    put("fastgui_enabled", true)
                    put("fastgui_active_id", "ep-bak")
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend =
                    mapOf(
                        Fixtures.workstation.id to
                            HubDeviceCoreSettings(
                                autoTitle = true,
                                idleMinutes = 10,
                                fastguiEnabled = true,
                                fastguiActiveId = "ep-main",
                                fastguiEndpoints =
                                    listOf(
                                        HubFastGuiEndpoint(
                                            id = "ep-main",
                                            name = "主端点",
                                            baseUrl = "https://main.example.com/v1",
                                            model = "m1",
                                        ),
                                        HubFastGuiEndpoint(
                                            id = "ep-bak",
                                            name = "备用视觉",
                                            baseUrl = "https://bak.example.com/v1",
                                            model = "m2",
                                            allowFailover = true,
                                        ),
                                    ),
                            ),
                    ),
            ),
        )
        val conv = runtime.conversations.current
        val failedStep =
            ToolStep(
                id = "toolu-fg-fail",
                name = "mcp__phone__run_gui_task",
                input = buildJsonObject { put("task", "打开日历") },
                status = ToolStatus.Failed,
                result =
                    "status: error\nstandby_endpoint_id: ep-bak\nstandby_endpoint_name: 备用视觉\nerror: timeout",
                look = ToolLook(icon = "sparkle", title = "手机操作：打开日历", phoneTool = "run_gui_task"),
            )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ProvideConversationRenderContext(
                        backend = Fixtures.workstation.id,
                        conversation = conv,
                    ) {
                        WorkStepRow(step = failedStep, onOpenSubagent = null)
                    }
                }
            }
        }
        compose.waitForIdle()

        val label = Strings.chatFastGuiStandbyRetry("备用视觉")
        compose.onNodeWithText(label).assertExists().performClick()
        awaitUi { lastSetParams.get() != null }
        assertEquals(
            "ep-bak",
            (lastSetParams.get()!!["fastgui_active_id"] as JsonPrimitive).content,
        )
        awaitUi { transport.calls("chat.send").isNotEmpty() }
        assertTrue(
            transport
                .calls("chat.send")
                .last()
                .params
                .toString()
                .contains(Strings.chatFastGuiStandbyRetryMessage("备用视觉")),
        )
    }

    @Test
    fun failedRunGuiTaskWithEmptyResultUsesToolLookStandbyHintWithoutDetailLoad() {
        val lastSetParams = AtomicReference<JsonObject?>(null)
        val transport =
            InMemoryHubTransport().installDefaultConvHandlers().onCore("system.set_settings") {
                params ->
                lastSetParams.set(params)
                buildJsonObject {
                    put("auto_title", true)
                    put("idle_minutes", 10)
                    put("fastgui_enabled", true)
                    put("fastgui_active_id", "ep-bak")
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.applyHubDevices(
            HubDevicesPatch(
                full = false,
                remoteHosts = listOf(Fixtures.workstation),
                coreSettingsByBackend =
                    mapOf(
                        Fixtures.workstation.id to
                            HubDeviceCoreSettings(
                                autoTitle = true,
                                idleMinutes = 10,
                                fastguiEnabled = true,
                                fastguiActiveId = "ep-main",
                                fastguiEndpoints =
                                    listOf(
                                        HubFastGuiEndpoint(
                                            id = "ep-main",
                                            name = "主端点",
                                            baseUrl = "https://main.example.com/v1",
                                            model = "m1",
                                        ),
                                        HubFastGuiEndpoint(
                                            id = "ep-bak",
                                            name = "备用视觉",
                                            baseUrl = "https://bak.example.com/v1",
                                            model = "m2",
                                            allowFailover = true,
                                        ),
                                    ),
                            ),
                    ),
            ),
        )
        val conv = runtime.conversations.current
        val failedLeanStep =
            ToolStep(
                id = "toolu-fg-lean-fail",
                name = "mcp__phone__run_gui_task",
                input = buildJsonObject { put("task", "打开日历") },
                status = ToolStatus.Failed,
                result = "",
                look =
                    ToolLook(
                        icon = "sparkle",
                        title = "手机操作：打开日历",
                        phoneTool = "run_gui_task",
                        hasDetail = true,
                        guiStandbyId = "ep-bak",
                        guiStandbyName = "备用视觉",
                    ),
            )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ProvideConversationRenderContext(
                        backend = Fixtures.workstation.id,
                        conversation = conv,
                    ) {
                        WorkStepRow(step = failedLeanStep, onOpenSubagent = null)
                    }
                }
            }
        }
        compose.waitForIdle()

        // 未点击展开时不应为了 standbyHint 触发 tool_detail 懒加载
        assertTrue(transport.calls("conv.tool_detail").isEmpty())
        val label = Strings.chatFastGuiStandbyRetry("备用视觉")
        compose.onNodeWithText(label).assertExists().performClick()
        awaitUi { lastSetParams.get() != null }
        assertEquals(
            "ep-bak",
            (lastSetParams.get()!!["fastgui_active_id"] as JsonPrimitive).content,
        )
    }

    @Test
    fun collapsedFailedRunGuiTaskWithoutStandbyOrResultDoesNotLoadToolDetail() {
        val transport = InMemoryHubTransport().installDefaultConvHandlers()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val conv = runtime.conversations.current
        val collapsedStep =
            ToolStep(
                id = "toolu-fg-collapsed-empty",
                name = "mcp__phone__run_gui_task",
                input = buildJsonObject { put("task", "打开日历") },
                status = ToolStatus.Failed,
                result = "",
                look =
                    ToolLook(
                        icon = "sparkle",
                        title = "手机操作：打开日历",
                        phoneTool = "run_gui_task",
                        hasDetail = true,
                        guiStandbyId = "",
                        guiStandbyName = "",
                    ),
            )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    ProvideConversationRenderContext(
                        backend = Fixtures.workstation.id,
                        conversation = conv,
                    ) {
                        WorkStepRow(step = collapsedStep, onOpenSubagent = null)
                    }
                }
            }
        }
        compose.waitForIdle()

        assertTrue(transport.calls("conv.tool_detail").isEmpty())
    }
}
