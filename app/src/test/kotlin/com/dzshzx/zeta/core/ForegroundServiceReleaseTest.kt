package com.dzshzx.zeta.core

import android.app.Application
import android.content.ComponentName
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.shots.Fixtures
import java.time.Duration
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * Zeta 离开屏幕、没有对话在忙时，前台服务 [AgentService] 在 15 秒内停下：闲着的 Claude Code 进程不用它保着（托管的进程不在本应用的进程组里），
 * 当前对话随后也放开（IdleRetireTest）。原先由设备脚本 release-when-unwatched.sh 在模拟器上看 dumpsys 的 isForeground 核对；
 * 进程的去留由 Go 的 helper/conv TestReleaseWhenIdle 与 helper/hosttest 管，强行停掉测试版后托管进程还在留在那个脚本里。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class ForegroundServiceReleaseTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val service = ComponentName(app, AgentService::class.java)

    /** 同一个测试进程里前面的用例叫起过服务（Robolectric 里起不来）时，记着的状态会挡住这里的叫起和停下。 */
    @Before fun freshService() = AgentService.forgetState()

    private fun elapse(ms: Long) = shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(ms))

    @Test
    fun foregroundServiceStopsSoonAfterLeavingIdle() {
        val hub = Fixtures.readyHub(app)
        val core = FakeCore().install(hub)
        hub.foreground = true
        hub.current.prepare()
        val conv = core.next("conv.open").conv
        core.state(conv) { it.copy(process = true, busy = true, title = "release-probe") }
        awaitCore { hub.current.busy }

        // 有对话在回答：叫起前台服务，系统随后把它起来
        val started = shadowOf(app).nextStartedService
        assertEquals(service, started.component)
        Robolectric.buildService(AgentService::class.java, started).create().startCommand(0, 1)

        // 答完、离开屏幕
        core.state(conv) { it.copy(busy = false) }
        awaitCore { !hub.current.busy }
        hub.foreground = false
        elapse(15_000)
        assertEquals(
            "离开屏幕 15 秒、没有对话在忙：前台服务停下",
            service,
            shadowOf(app).nextStoppedService?.component,
        )
        assertFalse("当前对话也放开了", hub.current.isProcessAlive)
        assertNull("没再叫起", shadowOf(app).nextStartedService)
    }
}
