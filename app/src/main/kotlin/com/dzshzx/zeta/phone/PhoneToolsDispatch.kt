package com.dzshzx.zeta.phone

import android.view.accessibility.AccessibilityNodeInfo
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
        // 纯文本/数据查询类工具不得覆写 GUI 活跃期或暂停/接管态的悬浮胶囊步骤描述
        if (!engagedThisTurn && !paused && !userControlling) {
            reportCall(toolUseId, name, a)
        }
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
        lock.lockInterruptibly()
        val notes =
            try {
                checkNotCancelled()
                slot.justWoke = false
                val touched = touchedByUser.getAndSet(false)
                if (touched) forget()
                reportCall(toolUseId, name, a)
                callNotes(name, touched, skip = false)
            } finally {
                lock.unlock()
            }
        return withNotes(recorder.stop(a.str("action")), notes)
    }
    ScreenToolPreValidator.validate(name, a)?.let { problem ->
        return toolFailure(problem)
    }
    lock.lockInterruptibly()
    return try {
        callScreenTool(name, a, toolUseId)
    } finally {
        lock.unlock()
    }
}

private fun PhoneTools.callScreenTool(name: String, a: JsonObject, toolUseId: String?): JsonObject {
    checkNotCancelled()
    val startReleaseSeq = refreshCurrentStartReleaseSeq()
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
                val targetsMain = targetsMainDisplay(canvasState.get(), name, a)
                gate.withDisplay(onAgentDisplay = !targetsMain) { screenTool(name, a) }
            } else screenTool(name, a)
        }
    if (
        (name == "screen" || name == "open_app" || name == "show_to_user") &&
            canvasState.get() !is CanvasState.Unbound
    ) {
        postActingOnMain(onMain = !onAgentDisplay, expectedReleaseSeq = startReleaseSeq)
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
    readyFailure()
        ?: JsonObject(
            observe(screenshot = a.bool("screenshot") == true, maxNodes = 60) +
                ("isError" to JsonPrimitive(true)),
        )

internal fun isPureCoordinateAction(a: JsonObject): Boolean =
    a.int("node") == null && ControlSelector.of(a.str("match"), a.str("id")) == null

private fun PhoneTools.screenTool(name: String, a: JsonObject): JsonObject =
    when (name) {
        "screen" -> look(a)
        "tap" ->
            act(a, visible = true, stickyVisionEligible = isPureCoordinateAction(a)) { screen, notes
                ->
                tapTimes(screen, a, notes)
            }
        "long_press" ->
            act(a, visible = true, stickyVisionEligible = isPureCoordinateAction(a)) { screen, notes
                ->
                tap(
                    screen,
                    a,
                    longPressMs = (a.int("duration_ms") ?: 700).coerceIn(300, 5000).toLong(),
                    notes,
                )
            }
        "swipe" ->
            act(a, visible = true, stickyVisionEligible = true) { screen, _ -> swipe(screen, a) }
        "scroll" -> {
            val unsetTarget = isPureCoordinateAction(a)
            val stickyFast = isStickyFastVisionActive(display, a, unsetTarget)
            var afterRoots: Pair<Int, List<AccessibilityNodeInfo>>? = null
            act(
                a,
                settleMs = 0,
                checkVisionUnchanged = true,
                stickyVisionEligible = unsetTarget,
                reusedRootsProvider = { afterRoots },
            ) { screen, notes ->
                val out = scroll(screen, a, notes, fastVisionOverride = stickyFast)
                afterRoots = out.afterRoots
                out.error
            }
        }
        "type_text" ->
            act(a, stickyVisionEligible = isPureCoordinateAction(a)) { screen, notes ->
                typeText(screen, a, notes)
            }
        "press_key" ->
            act(a, visible = true, stickyVisionEligible = true) { _, notes ->
                pressKey(a.str("key").orEmpty(), notes)
            }
        "wait" -> waitFor(a)
        "open_app" -> openApp(a)
        "show_to_user" -> showToUser(a)
        "run_steps" -> runSteps(a)
        "screen_record" -> record(a)
        else -> toolFailure("没有这个工具：$name")
    }

private fun PhoneTools.look(a: JsonObject): JsonObject {
    val rawDisplay = a.str("display")
    val request =
        DisplayRequest.parse(rawDisplay).let {
            it.value ?: return toolFailure(it.problem.orEmpty())
        }
    val route =
        CanvasRouter.routeScreen(
            state = canvasState.get(),
            request = request,
            explicitDisplayArg = rawDisplay != null,
            aliveScreen = screenRef?.takeIf { it.alive },
        )
    when (route) {
        is CanvasRoute.Unavailable -> {
            if (canvasState.get() is CanvasState.Background) {
                markBackgroundDisconnected(route.reason, route.lostDisplayId)
            }
            return CanvasRouter.displayUnavailableFailure(
                route.reason,
                route.lostDisplayId,
                route.message,
            )
        }
        is CanvasRoute.UseMain -> {
            transitionCanvas(
                CanvasState.Main(explicit = route.explicit),
                invalidateObservations = route.switchedCanvas,
            )
        }
        is CanvasRoute.UseBackground -> {
            if (route.switchedCanvas) {
                transitionCanvas(
                    CanvasState.Background(route.displayId, nextDisplayGeneration()),
                    invalidateObservations = true,
                )
            }
            readyFailure()?.let {
                return it
            }
        }
    }
    return observe(
        screenshot = a.bool("screenshot") == true,
        maxNodes = (a.int("max_nodes") ?: 80).coerceIn(10, 250),
        detail = true,
        allowAutoScreenshotFallback = true,
        observeMode = parseObserveMode(a),
        imageMaxEdge = parseOptionalImageMaxEdge(a),
    )
}

private val BLIND_ACTIONS = setOf("tap", "long_press", "swipe", "scroll", "type_text", "press_key")

/**
 * 判定本次屏幕工具调用是否会触及物理主屏；`BackgroundDisconnected` 墓碑态下除显式 `display=main` 恢复外一律不进主屏闸门，立即 fail-closed。
 */
internal fun targetsMainDisplay(state: CanvasState, name: String, a: JsonObject): Boolean {
    if (state is CanvasState.BackgroundDisconnected) {
        return when (name) {
            "screen",
            "open_app" -> a.str("display")?.trim()?.lowercase() == "main"
            "run_steps" -> {
                val steps = a["steps"] as? kotlinx.serialization.json.JsonArray ?: return false
                steps.any { el ->
                    val obj = el as? JsonObject ?: return@any false
                    resolveStepOp(obj) == "open_app" &&
                        obj.str("display")?.trim()?.lowercase() == "main"
                }
            }
            else -> false
        }
    }
    return targetsMainDisplay(state.isBackground, name, a)
}

/** 判定本次屏幕工具调用是否会触及物理主屏（含从后台屏切主屏的 `show_to_user`/`open_app`/`screen` 与全局主屏按键）。 */
internal fun targetsMainDisplay(onAgentDisplay: Boolean, name: String, a: JsonObject): Boolean {
    if (!onAgentDisplay) return true
    if (name == "show_to_user") return true
    if (
        (name == "open_app" || name == "screen") && a.str("display")?.trim()?.lowercase() == "main"
    ) {
        return true
    }
    if (name == "press_key" && a.str("key")?.lowercase() in PhoneTools.GLOBAL_KEYS) return true
    if (name == "run_steps") {
        val steps = a["steps"] as? kotlinx.serialization.json.JsonArray ?: return false
        return steps.any { el ->
            val obj = el as? JsonObject ?: return@any false
            when (resolveStepOp(obj)) {
                "open_app" -> obj.str("display")?.trim()?.lowercase() == "main"
                "press_key" -> obj.str("key")?.lowercase() in PhoneTools.GLOBAL_KEYS
                else -> false
            }
        }
    }
    return false
}
