package com.dzshzx.zeta.ui.settings

import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasProgressBarRangeInfo
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.update.AppUpdates
import com.dzshzx.zeta.core.update.UpdateManifest
import com.dzshzx.zeta.core.update.UpdateState
import com.dzshzx.zeta.core.update.UpdateStep
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Test

class UpdateCapsuleTest : ComposeUiTest() {
    private val manifest =
        UpdateManifest(
            versionCode = 999,
            versionName = "0.9.9",
            notes = "- 更新说明",
            apk = "Zeta-v0.9.9.apk",
            url = "https://github.com/dzshzx/Zeta/releases/download/v0.9.9/Zeta-v0.9.9.apk",
            size = 1_000L,
            sha256 = "0".repeat(64),
            publishedAt = "2026-12-04T08:00:00Z",
        )

    @Test
    fun downloadFractionGuardsNonPositiveSizeAgainstDivideByZero() {
        assertEquals(0f, downloadFraction(512L, 0L), 0.0001f)
        assertEquals(0f, downloadFraction(512L, -100L), 0.0001f)
        assertEquals(0.5f, downloadFraction(500L, 1_000L), 0.0001f)
        assertEquals(1f, downloadFraction(1_500L, 1_000L), 0.0001f)
    }

    @Test
    fun downloadingStateShowsDeterministicProgressBarPercentAndCancelPill() {
        val updates = AppUpdates.get(app)
        updates.preview(
            enabled = true,
            state = UpdateState.Available(manifest, UpdateStep.Downloading(500L)),
        )
        compose.setContent { ZetaTheme { UpdateScreen(onBack = {}) } }
        compose.waitForIdle()

        compose
            .onNode(hasProgressBarRangeInfo(ProgressBarRangeInfo(0.5f, 0f..1f)))
            .assertIsDisplayed()
        compose
            .onNodeWithText(
                "${Strings.updateDownloading(formatBytes(500L), formatBytes(1_000L))} · 50%",
            )
            .assertIsDisplayed()
        compose
            .onNodeWithText(Strings.commonCancel())
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Button))
            .assertIsDisplayed()
    }

    @Test
    fun verifyingAndInstallingShowSpinnerWithoutFakeActionCapsules() {
        val updates = AppUpdates.get(app)
        updates.preview(
            enabled = true,
            state = UpdateState.Available(manifest, UpdateStep.Verifying),
        )
        compose.setContent { ZetaTheme { UpdateScreen(onBack = {}) } }
        compose.waitForIdle()

        compose.onNodeWithText(Strings.updateVerifying()).assertIsDisplayed()
        compose.onAllNodesWithText(Strings.updateActionInstall()).assertCountEquals(0)

        compose.runOnIdle {
            updates.preview(
                enabled = true,
                state = UpdateState.Available(manifest, UpdateStep.Installing(root = false)),
            )
        }
        compose.waitForIdle()
        compose.onNodeWithText(Strings.updateInstallingSystem()).assertIsDisplayed()
        compose.onAllNodesWithText(Strings.updateActionInstall()).assertCountEquals(0)
    }

    @Test
    fun actionableStepsRenderActionPills() {
        val updates = AppUpdates.get(app)
        updates.preview(
            enabled = true,
            state = UpdateState.Available(manifest, UpdateStep.Ready),
        )
        compose.setContent { ZetaTheme { UpdateScreen(onBack = {}) } }
        compose.waitForIdle()

        val cases =
            listOf(
                UpdateStep.Ready to Strings.updateActionUpdate(),
                UpdateStep.WaitingIdle to Strings.commonCancel(),
                UpdateStep.NeedsPermission to Strings.updateActionAllow(),
                UpdateStep.Downloaded to Strings.updateActionInstall(),
                UpdateStep.Failed("网络异常", retryable = true) to Strings.commonRetry(),
                UpdateStep.Failed("校验失败", retryable = false) to Strings.updateActionReleasePage(),
            )
        for ((step, label) in cases) {
            compose.runOnIdle {
                updates.preview(enabled = true, state = UpdateState.Available(manifest, step))
            }
            compose.waitForIdle()
            compose
                .onNodeWithText(label)
                .assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Button))
                .assertIsDisplayed()
        }
    }
}
