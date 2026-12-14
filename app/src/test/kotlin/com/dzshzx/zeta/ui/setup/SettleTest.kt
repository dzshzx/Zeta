package com.dzshzx.zeta.ui.setup

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertTrue
import org.junit.Test

class SettleTest {
    @Test
    fun waitsForReloadStartedAsWriteFinishes() = runBlocking {
        val owner = Job()
        val scope = CoroutineScope(coroutineContext + owner)
        var reloaded = false
        val write =
            scope.launch(start = CoroutineStart.UNDISPATCHED) {
                try {
                    awaitCancellation()
                } finally {
                    scope.launch { reloaded = true }
                }
            }
        try {
            // 取消后 isActive 已经为假，收尾和重读仍在同一个线程的队列中等候。
            write.cancel()
            owner.settle()
            assertTrue(reloaded)
        } finally {
            owner.cancel()
        }
    }
}
