package com.dzshzx.zeta.phone

import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.schedule.UnattendedRun
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.tools.CallContext
import com.dzshzx.zeta.phone.tools.PhoneToolGroups
import com.dzshzx.zeta.phone.tools.toolFailure
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add

internal fun PhoneTools.call(
    name: String,
    a: JsonObject,
    toolUseId: String?,
    harness: String,
): JsonObject {
    PhoneToolGroups.find(name)?.let { group ->
        reportCall(toolUseId, name, a)
        return group.call(
            CallContext(context, backend, unattended as UnattendedRun?, harness),
            name,
            a,
        )
    }
    if (name == "release_gui") {
        return releaseGui(closeBackground = a.bool("close_background") == true)
    }
    if (name == "screen_record" && a.str("action") != "start") {
        val notes =
            synchronized(lock) {
                slot.justWoke = false
                val touched = touchedByUser.getAndSet(false)
                if (touched) forget()
                reportCall(toolUseId, name, a)
                callNotes(name, touched, skip = false)
            }
        return withNotes(recorder.stop(a.str("action")), notes)
    }
    ScreenToolPreValidator.validate(name, a)?.let { problem ->
        return toolFailure(problem)
    }
    return synchronized(lock) { callScreenTool(name, a, toolUseId) }
}

private fun PhoneTools.callScreenTool(name: String, a: JsonObject, toolUseId: String?): JsonObject {
    slot.justWoke = false
    val touched = touchedByUser.getAndSet(false)
    if (touched) forget()
    val skip = touched && onAgentDisplay && name in BLIND_ACTIONS
    val notes = callNotes(name, touched, skip)
    reportCall(toolUseId, name, a)
    val result =
        if (skip) skippedAction(a)
        else if (name == "wait") screenTool(name, a)
        else {
            val gate = mainDisplayGate
            if (gate != null) {
                val targetsMain = targetsMainDisplay(onAgentDisplay, name, a)
                gate.withDisplay(onAgentDisplay = !targetsMain) { screenTool(name, a) }
            } else screenTool(name, a)
        }
    if (name == "open_app" || name == "show_to_user") {
        val onMainScreen = !onAgentDisplay
        main.post { actingOnMain = onMainScreen }
    }
    return withNotes(result, notes)
}

private fun PhoneTools.callNotes(name: String, touched: Boolean, skip: Boolean): List<String> =
    buildList {
        if (touched) add("用户刚才在后台屏幕上手动操作过，画面可能变了")
        if (skip) add("所以这次的 $name 没有执行：请按下面的新画面重新决定")
        while (true) add(userNotes.poll() ?: break)
    }

private fun PhoneTools.skippedAction(a: JsonObject): JsonObject =
    ready()?.let { toolFailure(it) }
        ?: JsonObject(
            observe(screenshot = a.bool("screenshot") == true, maxNodes = 60) +
                ("isError" to JsonPrimitive(true)),
        )

private fun PhoneTools.screenTool(name: String, a: JsonObject): JsonObject =
    when (name) {
        "screen" -> look(a)
        "tap" -> act(a, visible = true) { screen, notes -> tapTimes(screen, a, notes) }
        "long_press" ->
            act(a, visible = true) { screen, notes ->
                tap(
                    screen,
                    a,
                    longPressMs = (a.int("duration_ms") ?: 700).coerceIn(300, 5000).toLong(),
                    notes,
                )
            }
        "swipe" -> act(a, visible = true) { screen, _ -> swipe(screen, a) }
        "scroll" -> act(a, settleMs = 0) { screen, notes -> scroll(screen, a, notes) }
        "type_text" -> act(a) { screen, notes -> typeText(screen, a, notes) }
        "press_key" ->
            act(a, visible = true) { _, notes -> pressKey(a.str("key").orEmpty(), notes) }
        "wait" -> waitFor(a)
        "open_app" -> openApp(a)
        "show_to_user" -> showToUser(a)
        "screen_record" -> record(a)
        else -> toolFailure("没有这个工具：$name")
    }

private fun PhoneTools.look(a: JsonObject): JsonObject {
    val problem = a.str("display")?.let { switchTo(it) } ?: ready()
    if (problem != null) return toolFailure(problem)
    return observe(
        screenshot = a.bool("screenshot") == true,
        maxNodes = (a.int("max_nodes") ?: 80).coerceIn(10, 250),
        detail = true,
        allowAutoScreenshotFallback = true,
    )
}

private fun PhoneTools.switchTo(target: String): String? =
    when (target.lowercase()) {
        "main" -> {
            onAgentDisplay = false
            null
        }
        "background" ->
            if (screenRef?.alive == true) {
                onAgentDisplay = true
                null
            } else "现在没有后台屏幕：用 open_app 打开应用时会自动建一块"
        else -> "display 只能是 main 或 background"
    }

private val BLIND_ACTIONS = setOf("tap", "long_press", "swipe", "scroll", "type_text", "press_key")

private val GLOBAL_MAIN_KEYS = setOf("wake", "notifications", "quick_settings")

/** 判定本次屏幕工具调用是否会触及物理主屏（含从后台屏切主屏的 `show_to_user`/`open_app`/`screen` 与全局主屏按键）。 */
internal fun targetsMainDisplay(onAgentDisplay: Boolean, name: String, a: JsonObject): Boolean {
    if (!onAgentDisplay) return true
    if (name == "show_to_user") return true
    if ((name == "open_app" || name == "screen") && a.str("display")?.lowercase() == "main") {
        return true
    }
    if (name == "press_key" && a.str("key")?.lowercase() in GLOBAL_MAIN_KEYS) return true
    return false
}
