package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Test
import top.yukonga.miuix.kmp.basic.IconButton
import top.yukonga.miuix.kmp.basic.TabRowWithContour
import top.yukonga.miuix.kmp.theme.LocalContentColor

/**
 * Miuix `0.9.5-rc07` 的上游真缺陷金丝雀（见 `ui/components/miuix/` 目录）。 这里断言缺口还在：升级 Miuix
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
}
