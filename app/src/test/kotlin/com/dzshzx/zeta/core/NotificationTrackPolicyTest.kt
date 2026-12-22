package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class NotificationTrackPolicyTest {
    @Test
    fun hyperOsAlwaysRoutesToSuperIslandEvenOnAndroid16WithPromotedPermission() {
        val hyperOsAndroid17 =
            NotificationEnv(isHyperOsOrMiui = true, sdkInt = 37, canPostPromoted = true)
        assertEquals(
            "HyperOS 即使具备 promoted 权限也必须严守超级岛轨道，零回归",
            NotificationTrack.HYPEROS_SUPER_ISLAND,
            NotificationTrackPolicy.resolve(hyperOsAndroid17),
        )

        val hyperOsAndroid15 =
            NotificationEnv(isHyperOsOrMiui = true, sdkInt = 35, canPostPromoted = false)
        assertEquals(
            NotificationTrack.HYPEROS_SUPER_ISLAND,
            NotificationTrackPolicy.resolve(hyperOsAndroid15),
        )
    }

    @Test
    fun nonXiaomiAndroid16WithPromotedPermissionUsesOfficialLiveUpdates() {
        val pixel16 = NotificationEnv(isHyperOsOrMiui = false, sdkInt = 36, canPostPromoted = true)
        assertEquals(
            NotificationTrack.ANDROID_LIVE_UPDATE,
            NotificationTrackPolicy.resolve(pixel16),
        )

        val pixel17 = NotificationEnv(isHyperOsOrMiui = false, sdkInt = 37, canPostPromoted = true)
        assertEquals(
            NotificationTrack.ANDROID_LIVE_UPDATE,
            NotificationTrackPolicy.resolve(pixel17),
        )

        val pixel16Denied =
            NotificationEnv(isHyperOsOrMiui = false, sdkInt = 36, canPostPromoted = false)
        assertEquals(
            NotificationTrack.STANDARD,
            NotificationTrackPolicy.resolve(pixel16Denied),
        )

        val pixel15 = NotificationEnv(isHyperOsOrMiui = false, sdkInt = 35, canPostPromoted = true)
        assertEquals(
            NotificationTrack.STANDARD,
            NotificationTrackPolicy.resolve(pixel15),
        )
    }

    @Test
    fun hyperOsDetectionCatchesBrandsAndSpoofedManufacturerViaSystemProperties() {
        val noProps: (String) -> String? = { null }
        assertTrue(NotificationTrackPolicy.isHyperOsOrMiui("Xiaomi", "Xiaomi", noProps))
        assertTrue(NotificationTrackPolicy.isHyperOsOrMiui("Xiaomi", "Redmi", noProps))
        assertTrue(NotificationTrackPolicy.isHyperOsOrMiui("POCO", "POCO", noProps))
        assertFalse(NotificationTrackPolicy.isHyperOsOrMiui("Google", "google", noProps))

        // 模拟 PlayIntegrityFix 伪装了 Build.MANUFACTURER/BRAND 为 Google，但 HyperOS 系统属性仍在
        val hyperOsProps: (String) -> String? = { key ->
            if (key == "ro.mi.os.version.name") "OS3.0" else null
        }
        assertTrue(
            "即使 Build 厂商被伪装，只要 HyperOS 属性存在也必须归入 HyperOS 轨道",
            NotificationTrackPolicy.isHyperOsOrMiui("Google", "google", hyperOsProps),
        )
    }

    @Test
    fun shizukuProbeClassifiesAllStatesAndRespectsRootPriority() {
        assertEquals(
            ShizukuState.NotInstalled,
            ShizukuProbe.classify(
                installed = false,
                binderAlive = false,
                permissionGranted = false,
            ),
        )
        assertEquals(
            ShizukuState.Stopped,
            ShizukuProbe.classify(installed = true, binderAlive = false, permissionGranted = false),
        )
        assertEquals(
            ShizukuState.Unauthorized(version = 13),
            ShizukuProbe.classify(
                installed = true,
                binderAlive = true,
                permissionGranted = false,
                version = 13,
            ),
        )
        assertEquals(
            ShizukuState.Ready(version = 13, uid = ShizukuState.SHELL_UID),
            ShizukuProbe.classify(
                installed = true,
                binderAlive = true,
                permissionGranted = true,
                version = 13,
                serverUid = ShizukuState.SHELL_UID,
            ),
        )

        val ready = ShizukuState.Ready(version = 13, uid = ShizukuState.SHELL_UID)
        assertEquals(
            "Root 始终优先于 Shizuku",
            PrivilegedBackend.ROOT,
            ShizukuProbe.resolveBackend(hasRoot = true, shizuku = ready),
        )
        assertEquals(
            PrivilegedBackend.SHIZUKU,
            ShizukuProbe.resolveBackend(hasRoot = false, shizuku = ready),
        )
        assertEquals(
            PrivilegedBackend.NONE,
            ShizukuProbe.resolveBackend(hasRoot = false, shizuku = ShizukuState.Stopped),
        )
        assertEquals(
            PrivilegedBackend.NONE,
            ShizukuProbe.resolveBackend(hasRoot = null, shizuku = ShizukuState.NotInstalled),
        )

        // PermissionHealthCore 辅助方法保持一致且不改动核心 11 项评估顺序
        val snap =
            PermissionSnapshot(
                accessibilityListed = true,
                accessibilityConnected = true,
                ignoringBatteryOptimizations = true,
                backgroundRestricted = false,
                notificationsGranted = true,
                blockedChannels = emptyList(),
                shizuku = ready,
            )
        assertEquals(
            PrivilegedBackend.SHIZUKU,
            PermissionHealthCore.privilegedBackend(hasRoot = false, snapshot = snap),
        )
        assertEquals(
            PrivilegedBackend.ROOT,
            PermissionHealthCore.privilegedBackend(hasRoot = true, snapshot = snap),
        )
        assertTrue(
            ShizukuProbe.isBinderContainerParcelError(
                RuntimeException(
                    "ClassNotFoundException when unmarshalling: moe.shizuku.api.BinderContainer",
                ),
            ),
        )
        assertFalse(
            ShizukuProbe.isBinderContainerParcelError(
                IllegalStateException("unrelated binder error"),
            ),
        )
    }
}
