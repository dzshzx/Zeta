package com.dzshzx.zeta.phone

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ScreenToolArgsTest {
    private fun json(text: String): JsonObject = Json.parseToJsonElement(text) as JsonObject

    @Test
    fun targetPrefersNodeThenSelectorThenPoint() {
        assertEquals(
            ControlTarget.Index(3),
            ControlTarget.parse(json("""{"node":3,"match":"OK","x":1,"y":2}"""), allowPoint = true)
                .value,
        )
        val found =
            ControlTarget.parse(json("""{"match":"OK","x":1,"y":2}"""), allowPoint = true).value
        assertTrue(found is ControlTarget.Find)
        assertEquals(
            ControlTarget.Point(1, 2, CoordinateSpace.SCREEN),
            ControlTarget.parse(
                    json("""{"x":1,"y":2,"coordinate_space":"screen"}"""),
                    allowPoint = true,
                )
                .value,
        )
        assertEquals(
            "缺 coordinate_space 默认使用 image_px",
            ControlTarget.Point(1, 2, CoordinateSpace.IMAGE_PX),
            ControlTarget.parse(json("""{"x":1,"y":2}"""), allowPoint = true).value,
        )
        assertEquals(
            ControlTarget.Point(500, 300, CoordinateSpace.NORMALIZED),
            ControlTarget.parse(
                    json(
                        """{"x1":400,"y1":200,"x2":600,"y2":400,"coordinate_space":"normalized"}""",
                    ),
                    allowPoint = true,
                    allowRect = true,
                )
                .value,
        )
        assertEquals(
            "矩形中心缺 coordinate_space 默认使用 image_px",
            ControlTarget.Point(500, 300, CoordinateSpace.IMAGE_PX),
            ControlTarget.parse(
                    json("""{"x1":400,"y1":200,"x2":600,"y2":400}"""),
                    allowPoint = true,
                    allowRect = true,
                )
                .value,
        )
        assertNotNull(
            "normalized 超过 1000 必须报错，不得静默夹紧",
            ControlTarget.parse(
                    json("""{"x":230,"y":1028,"coordinate_space":"normalized"}"""),
                    allowPoint = true,
                )
                .problem,
        )
        assertNotNull(
            "normalized 负数必须报错",
            ControlTarget.parse(
                    json("""{"x":-1,"y":500,"coordinate_space":"normalized"}"""),
                    allowPoint = true,
                )
                .problem,
        )
        assertNotNull(
            "image_px 负数必须报错",
            ControlTarget.parse(json("""{"x":-5,"y":100}"""), allowPoint = true).problem,
        )
        assertEquals(
            ControlTarget.Unset,
            ControlTarget.parse(json("""{"x":1,"y":2}"""), allowPoint = false).value,
        )
        assertNotNull(ControlTarget.parse(json("""{"x":1}"""), allowPoint = true).problem)
        assertEquals(
            ControlTarget.Unset,
            ControlTarget.parse(json("""{"match":"  "}"""), allowPoint = true).value,
        )
    }

    @Test
    fun coordinateSpaceMapsImagePxNormalizedAndScreenPixels() {
        assertEquals(0, CoordinateSpace.NORMALIZED.toPhysical(0, 1080))
        assertEquals(1079, CoordinateSpace.NORMALIZED.toPhysical(1000, 1080))
        assertEquals(1078, CoordinateSpace.NORMALIZED.toPhysical(999, 1080))
        assertEquals(540, CoordinateSpace.NORMALIZED.toPhysical(500, 1080))
        assertEquals(0, CoordinateSpace.SCREEN.toPhysical(-50, 1080))
        assertEquals(1079, CoordinateSpace.SCREEN.toPhysical(5000, 1080))
        assertEquals(420, CoordinateSpace.SCREEN.toPhysical(420, 1080))
        // image_px: 485x1056 mapped linearly to 1220x2656
        assertEquals(0, CoordinateSpace.IMAGE_PX.toPhysical(0, 1220, imageExtent = 485))
        assertEquals(1219, CoordinateSpace.IMAGE_PX.toPhysical(484, 1220, imageExtent = 485))
        assertEquals(610, CoordinateSpace.IMAGE_PX.toPhysical(242, 1220, imageExtent = 485))
        assertEquals(1329, CoordinateSpace.IMAGE_PX.toPhysical(528, 2656, imageExtent = 1056))
        // Pure scaled size calculation matches 1220x2656 -> 485x1056 at maxEdge=1056
        assertEquals(485 to 1056, computeScaledSize(1220, 2656, 1056))
        assertEquals(1080 to 2400, computeScaledSize(1080, 2400, 3000))
    }

    @Test
    fun preValidatorRejectsBadStaticArgsBeforeAct() {
        assertNull(ScreenToolPreValidator.validate("tap", json("""{"x":10,"y":20}""")))
        assertNotNull(
            ScreenToolPreValidator.validate(
                "tap",
                json("""{"x":230,"y":1028,"coordinate_space":"normalized"}"""),
            ),
        )
        assertNull(
            ScreenToolPreValidator.validate(
                "tap",
                json("""{"x":10,"y":20,"coordinate_space":"screen"}"""),
            ),
        )
        assertNull(ScreenToolPreValidator.validate("tap", json("""{"node":0}""")))
        assertNull(
            ScreenToolPreValidator.validate(
                "swipe",
                json("""{"x1":0,"y1":0,"x2":10,"y2":10}"""),
            ),
        )
        assertNotNull(
            ScreenToolPreValidator.validate(
                "swipe",
                json("""{"x1":0,"y1":0,"x2":1200,"y2":10,"coordinate_space":"normalized"}"""),
            ),
        )
        assertNull(
            ScreenToolPreValidator.validate(
                "swipe",
                json("""{"x1":0,"y1":0,"x2":10,"y2":10,"coordinate_space":"normalized"}"""),
            ),
        )
        assertNotNull(ScreenToolPreValidator.validate("press_key", json("""{"key":"bogus"}""")))
        assertNull(ScreenToolPreValidator.validate("press_key", json("""{"key":"back"}""")))
        assertNull(ScreenToolPreValidator.validate("press_key", json("""{"key":"paste"}""")))
        assertNotNull(ScreenToolPreValidator.validate("scroll", json("""{"direction":"diag"}""")))
        assertNotNull(ScreenToolPreValidator.validate("type_text", json("""{}""")))
    }

    @Test
    fun waitDefaultsToOneSecond() {
        assertEquals(WaitRequest.Time(1000), WaitRequest.parse(json("{}")).value)
        assertEquals(
            WaitRequest.Time(30_000),
            WaitRequest.parse(json("""{"duration_ms":999999}""")).value,
        )
        assertEquals(WaitRequest.Time(100), WaitRequest.parse(json("""{"duration_ms":5}""")).value)
        // 无 match/id/app 且仅传 timeout_ms 时兼容当作纯时间等待（避免静默退回 1000ms）
        assertEquals(
            WaitRequest.Time(5000),
            WaitRequest.parse(json("""{"timeout_ms":5000}""")).value,
        )
        assertEquals(
            WaitRequest.Time(30_000),
            WaitRequest.parse(json("""{"timeout_ms":50000}""")).value,
        )
    }

    @Test
    fun waitForControlOrApp() {
        val control =
            WaitRequest.parse(json("""{"match":"Done","gone":true,"timeout_ms":100}""")).value
                as WaitRequest.Control
        assertTrue(control.gone)
        assertEquals(500L, control.timeoutMs)
        assertEquals("「Done」", control.selector.describe())
        assertEquals(
            WaitRequest.App("com.android.settings", 10_000),
            WaitRequest.parse(json("""{"app":" com.android.settings "}""")).value,
        )
        assertNotNull(WaitRequest.parse(json("""{"match":"x","app":"y"}""")).problem)
        assertNotNull(WaitRequest.parse(json("""{"gone":true}""")).problem)
    }

    @Test
    fun openNeedsSomethingToOpen() {
        assertNotNull(OpenRequest.parse(json("{}")).problem)
        val app = OpenRequest.parse(json("""{"app":"Settings"}""")).value!!
        assertFalse(app.isIntent)
        val link =
            OpenRequest.parse(
                    json("""{"uri":"https://example.com/a?b=c","app":"com.android.chrome"}"""),
                )
                .value!!
        assertTrue(link.isIntent)
        assertEquals(OpenRequest.VIEW, link.intentAction)
        assertEquals("com.android.chrome", link.app)
        val settings =
            OpenRequest.parse(json("""{"action":"android.settings.WIFI_SETTINGS"}""")).value!!
        assertEquals("android.settings.WIFI_SETTINGS", settings.intentAction)
        assertNull(settings.uri)
    }

    @Test
    fun openRejectsMalformedUriAndAction() {
        assertNotNull(OpenRequest.parse(json("""{"uri":"example.com"}""")).problem)
        assertNotNull(OpenRequest.parse(json("""{"uri":"https://a\nb"}""")).problem)
        assertNotNull(OpenRequest.parse(json("""{"action":"WIFI_SETTINGS"}""")).problem)
        assertNotNull(
            OpenRequest.parse(json("""{"action":"android.settings.WIFI; reboot"}""")).problem,
        )
        assertNull(
            OpenRequest.parse(
                    json(
                        """{"uri":"package:com.example","action":"android.settings.APPLICATION_DETAILS_SETTINGS"}""",
                    ),
                )
                .problem,
        )
    }

    @Test
    fun mainOnlyFollowsTheDefaultHome() {
        val self = "com.dzshzx.zeta.dev"
        val phone = OpenRequest.mainOnly("com.miui.home", self)
        assertEquals(setOf("android", "com.android.systemui", self, "com.miui.home"), phone)
        assertFalse("com.android.launcher3" in phone)
        assertFalse("com.android.settings" in phone)
        assertTrue(
            "com.google.android.apps.nexuslauncher" in
                OpenRequest.mainOnly("com.google.android.apps.nexuslauncher", self),
        )
        // 问不到默认桌面时只剩固定的几个；没设默认时问到的是系统的选择界面
        assertEquals(
            setOf("android", "com.android.systemui", self),
            OpenRequest.mainOnly(null, self),
        )
        assertEquals(
            setOf("android", "com.android.systemui", self),
            OpenRequest.mainOnly("android", self),
        )
    }

    @Test
    fun parsesRootTasksWithTopActivity() {
        val out =
            """
            RootTask id=1 bounds=[0,0][1220,2656] displayId=0 userId=0
             configuration={1.0 ...}
              taskId=2: com.miui.home/com.miui.home.launcher.Launcher bounds=[0,0][1220,2656] userId=0 visible=true topActivity=ComponentInfo{com.miui.home/com.miui.home.launcher.Launcher}

            RootTask id=40 bounds=[0,0][1220,2656] displayId=7 userId=0
              taskId=40: com.android.settings/.Settings bounds=[0,0][1220,2656] userId=0 visible=true topActivity=ComponentInfo{com.android.settings/com.android.settings.SubSettings}
            """
                .trimIndent()
        val tasks = SystemOutput.rootTasks(out)
        assertEquals(2, tasks.size)
        assertEquals(7, tasks[1].displayId)
        assertEquals("com.android.settings", tasks[1].packageName)
        assertTrue(tasks[1].visible)
        assertEquals("com.android.settings/com.android.settings.SubSettings", tasks[1].topActivity)
        assertEquals(
            "com.android.settings/.SubSettings",
            SystemOutput.shortComponent(tasks[1].topActivity!!),
        )
        assertEquals("a.b/c.D", SystemOutput.shortComponent("a.b/c.D"))
    }

    @Test
    fun parsesResolvedActivity() {
        val found =
            "priority=0 preferredOrder=0 match=0x208000 specificIndex=-1 isDefault=true\ncom.microsoft.emmx/com.google.android.apps.chrome.IntentDispatcher\n"
        assertEquals(
            "com.microsoft.emmx/com.google.android.apps.chrome.IntentDispatcher",
            SystemOutput.resolvedComponent(found),
        )
        assertNull(SystemOutput.resolvedComponent("No activity found\n"))
        assertNull(SystemOutput.resolvedComponent(""))
        assertTrue(SystemOutput.isChooser("com.android.intentresolver/.ResolverActivity"))
        assertTrue(SystemOutput.isChooser("android/com.android.internal.app.ResolverActivity"))
        assertFalse(SystemOutput.isChooser("com.android.settings/.Settings\$WifiSettingsActivity"))
    }

    @Test
    fun readBackCheck() {
        assertTrue(textLanded("hello", "hello", null))
        assertFalse(textLanded("hello", "hell", null))
        assertTrue(textLanded("", null, "Search"))
        assertTrue(textLanded("", "Search", "Search"))
        assertFalse(textLanded("", "old text", "Search"))
        // 格式化等价：空格、连字符、括号、双向标记、国家码前缀、千分位数字
        assertTrue(textLanded("13800138000", "138 0013 8000", null))
        assertTrue(textLanded("13800138000", "1 (380) 013-8000", null))
        assertTrue(textLanded("13800138000", "+86 138-0013-8000", null))
        assertTrue(textLanded("13800138000", "\u202A138 0013 8000\u202C", null))
        assertTrue(textLanded("1000000", "1,000,000", null))
        assertTrue(textLanded("1000.50", "1,000.50", null))
        assertTrue(textLanded("-500", "-500", null))
        // 截断、错号、丢负号、吞空格/连字符、旧数字前缀残留与短数字不得误放行
        assertFalse(textLanded("13800138000", "1380013800", null))
        assertFalse(textLanded("10086", "10015", null))
        assertFalse(textLanded("86", "10086", null))
        assertFalse(textLanded("a,b", "ab", null))
        assertFalse(textLanded("-500", "500", null))
        assertFalse(textLanded("--input-only", "inputonly", null))
        assertFalse(textLanded("Zeta Bench", "ZetaBench", null))
        assertFalse(textLanded("5000", "15000", null))
        assertFalse(textLanded("1234", "991234", null))
    }

    @Test
    fun tapCountAndRhythm() {
        assertEquals(1, tapCount(json("{}")).value)
        assertEquals(2, tapCount(json("""{"count":2}""")).value)
        assertNotNull(tapCount(json("""{"count":0}""")).problem)
        assertNotNull(tapCount(json("""{"count":9}""")).problem)
        assertEquals(listOf(0L, 120L, 240L), MultiTap.starts(3))
        val (first, second) = MultiTap.starts(2)
        assertTrue(second - first < 150)
        assertTrue(second - (first + MultiTap.TAP_MS) >= 40)
    }

    @Test
    fun dragHoldIsClamped() {
        assertEquals(0L, GesturePlan.pressMs(json("{}")))
        assertEquals(800L, GesturePlan.pressMs(json("""{"hold_ms":800}""")))
        assertEquals(GesturePlan.MAX_PRESS_MS, GesturePlan.pressMs(json("""{"hold_ms":999999}""")))
        assertEquals(0L, GesturePlan.pressMs(json("""{"hold_ms":-5}""")))
    }

    @Test
    fun dragFallbackHoldsThenMoves() {
        assertEquals(
            "input -d 7 motionevent DOWN 100 200 && sleep 0.800 && " +
                "input -d 7 motionevent MOVE 100 300; input -d 7 motionevent MOVE 100 400; " +
                "input -d 7 motionevent MOVE 100 500; input -d 7 motionevent MOVE 100 600; " +
                "sleep 0.3; input -d 7 motionevent UP 100 600",
            DragCommand.motionEvents(7, Stroke(100, 200, 100, 600), 800),
        )
    }
}
