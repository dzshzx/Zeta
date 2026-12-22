package com.dzshzx.zeta.devicetest

import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.Keyboard
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.tap
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitSettled
import com.dzshzx.zeta.devicetest.kit.waitUntil
import com.dzshzx.zeta.devicetest.kit.within
import java.util.regex.Pattern
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 系统输入法和输入栏：点输入框，键盘真的弹出来，输入栏跟着键盘上移；键盘开着时点 + 号，附件菜单弹出来、键盘不收起。 菜单弹在 + 号上方、不被键盘盖住由 MenuPopupImeTest
 * 测（注入键盘高度）。不要求刚冷启动：在开着的测试版的聊天页上做，结束前收起菜单和键盘。
 */
class ImeMenuTest {
    @get:Rule val zeta = ZetaRule()

    // 每次新建：BySelector 的 text()、desc() 改它自己再返回自己
    private fun plus(): BySelector = By.pkg(Zeta.PKG).desc("添加附件")

    private fun menuItem(): BySelector =
        By.pkg(Zeta.PKG).text(Pattern.compile("^(图片|文件|文件夹|输入路径|常用指令)$"))

    private fun plusY(): Int? = Device.ui.findObject(plus())?.visibleBounds?.centerY()

    @Test
    fun keyboardLiftsComposerAndStaysForMenu() {
        Zeta.launch()
        val input = Zeta.composer()
        waitUntil("开始时键盘是收着的", 5_000) { !Keyboard.visible() }
        val low = waitFor("主屏上出现输入栏的 + 号", 10_000) { plusY() }
        input.tap("输入框")
        waitUntil("输入法弹出来", 10_000) { Keyboard.visible() }
        // 等 + 号上移并停稳（键盘弹出的动画走完）再点：动画途中点的位置跟不上它
        waitSettled(
                "输入栏随键盘上移并停稳（+ 号原来在 y=$low）",
                10_000,
                key = { it.visibleBounds.centerY() },
                accept = { it.visibleBounds.centerY() < low },
            ) {
                Device.ui.findObject(plus())
            }
            .tap("+ 号")
        waitUntil("附件菜单弹出来", 10_000) { Device.ui.hasObject(menuItem()) }
        assertTrue("点 + 号后键盘收起了", Keyboard.shown())

        waitUntil("菜单和键盘都收起", 10_000, pollMs = 0) {
            Device.back()
            within("按返回键后菜单和键盘都收起", 2_000) {
                !Device.ui.hasObject(menuItem()) && !Keyboard.visible()
            }
        }
    }
}
