package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** 纯 JVM 单元测试：验证 12 项权限评估矩阵与 `RootExec` 修复脚本规格。 */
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
            microphone = true,
            health = true,
        )

    private val readyInput =
        PermissionEvalInput(
            setup = SetupState.Ready,
            phoneTools = true,
            hasEnabledSchedules = false,
            hasEnabledNotifyRules = false,
            user = "zeta",
        )

    @Test
    fun allTwelvePermissionsReadyInCanonicalOrder() {
        val checks = PermissionHealthCore.evaluate(allGood, readyInput)
        assertEquals(
            listOf(
                PermissionId.Root,
                PermissionId.Linux,
                PermissionId.Accessibility,
                PermissionId.Battery,
                PermissionId.BackgroundStart,
                PermissionId.Notifications,
                PermissionId.Microphone,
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
                input = readyInput.copy(setup = SetupState.Checking),
            )
        assertFalse(checks.any { it.id == PermissionId.AutoStart })
        assertEquals(11, checks.size)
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
                    readyInput.copy(setup = SetupState.NoRoot),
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
    fun fixScriptMatrixCoversAllTenFixablePermissionsAndExcludesRootAndLinux() {
        assertNull(PermissionHealthCore.fixScript(PermissionId.Root, "com.dzshzx.zeta", "0"))
        assertNull(PermissionHealthCore.fixScript(PermissionId.Linux, "com.dzshzx.zeta", "0"))

        val fixable = PermissionId.entries - setOf(PermissionId.Root, PermissionId.Linux)
        assertEquals(10, fixable.size)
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
}
