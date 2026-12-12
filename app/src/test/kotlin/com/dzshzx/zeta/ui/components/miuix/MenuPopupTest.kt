package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpRect
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.glass.GlassPopupDefaults

/**
 * 挂在元素上的玻璃菜单放在哪：元素比菜单窄时和它水平居中，宽时、挂在图标按钮上时和它右边对齐。弹出动画这里验不了： Robolectric
 * 截下的玻璃弹层打开、收起都是一帧之内整个变过去，要在真机上看。
 */
class MenuPopupTest : ComposeUiTest() {
    private fun openMenu(width: Dp, align: Alignment = Alignment.TopCenter): Pair<DpRect, DpRect> {
        var show by mutableStateOf(false)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        Box(Modifier.align(align).padding(top = 200.dp, start = 16.dp)) {
                            Box(Modifier.size(width = width, height = 36.dp).testTag("anchor"))
                            AnchoredMenu(
                                show = show,
                                entries = listOf(MenuEntry(listOf(MenuItem("复制", onClick = {})))),
                                onDismiss = { show = false },
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        show = true
        advanceUi(1000)
        return compose.onNodeWithTag("anchor").getBoundsInRoot() to
            compose.onNodeWithText("复制").getBoundsInRoot()
    }

    @Test
    fun centeredOnNarrowAnchor() {
        val (anchor, menu) = openMenu(120.dp)
        assertEquals((anchor.left + anchor.right).value / 2, (menu.left + menu.right).value / 2, 1f)
    }

    @Test
    fun clampedToSafeMarginNearLeftEdge() {
        val (_, menu) = openMenu(110.dp, Alignment.TopStart)
        assertEquals(
            (GlassPopupDefaults.SafeMargin + GlassPopupDefaults.ItemPressInset).value,
            menu.left.value,
            1f,
        )
    }

    @Test
    fun rightAlignedOnWideAnchor() {
        val (anchor, menu) = openMenu(320.dp)
        assertEquals((anchor.right - GlassPopupDefaults.ItemPressInset).value, menu.right.value, 1f)
    }

    @Test
    fun rightAlignedOnIconButton() {
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        Box(Modifier.align(Alignment.TopCenter).padding(top = 200.dp)) {
                            IconMenuButton(
                                MiuixSymbolIcons.Sort1,
                                "排序",
                                listOf(MenuEntry(listOf(MenuItem("复制", onClick = {})))),
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithContentDescription("排序").performClick()
        advanceUi(1000)
        val anchor = compose.onNodeWithContentDescription("排序").getBoundsInRoot()
        val menu = compose.onNodeWithText("复制").getBoundsInRoot()
        assertEquals(anchor.right.value, menu.right.value, GlassPopupDefaults.ItemPressInset.value)
    }
}
