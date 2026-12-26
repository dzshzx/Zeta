package com.dzshzx.zeta.phone

import android.os.Bundle
import android.view.accessibility.AccessibilityNodeInfo
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.RootExec
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.PhoneTools.Companion.clip
import com.dzshzx.zeta.phone.PhoneTools.Missing
import com.dzshzx.zeta.phone.PhoneTools.Screen
import kotlinx.serialization.json.JsonObject

internal object PhoneToolsInputConstants {
    const val IME_FALLBACK_GRACE_MS = 180L
}

internal fun PhoneTools.typeText(
    screen: Screen,
    a: JsonObject,
    notes: MutableList<String>,
    locateGraceMs: Long = 0L,
): String? {
    val value = a.str("text") ?: return "缺少 text"
    if (value.any { it.code > 0x7F }) {
        prewarmClipboardForNonAsciiInput()
    }
    val targetDisplay = requireLiveDisplayId()
    val target = ControlTarget.parse(a, allowPoint = false).let { it.value ?: return it.problem }
    var noFocusWithService = false
    val node =
        when (target) {
            is ControlTarget.Index -> {
                val item =
                    target(screen, target.index, notes)
                        ?: return "没有编号 ${target.index} 的控件，先用 screen 重新看一下屏幕"
                item.node
            }
            is ControlTarget.Find -> editableAt(screen, target.selector, notes, locateGraceMs)
            else -> {
                var roots =
                    observer.roots(requireLiveDisplayId(), dropCache = false, enableIfOff = false)
                var focused = focusedInput(roots)
                // 刚点完搜索框/输入框（可能跨 Activity 启动，如设置搜索页）时焦点常需 300-600ms 建立：
                // 按 50ms 切片动态轮询最长 800ms，焦点一出现立刻返回；若是 Compose/WebView/小程序等未暴露无障碍节点的
                // 输入框且软键盘已弹出（imeShown），满 180ms（IME_FALLBACK_GRACE_MS）确认无障碍无节点后立刻放行退路输入（ASCII 优先走常驻
                // text_ascii、失败回退 input text，中文走剪贴板粘贴）
                var imeOpen = false
                var checkedIme = false
                if (focused == null) {
                    var waited = 0L
                    while (focused == null && waited < FOCUS_WAIT_MAX_MS) {
                        checkNotCancelled()
                        val step = minOf(50L, FOCUS_WAIT_MAX_MS - waited)
                        sleep(step)
                        checkNotCancelled()
                        waited += step
                        roots =
                            observer.roots(
                                requireLiveDisplayId(),
                                dropCache = true,
                                enableIfOff = false,
                            )
                        focused = focusedInput(roots) ?: singleEditable(roots)
                        if (focused == null && roots != null && waited >= IME_FALLBACK_GRACE_MS) {
                            imeOpen = observer.imeShown(requireLiveDisplayId())
                            checkedIme = true
                            if (imeOpen) break
                        }
                    }
                }
                noFocusWithService =
                    focused == null &&
                        roots != null &&
                        !(if (checkedIme) imeOpen else observer.imeShown(requireLiveDisplayId()))
                focused
            }
        }
    requireLiveDisplayId()
    val typingPasswordNow =
        node?.isPassword == true || (node == null && observer.typingPassword(targetDisplay))
    fun failType(msg: String): String =
        if (value.isNotEmpty() && typingPasswordNow && SECRET_TYPED_MARK !in msg) {
            "$msg\n$SECRET_TYPED_MARK"
        } else {
            msg
        }
    val done = node != null && setText(node, value, append = a.bool("append") == true, notes)
    if (!done) {
        if (noFocusWithService) {
            return failType("没有找到输入框：先点一下要输入的地方，或者用 node、match、id 指明输入框")
        }
        if (inputTextProblem(value) == null) {
            inputText(value)?.let {
                return failType(it)
            }
        } else if (value.isNotEmpty()) {
            pasteTextFallback(value, notes, sensitive = typingPasswordNow)?.let {
                return failType(it)
            }
        } else {
            return inputTextProblem(value)
        }
    }
    if (value.isNotEmpty() && typingPasswordNow) notes += SECRET_TYPED_MARK
    if (a.bool("submit") == true) {
        val submitDisplay = requireLiveDisplayId()
        val entered =
            node != null &&
                runCatching {
                        node.performAction(
                            AccessibilityNodeInfo.AccessibilityAction.ACTION_IME_ENTER.id,
                        )
                    }
                    .getOrDefault(false)
        if (!entered) {
            sendKeyEvent(submitDisplay, KEYCODE_ENTER)?.let {
                return failType(it)
            }
        }
    }
    return null
}

