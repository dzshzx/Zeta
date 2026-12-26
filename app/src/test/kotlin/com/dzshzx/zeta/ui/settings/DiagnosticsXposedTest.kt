package com.dzshzx.zeta.ui.settings

import com.dzshzx.zeta.core.XposedStatus
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Test

class DiagnosticsXposedTest {
    @After
    fun restoreLanguage() {
        UiLanguage.current = UiLanguage.SOURCE
    }

    @Test
    fun lsposedStatusTextCoversAllStatesInChineseAndEnglish() {
        val receipt = XposedStatus.Receipt(bootCount = 10, pid = 1234, xposedRev = 2)
        val ready = XposedStatus.State.Ready(receipt)
        val drift = XposedStatus.State.VersionDrift(loadedRev = 1, expectedRev = 2)
        val restarted = XposedStatus.State.ProcessRestarted(receipt)
        val notLoaded = XposedStatus.State.NotLoaded

        assertEquals(Strings.diagEnvLsposedReady(), Diagnostics.lsposedStatusText(ready, ready))
        assertEquals(Strings.diagEnvLsposedDrift(), Diagnostics.lsposedStatusText(drift, ready))
        assertEquals(Strings.diagEnvLsposedDrift(), Diagnostics.lsposedStatusText(ready, drift))
        assertEquals(
            Strings.diagEnvLsposedSysUiRestarted(),
            Diagnostics.lsposedStatusText(ready, restarted),
        )
        assertEquals(
            Strings.diagEnvLsposedSysRestarted(),
            Diagnostics.lsposedStatusText(restarted, ready),
        )
        assertEquals(
            Strings.diagEnvLsposedNotLoaded(),
            Diagnostics.lsposedStatusText(notLoaded, notLoaded),
        )
        assertEquals(
            Strings.diagEnvLsposedMixed(
                Strings.diagEnvLsposedReady(),
                Strings.diagEnvLsposedNotLoaded(),
            ),
            Diagnostics.lsposedStatusText(ready, notLoaded),
        )

        UiLanguage.current = UiLanguage.ENGLISH
        assertEquals("OK", Diagnostics.lsposedStatusText(ready, ready))
        assertEquals("Version drift, reboot required", Diagnostics.lsposedStatusText(drift, ready))
        assertEquals(
            "SystemUI restarted, reboot to restore Super Island",
            Diagnostics.lsposedStatusText(ready, restarted),
        )
        assertEquals("Not loaded", Diagnostics.lsposedStatusText(notLoaded, notLoaded))
    }
}
