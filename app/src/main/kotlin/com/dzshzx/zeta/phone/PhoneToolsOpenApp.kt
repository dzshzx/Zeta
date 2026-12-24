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
    val requested =
        DisplayRequest.parse(a.str("display")).let {
            it.value ?: return toolFailure(it.problem.orEmpty())
        }
    val initialCanvas = canvasState.get()
    val wasDisconnected = initialCanvas is CanvasState.BackgroundDisconnected
    // 若当前会话已显式切入主屏（如 open_app/screen display="main" 或 show_to_user），后续 auto 继承主屏不漏建后台屏
    val inheritExplicitMain =
        requested == DisplayRequest.AUTO && initialCanvas == CanvasState.Main(explicit = true)
    val notes = ArrayList<String>()
    val screen =
        if (requested != DisplayRequest.MAIN && !inheritExplicitMain) {
            val resolved = backgroundFor(requested, wasDisconnected, handled, notes)
            resolved.problem?.let {
                return toolFailure(it)
            }
            resolved.value
        } else null
    val target = screen?.displayId ?: mainDisplay
    val launchAndObserve: () -> JsonObject = {
        if (screen != null && handler != null)
            slot.audio.mute(handler, screen.displayId, ::foregroundOnMain)
        val frameBefore = screen?.frameCount ?: 0L
        val settleToken = UiSettleTracker.beginAction(target)
        val launchErr = launchOpenRequest(request, opening, target, noAnim = screen != null).error
        if (launchErr != null) {
            toolFailure(launchErr)
        } else {
            if (screen == null && handler != null) slot.audio.movedToMain(handler)
            clearStickyFastVision()
            val prevState = canvasState.get()
            if (screen != null) {
                val switched =
                    prevState !is CanvasState.Background || prevState.displayId != screen.displayId
                transitionCanvas(
                    CanvasState.Background(screen.displayId, nextDisplayGeneration()),
                    invalidateObservations = switched,
                )
            } else {
                transitionCanvas(
                    CanvasState.Main(
                        explicit = requested == DisplayRequest.MAIN || inheritExplicitMain,
                    ),
                    invalidateObservations = prevState !is CanvasState.Main,
                )
            }
            val opened =
                if (request.isIntent) (request.uri ?: request.action) + "（由 $label 处理）" else label
            if (screen != null) {
                notes += "已在后台屏幕上打开 $opened"
                slot.opened(screen, label)
            } else if (request.isIntent) {
                notes += "已在主屏上打开 $opened"
            }
            waitOpenReady(screen, target, handler, frameBefore, settleToken)
            val mode = parseObserveMode(a)
            observe(
                screenshot = a.bool("screenshot") == true,
                maxNodes = 60,
                notes = notes,
                observeMode = mode,
                imageMaxEdge = parseOptionalImageMaxEdge(a),
                retryBlankTransition = true,
            )
        }
    }
    val gate = mainDisplayGate
    return if (screen == null && gate != null) {
        gate.withDisplay(onAgentDisplay = false, block = launchAndObserve)
    } else {
        launchAndObserve()
    }
}

private class OpeningApp(val launcher: InstalledApps.Launcher?, val packageName: String?)

/** 打开的东西由谁处理：包名 [packageName]（系统的选择界面时为 null）和给代理看的名字 [label]。 */
private class OpenHandler(val packageName: String?, val label: String)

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
    val resolved = resolveIntentComponent(request, appPackage)
    resolved.problem?.let {
        return Checked.bad(it)
    }
    val component =
        resolved.value
            ?: return Checked.bad(
                "没有应用能打开 " +
                    (request.uri ?: request.action) +
                    (appPackage?.let { "（限定在 $it）" } ?: ""),
            )
    val handler = component.substringBefore('/').takeUnless { SystemOutput.isChooser(component) }
    val label = if (handler == null) "选择打开方式的界面" else opening.launcher?.label ?: appLabel(handler)
    return Checked.ok(OpenHandler(handler, label))
}

