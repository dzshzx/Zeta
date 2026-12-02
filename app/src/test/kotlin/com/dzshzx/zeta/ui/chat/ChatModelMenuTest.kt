package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.FakeCore
import com.dzshzx.zeta.core.awaitCore
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.shots.modelMenuHub
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** 聊天页顶栏的模型菜单：在「更多模型」里选旧版本。借截图测试的 Robolectric 环境，不出图；菜单的样子见 ModelMenuShots。 */
class ChatModelMenuTest : ShotTest() {
    /** 在「更多模型」里点一个旧版本：这个对话换成它，菜单收起。 */
    @Test
    fun choosingAnOlderModel() {
        val hub = modelMenuHub(app)
        val core = FakeCore().install(hub)
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ChatScreen(
                    hub = hub,
                    onOpenPane = {},
                    onOpenSettings = {},
                    onOpenInstall = {},
                    onOpenLogin = {},
                )
            }
        }
        compose.tap("Claude · Opus 5.5")
        compose.tap(Strings.settingsModelMore())
        compose.tap("Opus 4.7")
        assertEquals("claude-opus-4-7", core.next("conv.model").str("value"))
        awaitCore { hub.current.model == "claude-opus-4-7" }
        compose.waitForIdle()
        assertTrue(
            "顶栏换成 Opus 4.7",
            runCatching { compose.onNodeWithText("Claude · Opus 4.7").fetchSemanticsNode() }
                .isSuccess,
        )
        assertTrue("菜单收起了", compose.onAllNodesWithText("Opus 4.6").fetchSemanticsNodes().isEmpty())
    }
}
