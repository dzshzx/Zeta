package com.dzshzx.zeta.core.voice

import android.content.Context
import android.content.SharedPreferences
import com.dzshzx.zeta.core.WallClock
import java.time.Instant
import java.time.ZoneId

/** 云端识别的用量：当天录了多少秒、开了几场，和连续失败的次数。到了上限或接连失败时改用系统识别，免得一直花钱或一直报错。 */
class SpeechUsage(
    private val prefs: SharedPreferences,
    private val now: () -> Long = WallClock::millis,
) {
    private fun today(): String =
        Instant.ofEpochMilli(now()).atZone(ZoneId.systemDefault()).toLocalDate().toString()

    private fun todays(key: String): Int =
        if (prefs.getString(DAY, null) == today()) prefs.getInt(key, 0) else 0

    val secondsToday: Int
        get() = todays(SECONDS)

    /** 接连失败太多，先歇着。 */
    val resting: Boolean
        get() =
            prefs.getInt(FAILURES, 0) >= MAX_FAILURES &&
                now() - prefs.getLong(FAILED_AT, 0) in 0 until REST_MS

    /** 今天还能录多少秒，0 表示用完了。 */
    fun secondsLeft(dailyMinutes: Int): Int =
        if (todays(SESSIONS) >= MAX_SESSIONS) 0
        else (dailyMinutes * 60 - secondsToday).coerceAtLeast(0)

    /** 开了一场。开的时候就记，中途出错、取消的也算次数。 */
    fun started() = bump(sessions = 1, seconds = 0)

    fun used(seconds: Int) = bump(sessions = 0, seconds = seconds)

    private fun bump(sessions: Int, seconds: Int) {
        prefs
            .edit()
            .putInt(SESSIONS, todays(SESSIONS) + sessions)
            .putInt(SECONDS, todays(SECONDS) + seconds)
            .putString(DAY, today())
            .apply()
    }

    fun succeeded() {
        if (prefs.contains(FAILURES)) prefs.edit().remove(FAILURES).remove(FAILED_AT).apply()
    }

    fun failed() {
        val count = if (resting) MAX_FAILURES else prefs.getInt(FAILURES, 0) % MAX_FAILURES + 1
        prefs.edit().putInt(FAILURES, count).putLong(FAILED_AT, now()).apply()
    }

    companion object {
        fun of(context: Context) =
            SpeechUsage(
                context.applicationContext.getSharedPreferences(
                    "voice_usage",
                    Context.MODE_PRIVATE,
                ),
            )

        /** 一天最多开几场。 */
        const val MAX_SESSIONS = 300

        /** 接连失败几次后歇着，歇多久。 */
        const val MAX_FAILURES = 3
        const val REST_MS = 10 * 60_000L

        private const val DAY = "day"
        private const val SECONDS = "seconds"
        private const val SESSIONS = "sessions"
        private const val FAILURES = "failures"
        private const val FAILED_AT = "failedAt"
    }
}
