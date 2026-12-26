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

/** 挂在元素上的纯实色下拉菜单定位契约：窄锚水平居中，宽锚或行尾图标按钮右对齐，贴近屏边时收缩至安全边距。 */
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
        assertEquals(PopupSafeMargin.value, menu.left.value, 1f)
    }

    @Test
    fun rightAlignedOnWideAnchor() {
        val (anchor, menu) = openMenu(320.dp)
        assertEquals(anchor.right.value, menu.right.value, 1f)
    }

    @Test
    fun rightAlignedOnIconButton() {
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        Box(Modifier.align(Alignment.TopCenter).padding(top = 200.dp)) {
                            RowMoreMenu(
                                contentDescription = "排序",
                                entries = listOf(MenuEntry(listOf(MenuItem("复制", onClick = {})))),
                                modifier = Modifier.testTag("anchor"),
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithContentDescription("排序").performClick()
        advanceUi(1000)
        // RowMoreMenu 视觉按钮为 40dp 贴右，FlatIconButton 透明热区 48dp 向右扩出 4dp；对齐基准为视觉锚点。
        val anchor = compose.onNodeWithTag("anchor").getBoundsInRoot()
        val menu = compose.onNodeWithText("复制").getBoundsInRoot()
        assertEquals(anchor.right.value, menu.right.value, 2f)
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

    @Test
    fun lazyAnchoredMenuSkipsEntriesUntilOpenedAndUnmountsAfterExit() {
        var show by mutableStateOf(false)
        var buildCount = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        Box(Modifier.align(Alignment.TopCenter).padding(top = 200.dp)) {
                            Box(Modifier.size(width = 120.dp, height = 36.dp).testTag("anchor"))
                            AnchoredMenu(
                                show = show,
                                entries = {
                                    buildCount++
                                    listOf(MenuEntry(listOf(MenuItem("延迟项", onClick = {}))))
                                },
                                onDismiss = { show = false },
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        assertEquals("未打开前不应求值延迟 entries()", 0, buildCount)
        assertEquals("未打开前不应挂载弹层节点", 0, placed("延迟项"))

        show = true
        advanceUi(600)
        assertTrue("打开后应求值延迟 entries()", buildCount >= 1)
        assertEquals("打开后应显示菜单项", 1, placed("延迟项"))

        show = false
        advanceUi(400)
        assertEquals("退场结束后应卸载弹层节点", 0, placed("延迟项"))
    }

    @Test
    fun anchoredMenuReentryDuringExitRecovers() {
        var show by mutableStateOf(false)
        var clicks = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        Box(Modifier.align(Alignment.TopCenter).padding(top = 200.dp)) {
                            Box(Modifier.size(width = 120.dp, height = 36.dp))
                            AnchoredMenu(
                                show = show,
                                entries =
                                    listOf(
                                        MenuEntry(
                                            listOf(MenuItem("重入项", onClick = { clicks++ })),
                                        ),
                                    ),
                                onDismiss = { show = false },
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        show = true
        advanceUi(500)
        assertEquals(1, placed("重入项"))

        // 开始退场，但在 140ms 退场结束前重新打开
        show = false
        advanceUi(48)
        show = true
        advanceUi(600)
        assertEquals("退场中途重入后菜单应保持挂载且可见", 1, placed("重入项"))
        compose.onNodeWithText("重入项").performClick()
        advanceUi(400)
        assertEquals("重入后点击菜单项应正常触发回调", 1, clicks)
    }

    @Test
    fun coverAnchorMenuMatchesAnchorWidth() {
        var show by mutableStateOf(false)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        Box(Modifier.align(Alignment.TopCenter).padding(top = 200.dp)) {
                            Box(Modifier.size(width = 240.dp, height = 36.dp).testTag("anchor"))
                            AnchoredMenu(
                                show = show,
                                entries = listOf(MenuEntry(listOf(MenuItem("覆盖项", onClick = {})))),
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
        advanceUi(600)
        val anchor = compose.onNodeWithTag("anchor").getBoundsInRoot()
        val menu = compose.onNodeWithText("覆盖项").getBoundsInRoot()
        val anchorWidth = (anchor.right - anchor.left).value
        val menuWidth = (menu.right - menu.left).value
        assertTrue(
            "coverAnchor=true 时菜单宽度应至少覆盖锚点宽度 (anchor=$anchorWidth, menu=$menuWidth)",
            menuWidth >= anchorWidth - 2f,
        )
    }
}
