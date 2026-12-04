package com.dzshzx.zeta.ui.setup

import java.util.concurrent.CountDownLatch
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.yield
import org.junit.Assert.assertEquals
import org.junit.Test

class ConfigStateTest {
    // 读取还在路上时做了改动：改动先回来，之后旧的读取再回来，不能把内容盖回改动之前
    @Test
    fun staleReadDoesNotOverwriteNewerChange() = runBlocking {
        val job = Job()
        val state = ConfigState<String>(CoroutineScope(job + Dispatchers.Unconfined))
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

    // 不返回新内容的改动没成：照样重读一遍，页面和实际一致
    @Test
    fun failedActStillReloads() = runBlocking {
        val job = Job()
        val state = ConfigState<String>(CoroutineScope(job + Dispatchers.Unconfined))
        var reads = 0
        state.load("read failed") { "read ${++reads}" }
        job.settle()

        state.act { error("half done") }
        job.settle()
        assertEquals("read 2", state.value)
        assertEquals(false, state.working)
    }
}

/** 等所有已发出的读写跑完（回调里又发出的重读也算）。 */
private suspend fun Job.settle() {
    while (true) {
        val running = children.filter { it.isActive }.toList()
        if (running.isEmpty()) return
        running.forEach { it.join() }
    }
}
