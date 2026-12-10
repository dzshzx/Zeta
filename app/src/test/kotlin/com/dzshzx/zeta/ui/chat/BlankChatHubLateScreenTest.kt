package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.str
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
 * 中枢晚于空白新对话起来：设备快照尚未同步前，聊天页不以默认 `local` 抢发 `new`；中枢起来后推来第一份设备快照，
 * [com.dzshzx.zeta.core.DeviceSettingsStore] 触发换上对应主机的空白对话，聊天页接着去开它，不用重新进聊天页。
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
        runtime.bridge.flush()
        compose.waitForIdle()
        val first = runtime.conversations.current
        assertEquals("首份设备快照到达前不以默认主机抢发 new", 0, transport.calls("new").size)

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
        assertEquals("中枢起来并同步设备快照后打开新空白对话", 1, transport.calls("new").size)
    }

    @Test
    fun coldStartDoesNotSendLocalNewBeforeRemoteBackendSynced() {
        val transport =
            InMemoryHubTransport()
                .setSnapshotProvider {
                    // 模拟冷启动时 state.delta(since=0) 尚在途中、首份设备快照还未落回主线程
                    com.dzshzx.zeta.core.hub.ZetaHubProtocol.decodeDelta(
                        buildJsonObject {
                            put("seq", 0L)
                            put("base_seq", 0L)
                            put("full", false)
                        },
                    )
                }
                .onCall("new") {
                    buildJsonObject { put("conv_id", "r-conv-1") }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport, syncInitialSnapshot = false)
        show(runtime)
        compose.waitForIdle()
        runtime.bridge.flush()
        compose.waitForIdle()

        assertEquals(
            "设备快照未同步前，即使本机 Debian 已就绪也不得用默认 local 发 new 覆盖远端主机",
            0,
            transport.calls("new").size,
        )

        compose.runOnUiThread {
            runtime.deviceSettings.applyHubDevices(
                HubDevicesPatch(
                    full = true,
                    remoteHosts = listOf(Fixtures.workstation),
                    backend = Fixtures.workstation.id,
                    backendUpdated = true,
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
