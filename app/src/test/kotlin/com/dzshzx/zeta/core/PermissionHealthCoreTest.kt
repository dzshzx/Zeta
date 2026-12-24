package com.dzshzx.zeta.core

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class PermissionHealthCoreTest {
    private val allGood =
        PermissionSnapshot(
            accessibilityListed = true,
            accessibilityConnected = true,
            ignoringBatteryOptimizations = true,
            backgroundRestricted = false,
            notificationsGranted = true,
            blockedChannels = emptyList(),
            notificationHistory = true,
            backgroundStart = true,
            exactAlarms = true,
            autoStart = true,
            notificationListener = true,
            health = true,
        )

    private val readyInput =
        PermissionEvalInput(
            hasRoot = true,
            phoneTools = true,
            hasEnabledSchedules = false,
            hasEnabledNotifyRules = false,
        )

    @Test
    fun allTenPermissionsReadyInCanonicalOrder() {
        val checks = PermissionHealthCore.evaluate(allGood, readyInput)
        assertEquals(
            listOf(
                PermissionId.Root,
                PermissionId.Accessibility,
                PermissionId.Battery,
                PermissionId.BackgroundStart,
                PermissionId.Notifications,
                PermissionId.NotificationHistory,
                PermissionId.Health,
                PermissionId.ExactAlarm,
                PermissionId.AutoStart,
                PermissionId.NotificationListener,
            ),
            checks.map { it.id },
        )
        assertTrue(checks.all { it.status == PermissionStatus.Ready && !it.rootFixable })
    }

    @Test
    fun checkingSnapshotMarksEveryItemCheckingAndOmitsAutoStart() {
        val checks =
            PermissionHealthCore.evaluate(
                snapshot = null,
                input = readyInput.copy(hasRoot = null),
            )
        assertFalse(checks.any { it.id == PermissionId.AutoStart })
        assertEquals(9, checks.size)
        assertTrue(checks.all { it.status == PermissionStatus.Checking && !it.rootFixable })
    }

    @Test
    fun optionalPlatformItemsAreOmittedWhenUnavailable() {
        val snapshot = allGood.copy(backgroundStart = null, autoStart = null, health = null)
        val ids = PermissionHealthCore.evaluate(snapshot, readyInput).map { it.id }.toSet()
        assertFalse(PermissionId.BackgroundStart in ids)
        assertFalse(PermissionId.AutoStart in ids)
        assertFalse(PermissionId.Health in ids)
    }

    @Test
    fun accessibilityAndBatteryBranchesRespectRootAndPhoneTools() {
        val listedOnly = allGood.copy(accessibilityConnected = false, accessibilityListed = true)
        val reconnect =
            PermissionHealthCore.evaluate(listedOnly, readyInput).first {
                it.id == PermissionId.Accessibility
            }
        assertEquals(PermissionStatus.Attention, reconnect.status)
        assertTrue(reconnect.rootFixable)

        val phoneOff =
            PermissionHealthCore.evaluate(listedOnly, readyInput.copy(phoneTools = false)).first {
                it.id == PermissionId.Accessibility
            }
        assertEquals(PermissionStatus.Idle, phoneOff.status)
        assertFalse(phoneOff.rootFixable)

        val noRootOff =
            PermissionHealthCore.evaluate(
                    allGood.copy(accessibilityConnected = false, accessibilityListed = false),
                    readyInput.copy(hasRoot = false),
                )
                .first { it.id == PermissionId.Accessibility }
        assertEquals(PermissionStatus.Missing, noRootOff.status)
        assertFalse(noRootOff.rootFixable)

        val restricted =
            PermissionHealthCore.evaluate(allGood.copy(backgroundRestricted = true), readyInput)
                .first { it.id == PermissionId.Battery }
        assertEquals(PermissionStatus.Attention, restricted.status)
        assertTrue(restricted.rootFixable)
    }

    @Test
    fun scheduleAndNotifyListenerUpgradeFromIdleToMissingWhenEnabled() {
        val lacking =
            allGood.copy(exactAlarms = false, autoStart = false, notificationListener = false)
        val idle = PermissionHealthCore.evaluate(lacking, readyInput).associateBy { it.id }
        assertEquals(PermissionStatus.Idle, idle.getValue(PermissionId.ExactAlarm).status)
        assertEquals(PermissionStatus.Idle, idle.getValue(PermissionId.AutoStart).status)
        assertEquals(PermissionStatus.Idle, idle.getValue(PermissionId.NotificationListener).status)
        assertFalse(idle.getValue(PermissionId.NotificationListener).rootFixable)

        val needed =
            PermissionHealthCore.evaluate(
                    lacking,
                    readyInput.copy(hasEnabledSchedules = true, hasEnabledNotifyRules = true),
                )
                .associateBy { it.id }
        assertEquals(PermissionStatus.Missing, needed.getValue(PermissionId.ExactAlarm).status)
        assertEquals(PermissionStatus.Missing, needed.getValue(PermissionId.AutoStart).status)
        assertEquals(
            PermissionStatus.Missing,
            needed.getValue(PermissionId.NotificationListener).status,
        )
        assertTrue(needed.getValue(PermissionId.NotificationListener).rootFixable)
    }

    @Test
    fun fixScriptMatrixCoversAllNineFixablePermissionsAndExcludesRoot() {
        assertNull(PermissionHealthCore.fixScript(PermissionId.Root, "com.dzshzx.zeta", "0"))

        val fixable = PermissionId.entries - setOf(PermissionId.Root)
        assertEquals(9, fixable.size)
        for (id in fixable) {
            val spec = PermissionHealthCore.fixScript(id, "com.dzshzx.zeta", "0")
            assertNotNull("应为 $id 提供 root 修复脚本", spec)
            assertTrue("脚本不应为空：$id", spec!!.script.isNotBlank())
            assertTrue("参数列表不应为空：$id", spec.args.isNotEmpty())
        }
        val autoStart =
            PermissionHealthCore.fixScript(PermissionId.AutoStart, "com.dzshzx.zeta", "0")!!
        assertTrue(autoStart.script.contains(PermissionHealthCore.MIUI_AUTO_START.toString()))
        assertEquals(listOf("com.dzshzx.zeta", "0"), autoStart.args)
    }

    @Test
    fun microphonePermissionAndRecordAudioManifestDeclarationAreRemoved() {
        assertFalse(PermissionId.entries.any { it.name == "Microphone" })
        val manifest = File("src/main/AndroidManifest.xml").readText()
        assertFalse("Manifest 不得再声明 RECORD_AUDIO", "RECORD_AUDIO" in manifest)
    }

    @Test
    fun shizukuReadyUnlocksSixFixablePermissionsAndKeepsRootOnlyRestricted() {
        val shizukuReady = ShizukuState.Ready(version = 13, uid = ShizukuState.SHELL_UID)
        val allMissing =
            PermissionSnapshot(
                accessibilityListed = false,
                accessibilityConnected = false,
                ignoringBatteryOptimizations = false,
                backgroundRestricted = true,
                notificationsGranted = false,
                blockedChannels = emptyList(),
                notificationHistory = false,
                backgroundStart = false,
                exactAlarms = false,
                autoStart = false,
                notificationListener = false,
                health = false,
                shizuku = shizukuReady,
            )
        val noRootInput =
            PermissionEvalInput(
                hasRoot = false,
                phoneTools = true,
                hasEnabledSchedules = true,
                hasEnabledNotifyRules = true,
            )
        val byId = PermissionHealthCore.evaluate(allMissing, noRootInput).associateBy { it.id }

        for (id in PermissionHealthCore.SHIZUKU_FIXABLE_PERMISSIONS) {
            assertTrue("Shizuku Ready 应开放 $id 一键修复", byId.getValue(id).rootFixable)
        }
        assertEquals(PermissionStatus.Idle, byId.getValue(PermissionId.Accessibility).status)
        assertEquals(
            PermissionDetail.AccessibilityAutoRoot,
            byId.getValue(PermissionId.Accessibility).detail,
        )

        for (id in
            listOf(
                PermissionId.Root,
                PermissionId.BackgroundStart,
                PermissionId.AutoStart,
                PermissionId.NotificationListener,
            )) {
            assertFalse("Shizuku uid=2000 不应开放 $id 一键修复", byId.getValue(id).rootFixable)
        }

        // 无障碍已列出但未连接时同样可经 Shizuku 重连
        val listedOnly = allMissing.copy(accessibilityListed = true)
        val reconnect =
            PermissionHealthCore.evaluate(listedOnly, noRootInput).first {
                it.id == PermissionId.Accessibility
            }
        assertEquals(PermissionStatus.Attention, reconnect.status)
        assertTrue(reconnect.rootFixable)

        // Shizuku 未授权时全部不可一键修复
        val unauthorized = allMissing.copy(shizuku = ShizukuState.Unauthorized(version = 13))
        val unauthChecks = PermissionHealthCore.evaluate(unauthorized, noRootInput)
        assertTrue(unauthChecks.none { it.rootFixable })

        // 有 Root 时始终优先 Root，全部 9 项可一键修复
        val rootChecks =
            PermissionHealthCore.evaluate(allMissing, noRootInput.copy(hasRoot = true))
                .associateBy { it.id }
        for (id in PermissionId.entries - PermissionId.Root) {
            assertTrue("Root 下 $id 应可一键修复", rootChecks.getValue(id).rootFixable)
        }
    }

    @Test
    fun runFixScriptRoutesThroughPrivilegedProcessLauncherWithAlignedArgs() {
        try {
            val shizukuCmds = ArrayList<List<String>>()
            var rootCalls = 0
            PrivilegedProcessLauncher.configureForTest(
                hasRoot = { false },
                shizukuReady = { true },
                shizukuUid = { ShizukuState.SHELL_UID },
                onRootRun = { _, _, _ ->
                    rootCalls++
                    CommandResult(0, "", "")
                },
                onShizukuRun = { cmd, _, _ ->
                    shizukuCmds += cmd.toList()
                    CommandResult(0, "", "")
                },
            )

            for (id in PermissionHealthCore.SHIZUKU_FIXABLE_PERMISSIONS) {
                val res = PermissionHealthCore.runFixScript(id, "com.dzshzx.zeta", "0")
                assertNotNull("Shizuku 应允许执行 $id 修复脚本", res)
                val cmd = shizukuCmds.last()
                assertEquals(PrivilegedProcessLauncher.SHIZUKU_SHELL_BIN, cmd[0])
                assertEquals("-c", cmd[1])
                assertEquals(PrivilegedProcessLauncher.SHIZUKU_ARGV0, cmd[3])
                assertEquals("Shizuku 必须保留 \$1=\"\" 占位对齐 \$2/\$3/\$4", "", cmd[4])
                val expectedSpec = PermissionHealthCore.fixScript(id, "com.dzshzx.zeta", "0")!!
                assertEquals(expectedSpec.script, cmd[2])
                assertEquals(expectedSpec.args, cmd.drop(5))
            }
            assertEquals(0, rootCalls)

            val beforeBlocked = shizukuCmds.size
            for (blocked in
                listOf(
                    PermissionId.Root,
                    PermissionId.BackgroundStart,
                    PermissionId.AutoStart,
                    PermissionId.NotificationListener,
                )) {
                assertNull(
                    "Shizuku 模式下不得执行 $blocked 修复脚本",
                    PermissionHealthCore.runFixScript(blocked, "com.dzshzx.zeta", "0"),
                )
            }
            assertEquals(beforeBlocked, shizukuCmds.size)

            // Root 始终优先：同时具备 Root 与 Shizuku 时仅走 Root
            var shizukuAfterRoot = 0
            val rootScripts = ArrayList<String>()
            PrivilegedProcessLauncher.configureForTest(
                hasRoot = { true },
                shizukuReady = { true },
                shizukuUid = { ShizukuState.SHELL_UID },
                onRootRun = { script, _, _ ->
                    rootScripts += script
                    CommandResult(0, "", "")
                },
                onShizukuRun = { _, _, _ ->
                    shizukuAfterRoot++
                    CommandResult(0, "", "")
                },
            )
            for (id in PermissionId.entries - PermissionId.Root) {
                assertNotNull(PermissionHealthCore.runFixScript(id, "com.dzshzx.zeta", "0"))
            }
            assertEquals(9, rootScripts.size)
            assertEquals(0, shizukuAfterRoot)
        } finally {
            PrivilegedProcessLauncher.resetForTest()
        }
    }

    @Test
    fun hyperOsAdbInputHintAndPropParsingCoverAllEdges() {
        assertEquals(true, PermissionHealthCore.parseAdbInputProp("1"))
        assertEquals(true, PermissionHealthCore.parseAdbInputProp(" true "))
        assertEquals(false, PermissionHealthCore.parseAdbInputProp("0"))
        assertEquals(false, PermissionHealthCore.parseAdbInputProp("FALSE"))
        assertNull(PermissionHealthCore.parseAdbInputProp(""))
        assertNull(PermissionHealthCore.parseAdbInputProp(null))

        val shizukuShell = ShizukuState.Ready(version = 13, uid = ShizukuState.SHELL_UID)
        val shizukuRoot = ShizukuState.Ready(version = 13, uid = ShizukuState.ROOT_UID)

        assertTrue(
            "HyperOS + 无 Root + Shizuku(2000) + adbinput=0 必须提示检查 USB 调试（安全设置）",
            PermissionHealthCore.needsHyperOsAdbInputHint(
                hasRoot = false,
                shizuku = shizukuShell,
                isHyperOsOrMiui = true,
                adbInputEnabled = false,
            ),
        )
        assertTrue(
            "HyperOS + 无 Root + Shizuku(2000) + 属性未设置(null) 也应提示",
            PermissionHealthCore.needsHyperOsAdbInputHint(
                hasRoot = false,
                shizuku = shizukuShell,
                isHyperOsOrMiui = true,
                adbInputEnabled = null,
            ),
        )
        assertFalse(
            "adbinput 已开启时不再提示",
            PermissionHealthCore.needsHyperOsAdbInputHint(
                hasRoot = false,
                shizuku = shizukuShell,
                isHyperOsOrMiui = true,
                adbInputEnabled = true,
            ),
        )
        assertFalse(
            "Root 模式主守护为 uid=1000，不受 adbinput 限制，不应提示",
            PermissionHealthCore.needsHyperOsAdbInputHint(
                hasRoot = true,
                shizuku = shizukuShell,
                isHyperOsOrMiui = true,
                adbInputEnabled = false,
            ),
        )
        assertFalse(
            "非 HyperOS 设备不应提示",
            PermissionHealthCore.needsHyperOsAdbInputHint(
                hasRoot = false,
                shizuku = shizukuShell,
                isHyperOsOrMiui = false,
                adbInputEnabled = false,
            ),
        )
        assertFalse(
            "Shizuku 以 uid=0 运行时不受 adbinput 限制，不应提示",
            PermissionHealthCore.needsHyperOsAdbInputHint(
                hasRoot = false,
                shizuku = shizukuRoot,
                isHyperOsOrMiui = true,
                adbInputEnabled = false,
            ),
        )
        assertFalse(
            "Shizuku 未授权时不应提示",
            PermissionHealthCore.needsHyperOsAdbInputHint(
                hasRoot = false,
                shizuku = ShizukuState.Unauthorized(13),
                isHyperOsOrMiui = true,
                adbInputEnabled = false,
            ),
        )

        // 读取回退顺序：SystemProperties 命中时不调 Shizuku IPC；被 SELinux 隐藏时回退 Shizuku
        var shizukuPropCalls = 0
        assertEquals(
            true,
            PermissionHealthCore.readHyperOsAdbInput(
                readProp = { "1" },
                readShizukuProp = {
                    shizukuPropCalls++
                    "0"
                },
            ),
        )
        assertEquals(0, shizukuPropCalls)

        assertEquals(
            false,
            PermissionHealthCore.readHyperOsAdbInput(
                readProp = { "" },
                readShizukuProp = { key ->
                    shizukuPropCalls++
                    assertEquals(PermissionHealthCore.PROP_MIUI_ADB_INPUT, key)
                    "0"
                },
            ),
        )
        assertEquals(1, shizukuPropCalls)
    }

    @Test
    fun requestShizukuPermissionHandlesAllFourOrchestrationBranches() {
        // 1. 唤醒握手失败 -> 回退打开 Shizuku 管理器，不调后续 IPC
        var extraCalls = 0
        assertEquals(
            ShizukuAuthorizeOutcome.OPEN_MANAGER,
            PermissionHealthCore.requestShizukuPermissionWith(
                requestBinder = { false },
                isPermissionGranted = {
                    extraCalls++
                    false
                },
                shouldShowRationale = {
                    extraCalls++
                    false
                },
                requestPermission = {
                    extraCalls++
                    true
                },
            ),
        )
        assertEquals(0, extraCalls)

        // 2. 已获授权 -> 返回 ALREADY_GRANTED，不弹授权框也不查 rationale
        assertEquals(
            ShizukuAuthorizeOutcome.ALREADY_GRANTED,
            PermissionHealthCore.requestShizukuPermissionWith(
                requestBinder = { true },
                isPermissionGranted = { true },
                shouldShowRationale = {
                    extraCalls++
                    false
                },
                requestPermission = {
                    extraCalls++
                    true
                },
            ),
        )
        assertEquals(0, extraCalls)

        // 3. 曾被持久拒绝（shouldShowRationale=true）-> 跳过静默短路的 requestPermission，直接回退 OPEN_MANAGER
        assertEquals(
            ShizukuAuthorizeOutcome.OPEN_MANAGER,
            PermissionHealthCore.requestShizukuPermissionWith(
                requestBinder = { true },
                isPermissionGranted = { false },
                shouldShowRationale = { true },
                requestPermission = {
                    extraCalls++
                    true
                },
            ),
        )
        assertEquals(0, extraCalls)

        // 4a. 正常首次/未拒绝授权 -> 透传 requestCode 并返回 REQUESTED
        var capturedCode = -1
        assertEquals(
            ShizukuAuthorizeOutcome.REQUESTED,
            PermissionHealthCore.requestShizukuPermissionWith(
                requestCode = 2026,
                requestBinder = { true },
                isPermissionGranted = { false },
                shouldShowRationale = { false },
                requestPermission = { code ->
                    capturedCode = code
                    true
                },
            ),
        )
        assertEquals(2026, capturedCode)

        // 4b. requestPermission 发起失败 -> 回退 OPEN_MANAGER
        assertEquals(
            ShizukuAuthorizeOutcome.OPEN_MANAGER,
            PermissionHealthCore.requestShizukuPermissionWith(
                requestBinder = { true },
                isPermissionGranted = { false },
                shouldShowRationale = { false },
                requestPermission = { false },
            ),
        )
    }

    @Test
    fun snapshotShizukuStateUsesCachedStateWhenNotActivelyProbing() {
        val cachedReady = ShizukuState.Ready(version = 13, uid = ShizukuState.SHELL_UID)
        val probedState = ShizukuState.Unauthorized(version = 13)
        var probeCalls = 0
        var cachedCalls = 0

        // includeShizuku=false（设置首页/诊断页默认 snapshot）仍读取进程内缓存态，零主动广播
        assertEquals(
            cachedReady,
            PermissionHealthCore.resolveSnapshotShizukuState(
                includeShizuku = false,
                activeShizukuProbe = true,
                probe = {
                    probeCalls++
                    probedState
                },
                cached = {
                    cachedCalls++
                    cachedReady
                },
            ),
        )
        assertEquals(0, probeCalls)
        assertEquals(1, cachedCalls)

        // includeShizuku=true 且 activeShizukuProbe=false（权限页 1s 后台轮询）同样只读缓存态
        assertEquals(
            cachedReady,
            PermissionHealthCore.resolveSnapshotShizukuState(
                includeShizuku = true,
                activeShizukuProbe = false,
                probe = {
                    probeCalls++
                    probedState
                },
                cached = {
                    cachedCalls++
                    cachedReady
                },
            ),
        )
        assertEquals(0, probeCalls)
        assertEquals(2, cachedCalls)

        // includeShizuku=true 且 activeShizukuProbe=true 才执行主动探测
        assertEquals(
            probedState,
            PermissionHealthCore.resolveSnapshotShizukuState(
                includeShizuku = true,
                activeShizukuProbe = true,
                probe = {
                    probeCalls++
                    probedState
                },
                cached = {
                    cachedCalls++
                    cachedReady
                },
            ),
        )
        assertEquals(1, probeCalls)
        assertEquals(2, cachedCalls)
    }
}
