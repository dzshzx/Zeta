package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 账号和额度各台设备各有一份：各台登录的可能是不同的账号，一台的额度、换账号不影响另一台。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class AccountsPerHostTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val remote = Fixtures.workstation.id

    private fun hub(): ConversationHub =
        Fixtures.readyHub(app).also { it.updateRemoteHosts(listOf(Fixtures.workstation)) }

    @Test
    fun eachHostKeepsItsOwnQuota() {
        val hub = hub()
        assertSame(hub.quota(remote), hub.quota(remote))
        assertNotSame(hub.quota(Backends.LOCAL), hub.quota(remote))
        assertNotSame(hub.accounts(Backends.LOCAL), hub.accounts(remote))
        hub.quota(Backends.LOCAL).received(QuotaView(plan = "Max"))
        hub.quota(remote).received(QuotaView(plan = "Team"))
        assertEquals("Max", hub.quota(Backends.LOCAL).view?.plan)
        assertEquals("Team", hub.quota(remote).view?.plan)
        // 不在本地存盘：重开应用后内存里没有额度，等中枢推送
        val reopened = hub()
        assertNull(reopened.quota(Backends.LOCAL).view)
        assertNull(reopened.quota(remote).view)
        // 一台换了账号，只清它的
        hub.quota(remote).forget()
        assertNull(hub.quota(remote).view)
        assertEquals("Max", hub.quota(Backends.LOCAL).view?.plan)
        // 中枢说不显示额度：内存里的也清掉
        hub.quota(Backends.LOCAL).received(null)
        assertNull(hub.quota(Backends.LOCAL).view)
    }
}
