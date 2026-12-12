package com.dzshzx.zeta.core

import com.dzshzx.zeta.sourcesMatching
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Test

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
