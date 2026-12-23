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

internal fun PhoneTools.typeText(
    screen: Screen,
    a: JsonObject,
    notes: MutableList<String>,
): String? {
    val value = a.str("text") ?: return "缺少 text"
    val targetDisplay = requireLiveDisplayId()
    if (!onAgentDisplay && observer.locked(targetDisplay)) return "手机锁着屏，不往锁屏上输入：请用户自己解锁"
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
            is ControlTarget.Find -> editableAt(screen, target.selector, notes)
            else -> {
                var roots =
                    observer.roots(requireLiveDisplayId(), dropCache = false, enableIfOff = false)
                var focused = focusedInput(roots)
                // 刚点完搜索框/输入框（可能跨 Activity 启动，如设置搜索页）时焦点常需 300-600ms 建立：
                // 按 50ms 切片动态轮询最长 800ms，焦点一出现立刻返回；若是 Compose/WebView/小程序等未暴露无障碍节点的
                // 输入框且软键盘已弹出（imeShown），满 200ms 确认无障碍无节点后立刻放行退路输入（ASCII 走 input text，中文走剪贴板粘贴）
                if (focused == null) {
                    var waited = 0L
                    while (focused == null && waited < FOCUS_WAIT_MAX_MS) {
                        val step = minOf(50L, FOCUS_WAIT_MAX_MS - waited)
                        sleep(step)
                        waited += step
                        roots =
                            observer.roots(
                                requireLiveDisplayId(),
                                dropCache = true,
                                enableIfOff = false,
                            )
                        focused = focusedInput(roots) ?: singleEditable(roots)
                        if (
                            focused == null &&
                                waited >= IME_FALLBACK_GRACE_MS &&
                                observer.imeShown(requireLiveDisplayId())
                        ) {
                            break
                        }
                    }
                }
                val imeOpen = observer.imeShown(requireLiveDisplayId())
                noFocusWithService = focused == null && roots != null && !imeOpen
                focused
            }
        }
    requireLiveDisplayId()
    val done = node != null && setText(node, value, append = a.bool("append") == true, notes)
    if (!done) {
        if (noFocusWithService) return "没有找到输入框：先点一下要输入的地方，或者用 node、match、id 指明输入框"
        if (inputTextProblem(value) == null) {
            inputText(value)?.let {
                return it
            }
        } else if (value.isNotEmpty()) {
            pasteTextFallback(value, notes)?.let {
                return it
            }
        } else {
            return inputTextProblem(value)
        }
    }
    if (value.isNotEmpty() && node?.isPassword == true) notes += SECRET_TYPED_MARK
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
            if (injectKeyFast(submitDisplay, KEYCODE_ENTER)) return null
            return rootError("input -d $submitDisplay keyevent $KEYCODE_ENTER")
        }
    }
    return null
}

private fun PhoneTools.editableAt(
    screen: Screen,
    selector: ControlSelector,
    notes: MutableList<String>,
): AccessibilityNodeInfo {
    val node = locate(screen, selector, ControlPurpose.TYPE, notes).node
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

/** 输入框不接受直接填入时的退路：系统的 input text，只认 ASCII。返回问题。 */
private fun PhoneTools.inputText(value: String): String? =
    inputTextProblem(value) ?: rootError(inputTextCommand(requireLiveDisplayId(), value))

/** 非 ASCII 文字（如中文）在 Compose/WebView/自定义输入框无障碍不可写时的退路：写剪贴板后派发 KEYCODE_PASTE（279）。 */
private fun PhoneTools.pasteTextFallback(value: String, notes: MutableList<String>): String? {
    if (!observer.writeClipboard(value)) {
        return inputTextProblem(value) ?: "写入剪贴板失败，无法粘贴输入文字"
    }
    val pasteDisplay = requireLiveDisplayId()
    if (!injectKeyFast(pasteDisplay, KEYCODE_PASTE)) {
        rootError("input -d $pasteDisplay keyevent $KEYCODE_PASTE")?.let {
            return it
        }
    }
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
    // 后台虚拟屏优先经 VdHelper 常驻通道注入按键（~2ms），避免每次冷起 su -c input
    if (onAgentDisplay) {
        val code = fastKeyCode(name)
        if (code != null && screenRef?.injectKey(code) == true) return null
    }
    // 全局动作只作用在主屏上；别的屏幕、或者没有无障碍服务时走常驻按键注入/root 回退
    if (service != null && !onAgentDisplay && targetDisplay == 0) {
        val action = globalAction(name)
        if (action != null && service.performGlobalAction(action)) return null
    }
    if (!onAgentDisplay) {
        val code = mainFastKeyCode(name)
        if (code != null && mainInput.injectKey(targetDisplay, code)) return null
    }
    val command = keyCommand(requireLiveDisplayId(), name) ?: return "不认识的按键：$key"
    return rootError(command)
}

private fun PhoneTools.injectKeyFast(displayId: Int, keyCode: Int): Boolean =
    if (onAgentDisplay) screenRef?.injectKey(keyCode) == true
    else mainInput.injectKey(displayId, keyCode)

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
        val pasteDisplay = requireLiveDisplayId()
        if (!injectKeyFast(pasteDisplay, KEYCODE_PASTE)) {
            rootError("input -d $pasteDisplay keyevent $KEYCODE_PASTE")?.let {
                return it
            }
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
    when (name) {
        "back" -> "input -d $display keyevent 4"
        "home" -> "input -d $display keyevent 3"
        "recents" -> "input -d $display keyevent 187"
        "enter" -> "input -d $display keyevent 66"
        "delete" -> "input -d $display keyevent 67"
        "wake" -> "input keyevent 224"
        "notifications" -> "cmd statusbar expand-notifications"
        "quick_settings" -> "cmd statusbar expand-settings"
        else -> null
    }

private fun fastKeyCode(name: String): Int? =
    when (name) {
        "back" -> 4
        "enter" -> KEYCODE_ENTER
        "delete" -> 67
        else -> null
    }

private fun mainFastKeyCode(name: String): Int? =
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
        if (node.isEditable && node.isVisibleToUser) {
            if (found != null) return null
            found = node
        }
        val count = node.childCount
        for (i in 0 until count) {
            node.getChild(i)?.let(stack::addLast)
        }
    }
    return found
}

private const val FOCUS_WAIT_MAX_MS = 800L
private const val IME_FALLBACK_GRACE_MS = 200L
private const val COMPOSE_RECOMPOSE_RETRY_MS = 50L
private const val KEYCODE_ENTER = 66
private const val KEYCODE_PASTE = 279

private fun focusedInput(roots: List<AccessibilityNodeInfo>?): AccessibilityNodeInfo? =
    roots?.firstNotNullOfOrNull {
        it.findFocus(AccessibilityNodeInfo.FOCUS_INPUT)
    }
