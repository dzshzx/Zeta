package com.dzshzx.zeta.core

/** 对话背后的命令行工具标识：Claude Code（[CLAUDE]）或 Antigravity CLI（[AGY]）。 */
object Harnesses {
    const val CLAUDE = "claude"
    const val AGY = "agy"

    val ALL: List<String> = listOf(CLAUDE, AGY)

    fun normalize(value: String?): String = if (value == AGY) AGY else CLAUDE

    fun title(harness: String): String =
        if (normalize(harness) == AGY) "Antigravity" else "Claude Code"

    fun shortTitle(harness: String): String =
        if (normalize(harness) == AGY) "Antigravity" else "Claude"

    fun cliName(harness: String): String =
        if (normalize(harness) == AGY) "Antigravity CLI" else "Claude Code"

    /**
     * 按工具规整权限模式与全部放行：Antigravity 将旧的 `bypassPermissions` 转为 `auto` 并开启全部放行；非 Antigravity 一律关闭全部放行。
     */
    fun normalizePermission(
        harness: String,
        mode: String,
        allowAll: Boolean,
    ): Pair<String, Boolean> =
        if (normalize(harness) == AGY) {
            if (mode == "bypassPermissions") "auto" to true else mode to allowAll
        } else {
            mode to false
        }
}
