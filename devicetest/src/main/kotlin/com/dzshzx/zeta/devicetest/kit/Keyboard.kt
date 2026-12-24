package com.dzshzx.zeta.devicetest.kit

import androidx.test.uiautomator.By

/** 系统输入法（软键盘）：只服务全局焦点所在的屏，测试版开在主屏上，键盘也弹在主屏上。 */
object Keyboard {
    val pkg: String by lazy {
        Device.sh("settings get secure default_input_method").trim().substringBefore('/').also {
            if (it.isEmpty() || it == "null") throw AssertionError("设备上没有设默认输入法")
        }
    }

    /** 主屏上看得见输入法的窗口（UiAutomator 只读看得见的窗口）。读得快，等键盘弹出用它。 */
    fun visible(): Boolean = Device.ui.hasObject(By.pkg(pkg))

    /**
     * 系统记着键盘是显示着的（`dumpsys input_method` 的 mInputShown）：要收起键盘时这一项马上变，窗口还要等收起的动画走完才没，所以核对「键盘没收起」用它。
     * 这条命令每次要一秒多，不拿它轮询。
     */
    fun shown(): Boolean = Device.sh("dumpsys input_method").contains("mInputShown=true")

    fun key(label: String) =
        waitSettled(
            "键盘上的 $label",
            10_000,
            key = { it.visibleBounds },
            accept = {
                it.width() > 0 &&
                    it.height() > 0 &&
                    it.top >= 0 &&
                    it.bottom <= Device.ui.displayHeight
            },
        ) {
            Device.ui.findObject(By.pkg(pkg).desc(label))
                ?: Device.ui.findObject(By.pkg(pkg).text(label))
        }

    /** 等按键进入屏内且上滑动画坐标停稳后再点按，避免软键盘弹出动画途中点到屏外旧坐标。 */
    fun tapKey(label: String) =
        tapSettled(
            "键盘上的 $label",
            10_000,
            key = { it.visibleBounds },
            accept = {
                it.width() > 0 &&
                    it.height() > 0 &&
                    it.top >= 0 &&
                    it.bottom <= Device.ui.displayHeight
            },
        ) {
            Device.ui.findObject(By.pkg(pkg).desc(label))
                ?: Device.ui.findObject(By.pkg(pkg).text(label))
        }
}
