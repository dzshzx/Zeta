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

    private suspend fun loaded() {
        state.load("read failed") { "read ${++reads}" }
        job.settle()
    }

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

    @Test
    fun failedChangeReloads() = runBlocking {
        loaded()
        var done = 0

        state.change(done = { done++ }) { error("changed elsewhere") }
        job.settle()
        assertEquals("read 2", state.value)
        assertEquals(Strings.setupHarnessChangeFailed(), state.notice?.title)
        assertEquals("changed elsewhere", state.notice?.message)
        assertEquals(0, done)
        assertEquals(false, state.working)
    }

    @Test
    fun reloadFailureAfterFailedChangeKeepsTheChangeNotice() = runBlocking {
        var offline = false
        state.load("read failed") { if (offline) error("offline") else "ok" }
        job.settle()

        offline = true
        state.change { error("write refused") }
        job.settle()
        assertEquals(Strings.setupHarnessChangeFailed(), state.notice?.title)
        assertEquals("write refused", state.notice?.message)
        assertEquals("ok", state.value)
    }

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

    @Test
    fun failedActStillReloads() = runBlocking {
        loaded()

        state.act { error("half done") }
        job.settle()
        assertEquals("read 2", state.value)
        assertEquals(Strings.setupHarnessChangeFailed(), state.notice?.title)
        assertEquals(false, state.working)
    }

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
