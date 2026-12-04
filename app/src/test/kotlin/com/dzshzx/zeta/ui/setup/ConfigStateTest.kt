package com.dzshzx.zeta.ui.setup

import com.dzshzx.zeta.i18n.Strings
import java.util.concurrent.CountDownLatch
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.yield
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class ConfigStateTest {
    private val job = Job()
    private val state = ConfigState<String>(CoroutineScope(job + Dispatchers.Unconfined))
    private var reads = 0

    /** 先读一遍：之后每次重读读到的都不一样（read 1、read 2……），看得出重读过没有。 */
    private suspend fun loaded() {
        state.load("read failed") { "read ${++reads}" }
        job.settle()
    }

    // 读取还在路上时做了改动：改动先回来，之后旧的读取再回来，不能把内容盖回改动之前
    @Test
    fun staleReadDoesNotOverwriteNewerChange() = runBlocking {
        val release = CountDownLatch(1)
        state.load("read failed") {
            release.await()
            "before"
        }
        state.change { "after" }
        withTimeout(10_000) { while (state.value != "after") yield() }

        release.countDown()
        job.settle()
        assertEquals("after", state.value)
    }

    // 改动没成：弹告知框，再重读一遍，页面列出文件现在的样子
    @Test
    fun failedChangeReloads() = runBlocking {
        loaded()
        var done = 0

        state.change(done = { done++ }) { error("changed elsewhere") }
        job.settle()
        assertEquals("read 2", state.value)
        assertEquals(Strings.setupClaudeChangeFailed(), state.notice?.title)
        assertEquals("changed elsewhere", state.notice?.message)
        assertEquals(0, done)
        assertEquals(false, state.working)
    }

    // 改动没成、紧接着的重读也没成（主机断了）：告知框留着「改动没成」和它的原因，不让读取的告知盖掉
    @Test
    fun reloadFailureAfterFailedChangeKeepsTheChangeNotice() = runBlocking {
        var offline = false
        state.load("read failed") { if (offline) error("offline") else "ok" }
        job.settle()

        offline = true
        state.change { error("write refused") }
        job.settle()
        assertEquals(Strings.setupClaudeChangeFailed(), state.notice?.title)
        assertEquals("write refused", state.notice?.message)
        assertEquals("ok", state.value)
    }

    // 给了 onError：原因交给调用方（如显示在对话框里），不弹告知框；照样重读
    @Test
    fun changeErrorGoesToCallerInsteadOfNotice() = runBlocking {
        loaded()
        val errors = mutableListOf<String>()

        state.change(onError = { errors += it }) { error("bad rule") }
        job.settle()
        assertEquals(listOf("bad rule"), errors)
        assertNull(state.notice)
        assertEquals("read 2", state.value)
    }

    // 不返回新内容的改动没成：照样重读一遍，页面和实际一致
    @Test
    fun failedActStillReloads() = runBlocking {
        loaded()

        state.act { error("half done") }
        job.settle()
        assertEquals("read 2", state.value)
        assertEquals(Strings.setupClaudeChangeFailed(), state.notice?.title)
        assertEquals(false, state.working)
    }

    // act 没成时告知框用调用方给的标题、不调 done；成了调 done，不弹框；两回都重读
    @Test
    fun actUsesFailTitleAndCallsDoneOnSuccess() = runBlocking {
        loaded()
        var done = 0

        state.act("delete failed", done = { done++ }) { error("busy") }
        job.settle()
        assertEquals("delete failed", state.notice?.title)
        assertEquals(0, done)
        assertEquals("read 2", state.value)

        state.notice = null
        state.act("delete failed", done = { done++ }) {}
        job.settle()
        assertEquals(1, done)
        assertNull(state.notice)
        assertEquals("read 3", state.value)
    }
}
