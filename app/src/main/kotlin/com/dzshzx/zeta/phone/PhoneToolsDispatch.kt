// PhoneTools 的 MCP 分发：tools/call 交给不碰屏幕的工具组，或在屏幕锁里交给屏幕这一套工具；
// 屏幕工具调用前先处理现场（用户动过后台屏幕、要附在结果前面的话），再按工具名分派。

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
): JsonObject =
    PhoneToolGroups.find(name)?.let { group ->
        reportCall(toolUseId, name, a)
        group.call(
            CallContext(context, backend, unattended as UnattendedRun?, harness),
            name,
            a,
        )
    } ?: synchronized(lock) { callScreenTool(name, a, toolUseId) }

/** 屏幕这一套工具的一次调用。只在持着 [lock] 时调用。 */
private fun PhoneTools.callScreenTool(name: String, a: JsonObject, toolUseId: String?): JsonObject {
    slot.justWoke = false
    // 用户在后台屏幕上动过手：画面可能已经不是 Claude 上次看到的样子，旧的控件编号作废
    val touched = touchedByUser.getAndSet(false)
    if (touched) forget()
    // 这次的动作是照着旧画面定的，照做可能点错：不执行，把新画面交回去
    val skip = touched && onAgentDisplay && name in BLIND_ACTIONS
    val notes = callNotes(name, touched, skip)
    reportCall(toolUseId, name, a)
    val result = if (skip) skippedAction(a) else screenTool(name, a)
    // 开应用、移到主屏之后才知道落在哪块屏上
    if (name == "open_app" || name == "show_to_user") {
        val onMainScreen = !onAgentDisplay
        main.post { actingOnMain = onMainScreen }
    }
    return withNotes(result, notes)
}

/** 这次调用的结果前面要说的话：用户动过后台屏幕、动作因此没执行，和用户在界面上留给 Claude 的话。 */
private fun PhoneTools.callNotes(name: String, touched: Boolean, skip: Boolean): List<String> =
    buildList {
        if (touched) add("用户刚才在后台屏幕上手动操作过，画面可能变了")
        if (skip) add("所以这次的 $name 没有执行：请按下面的新画面重新决定")
        while (true) add(userNotes.poll() ?: break)
    }

/** 照着旧画面定的动作没有执行：交回新画面，算出错。 */
private fun PhoneTools.skippedAction(a: JsonObject): JsonObject =
    ready()?.let { toolFailure(it) }
        ?: JsonObject(
            observe(screenshot = a.bool("screenshot") == true, maxNodes = 60) +
                ("isError" to JsonPrimitive(true)),
        )

/** 按工具名分派屏幕这一套工具。 */
private fun PhoneTools.screenTool(name: String, a: JsonObject): JsonObject =
    when (name) {
        "screen" -> look(a)
        "tap" -> act(a) { screen, notes -> tapTimes(screen, a, notes) }
        "long_press" ->
            act(a) { screen, notes ->
                tap(
                    screen,
                    a,
                    longPressMs = (a.int("duration_ms") ?: 700).coerceIn(300, 5000).toLong(),
                    notes,
                )
            }
        "swipe" -> act(a) { screen, _ -> swipe(screen, a) }
        // 滚动自己等到画面停下来
        "scroll" -> act(a, settleMs = 0) { screen, notes -> scroll(screen, a, notes) }
        "type_text" -> act(a) { screen, notes -> typeText(screen, a, notes) }
        "press_key" -> act(a) { _, notes -> pressKey(a.str("key").orEmpty(), notes) }
        "wait" -> waitFor(a)
        "open_app" -> openApp(a)
        "show_to_user" -> showToUser(a)
        "screen_record" -> record(a)
        else -> toolFailure("没有这个工具：$name")
    }

/** screen 工具：按需换屏，再看屏。 */
private fun PhoneTools.look(a: JsonObject): JsonObject {
    // 切到后台屏幕时也在 ready() 里唤醒
    val problem = a.str("display")?.let { switchTo(it) } ?: ready()
    if (problem != null) return toolFailure(problem)
    return observe(
        screenshot = a.bool("screenshot") == true,
        maxNodes = (a.int("max_nodes") ?: 80).coerceIn(10, 250),
        detail = true,
    )
}

/** screen 的 display 参数：换到主屏或后台屏幕。返回问题，没有问题返回 null。 */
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

/** 照着画面定下的动作：用户在后台屏幕上动过手之后不能照旧执行。 */
private val BLIND_ACTIONS = setOf("tap", "long_press", "swipe", "scroll", "type_text", "press_key")
