// PhoneTools 的开应用（open_app：桌面图标、链接、intent，默认开在后台屏幕上）
// 和移到主屏（show_to_user、界面上的移到主屏），以及读系统任务栈。

package com.dzshzx.zeta.phone

import android.view.Display
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.RootExec
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.tools.toolFailure
import kotlinx.serialization.json.JsonObject

internal fun PhoneTools.match(query: String): List<InstalledApps.Launcher> =
    observer.matchApps(query)

/** 打开应用，或者把链接、intent 动作（设置页之类）交给系统，默认在后台屏幕上。 给了 app 又给了 uri / action 时，限定由这个应用处理。 */
internal fun PhoneTools.openApp(a: JsonObject): JsonObject {
    val request = OpenRequest.parse(a).let { it.value ?: return toolFailure(it.problem.orEmpty()) }
    val opening = openingApp(request).let { it.value ?: return toolFailure(it.problem.orEmpty()) }
    val app = opening.launcher
    val appPackage = opening.packageName
    // 谁来处理：从桌面图标启动就是这个应用；intent 先问系统会交给谁（几个应用都能处理时是系统的选择界面）
    val handled =
        if (request.isIntent)
            intentHandler(request, opening).let {
                it.value ?: return toolFailure(it.problem.orEmpty())
            }
        else OpenHandler(appPackage, app!!.label)
    val handler = handled.packageName
    val label = handled.label
    val requested = a.str("display")?.lowercase() ?: "auto"
    if (requested !in setOf("auto", "background", "main"))
        return toolFailure("display 只能是 auto、background 或 main")
    val notes = ArrayList<String>()
    val screen =
        if (requested != "main") {
            val resolved = backgroundFor(requested, handled, notes)
            resolved.problem?.let {
                return toolFailure(it)
            }
            resolved.value
        } else null
    val target = screen?.displayId ?: mainDisplay
    // 在后台屏幕上运行的应用先禁掉音频焦点：不会突然出声，也不打断用户在听的东西
    if (screen != null && handler != null)
        slot.audio.mute(handler, screen.displayId, ::foregroundOnMain)
    rootError(startCommand(request, opening, target))?.let {
        return toolFailure(it)
    }
    // 开到了主屏上：之前为后台屏幕禁掉的音频焦点改回去
    if (screen == null && handler != null) slot.audio.movedToMain(handler)
    onAgentDisplay = screen != null
    val opened = if (request.isIntent) (request.uri ?: request.action) + "（由 $label 处理）" else label
    if (screen != null) {
        notes += "已在后台屏幕上打开 $opened"
        slot.opened(screen, label)
    } else if (request.isIntent) {
        notes += "已在主屏上打开 $opened"
    }
    sleep(OPEN_SETTLE_MS)
    return observe(screenshot = a.bool("screenshot") == true, maxNodes = 60, notes = notes)
}

/** open_app 指定的应用：桌面图标 [launcher]（找得到时）和包名 [packageName]。没给 app 时两样都是 null。 */
private class OpeningApp(val launcher: InstalledApps.Launcher?, val packageName: String?)

/** 打开的东西由谁处理：包名 [packageName]（系统的选择界面时为 null）和给 Claude 看的名字 [label]。 */
private class OpenHandler(val packageName: String?, val label: String)

/** 按 open_app 的 app 找应用：对得上一个就用它；只处理链接、没有桌面图标的应用按包名原样用。 */
private fun PhoneTools.openingApp(request: OpenRequest): Checked<OpeningApp> {
    val query = request.app ?: return Checked.ok(OpeningApp(null, null))
    val found = match(query)
    val exact = found.firstOrNull {
        it.packageName == query || it.label.equals(query, ignoreCase = true)
    }
    val app = exact ?: found.singleOrNull()
    if (app == null && found.size > 1) {
        return Checked.bad(
            "有多个应用匹配“$query”：" +
                found.take(8).joinToString("、") { "${it.label}（${it.packageName}）" } +
                "。请用包名指明",
        )
    }
    // 只处理链接、没有桌面图标的应用：按包名原样用
    val appPackage =
        app?.packageName
            ?: query.takeIf { request.isIntent && '.' in it && ' ' !in it }
            ?: return Checked.bad("没有找到应用“$query”，可以用 find_apps 查一下")
    return Checked.ok(OpeningApp(app, appPackage))
}

/** intent 先问系统会交给谁（几个应用都能处理时是系统的选择界面）。 */
private fun PhoneTools.intentHandler(
    request: OpenRequest,
    opening: OpeningApp,
): Checked<OpenHandler> {
    val appPackage = opening.packageName
    val resolve =
        "cmd package resolve-activity --brief --user 0 -a " +
            RootExec.quote(request.intentAction) +
            (request.uri?.let { " -d " + RootExec.quote(it) } ?: "") +
            (appPackage?.let { " -p " + RootExec.quote(it) } ?: "")
    val component =
        SystemOutput.resolvedComponent(root(resolve).stdout)
            ?: return Checked.bad(
                "没有应用能打开 " +
                    (request.uri ?: request.action) +
                    (appPackage?.let { "（限定在 $it）" } ?: ""),
            )
    val handler = component.substringBefore('/').takeUnless { SystemOutput.isChooser(component) }
    val label = if (handler == null) "选择打开方式的界面" else opening.launcher?.label ?: appLabel(handler)
    return Checked.ok(OpenHandler(handler, label))
}

