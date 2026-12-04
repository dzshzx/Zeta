package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertSame
import org.junit.Test
import top.yukonga.miuix.kmp.blur.Backdrop

/**
 * 毛玻璃背景传递与顶栏文字按钮的确定性契约测试：
 * - 保证 MiuixPage / PageTopBar 顶栏槽拿到与内容区同一份页面背景，不因漏包 PageBlurHost 静默退化成实底；
 * - 保证在 PageBlurHost 下脱离顶栏的玻璃 IconActionButton 自动拿到 LocalPageBackdrop 且正常响应点击；
 * - 保证 TopBarTextButton 的 busy 态保持原宽并拦截点击。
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
    fun topBarTextButtonBusyKeepsWidthAndBlocksClicks() {
        val busy = mutableStateOf(false)
        var clicks = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                TopBarTextButton(text = "保存", onClick = { clicks++ }, busy = busy.value)
            }
        }
        compose.waitForIdle()
        val idleWidth = compose.onNodeWithText("保存").fetchSemanticsNode().boundsInRoot.width
        compose.onNodeWithText("保存").performClick()
        compose.waitForIdle()
        assertEquals(1, clicks)

        busy.value = true
        compose.waitForIdle()
        val busyWidth = compose.onNodeWithText("保存").fetchSemanticsNode().boundsInRoot.width
        compose.onNodeWithText("保存").performClick()
        compose.waitForIdle()

        assertEquals("busy 态按钮宽度应与常态一致", idleWidth, busyWidth, 0.5f)
        assertEquals("busy 态点击不应触发回调", 1, clicks)
    }
}
