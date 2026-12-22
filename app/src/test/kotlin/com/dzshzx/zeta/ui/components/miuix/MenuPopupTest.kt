package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.offset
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
import org.junit.Assert.assertTrue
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
            ZetaTheme {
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
            ZetaTheme {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        Box(Modifier.align(Alignment.TopCenter).padding(top = 200.dp)) {
                            IconMenuButton(
                                MiuixSymbolIcons.Tune,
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

    @Test
    fun anchoredMenuDynamicallyTracksAnchorRepositionAndResizeWhileOpen() {
        var show by mutableStateOf(false)
        var offsetX by mutableStateOf(24.dp)
        var anchorWidth by mutableStateOf(120.dp)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        Box(Modifier.offset(x = offsetX, y = 200.dp)) {
                            Box(
                                Modifier.size(width = anchorWidth, height = 36.dp)
                                    .testTag("anchor"),
                            )
                            AnchoredMenu(
                                show = show,
                                entries = listOf(MenuEntry(listOf(MenuItem("复制", onClick = {})))),
                                onDismiss = { show = false },
                                coverAnchor = true,
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        show = true
        advanceUi(1000)

        val beforeMenu = compose.onNodeWithText("复制").getBoundsInRoot()

        // 模拟旋转/分屏导致锚点右移且加宽，菜单应实时跟随新锚点而不是停在打开时的静态坐标（P2-01）
        offsetX = 140.dp
        anchorWidth = 220.dp
        advanceUi(600)

        val afterAnchor = compose.onNodeWithTag("anchor").getBoundsInRoot()
        val afterMenu = compose.onNodeWithText("复制").getBoundsInRoot()
        assertTrue(
            "锚点右移后菜单左缘应随之右移 (before=${beforeMenu.left}, after=${afterMenu.left})",
            afterMenu.left > beforeMenu.left + 40.dp,
        )
        assertEquals(
            "锚点居中对齐下菜单中心应跟随新锚点中心",
            (afterAnchor.left + afterAnchor.right).value / 2f,
            (afterMenu.left + afterMenu.right).value / 2f,
            12f,
        )
    }

    @Test
    fun dropdownPreferenceMenuTracksDynamicAnchorShiftWhileOpen() {
        var topOffset by mutableStateOf(120.dp)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        Box(Modifier.offset(y = topOffset)) {
                            DropdownPreference(
                                title = "发送模式",
                                items = listOf("步后发送", "立即打断"),
                                selectedIndex = 0,
                                onSelectedIndexChange = {},
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithText("发送模式").performClick()
        advanceUi(1000)
        val beforeItem = compose.onNodeWithText("立即打断").getBoundsInRoot()

        topOffset = 320.dp
        advanceUi(600)
        val afterItem = compose.onNodeWithText("立即打断").getBoundsInRoot()
        assertTrue(
            "设置行位置变化后下拉菜单应动态跟随 (beforeTop=${beforeItem.top}, afterTop=${afterItem.top})",
            afterItem.top > beforeItem.top + 80.dp,
        )
    }
}
