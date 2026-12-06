// PhoneTools 的 wait 工具：干等，或等控件出现 / 消失、等应用到最前面；等着时让出屏幕锁。

package com.dzshzx.zeta.phone

import android.view.accessibility.AccessibilityNodeInfo
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.phone.tools.toolFailure
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/** 等着的时候让出 [lock]（用户在展开画面上的手势要拿它），到点再拿回来。只在持着 [lock] 时调用。 */
@Suppress("PLATFORM_CLASS_MAPPED_TO_KOTLIN")
private fun PhoneTools.pause(ms: Long) {
    if (ms <= 0) return
    if (sleep === PhoneTools.DEFAULT_SLEEP) (lock as java.lang.Object).wait(ms) else sleep(ms)
}

/** 干等一会儿，或者等某个控件出现 / 消失、某个应用到最前面，然后交回新画面。等不到算失败（附上画面）。 用户在等的时候暂停、接管或在后台屏幕上动了手，就不再等。 */
internal fun PhoneTools.waitFor(a: JsonObject): JsonObject {
    val request = WaitRequest.parse(a).let { it.value ?: return toolFailure(it.problem.orEmpty()) }
    ready()?.let {
        return toolFailure(it)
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
        val preloaded = initialRoots.also { initialRoots = null }
        met = waitMet(request, packageName, preloaded)
        val elapsed = clock() - start
        if (met || elapsed >= limit) break
        stopped = waitInterrupted()
        if (stopped != null) break
        pause(minOf(WAIT_POLL_MS, limit - elapsed))
        lostAgentDisplay()?.let {
            return toolFailure(it)
        }
    }
    val seconds = "%.1f".format((clock() - start) / 1000.0)
    val summary = waitSummary(request, met, seconds, packageName)
    val seen =
        observe(
            screenshot = a.bool("screenshot") == true,
            maxNodes = 60,
            notes = listOfNotNull(summary, stopped),
        )
    return if (met || request is WaitRequest.Time) seen
    else JsonObject(seen + ("isError" to JsonPrimitive(true)))
}

/** wait 等的条件现在满足没有（干等的永远不满足）。等应用时 [packageName] 是要等的包。 */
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

/** 等着的时候用户暂停、接管或在后台屏幕上动了手：返回不再等的原因，没有返回 null。 */
private fun PhoneTools.waitInterrupted(): String? {
    // 用户暂停或接管了：不再等下去，下一次调用会在闸门前等
    if (gate.held) return "用户暂停了手机操作，没等完"
    if (onAgentDisplay && touchedByUser.getAndSet(false)) {
        forget()
        return "用户在后台屏幕上手动操作了，没等完，画面可能变了"
    }
    return null
}

/** wait 结束时的一句话：等了多久、等到没有。 */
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

/** 应用名或包名对应的包名：找得到唯一一个就用它；像包名的原样用（没有桌面图标的应用也能等）。 */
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

/** wait 隔多久看一次屏幕。 */
private const val WAIT_POLL_MS = 300L
