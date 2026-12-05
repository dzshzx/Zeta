package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.basic.Text

/** 长按菜单的读屏自定义操作与分段标签栏禁用态无障碍语义。 */
class AccessibilityControlsTest : ShotTest() {
    @Test
    fun longPressMenuExposesCustomActionToOpenMenu() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        LongPressMenu(
                            entries = listOf(MenuEntry(listOf(MenuItem("复制", onClick = {})))),
                            modifier = Modifier.testTag("long-press-host"),
                        ) {
                            Text("长按内容")
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        val node = compose.onNodeWithTag("long-press-host").fetchSemanticsNode()
        val actions = node.config.getOrNull(SemanticsActions.CustomActions)
        assertNotNull(actions)
        val openAction = actions!!.firstOrNull { it.label == Strings.commonMoreActions() }
        assertNotNull(openAction)
        assertTrue(openAction!!.action())
        compose.waitForIdle()
        compose.onNodeWithText("复制").assertExists()
    }

    @Test
    fun disabledLongPressMenuOmitsCustomAction() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                LongPressMenu(
                    entries = listOf(MenuEntry(listOf(MenuItem("复制", onClick = {})))),
                    enabled = false,
                    modifier = Modifier.testTag("long-press-disabled"),
                ) {
                    Text("禁用内容")
                }
            }
        }
        compose.waitForIdle()
        val node = compose.onNodeWithTag("long-press-disabled").fetchSemanticsNode()
        assertNull(node.config.getOrNull(SemanticsActions.CustomActions))
    }

    @Test
    fun segmentedTabsExposesDisabledSemantics() {
        var selected = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                SegmentedTabs(
                    tabs = listOf("预览", "编辑"),
                    selectedIndex = 0,
                    onSelect = { selected = it },
                    enabled = false,
                    modifier =
                        Modifier.size(width = 180.dp, height = 40.dp).testTag("tabs-disabled"),
                )
            }
        }
        compose.waitForIdle()
        compose.onNodeWithTag("tabs-disabled").assertIsNotEnabled()
        compose.onNodeWithText("编辑").performClick()
        compose.waitForIdle()
        assertEquals(0, selected)
    }

    @Test
    fun segmentedTabsEnabledAllowsSelection() {
        var selected = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                SegmentedTabs(
                    tabs = listOf("预览", "编辑"),
                    selectedIndex = 0,
                    onSelect = { selected = it },
                    enabled = true,
                    modifier =
                        Modifier.size(width = 180.dp, height = 40.dp).testTag("tabs-enabled"),
                )
            }
        }
        compose.waitForIdle()
        compose.onNodeWithTag("tabs-enabled").assertIsEnabled()
        compose.onNodeWithText("编辑").performClick()
        compose.waitForIdle()
        assertEquals(1, selected)
    }
}
