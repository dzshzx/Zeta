package com.dzshzx.zeta.ui.settings

import com.dzshzx.zeta.core.ShizukuState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Test

class DiagnosticsShizukuTest {
    @After
    fun restoreLanguage() {
        UiLanguage.current = UiLanguage.SOURCE
    }

    @Test
    fun shizukuStatusValueFormatsAllStatesInSourceAndEnglish() {
        assertEquals(
            Strings.settingsPermShizukuNotInstalled(),
            Diagnostics.shizukuStatusValue(ShizukuState.NotInstalled),
        )
        assertEquals(
            Strings.settingsPermShizukuStopped(),
            Diagnostics.shizukuStatusValue(ShizukuState.Stopped),
        )
        assertEquals(
            Strings.diagEnvRootDenied(),
            Diagnostics.shizukuStatusValue(ShizukuState.Unauthorized(version = 0)),
        )
        assertEquals(
            "未授权（v13）",
            Diagnostics.shizukuStatusValue(ShizukuState.Unauthorized(version = 13)),
        )
        assertEquals(
            "已就绪 · v13 · UID 2000",
            Diagnostics.shizukuStatusValue(
                ShizukuState.Ready(version = 13, uid = ShizukuState.SHELL_UID),
            ),
        )
        assertEquals(
            "已就绪 · UID 0",
            Diagnostics.shizukuStatusValue(
                ShizukuState.Ready(version = 0, uid = ShizukuState.ROOT_UID),
            ),
        )

        assertEquals(
            "已就绪（UID 2000）",
            Strings.settingsPermShizukuReadyValue(ShizukuState.SHELL_UID.toString()),
        )

        UiLanguage.current = UiLanguage.ENGLISH
        assertEquals(
            "Not granted (v13)",
            Diagnostics.shizukuStatusValue(ShizukuState.Unauthorized(version = 13)),
        )
        assertEquals(
            "Ready · v13 · UID 2000",
            Diagnostics.shizukuStatusValue(
                ShizukuState.Ready(version = 13, uid = ShizukuState.SHELL_UID),
            ),
        )
        assertEquals(
            "Ready · UID 0",
            Diagnostics.shizukuStatusValue(
                ShizukuState.Ready(version = 0, uid = ShizukuState.ROOT_UID),
            ),
        )
        assertEquals(
            "Ready (UID 2000)",
            Strings.settingsPermShizukuReadyValue(ShizukuState.SHELL_UID.toString()),
        )
    }
}
