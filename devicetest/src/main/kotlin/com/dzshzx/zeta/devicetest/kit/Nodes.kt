package com.dzshzx.zeta.devicetest.kit

/** 一个带文字或说明的控件，坐标是它在所在屏上的中心。 */
data class Node(val x: Int, val y: Int, val text: String, val desc: String) {
    fun matches(re: Regex) = re.containsMatchIn(text) || re.containsMatchIn(desc)

    /** 点它的中心。 */
    fun tap(display: Int = 0) {
        Device.sh("input -d $display tap $x $y")
    }
}

/**
 * 测试版自己的无障碍服务看到的控件（core/diag/UiNodes，tools/vd nodes 用的同一个）：含 Zeta 的悬浮层（胶囊、结果卡片）。
 * 悬浮层是无障碍服务画的窗口，系统不报给别的读取方，UiAutomator 读不到，要读它们上面的字、点它们上面的按钮用这里。 主屏上 Zeta 自己的界面用
 * UiAutomator（[Device.ui]）。
 */
object Nodes {
    private const val COMPLETED = "Broadcast completed: result="

    /** 屏 [display] 上看得见、带文字或说明的控件，最上层窗口的在前。 */
    fun on(display: Int = 0): List<Node> {
        val out =
            Device.sh(
                "am broadcast -n ${Zeta.PKG}/com.dzshzx.zeta.core.diag.UiNodes --ei display $display",
            )
        val rest =
            out.substringAfter(COMPLETED, "").ifEmpty {
                throw AssertionError("am broadcast 没有等到结果：${out.trim()}")
            }
        val code = rest.substringBefore(',').trim().toIntOrNull()
        val data = rest.substringAfter(" data=\"", "").trimEnd('\r', '\n').removeSuffix("\"")
        if (code != 0) throw AssertionError("测试版读不到控件（结果码 $code）：$data")
        return data.lines().filter { it.isNotEmpty() }.map(::parse)
    }

    private fun parse(line: String): Node {
        val f = line.split('\t')
        require(f.size == 4) { "控件清单的这一行不是四列：$line" }
        return Node(f[0].toInt(), f[1].toInt(), f[2], f[3])
    }

    /** 文字或说明对得上 [pattern] 的控件。 */
    fun matching(pattern: String, display: Int = 0): List<Node> {
        val re = Regex(pattern)
        return on(display).filter { it.matches(re) }
    }
}
