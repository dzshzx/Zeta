package com.dzshzx.zeta.core.update

import java.time.LocalDateTime
import java.time.ZoneId
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AutoCheckPrefsTest {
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
