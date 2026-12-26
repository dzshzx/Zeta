package com.dzshzx.zeta.core

/**
 * LSPosed 模块在 `system_server` 与 `com.android.systemui` 中的运行回执与版本漂移检测（纯 JVM 可测）。
 *
 * 回执存储在 `Settings.Secure`，格式固定为 `"<bootCount>:<pid>:<xposedRev>"`。
 */
object XposedStatus {
    /** 解析后的单条回执。 */
    data class Receipt(
        val bootCount: Int,
        val pid: Int,
        val xposedRev: Int,
    )

    /** 运行态评估结果。 */
    sealed interface State {
        /** 启动周期、进程 PID（若提供）与修订号均匹配，当前条件免重启生效。 */
        data class Ready(val receipt: Receipt) : State

        /** 已加载但修订号与当前安装包不一致，需重启手机。 */
        data class VersionDrift(val loadedRev: Int, val expectedRev: Int) : State

        /** 系统重启（`bootCount` 变化）或目标进程 PID 变化（如 SystemUI 重启），需重启手机。 */
        data class ProcessRestarted(val receipt: Receipt) : State

        /** 未找到合法回执（未启用、未勾选作用域、未重启加载或写入受限）。 */
        data object NotLoaded : State
    }

    fun systemServerReceiptKey(variant: AppVariant): String = "zeta_xposed_sys_${variant.linuxName}"

    fun systemUiReceiptKey(variant: AppVariant): String = "zeta_xposed_sysui_${variant.linuxName}"

    /** 格式化回执值：`"<bootCount>:<pid>:<xposedRev>"`。 */
    fun formatReceipt(bootCount: Int, pid: Int, xposedRev: Int): String =
        "$bootCount:$pid:$xposedRev"

    /** 解析回执字符串；格式非法、bootCount 为负、pid 或 xposedRev 非正时返回 `null`。 */
    fun parseReceipt(raw: String?): Receipt? {
        val trimmed = raw?.trim().orEmpty()
        if (trimmed.isEmpty()) return null
        val parts = trimmed.split(':')
        if (parts.size != 3) return null
        val bootCount = parts[0].toIntOrNull() ?: return null
        val pid = parts[1].toIntOrNull() ?: return null
        val xposedRev = parts[2].toIntOrNull() ?: return null
        if (bootCount < 0 || pid <= 0 || xposedRev <= 0) return null
        return Receipt(bootCount = bootCount, pid = pid, xposedRev = xposedRev)
    }

    /** 综合系统启动周期、可选目标进程当前 PID 与期望修订号判定当前 LSPosed 模块状态。 */
    fun evaluateStatus(
        rawReceipt: String?,
        currentBootCount: Int,
        expectedRev: Int,
        currentPid: Int? = null,
    ): State {
        val receipt = parseReceipt(rawReceipt) ?: return State.NotLoaded
        if (currentBootCount >= 0 && receipt.bootCount != currentBootCount) {
            return State.ProcessRestarted(receipt)
        }
        if (currentPid != null && currentPid > 0 && receipt.pid != currentPid) {
            return State.ProcessRestarted(receipt)
        }
        if (receipt.xposedRev != expectedRev) {
            return State.VersionDrift(loadedRev = receipt.xposedRev, expectedRev = expectedRev)
        }
        return State.Ready(receipt)
    }
}
