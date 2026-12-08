// PhoneTools 的输入文字（type_text）与按键（press_key，含粘贴）。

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
    val target = ControlTarget.parse(a, allowPoint = false).let { it.value ?: return it.problem }
    var noFocusWithService = false
    val node =
        when (target) {
            is ControlTarget.Index -> {
                val item =
                    listed(target.index) ?: return "没有编号 ${target.index} 的控件，先用 screen 重新看一下屏幕"
                item.node
            }
            is ControlTarget.Find -> editableAt(screen, target.selector, notes)
            else -> {
                val roots = observer.roots(display, dropCache = false, enableIfOff = false)
                val focused = focusedInput(roots)
                noFocusWithService = focused == null && roots != null
                focused
            }
        }
    val done = node != null && setText(node, value, append = a.bool("append") == true, notes)
    if (!done) {
        // 退路：系统的 input text 只认 ASCII
        if (noFocusWithService) return "没有找到输入框：先点一下要输入的地方，或者用 node、match、id 指明输入框"
        inputText(value)?.let {
            return it
        }
    }
    if (a.bool("submit") == true) {
        val entered =
            node != null &&
                runCatching {
                        node.performAction(
                            AccessibilityNodeInfo.AccessibilityAction.ACTION_IME_ENTER.id,
                        )
                    }
                    .getOrDefault(false)
        if (!entered) return rootError("input -d $display keyevent 66")
    }
    return null
}

/** 按文字或 id 找要输入的框。找到的是标签、搜索入口这类：填不进去，也不该退回去往别的输入框里打字，抛 [Missing]。 */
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

/** 把输入框的内容设成 [value]（[append] 时接在原有内容后面），设上了再重新读取核对，对不上在 [notes] 里说。返回设没设上。 */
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
    // 重新读取核对一下（提交前读：发送之类的提交会清空输入框）。密码框读不到真实内容，不核对
    if (done && !node.isPassword && runCatching { node.refresh() }.getOrDefault(false)) {
        val now = node.text?.toString()
        if (!textLanded(full, now, node.hintText?.toString())) {
            notes += "填完读回来是「" + clip(now.orEmpty()) + "」，和要填的不一样（输入框可能改了格式、限制了长度，或者没填进去）"
        }
    }
    return done
}

/** 输入框不接受直接填入时的退路：系统的 input text，只认 ASCII。返回问题。 */
private fun PhoneTools.inputText(value: String): String? =
    inputTextProblem(value) ?: rootError(inputTextCommand(display, value))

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
    val service = ZetaAccessibilityService.instance
    val name = key.lowercase()
    if (onAgentDisplay)
        agentDisplayKeyProblem(name)?.let {
            return it
        }
    if (name == "paste") return paste(notes)
    // 全局动作只作用在主屏上；别的屏幕、或者没有无障碍服务时走按键事件
    if (service != null && !onAgentDisplay && display == 0) {
        val action = globalAction(name)
        if (action != null && service.performGlobalAction(action)) return null
    }
    val command = keyCommand(display, name) ?: return "不认识的按键：$key"
    return rootError(command)
}

/** 粘贴到有焦点的输入框；没有无障碍服务或者控件不接受时退回粘贴键。返回问题。 */
private fun PhoneTools.paste(notes: MutableList<String>): String? {
    val focused = focusedInput(observer.roots(display, dropCache = false, enableIfOff = false))
    val before = focused?.text?.toString()
    val pasted =
        focused != null &&
            runCatching { focused.performAction(AccessibilityNodeInfo.ACTION_PASTE) }
                .getOrDefault(false)
    if (!pasted)
        rootError("input -d $display keyevent 279")?.let {
            return it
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

/** press_key 的按键名对应的无障碍全局动作，没有对应的为 null。 */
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

private fun focusedInput(roots: List<AccessibilityNodeInfo>?): AccessibilityNodeInfo? =
    roots?.firstNotNullOfOrNull {
        it.findFocus(AccessibilityNodeInfo.FOCUS_INPUT)
    }
