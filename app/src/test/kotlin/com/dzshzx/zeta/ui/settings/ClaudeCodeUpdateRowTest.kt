package com.dzshzx.zeta.ui.settings

import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.cliActionNote
import com.dzshzx.zeta.core.conv.ClaudeUpdate
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ClaudeCodeUpdateRowTest {
    @Test
    fun cliActionNotePrefersCoreNoteAndFallsBackCleanly() {
        assertEquals(
            "已从 2.1.330 更新到 2.1.331",
            cliActionNote(
                ClaudeUpdate(
                    ok = true,
                    before = "2.1.330",
                    version = "2.1.331",
                    output = "",
                    note = "已从 2.1.330 更新到 2.1.331",
                ),
            ),
        )
        assertEquals(
            "已安装 1.5.20",
            cliActionNote(
                ClaudeUpdate(
                    ok = true,
                    before = null,
                    version = "1.5.20",
                    output = "",
                    note = "已安装 1.5.20",
                ),
                Harnesses.AGY,
            ),
        )
        assertEquals(
            "npm ERR! permission denied",
            cliActionNote(
                ClaudeUpdate(
                    ok = false,
                    before = "2.1.330",
                    version = "2.1.330",
                    output = "Checking…\nnpm ERR! permission denied\n",
                ),
            ),
        )
        assertEquals(
            "claude update 执行出错",
            cliActionNote(ClaudeUpdate(ok = false, before = null, version = null, output = "")),
        )
    }

    @Test
    fun effortFooterUsesEffortCommandWhenPresentAndOmitsClauseWhenEmpty() {
        val claudeFooter = effortFooter(waiting = false, harness = Harnesses.CLAUDE)
        assertTrue(claudeFooter.contains("/effort"))
        val claudePending = effortFooter(waiting = true, harness = Harnesses.CLAUDE)
        assertTrue(claudePending.contains("/effort"))
        assertTrue(claudePending.contains("Claude Code"))

        val codexFooter = effortFooter(waiting = false, harness = Harnesses.CODEX)
        assertFalse(codexFooter.contains("/effort"))
        val codexPending = effortFooter(waiting = true, harness = Harnesses.CODEX)
        assertFalse(codexPending.contains("/effort"))
        assertTrue(codexPending.contains("Codex"))
    }
}
