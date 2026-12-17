package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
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

class BlankChatHubLateScreenTest : ComposeUiTest() {
    private fun show(runtime: ZetaRuntime) = compose.setContent {
        ProvideAppModules(runtime) {
            ZetaTheme {
                ChatScreen(
                    onOpenPane = {},
                    onOpenSettings = {},
                )
            }
        }
    }

    @Test
    fun blankChatOpensAfterHubComesUp() {
        val up = AtomicBoolean(false)
        val transport =
            InMemoryHubTransport()
                .setPendingSnapshot { up.get() }
                .onCall("new") {
                    if (!up.get()) throw HubException("hub not ready")
                    buildJsonObject { put("conv_id", "c-late") }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport, syncInitialSnapshot = false)
        show(runtime)
        compose.waitForIdle()
        runtime.bridge.flush()
        compose.waitForIdle()
        val first = runtime.conversations.current
        assertEquals("首份设备快照到达前不以默认主机抢发 new", 0, transport.calls("new").size)

        up.set(true)
        compose.runOnUiThread {
            runtime.deviceSettings.applyHubDevices(
                HubDevicesPatch(full = true, remoteHosts = listOf(Fixtures.workstation)),
            )
        }
        compose.waitForIdle()
        transport.awaitCall("new")
        runtime.bridge.flush()
        awaitMain { runtime.bridge.convIdOf(runtime.conversations.current) == "c-late" }
        val next = runtime.conversations.current
        assertNotSame("中枢的第一份设备快照换上新的空白对话", first, next)
        assertEquals("中枢起来并同步设备快照后打开新空白对话", 1, transport.calls("new").size)
    }

    @Test
    fun coldStartDoesNotSendLocalNewBeforeRemoteBackendSynced() {
        val transport =
            InMemoryHubTransport().setPendingSnapshot().onCall("new") {
                buildJsonObject { put("conv_id", "r-conv-1") }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport, syncInitialSnapshot = false)
        show(runtime)
        compose.waitForIdle()
        runtime.bridge.flush()
        compose.waitForIdle()

        assertEquals(
            "设备快照未同步前不得发 new：还不知道该开在哪台主机上",
            0,
            transport.calls("new").size,
        )
        compose.onNodeWithText(Strings.chatConnectRemote()).assertDoesNotExist()

        compose.runOnUiThread {
            runtime.deviceSettings.applyHubDevices(
                HubDevicesPatch(
                    full = true,
                    remoteHosts = listOf(Fixtures.workstation),
                    backend = Fixtures.workstation.id,
                ),
            )
        }
        compose.waitForIdle()
        transport.awaitCall("new")
        runtime.bridge.flush()
        awaitMain { runtime.bridge.convIdOf(runtime.conversations.current) == "r-conv-1" }

        assertEquals(Fixtures.workstation.id, runtime.deviceSettings.backend)
        assertEquals(Fixtures.workstation.id, runtime.conversations.current.backend)
        assertEquals(1, transport.calls("new").size)
        assertEquals(Fixtures.workstation.id, transport.calls("new").single().params.str("backend"))
    }
}
