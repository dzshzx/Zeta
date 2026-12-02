package com.dzshzx.zeta.ui.overlay

import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.OverlayPhase
import com.dzshzx.zeta.shots.FakeOverlayFocus
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.NoCapsuleControls
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Test

/** 展开的状态胶囊上有哪些按钮。借截图测试的 Robolectric 环境，不出图；胶囊的样子和外部入口那种见 CapsuleShots。 */
class StatusCapsuleTest : ShotTest() {
    /** Zeta 里的对话展开后有“补充”和可点开的对话标题（外部入口操作手机时两样都没有，见 CapsuleShots.bridgeClient）。 */
    @Test
    fun conversationHasSupplementAndTitle() {
        Fixtures.readyHub(app)
        val expanded =
            CapsuleState().apply {
                focus = FakeOverlayFocus(OverlayPhase.RUNNING, step = "在后台操作相册", thought = "")
                shown = true
                this.expanded = true
            }
        compose.setContent {
            ZetaTheme(windowBackdrop = false) { StatusCapsule(expanded, NoCapsuleControls) }
        }
        compose.onNodeWithContentDescription(Strings.overlaySupplement()).assertExists()
        compose.onNodeWithText("整理相册里的截图").assertExists()
    }
}
