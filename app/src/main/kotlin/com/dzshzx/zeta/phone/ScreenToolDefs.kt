package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.clipLine
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.tools.PhoneTool
import com.dzshzx.zeta.phone.tools.enumProp
import com.dzshzx.zeta.phone.tools.prop
import com.dzshzx.zeta.phone.tools.schema
import com.dzshzx.zeta.phone.tools.tool
import java.util.Locale
import kotlin.math.abs
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.add
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

/**
 * 屏幕这一套手机工具的说明，纯数据：交给代理的定义（[tools]，带工具权限页上的中文名字）和这一步做了什么的一句中文（[title]）。 执行在
 * [PhoneTools]：记控件编号、切屏、和用户在后台屏幕上的手势互斥，所以不走工具组。
 */
internal object ScreenToolDefs {
    private fun JsonObjectBuilder.after(describeEdge: Boolean = false) {
        prop("screenshot", "boolean")
        enumProp(
            "observe_mode",
            listOf("auto", "tree", "fast_vision", "hybrid", "none"),
            if (describeEdge) "fast_vision skips tree; auto keeps fast_vision on coord gestures."
            else "",
        )
        prop(
            "image_max_edge",
            "integer",
            if (describeEdge) "Max screenshot edge px (320-1568, default 1056)." else "",
        )
    }

    private fun JsonObjectBuilder.target() {
        prop("match", "string")
        prop("id", "string")
    }

    /**
     * [tools] 里的工具这一步做了什么（不是这一套的返回 null）。有 [scene]（胶囊）时按编号说出控件上的字，
     * 说不出字、在后台屏幕上时说在操作哪个应用；没有（聊天里）时照参数说。
     */
    fun title(name: String, a: JsonObject, scene: CallScene?): String? {
        val node = a.int("node")
        val control = node?.let { scene?.control(it) }
        val text = control?.label ?: a.str("match")?.takeIf { it.isNotBlank() }?.clipLine(12)
        val other =
            a.str("id")?.takeIf { it.isNotBlank() }?.let { "id=$it" }
                ?: node?.let { Strings.phoneTitleControl(it) }
                ?: a.int("x")?.let { "($it, ${a.int("y") ?: 0})" }
                ?: a.int("x1")?.let {
                    "(${(it + (a.int("x2") ?: it)) / 2}, ${((a.int("y1") ?: 0) + (a.int("y2") ?: 0)) / 2})"
                }
        val app = scene?.takeIf { it.onAgentDisplay }?.agentDisplayApp
        fun aimed(verb: String) =
            text?.let { Strings.phoneTitleVerbText(verb, it) }
                ?: app?.let { Strings.phoneTitleInBackground(titleGap(it) + it) }
                ?: other?.let { Strings.phoneTitleVerbTarget(verb, titleGap(it) + it) }
        return when (name) {
            "screen" ->
                if (a.bool("screenshot") == true) Strings.phoneTitleScreenWithShot()
                else Strings.phoneTitleScreen()
            "tap" -> tapVerb(a.int("count")).let { aimed(it) ?: Strings.phoneTitleVerbScreen(it) }
            "long_press" ->
                Strings.phoneTitleLongPress().let { aimed(it) ?: Strings.phoneTitleVerbScreen(it) }
            "scroll" -> {
                val direction =
                    ScrollDirection.parse(a.str("direction"))?.name?.lowercase().orEmpty()
                val verb = Strings.phoneTitleScroll(direction)
                text?.let { Strings.phoneTitleVerbText(verb, it) }
                    ?: other?.let { Strings.phoneTitleVerbTarget(verb, titleGap(it) + it) }
                    ?: verb
            }
            "swipe" -> swipeTitle(a)
            "type_text" -> typeTitle(a, control)
            "press_key" -> keyTitle(a.str("key")?.lowercase()?.takeIf { it.isNotBlank() })
            "wait" -> waitTitle(a)
            "open_app" -> openTitle(a)
            "show_to_user" ->
                scene?.agentDisplayApp?.let { Strings.phoneTitleShowToUser(titleSpaced(it)) }
                    ?: Strings.phoneTitleShowToUserAnyApp()
            "screen_record" ->
                if (a.str("action") == "stop") Strings.phoneTitleRecordStop()
                else Strings.phoneTitleRecordStart()
            "release_gui" -> Strings.phoneTitleReleaseGui()
            "run_steps" -> Strings.phoneTitleRunSteps()
            else -> null
        }
    }

    private fun tapVerb(count: Int?): String =
        when (count) {
            2 -> Strings.phoneTitleDoubleTap()
            3 -> Strings.phoneTitleTripleTap()
            else -> Strings.phoneTitleTap()
        }

