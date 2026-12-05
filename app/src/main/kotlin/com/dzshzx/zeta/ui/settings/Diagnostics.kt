package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.net.Uri
import android.os.Build
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.PermissionSnapshot
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.about.ZetaInfo
import com.dzshzx.zeta.core.diag.DiagLine
import com.dzshzx.zeta.core.diag.DiagnosticsCore
import com.dzshzx.zeta.core.diag.LinuxProbe
import com.dzshzx.zeta.core.diag.LogFile
import com.dzshzx.zeta.core.environment
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.AccessibilityGuard

/** 诊断页上的一行：名字和值。 */
internal data class InfoLine(val label: String, val value: String)

/** 诊断页的界面适配层：采集与打包在 [DiagnosticsCore]，这里负责环境与权限信息的文案映射。 */
internal object Diagnostics {
    fun probe(hub: ConversationHub): LinuxProbe? = DiagnosticsCore.probe(hub)

    fun logBackends(hub: ConversationHub): List<String> = DiagnosticsCore.logBackends(hub)

    fun defaultLogBackend(hub: ConversationHub): String = DiagnosticsCore.defaultLogBackend(hub)

    fun files(hub: ConversationHub, backend: String): Result<List<LogFile>> =
        DiagnosticsCore.files(hub, backend)

    fun tail(hub: ConversationHub, backend: String, file: LogFile): String? =
        DiagnosticsCore.tail(hub, backend, file)

    fun logcat(): String = DiagnosticsCore.logcat()

    /** 环境信息。[probe] 还没查完时是 null，[probing] 表示正在查。 */
    fun environment(
        context: Context,
        hub: ConversationHub,
        probe: LinuxProbe?,
        probing: Boolean,
    ): List<InfoLine> {
        val env = hub.settings.env
        val pending = if (probing) Strings.commonReading() else Strings.commonUnknown()
        return listOf(
            InfoLine(
                Strings.diagEnvZetaVersion(),
                Strings.diagEnvVersionValue(
                    ZetaInfo.versionName,
                    ZetaInfo.versionCode.toString(),
                ),
            ),
            InfoLine(
                Strings.diagEnvPackage(),
                if (AppVariant.current.isDev) Strings.diagEnvDevBuild(context.packageName)
                else context.packageName,
            ),
            InfoLine(
                "Android",
                Strings.diagEnvAndroidValue(
                    Build.VERSION.RELEASE,
                    Build.VERSION.SDK_INT.toString(),
                    Build.MANUFACTURER,
                    Build.MODEL,
                ),
            ),
            InfoLine(Strings.diagEnvSystemVersion(), Build.DISPLAY),
            InfoLine(
                "Root",
                when (hub.environment.setup) {
                    SetupState.Checking -> Strings.commonChecking()
                    SetupState.NoRoot -> Strings.diagEnvRootDenied()
                    else -> Strings.settingsPermGranted()
                },
            ),
            InfoLine(Strings.diagEnvDebianPath(), env?.rootfs ?: Strings.diagEnvNotConfigured()),
            InfoLine(
                Strings.diagEnvLinuxUser(),
                env?.let { Strings.diagEnvLinuxUserValue(it.user, it.uid.toString(), it.home) }
                    ?: Strings.diagEnvNotConfigured(),
            ),
            InfoLine(
                Strings.diagEnvDebianVersion(),
                probe?.debian?.ifEmpty { Strings.commonUnknown() } ?: pending,
            ),
            InfoLine(
                "Claude Code",
                probe?.claude?.ifEmpty { Strings.diagEnvNotInstalled() } ?: pending,
            ),
            InfoLine(
                "Antigravity CLI",
                probe?.agy?.ifEmpty { Strings.diagEnvNotInstalled() } ?: pending,
            ),
            InfoLine("Node", probe?.node?.ifEmpty { Strings.diagEnvNotInstalled() } ?: pending),
            InfoLine(
                Strings.diagEnvA11yGuard(),
                (if (AccessibilityGuard.autoRestore(context)) Strings.diagEnvA11yAutoOn()
                else Strings.diagEnvA11yAutoOff()) +
                    " · " +
                    if (AccessibilityGuard.armed(context)) Strings.diagEnvA11yArmed()
                    else Strings.diagEnvA11yUnarmed(),
            ),
        )
    }

    /** 权限健康页那几项的当前状态。 */
    fun permissions(
        context: Context,
        hub: ConversationHub,
        snapshot: PermissionSnapshot?,
    ): List<PermissionItem> = PermissionHealth.items(snapshot, hub)

    suspend fun export(
        context: Context,
        hub: ConversationHub,
        uri: Uri,
        backend: String = defaultLogBackend(hub),
        knownProbe: LinuxProbe? = null,
        knownFiles: List<LogFile>? = null,
    ): Int =
        DiagnosticsCore.export(
            context = context,
            hub = hub,
            uri = uri,
            backend = backend,
            knownProbe = knownProbe,
            knownFiles = knownFiles,
            envLines = { probe ->
                environment(context, hub, probe, probing = false).map {
                    DiagLine(it.label, it.value)
                }
            },
            permLines = { snapshot ->
                permissions(context, hub, snapshot).map { DiagLine(it.title, it.value) }
            },
        )
}
