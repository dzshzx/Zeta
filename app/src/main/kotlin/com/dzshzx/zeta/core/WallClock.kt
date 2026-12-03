package com.dzshzx.zeta.core

import java.time.Instant
import java.time.LocalDate
import java.time.LocalDateTime
import java.time.ZoneId

/**
 * 界面上显示、和显示的时间比较用的“现在”：几点、今天是哪天、已用多久，以及诊断日志记下的时刻。 日期按系统当前的时区换算。
 *
 * [source] 平时就是系统时钟；截图测试把它换成一个固定时刻，同样的代码每次画出同样的图。 等超时、限频这类要真实流逝的计时不走这里。
 */
object WallClock {
    @Volatile var source: () -> Long = System::currentTimeMillis

    /** 现在，Unix 毫秒。 */
    fun millis(): Long = source()

    fun instant(): Instant = Instant.ofEpochMilli(millis())

    /** [zone] 时区里今天的日期。 */
    fun today(zone: ZoneId = ZoneId.systemDefault()): LocalDate =
        LocalDate.ofInstant(instant(), zone)

    /** 系统时区里现在的日期和钟点。 */
    fun localNow(): LocalDateTime = LocalDateTime.ofInstant(instant(), ZoneId.systemDefault())
}