    private fun swipeTitle(a: JsonObject): String {
        val dx = (a.int("x2") ?: 0) - (a.int("x1") ?: 0)
        val dy = (a.int("y2") ?: 0) - (a.int("y1") ?: 0)
        val drag = ((a.int("hold_ms") ?: 0) > 0).toString()
        val direction =
            when {
                dx == 0 && dy == 0 -> ""
                abs(dy) >= abs(dx) -> if (dy < 0) "up" else "down"
                else -> if (dx < 0) "left" else "right"
            }
        return Strings.phoneTitleSwipe(direction, drag)
    }

    private fun typeTitle(a: JsonObject, control: SceneControl?): String {
        val value = a.str("text").orEmpty()
        return when {
            value.isEmpty() -> Strings.phoneTitleClearField()
            control?.password == true || value == SECRET_MASK -> Strings.phoneTitleTypePassword()
            else -> Strings.phoneTitleType(value.clipLine(16))
        }
    }

    private fun keyTitle(key: String?): String =
        key?.let { Strings.phoneTitleKey(it) } ?: Strings.phoneTitlePressKey()

    private fun waitTitle(a: JsonObject): String =
        when (val request = WaitRequest.parse(a).value) {
            is WaitRequest.Control -> {
                val what = titleSpaced(describe(request.selector))
                if (request.gone) Strings.phoneTitleWaitGone(what)
                else Strings.phoneTitleWaitShown(what)
            }
            is WaitRequest.App -> Strings.phoneTitleWaitApp(titleSpaced(request.app))
            is WaitRequest.Time ->
                Strings.phoneTitleWaitSeconds(
                    "%.1f".format(Locale.ROOT, request.ms / 1000.0).removeSuffix(".0"),
                )
            null -> Strings.phoneTitleWait()
        }

    private fun describe(selector: ControlSelector): String =
        listOfNotNull(
                selector.match?.let { Strings.phoneTitleQuoted(it) },
                selector.id?.let { "id=$it" },
            )
            .joinToString(" ")

    private fun openTitle(a: JsonObject): String {
        val request = OpenRequest.parse(a).value
        val action = request?.action
        return when {
            request?.uri != null ->
                Strings.phoneTitleOpenLink(
                    request.uri.removePrefix("https://").removePrefix("http://").clipLine(24),
                )
            action != null && action.startsWith("android.settings.") ->
                Strings.phoneTitleOpenSettings(action.substringAfterLast('.'))
            action != null -> Strings.phoneTitleOpenAction(action.substringAfterLast('.'))
            request?.app != null ->
                Strings.phoneTitleOpenNamedApp(titleGap(request.app) + request.app.clipLine(16))
            else -> Strings.phoneTitleOpenApp()
        }
    }

    private fun JsonObjectBuilder.coordinateSpace(describe: Boolean = false) {
        enumProp(
            "coordinate_space",
            listOf(
                CoordinateSpace.IMAGE_PX.wire,
                CoordinateSpace.NORMALIZED.wire,
                CoordinateSpace.SCREEN.wire,
            ),
            if (describe) "image_px (default, matches image_size)|normalized (0-1000)|screen."
            else "",
        )
    }

