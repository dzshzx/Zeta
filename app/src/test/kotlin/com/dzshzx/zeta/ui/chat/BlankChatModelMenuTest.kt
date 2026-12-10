package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.hasText
import com.dzshzx.zeta.core.ReportedComposerModelMenu
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.core.hub.HubDevicesPatch
import com.dzshzx.zeta.core.hub.HubException
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.ComposerChoiceWire
import com.dzshzx.zeta.core.hub.wire.ComposerModelMenuWire
import com.dzshzx.zeta.core.hub.wire.ComposerWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 中枢晚于空白新对话起来时顶栏的模型菜单：中枢起来之前新对话没开成，菜单里没有中枢下发的模型（Sonnet）；中枢起来、新的空白对话开成、 推来它的模型菜单以后，不重新进聊天页，菜单里就有
 * Sonnet。换上新对话这一步见 BlankChatHubLateScreenTest。借截图测试的 Robolectric 环境，不出图。
 */
class BlankChatModelMenuTest : ComposeUiTest() {
    /** 点开顶栏的模型胶囊，看菜单里有没有 Sonnet，再收起菜单。 */
    private fun menuListsSonnet(): Boolean {
        compose.tapNode(compose.onNode(hasText("Claude · ", substring = true) and IsPlaced))
        val listed =
            compose
                .onAllNodes(hasText("Sonnet", substring = true) and IsPlaced)
                .fetchSemanticsNodes()
                .isNotEmpty()
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.mainClock.advanceTimeBy(600)
        compose.waitForIdle()
        return listed
    }

    private fun reportedComposerJson() =
        HubWireJson.encodeObject(
            ComposerWire.serializer(),
            ComposerWire(
                model =
                    ComposerModelMenuWire(
                        available = ReportedComposerModelMenu.available,
                        canOpen = ReportedComposerModelMenu.canOpen,
                        harness = ReportedComposerModelMenu.harness,
                        inUse = ReportedComposerModelMenu.inUse,
                        inUseDefault = ReportedComposerModelMenu.inUseDefault,
                        latest =
                            ReportedComposerModelMenu.latest.map {
                                ComposerChoiceWire(it.value, it.name)
                            },
                        older =
                            ReportedComposerModelMenu.older.map {
                                ComposerChoiceWire(it.value, it.name)
                            },
                    ),
            ),
        )

    @Test
    fun sonnetAppearsOnceTheHubIsUp() {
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
                    buildJsonObject { put("conv_id", "c-model") }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport, syncInitialSnapshot = false)
        compose.setContent {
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
        compose.waitForIdle()
        transport.awaitCall("new")
        runtime.bridge.flush()
        compose.waitForIdle()
        assertFalse("中枢没起来：菜单里没有中枢下发的模型", menuListsSonnet())

        up.set(true)
        compose.runOnUiThread {
            runtime.deviceSettings.applyHubDevices(
                HubDevicesPatch(full = true, remoteHosts = emptyList()),
            )
        }
        compose.waitForIdle()
        transport.awaitCall("new")
        runtime.bridge.flush()
        transport.pushChat("c-model", full = true) { put("composer", reportedComposerJson()) }
        awaitCore { runtime.conversations.current.view.state.composerModel.latest.isNotEmpty() }
        compose.waitForIdle()
        assertTrue("中枢起来、新对话开成：菜单里有 Sonnet", menuListsSonnet())
    }
}
