package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.PrivilegedProcessLauncher
import com.dzshzx.zeta.core.ShizukuState
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class AccessibilityGuardTest {
    private val serviceClass = "com.dzshzx.zeta.phone.ZetaAccessibilityService"
    private val release = AppVariant(AppVariant.RELEASE_PACKAGE).component(serviceClass)
    private val dev = AppVariant(AppVariant.RELEASE_PACKAGE + ".dev").component(serviceClass)

    private val others =
        "com.example.passwords/com.example.passwords.autofill.AutofillAccessibilityService:" +
            "com.example.assistant/.agent.AssistantAccessibilityService:com.example.clicker/.service.ClickService"

    @Test
    fun componentNamesComeFromTheVariant() {
        assertEquals("com.dzshzx.zeta.dev/$serviceClass", dev)
        assertEquals("com.dzshzx.zeta/$serviceClass", release)
    }

    @Test
    fun appendKeepsEveryOtherServiceVerbatim() {
        val added = AccessibilityList.withAdded(others, dev)
        assertEquals("$others:$dev", added)
        assertTrue(AccessibilityList.lost(others, added).isEmpty())
        assertEquals(added, AccessibilityList.withAdded(added, dev))
        val withRelease = "$others:$release"
        assertFalse(AccessibilityList.contains(withRelease, dev))
        assertEquals("$withRelease:$dev", AccessibilityList.withAdded(withRelease, dev))
    }

    @Test
    fun emptyAndNullLists() {
        assertEquals(dev, AccessibilityList.withAdded(null, dev))
        assertEquals(dev, AccessibilityList.withAdded("null", dev))
        assertEquals(dev, AccessibilityList.withAdded("  ", dev))
        assertEquals("", AccessibilityList.normalize("null"))
        assertTrue(AccessibilityList.entries(null).isEmpty())
        assertEquals("a/b.C:$dev", AccessibilityList.withAdded("a/b.C:", dev))
    }

    @Test
    fun shortFormCountsAsTheSameComponent() {
        val short = "com.dzshzx.zeta/.phone.ZetaAccessibilityService"
        assertEquals(release, AccessibilityList.canonical(short))
        assertTrue(AccessibilityList.contains("$others:$short", release))
        assertEquals("$others:$short", AccessibilityList.withAdded("$others:$short", release))
        assertEquals(others, AccessibilityList.withRemoved("$others:$short", release))
        val devShort = "com.dzshzx.zeta.dev/.phone.ZetaAccessibilityService"
        assertFalse(AccessibilityList.contains(devShort, dev))
        assertEquals("$devShort:$dev", AccessibilityList.withAdded(devShort, dev))
    }

    @Test
    fun removeTakesOnlyThisPackagesEntry() {
        val list = "$others:$release:$dev"
        val removed = AccessibilityList.withRemoved(list, dev)
        assertEquals("$others:$release", removed)
        assertEquals(listOf(dev), AccessibilityList.lost(list, removed))
        assertTrue(AccessibilityList.lost(list, removed, except = dev).isEmpty())
        assertEquals(others, AccessibilityList.withRemoved(others, dev))
        assertEquals("", AccessibilityList.withRemoved(dev, dev))
    }

    @Test
    fun lostReportsMissingOthers() {
        val after = "com.example.assistant/.agent.AssistantAccessibilityService:$dev"
        assertEquals(
            listOf(
                "com.example.passwords/com.example.passwords.autofill.AutofillAccessibilityService",
                "com.example.clicker/.service.ClickService",
            ),
            AccessibilityList.lost(others, after),
        )
        assertTrue(
            AccessibilityList.lost(
                    "com.example.assistant/.agent.AssistantAccessibilityService",
                    "com.example.assistant/com.example.assistant.agent.AssistantAccessibilityService",
                )
                .isEmpty(),
        )
    }

    @Test
    fun policy() {
        val now = 1_000_000_000L
        fun decide(
            listed: Boolean = false,
            armed: Boolean = true,
            phoneTools: Boolean = true,
            autoRestore: Boolean = true,
            recent: List<Long> = emptyList(),
        ) = GuardPolicy.decide(listed, armed, phoneTools, autoRestore, recent, now)
        assertEquals(GuardAction.Restore, decide())
        assertEquals("开着就不用管", GuardAction.None, decide(listed = true))
        assertEquals("没开过、或在 Zeta 里关掉的不守", GuardAction.None, decide(armed = false))
        assertEquals("手机操作关着不守", GuardAction.None, decide(phoneTools = false))
        assertEquals(GuardAction.Report, decide(autoRestore = false))
        val window = GuardPolicy.WINDOW_MS
        val three = listOf(now - 1_000, now - 2_000, now - 3_000)
        assertEquals("短时间里加回太多次就不拉锯了", GuardAction.GiveUp, decide(recent = three))
        assertEquals(
            "早于窗口的不算",
            GuardAction.Restore,
            decide(recent = three.take(2) + (now - window)),
        )
    }

    @Test
    fun appendAndRemoveViaShizukuPreservePositionalArgsAndOtherServices() {
        try {
            val captured = ArrayList<List<String>>()
            var currentOnDevice = others
            PrivilegedProcessLauncher.configureForTest(
                hasRoot = { false },
                shizukuReady = { true },
                shizukuUid = { ShizukuState.SHELL_UID },
                onShizukuRun = { cmd, _, _ ->
                    captured += cmd.toList()
                    // 验证 Blocker-6：Shizuku 固定以 "" 占住 $1，业务参数位于 $2/$3/$4（argv[5..7]）
                    assertEquals(PrivilegedProcessLauncher.SHIZUKU_SHELL_BIN, cmd[0])
                    assertEquals("-c", cmd[1])
                    assertEquals(AccessibilityGuard.COMPARE_AND_SET, cmd[2])
                    assertEquals(PrivilegedProcessLauncher.SHIZUKU_ARGV0, cmd[3])
                    assertEquals("", cmd[4])
                    val expected = cmd[5]
                    val next = cmd[6]
                    if (currentOnDevice != expected) {
                        CommandResult(3, "changed:$currentOnDevice", "")
                    } else {
                        currentOnDevice = next
                        CommandResult(0, "ok\n", "")
                    }
                },
            )

            // 模拟读与写之间被第三方新增了另一无障碍服务，确认重试且零丢项
            val thirdParty = "com.third.party/.HelperService"
            currentOnDevice = "$others:$thirdParty"
            val added =
                AccessibilityGuard.appendWith(
                    service = dev,
                    readCurrent = { others },
                    runCompareAndSet = { expected, next ->
                        val backend = PrivilegedProcessLauncher.activeBackend()
                        backend to
                            PrivilegedProcessLauncher.runPositionalScript(
                                AccessibilityGuard.COMPARE_AND_SET,
                                expected,
                                next,
                                "1",
                            )
                    },
                    onAlreadyListed = { AccessibilityGuard.AppendResult.Present },
                    onWritten = { _, retries, backend ->
                        AccessibilityGuard.AppendResult.Added(retries, backend)
                    },
                )

            assertEquals(
                AccessibilityGuard.AppendResult.Added(
                    retries = 1,
                    backend = PrivilegedProcessLauncher.Backend.SHIZUKU,
                ),
                added,
            )
            assertEquals("$others:$thirdParty:$dev", currentOnDevice)
            assertTrue(AccessibilityList.lost("$others:$thirdParty", currentOnDevice).isEmpty())
            assertEquals("1", captured.last()[7])

            // 通过 Shizuku 移除本包服务时 $4="0" 且他项原样保留
            val removed =
                AccessibilityGuard.removeWith(
                    service = dev,
                    readCurrent = { currentOnDevice },
                    runCompareAndSet = { expected, next ->
                        PrivilegedProcessLauncher.runPositionalScript(
                            AccessibilityGuard.COMPARE_AND_SET,
                            expected,
                            next,
                            "0",
                        )
                    },
                )
            assertEquals(true, removed)
            assertEquals("$others:$thirdParty", currentOnDevice)
            assertEquals("0", captured.last()[7])
        } finally {
            PrivilegedProcessLauncher.resetForTest()
        }
    }

    @Test
    fun appendReturnsNoRootWhenNoPrivilegedBackendAvailable() {
        var calls = 0
        val result =
            AccessibilityGuard.appendWith(
                service = dev,
                readCurrent = { others },
                runCompareAndSet = { _, _ ->
                    calls++
                    PrivilegedProcessLauncher.Backend.NONE to null
                },
                onAlreadyListed = { AccessibilityGuard.AppendResult.Present },
                onWritten = { _, retries, backend ->
                    AccessibilityGuard.AppendResult.Added(retries, backend)
                },
            )
        assertEquals(AccessibilityGuard.AppendResult.NoRoot, result)
        assertEquals(1, calls)
    }

    @Test
    fun enableWithPerformsZombieRebindWhenListedButDisconnected() {
        val events = ArrayList<String>()
        val ok =
            AccessibilityGuard.enableWith(
                why = "要用手机工具",
                isConnected = { false },
                isListed = { true },
                remove = { reason -> events += "remove:$reason" },
                append = { reason ->
                    events += "append:$reason"
                    AccessibilityGuard.AppendResult.Added(0)
                },
                awaitConnected = {
                    events += "await"
                    true
                },
            )
        assertTrue(ok)
        assertEquals(listOf("remove:僵尸重绑", "append:要用手机工具", "await"), events)
    }

    @Test
    fun enableWithReturnsImmediatelyWhenListedAndConnected() {
        val events = ArrayList<String>()
        val ok =
            AccessibilityGuard.enableWith(
                why = "要用手机工具",
                isConnected = { true },
                isListed = { true },
                remove = { events += "remove:$it" },
                append = {
                    events += "append:$it"
                    AccessibilityGuard.AppendResult.Present
                },
                awaitConnected = {
                    events += "await"
                    true
                },
            )
        assertTrue(ok)
        assertTrue("已连接时不应重复摘挂", events.isEmpty())
    }

    @Test
    fun enableWithAppendsDirectlyWhenNotListed() {
        val events = ArrayList<String>()
        val ok =
            AccessibilityGuard.enableWith(
                why = "要用手机工具",
                isConnected = { false },
                isListed = { false },
                remove = { events += "remove:$it" },
                append = { reason ->
                    events += "append:$reason"
                    AccessibilityGuard.AppendResult.Added(0)
                },
                awaitConnected = {
                    events += "await"
                    false
                },
            )
        assertFalse(ok)
        assertEquals(listOf("append:要用手机工具", "await"), events)
    }

    @Test
    fun enableWithShortCircuitsWhenAppendReturnsNoRootOrFailed() {
        for (failure in
            listOf(
                AccessibilityGuard.AppendResult.NoRoot,
                AccessibilityGuard.AppendResult.Failed("permission denied"),
            )) {
            val events = ArrayList<String>()
            val ok =
                AccessibilityGuard.enableWith(
                    why = "要用手机工具",
                    isConnected = { false },
                    isListed = { false },
                    remove = { events += "remove:$it" },
                    append = { reason ->
                        events += "append:$reason"
                        failure
                    },
                    awaitConnected = {
                        events += "await"
                        true
                    },
                )
            assertFalse(ok)
            assertEquals(listOf("append:要用手机工具"), events)
        }
    }

    @Test
    fun enableReturnsPromptlyWithoutWaitingWhenNoPrivilegedBackendIsAvailable() {
        val startMs = System.nanoTime() / 1_000_000L
        val ok = AccessibilityGuard.enable(testContext())
        val elapsedMs = System.nanoTime() / 1_000_000L - startMs
        assertFalse(ok)
        assertTrue("无特权后端 append 返回 NoRoot 时不得空等 5 秒连接轮询，实际耗时 ${elapsedMs}ms", elapsedMs < 500L)
    }
}