/**
 * display 不是 main 时开在哪块后台屏幕上：不该开后台屏时返回 ok(null)（在主屏打开）；建屏失败时，只有调用方传的 `"auto"` 且当前主屏是真主屏才回退主屏，点名要
 * `"background"` 或主屏指到了测试屏直接报错不盖住 Zeta。
 */
private fun PhoneTools.backgroundFor(
    requested: String,
    handled: OpenHandler,
    notes: MutableList<String>,
): Checked<AgentDisplay?> {
    if (!settings.agentDisplay) {
        if (requested == "background") {
            notes += "用户在 Zeta 的设置里关掉了「在后台屏幕上操作」，在主屏上打开"
        }
        return Checked.ok(null)
    }
    val reason = mainScreenReason(handled)
    if (reason != null) {
        notes += reason
        return Checked.ok(null)
    }
    return runCatching { Checked.ok<AgentDisplay?>(slot.ensure(::lostAgentDisplay)) }
        .getOrElse {
            val detail = it.message ?: it.javaClass.simpleName
            when {
                mainDisplay != Display.DEFAULT_DISPLAY ->
                    Checked.bad(
                        "后台屏幕没能建起来（$detail）；主屏现在指到了 display $mainDisplay（测试屏），不回退到测试屏",
                    )
                requested == "background" -> Checked.bad("后台屏幕没能建起来（$detail）")
                else -> {
                    notes += "后台屏幕没能建起来（$detail），改在主屏上打开"
                    Checked.ok(null)
                }
            }
        }
}

/** 这次不开到后台屏幕上的原因，没有时为 null。 */
private fun PhoneTools.mainScreenReason(handled: OpenHandler): String? {
    val handler = handled.packageName
    val label = handled.label
    return when {
        handler != null && handler in OpenRequest.mainOnly(homePackage(), context.packageName) ->
            "$label 只在主屏上打开"
        // 在后台屏幕上启动会把它从主屏抽走，打断用户正在做的事
        handler != null && handler == foregroundOnMain() -> "$label 正开在主屏前台（用户可能正在用），就在主屏上操作，不把它挪走"
        else -> null
    }
}

/** 在屏幕 [target] 上打开的 am start 命令：intent 交给系统，否则从桌面图标启动。 */
private fun PhoneTools.startCommand(
    request: OpenRequest,
    opening: OpeningApp,
    target: Int,
): String =
    if (request.isIntent) {
        "am start --user 0 --display $target -a " +
            RootExec.quote(request.intentAction) +
            (request.uri?.let { " -d " + RootExec.quote(it) } ?: "") +
            (opening.packageName?.let { " -p " + RootExec.quote(it) } ?: "") +
            " -f 0x10000000"
    } else {
        val launcher = opening.launcher!!
        "am start --user 0 --display $target -a android.intent.action.MAIN -c android.intent.category.LAUNCHER " +
            "-n " +
            RootExec.quote("${launcher.packageName}/${launcher.activity}") +
            " -f 0x10200000"
    }

private fun PhoneTools.homePackage(): String? = observer.homePackage()

/** 应用的名字；看不到（没有桌面图标、不在可见范围里）时用包名。 */
private fun PhoneTools.appLabel(packageName: String): String = observer.appLabel(packageName)

/** 主屏前台的应用（用户眼前的那个）。 */
private fun PhoneTools.foregroundOnMain(): String? =
    observer.foregroundApp(mainDisplay)
        ?: rootTasks().firstOrNull { it.displayId == mainDisplay && it.visible }?.packageName

/** 系统里的任务栈，最上层的在前（`am stack list`）。 */
internal fun PhoneTools.rootTasks(): List<RootTask> =
    SystemOutput.rootTasks(root("am stack list").stdout)

internal fun PhoneTools.showToUser(a: JsonObject): JsonObject {
    val screen =
        screenRef?.takeIf { it.alive }
            ?: return toolFailure(
                if (onAgentDisplay) lostAgentDisplay()!! else "现在没有后台屏幕，应用本来就开在主屏上",
            )
    val label = agentDisplayApp
    val error =
        moveTopToMain(screen)
            ?: run {
                onAgentDisplay = false
                null
            }
    if (error != null) return toolFailure(error)
    sleep(HANDOFF_SETTLE_MS)
    val reason = a.str("reason")?.takeIf { it.isNotBlank() }
    return observe(
        screenshot = a.bool("screenshot") == true,
        maxNodes = 60,
        notes =
            listOf(
                "已把" +
                    (label?.let { " $it" } ?: "后台屏幕上的应用") +
                    " 移到主屏" +
                    (reason?.let { "（$it）" } ?: "") +
                    "，接下来在主屏上操作",
            ),
    )
}

/** 把后台屏幕最上面的应用移到主屏；屏上没有别的应用了就把后台屏幕收掉。返回问题。 */
internal fun PhoneTools.moveTopToMain(screen: AgentDisplay): String? {
    // 先唤醒：移过去的应用是醒着的
    if (screen.asleep.value && !screen.wake() && screen.alive) return "后台屏幕在休眠，没能唤醒"
    val task = rootTasks().firstOrNull { it.displayId == screen.displayId } ?: return "后台屏幕上没有应用"
    rootError("am display move-stack ${task.id} $mainDisplay")?.let {
        return it
    }
    task.packageName?.let { slot.audio.movedToMain(it) }
    if (rootTasks().none { it.displayId == screen.displayId }) slot.release() else slot.changed()
    return null
}

private const val OPEN_SETTLE_MS = 1500L
private const val HANDOFF_SETTLE_MS = 800L
