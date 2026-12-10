package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotSame
import org.junit.Test

/**
 * 中枢晚于空白新对话起来：聊天页开新对话时中枢还没起来，`new` 没开成；中枢起来后推来第一份设备快照，[com.dzshzx.zeta.core.DeviceSettingsStore]
 * 触发换上一个新的空白对话，聊天页接着去开它，不用重新进聊天页、设备可用状态也不用变。借截图测试的 Robolectric 环境，不出图。
 */
class BlankChatHubLateScreenTest : ComposeUiTest() {
    private fun show(runtime: ZetaRuntime) = compose.setContent {
        ProvideAppModules(runtime) {
            ZetaTheme(windowBackdrop = false) {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
    }

    @Test
    fun blankChatOpensAfterHubComesUp() {
        val up = AtomicBoolean(false)
        val transport =
            InMemoryHubTransport()
                .setSnapshotProvider {
                    com.dzshzx.zeta.core.hub.ZetaHubProtocol.decodeDelta(
                        buildJsonObject {
                            put("seq", 1L)
                            put("base_seq", 0L)
                            put("full", up.get())
                            if (up.get()) put("state", buildJsonObject { put("seq", 1L) })
                        },
                    )
                }
                .onCall("new") {
                    if (!up.get()) throw HubException("hub not ready")
                    buildJsonObject { put("conv_id", "c-late") }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport, syncInitialSnapshot = false)
        show(runtime)
        compose.waitForIdle()
        transport.awaitCall("new")
        runtime.bridge.flush()
        compose.waitForIdle()
        val first = runtime.conversations.current
        assertEquals("聊天页去开了一次空白新对话", 1, transport.calls("new").size)

        up.set(true)
        compose.runOnUiThread {
            runtime.deviceSettings.applyHubDevices(
                HubDevicesPatch(full = true, remoteHosts = emptyList()),
            )
        }
        compose.waitForIdle()
        transport.awaitCall("new")
        runtime.bridge.flush()
        awaitMain { runtime.bridge.convIdOf(runtime.conversations.current) == "c-late" }
        val next = runtime.conversations.current
        assertNotSame("中枢的第一份设备快照换上新的空白对话", first, next)
        assertEquals("中枢起来后新的空白对话接着去开", 2, transport.calls("new").size)
    }
}