private fun PhoneTools.editableAt(
    screen: Screen,
    selector: ControlSelector,
    notes: MutableList<String>,
    locateGraceMs: Long = 0L,
): AccessibilityNodeInfo {
    val node = locate(screen, selector, ControlPurpose.TYPE, notes, locateGraceMs).node
    if (node == null || !node.isEditable)
        throw Missing("按 ${selector.describe()} 找到的不是输入框，这次没有输入：先点它打开输入框，或者用 node 指定")
    return node
}

private fun PhoneTools.setText(
    node: AccessibilityNodeInfo,
    value: String,
    append: Boolean,
    notes: MutableList<String>,
): Boolean {
    val full = if (append) node.text?.toString().orEmpty() + value else value
    val arguments =
        Bundle().apply {
            putCharSequence(AccessibilityNodeInfo.ACTION_ARGUMENT_SET_TEXT_CHARSEQUENCE, full)
        }
    val done = runCatching {
        node.performAction(AccessibilityNodeInfo.ACTION_SET_TEXT, arguments)
    }
        .getOrDefault(false)
    // 重新读取核对一下（提交前读：发送之类的提交会清空输入框）。密码框读不到真实内容，不核对。
    // Compose 输入框状态重组常滞后 1 帧：首读不一致时短等 50ms 重读一次；若二次 refresh 脱树则不再用过期旧值误报
    if (done && !node.isPassword && runCatching { node.refresh() }.getOrDefault(false)) {
        var now = node.text?.toString()
        var hint = node.hintText?.toString()
        var validRead = true
        if (!textLanded(full, now, hint)) {
            sleep(COMPOSE_RECOMPOSE_RETRY_MS)
            validRead = runCatching { node.refresh() }.getOrDefault(false)
            if (validRead) {
                now = node.text?.toString()
                hint = node.hintText?.toString()
            }
        }
        if (validRead && !textLanded(full, now, hint)) {
            notes += "填完读回来是「" + clip(now.orEmpty()) + "」，和要填的不一样（输入框可能改了格式、限制了长度，或者没填进去）"
        }
    }
    return done
}

/** 输入框不接受直接填入时的退路：ASCII 优先走常驻 `text_ascii`，仅 `UNAVAILABLE` 时回落系统的 `input text`。返回问题。 */
private fun PhoneTools.inputText(value: String): String? {
    inputTextProblem(value)?.let {
        return it
    }
    val targetDisplay = requireLiveDisplayId()
    val outcome =
        if (onAgentDisplay) {
            screenRef?.injectTextAscii(value) ?: InjectOutcome.UNAVAILABLE
        } else if (isRpcPermDenied(PhoneTools.OP_TEXT_ASCII)) {
            InjectOutcome.UNAVAILABLE
        } else if (mainInput === privileged) {
            when (val res = privileged.injectTextAsciiResult(targetDisplay, value)) {
                is RpcResult.Err -> {
                    if (res.code == PrivilegedActions.ERR_PERM) {
                        markRpcPermDenied(PhoneTools.OP_TEXT_ASCII)
                    }
                    PrivilegedDaemonClient.toInjectOutcome(res)
                }
                else -> PrivilegedDaemonClient.toInjectOutcome(res)
            }
        } else {
            mainInput.injectTextAscii(targetDisplay, value)
        }
    return when (outcome) {
        InjectOutcome.INJECTED -> null
        InjectOutcome.UNCERTAIN -> "文本输入超时或守护中断（可能已输入，未自动重发），请检查界面状态"
        InjectOutcome.UNAVAILABLE -> rootError(inputTextCommand(requireLiveDisplayId(), value))
    }
}

/**
 * 非 ASCII 文字（如中文）在 Compose/WebView/自定义输入框无障碍不可写时的退路：写剪贴板后派发 KEYCODE_PASTE（279）。 密码框回退时打上
 * `EXTRA_IS_SENSITIVE` 并在粘贴后短暂等待即清空剪贴板，避免明文密码残留在剪贴板与输入法历史中；
 * 设备锁屏时系统禁止所有屏幕（含后台虚拟屏）的应用读取剪贴板，提前报错避免静默粘贴 0 字符却回报成功。
 */