private fun PhoneTools.resolveIntentComponent(
    request: OpenRequest,
    appPackage: String?,
): Checked<String?> {
    if (!isRpcPermDenied(PhoneTools.OP_RESOLVE_ACTIVITY)) {
        when (
            val res =
                privileged.resolveActivity(
                    userId = 0,
                    action = request.intentAction,
                    uri = request.uri,
                    pkg = appPackage,
                )
        ) {
            is RpcResult.Ok -> {
                val payload = res.payload.trim()
                return Checked.ok(payload.takeUnless { it.isEmpty() || it == "NONE" })
            }
            is RpcResult.Err -> {
                if (res.code == PrivilegedActions.ERR_PERM) {
                    markRpcPermDenied(PhoneTools.OP_RESOLVE_ACTIVITY)
                }
                if (
                    res.code != PrivilegedActions.ERR_PERM &&
                        res.code != PrivilegedActions.ERR_NO_SERVICE
                ) {
                    return Checked.bad("解析 intent 失败：${res.detail.ifBlank { res.code }.take(300)}")
                }
            }
            RpcResult.Unavailable -> Unit
            RpcResult.Uncertain -> return Checked.bad("解析 intent 超时或守护中断，请重试")
        }
    }
    val resolve =
        "cmd package resolve-activity --brief --user 0 -a " +
            RootExec.quote(request.intentAction) +
            (request.uri?.let { " -d " + RootExec.quote(it) } ?: "") +
            (appPackage?.let { " -p " + RootExec.quote(it) } ?: "")
    return Checked.ok(SystemOutput.resolvedComponent(root(resolve).stdout))
}

private fun PhoneTools.backgroundFor(
    requested: DisplayRequest,
    wasDisconnected: Boolean,
    handled: OpenHandler,
    notes: MutableList<String>,
): Checked<AgentDisplay?> {
    if (!settings.agentDisplay) {
        if (requested == DisplayRequest.BACKGROUND) {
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
                requested == DisplayRequest.BACKGROUND ->
                    throw DisplayUnavailableException(
                        DisconnectReason.HELPER_EXITED,
                        Display.INVALID_DISPLAY,
                        "后台屏幕没能建起来（$detail）",
                    )
                wasDisconnected ->
                    throw DisplayUnavailableException(
                        DisconnectReason.HELPER_EXITED,
                        Display.INVALID_DISPLAY,
                        "原后台屏幕失联后没能重建（$detail），未回落到主屏。请重试 open_app 或显式传 display: main",
                    )
                else -> {
                    notes += "后台屏幕没能建起来（$detail），改在主屏上打开"
                    Checked.ok(null)
                }
            }
        }
}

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

private class LaunchOutcome(val error: String?, val uncertain: Boolean = false)

private fun PhoneTools.launchOpenRequest(
    request: OpenRequest,
    opening: OpeningApp,
    target: Int,
    noAnim: Boolean,
): LaunchOutcome =
    if (request.isIntent) {
        startActivityFast(
            displayId = target,
            flags = FLAG_ACTIVITY_NEW_TASK,
            noAnim = noAnim,
            action = request.intentAction,
            category = null,
            uri = request.uri,
            pkg = opening.packageName,
            component = null,
            fallbackCommand = startCommand(request, opening, target),
        )
    } else {
        val launcher = opening.launcher!!
        startActivityFast(
            displayId = target,
            flags = FLAG_ACTIVITY_NEW_TASK_RESET,
            noAnim = noAnim,
            action = "android.intent.action.MAIN",
            category = "android.intent.category.LAUNCHER",
            uri = null,
            pkg = null,
            component = "${launcher.packageName}/${launcher.activity}",
            fallbackCommand = startCommand(request, opening, target),
        )
    }

