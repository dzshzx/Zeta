package com.dzshzx.zeta.core.update

import com.dzshzx.zeta.core.hub.HubPrefs
import java.time.Instant
import java.time.LocalDateTime
import java.time.ZoneId
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** [AppUpdates] 依赖的纯 JVM 边界逻辑测试（[autoCheckPrefs]、[checkedToday]、状态与步骤模型）。 */
class AppUpdatesPureTest {
    private fun hubPrefs(
        autoCheck: Boolean,
        checkedAt: Long = 100L,
        notified: Int = 900,
    ) =
        HubPrefs(
            dark = null,
            autoLoadRemoteImages = false,
            autoUpdateCheck = autoCheck,
            updateCheckedAt = checkedAt,
            updateNotified = notified,
        )

    @Test
    fun autoCheckPrefsPrefersFreshOverSyncedAndRequiresAtLeastOne() {
        assertNull(autoCheckPrefs(fresh = null, synced = null))

        val syncedDisabled = AutoCheckPrefs(enabled = false, checkedAt = 50L, notified = 800)
        assertEquals(
            AutoCheckPrefs(enabled = true, checkedAt = 0L, notified = 0),
            autoCheckPrefs(
                fresh = hubPrefs(autoCheck = true, checkedAt = 0L, notified = 0),
                synced = syncedDisabled,
            ),
        )

        val syncedEnabled = AutoCheckPrefs(enabled = true, checkedAt = 123L, notified = 901)
        assertEquals(syncedEnabled, autoCheckPrefs(fresh = null, synced = syncedEnabled))
        assertEquals(
            AutoCheckPrefs(enabled = false, checkedAt = 999L, notified = 902),
            autoCheckPrefs(
                fresh = hubPrefs(autoCheck = false, checkedAt = 999L, notified = 902),
                synced = syncedEnabled,
            ),
        )
    }

    @Test
    fun checkedTodayHandlesZeroNegativeDstAndTimezoneBoundaries() {
        val shanghai = ZoneId.of("Asia/Shanghai")
        val utc = ZoneId.of("UTC")
        val newYork = ZoneId.of("America/New_York")

        val noonShanghai = LocalDateTime.parse("2026-11-19T12:00:00").atZone(shanghai).toInstant()
        assertFalse("0 时间戳表示从未检查", checkedToday(0L, noonShanghai, shanghai))
        assertFalse("负时间戳在现代日期下不算今天", checkedToday(-1L, noonShanghai, shanghai))

        // 当天零点整与 23:59:59.999 边界
        val startOfDay =
            LocalDateTime.parse("2026-11-19T00:00:00").atZone(shanghai).toInstant().toEpochMilli()
        val endOfDay =
            LocalDateTime.parse("2026-11-19T23:59:59.999")
                .atZone(shanghai)
                .toInstant()
                .toEpochMilli()
        assertTrue(checkedToday(startOfDay, noonShanghai, shanghai))
        assertTrue(checkedToday(endOfDay, Instant.ofEpochMilli(startOfDay), shanghai))
        assertFalse(
            checkedToday(
                endOfDay,
                LocalDateTime.parse("2026-11-20T00:00:00").atZone(shanghai).toInstant(),
                shanghai,
            ),
        )

        // 同一绝对时刻在上海与纽约处于不同日期
        val shanghaiMorning =
            LocalDateTime.parse("2026-11-19T08:00:00").atZone(shanghai).toInstant()
        assertFalse(
            "上海 08:00 在纽约是前一天 19:00，同在 UTC 也已进入 19 日 00:00",
            checkedToday(
                LocalDateTime.parse("2026-11-18T19:00:00")
                    .atZone(newYork)
                    .toInstant()
                    .toEpochMilli(),
                LocalDateTime.parse("2026-11-19T10:00:00").atZone(newYork).toInstant(),
                newYork,
            ),
        )
        assertTrue(
            "同一瞬间在 UTC 都属于 2026-11-19",
            checkedToday(
                shanghaiMorning.toEpochMilli(),
                LocalDateTime.parse("2026-11-19T23:00:00").atZone(utc).toInstant(),
                utc,
            ),
        )

        // 夏令时切换日（23 小时短日）照常按本地日历日判断
        val dstStart =
            LocalDateTime.parse("2026-03-08T00:30:00").atZone(newYork).toInstant().toEpochMilli()
        val afterJump = LocalDateTime.parse("2026-03-08T23:30:00").atZone(newYork).toInstant()
        assertTrue(checkedToday(dstStart, afterJump, newYork))
    }

    @Test
    fun stateAndStepModelsKeepExpectedDefaults() {
        val manifest =
            UpdateManifest(
                versionCode = 1000,
                versionName = "0.8.0",
                notes = "- 修复",
                apk = "Zeta-v0.8.0.apk",
                url = "https://example.com/Zeta-v0.8.0.apk",
                size = 1024L,
                sha256 = "a".repeat(64),
            )
        val available = UpdateState.Available(manifest)
        assertEquals(UpdateStep.Ready, available.step)
        assertTrue(UpdateStep.Failed("网络波动").retryable)
        assertFalse(UpdateStep.Failed("校验不通过", retryable = false).retryable)
        assertEquals(manifest.apk, manifest.apkPackage.file)
    }
}
