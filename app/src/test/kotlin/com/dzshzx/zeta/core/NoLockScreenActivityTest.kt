package com.dzshzx.zeta.core

import com.dzshzx.zeta.sourcesMatching
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * HubHost 把「主屏上有已恢复的 Zeta 界面」当作已越过锁屏（见 HubHost.hasResumedMainActivity），前提是没有界面能在锁屏上显示。
 * 要加这样的界面，先改那里的判断再改这条测试。
 */
class NoLockScreenActivityTest {
    @Test
    fun manifestsDeclareNoLockScreenActivity() {
        val attr = Regex("""android:(showWhenLocked|turnScreenOn)\s*=\s*"true"""")
        assertEquals(
            emptyList<String>(),
            listOf("src/main/AndroidManifest.xml", "src/debug/AndroidManifest.xml").filter {
                attr.containsMatchIn(File(it).readText())
            },
        )
    }

    @Test
    fun codeNeverShowsActivityOverLockScreen() {
        assertEquals(
            emptyList<String>(),
            sourcesMatching(
                "src/main/kotlin",
                Regex(
                    """setShowWhenLocked\(|setTurnScreenOn\(|FLAG_SHOW_WHEN_LOCKED|FLAG_TURN_SCREEN_ON|FLAG_DISMISS_KEYGUARD""",
                ),
            ),
        )
    }
}
