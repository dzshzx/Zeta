package com.dzshzx.zeta.core.diag

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.graphics.Point
import android.graphics.Rect
import android.hardware.display.DisplayManager
import android.view.accessibility.AccessibilityNodeInfo
import com.dzshzx.zeta.phone.AccessibilityGuard
import com.dzshzx.zeta.phone.ScreenControls
import com.dzshzx.zeta.phone.ZetaAccessibilityService
import kotlin.concurrent.thread

/**
 * 列出某块屏上看得见、带文字或说明的控件，给 tools/vd 的 nodes、tap-text 用（设备脚本按控件上的字点按）。 经 Zeta 自己的无障碍服务读，含 Zeta
 * 自己的悬浮层（顶部胶囊、结果卡片）：它们是无障碍服务画的窗口，系统不报给别的读取方， uiautomator 读不到。
 *
 * 默认模式按 [ScreenControls.visible] 的先后（最上层的窗口在前）输出一行四列 TSV（中心 x、y、文字、说明，见 [line]）。 传 `--ez json true`
 * 时输出单行紧凑 JSON（包含屏幕尺寸、节点位置、标签、文字、说明、边界框与交互布尔位，最多 250 个实质节点，见 [encodeJson]）。 清单放在广播的结果数据里交回，结果码 0
 * 是读好了，1 是无障碍服务连不上，2 是读的时候出错，这两种 data 里是说明。 只在测试版的 manifest 里登记（app/src/debug），不导出，只有 root、system
 * 发得进来： am broadcast -n com.dzshzx.zeta.dev/com.dzshzx.zeta.core.diag.UiNodes --ei display <屏号>
 * [--ez json true]
 */
class UiNodes : BroadcastReceiver() {
    data class NodeJson(
        val index: Int,
        val windowId: Int,
        val depth: Int,
        val className: String,
        val tag: String,
        val text: String,
        val desc: String,
        val left: Int,
        val top: Int,
        val right: Int,
        val bottom: Int,
        val clickable: Boolean,
        val scrollable: Boolean,
        val editable: Boolean,
        val enabled: Boolean,
        val selected: Boolean,
    )

    override fun onReceive(context: Context, intent: Intent) {
        val display = intent.getIntExtra("display", 0)
        val asJson = intent.getBooleanExtra("json", false)
        val pending = goAsync()
        thread(name = "zeta-ui-nodes", isDaemon = true) {
            try {
                val (code, data) = list(context, display, asJson)
                pending.setResult(code, data, null)
            } catch (e: Exception) {
                pending.setResult(2, e.toString(), null)
            } finally {
                pending.finish()
            }
        }
    }

    private fun list(context: Context, display: Int, asJson: Boolean): Pair<Int, String> {
        val service =
            ZetaAccessibilityService.instance
                ?: ZetaAccessibilityService.instance.takeIf {
                    AccessibilityGuard.enable(context, "设备脚本读控件")
                }
                ?: return 1 to "Zeta 测试版的无障碍服务连不上"
        service.dropCache()
        val roots = service.roots(display, withOwnOverlays = true)
        val controls = ScreenControls.visible(roots)
        if (!asJson) {
            val lines = controls.mapNotNull {
                val text = it.facts.text.orEmpty()
                val desc = it.facts.description.orEmpty()
                if (text.isEmpty() && desc.isEmpty()) null
                else line(it.bounds.centerX(), it.bounds.centerY(), text, desc)
            }
            return 0 to lines.joinToString("") { "$it\n" }
        }
        val (width, height) = displaySize(context, display, roots)
        val nodes = ArrayList<NodeJson>(minOf(controls.size, MAX_JSON_NODES))
        for (item in controls) {
            if (nodes.size >= MAX_JSON_NODES) break
            val facts = item.facts
            val text = facts.text.orEmpty()
            val desc = facts.description.orEmpty()
            val tag = normalizeTag(facts.viewId.orEmpty())
            val selected = item.node.isSelected
            if (
                text.isEmpty() &&
                    desc.isEmpty() &&
                    tag.isEmpty() &&
                    !facts.clickable &&
                    !facts.scrollable &&
                    !facts.editable &&
                    !selected
            ) {
                continue
            }
            nodes +=
                NodeJson(
                    index = nodes.size,
                    windowId = item.node.windowId,
                    depth = item.depth,
                    className = item.node.className?.toString().orEmpty(),
                    tag = tag,
                    text = text,
                    desc = desc,
                    left = item.bounds.left,
                    top = item.bounds.top,
                    right = item.bounds.right,
                    bottom = item.bounds.bottom,
                    clickable = facts.clickable,
                    scrollable = facts.scrollable,
                    editable = facts.editable,
                    enabled = facts.enabled,
                    selected = selected,
                )
        }
        return 0 to encodeJson(display, width, height, nodes)
    }

