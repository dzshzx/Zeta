package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.hasContentDescription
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
import com.dzshzx.zeta.i18n.Strings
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

class BlankChatModelMenuTest : ComposeUiTest() {
    private fun menuListsSonnet(modelName: String): Boolean {
        compose.tapNode(
            compose.onNode(
                hasContentDescription(Strings.composerModelDescription(modelName)) and IsPlaced,
            ),
        )
        val listed =
            compose
                .onAllNodes(hasText("Sonnet", substring = true) and IsPlaced)
                .fetchSemanticsNodes()
                .isNotEmpty()
        if (listed) {
            compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
            compose.mainClock.advanceTimeBy(600)
            compose.waitForIdle()
        }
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
                        chosen = ReportedComposerModelMenu.chosen,
                        chosenName = ReportedComposerModelMenu.chosenName,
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
                .setPendingSnapshot { up.get() }
                .onCall("new") {
                    if (!up.get()) throw HubException("hub not ready")
                    buildJsonObject { put("conv_id", "c-model") }
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport, syncInitialSnapshot = false)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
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
        runtime.bridge.flush()
        compose.waitForIdle()
        assertFalse(
            "中枢没起来：菜单里没有中枢下发的模型",
            menuListsSonnet(runtime.conversations.current.shownModelName),
        )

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
        assertTrue(
            "中枢起来、新对话开成：菜单里有 Sonnet",
            menuListsSonnet(runtime.conversations.current.shownModelName),
        )
    }
}
