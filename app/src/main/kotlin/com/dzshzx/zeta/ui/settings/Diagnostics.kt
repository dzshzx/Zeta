package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.net.Uri
import android.os.Build
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.EnvController
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.about.ZetaInfo
import com.dzshzx.zeta.core.diag.DiagLine
import com.dzshzx.zeta.core.diag.DiagnosticsCore
import com.dzshzx.zeta.core.diag.LinuxProbe
import com.dzshzx.zeta.core.diag.LogFile
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.AccessibilityGuard

/** 诊断页的界面适配层：采集与打包在 [DiagnosticsCore]，这里负责环境与权限信息的文案映射。 */
internal object Diagnostics {
    /** 环境信息。[probe] 还没查完时是 null，[probing] 表示正在查。 */
    fun environment(
        context: Context,
        settings: Settings,
        environment: EnvController,
        probe: LinuxProbe?,
        probing: Boolean,
    ): List<DiagLine> {
        val env = settings.env
        val pending = if (probing) Strings.commonReading() else Strings.commonUnknown()
        return listOf(
            DiagLine(
                Strings.diagEnvZetaVersion(),
                Strings.diagEnvVersionValue(
                    ZetaInfo.versionName,
                    ZetaInfo.versionCode.toString(),
                ),
            ),
            DiagLine(
                Strings.diagEnvPackage(),
                if (AppVariant.current.isDev) Strings.diagEnvDevBuild(context.packageName)
                else context.packageName,
            ),
            DiagLine(
                "Android",
                Strings.diagEnvAndroidValue(
                    Build.VERSION.RELEASE,
                    Build.VERSION.SDK_INT.toString(),
                    Build.MANUFACTURER,
                    Build.MODEL,
                ),
            ),
            DiagLine(Strings.diagEnvSystemVersion(), Build.DISPLAY),
            DiagLine(
                "Root",
                when (environment.setup) {
                    SetupState.Checking -> Strings.commonChecking()
                    SetupState.NoRoot -> Strings.diagEnvRootDenied()
                    else -> Strings.settingsPermGranted()
                },
            ),
            DiagLine(Strings.diagEnvDebianPath(), env?.rootfs ?: Strings.diagEnvNotConfigured()),
            DiagLine(
                Strings.diagEnvLinuxUser(),
                env?.let { Strings.diagEnvLinuxUserValue(it.user, it.uid.toString(), it.home) }
                    ?: Strings.diagEnvNotConfigured(),
            ),
            DiagLine(
                Strings.diagEnvDebianVersion(),
                probe?.debian?.ifEmpty { Strings.commonUnknown() } ?: pending,
            ),
            DiagLine(
                "Claude Code",
                probe?.claude?.ifEmpty { Strings.diagEnvNotInstalled() } ?: pending,
            ),
            DiagLine(
                "Antigravity CLI",
                probe?.agy?.ifEmpty { Strings.diagEnvNotInstalled() } ?: pending,
            ),
            DiagLine(
                "Codex CLI",
                probe?.codex?.ifEmpty { Strings.diagEnvNotInstalled() } ?: pending,
            ),
            DiagLine("Node", probe?.node?.ifEmpty { Strings.diagEnvNotInstalled() } ?: pending),
            DiagLine(
                Strings.diagEnvA11yGuard(),
                (if (AccessibilityGuard.autoRestore(context)) Strings.diagEnvA11yAutoOn()
                else Strings.diagEnvA11yAutoOff()) +
                    " · " +
                    if (AccessibilityGuard.armed(context)) Strings.diagEnvA11yArmed()
                    else Strings.diagEnvA11yUnarmed(),
            ),
        )
    }

    suspend fun export(
        context: Context,
        settings: Settings,
        deviceSettings: DeviceSettingsStore,
        environment: EnvController,
        bridge: HubBridge?,
        uri: Uri,
        backend: String = DiagnosticsCore.defaultLogBackend(deviceSettings),
        knownProbe: LinuxProbe? = null,
        knownFiles: List<LogFile>? = null,
    ): Int =
        DiagnosticsCore.export(
            context = context,
            settings = settings,
            deviceSettings = deviceSettings,
            environment = environment,
            bridge = bridge,
            uri = uri,
            backend = backend,
            knownProbe = knownProbe,
            knownFiles = knownFiles,
            envLines = { probe ->
                environment(context, settings, environment, probe, probing = false)
            },
            permLines = { snapshot ->
                PermissionHealth.items(snapshot, settings, deviceSettings, environment).map {
                    DiagLine(it.title, it.value)
                }
            },
        )
}
