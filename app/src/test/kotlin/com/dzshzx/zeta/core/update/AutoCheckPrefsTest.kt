package com.dzshzx.zeta.core.update

import com.dzshzx.zeta.core.SessionSort
import com.dzshzx.zeta.core.hub.HubPrefs
import java.time.LocalDateTime
import java.time.ZoneId
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** 自动检查更新用哪份偏好（[autoCheckPrefs]）：中枢读不到偏好时不按默认的「开」去查。今天查过没有（[checkedToday]）按本地的日子算。 */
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

    private val shanghai = ZoneId.of("Asia/Shanghai")

    private fun at(local: String, zone: ZoneId = shanghai) =
        LocalDateTime.parse(local).atZone(zone).toInstant()

    @Test
    fun checkedTodayFollowsTheLocalDay() {
        val checked = at("2026-11-19T00:30").toEpochMilli()
        assertTrue(checkedToday(checked, at("2026-11-19T23:59"), shanghai))
        assertFalse("过了本地的零点就是新的一天", checkedToday(checked, at("2026-11-20T00:00"), shanghai))
        assertFalse(
            "上海的 0:30 在 UTC 还是前一天",
            checkedToday(checked, at("2026-11-19T12:00", ZoneId.of("UTC")), ZoneId.of("UTC")),
        )
        assertFalse("没查过（0）不算今天查过", checkedToday(0L, at("2026-11-19T12:00"), shanghai))
    }
}
