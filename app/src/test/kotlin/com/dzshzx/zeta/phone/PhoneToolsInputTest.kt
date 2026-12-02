package com.dzshzx.zeta.phone

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

/** type_text 填不进去时退回系统的 input text，press_key 经 root 发按键：发出的命令和发不了的情况。 */
class PhoneToolsInputTest {
    @Test
    fun inputTextFallbackOnlyTakesVisibleAscii() {
        assertNull(inputTextProblem("hello world 123"))
        assertNull(inputTextProblem("~!@#\$%^&*()"))
        assertNotNull("空串清不掉原有内容", inputTextProblem(""))
        assertNotNull("中文打不出", inputTextProblem("你好"))
        assertNotNull("换行打不出", inputTextProblem("a\nb"))
        assertNotNull("表情打不出", inputTextProblem("ok😀"))
    }

    /** 整段单引号引好（引号本身也转义），空格换成 input 认的 %s，发到指定的屏。 */
    @Test
    fun inputTextCommandIsQuotedForTheShell() {
        assertEquals("input -d 7 text 'hello%sworld'", inputTextCommand(7, "hello world"))
        assertEquals("input -d 0 text 'it'\\''s;%sreboot'", inputTextCommand(0, "it's; reboot"))
    }

    @Test
    fun keysGoToTheirScreen() {
        assertEquals("input -d 7 keyevent 4", keyCommand(7, "back"))
        assertEquals("input -d 0 keyevent 66", keyCommand(0, "enter"))
        assertEquals("input -d 3 keyevent 67", keyCommand(3, "delete"))
        assertEquals("唤醒不分屏", "input keyevent 224", keyCommand(7, "wake"))
        assertEquals("cmd statusbar expand-notifications", keyCommand(0, "notifications"))
        assertNull(keyCommand(0, "volume_up"))
    }

    @Test
    fun agentDisplayHasNoHomeOrRecents() {
        assertNotNull(agentDisplayKeyProblem("home"))
        assertNotNull(agentDisplayKeyProblem("recents"))
        assertNull(agentDisplayKeyProblem("back"))
    }
}
