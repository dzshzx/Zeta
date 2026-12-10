package com.dzshzx.zeta.ui.components.miuix

import androidx.activity.compose.BackHandler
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
import androidx.compose.ui.test.longClick
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

/** 菜单开着时按系统返回键：只收起菜单，页面自己的返回不触发。借截图测试的 Robolectric 环境，不出图。 */
class MenuBackTest : ComposeUiTest() {
    @Test
    fun backClosesMenuNotPage() {
        var pageBacks = 0
        val menu = openMenu(listOf(MenuEntry(listOf(MenuItem("复制", onClick = {}))))) { pageBacks++ }
        assertEquals(1, placed("复制"))
        pressBack()
        assertFalse("返回键没有收起菜单", menu.show)
        assertEquals("返回键落到了页面上", 0, pageBacks)
    }

    /** 二级菜单开着时：先收起二级菜单，一级菜单还在；再按一次才收起一级菜单。 */
    @Test
    fun backClosesSecondaryFirst() {
        var pageBacks = 0
        val child = listOf(MenuEntry(listOf(MenuItem("子项", onClick = {}))))
        val menu =
            openMenu(listOf(MenuEntry(listOf(MenuItem("更多选项", children = child))))) {
                pageBacks++
            }
        compose.tap("更多选项")
        settle(1000)
        assertEquals(1, placed("子项"))
        pressBack()
        assertEquals("返回键没有收起二级菜单", 0, placed("子项"))
        assertEquals("返回键把一级菜单也收起了", true, menu.show)
        pressBack()
        assertFalse(menu.show)
        assertEquals(0, pageBacks)
    }

    /** LongPressMenu 展开中被禁用后 expanded 清零，重新启用不会凭空弹出。 */
    @Test
    fun longPressMenuClearsExpandedWhenDisabled() {
        var enabled by mutableStateOf(true)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        LongPressMenu(
                            entries = listOf(MenuEntry(listOf(MenuItem("删除", onClick = {})))),
                            enabled = enabled,
                            modifier = Modifier.align(Alignment.TopCenter).padding(top = 200.dp),
                        ) {
                            Box(Modifier.size(width = 120.dp, height = 48.dp).testTag("target"))
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithTag("target").performTouchInput { longClick() }
        settle(1000)
        assertEquals("长按后应弹出菜单", 1, placed("删除"))

        enabled = false
        settle(1000)
        assertEquals("禁用后菜单应收起", 0, placed("删除"))

        enabled = true
        settle(1000)
        assertEquals("重新启用后不应凭空弹出菜单", 0, placed("删除"))
    }

    private class MenuState {
        var show by mutableStateOf(false)
    }

    private fun pressBack() {
        compose.runOnUiThread { compose.activity.onBackPressedDispatcher.onBackPressed() }
        settle(1000)
    }

    private fun openMenu(entries: List<MenuEntry>, onPageBack: () -> Unit): MenuState {
        val menu = MenuState()
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                BackHandler(onBack = onPageBack)
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        Box(Modifier.align(Alignment.TopCenter).padding(top = 200.dp)) {
                            Box(Modifier.size(width = 120.dp, height = 36.dp))
                            AnchoredMenu(
                                show = menu.show,
                                entries = entries,
                                onDismiss = { menu.show = false },
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        menu.show = true
        settle(1000)
        return menu
    }
}
