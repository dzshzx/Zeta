package com.dzshzx.zeta.ui.chat

import androidx.compose.runtime.CompositionLocalProvider
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.components.ProvideAppModules
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class BackgroundPerfAndImeTest : ComposeUiTest() {
    @Test
    fun keepQuotaCurrentAndWatchedQuotasStopPollingWhenStopped() {
        compose.mainClock.autoAdvance = false
        val transport = InMemoryHubTransport()
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val bridge = checkNotNull(runtime.host.hubBridge)
        bridge.accounts.setForeground(true)
        val quota = runtime.accounts.quota(Fixtures.workstation.id)
        quota.watch()
        bridge.flush()
        transport.clearCalls()

        val owner =
            object : LifecycleOwner {
                val registry =
                    LifecycleRegistry.createUnsafe(this).apply {
                        currentState = Lifecycle.State.RESUMED
                    }
                override val lifecycle: Lifecycle
                    get() = registry
            }

        compose.setContent {
            CompositionLocalProvider(LocalLifecycleOwner provides owner) {
                ProvideAppModules(runtime) {
                    KeepQuotaCurrent(quota)
                    KeepWatchedQuotasCurrent()
                }
            }
        }
        compose.waitForIdle()

        compose.mainClock.advanceTimeBy(61_000L)
        compose.waitForIdle()
        bridge.flush()
        assertTrue("前台 60s 应触发额度重读", transport.calls("accounts").isNotEmpty())

        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.CREATED }
        compose.waitForIdle()
        bridge.flush()
        transport.clearCalls()

        compose.mainClock.advanceTimeBy(180_000L)
        compose.waitForIdle()
        bridge.flush()
        assertEquals("退到后台后 60s 轮询应完全停止", 0, transport.calls("accounts").size)

        compose.runOnUiThread { owner.registry.currentState = Lifecycle.State.RESUMED }
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(61_000L)
        compose.waitForIdle()
        bridge.flush()
        assertTrue("回到前台后应恢复 60s 轮询", transport.calls("accounts").isNotEmpty())
    }
}