private fun PhoneTools.startActivityFast(
    displayId: Int,
    flags: Int,
    noAnim: Boolean,
    action: String?,
    category: String?,
    uri: String?,
    pkg: String?,
    component: String?,
    fallbackCommand: String,
): LaunchOutcome {
    if (!isRpcPermDenied(PhoneTools.OP_START_ACTIVITY)) {
        when (
            val res =
                privileged.startActivity(
                    displayId = displayId,
                    userId = 0,
                    flags = flags,
                    noAnim = noAnim,
                    action = action,
                    category = category,
                    uri = uri,
                    pkg = pkg,
                    component = component,
                )
        ) {
            is RpcResult.Ok -> return LaunchOutcome(error = null)
            RpcResult.Uncertain ->
                return LaunchOutcome(
                    error = "启动应用超时或守护中断（可能已拉起，未自动重发），请检查界面状态",
                    uncertain = true,
                )
            RpcResult.Unavailable -> Unit
            is RpcResult.Err ->
                when (res.code) {
                    PrivilegedActions.ERR_PERM -> markRpcPermDenied(PhoneTools.OP_START_ACTIVITY)
                    PrivilegedActions.ERR_NO_SERVICE,
                    PrivilegedActions.ERR_BAD_ARGS -> Unit
                    else ->
                        return LaunchOutcome(
                            error = "执行失败：${res.detail.ifBlank { res.code }.take(300)}",
                        )
                }
        }
    }
    return LaunchOutcome(error = rootError(fallbackCommand))
}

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

private fun PhoneTools.appLabel(packageName: String): String = observer.appLabel(packageName)

private fun PhoneTools.foregroundOnMain(): String? =
    observer.foregroundApp(mainDisplay)
        ?: rootTasks().firstOrNull { it.displayId == mainDisplay && it.visible }?.packageName

private class PrivilegedTasks(val tasks: List<RootTask>)

private fun PhoneTools.queryTasksFast(): PrivilegedTasks? {
    if (isRpcPermDenied(PhoneTools.OP_LIST_TASKS)) return null
    return when (val res = privileged.listTasksResult()) {
        is RpcResult.Ok ->
            runCatching { PrivilegedActions.decodeTasksTsv(res.payload) }
                .getOrNull()
                ?.let(::PrivilegedTasks)
        is RpcResult.Err -> {
            if (res.code == PrivilegedActions.ERR_PERM) {
                markRpcPermDenied(PhoneTools.OP_LIST_TASKS)
            }
            null
        }
        RpcResult.Unavailable,
        RpcResult.Uncertain -> null
    }
}

/** 系统里的任务栈，最上层的在前（优先经守护 `list_tasks`，不可用时回落 `am stack list`）。 */
internal fun PhoneTools.rootTasks(): List<RootTask> =
    queryTasksFast()?.tasks ?: SystemOutput.rootTasks(root(LIST_TASKS).stdout)

/**
 * 后台屏幕 [screen] 要醒来：禁掉此刻还在上面的应用的音频焦点。按任务列表现查，睡着期间退出了、被用户拿到主屏上的不会再禁；读不到列表时（root
 * 被收回的话连命令都起不来，会抛异常）剩下的不禁，屏照样醒。
 */
internal fun PhoneTools.muteTasksOn(screen: AgentDisplay) {
    runCatching {
        VirtualTaskSelector.packagesOnDisplay(rootTasks(), screen.displayId).forEach {
            slot.audio.mute(it, screen.displayId, ::foregroundOnMain)
        }
    }
}

/** 观察阶段发现虚拟屏顶层应用跨应用跳转时，同步刷新顶层包名并补静音。 */
internal fun PhoneTools.onObservedForeground(packageName: String?) {
    val screen = screenRef?.takeIf { it.alive && !it.asleep.value } ?: return
    val pkg = packageName?.trim()?.takeIf { AudioFocusGuard.validPackage(it) } ?: return
    slot.audio.mute(pkg, screen.displayId, ::foregroundOnMain)
    val label = appLabel(pkg)
    if (label.isNotBlank() && label != slot.agentDisplayApp) {
        slot.opened(screen, label)
    }
}

