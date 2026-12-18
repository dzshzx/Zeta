package com.dzshzx.zeta.phone

import android.graphics.Rect
import android.view.accessibility.AccessibilityNodeInfo

/** 读下来的一个控件和它的下级。不碰 Android，精简的规则（[ControlDigest]）能单独测；[node] 是动手时要用的那个控件。 */
internal class RawControl(
    val kind: String,
    val bounds: Box,
    val text: String = "",
    val description: String = "",
    val hint: String = "",
    val viewId: String? = null,
    val clickable: Boolean = false,
    val longClickable: Boolean = false,
    val editable: Boolean = false,
    val scrollable: Boolean = false,
    /** 可勾选的控件现在勾没勾，不可勾选时为 null。 */
    val checked: Boolean? = null,
    val selected: Boolean = false,
    val focused: Boolean = false,
    val enabled: Boolean = true,
    val password: Boolean = false,
    val children: List<RawControl> = emptyList(),
    val node: AccessibilityNodeInfo? = null,
) {
    /** 用户能对它自己做点什么；其余的只是看的。 */
    val actionable: Boolean
        get() = clickable || longClickable || editable || scrollable

    val said: Boolean
        get() = text.isNotEmpty() || description.isNotEmpty()
}

/** 列给 Claude 的一行。[label] 是上面的字，自己没有字的行（列表里的一条）是把下面的字收上来的。 */
internal class DigestEntry(
    val control: RawControl,
    val label: String,
    val checked: Boolean?,
)

/**
 * 把控件树精简成一份列表：一件能操作的东西一行。
 * - 列表里的一条（自己没有字、下面几段说明文字和一个开关）收成一行，字按先后用“ · ”连起来，开关的状态写在这一行上；
 * - 和上层说的一样的字、套在同一个位置上的外壳不重复列；
 * - 密码框不给出里面的字。
 */
internal object ControlDigest {
    class Result(val entries: List<DigestEntry>, val truncated: Boolean)

    fun of(roots: List<RawControl>, screen: Box, max: Int): Result {
        val walk = Walk(screen, max)
        for (root in roots) walk.visit(root, "")
        return Result(walk.out, walk.truncated)
    }

    /** 一条记录收起来以后的字；收不成一行（下面的字太多、占了大半个屏）时为 null。 */
    fun folded(control: RawControl, screen: Box): List<String>? {
        if (!control.clickable && !control.longClickable && control.checked == null) return null
        if (control.editable || control.scrollable || control.said) return null
        if (control.bounds.height * 2 > screen.height) return null
        val texts = ArrayList<String>()
        if (!gather(control, texts)) return null
        return texts.takeIf { it.isNotEmpty() }
    }

    /** 收集只是看的下级的字，碰到能操作的就绕开（它自己会有一行）。太多时返回 false。 */
    private fun gather(control: RawControl, out: ArrayList<String>): Boolean {
        for (child in control.children) {
            if (child.actionable) continue
            val said = child.text.ifEmpty { child.description }
            if (said.isNotEmpty() && said !in out) out += said
            if (out.size > MAX_FOLDED) return false
            if (!gather(child, out)) return false
        }
        return true
    }

    /** 这一行下面唯一的一个开关现在的状态：没有或不止一个时为 null。 */
    private fun toggle(control: RawControl): Boolean? {
        val states = ArrayList<Boolean>()
        fun visit(c: RawControl) {
            for (child in c.children) {
                if (child.actionable) continue
                child.checked?.let { states += it }
                visit(child)
            }
        }
        visit(control)
        return states.singleOrNull()
    }

    private class Walk(private val screen: Box, private val max: Int) {
        val out = ArrayList<DigestEntry>()
        var truncated = false

        /** [above] 是上面最近一行的字；[insideRow] 时只是看的控件已经收进那一行了。 */
        fun visit(control: RawControl, above: String, insideRow: Boolean = false) {
            val shown = !control.bounds.intersect(screen).isEmpty && !tiny(control.bounds)
            val row = if (shown) folded(control, screen) else null
            val label = row?.joinToString(" · ") ?: control.text.ifEmpty { control.description }
            val wanted =
                shown &&
                    if (control.actionable || (control.checked != null && !insideRow))
                        !isShell(control, label)
                    else control.said && !insideRow && label != above
            if (wanted) {
                if (out.size >= max) {
                    truncated = true
                    return
                }
                val state = control.checked ?: if (row != null) toggle(control) else null
                out += DigestEntry(control, if (control.password) "" else label, state)
            }
            val said = if (wanted && label.isNotEmpty()) label else above
            val inside = row != null || (insideRow && !control.actionable)
            for (child in control.children) visit(child, said, inside)
        }

