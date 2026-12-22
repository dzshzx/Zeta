package com.dzshzx.zeta.core

import android.content.Context
import android.os.Build

/**
 * 前台运行态焦点通知的双轨路由结果：
 * - [HYPEROS_SUPER_ISLAND]：小米 HyperOS / MIUI 设备，**始终**走超级岛 `miui.focus.*` 参数，**绝不**调用
 *   `setRequestPromotedOngoing`（避免 HyperOS 前台通知栏空白与焦点参数被系统覆盖）；
 * - [ANDROID_LIVE_UPDATE]：非小米 Android 16+（API 36+）且系统允许 promoted ongoing，走官方
 *   `Notification.ProgressStyle` + `setRequestPromotedOngoing(true)` + `setShortCriticalText`；
 * - [STANDARD]：非小米旧版本或尚未授予 `POST_PROMOTED_NOTIFICATIONS`，走标准通知（附无害惰性 extras，不申请 promoted）。
 */
enum class NotificationTrack {
    HYPEROS_SUPER_ISLAND,
    ANDROID_LIVE_UPDATE,
    STANDARD,
}

/** 通知轨道路由所需的纯环境快照（便于纯 JVM 单元测试）。 */
data class NotificationEnv(
    val isHyperOsOrMiui: Boolean,
    val sdkInt: Int,
    val canPostPromoted: Boolean,
)

/** 双轨通知纯策略引擎。 */
object NotificationTrackPolicy {
    /** Android 16（API 36）起支持官方 Live Updates（`Notification.ProgressStyle` + promoted ongoing）。 */
    const val MIN_LIVE_UPDATE_SDK = 36

    private val XIAOMI_BRANDS = setOf("xiaomi", "redmi", "poco", "blackshark")
    private val HYPEROS_PROPS =
        listOf(
            "ro.mi.os.version.name",
            "ro.miui.ui.version.name",
            "ro.miui.ui.version.code",
        )

    fun resolve(env: NotificationEnv): NotificationTrack =
        when {
            env.isHyperOsOrMiui -> NotificationTrack.HYPEROS_SUPER_ISLAND
            env.sdkInt >= MIN_LIVE_UPDATE_SDK && env.canPostPromoted ->
                NotificationTrack.ANDROID_LIVE_UPDATE
            else -> NotificationTrack.STANDARD
        }

    /**
     * 多信号判定当前 ROM 是否为小米 HyperOS / MIUI： 即使 root 设备通过模块伪装了
     * `Build.MANUFACTURER/BRAND`，只要小米系统属性仍在，依然严格归入 HyperOS 轨道， 防止误调 `setRequestPromotedOngoing`
     * 造成通知栏空白。
     */
    fun isHyperOsOrMiui(
        manufacturer: String?,
        brand: String?,
        systemProperty: (String) -> String?,
    ): Boolean {
        val m = manufacturer?.trim()?.lowercase().orEmpty()
        val b = brand?.trim()?.lowercase().orEmpty()
        if (m in XIAOMI_BRANDS || b in XIAOMI_BRANDS) return true
        return HYPEROS_PROPS.any { key -> !systemProperty(key).isNullOrBlank() }
    }
}

/** 运行时通知环境探测器（支持测试覆写以 deterministic 覆盖三条轨道）。 */
internal object NotificationEnvDetector {
    @Volatile internal var envOverrideForTest: NotificationEnv? = null

    fun detect(context: Context): NotificationEnv {
        envOverrideForTest?.let {
            return it
        }
        val hyperOs =
            NotificationTrackPolicy.isHyperOsOrMiui(
                manufacturer = Build.MANUFACTURER,
                brand = Build.BRAND,
                systemProperty = ::readSystemProperty,
            )
        val canPromote = if (hyperOs) false else LiveUpdateAdapter.canPostPromoted(context)
        return NotificationEnv(
            isHyperOsOrMiui = hyperOs,
            sdkInt = Build.VERSION.SDK_INT,
            canPostPromoted = canPromote,
        )
    }

    internal fun resetForTest() {
        envOverrideForTest = null
    }

    private fun readSystemProperty(key: String): String? = runCatching {
        val sp = Class.forName("android.os.SystemProperties")
        val get = sp.getMethod("get", String::class.java, String::class.java)
        (get.invoke(null, key, "") as? String)?.trim()?.takeIf { it.isNotEmpty() }
    }
        .getOrNull()
}
