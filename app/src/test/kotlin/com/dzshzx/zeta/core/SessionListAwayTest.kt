package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.hub.FakeSessionBridge
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 界面退到后台、回到前台（[ConversationHub.foreground] 经 [SessionList.pause]、[SessionList.resume]）告诉中枢： 退到后台
 * setAway(true)，中枢断开会话列表订阅、设备那边的 zeta-helper serve 随之退出（hub 的 TestAwayEndsTheServeOnTheDevice）；
 * 回到前台 setAway(false) 重新订阅；本来就在前台时不再说。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class SessionListAwayTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun backgroundAndForegroundTellTheHub() {
        val hub = Fixtures.readyHub(app)
        val told = mutableListOf<Boolean>()
        hub.sessionList.attachHubBridge(
            object : FakeSessionBridge(hub.sessionList) {
                override fun setAway(away: Boolean) {
                    told += away
                }
            },
        )
        hub.foreground = true
        hub.foreground = true
        hub.foreground = false
        hub.foreground = true
        assertEquals(listOf(false, true, false), told)
    }
}
