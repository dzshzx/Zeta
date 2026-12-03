package com.dzshzx.zeta.phone

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * Claude Code 进程退出后，对话的后台屏幕留着、睡下；新进程再用手机工具时先唤醒它，这次读屏的结果开头说一句 「刚从休眠中唤醒」，只说这一次。
 * 唤醒不了时按屏还在不在说原因。虚拟屏真的睡下、醒来要 root，在模拟器上验（tools/phone-tests/phone-gate.sh）；这里只测 [AgentDisplaySlot]
 * 的判断，屏的睡醒换成假的。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class AgentDisplayWakeTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    private val slot =
        AgentDisplaySlot(
            app,
            Any(),
            ControlGate(),
            beforeCreate = {},
            onScreenGone = {},
            busy = { false },
            onChanged = {},
        )

    private var wakes = 0

    private fun wake(ok: Boolean): () -> Boolean = {
        wakes++
        ok
    }

    @Test
    fun awakeScreenIsLeftAloneAndSaysNothing() {
        assertNull(slot.wakeIfAsleep(false, wake(true), { true }) { "没了" })
        assertEquals(0, wakes)
        assertTrue(slot.takeWokeNote().isEmpty())
    }

    @Test
    fun sleepingScreenIsWokenAndTheNextObservationSaysSoOnce() {
        assertNull(slot.wakeIfAsleep(true, wake(true), { true }) { "没了" })
        assertEquals(1, wakes)
        assertEquals(listOf("后台屏幕刚从休眠中唤醒（应用和页面都还在）"), slot.takeWokeNote())
        assertTrue("说过一次就不再说", slot.takeWokeNote().isEmpty())
    }

    @Test
    fun failedWakeExplainsWhy() {
        assertEquals(
            "后台屏幕在休眠，没能唤醒。可以再试一次，或者用 open_app 重新打开应用",
            slot.wakeIfAsleep(true, wake(false), { true }) { "没了" },
        )
        assertEquals(
            "屏已经没了时用调用方的说明",
            "没了",
            slot.wakeIfAsleep(true, wake(false), { false }) { "没了" },
        )
        assertTrue("没唤醒就不说唤醒了", slot.takeWokeNote().isEmpty())
    }
}
