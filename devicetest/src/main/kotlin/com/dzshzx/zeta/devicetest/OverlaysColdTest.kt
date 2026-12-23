package com.dzshzx.zeta.devicetest

import com.dzshzx.zeta.devicetest.kit.Device
import com.dzshzx.zeta.devicetest.kit.FakeAgy
import com.dzshzx.zeta.devicetest.kit.Nodes
import com.dzshzx.zeta.devicetest.kit.RemoteHost
import com.dzshzx.zeta.devicetest.kit.SETTINGS_APP
import com.dzshzx.zeta.devicetest.kit.Step
import com.dzshzx.zeta.devicetest.kit.Zeta
import com.dzshzx.zeta.devicetest.kit.ZetaPrefs
import com.dzshzx.zeta.devicetest.kit.ZetaRule
import com.dzshzx.zeta.devicetest.kit.ZetaWindows
import com.dzshzx.zeta.devicetest.kit.focusedWindow
import com.dzshzx.zeta.devicetest.kit.turn
import com.dzshzx.zeta.devicetest.kit.waitFor
import com.dzshzx.zeta.devicetest.kit.waitUntil
import com.dzshzx.zeta.devicetest.kit.within
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 进程里没有任何界面时悬浮层照样出来：测试版被 force-stop 后不打开界面，以 root 直接发定时任务的到点广播，在后台跑一轮假 AGY
 * （先在主屏上开系统设置——期间不得出现任何胶囊/边缘流光/手势波纹；再在后台屏幕上开系统设置——主屏应出现胶囊 ZetaCapsule； 一轮结束后有结果卡片
 * ZetaResultCard，全程没有 Zeta 的 Activity 窗口）。
 *
 * 这时悬浮层收得到状态变化全靠无障碍服务连上时挂的快照通知（ui/overlay/SnapshotNotifier.kt，逻辑由 SnapshotNotifierTest 管）；
 * force-stop 让系统把无障碍服务从启用列表里拿掉，Zeta 起来时由 AccessibilityGuard 经 root 加回去。
 */
class OverlaysColdTest {
    @get:Rule val zeta = ZetaRule()

    @Test
    fun overlaysShowWithoutAnyActivity() {
        ZetaPrefs.set("scheduledTasks" to TASKS.toString())
        FakeAgy.play(
            turn(
                "假 AGY · 冷启动的悬浮层",
                Step.text("先在主屏上打开设置。"),
                Step.phone("open_app", "app" to SETTINGS_APP, "display" to "main"),
                Step.wait("main"),
                Step.phone("press_key", "key" to "home"),
                Step.phone("open_app", "app" to SETTINGS_APP, "display" to "background"),
                Step.text("设置开在后台屏幕上了。"),
                Step.wait("capsule"),
                Step.text("好了。"),
            ),
        )
        // 界面窗口都没了才算数（force-stop 后窗口还要挂一会儿 EXITING）。
        var windows = ZetaWindows.now()
        val noUi =
            within("force-stop 后没有 Zeta 的界面窗口", 10_000) {
                ZetaWindows.now().also { windows = it }.activities == 0
            }
        assertTrue("force-stop 后还有 Zeta 的界面窗口：$windows", noUi)

        // 接收器不导出，以 root 发；被 force-stop 的包要带 FLAG_INCLUDE_STOPPED_PACKAGES（0x20）才收得到
        Device.sh(
            "am broadcast -f 0x20 -n ${Zeta.PKG}/com.dzshzx.zeta.core.schedule.ScheduleReceiver " +
                "-a ${Zeta.PKG}.action.SCHEDULE_FIRE --es task $ID --el at \$(date +%s)000 >/dev/null",
        )

        val watch = Watch()
        val done = within("主屏静默无干扰，后台屏胶囊与结果卡片先后出来", 30_000) { watch.look() }
        assertTrue(
            "没等到：${OVERLAYS - watch.seen}（出现过 ${watch.seen}，主屏阶段违规浮窗=${watch.mainNoise}）\n${explain()}",
            done,
        )
        assertTrue("主屏操作期间不得出现任何干扰浮窗：${watch.mainNoise}", watch.mainNoise.isEmpty())
        assertTrue("全程不得出现边缘流光或手势波纹：${watch.forbidden}", watch.forbidden.isEmpty())
        assertEquals("期间有 Zeta 的界面窗口（最多 ${watch.activities} 个），不算没开界面", 0, watch.activities)

        assertNotEquals(
            "结果卡片保留 FLAG_NOT_FOCUSABLE，不得抢夺系统输入焦点",
            "ZetaResultCard",
            Zeta.focusedWindow(),
        )
        waitFor("结果卡片的完成按钮", 10_000) { Nodes.matching("^完成$|^Done$").firstOrNull() }.tap()
        waitUntil("点完成后结果卡片收起", 10_000) { !Zeta.hasWindow("ZetaResultCard") }
        Device.sh("am force-stop $SETTINGS_APP")
    }

    private class Watch {
        val seen = mutableSetOf<String>()
        val mainNoise = mutableSetOf<String>()
        val forbidden = mutableSetOf<String>()
        var mainReleased = false
        var activities = 0

        fun look(): Boolean {
            val now = ZetaWindows.now()
            activities = maxOf(activities, now.activities)
            forbidden += now.overlays.intersect(FORBIDDEN)
            if (!mainReleased) {
                mainNoise += now.overlays.intersect(MAIN_NOISE)
                if (0 in Zeta.displaysWith("$SETTINGS_APP/")) {
                    mainReleased = true
                    FakeAgy.mark("main")
                }
                return false
            }
            for (w in now.overlays.intersect(OVERLAYS) - seen) {
                seen += w
                if (w == "ZetaCapsule") FakeAgy.mark("capsule")
            }
            return "ZetaResultCard" in seen
        }
    }

    private fun explain(): String =
        Device.run(
                """
                echo "测试任务：$(grep -o '[^>]*$ID[^<]*' ${ZetaPrefs.file} | head -c 600)"
                echo "无障碍服务启用着：$(settings get secure enabled_accessibility_services | tr ':' '\n' | grep -c '${Zeta.PKG}/')"
                logcat -d -t 3000 | grep -iE 'zeta|schedule|AndroidRuntime' | grep -v ' HWUI ' | tail -25
                """
                    .trimIndent(),
            )
            .out

    private companion object {
        const val ID = "ztocold"
        val OVERLAYS = setOf("ZetaCapsule", "ZetaResultCard")
        val FORBIDDEN = setOf("ZetaEdgeGlow", "ZetaGestureIndicator")
        val MAIN_NOISE = setOf("ZetaCapsule", "ZetaEdgeGlow", "ZetaGestureIndicator")
        val TASKS: JSONArray =
            JSONArray()
                .put(
                    JSONObject()
                        .put("id", ID)
                        .put("name", "假冷启动悬浮层")
                        .put("prompt", "fake-overlays-cold")
                        .put("backend", RemoteHost.DEFAULT_ID)
                        .put("harness", "agy")
                        .put("rule", JSONObject().put("kind", "daily").put("time", "03:00"))
                        .put("enabled", true)
                        .put("newSession", true)
                        .put("created", 0),
                )
    }
}
