package com.dzshzx.zeta.devicetest.kit

/**
 * 测试版的无障碍服务。系统设置 `enabled_accessibility_services` 只追加、只认测试版这一项，别的服务原样留着（AGENTS.md「操作规范」）。
 *
 * force-stop 测试版时系统会把它从启用列表里拿掉（AOSP `onPackagesForceStoppedLocked`）：[Zeta.coldStart]、[ZetaPrefs] 都会
 * force-stop，要它开着的测试在冷启动之后调 [enable]。
 */
object ZetaAccessibility {
    const val SERVICE = "${Zeta.PKG}/com.dzshzx.zeta.phone.ZetaAccessibilityService"

    /** 把测试版追加进启用列表、打开无障碍总开关（已经在就不动列表）。 */
    fun enable() {
        Device.sh(
            """
            s=$SERVICE
            cur=${'$'}(settings get secure enabled_accessibility_services)
            case ${'$'}cur in
              *${'$'}s*) ;;
              null | '') settings put secure enabled_accessibility_services ${'$'}s ;;
              *) settings put secure enabled_accessibility_services ${'$'}cur:${'$'}s ;;
            esac
            settings put secure accessibility_enabled 1
            """
                .trimIndent(),
        )
    }

    /** 测试版在启用列表里，无障碍总开关也开着。 */
    fun enabled(): Boolean =
        Device.run(
                """
                case ${'$'}(settings get secure enabled_accessibility_services) in *$SERVICE*) ;; *) exit 1 ;; esac
                [ "${'$'}(settings get secure accessibility_enabled)" = 1 ]
                """
                    .trimIndent(),
            )
            .ok

    /** 启用列表的原文，失败信息里用。 */
    fun describe(): String =
        Device.run(
                "echo \"列表：$(settings get secure enabled_accessibility_services)，总开关：$(settings get secure accessibility_enabled)\"",
            )
            .out
            .trim()

    /** 测试版的无障碍服务连上了：测试版自己经它读得到控件（[Nodes]，没连上时它答结果码 1）。 */
    fun connected(): Boolean = runCatching { Nodes.on() }.isSuccess
}
