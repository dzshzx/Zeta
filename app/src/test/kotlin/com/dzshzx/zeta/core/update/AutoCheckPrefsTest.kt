package com.dzshzx.zeta.core.update

import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.hub.HubPrefs
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** 自动检查更新用哪份偏好（[autoCheckPrefs]）：中枢读不到偏好时不按默认的「开」去查。 */
class AutoCheckPrefsTest {
    private fun hubPrefs(autoCheck: Boolean) =
        HubPrefs(
            dark = null,
            autoLoadRemoteImages = false,
            autoUpdateCheck = autoCheck,
            updateCheckedAt = 7L,
            updateNotified = 3,
            sessionSort = SessionSort.Replied,
        )

    @Test
    fun skipsWhenHubPrefsNeverArrived() {
        assertNull(autoCheckPrefs(fresh = null, synced = null))
    }

    @Test
    fun freshPrefsFromHubWin() {
        val synced = AutoCheckPrefs(enabled = true, checkedAt = 0L, notified = 0)
        assertEquals(
            AutoCheckPrefs(enabled = false, checkedAt = 7L, notified = 3),
            autoCheckPrefs(hubPrefs(autoCheck = false), synced),
        )
    }

    @Test
    fun fallsBackToPrefsSyncedEarlierThisRun() {
        val synced = AutoCheckPrefs(enabled = false, checkedAt = 1L, notified = 2)
        assertEquals(synced, autoCheckPrefs(fresh = null, synced = synced))
    }
}
