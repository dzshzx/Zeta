package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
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
}
