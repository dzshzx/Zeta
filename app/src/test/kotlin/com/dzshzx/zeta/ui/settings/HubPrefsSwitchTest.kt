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
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.hub.ConfigHubBridge
import com.dzshzx.zeta.core.hub.HubPrefs
import com.dzshzx.zeta.core.hub.HubPrefsPatch
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import java.util.concurrent.CopyOnWriteArrayList
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * 设置首页里归属中枢的开关（以「自动加载网络图片」为例）：打开设置时向中枢要一次偏好（prefs），开关照中枢给的值显示；点一下把新值写回中枢 （prefs.set）。存进
 * zeta.json、重启后读回由中枢的测试管（hub/mobile TestPrefs、hub/settings TestAutoLoadRemoteImagesKey）。 借截图测试的
 * Robolectric 环境，不出图。
 */
class HubPrefsSwitchTest : ShotTest() {
    /** 假的中枢偏好：要偏好时答 [stored]，写偏好时记下补丁。别的配置请求交给 [FakeCore]。 */
    private class HubPrefsStub(
        private val hub: com.dzshzx.zeta.core.ConversationHub,
        var stored: Boolean,
    ) : ConfigHubBridge by FakeCore() {
        val patches = CopyOnWriteArrayList<HubPrefsPatch>()

        override fun refreshPrefs() {
            val prefs =
                HubPrefs(
                    dark = null,
                    autoLoadRemoteImages = stored,
                    autoUpdateCheck = true,
                    updateCheckedAt = 0L,
                    updateNotified = 0,
                    sessionSort = SessionSort.Replied,
                )
            MainHandler().post { hub.applyHubPrefs(prefs) }
        }

        override fun setPrefs(patch: HubPrefsPatch) {
            patches += patch
            patch.autoLoadRemoteImages?.let { stored = it }
        }
    }

    private fun showSettings(stored: Boolean): HubPrefsStub {
        val hub = Fixtures.readyHub(app)
        val stub = HubPrefsStub(hub, stored)
        hub.attachConfigBridge(stub)
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                SettingsScreen(hub = hub, onBack = {}, onOpenLinux = {})
            }
        }
        compose.scrollListTo(Strings.settingsHomeAutoLoadImages())
        return stub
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
        val stub = showSettings(stored)
        if (stored) switch.assertIsOn() else switch.assertIsOff()

        switch.performClick()
        // 开关上的开没开跟着滑块动画走，等滑块滑到头
        settle(1_000)
        if (stored) switch.assertIsOff() else switch.assertIsOn()
        assertEquals(listOf(HubPrefsPatch(autoLoadRemoteImages = !stored)), stub.patches)
    }
}