    private fun displaySize(
        context: Context,
        display: Int,
        roots: List<AccessibilityNodeInfo>,
    ): Pair<Int, Int> {
        val realDisplay = runCatching {
            context.getSystemService(DisplayManager::class.java)?.getDisplay(display)
        }
            .getOrNull()
        if (realDisplay != null) {
            val point = Point()
            @Suppress("DEPRECATION") realDisplay.getRealSize(point)
            if (point.x > 0 && point.y > 0) return point.x to point.y
        }
        var maxRight = 0
        var maxBottom = 0
        val rect = Rect()
        for (root in roots) {
            root.getBoundsInScreen(rect)
            if (rect.right > maxRight) maxRight = rect.right
            if (rect.bottom > maxBottom) maxBottom = rect.bottom
        }
        return maxRight to maxBottom
    }

    companion object {
        const val MAX_JSON_NODES = 250

        private fun flat(s: String) = s.replace('\n', ' ').replace('\r', ' ').replace('\t', ' ')

        /** 清单里的一行：文字和说明里的换行、制表符换成空格，一个控件总是一行四列。 */
        fun line(x: Int, y: Int, text: String, desc: String): String =
            "$x\t$y\t${flat(text)}\t${flat(desc)}"

        /** 从资源 ID 提取简短标签：含 `:id/` 时去掉前缀，并清理换行与制表符。 */
        fun normalizeTag(viewId: String): String {
            val trimmed = if (viewId.contains(":id/")) viewId.substringAfter(":id/") else viewId
            return flat(trimmed).trim()
        }

        /** 按 RFC 8259 转义 JSON 字符串内容（含控制字符）。 */
        fun jsonEscape(s: String): String {
            val out = StringBuilder(s.length + 2)
            out.append('"')
            for (ch in s) {
                when (ch) {
                    '"' -> out.append("\\\"")
                    '\\' -> out.append("\\\\")
                    '\b' -> out.append("\\b")
                    '\u000C' -> out.append("\\f")
                    '\n' -> out.append("\\n")
                    '\r' -> out.append("\\r")
                    '\t' -> out.append("\\t")
                    else ->
                        if (ch.code < 0x20) {
                            out.append("\\u")
                            out.append(ch.code.toString(16).padStart(4, '0'))
                        } else {
                            out.append(ch)
                        }
                }
            }
            out.append('"')
            return out.toString()
        }

        /** 把屏幕元数据与可见节点列表编码为单行紧凑 JSON（零 Android 框架依赖，方便纯 JVM 单测）。 */
        fun encodeJson(display: Int, width: Int, height: Int, nodes: List<NodeJson>): String {
            val out = StringBuilder(128 + nodes.size * 160)
            out.append("{\"display\":").append(display)
            out.append(",\"width\":").append(width)
            out.append(",\"height\":").append(height)
            out.append(",\"nodes\":[")
            nodes.forEachIndexed { i, n ->
                if (i > 0) out.append(',')
                out.append("{\"index\":").append(n.index)
                out.append(",\"window_id\":").append(n.windowId)
                out.append(",\"depth\":").append(n.depth)
                out.append(",\"class_name\":").append(jsonEscape(n.className))
                out.append(",\"tag\":").append(jsonEscape(n.tag))
                out.append(",\"text\":").append(jsonEscape(n.text))
                out.append(",\"desc\":").append(jsonEscape(n.desc))
                out.append(",\"bounds\":[")
                    .append(n.left)
                    .append(',')
                    .append(n.top)
                    .append(',')
                    .append(n.right)
                    .append(',')
                    .append(n.bottom)
                    .append(']')
                out.append(",\"clickable\":").append(n.clickable)
                out.append(",\"scrollable\":").append(n.scrollable)
                out.append(",\"editable\":").append(n.editable)
                out.append(",\"enabled\":").append(n.enabled)
                out.append(",\"selected\":").append(n.selected)
                out.append('}')
            }
            out.append("]}")
            return out.toString()
        }
    }
}
