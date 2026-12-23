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
    private fun JsonObjectBuilder.after() {
        prop(
            "screenshot",
            "boolean",
            "Also return a screenshot taken after the action. Default false.",
        )
        enumProp(
            "observe_mode",
            listOf("auto", "tree", "fast_vision", "hybrid", "none"),
            "Observation format after action: auto (tree, or tree+screenshot if screenshot=true), tree (control tree only, never attaches screenshot), fast_vision (compact screenshot only, skips slow control tree walk, coordinates normalized 0..999), hybrid (tree + screenshot), or none.",
        )
        prop(
            "image_max_edge",
            "integer",
            "Optional max long edge in pixels for returned screenshot (320-1568; default 960 in fast_vision, 1568 otherwise).",
        )
    }

    private fun JsonObjectBuilder.target(insteadOfNode: Boolean = true) {
        val instead = if (insteadOfNode) " instead of node" else ""
        prop(
            "match",
            "string",
            "Find the control by its text or content description$instead: exact match first, else the start, else contained; not case-sensitive.",
        )
        prop(
            "id",
            "string",
            "Find the control by resource id (e.g. com.android.settings:id/search or just search)$instead.",
        )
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

    private fun JsonObjectBuilder.coordinateSpace() {
        enumProp(
            "coordinate_space",
            listOf(
                CoordinateSpace.IMAGE_PX.wire,
                CoordinateSpace.NORMALIZED.wire,
                CoordinateSpace.SCREEN.wire,
            ),
            "Optional coordinate space: image_px (default, matches latest image_size=WxH), normalized (0-1000 across the display), or screen. Omit for node/match/id.",
        )
    }

    val tools: List<PhoneTool> = buildList {
        add(
            tool(
                "screen",
                { Strings.phoneToolScreen() },
                "Read the current screen: the foreground app, coordinate_contract, and a numbered list of visible controls (index, text, kind, flags). Optionally a screenshot.",
                readOnly = true,
            ) {
                schema {
                    enumProp(
                        "display",
                        listOf("auto", "background", "main"),
                        "Smart canvas routing: auto (default: stay on active canvas, attach to live background screen when unbound, or fail with DISPLAY_UNAVAILABLE if background display disconnected), background (require live background display), or main (explicitly switch to main screen).",
                    )
                    prop(
                        "screenshot",
                        "boolean",
                        "Also return a screenshot. Default false; use it when the list of controls is not enough.",
                    )
                    prop(
                        "max_nodes",
                        "integer",
                        "How many controls to list at most (10-250, default 80).",
                    )
                    enumProp(
                        "observe_mode",
                        listOf("auto", "tree", "fast_vision", "hybrid", "none"),
                        "Observation format: auto (default tree), fast_vision (compact screenshot only, skips control tree), tree, hybrid, or none.",
                    )
                    prop(
                        "image_max_edge",
                        "integer",
                        "Optional max long edge in pixels for screenshot (320-1568; default 1056).",
                    )
                }
            },
        )
        add(
            tool(
                "tap",
                { Strings.phoneToolTap() },
                "Tap a control (by its index from the latest observation, or found by text / resource id), a point (x, y), or the centre of a box (x1, y1, x2, y2). Coordinates default to image_px matching latest image_size.",
            ) {
                schema {
                    prop("node", "integer", "Index of the control to tap.")
                    target()
                    prop("x", "integer", "X coordinate, when not using node/match/id.")
                    prop("y", "integer", "Y coordinate, when not using node/match/id.")
                    prop("x1", "integer", "Box left X (taps centre of x1,y1,x2,y2).")
                    prop("y1", "integer", "Box top Y (taps centre of x1,y1,x2,y2).")
                    prop("x2", "integer", "Box right X (taps centre of x1,y1,x2,y2).")
                    prop("y2", "integer", "Box bottom Y (taps centre of x1,y1,x2,y2).")
                    coordinateSpace()
                    prop(
                        "count",
                        "integer",
                        "Taps in quick succession at the target's centre (1-${MultiTap.MAX}, default 1; 2 is a double tap).",
                    )
                    after()
                }
            },
        )
        add(
            tool(
                "long_press",
                { Strings.phoneToolLongPress() },
                "Press and hold a control or a point. Coordinates default to image_px matching latest image_size.",
            ) {
                schema {
                    prop("node", "integer", "Index of the control.")
                    target()
                    prop("x", "integer", "X coordinate, when not using node/match/id.")
                    prop("y", "integer", "Y coordinate, when not using node/match/id.")
                    coordinateSpace()
                    prop("duration_ms", "integer", "How long to hold (300-5000, default 700).")
                    after()
                }
            },
        )
        add(
            tool(
                "swipe",
                { Strings.phoneToolSwipe() },
                "Swipe from one point to another, for precise drags (sliders, maps, carousels). To browse a list use scroll. " +
                    "With hold_ms it presses and holds at the start before moving: drag and drop (reorder list items, move icons).",
            ) {
                schema(required = listOf("x1", "y1", "x2", "y2")) {
                    prop("x1", "integer", "Start X in coordinate_space (default image_px).")
                    prop("y1", "integer", "Start Y in coordinate_space (default image_px).")
                    prop("x2", "integer", "End X in coordinate_space (default image_px).")
                    prop("y2", "integer", "End Y in coordinate_space (default image_px).")
                    coordinateSpace()
                    prop(
                        "duration_ms",
                        "integer",
                        "Duration (50-5000, default 300). Slower swipes scroll more precisely.",
                    )
                    prop(
                        "hold_ms",
                        "integer",
                        "Press and hold at the start this long before moving (0-${GesturePlan.MAX_PRESS_MS}, default 0; about 800 picks up most draggable items).",
                    )
                    after()
                }
            },
        )
        add(
            tool(
                "scroll",
                { Strings.phoneToolScroll() },
                "Scroll the main list of the screen, or the list containing the control given by node / match / id, and report whether the content moved and whether the end was reached.",
            ) {
                schema(required = listOf("direction")) {
                    enumProp(
                        "direction",
                        listOf("up", "down", "left", "right"),
                        "Where the new content should come from: down reveals content further down.",
                    )
                    enumProp(
                        "amount",
                        listOf("page", "small"),
                        "page (default) is about one screen; small nudges an item into view.",
                    )
                    prop("node", "integer", "Index of the list, or of any control inside it.")
                    target()
                    after()
                }
            },
        )
        add(
            tool(
                "type_text",
                { Strings.phoneToolTypeText() },
                "Put text into an input field: the one given by node or match/id, or else the field that has focus. Replaces what is there unless append is true; an empty text clears the field. The result says if the field reads back differently.",
            ) {
                schema(required = listOf("text")) {
                    prop("text", "string", "The text to enter. Empty clears the field.")
                    prop(
                        "node",
                        "integer",
                        "Index of the input field. Omit to use the focused field.",
                    )
                    prop(
                        "match",
                        "string",
                        "Find the field by its text, hint or content description instead of node.",
                    )
                    prop("id", "string", "Find the field by resource id instead of node.")
                    prop(
                        "append",
                        "boolean",
                        "Add to the existing text instead of replacing it. Default false.",
                    )
                    prop(
                        "submit",
                        "boolean",
                        "Press Enter / the keyboard's action button afterwards. Default false.",
                    )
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
                        "back, home, recents (app switcher), enter, delete (backspace), paste (the clipboard into the focused field), " +
                            "wake (turn the screen on), notifications (open the shade), quick_settings. " +
                            "home and recents do not exist on the background screen; wake, notifications and quick_settings always act on the main screen.",
                    )
                    after()
                }
            },
        )
        add(
            tool(
                "wait",
                { Strings.phoneToolWait() },
                "Wait, then return the fresh screen: for a fixed time, until a control matching match/id appears (or is gone), or until an app is in front. " +
                    "Fails with the current screen if the condition is not met in time.",
                readOnly = true,
            ) {
                schema {
                    target(insteadOfNode = false)
                    prop(
                        "gone",
                        "boolean",
                        "With match/id: wait until no such control is left. Default false.",
                    )
                    prop(
                        "app",
                        "string",
                        "Wait until this app (name or package) is in front on the current screen.",
                    )
                    prop(
                        "timeout_ms",
                        "integer",
                        "Give up after this long when waiting for a control or an app (500-60000, default 10000).",
                    )
                    prop(
                        "duration_ms",
                        "integer",
                        "Without match/id/app: just wait this long (100-30000, default 1000).",
                    )
                    after()
                }
            },
        )
        add(
            tool(
                "open_app",
                { Strings.phoneToolOpenApp() },
                "Open an app, a link or deep link (uri), or an intent action such as a settings page, by default on the hidden background screen. " +
                    "Later tools act on the screen it opened on.",
            ) {
                schema {
                    prop(
                        "app",
                        "string",
                        "App name as shown on the home screen (e.g. 微信) or package name (e.g. com.tencent.mm). With uri/action: the app that should handle it.",
                    )
                    prop(
                        "uri",
                        "string",
                        "A link or deep link to open (https://..., geo:..., an app's own scheme). Only real URIs, never made-up ones.",
                    )
                    prop(
                        "action",
                        "string",
                        "An intent action, e.g. android.settings.WIFI_SETTINGS, android.settings.APPLICATION_DETAILS_SETTINGS (with uri package:<name>). Default with uri: VIEW.",
                    )
                    enumProp(
                        "display",
                        listOf("auto", "background", "main"),
                        "auto (default): the background screen, except the home screen, system UI and apps already in front of the user, which stay on the main screen. " +
                            "background: insist on the background screen. main: open it in front of the user.",
                    )
                    after()
                }
            },
        )
        add(
            tool(
                "show_to_user",
                { Strings.phoneToolShowToUser() },
                "Move the app on the background screen to the main screen, in front of the user, for steps they must do themselves (payment, password, captcha, a login or permission prompt) or to show them the result. Afterwards tools act on the main screen.",
            ) {
                schema {
                    prop("reason", "string", "Short reason, e.g. 需要你输入支付密码.")
                    after()
                }
            },
        )
        add(
            tool(
                "screen_record",
                { Strings.phoneToolScreenRecord() },
                "Record the current screen (background or main, whichever the other tools act on) to an mp4. " +
                    "start, do the steps, then stop: the result gives the video's path on the computer this conversation runs on.",
            ) {
                schema(required = listOf("action")) {
                    enumProp("action", listOf("start", "stop"), "start or stop recording.")
                    prop(
                        "time_limit_seconds",
                        "integer",
                        "start: stop by itself after this long (1-${ScreenRecording.MAX_SECONDS}, default ${ScreenRecording.DEFAULT_SECONDS}); stop still returns the file.",
                    )
                }
            },
        )
        add(
            tool(
                "run_steps",
                { Strings.phoneToolRunSteps() },
                "Execute 1-16 predictable UI steps in ONE round-trip without intermediate observations, returning ONE fresh observation at the end (or immediately on error/window change). Use `op` to name each step (never `action`, which is reserved for open_app intent actions). `step_delay_ms` already spaces consecutive taps—do not insert unnecessary `wait` steps between taps. In each step specify ONLY ONE locator (`node`, `match`/`id`, or `x`/`y`+`coordinate_space`) and omit unused empty fields.",
            ) {
                schema(required = listOf("steps")) {
                    putJsonObject("steps") {
                        put("type", "array")
                        put(
                            "description",
                            "Ordered list of 1-16 steps. Each step MUST specify `op` and that op's parameters.",
                        )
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
                                    "Step operation type (required).",
                                )
                                prop(
                                    "app",
                                    "string",
                                    "For open_app: app name or package name (e.g. com.android.settings).",
                                )
                                prop("uri", "string", "For open_app: link or deep link URI.")
                                prop(
                                    "action",
                                    "string",
                                    "For open_app: Android intent action (e.g. android.settings.DEVICE_INFO_SETTINGS).",
                                )
                                enumProp(
                                    "display",
                                    listOf("auto", "background", "main"),
                                    "For open_app: target display.",
                                )
                                prop(
                                    "node",
                                    "integer",
                                    "For tap/long_press/type_text/scroll: control index from latest tree.",
                                )
                                prop(
                                    "match",
                                    "string",
                                    "For tap/long_press/type_text/scroll: control text or content-desc.",
                                )
                                prop(
                                    "id",
                                    "string",
                                    "For tap/long_press/type_text/scroll: control resource id.",
                                )
                                prop("x", "integer", "For tap/long_press: X coordinate.")
                                prop("y", "integer", "For tap/long_press: Y coordinate.")
                                prop("x1", "integer", "For swipe or box tap: start/left X.")
                                prop("y1", "integer", "For swipe or box tap: start/top Y.")
                                prop("x2", "integer", "For swipe or box tap: end/right X.")
                                prop("y2", "integer", "For swipe or box tap: end/bottom Y.")
                                enumProp(
                                    "coordinate_space",
                                    listOf(
                                        CoordinateSpace.IMAGE_PX.wire,
                                        CoordinateSpace.NORMALIZED.wire,
                                        CoordinateSpace.SCREEN.wire,
                                    ),
                                    "Optional coordinate_space (default image_px matching latest image_size).",
                                )
                                prop("text", "string", "For type_text: text to enter.")
                                prop("submit", "boolean", "For type_text: press Enter afterwards.")
                                prop(
                                    "append",
                                    "boolean",
                                    "For type_text: append instead of replace.",
                                )
                                prop(
                                    "key",
                                    "string",
                                    "For press_key: back|home|recents|enter|delete|paste.",
                                )
                                enumProp(
                                    "direction",
                                    listOf("up", "down", "left", "right"),
                                    "For scroll: direction.",
                                )
                                enumProp("amount", listOf("page", "small"), "For scroll: distance.")
                                prop(
                                    "duration_ms",
                                    "integer",
                                    "For wait/long_press/swipe: duration in ms.",
                                )
                                prop(
                                    "close_background",
                                    "boolean",
                                    "For release_gui: close background virtual screen.",
                                )
                            }
                            putJsonArray("required") { add("op") }
                        }
                    }
                    prop(
                        "step_delay_ms",
                        "integer",
                        "Brief pause between steps in ms (0-1000, default 50).",
                    )
                    prop(
                        "abort_on_window_change",
                        "boolean",
                        "Stop remaining steps early if foreground app unexpectedly changes mid-batch. Default false.",
                    )
                    enumProp(
                        "coordinate_space",
                        listOf(
                            CoordinateSpace.IMAGE_PX.wire,
                            CoordinateSpace.NORMALIZED.wire,
                            CoordinateSpace.SCREEN.wire,
                        ),
                        "Optional default coordinate_space inherited by any step with x/y or x1..y2 (default image_px).",
                    )
                    after()
                }
            },
        )
        add(
            tool(
                "release_gui",
                { Strings.phoneToolReleaseGui() },
                "Release the phone screen overlay/capsule when you are done operating the GUI (or switching back to pure text work). " +
                    "By default sleeps the background virtual screen and returns audio focus; pass close_background: true to close it.",
            ) {
                schema {
                    prop(
                        "close_background",
                        "boolean",
                        "Close the background virtual screen instead of sleeping it. Default false.",
                    )
                }
            },
        )
    }
}
