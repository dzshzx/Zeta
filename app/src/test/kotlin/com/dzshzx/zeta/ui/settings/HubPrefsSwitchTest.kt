package com.dzshzx.zeta.ui.settings

import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isToggleable
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Test

class HubPrefsSwitchTest : ComposeUiTest() {
    private fun showSettings(stored: Boolean): Pair<ZetaRuntime, InMemoryHubTransport> {
        val flag = AtomicBoolean(stored)
        val transport =
            InMemoryHubTransport()
                .onCall("prefs") {
                    buildJsonObject {
                        put("auto_load_remote_images", flag.get())
                        put("auto_update_check", true)
                        put("update_checked_at", 0L)
                        put("update_notified", 0)
                    }
                }
                .onCall("prefs.set") { params ->
                    params.bool("auto_load_remote_images")?.let(flag::set)
                    InMemoryHubTransport.OK_REPLY
                }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme(windowBackdrop = false) {
                    SettingsScreen(onBack = {}, onOpenLinux = {})
                }
            }
        }
        compose.waitForIdle()
        awaitMain { transport.calls("prefs").isNotEmpty() }
        runtime.bridge.flush()
        compose.waitForIdle()
        compose.scrollListTo(Strings.settingsHomeAutoLoadImages())
        return runtime to transport
    }

    private val switch
        get() =
            compose.onNode(
                isToggleable() and
                    hasAnyAncestor(
                        SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Switch) and
                            hasAnyDescendant(hasText(Strings.settingsHomeAutoLoadImages())),
                    ),
                useUnmergedTree = true,
            )

    @Test fun onInTheHubShowsOnAndTurnsOff() = flip(stored = true)

    @Test fun offInTheHubShowsOffAndTurnsOn() = flip(stored = false)

    private fun flip(stored: Boolean) {
        val (runtime, transport) = showSettings(stored)
        if (stored) switch.assertIsOn() else switch.assertIsOff()

        switch.performClick()
        advanceUi(1_000)
        runtime.bridge.flush()
        if (stored) switch.assertIsOff() else switch.assertIsOn()
        val patches = transport.calls("prefs.set").map { it.params }
        assertEquals(
            listOf(buildJsonObject { put("auto_load_remote_images", !stored) }),
            patches,
        )
    }
}
