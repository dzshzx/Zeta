package com.dzshzx.zeta.ui.settings

import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.update.UpdateStep
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.miuix.CapsuleLook
import com.dzshzx.zeta.ui.components.miuix.ProgressCapsule
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** 验证更新进度胶囊的除零防护与不可点时不附加按钮语义。 */
class UpdateCapsuleTest : ComposeUiTest() {
    @Test
    fun capsuleGuardsNonPositiveSizeAgainstDivideByZero() {
        val (zeroLabel, zeroLook, zeroProgress) = capsule(UpdateStep.Downloading(512L), 0L)
        assertEquals("0%", zeroLabel)
        assertEquals(CapsuleLook.Loading, zeroLook)
        assertEquals(0f, zeroProgress, 0.0001f)

        val (negLabel, negLook, negProgress) = capsule(UpdateStep.Downloading(512L), -100L)
        assertEquals("0%", negLabel)
        assertEquals(CapsuleLook.Loading, negLook)
        assertEquals(0f, negProgress, 0.0001f)

        val (okLabel, okLook, okProgress) = capsule(UpdateStep.Downloading(500L), 1000L)
        assertEquals("50%", okLabel)
        assertEquals(CapsuleLook.Loading, okLook)
        assertEquals(0.5f, okProgress, 0.0001f)
    }

    @Test
    fun nonClickableCapsuleOmitsButtonSemantics() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ProgressCapsule(
                    text = "核对",
                    look = CapsuleLook.Loading,
                    progress = 1f,
                    onClick = null,
                )
            }
        }
        compose.waitForIdle()

        val node = compose.onNodeWithText("核对")
        node.assert(SemanticsMatcher.keyNotDefined(SemanticsProperties.Role))
        node.assert(SemanticsMatcher.keyNotDefined(SemanticsActions.OnClick))
    }

    @Test
    fun clickableCapsuleHasButtonSemanticsAndHandlesClick() {
        var clicked = false
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ProgressCapsule(
                    text = "更新",
                    look = CapsuleLook.Idle,
                    progress = 0f,
                    onClick = { clicked = true },
                )
            }
        }
        compose.waitForIdle()

        val node = compose.onNodeWithText("更新")
        node.assert(SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Button))
        node.performClick()
        assertTrue(clicked)
    }
}
