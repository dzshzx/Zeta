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
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * 设置首页里归属中枢的开关（以「自动加载网络图片」为例）：打开设置时向中枢要一次偏好（prefs），开关照中枢给的值显示；点一下把新值写回中枢 （prefs.set）。存进
 * zeta.json、重启后读回由中枢的测试管（hub/mobile TestPrefs、hub/settings TestAutoLoadRemoteImagesKey）。 借截图测试的
 * Robolectric 环境，不出图。
 */
class HubPrefsSwitchTest : ShotTest() {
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
                        put("session_sort", SessionSort.Replied.key)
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

    /** 那一行里的开关（整行可点，开没开记在行里的开关上）。 */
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

    /** 中枢里是开着的：开关显示开，点了写回关。 */
    @Test fun onInTheHubShowsOnAndTurnsOff() = flip(stored = true)

    /** 中枢里是关着的：开关显示关，点了写回开。 */
    @Test fun offInTheHubShowsOffAndTurnsOn() = flip(stored = false)

    private fun flip(stored: Boolean) {
        val (runtime, transport) = showSettings(stored)
        if (stored) switch.assertIsOn() else switch.assertIsOff()

        switch.performClick()
        // 开关上的开没开跟着滑块动画走，等滑块滑到头
        settle(1_000)
        runtime.bridge.flush()
        if (stored) switch.assertIsOff() else switch.assertIsOn()
        val patches = transport.calls("prefs.set").map { it.params }
        assertEquals(
            listOf(buildJsonObject { put("auto_load_remote_images", !stored) }),
            patches,
        )
    }
}