private fun PhoneTools.pasteTextFallback(
    value: String,
    notes: MutableList<String>,
    sensitive: Boolean = false,
): String? {
    val pasteDisplay = requireLiveDisplayId()
    if (observer.deviceLocked() || (!onAgentDisplay && observer.locked(pasteDisplay))) {
        return "手机锁着屏时系统禁止应用读取剪贴板，无法通过粘贴输入文字"
    }
    if (!observer.writeClipboard(value, sensitive = sensitive)) {
        return "写入剪贴板失败，无法粘贴输入文字"
    }
    var pasted = false
    val pasteErr =
        try {
            sendKeyEvent(pasteDisplay, KEYCODE_PASTE).also { pasted = it == null }
        } finally {
            if (sensitive) {
                try {
                    if (pasted) sleep(PASSWORD_CLIPBOARD_CLEAR_DELAY_MS)
                } finally {
                    // 取消请求时线程中断位可能已置位，须暂清后再清空剪贴板并恢复中断位，防止清空本身因 InterruptedException 失败
                    val wasInterrupted = Thread.interrupted()
                    try {
                        observer.writeClipboard("", sensitive = false)
                    } catch (_: Throwable) {} finally {
                        if (wasInterrupted) Thread.currentThread().interrupt()
                    }
                }
            }
        }
    if (pasteErr != null) return pasteErr
    notes += "已通过剪贴板粘贴输入文字"
    return null
}

/** 退回系统的 input text 输入 [value] 时的问题：它只认可见的 ASCII，空串清不掉原有内容。能输入时为 null。 */
internal fun inputTextProblem(value: String): String? =
    when {
        value.isEmpty() -> "这个输入框不接受直接填入，没能清空；可以长按选中后用 press_key delete"
        value.any { it.code > 126 || it.code < 32 } -> "这个输入框不接受直接填入，而备用的方式只能输入英文和数字"
        else -> null
    }

/** 在第 [display] 块屏上用 input text 输入 [value] 的命令：整段引好，空格写成 input 认的 %s。 */
internal fun inputTextCommand(display: Int, value: String): String =
    "input -d $display text " + RootExec.quote(value.replace(" ", "%s"))

internal fun PhoneTools.pressKey(key: String, notes: MutableList<String>): String? {
    val targetDisplay = requireLiveDisplayId()
    val service = ZetaAccessibilityService.instance
    val name = key.lowercase()
    if (onAgentDisplay)
        agentDisplayKeyProblem(name)?.let {
            return it
        }
    if (name == "paste") return paste(notes)
    // 全局动作只作用在主屏上；别的屏幕、或者没有无障碍服务时走常驻按键注入/root 回退
    if (service != null && !onAgentDisplay && targetDisplay == 0) {
        val action = globalAction(name)
        if (action != null && service.performGlobalAction(action)) return null
    }
    // 后台虚拟屏与主屏均优先经 VdHelper/PrivilegedDaemonClient 常驻通道注入按键（~2ms），避免冷起 su -c input
    val code = keyCodeFor(name)
    if (code != null) {
        when (injectKeyFast(targetDisplay, code)) {
            InjectOutcome.INJECTED -> return null
            InjectOutcome.UNCERTAIN -> return "按键 $key 注入超时或守护中断（可能已生效，未自动重发），请检查界面状态"
            InjectOutcome.UNAVAILABLE -> Unit
        }
    }
    if (name == "wake") {
        val wakeOutcome =
            if (onAgentDisplay) mainInput.injectKey(mainDisplay, KEYCODE_WAKEUP)
            else injectKeyFast(targetDisplay, KEYCODE_WAKEUP)
        when (wakeOutcome) {
            InjectOutcome.INJECTED -> return null
            InjectOutcome.UNCERTAIN -> return "按键 $key 注入超时或守护中断（可能已生效，未自动重发），请检查界面状态"
            InjectOutcome.UNAVAILABLE -> Unit
        }
    }
    val statusBarAction =
        when (name) {
            "notifications" -> "expand_notifications"
            "quick_settings" -> "expand_settings"
            else -> null
        }
    if (statusBarAction != null && statusBarFast(statusBarAction)) return null
    val command = keyCommand(requireLiveDisplayId(), name) ?: return "不认识的按键：$key"
    return rootError(command)
}

private fun PhoneTools.statusBarFast(action: String): Boolean {
    if (isRpcPermDenied(PhoneTools.OP_STATUSBAR)) return false
    return when (val res = privileged.statusBar(action)) {
        is RpcResult.Ok -> true
        is RpcResult.Err -> {
            if (res.code == PrivilegedActions.ERR_PERM) {
                markRpcPermDenied(PhoneTools.OP_STATUSBAR)
            }
            false
        }
        RpcResult.Unavailable,
        RpcResult.Uncertain -> false
    }
}

private fun PhoneTools.injectKeyFast(displayId: Int, keyCode: Int): InjectOutcome =
    if (onAgentDisplay) screenRef?.injectKey(keyCode) ?: InjectOutcome.UNAVAILABLE
    else mainInput.injectKey(displayId, keyCode)

