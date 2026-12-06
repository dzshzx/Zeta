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

    private fun store(): AccountsStore {
        val deviceSettings =
            DeviceSettingsStore(settings = Settings.of(app), isLocalDebianReady = { true }).also {
                it.updateRemoteHosts(listOf(Fixtures.workstation))
            }
        return AccountsStore(deviceSettings = deviceSettings, bridgeProvider = { null })
    }

    @Test
    fun eachHostKeepsItsOwnQuota() {
        val accounts = store()
        assertSame(accounts.quota(remote), accounts.quota(remote))
        assertNotSame(accounts.quota(Backends.LOCAL), accounts.quota(remote))
        assertNotSame(accounts.accounts(Backends.LOCAL), accounts.accounts(remote))
        accounts.quota(Backends.LOCAL).received(QuotaView(plan = "Max"))
        accounts.quota(remote).received(QuotaView(plan = "Team"))
        assertEquals("Max", accounts.quota(Backends.LOCAL).view?.plan)
        assertEquals("Team", accounts.quota(remote).view?.plan)
        // 不在本地存盘：重开应用后内存里没有额度，等中枢推送
        val reopened = store()
        assertNull(reopened.quota(Backends.LOCAL).view)
        assertNull(reopened.quota(remote).view)
        // 一台换了账号，只清它的
        accounts.quota(remote).forget()
        assertNull(accounts.quota(remote).view)
        assertEquals("Max", accounts.quota(Backends.LOCAL).view?.plan)
        // 中枢说不显示额度：内存里的也清掉
        accounts.quota(Backends.LOCAL).received(null)
        assertNull(accounts.quota(Backends.LOCAL).view)
    }
}
