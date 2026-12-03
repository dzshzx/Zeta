package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeClaude
import com.dzshzx.zeta.devicetest.kit.SETTINGS_APP
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.focusedWindow
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Rule
import org.junit.Test

/**
 * 结果卡片的窗口真的挂上、按返回键收起（悬浮窗挂在无障碍服务上，原生 Android 就能代表）：假 Claude 经 Zeta 调一次 open_app 在后台屏幕上开设置，
 * 测试把测试版压到后台再放标记让这一轮结束，主屏上应出现标题 ZetaResultCard 的窗口；按返回键后它收起。发出去就压到后台：这一轮整个在 Zeta 不在前台时跑完，
 * 和用户发完就切走一样。弹不弹、卡片上的按钮、往下拖收起由 app 的 ResultCardTest、ResultCardPolicyTest 管，样子见 ResultCardShots。
 */
class ResultCardTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun cardAppearsInBackgroundAndBackClosesIt() {
        FakeClaude.play(
            turn(
                "假 Claude · 结果卡片",
                Step.phone("open_app", "app" to SETTINGS_APP, "display" to "background"),
                Step.text("设置开在后台屏幕上了。"),
                Step.wait("away"),
                Step.text("好了。"),
            ),
        )
        Zeta.launch()
        Zeta.send("result-card")
        Zeta.background()
        FakeClaude.mark("away")
        waitUntil("这一轮结束后结果卡片的窗口（ZetaResultCard）挂上", 15_000) {
            Zeta.hasWindow("ZetaResultCard")
        }
        // 卡片的返回回调是界面画出来时注册的，窗口拿到输入焦点以后按的返回键才发给它
        waitUntil("结果卡片拿到输入焦点", 10_000) { Zeta.focusedWindow() == "ZetaResultCard" }
        Device.sh("input keyevent KEYCODE_BACK")
        waitUntil("按返回键后结果卡片收起", 10_000) { !Zeta.hasWindow("ZetaResultCard") }
    }
}
