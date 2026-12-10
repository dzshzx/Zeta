package com.dzshzx.zeta.ui.settings

import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.PermissionId
import com.dzshzx.zeta.core.PermissionStatus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.StatusTone
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** 验证设置首页「权限健康」入口的警示色调判定与读屏状态语义。 */
class PermissionHealthEntryTest : ComposeUiTest() {
    private fun item(id: PermissionId, status: PermissionStatus) =
        PermissionItem(
            id = id,
            title = id.name,
            summary = "",
            status = status,
            value = status.name,
            rootFixable = false,
        )

    @Test
    fun summaryToneReflectsHighestSeverity() {
        assertNull(
            permissionHealthSummaryTone(
                listOf(
                    item(PermissionId.Root, PermissionStatus.Ready),
                    item(PermissionId.Battery, PermissionStatus.Checking),
                ),
            ),
        )
        assertEquals(
            StatusTone.Warning,
            permissionHealthSummaryTone(
                listOf(
                    item(PermissionId.Root, PermissionStatus.Ready),
                    item(PermissionId.Battery, PermissionStatus.Attention),
                ),
            ),
        )
        assertEquals(
            StatusTone.Error,
            permissionHealthSummaryTone(
                listOf(
                    item(PermissionId.Battery, PermissionStatus.Attention),
                    item(PermissionId.Notifications, PermissionStatus.Missing),
                ),
            ),
        )
    }

    @Test
    fun permissionHealthRowExposesIssueStateDescription() {
        val items =
            listOf(
                item(PermissionId.Root, PermissionStatus.Ready),
                item(PermissionId.Notifications, PermissionStatus.Missing),
                item(PermissionId.Battery, PermissionStatus.Attention),
            )
        compose.setContent {
            ZetaTheme(windowBackdrop = false) { PermissionHealthRow(items = items, onOpen = {}) }
        }
        compose.waitForIdle()

        compose
            .onNodeWithText(Strings.settingsPermTitle())
            .assert(
                SemanticsMatcher.expectValue(
                    SemanticsProperties.StateDescription,
                    Strings.settingsHomeIssues(2),
                ),
            )
    }

    @Test
    fun permissionHealthRowExposesHealthyStateDescription() {
        val items = listOf(item(PermissionId.Root, PermissionStatus.Ready))
        compose.setContent {
            ZetaTheme(windowBackdrop = false) { PermissionHealthRow(items = items, onOpen = {}) }
        }
        compose.waitForIdle()

        compose
            .onNodeWithText(Strings.settingsPermTitle())
            .assert(
                SemanticsMatcher.expectValue(
                    SemanticsProperties.StateDescription,
                    Strings.settingsHomeHealthy(),
                ),
            )
    }
}
