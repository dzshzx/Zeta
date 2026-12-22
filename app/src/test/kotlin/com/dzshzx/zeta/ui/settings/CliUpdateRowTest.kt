package com.dzshzx.zeta.ui.settings

import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.cliActionNote
import com.dzshzx.zeta.core.conv.CliUpdate
import org.junit.Assert.assertEquals
import org.junit.Test

class CliUpdateRowTest {
    @Test
    fun cliActionNotePrefersCoreNoteAndFallsBackCleanly() {
        assertEquals(
            "已从 2.1.330 更新到 2.1.331",
            cliActionNote(
                CliUpdate(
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
                CliUpdate(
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
                CliUpdate(
                    ok = false,
                    before = "2.1.330",
                    version = "2.1.330",
                    output = "Checking…\nnpm ERR! permission denied\n",
                ),
            ),
        )
        assertEquals(
            "agy update 执行出错",
            cliActionNote(CliUpdate(ok = false, before = null, version = null, output = "")),
        )
    }
}
