package com.dzshzx.zeta.ui.components.miuix

import android.view.WindowInsetsController
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.DialogWindowProvider
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Test
import top.yukonga.miuix.kmp.basic.IconButton
import top.yukonga.miuix.kmp.basic.TabRowWithContour
import top.yukonga.miuix.kmp.theme.LocalContentColor
import top.yukonga.miuix.kmp.window.WindowDialog

/**
 * Miuix `0.9.5-rc06` 的上游真缺陷金丝雀（见 `ui/components/miuix/` 目录）。 这里断言缺口还在：升级 Miuix
 * 后哪条失败，说明上游已经补上，删掉对应的本地薄壳，再删掉这条断言。
 */
class MiuixGapsTest : ComposeUiTest() {
    @Test
    fun iconButtonLeavesDisabledLookToCaller() {
        var inner = Color.Unspecified
        var outer = Color.Unspecified
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                outer = LocalContentColor.current
                IconButton(onClick = {}, enabled = false, modifier = Modifier.testTag("button")) {
                    inner = LocalContentColor.current
                }
            }
        }
        compose.waitForIdle()
        assertEquals("Miuix 的 IconButton 已经给禁用的内容换色：删掉 IconActionButton 里的 tint 换色", outer, inner)
        compose
            .onNodeWithTag("button")
            .assert(
                SemanticsMatcher("不能点时没有按钮角色") { SemanticsProperties.Role !in it.config },
            )
    }

    @Test
    fun tabRowWithContourIgnoresCallerWidth() {
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.width(300.dp)) {
                    TabRowWithContour(
                        tabs = listOf("A", "B"),
                        selectedTabIndex = 0,
                        onTabSelected = {},
                        modifier = Modifier.width(100.dp).testTag("tabs"),
                    )
                }
            }
        }
        val bounds = compose.onNodeWithTag("tabs").getUnclippedBoundsInRoot()
        assertEquals(
            "Miuix 的 TabRowWithContour 已经照调用方给的宽度排：SegmentedTabs 去掉外面那层 Box，modifier 直接交给它",
            300f,
            (bounds.right - bounds.left).value,
            0.5f,
        )
    }

    @Test
    fun windowDialogDoesNotSyncDarkSystemBarsInRc06() {
        var dialogWindow: android.view.Window? = null
        compose.setContent {
            ZetaTheme(darkTheme = true) {
                WindowDialog(show = true, onDismissRequest = {}) {
                    dialogWindow = (LocalView.current.parent as? DialogWindowProvider)?.window
                }
            }
        }
        compose.waitForIdle()
        val appearance = dialogWindow?.insetsController?.systemBarsAppearance
        assertNotNull("WindowDialog 应挂载在 DialogWindowProvider 下", appearance)
        val mask =
            WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS or
                WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS
        assertNotEquals(
            "上游 Miuix PR #534 已合入并自动同步深色系统栏：删掉 Dialogs.kt 的 SyncDialogSystemBarsAppearance() 垫片",
            0,
            appearance!! and mask,
        )
    }
}
