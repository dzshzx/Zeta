package com.dzshzx.zeta.phone

import android.content.Context
import android.os.Build
import com.dzshzx.zeta.core.RootExec

/**
 * 一行恒定只读手机静态画像（按 U3）：
 * - 只包含稳定硬件/系统常量（机型 `ro.product.marketname`/Android/HyperOS/SoC/持久化稳定 Root 态）；
 * - 严禁包含电量、时间、网络、前台应用、温度、内存等任何动态词，100% 护住三家 CLI KV Cache。
 */
internal data class PhoneDeviceProfile(
    val model: String,
    val androidVersion: String,
    val osVersion: String?,
    val soc: String?,
    val rootGranted: Boolean,
) {
    /** 渲染为单行恒定英文画像，供 `PhoneToolCatalog.instructionsFor(profile)` 拼在 INSTRUCTIONS 末尾。 */
    fun toInstructionLine(): String {
        val parts = ArrayList<String>(5)
        parts += model.ifBlank { "Android device" }
        if (androidVersion.isNotBlank()) parts += "Android $androidVersion"
        osVersion
            ?.trim()
            ?.takeIf { it.isNotEmpty() }
            ?.let { raw ->
                val label =
                    if (raw.startsWith("HyperOS", ignoreCase = true)) raw
                    else "HyperOS ${raw.removePrefix("OS")}"
                parts += label
            }
        soc?.trim()?.takeIf { it.isNotEmpty() }?.let { parts += "SoC $it" }
        parts += if (rootGranted) "root=yes" else "root=no"
        return "Device profile (static): " + parts.joinToString(" | ")
    }

    companion object {
        private const val PREFS = "zeta_device_profile"
        private const val KEY_ROOT_GRANTED = "stable_root_granted"

        @Volatile private var cached: PhoneDeviceProfile? = null

        /** 读取进程级恒定静态画像（首次读系统只读属性与持久化稳定 Root 态，此后缓存复用）。 */
        fun read(context: Context): PhoneDeviceProfile =
            cached
                ?: synchronized(this) {
                    cached ?: loadUncached(context.applicationContext).also { cached = it }
                }

        /** 记录持久化稳定 Root 态（仅单调落盘，不触发热推 `listChanged`）。 */
        fun recordStableRoot(context: Context, granted: Boolean) {
            runCatching {
                context.applicationContext
                    .getSharedPreferences(PREFS, Context.MODE_PRIVATE)
                    .edit()
                    .putBoolean(KEY_ROOT_GRANTED, granted)
                    .apply()
            }
        }

        private fun loadUncached(context: Context): PhoneDeviceProfile {
            val marketName =
                systemProp("ro.product.marketname")
                    ?: systemProp("ro.product.vendor.marketname")
                    ?: Build.MODEL.orEmpty()
            val androidVer = Build.VERSION.RELEASE.orEmpty()
            val osVer = systemProp("ro.mi.os.version.name") ?: systemProp("ro.miui.ui.version.name")
            val soc =
                systemProp("ro.soc.model")
                    ?: (if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                        Build.SOC_MODEL.takeIf { it != Build.UNKNOWN && it.isNotBlank() }
                    } else null)
                    ?: systemProp("ro.board.platform")
            val prefs = runCatching {
                context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
            }
                .getOrNull()
            val rootGranted =
                if (prefs != null && prefs.contains(KEY_ROOT_GRANTED)) {
                    prefs.getBoolean(KEY_ROOT_GRANTED, false)
                } else {
                    val probed = runCatching { RootExec.hasRoot() }.getOrDefault(false)
                    if (probed) recordStableRoot(context, true)
                    probed
                }
            return PhoneDeviceProfile(
                model = sanitize(marketName),
                androidVersion = sanitize(androidVer),
                osVersion = osVer?.let(::sanitize)?.takeIf { it.isNotEmpty() },
                soc = soc?.let(::sanitize)?.takeIf { it.isNotEmpty() },
                rootGranted = rootGranted,
            )
        }

        private fun sanitize(value: String): String =
            value.replace('\n', ' ').replace('\r', ' ').replace('|', '/').trim()

        internal fun systemProp(key: String): String? = runCatching {
            val cls = Class.forName("android.os.SystemProperties")
            val get = cls.getMethod("get", String::class.java, String::class.java)
            (get.invoke(null, key, "") as? String)?.trim()?.takeIf { it.isNotEmpty() }
        }
            .getOrNull()
    }
}
