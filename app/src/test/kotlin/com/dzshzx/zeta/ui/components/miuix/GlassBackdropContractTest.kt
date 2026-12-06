package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Column
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.blur.Backdrop

/**
 * 毛玻璃背景传递与图标按钮忙态的确定性契约测试：
 * - 保证 MiuixPage / PageTopBar 顶栏槽拿到与内容区同一份页面背景，不因漏包 PageBlurHost 静默退化成实底；
 * - 保证在 PageBlurHost 下脱离顶栏的玻璃 IconActionButton 自动拿到 LocalPageBackdrop 且正常响应点击；
 * - 保证 IconActionButton 的 busy 态保持原尺寸并拦截点击。
 */
class GlassBackdropContractTest : ShotTest() {
    @Test
    fun miuixPageTopBarActionsReceiveSameBackdropAsContent() {
        var topBarBackdrop: Backdrop? = null
        var contentBackdrop: Backdrop? = null
        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                MiuixPage(
                    title = "测试页",
                    onBack = {},
                    actions = { topBarBackdrop = LocalPageBackdrop.current },
                ) {
                    item { contentBackdrop = LocalPageBackdrop.current }
                }
            }
        }
        compose.waitForIdle()

        assertNotNull("开启毛玻璃时内容区应有页面背景", contentBackdrop)
        assertNotNull("MiuixPage 顶栏 actions 槽应能读到页面背景（供顶栏菜单毛玻璃使用）", topBarBackdrop)
        assertSame("顶栏 actions 槽与内容区应共享同一份页面背景", contentBackdrop, topBarBackdrop)
    }

    @Test
    fun standaloneGlassIconActionButtonUsesPageBackdropFromHost() {
        var hostBackdrop: Backdrop? = null
        var clicks = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val backdrop = rememberPageBackdrop()
                PageBlurHost(backdrop) {
                    hostBackdrop = LocalPageBackdrop.current
                    IconActionButton(
                        icon = ZetaIcons.ArrowDown,
                        contentDescription = "回到底部",
                        glass = true,
                        onClick = { clicks++ },
                    )
                }
            }
        }
        compose.waitForIdle()

        assertNotNull("PageBlurHost 内应能拿到页面背景供脱离顶栏的玻璃圆钮使用", hostBackdrop)
        compose.onNodeWithContentDescription("回到底部").performClick()
        compose.waitForIdle()
        assertEquals(1, clicks)
    }

    @Test
    fun iconActionButtonBusyKeepsSizeAndBlocksClicks() {
        val busy = mutableStateOf(false)
        var clicks = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                IconActionButton(
                    icon = MiuixSymbolIcons.Ok,
                    contentDescription = "保存",
                    busy = busy.value,
                    onClick = { clicks++ },
                )
            }
        }
        compose.waitForIdle()
        val idleWidth =
            compose.onNodeWithContentDescription("保存").fetchSemanticsNode().boundsInRoot.width
        compose.onNodeWithContentDescription("保存").performClick()
        compose.waitForIdle()
        assertEquals(1, clicks)

        busy.value = true
        compose.waitForIdle()
        val busyWidth =
            compose.onNodeWithContentDescription("保存").fetchSemanticsNode().boundsInRoot.width
        compose.onNodeWithContentDescription("保存").performClick()
        compose.waitForIdle()

        assertEquals("busy 态按钮宽度应与常态一致", idleWidth, busyWidth, 0.5f)
        assertEquals("busy 态点击不应触发回调", 1, clicks)
    }

    @Test
    fun glassIconActionButtonDisabledAndBusyClearClickSemantics() {
        val enabled = mutableStateOf(true)
        val busy = mutableStateOf(false)
        var clicks = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                CompositionLocalProvider(LocalInGlassTopBar provides true) {
                    IconActionButton(
                        icon = MiuixSymbolIcons.Ok,
                        contentDescription = "保存",
                        enabled = enabled.value,
                        busy = busy.value,
                        onClick = { clicks++ },
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithContentDescription("保存").performClick()
        compose.waitForIdle()
        assertEquals(1, clicks)

        enabled.value = false
        compose.waitForIdle()
        val disabledNode = compose.onNodeWithContentDescription("保存").fetchSemanticsNode()
        assertTrue("禁用态应标记 Disabled 语义", SemanticsProperties.Disabled in disabledNode.config)
        assertFalse("玻璃圆钮禁用态不应残留 OnClick 语义", SemanticsActions.OnClick in disabledNode.config)

        enabled.value = true
        busy.value = true
        compose.waitForIdle()
        val busyNode = compose.onNodeWithContentDescription("保存").fetchSemanticsNode()
        assertTrue("忙态应标记 Disabled 语义", SemanticsProperties.Disabled in busyNode.config)
        assertFalse("玻璃圆钮忙态不应残留 OnClick 语义", SemanticsActions.OnClick in busyNode.config)
        assertEquals("禁用和忙态都不应触发回调", 1, clicks)
    }

    @Test
    fun pageTopBarGlassControlsSampleEdgeBarBackdropInSeries() {
        var pageBackdrop: Backdrop? = null
        var navEffectiveBackdrop: Backdrop? = null
        var actionEffectiveBackdrop: Backdrop? = null
        var actionPageBackdrop: Backdrop? = null
        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val recorded = rememberPageBackdrop()
                pageBackdrop = recorded
                PageTopBar(
                    title = "顶栏串联验证",
                    isContentScrolled = true,
                    backdrop = recorded,
                    navigationIcon = { navEffectiveBackdrop = currentGlassBackdrop() },
                    actions = {
                        actionEffectiveBackdrop = currentGlassBackdrop()
                        actionPageBackdrop = LocalPageBackdrop.current
                    },
                )
            }
        }
        compose.waitForIdle()

        assertNotNull("测试环境开启毛玻璃后应有页面背景", pageBackdrop)
        assertNotNull("顶栏左侧槽应拿到边栏合成背景", navEffectiveBackdrop)
        assertNotNull("顶栏右侧槽应拿到边栏合成背景", actionEffectiveBackdrop)
        assertNotSame("顶栏左侧玻璃按钮必须串联采样边栏合成背景而非原始页面图", pageBackdrop, navEffectiveBackdrop)
        assertNotSame("顶栏右侧玻璃按钮必须串联采样边栏合成背景而非原始页面图", pageBackdrop, actionEffectiveBackdrop)
        assertSame("顶栏左右两侧按钮应共享同一份边栏合成背景", navEffectiveBackdrop, actionEffectiveBackdrop)
        assertSame("顶栏内的 LocalPageBackdrop 仍应指向原始页面背景供弹出菜单使用", pageBackdrop, actionPageBackdrop)
    }

    @Test
    fun glassSearchFieldExpandedUsesIconCancelButtonNotText() {
        val expanded = mutableStateOf(true)
        var cancelled = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                GlassSearchField(
                    query = "",
                    onQueryChange = {},
                    expanded = expanded.value,
                    onExpandedChange = { expanded.value = it },
                    label = "搜索对话",
                    cancelDescription = "取消搜索",
                    onCancel = {
                        cancelled++
                        expanded.value = false
                    },
                    glass = true,
                )
            }
        }
        compose.waitForIdle()

        compose.onNodeWithContentDescription("取消搜索").performClick()
        compose.waitForIdle()
        assertEquals("点击图标取消钮应触发取消回调", 1, cancelled)
        assertFalse("取消后应退出展开态", expanded.value)
    }

    @Test
    fun dialogOptionRowDistinguishesRadioAndCheckboxSemantics() {
        val radioPicked = mutableStateOf(false)
        val checkboxPicked = mutableStateOf(false)
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Column {
                    DialogOptionRow(
                        title = "单选项",
                        checked = radioPicked.value,
                        onCheckedChange = { radioPicked.value = it },
                        kind = DialogOptionKind.Radio,
                    )
                    DialogOptionRow(
                        title = "多选项",
                        checked = checkboxPicked.value,
                        onCheckedChange = { checkboxPicked.value = it },
                        kind = DialogOptionKind.Checkbox,
                        showDivider = true,
                    )
                }
            }
        }
        compose.waitForIdle()

        val radioBefore = compose.onNodeWithText("单选项").fetchSemanticsNode()
        assertEquals(Role.RadioButton, radioBefore.config[SemanticsProperties.Role])
        assertEquals(false, radioBefore.config[SemanticsProperties.Selected])

        val checkBefore = compose.onNodeWithText("多选项").fetchSemanticsNode()
        assertEquals(Role.Checkbox, checkBefore.config[SemanticsProperties.Role])
        assertEquals(ToggleableState.Off, checkBefore.config[SemanticsProperties.ToggleableState])

        compose.onNodeWithText("单选项").performClick()
        compose.onNodeWithText("多选项").performClick()
        compose.waitForIdle()

        assertTrue("点击单选行后应变为选中", radioPicked.value)
        assertTrue("点击多选行后应变为勾选", checkboxPicked.value)
        assertEquals(
            ToggleableState.On,
            compose
                .onNodeWithText("多选项")
                .fetchSemanticsNode()
                .config[SemanticsProperties.ToggleableState],
        )
    }
}