internal fun PhoneTools.showToUser(a: JsonObject): JsonObject {
    lostAgentDisplayUnavailable()?.let {
        return it
    }
    val screen = screenRef?.takeIf { it.alive } ?: return toolFailure("现在没有后台屏幕，应用本来就开在主屏上")
    val label = agentDisplayApp
    clearStickyFastVision()
    val error =
        moveTopToMain(screen)
            ?: run {
                transitionCanvas(
                    CanvasState.Main(explicit = true),
                    invalidateObservations = true,
                )
                null
            }
    if (error != null) return toolFailure(error)
    if (UiSettleTracker.isAttached) {
        val tok = UiSettleTracker.beginAction(mainDisplay)
        UiSettleTracker.awaitSettle(
            tok,
            initialQuietMs = 150L,
            quietMs = 120L,
            windowChangeQuietMs = 220L,
            maxWaitMs = HANDOFF_SETTLE_MS,
        )
    } else {
        sleep(300L)
    }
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
        observeMode = parseObserveMode(a),
        imageMaxEdge = parseOptionalImageMaxEdge(a),
        retryBlankTransition = true,
    )
}

/**
 * 把后台屏幕最上面的真实应用移到主屏（三级移交链路：1. 守护 `move_task` / `VdHelper ATM` -> 2. `am display move-stack` ->
 * 3. `launch_fallback` 轮询主屏落定后再释放）；查明屏上没有别的真实应用了就把后台屏幕收掉，没查成就留着。返回问题。
 */
internal fun PhoneTools.moveTopToMain(screen: AgentDisplay): String? {
    if (screen.asleep.value && !screen.wake() && screen.alive) return "后台屏幕在休眠，没能唤醒"
    val task = VirtualTaskSelector.topTask(rootTasks(), screen.displayId) ?: return "后台屏幕上没有应用"
    var moved = false
    if (!isRpcPermDenied(PhoneTools.OP_MOVE_TASK)) {
        when (val res = privileged.moveTask(task.id, mainDisplay)) {
            is RpcResult.Ok -> moved = true
            is RpcResult.Err -> {
                if (res.code == PrivilegedActions.ERR_PERM) {
                    markRpcPermDenied(PhoneTools.OP_MOVE_TASK)
                }
            }
            RpcResult.Uncertain -> return "将应用移到主屏超时或守护中断（可能已移交，未自动重试），请检查界面状态"
            RpcResult.Unavailable -> Unit
        }
    }
    if (!moved) {
        moved = runCatching { screen.moveTaskToDisplay(task.id, mainDisplay) }.getOrDefault(false)
    }
    var movedByFallback = false
    if (!moved) {
        val tier2Error = rootError("am display move-stack ${task.id} $mainDisplay")
        if (tier2Error != null) {
            val tier3Error = launchFallbackToMain(task)
            if (tier3Error != null) return tier3Error
            movedByFallback = true
        }
    }
    task.packageName?.let { slot.audio.movedToMain(it) }
    if (movedByFallback) {
        task.packageName?.let { waitMainDisplaySettle(it) }
    }
    val remainingTasks =
        queryTasksFast()?.tasks
            ?: root(LIST_TASKS)
                .takeIf { it.exitCode == 0 }
                ?.let {
                    SystemOutput.rootTasks(it.stdout)
                }
    val emptied =
        remainingTasks != null &&
            !VirtualTaskSelector.hasRemainingTasks(remainingTasks, screen.displayId)
    if (emptied) slot.release() else slot.changed()
    return null
}

