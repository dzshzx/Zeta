package com.dzshzx.zeta.phone

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class VirtualScreenStartupMonitorTest {
    @Test
    fun parsesStageMarksAndReadyDisplayId() {
        var now = 1_000L
        val monitor = VirtualScreen.StartupMonitor(t0 = 1_000L, nowMs = { now })

        now = 2_200L
        monitor.onLine("${VdHelper.STAGE}main(0ms)")
        now = 2_350L
        monitor.onLine("${VdHelper.STAGE}surface(150ms)")
        now = 3_100L
        monitor.onLine("${VdHelper.STAGE}display(900ms)")
        now = 3_420L
        monitor.onLine("${VdHelper.STAGE}configured(1220ms)")
        monitor.onLine("${VdHelper.READY}24")

        assertEquals(24, monitor.displayId)
        assertEquals(0L, monitor.ready.count)
        assertEquals(
            "main(0ms)@1200ms->surface(150ms)@1350ms->display(900ms)@2100ms->configured(1220ms)@2420ms",
            monitor.stageSummary(),
        )
    }

    @Test
    fun prefersExplicitHelperErrorOverGenericTimeoutMessage() {
        val monitor = VirtualScreen.StartupMonitor(t0 = 100L, nowMs = { 120L })
        monitor.onLine("some noise")
        monitor.onLine("${VdHelper.STAGE}surface(12ms)")
        monitor.onLine("${VdHelper.ERROR}display flags missing")

        val detail =
            monitor.errorDetail(suMs = 15L, totalMs = 500L, stagesText = monitor.stageSummary())
        assertEquals("display flags missing", detail)
    }

    @Test
    fun timeoutErrorIncludesTwentySecondLimitSuElapsedTotalAndStageSummary() {
        val beforeMain = VirtualScreen.StartupMonitor(t0 = 0L, nowMs = { 10L })
        val noMainDetail =
            beforeMain.errorDetail(
                suMs = 12L,
                totalMs = 20_005L,
                stagesText = beforeMain.stageSummary(),
            )
        assertEquals(20L, VirtualScreen.READY_TIMEOUT_SEC)
        assertTrue(noMainDetail, "20 秒内没有回应" in noMainDetail)
        assertTrue(noMainDetail, "起 su 用了 12 毫秒" in noMainDetail)
        assertTrue(noMainDetail, "共等 20005 毫秒" in noMainDetail)
        assertTrue(noMainDetail, "阶段：尚未进入 main" in noMainDetail)

        var now = 0L
        val midStage = VirtualScreen.StartupMonitor(t0 = 0L, nowMs = { now })
        now = 3_690L
        midStage.onLine("${VdHelper.STAGE}main(0ms)")
        now = 3_914L
        midStage.onLine("${VdHelper.STAGE}surface(224ms)")
        val midDetail =
            midStage.errorDetail(suMs = 4L, totalMs = 20_002L, stagesText = midStage.stageSummary())
        assertTrue(midDetail, "main(0ms)@3690ms->surface(224ms)@3914ms" in midDetail)
    }
}
