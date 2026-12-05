package com.dzshzx.zeta.ui.markdown

import java.util.concurrent.atomic.AtomicInteger
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test

/** 公式排版缓存：同一个公式只排一次、拿到同一个对象，失败也缓存；空的直接失败，太长的不缓存。 */
class MathTypesetterTest {
    private val calls = AtomicInteger()

    private fun countingEngine(vararg rejected: String) = MathEngine { latex, display ->
        calls.incrementAndGet()
        if (latex in rejected) null else MathLayout(1f, if (display) 1f else 0.5f, 0f)
    }

    @After
    fun restoreEngine() {
        MathTypesetter.engine = RaTeXMathEngine
    }

    @Test
    fun cachesByTrimmedLatexAndMode() {
        MathTypesetter.engine = countingEngine("bad")
        val first = MathTypesetter.layout(" x^2 ", display = false)
        assertSame(first, MathTypesetter.layout("x^2", display = false))
        assertEquals(1, calls.get())
        MathTypesetter.layout("x^2", display = true)
        assertEquals("display 模式另排一次", 2, calls.get())
        assertNull(MathTypesetter.layout("bad", display = false))
        assertNull(MathTypesetter.layout("bad", display = false))
        assertEquals("失败也缓存", 3, calls.get())
    }

    @Test
    fun emptyFailsWithoutTheEngineAndLongIsNotCached() {
        MathTypesetter.engine = countingEngine()
        assertNull(MathTypesetter.layout("  ", display = false))
        assertNull(MathTypesetter.layout("a\u0000b", display = false))
        assertEquals(0, calls.get())
        val long = "x".repeat(5000)
        MathTypesetter.layout(long, display = false)
        MathTypesetter.layout(long, display = false)
        assertEquals(2, calls.get())
    }
}
