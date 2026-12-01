package com.dzshzx.zeta.ui.settings

import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.conv.ClaudeUpdate
import org.junit.Assert.assertEquals
import org.junit.Test

class ClaudeCodeUpdateRowTest {
    @Test
    fun updateNote() {
        assertEquals(
            "已从 2.1.330 更新到 2.1.331",
            updateNote(
                ClaudeUpdate(ok = true, before = "2.1.330", version = "2.1.331", output = ""),
            ),
        )
        assertEquals(
            "已是最新",
            updateNote(
                ClaudeUpdate(
                    ok = true,
                    before = "2.1.330",
                    version = "2.1.330",
                    output = "Claude Code is up to date (2.1.330)",
                ),
            ),
        )
        assertEquals(
            "更新失败：npm ERR! permission denied",
            updateNote(
                ClaudeUpdate(
                    ok = false,
                    before = "2.1.330",
                    version = "2.1.330",
                    output = "Checking…\nnpm ERR! permission denied\n",
                ),
            ),
        )
        assertEquals(
            "更新失败：claude update 执行出错",
            updateNote(ClaudeUpdate(ok = false, before = null, version = null, output = "")),
        )
    }

    @Test
    fun installNote() {
        assertEquals(
            "已安装 1.5.20",
            installNote(
                ClaudeUpdate(ok = true, before = null, version = "1.5.20", output = ""),
                Harnesses.AGY,
            ),
        )
        assertEquals(
            "安装失败：network unreachable",
            installNote(
                ClaudeUpdate(
                    ok = false,
                    before = null,
                    version = null,
                    output = "Downloading…\nnetwork unreachable\n",
                ),
                Harnesses.AGY,
            ),
        )
        assertEquals(
            "安装失败：Antigravity CLI 安装失败",
            installNote(
                ClaudeUpdate(ok = false, before = null, version = null, output = ""),
                Harnesses.AGY,
            ),
        )
        assertEquals(
            "安装失败：Claude Code 安装失败",
            installNote(
                ClaudeUpdate(ok = false, before = null, version = null, output = ""),
                Harnesses.CLAUDE,
            ),
        )
    }
}
