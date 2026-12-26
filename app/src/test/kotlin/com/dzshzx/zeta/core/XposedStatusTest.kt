package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class XposedStatusTest {
    private val release = AppVariant(AppVariant.RELEASE_PACKAGE)
    private val dev = AppVariant("${AppVariant.RELEASE_PACKAGE}.dev")

    @Test
    fun receiptKeysAreIsolatedPerVariant() {
        assertEquals("zeta_xposed_sys_zeta", XposedStatus.systemServerReceiptKey(release))
        assertEquals("zeta_xposed_sys_zeta-dev", XposedStatus.systemServerReceiptKey(dev))
        assertEquals("zeta_xposed_sysui_zeta", XposedStatus.systemUiReceiptKey(release))
        assertEquals("zeta_xposed_sysui_zeta-dev", XposedStatus.systemUiReceiptKey(dev))
    }

    @Test
    fun formatAndParseRoundTripAndRejectInvalidValues() {
        assertEquals(
            "12:3456:2",
            XposedStatus.formatReceipt(bootCount = 12, pid = 3456, xposedRev = 2),
        )
        assertEquals(
            XposedStatus.Receipt(bootCount = 12, pid = 3456, xposedRev = 2),
            XposedStatus.parseReceipt(" 12:3456:2\n"),
        )
        assertNull(XposedStatus.parseReceipt(null))
        assertNull(XposedStatus.parseReceipt(""))
        assertNull(XposedStatus.parseReceipt("null"))
        assertNull(XposedStatus.parseReceipt("12:3456"))
        assertNull(XposedStatus.parseReceipt("12:3456:2:9"))
        assertNull(XposedStatus.parseReceipt("-1:3456:2"))
        assertNull(XposedStatus.parseReceipt("12:0:2"))
        assertNull(XposedStatus.parseReceipt("12:3456:0"))
        assertNull(XposedStatus.parseReceipt("abc:3456:2"))
    }

    @Test
    fun evaluateStatusDetectsReadyVersionDriftProcessRestartAndNotLoaded() {
        // 缺失或非法回执 -> NotLoaded
        assertEquals(
            XposedStatus.State.NotLoaded,
            XposedStatus.evaluateStatus(rawReceipt = null, currentBootCount = 10, expectedRev = 2),
        )
        assertEquals(
            XposedStatus.State.NotLoaded,
            XposedStatus.evaluateStatus(
                rawReceipt = "broken",
                currentBootCount = 10,
                expectedRev = 2,
            ),
        )

        // bootCount、pid、xposedRev 全部匹配 -> Ready
        val receipt = XposedStatus.Receipt(bootCount = 10, pid = 4200, xposedRev = 2)
        assertEquals(
            XposedStatus.State.Ready(receipt),
            XposedStatus.evaluateStatus(
                rawReceipt = "10:4200:2",
                currentBootCount = 10,
                expectedRev = 2,
                currentPid = 4200,
            ),
        )
        // 未传入 currentPid（例如应用查 system_server 无法得知其 PID）时仅校 bootCount 与 rev
        assertEquals(
            XposedStatus.State.Ready(receipt),
            XposedStatus.evaluateStatus(
                rawReceipt = "10:4200:2",
                currentBootCount = 10,
                expectedRev = 2,
                currentPid = null,
            ),
        )

        // 修订号不一致 -> VersionDrift
        assertEquals(
            XposedStatus.State.VersionDrift(loadedRev = 1, expectedRev = 2),
            XposedStatus.evaluateStatus(
                rawReceipt = "10:4200:1",
                currentBootCount = 10,
                expectedRev = 2,
                currentPid = 4200,
            ),
        )

        // bootCount 不匹配 -> ProcessRestarted
        val staleBootReceipt = XposedStatus.Receipt(bootCount = 9, pid = 4200, xposedRev = 2)
        assertEquals(
            XposedStatus.State.ProcessRestarted(staleBootReceipt),
            XposedStatus.evaluateStatus(
                rawReceipt = "9:4200:2",
                currentBootCount = 10,
                expectedRev = 2,
                currentPid = 4200,
            ),
        )

        // SystemUI 进程重启（PID 变化）-> ProcessRestarted
        assertEquals(
            XposedStatus.State.ProcessRestarted(receipt),
            XposedStatus.evaluateStatus(
                rawReceipt = "10:4200:2",
                currentBootCount = 10,
                expectedRev = 2,
                currentPid = 5500,
            ),
        )
    }
}
