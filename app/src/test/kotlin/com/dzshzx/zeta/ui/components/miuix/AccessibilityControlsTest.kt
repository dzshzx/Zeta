package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.size
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.basic.Text

class AccessibilityControlsTest : ComposeUiTest() {
    @Test
    fun longPressMenuExposesCustomActionToOpenMenu() {
        compose.setContent {
            ZetaTheme {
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
            ZetaTheme {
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
            ZetaTheme {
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
            ZetaTheme {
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

    @Test
    fun disabledDropdownFieldExposesButtonDisabledSemanticsAndBlocksMenu() {
        var picked = ""
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    Column(Modifier.fillMaxWidth()) {
                        DropdownField(
                            title = "认证方式",
                            value = "密钥",
                            options = listOf("密钥", "密码"),
                            onSelect = { picked = it },
                            enabled = false,
                        )
                        DropdownPill(
                            text = "本机",
                            chevronDescription = "切换设备",
                            onClick = { picked = "glass" },
                            enabled = false,
                            elevated = true,
                            modifier = Modifier.testTag("glass-dropdown-disabled"),
                        )
                    }
                }
            }
        }
        compose.waitForIdle()

        val fieldNode = compose.onNodeWithText("密钥").fetchSemanticsNode()
        assertEquals(Role.Button, fieldNode.config.getOrNull(SemanticsProperties.Role))
        assertTrue(SemanticsProperties.Disabled in fieldNode.config)
        assertFalse(SemanticsActions.OnClick in fieldNode.config)
        compose.onNodeWithText("密钥").performClick()
        compose.waitForIdle()
        assertEquals(0, compose.onAllNodesWithText("密码").fetchSemanticsNodes().size)
        assertEquals("", picked)

        val glassNode = compose.onNodeWithTag("glass-dropdown-disabled").fetchSemanticsNode()
        assertEquals(Role.Button, glassNode.config.getOrNull(SemanticsProperties.Role))
        assertTrue(SemanticsProperties.Disabled in glassNode.config)
        assertFalse(SemanticsActions.OnClick in glassNode.config)
        compose.onNodeWithTag("glass-dropdown-disabled").performClick()
        compose.waitForIdle()
        assertEquals("", picked)
    }

    @Test
    fun compactTextFieldForwardsPlaceholderLabelAndHidesOverlayText() {
        compose.setContent {
            ZetaTheme {
                TextField(
                    value = "",
                    onValueChange = {},
                    label = "输入访问令牌",
                    compact = true,
                    password = true,
                    singleLine = true,
                )
            }
        }
        compose.waitForIdle()

        val fieldNode = compose.onNode(hasSetTextAction()).fetchSemanticsNode()
        assertEquals(
            listOf("输入访问令牌"),
            fieldNode.config.getOrNull(SemanticsProperties.ContentDescription),
        )
        val placeholderNode = compose.onNodeWithText("输入访问令牌").fetchSemanticsNode()
        assertTrue(
            "紧凑占位文字应对读屏隐藏",
            SemanticsProperties.HideFromAccessibility in placeholderNode.config,
        )
    }

    @Test
    fun passwordFieldExposesPasswordSemanticsAndSyncsOnRevealToggle() {
        compose.setContent {
            ZetaTheme {
                TextField(
                    value = "secret-token",
                    onValueChange = {},
                    label = "密码",
                    password = true,
                    singleLine = true,
                )
            }
        }
        compose.waitForIdle()

        assertTrue(
            "遮蔽态密码框应暴露 SemanticsProperties.Password",
            SemanticsProperties.Password in
                compose.onNode(hasSetTextAction()).fetchSemanticsNode().config,
        )

        compose.onNodeWithContentDescription(Strings.textFieldReveal()).performClick()
        compose.waitForIdle()
        assertFalse(
            "明文展开态应移除 SemanticsProperties.Password",
            SemanticsProperties.Password in
                compose.onNode(hasSetTextAction()).fetchSemanticsNode().config,
        )

        compose.onNodeWithContentDescription(Strings.textFieldConceal()).performClick()
        compose.waitForIdle()
        assertTrue(
            "重新遮蔽后应恢复 SemanticsProperties.Password",
            SemanticsProperties.Password in
                compose.onNode(hasSetTextAction()).fetchSemanticsNode().config,
        )
    }
}