    val tools: List<PhoneTool> = buildList {
        add(
            tool(
                "screen",
                { Strings.phoneToolScreen() },
                "Inspect current screen (control tree and/or screenshot).",
                readOnly = true,
            ) {
                schema {
                    enumProp("display", listOf("auto", "background", "main"))
                    prop("max_nodes", "integer", "10-250, default 80.")
                    after(describeEdge = true)
                }
            },
        )
        add(
            tool(
                "tap",
                { Strings.phoneToolTap() },
                "Tap control (node/match/id), point (x,y), or box centre (x1..y2).",
            ) {
                schema {
                    prop("node", "integer")
                    target()
                    prop("x", "integer")
                    prop("y", "integer")
                    prop("x1", "integer")
                    prop("y1", "integer")
                    prop("x2", "integer")
                    prop("y2", "integer")
                    coordinateSpace(describe = true)
                    prop("count", "integer", "1-${MultiTap.MAX}.")
                    after()
                }
            },
        )
        add(
            tool(
                "long_press",
                { Strings.phoneToolLongPress() },
                "Press and hold control or point.",
            ) {
                schema {
                    prop("node", "integer")
                    target()
                    prop("x", "integer")
                    prop("y", "integer")
                    coordinateSpace()
                    prop("duration_ms", "integer", "300-5000, default 700.")
                    after()
                }
            },
        )
        add(
            tool(
                "swipe",
                { Strings.phoneToolSwipe() },
                "Swipe or drag from (x1,y1) to (x2,y2).",
            ) {
                schema(required = listOf("x1", "y1", "x2", "y2")) {
                    prop("x1", "integer")
                    prop("y1", "integer")
                    prop("x2", "integer")
                    prop("y2", "integer")
                    coordinateSpace()
                    prop("duration_ms", "integer", "50-5000, default 300.")
                    prop("hold_ms", "integer", "Start hold ms (0-${GesturePlan.MAX_PRESS_MS}).")
                    after()
                }
            },
        )
        add(
            tool(
                "scroll",
                { Strings.phoneToolScroll() },
                "Scroll main list, or an already-visible container matching node/match/id (not scrollIntoView).",
            ) {
                schema(required = listOf("direction")) {
                    enumProp("direction", listOf("up", "down", "left", "right"))
                    enumProp("amount", listOf("page", "small"))
                    prop("node", "integer")
                    target()
                    after()
                }
            },
        )
        add(
            tool(
                "type_text",
                { Strings.phoneToolTypeText() },
                "Enter text into target or focused input (empty clears).",
            ) {
                schema(required = listOf("text")) {
                    prop("text", "string")
                    prop("node", "integer")
                    target()
                    prop("append", "boolean")
                    prop("submit", "boolean")
                    after()
                }
            },
        )
        add(
            tool("press_key", { Strings.phoneToolPressKey() }, "Press a system key.") {
                schema(required = listOf("key")) {
                    enumProp(
                        "key",
                        listOf(
                            "back",
                            "home",
                            "recents",
                            "enter",
                            "delete",
                            "paste",
                            "wake",
                            "notifications",
                            "quick_settings",
                        ),
                        "wake/notifications/quick_settings act on main.",
                    )
                    after()
                }
            },
        )
        add(
            tool(
                "wait",
                { Strings.phoneToolWait() },
                "Wait for time, control appear/gone, or foreground app.",
                readOnly = true,
            ) {
                schema {
                    target()
                    prop("gone", "boolean")
                    prop("app", "string")
                    prop("timeout_ms", "integer", "Max wait ms with match/id/app (500-60000).")
                    prop(
                        "duration_ms",
                        "integer",
                        "Fixed sleep ms without match/id/app (100-30000).",
                    )
                    after()
                }
            },
        )
        add(
            tool(
                "open_app",
                { Strings.phoneToolOpenApp() },
                "Open app, URI, or intent action.",
            ) {
                schema {
                    prop("app", "string")
                    prop("uri", "string")
                    prop("action", "string")
                    enumProp("display", listOf("auto", "background", "main"))
                    after()
                }
            },
        )
        add(
            tool(
                "show_to_user",
                { Strings.phoneToolShowToUser() },
                "Move background app to main screen for user action/view.",
            ) {
                schema {
                    prop("reason", "string")
                    after()
                }
            },
        )
        add(
            tool(
                "screen_record",
                { Strings.phoneToolScreenRecord() },
                "Start or stop screen recording (mp4).",
            ) {
                schema(required = listOf("action")) {
                    enumProp("action", listOf("start", "stop"))
                    prop(
                        "time_limit_seconds",
                        "integer",
                        "1-${ScreenRecording.MAX_SECONDS}, default ${ScreenRecording.DEFAULT_SECONDS}.",
                    )
                }
            },
        )
        add(
            tool(
                "run_steps",
                { Strings.phoneToolRunSteps() },
                "Run 1-16 UI steps in one call with one final observation; each step uses `op` and one locator.",
            ) {
                schema(required = listOf("steps")) {
                    putJsonObject("steps") {
                        put("type", "array")
                        putJsonObject("items") {
                            put("type", "object")
                            putJsonObject("properties") {
                                enumProp(
                                    "op",
                                    listOf(
                                        "open_app",
                                        "tap",
                                        "long_press",
                                        "swipe",
                                        "scroll",
                                        "type_text",
                                        "press_key",
                                        "wait",
                                        "release_gui",
                                    ),
                                )
                                prop("app", "string")
                                prop("uri", "string")
                                prop("action", "string")
                                enumProp("display", listOf("auto", "background", "main"))
                                prop("node", "integer")
                                prop("match", "string")
                                prop("id", "string")
                                prop("x", "integer")
                                prop("y", "integer")
                                prop("x1", "integer")
                                prop("y1", "integer")
                                prop("x2", "integer")
                                prop("y2", "integer")
                                coordinateSpace()
                                prop("text", "string")
                                prop("submit", "boolean")
                                prop("append", "boolean")
                                enumProp(
                                    "key",
                                    listOf("back", "home", "recents", "enter", "delete", "paste"),
                                )
                                enumProp("direction", listOf("up", "down", "left", "right"))
                                enumProp("amount", listOf("page", "small"))
                                prop("duration_ms", "integer")
                                prop("close_background", "boolean")
                            }
                            putJsonArray("required") { add("op") }
                        }
                    }
                    prop("step_delay_ms", "integer", "0-1000, default 50.")
                    prop("abort_on_window_change", "boolean")
                    coordinateSpace()
                    after()
                }
            },
        )
        add(
            tool(
                "release_gui",
                { Strings.phoneToolReleaseGui() },
                "Release phone GUI control (sleeps background screen unless close_background=true).",
            ) {
                schema {
                    prop("close_background", "boolean")
                }
            },
        )
    }
}
