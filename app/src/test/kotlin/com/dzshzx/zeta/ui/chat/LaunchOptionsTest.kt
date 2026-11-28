package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.Harnesses
import org.junit.Assert.assertEquals
import org.junit.Test

/** 启动项按钮上的「有设置」标记：Claude Code 只看 agent 和附加目录，终端沙箱只算 Antigravity 的。 */
class LaunchOptionsTest {
    private data class Case(
        val harness: String,
        val agent: String,
        val dirs: List<String>,
        val sandbox: Boolean,
        val set: Boolean,
    )

    @Test
    fun markCountsTheSandboxOnlyForAntigravity() {
        val cases =
            listOf(
                Case(Harnesses.CLAUDE, "", emptyList(), sandbox = false, set = false),
                Case(Harnesses.CLAUDE, "reviewer", emptyList(), sandbox = false, set = true),
                Case(Harnesses.CLAUDE, " ", listOf("/srv/data"), sandbox = false, set = true),
                Case(Harnesses.CLAUDE, "", emptyList(), sandbox = true, set = false),
                Case(Harnesses.AGY, "", emptyList(), sandbox = true, set = true),
                Case(Harnesses.AGY, "", emptyList(), sandbox = false, set = false),
            )
        for (c in cases) assertEquals(
            c.toString(),
            c.set,
            launchOptionsSet(c.harness, c.agent, c.dirs, c.sandbox),
        )
    }
}
