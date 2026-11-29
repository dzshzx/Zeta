package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** `zeta-helper` 本机单次执行结果（[HelperResult]）：非 0 退出、超时或进不去环境时给出明确原因且不提供输出。 */
class HelperFailureTest {
    @Test
    fun onlyASuccessfulRunHasOutput() {
        assertEquals("[]", HelperResult.of(CommandResult(0, "[]", "")).outputOrNull)
        assertEquals("无法进入 Linux 环境", (HelperResult.of(null) as HelperResult.Failed).reason)
        val timedOut =
            HelperResult.of(CommandResult(-1, """{"partial":1}""", CommandResult.TIMEOUT))
        assertEquals("Linux 环境没有响应（超时）", (timedOut as HelperResult.Failed).reason)
        val failed =
            HelperResult.of(CommandResult(1, """{"type":"zeta_x"}""", "open /x: no such file\n"))
        assertNull("非 0 退出时不给输出", failed.outputOrNull)
        assertEquals("open /x: no such file", (failed as HelperResult.Failed).reason)
        assertEquals(
            "zeta-helper 出错（退出码 97）",
            (HelperResult.of(CommandResult(97, "", "  ")) as HelperResult.Failed).reason,
        )
    }
}
