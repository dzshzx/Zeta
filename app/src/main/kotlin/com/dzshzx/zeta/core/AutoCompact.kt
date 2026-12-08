package com.dzshzx.zeta.core

/** 设置界面提供的自动压缩阈值选项（有效窗口的百分比）。 */
object AutoCompact {
    /** 设置里给的几档（有效窗口的百分比）；null 是 Claude Code 自己的默认点。 */
    val Percents: List<Int> = listOf(50, 60, 70, 80, 90)
}
