package com.dzshzx.zeta.ui.settings

import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.update.AppUpdates
import com.dzshzx.zeta.core.update.UpdateManifest
import com.dzshzx.zeta.core.update.UpdateState
import com.dzshzx.zeta.core.update.UpdateStep
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Test

/** 版本更新页从检查态切换到发现新版本时，页面停在顶部显示新版本卡片，不因 key 复用跳到底部当前版本栏。 */
class UpdateScreenScrollTest : ComposeUiTest() {
    @Test
    fun switchingFromCheckingToAvailableStaysAtTop() {
        val updates = AppUpdates.get(app)
        updates.preview(enabled = true, state = UpdateState.Checking)
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) { UpdateScreen(onBack = {}) }
        }
        compose.waitForIdle()

        val longNotes = (1..30).joinToString("\n") { "- 第 $it 条更新说明，用于撑开页面高度以验证滚动位置" }
        val manifest =
            UpdateManifest(
                versionCode = 999,
                versionName = "0.9.9",
                notes = longNotes,
                apk = "Zeta-v0.9.9.apk",
                url = "https://github.com/dzshzx/Zeta/releases/download/v0.9.9/Zeta-v0.9.9.apk",
                size = 12_000_000,
                sha256 = "0".repeat(64),
                publishedAt = "2026-12-04T08:00:00Z",
            )
        compose.runOnIdle {
            updates.preview(
                enabled = true,
                state = UpdateState.Available(manifest, UpdateStep.Ready),
            )
        }
        compose.waitForIdle()

        compose.onNodeWithText("Zeta 0.9.9").assertIsDisplayed()
    }
}
