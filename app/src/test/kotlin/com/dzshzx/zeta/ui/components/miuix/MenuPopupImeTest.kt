package com.dzshzx.zeta.ui.components.miuix

import android.view.View
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.dp
import androidx.core.graphics.Insets
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import com.dzshzx.zeta.shots.ShotTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

/**
 * 键盘开着时挂在输入栏 + 号上的菜单整块在 + 号上方（各项的中心都比 + 号的中心高）、不被键盘盖住：Miuix
 * 的弹层只避开状态栏和导航栏，菜单往下展开会被键盘盖住，[AnchoredMenu] 让出键盘的高度。 键盘的高度照系统派给窗口的 IME insets 注入。借截图测试的 Robolectric
 * 环境，不出图。键盘真的弹出来、输入栏跟着上移、点 + 号键盘不收起， 在模拟器上验（tools/phone-tests/ime-menu.sh）。
 */
class MenuPopupImeTest : ShotTest() {
    @Test
    fun menuOpensAboveTheAnchorWhenTheKeyboardIsUp() {
        var show by mutableStateOf(false)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        // 屏高 817dp、键盘 360dp：+ 号在键盘上沿上方一点，它下面窗口里还空着，没有键盘时菜单会往下展开
                        Box(Modifier.padding(top = 400.dp, start = 16.dp)) {
                            Box(Modifier.size(36.dp).testTag("plus"))
                            AnchoredMenu(
                                show = show,
                                entries =
                                    listOf(
                                        MenuEntry(
                                            ROWS.dropLast(1).map { MenuItem(it, onClick = {}) },
                                        ),
                                        MenuEntry(listOf(MenuItem(ROWS.last(), onClick = {}))),
                                    ),
                                onDismiss = { show = false },
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        val keyboardPx = with(compose.density) { KEYBOARD.roundToPx() }
        compose.runOnUiThread {
            val content = compose.activity.findViewById<View>(android.R.id.content)
            val insets =
                WindowInsetsCompat.Builder()
                    .setInsets(WindowInsetsCompat.Type.ime(), Insets.of(0, 0, 0, keyboardPx))
                    .setVisible(WindowInsetsCompat.Type.ime(), true)
                    .build()
            ViewCompat.dispatchApplyWindowInsets(content, insets)
        }
        show = true
        settle(1000)
        val plus = compose.onNodeWithTag("plus").getBoundsInRoot()
        val keyboardTop = compose.onRoot().getBoundsInRoot().bottom - KEYBOARD
        assertTrue("+ 号在键盘上方：${plus.bottom} < $keyboardTop", plus.bottom < keyboardTop)
        for (row in ROWS) {
            val bounds = compose.onNodeWithText(row).getBoundsInRoot()
            val center = (bounds.top + bounds.bottom) / 2
            val plusCenter = (plus.top + plus.bottom) / 2
            assertTrue("「$row」在 + 号上方：$center < $plusCenter", center < plusCenter)
            assertTrue(
                "「$row」没被键盘盖住：${bounds.bottom} <= $keyboardTop",
                bounds.bottom <= keyboardTop,
            )
        }
    }

    private companion object {
        val KEYBOARD = 360.dp

        /** 输入栏附件菜单的几项（见 Composer.kt 的 attachMenu），最后一项单独一组。 */
        val ROWS = listOf("图片", "拍照", "文件", "文件夹", "输入路径", "常用指令")
    }
}
