package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.FakeAgy
import com.dzshzx.zeta.devicetest.kit.Nodes
import com.dzshzx.zeta.devicetest.kit.SETTINGS_APP
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.focusedWindow
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitSettled
import com.dzshzx.zeta.devicetest.kit.waitUntil
import org.junit.Assert.assertNotEquals
import org.junit.Rule
import org.junit.Test

/**
 * 结果卡片的窗口真的挂上且不抢夺输入焦点、点完成收起（悬浮窗挂在无障碍服务上，原生 Android 就能代表）：假 AGY 经 Zeta 调一次 open_app 在后台屏幕上开设置，
 * 测试把测试版压到后台再放标记让这一轮结束，主屏上应出现标题 ZetaResultCard 的窗口且不抢焦点；点完成后它收起。发出去就压到后台：这一轮整个在 Zeta 不在前台时跑完，
 * 和用户发完就切走一样。弹不弹、卡片上的按钮、往下拖收起由 app 的 ResultCardTest、ResultCardPolicyTest 管。
 */
class ResultCardTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun cardAppearsInBackgroundWithoutStealingFocus() {
        FakeAgy.play(
            turn(
                "假 AGY · 结果卡片",
                Step.phone("open_app", "app" to SETTINGS_APP, "display" to "background"),
                Step.text("设置开在后台屏幕上了。"),
                Step.wait("away"),
                Step.text("好了。"),
            ),
        )
        Zeta.launch()
        Zeta.send("result-card")
        Zeta.background()
        FakeAgy.mark("away")
        waitUntil("这一轮结束后结果卡片的窗口（ZetaResultCard）挂上", 15_000) {
            Zeta.hasWindow("ZetaResultCard")
        }
        assertNotEquals(
            "结果卡片保留 FLAG_NOT_FOCUSABLE，不得抢夺系统输入焦点",
            "ZetaResultCard",
            Zeta.focusedWindow(),
        )
        waitSettled(
                "结果卡片的完成按钮",
                10_000,
                pollMs = 200,
                key = { it.x to it.y },
            ) {
                Nodes.matching("^完成$|^Done$").firstOrNull()
            }
            .tap()
        waitUntil("点完成后结果卡片收起", 10_000) { !Zeta.hasWindow("ZetaResultCard") }
    }
}
