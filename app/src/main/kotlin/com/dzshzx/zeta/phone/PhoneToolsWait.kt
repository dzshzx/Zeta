package com.dzshzx.zeta.phone

import android.view.accessibility.AccessibilityNodeInfo
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.phone.tools.toolFailure
import java.util.concurrent.TimeUnit
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/** 等着的时候通过 [lockChanged] 释放 [lock]（用户在展开画面上的手势要拿它），到点或收到取消通知立刻醒来。只在持着 [lock] 时调用。 */
private fun PhoneTools.pause(ms: Long) {
    if (ms <= 0) return
    checkNotCancelled()
    if (sleep === PhoneTools.DEFAULT_SLEEP) {
        if (lockChanged.await(ms, TimeUnit.MILLISECONDS)) {
            checkNotCancelled()
        }
    } else {
        sleep(ms)
    }
    checkNotCancelled()
}

/** 干等一会儿，或者等某个控件出现 / 消失、某个应用到最前面，然后交回新画面。等不到算失败（附上画面）。 用户在等的时候暂停、接管或在后台屏幕上动了手，就不再等。 */
internal fun PhoneTools.waitFor(a: JsonObject): JsonObject {
    val request = WaitRequest.parse(a).let { it.value ?: return toolFailure(it.problem.orEmpty()) }
    readyFailure()?.let {
        return it
    }
    val packageName =
        (request as? WaitRequest.App)?.let {
            resolvePackage(it.app) ?: return toolFailure("没有找到应用“${it.app}”，可以用 find_apps 查一下")
        }
    var initialRoots: List<AccessibilityNodeInfo>? =
        if (request !is WaitRequest.Control) null
        else
            observer.roots(display, dropCache = false, enableIfOff = true)
                ?: return toolFailure("无障碍服务没有开启，等不了屏幕上的变化")
    val limit =
        when (request) {
            is WaitRequest.Time -> request.ms
            is WaitRequest.Control -> request.timeoutMs
            is WaitRequest.App -> request.timeoutMs
        }
    val start = clock()
    var met = false
    var stopped: String? = null
    while (true) {
        checkNotCancelled()
        val preloaded = initialRoots.also { initialRoots = null }
        met = waitMet(request, packageName, preloaded)
        val elapsed = clock() - start
        if (met || elapsed >= limit) break
        stopped = waitInterrupted()
        if (stopped != null) break
        pause(minOf(WAIT_POLL_MS, limit - elapsed))
        lostAgentDisplayUnavailable()?.let {
            return it
        }
    }
    checkNotCancelled()
    val seconds = "%.1f".format(java.util.Locale.ROOT, (clock() - start) / 1000.0)
    val summary = waitSummary(request, met, seconds, packageName)
    val observeMode =
        if (isStickyFastVisionActive(display, a, request is WaitRequest.Time)) {
            ObserveMode.FAST_VISION
        } else {
            parseObserveMode(a)
        }
    val seen =
        observe(
            screenshot = a.bool("screenshot") == true,
            maxNodes = 60,
            notes = listOfNotNull(summary, stopped),
            observeMode = observeMode,
            imageMaxEdge = parseOptionalImageMaxEdge(a),
        )
    return if (met || request is WaitRequest.Time) seen
    else JsonObject(seen + ("isError" to JsonPrimitive(true)))
}

private fun PhoneTools.waitMet(
    request: WaitRequest,
    packageName: String?,
    preloadedRoots: List<AccessibilityNodeInfo>?,
): Boolean =
    when (request) {
        is WaitRequest.Time -> false
        is WaitRequest.Control -> {
            val roots =
                preloadedRoots
                    ?: observer.roots(display, dropCache = false, enableIfOff = false).orEmpty()
            ScreenControls.present(roots, request.selector) != request.gone
        }
        is WaitRequest.App -> frontPackage() == packageName
    }

private fun PhoneTools.waitInterrupted(): String? {
    if (gate.held) return "用户暂停了手机操作，没等完"
    if (onAgentDisplay && touchedByUser.getAndSet(false)) {
        forget()
        return "用户在后台屏幕上手动操作了，没等完，画面可能变了"
    }
    return null
}

private fun PhoneTools.waitSummary(
    request: WaitRequest,
    met: Boolean,
    seconds: String,
    packageName: String?,
): String =
    when (request) {
        is WaitRequest.Time -> "等了 $seconds 秒"
        is WaitRequest.Control -> {
            val what = request.selector.describe()
            when {
                met -> "等了 $seconds 秒，$what " + if (request.gone) "已经消失" else "出现了"
                request.gone -> "等了 $seconds 秒，$what 还在"
                else -> "等了 $seconds 秒，$what 还没出现"
            }
        }
        is WaitRequest.App ->
            if (met) "等了 $seconds 秒，$packageName 已经在最前面"
            else "等了 $seconds 秒，最前面的还是 " + (frontPackage() ?: "空的（屏上没有应用）")
    }

/** 当前屏幕最前面的应用，看任务栈（`am stack list`，一两百毫秒）。不读无障碍的根节点： 浏览器这类应用头一次被读时要现建控件树，一读就是好几秒。 */
private fun PhoneTools.frontPackage(): String? =
    observer.foregroundApp(display)
        ?: run {
            val tasks = rootTasks().filter { it.displayId == display }
            val top = tasks.firstOrNull { it.visible } ?: tasks.firstOrNull() ?: return null
            top.topActivity?.substringBefore('/') ?: top.packageName
        }

private fun PhoneTools.resolvePackage(query: String): String? {
    val found = match(query)
    found
        .firstOrNull { it.packageName == query || it.label.equals(query, ignoreCase = true) }
        ?.let {
            return it.packageName
        }
    if (found.size == 1) return found[0].packageName
    return query.takeIf { '.' in it && ' ' !in it }
}

private const val WAIT_POLL_MS = 300L
