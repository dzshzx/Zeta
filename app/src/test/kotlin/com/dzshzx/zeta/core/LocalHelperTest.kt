package com.dzshzx.zeta.core

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 手机端跑 zeta-helper 单次子命令（[LocalHelper]）：程序由中枢装（这里换成把本机那份 zeta-helper 拷到给的路径），第一次用时要一次，
 * 之后直接跑；装的那份被别的版本的客户端清掉了再要一次；中枢装不上时把原因交出去。
 */
class LocalHelperTest {
    @get:Rule val dirRule = TestDir("zeta-local-helper")
    private val home: File
        get() = dirRule.file

    private val rel = ".cache/zeta-dev/bin/zeta-helper-0123456789abcdef"
    private var ensured = 0

    private val helper = LocalHelper {
        ensured++
        val target = File(home, rel)
        target.parentFile!!.mkdirs()
        TestHelper.binary.copyTo(target, overwrite = true)
        target.setExecutable(true)
        Result.success(rel)
    }

    private fun ls(): CommandResult {
        File(home, "listed").mkdirs()
        return helper.run(BashShell(home.path), "ls", listOf(File(home, "listed").path))
    }

    @Test
    fun installsOnceThroughHubThenRunsDirectly() {
        assertEquals(0, ls().exitCode)
        assertEquals(0, ls().exitCode)
        assertEquals("装过的直接用", 1, ensured)
    }

    @Test
    fun asksAgainWhenTheInstalledCopyIsGone() {
        assertEquals(0, ls().exitCode)
        File(home, rel).delete()
        assertEquals(0, ls().exitCode)
        assertEquals(2, ensured)
    }

    @Test
    fun hubFailureIsTheReason() {
        val failing = LocalHelper {
            Result.failure(IllegalStateException("装 zeta-helper 没成功：磁盘满了"))
        }
        val result = failing.run(BashShell(home.path), "ls", listOf(home.path))
        assertTrue(result.exitCode != 0)
        assertEquals(
            "装 zeta-helper 没成功：磁盘满了",
            HelperResult.of(result).let { (it as HelperResult.Failed).reason },
        )
    }
}
