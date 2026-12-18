package com.dzshzx.zeta.ui.setup

import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isEnabled
import androidx.compose.ui.test.isToggleable
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToIndex
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.updateRemoteHosts
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.Json
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteHostsScreenTest : ComposeUiTest() {
    @Test
    fun connectionGroupMovesExplanationToFooterAndDisablesSwitchWhileChecking() {
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val transport =
            InMemoryHubTransport().onCall("device.check") {
                started.countDown()
                assertTrue(release.await(5, TimeUnit.SECONDS))
                Json.parseToJsonElement("""{"status":"ok","summary":"Linux"}""")
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.updateRemoteHosts(
            listOf(Fixtures.workstation.copy(connected = false)),
        )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    RemoteHostScreen(
                        id = Fixtures.workstation.id,
                        onBack = {},
                        claude = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        val connectSwitch =
            isToggleable() and SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Switch)
        compose.onNode(connectSwitch, useUnmergedTree = true).assertIsEnabled()
        compose.onNodeWithText(Strings.setupRemoteConnectOff()).assertIsDisplayed()
        compose.onAllNodesWithText(RemoteHosts.OFF_NOTE).assertCountEquals(0)

        compose.onNode(connectSwitch, useUnmergedTree = true).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.setupRemoteConnectOn()).assertIsDisplayed()
        compose.onAllNodesWithText(Strings.setupRemoteConnectOff()).assertCountEquals(0)

        compose.scrollListTo(Strings.setupRemoteCheck()).performClick()
        assertTrue(started.await(5, TimeUnit.SECONDS))
        awaitNodes(hasText(Strings.setupRemoteConnecting()))
        compose.onAllNodes(hasScrollToIndexAction()).onFirst().performScrollToIndex(0)
        compose.waitForIdle()
        compose.onNode(connectSwitch, useUnmergedTree = true).assertIsNotEnabled()

        release.countDown()
        awaitUi {
            compose
                .onAllNodes(connectSwitch and isEnabled(), useUnmergedTree = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNode(connectSwitch, useUnmergedTree = true).assertIsEnabled()
    }
}
