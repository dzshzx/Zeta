package com.dzshzx.zeta.ui.chat

import androidx.activity.ComponentDialog
import androidx.compose.ui.test.onAllNodesWithContentDescription
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import org.robolectric.shadows.ShadowDialog

internal fun ComposeUiTest.pressDialogOrActivityBack() = compose.runOnUiThread {
    val dialog = ShadowDialog.getLatestDialog() as? ComponentDialog
    if (dialog?.isShowing == true) dialog.onBackPressedDispatcher.onBackPressed()
    else compose.activity.onBackPressedDispatcher.onBackPressed()
}

internal fun ComposeUiTest.isImageViewerOpen(): Boolean =
    compose
        .onAllNodesWithContentDescription(Strings.chatSaveToGallery())
        .fetchSemanticsNodes()
        .isNotEmpty()

internal fun samplePreviewDiff(path: String, lineText: String): FileDiff =
    FileDiff(
        created = false,
        path = path,
        numbered = true,
        hunks =
            listOf(
                DiffHunk(
                    listOf(
                        DiffLine(
                            kind = DiffKind.Added,
                            text = lineText,
                            newLine = 1,
                        ),
                    ),
                ),
            ),
    )
