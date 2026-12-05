package com.dzshzx.zeta.ui.settings

import com.dzshzx.zeta.i18n.UiLanguage
import java.time.LocalDate
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 选日期对话框的范围与改年月时的落点，以及日期行的写法。 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class ScheduleDatesTest {
    private val today = LocalDate.of(2026, 12, 5)
    private val window = DateWindow(today)

    @Test
    fun pastInitialDateClampsToToday() {
        assertEquals(today, window.clamp(LocalDate.of(2026, 11, 20)))
        assertEquals(LocalDate.of(2031, 12, 5), window.last)
    }

    @Test
    fun changingYearOrMonthKeepsTheDateInRange() {
        assertEquals(LocalDate.of(2027, 2, 28), window.move(LocalDate.of(2027, 1, 31), 2027, 2))
        assertEquals(today, window.move(LocalDate.of(2031, 12, 5), 2026, 12))
        assertEquals(LocalDate.of(2031, 12, 5), window.move(LocalDate.of(2026, 12, 31), 2031, 12))
    }

    @Test
    fun wheelRangesFollowTheWindowEdges() {
        assertEquals(12..12, window.months(2026))
        assertEquals(1..12, window.months(2028))
        assertEquals(1..12, window.months(2031))
        assertEquals(5..31, window.days(2026, 12))
        assertEquals(1..5, window.days(2031, 12))
        assertEquals(1..29, window.days(2028, 2))
    }

    @Test
    fun leapDayWindowEndsOnTheLastDayOfFebruary() {
        val leap = DateWindow(LocalDate.of(2028, 2, 29))
        assertEquals(LocalDate.of(2033, 2, 28), leap.last)
        assertEquals(1..2, leap.months(2033))
        assertEquals(1..28, leap.days(2033, 2))
    }

    @Test
    fun dateTextMarksTodayAndTomorrow() {
        // 日期格式和星期名跟界面语言走，这里显式按简体中文取字，不依赖测试进程默认的语言
        UiLanguage.within(UiLanguage.SOURCE) {
            assertEquals("今天 · 12月5日 周六", scheduleDateText(today, today))
            assertEquals("明天 · 12月6日 周日", scheduleDateText(today.plusDays(1), today))
            assertEquals("2027年1月4日 周一", scheduleDateText(LocalDate.of(2027, 1, 4), today))
        }
    }
}
