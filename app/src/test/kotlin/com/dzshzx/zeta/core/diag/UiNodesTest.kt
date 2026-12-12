package com.dzshzx.zeta.core.diag

import org.junit.Assert.assertEquals
import org.junit.Test

class UiNodesTest {
    @Test
    fun oneNodeIsOneLineOfFourColumns() {
        val line = UiNodes.line(610, 80, "继续执行\n下一步\t2", "")
        assertEquals("610\t80\t继续执行 下一步 2\t", line)
        assertEquals(4, line.split('\t').size)
        assertEquals("1\t2\t\t点按展开控制", UiNodes.line(1, 2, "", "点按展开控制"))
    }
}