        private fun tiny(box: Box) = box.width <= MIN_PX || box.height <= MIN_PX

        /** 没有字的外壳，里面套着一个一样大、同样能点的：列里面那个就够了。 */
        private fun isShell(control: RawControl, label: String): Boolean {
            if (label.isNotEmpty() || control.scrollable || control.editable) return false
            if (control.longClickable || control.checked != null) return false
            val inner = control.children.singleOrNull() ?: return false
            return inner.clickable && inner.bounds == control.bounds
        }
    }

    private const val MIN_PX = 2
    private const val MAX_FOLDED = 6
}

/**
 * 认控件用的样子：动手前重新读一次，和 Claude 看到时的比。列表滚过、刷新过以后同一个控件对象可能已经换成了另一条， 所以除了控件 id、类名，上面的字也要对得上；
 * 数字不算（倒计时、计数每次都不一样），输入框里的字也不算。
 */
internal data class ControlIdentity(
    val windowId: Int,
    val kind: String,
    val viewId: String?,
    val said: String,
) {
    /** 凭它能在整块屏上找回这个控件：只有类名的认不出来。 */
    val findable: Boolean
        get() = said.isNotBlank() || !viewId.isNullOrBlank()

    companion object {
        private val DIGITS = Regex("\\d+")

        fun of(control: RawControl, windowId: Int, screen: Box): ControlIdentity {
            val said =
                when {
                    control.password -> ""
                    control.editable -> control.hint.ifEmpty { control.description }
                    else ->
                        ControlDigest.folded(control, screen)?.joinToString("·")
                            ?: control.text.ifEmpty { control.description }
                }
            return ControlIdentity(
                windowId,
                control.kind,
                control.viewId,
                said.replace(DIGITS, "#"),
            )
        }
    }
}

/** 从无障碍节点读一棵 [RawControl]；看不见的分支不读，[budget] 用完就不再往下。 */
internal class ControlReader(private var budget: Int = MAX_NODES) {
    /** 到了上限、还有没读到的。 */
    var cut = false
        private set

    fun read(node: AccessibilityNodeInfo, depth: Int = 0): RawControl? {
        if (!node.isVisibleToUser) return null
        if (depth > MAX_DEPTH || budget-- <= 0) {
            cut = true
            return null
        }
        val hinting = node.isShowingHintText
        val text = node.text?.toString()?.trim().orEmpty()
        val box = Rect().also(node::getBoundsInScreen)
        return RawControl(
            kind = node.className?.toString()?.substringAfterLast('.') ?: "View",
            bounds = Box(box.left, box.top, box.right, box.bottom),
            text = if (hinting) "" else text,
            description = node.contentDescription?.toString()?.trim().orEmpty(),
            hint =
                node.hintText?.toString()?.trim().orEmpty().ifEmpty { if (hinting) text else "" },
            viewId = node.viewIdResourceName,
            clickable = node.isClickable,
            longClickable = node.isLongClickable,
            editable = node.isEditable,
            scrollable = node.isScrollable,
            checked = if (node.isCheckable) checked(node) else null,
            selected = node.isSelected,
            focused = node.isFocused,
            enabled = node.isEnabled,
            password = node.isPassword,
            children =
                (0 until node.childCount).mapNotNull { i ->
                    runCatching { node.getChild(i) }.getOrNull()?.let { read(it, depth + 1) }
                },
            node = node,
        )
    }

    @Suppress("DEPRECATION") private fun checked(node: AccessibilityNodeInfo) = node.isChecked

    companion object {
        private const val MAX_DEPTH = 60
        private const val MAX_NODES = 1500
    }
}

/** 密码正在输入：屏上有密码框，光标在里面或者已经填了字。 */
internal fun RawControl.typingPassword(): Boolean =
    (password && (focused || text.isNotEmpty())) || children.any { it.typingPassword() }
