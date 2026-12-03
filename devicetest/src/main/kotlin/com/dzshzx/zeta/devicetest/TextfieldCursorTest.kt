package com.dzshzx.zeta.devicetest

import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.Keyboard
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.tap
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import com.dzshzx.zeta.devicetest.kit.within
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test

/**
 * 输入框的光标跟着文字走（docs/ui.md「补上游缺口」里输入框那一条，要真的输入法才出现，单元测试测不到）：
 * 从深链打开「外观与主题」，点「界面缩放」开输入对话框，点清除，再在系统输入法的键盘上依次点 9、5，框里应是 95；光标没跟到末尾时第二个字插到前面，成了 59。
 * 不要求刚冷启动：深链打开的是开着的测试版。结束前按返回键关掉对话框、退回聊天页，对话框里没确认的值不保存，不改缩放。
 *
 * 字要经输入法进来：`input text` 和 UiAutomator 的 setText 都不经输入法，测不出这一条，所以点的是键盘上的键。
 */
class TextfieldCursorTest {
    @get:Rule val zeta = ZetaRule()

    // 每次新建：BySelector 的 text()、desc() 改它自己再返回自己
    private fun field(): BySelector = By.pkg(Zeta.PKG).clazz("android.widget.EditText")

    private fun fieldText(): String? = Device.ui.findObject(field())?.text

    @Test
    fun cursorFollowsImeInput() {
        Device.sh(
            "am start -W --display 0 -n ${Zeta.PKG}/${Zeta.ACTIVITY} " +
                "--es com.dzshzx.zeta.extra.SETTINGS_PAGE Appearance >/dev/null",
        )
        waitFor("外观与主题页的「界面缩放」", 20_000) {
                Device.ui.findObject(By.pkg(Zeta.PKG).text("界面缩放"))
            }
            .tap("界面缩放")
        val clear =
            waitFor("缩放对话框里输入框的清除键", 10_000) {
                Device.ui.findObject(By.pkg(Zeta.PKG).desc("清除"))
            }
        // 对话框打开时输入框自己拿焦点、弹键盘
        waitUntil("输入法弹出来", 10_000) { Keyboard.visible() }
        clear.tap("清除")
        waitUntil("清除后框里是空的", 10_000) { fieldText().isNullOrEmpty() }
        Keyboard.key("9").tap("键盘上的 9")
        waitUntil("框里出现 9", 10_000) { fieldText() == "9" }
        Keyboard.key("5").tap("键盘上的 5")
        val typed = waitFor("框里出现两个字", 10_000) { fieldText()?.takeIf { it.length == 2 } }
        assertEquals("光标没跟到末尾：输入 9、5 得到的不是 95", "95", typed)

        // 收尾：返回键依次收键盘、关对话框、退出设置页，回到聊天页
        waitUntil("退回聊天页、键盘收起", 15_000, pollMs = 0) {
            Device.back()
            within("按返回键后回到聊天页", 2_000) {
                !Device.ui.hasObject(By.pkg(Zeta.PKG).text("界面缩放")) &&
                    Device.ui.hasObject(By.pkg(Zeta.PKG).desc("添加附件")) &&
                    !Keyboard.visible()
            }
        }
    }
}