private fun PhoneTools.sendKeyEvent(displayId: Int, keyCode: Int): String? =
    when (injectKeyFast(displayId, keyCode)) {
        InjectOutcome.INJECTED -> null
        InjectOutcome.UNCERTAIN -> "按键($keyCode)注入超时或守护中断（可能已生效，未自动重发），请检查界面状态"
        InjectOutcome.UNAVAILABLE -> rootError("input -d $displayId keyevent $keyCode")
    }

private fun PhoneTools.paste(notes: MutableList<String>): String? {
    val targetDisplay = requireLiveDisplayId()
    val focused =
        focusedInput(observer.roots(targetDisplay, dropCache = false, enableIfOff = false))
    val before = focused?.text?.toString()
    val pasted =
        focused != null &&
            runCatching { focused.performAction(AccessibilityNodeInfo.ACTION_PASTE) }
                .getOrDefault(false)
    if (!pasted) {
        sendKeyEvent(requireLiveDisplayId(), KEYCODE_PASTE)?.let {
            return it
        }
    }
    // 剪贴板空着、或者锁屏时应用读不到剪贴板，粘贴什么也不发生，也不报错：重新读取核对一下
    if (
        focused != null &&
            runCatching { focused.refresh() }.getOrDefault(false) &&
            focused.text?.toString() == before
    ) {
        notes += "粘贴以后输入框没有变化：剪贴板可能是空的，或者手机锁着屏、应用读不到剪贴板"
    }
    return null
}

private fun PhoneTools.globalAction(name: String): Int? =
    when (name) {
        "back" -> android.accessibilityservice.AccessibilityService.GLOBAL_ACTION_BACK
        "home" -> android.accessibilityservice.AccessibilityService.GLOBAL_ACTION_HOME
        "recents" -> android.accessibilityservice.AccessibilityService.GLOBAL_ACTION_RECENTS
        "notifications" ->
            android.accessibilityservice.AccessibilityService.GLOBAL_ACTION_NOTIFICATIONS
        "quick_settings" ->
            android.accessibilityservice.AccessibilityService.GLOBAL_ACTION_QUICK_SETTINGS
        else -> null
    }

/** 后台屏幕上按不了的键（它没有桌面和最近任务），能按时为 null。 */
internal fun agentDisplayKeyProblem(name: String): String? =
    if (name == "home" || name == "recents") "后台屏幕没有桌面和最近任务。换应用用 open_app，回上一页用 back" else null

/** press_key 的按键名在第 [display] 块屏上对应的 root 命令，不认识的为 null。 */
internal fun keyCommand(display: Int, name: String): String? =
    keyCodeFor(name)?.let { "input -d $display keyevent $it" }
        ?: when (name) {
            "wake" -> "input keyevent 224"
            "notifications" -> "cmd statusbar expand-notifications"
            "quick_settings" -> "cmd statusbar expand-settings"
            else -> null
        }

private fun keyCodeFor(name: String): Int? =
    when (name) {
        "back" -> 4
        "home" -> 3
        "recents" -> 187
        "enter" -> KEYCODE_ENTER
        "delete" -> 67
        else -> null
    }

private fun singleEditable(roots: List<AccessibilityNodeInfo>?): AccessibilityNodeInfo? {
    if (roots.isNullOrEmpty()) return null
    var found: AccessibilityNodeInfo? = null
    val stack = ArrayDeque<AccessibilityNodeInfo>()
    roots.forEach(stack::addLast)
    var visited = 0
    while (stack.isNotEmpty() && visited < 250) {
        val node = stack.removeFirst()
        visited++
        val editableVisible = runCatching {
            node.isEditable && node.isVisibleToUser
        }
            .getOrDefault(false)
        if (editableVisible) {
            if (found != null) return null
            found = node
        }
        val count = runCatching { node.childCount }.getOrDefault(0)
        for (i in 0 until count) {
            runCatching { node.getChild(i) }.getOrNull()?.let(stack::addLast)
        }
    }
    return found
}

private const val FOCUS_WAIT_MAX_MS = 800L
private const val IME_FALLBACK_GRACE_MS = PhoneToolsInputConstants.IME_FALLBACK_GRACE_MS
private const val COMPOSE_RECOMPOSE_RETRY_MS = 50L
private const val PASSWORD_CLIPBOARD_CLEAR_DELAY_MS = 150L
private const val KEYCODE_ENTER = 66
private const val KEYCODE_WAKEUP = 224
private const val KEYCODE_PASTE = 279

private fun focusedInput(roots: List<AccessibilityNodeInfo>?): AccessibilityNodeInfo? =
    roots?.firstNotNullOfOrNull {
        it.findFocus(AccessibilityNodeInfo.FOCUS_INPUT)
    }