private fun PhoneTools.launchFallbackToMain(task: RootTask): String? {
    val component = task.topActivity?.trim()?.takeIf { '/' in it }
    if (component != null) {
        val short = SystemOutput.shortComponent(component)
        val cmd =
            "am start --user 0 --display $mainDisplay -n ${RootExec.quote(short)} -f 0x10200000"
        val res =
            startActivityFast(
                displayId = mainDisplay,
                flags = FLAG_ACTIVITY_NEW_TASK_RESET,
                noAnim = false,
                action = null,
                category = null,
                uri = null,
                pkg = null,
                component = short,
                fallbackCommand = cmd,
            )
        if (res.error == null || res.uncertain) return res.error
    }
    val pkg = task.packageName?.trim()?.takeIf { it.isNotEmpty() } ?: return "无法将应用移到主屏"
    val cmd =
        "am start --user 0 --display $mainDisplay -a android.intent.action.MAIN " +
            "-c android.intent.category.LAUNCHER -p ${RootExec.quote(pkg)} -f 0x10200000"
    return startActivityFast(
            displayId = mainDisplay,
            flags = FLAG_ACTIVITY_NEW_TASK_RESET,
            noAnim = false,
            action = "android.intent.action.MAIN",
            category = "android.intent.category.LAUNCHER",
            uri = null,
            pkg = pkg,
            component = null,
            fallbackCommand = cmd,
        )
        .error
}

private fun PhoneTools.waitMainDisplaySettle(packageName: String) {
    repeat(LAUNCH_SETTLE_POLLS) {
        checkNotCancelled()
        if (foregroundOnMain() == packageName) return
        val onMain =
            VirtualTaskSelector.selectTasks(rootTasks(), mainDisplay).any {
                it.packageName == packageName && it.visible
            }
        if (onMain) return
        sleep(LAUNCH_SETTLE_STEP_MS)
    }
}

internal fun PhoneTools.waitOpenReady(
    screen: AgentDisplay?,
    targetDisplay: Int,
    expectedPackage: String?,
    frameBefore: Long,
    settleToken: SettleToken,
) {
    checkNotCancelled()
    // 严禁在 am start 后立刻轮询 service.topApp()：冷启阶段目标应用主线程未就绪会触发 Android 5000ms 无障碍 Binder 超时。
    // 纯靠 VirtualScreen 本地 SurfaceFlinger 帧计数等新画面到达并稳态后再碰无障碍：
    // - 第一阶段：等待首个新帧（冷启给足 950ms，热启 50-150ms 即唤醒）；
    // - 第二阶段：等开屏闪屏过渡到真实内容帧并静默 130ms（最长再等 1100ms）。
    if (screen != null) {
        val sawFirst =
            screen.awaitFrameStable(
                afterFrameCount = frameBefore,
                quietMs = 130L,
                initialWaitMs = 950L,
                maxWaitMs = 1100L,
            )
        checkNotCancelled()
        if (sawFirst && screen.frameCount - frameBefore <= 1L) {
            // 只出了 1 帧往往是纯色开屏/过渡帧，再给一个短窗口等真实内容帧到达
            screen.awaitFrameStable(
                afterFrameCount = screen.frameCount,
                quietMs = 150L,
                initialWaitMs = 450L,
                maxWaitMs = 700L,
            )
            checkNotCancelled()
        }
        return
    }
    if (UiSettleTracker.isAttached) {
        UiSettleTracker.awaitSettle(
            settleToken,
            initialQuietMs = 180L,
            quietMs = 120L,
            windowChangeQuietMs = 240L,
            maxWaitMs = OPEN_SETTLE_MS,
        )
        checkNotCancelled()
    } else {
        sleep(350L)
        checkNotCancelled()
    }
}

private const val LIST_TASKS = "am stack list"
private const val FLAG_ACTIVITY_NEW_TASK = 0x10000000
private const val FLAG_ACTIVITY_NEW_TASK_RESET = 0x10200000
private const val OPEN_SETTLE_MS = 1500L
private const val HANDOFF_SETTLE_MS = 800L
private const val LAUNCH_SETTLE_POLLS = 10
private const val LAUNCH_SETTLE_STEP_MS = 120L
