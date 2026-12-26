package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.net.Uri
import android.os.Build
import android.provider.Settings as AndroidSettings
import com.dzshzx.zeta.BuildConfig
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.ShizukuProbe
import com.dzshzx.zeta.core.ShizukuState
import com.dzshzx.zeta.core.XposedStatus
import com.dzshzx.zeta.core.about.ZetaInfo
import com.dzshzx.zeta.core.diag.DiagLine
import com.dzshzx.zeta.core.diag.DiagnosticsCore
import com.dzshzx.zeta.core.diag.LogFile
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.AccessibilityGuard

internal object Diagnostics {
    /** 环境信息。 */
    fun environment(
        context: Context,
        hasRoot: Boolean?,
        shizuku: ShizukuState = ShizukuProbe.cachedState(context),
    ): List<DiagLine> =
        listOf(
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
                when (hasRoot) {
                    null -> Strings.commonChecking()
                    false -> Strings.diagEnvRootDenied()
                    true -> Strings.settingsPermGranted()
                },
            ),
            DiagLine("Shizuku", shizukuStatusValue(shizuku)),
            DiagLine(Strings.diagEnvLsposed(), lsposedStatusValue(context)),
            DiagLine(
                Strings.diagEnvA11yGuard(),
                (if (AccessibilityGuard.autoRestore(context)) Strings.diagEnvA11yAutoOn()
                else Strings.diagEnvA11yAutoOff()) +
                    " · " +
                    if (AccessibilityGuard.armed(context)) Strings.diagEnvA11yArmed()
                    else Strings.diagEnvA11yUnarmed(),
            ),
        )

    internal fun shizukuStatusValue(state: ShizukuState): String =
        when (state) {
            ShizukuState.NotInstalled -> Strings.settingsPermShizukuNotInstalled()
            ShizukuState.Stopped -> Strings.settingsPermShizukuStopped()
            is ShizukuState.Unauthorized ->
                if (state.version > 0) {
                    Strings.diagEnvShizukuUnauthorizedVersion(state.version.toString())
                } else {
                    Strings.diagEnvRootDenied()
                }
            is ShizukuState.Ready ->
                if (state.version > 0) {
                    Strings.diagEnvShizukuReadyVersion(
                        state.version.toString(),
                        state.uid.toString(),
                    )
                } else {
                    Strings.diagEnvShizukuReady(state.uid.toString())
                }
        }

    internal fun lsposedStatusValue(context: Context): String {
        val resolver = context.contentResolver
        val bootCount = runCatching {
            AndroidSettings.Global.getInt(
                resolver,
                AndroidSettings.Global.BOOT_COUNT,
                -1,
            )
        }
            .getOrDefault(-1)
        val variant = AppVariant.current
        val sysRaw = runCatching {
            AndroidSettings.Secure.getString(
                resolver,
                XposedStatus.systemServerReceiptKey(variant),
            )
        }
            .getOrNull()
        val sysUiRaw = runCatching {
            AndroidSettings.Secure.getString(
                resolver,
                XposedStatus.systemUiReceiptKey(variant),
            )
        }
            .getOrNull()
        val expectedRev = BuildConfig.XPOSED_REV
        return lsposedStatusText(
            sysState = XposedStatus.evaluateStatus(sysRaw, bootCount, expectedRev),
            sysUiState = XposedStatus.evaluateStatus(sysUiRaw, bootCount, expectedRev),
        )
    }

    internal fun lsposedStatusText(
        sysState: XposedStatus.State,
        sysUiState: XposedStatus.State,
    ): String {
        fun single(state: XposedStatus.State, isSystemUi: Boolean): String =
            when (state) {
                is XposedStatus.State.Ready -> Strings.diagEnvLsposedReady()
                is XposedStatus.State.VersionDrift -> Strings.diagEnvLsposedDrift()
                is XposedStatus.State.ProcessRestarted ->
                    if (isSystemUi) Strings.diagEnvLsposedSysUiRestarted()
                    else Strings.diagEnvLsposedSysRestarted()
                XposedStatus.State.NotLoaded -> Strings.diagEnvLsposedNotLoaded()
            }
        return when {
            sysState is XposedStatus.State.Ready && sysUiState is XposedStatus.State.Ready ->
                Strings.diagEnvLsposedReady()
            sysState is XposedStatus.State.VersionDrift ||
                sysUiState is XposedStatus.State.VersionDrift -> Strings.diagEnvLsposedDrift()
            sysUiState is XposedStatus.State.ProcessRestarted ->
                Strings.diagEnvLsposedSysUiRestarted()
            sysState is XposedStatus.State.ProcessRestarted -> Strings.diagEnvLsposedSysRestarted()
            sysState is XposedStatus.State.NotLoaded &&
                sysUiState is XposedStatus.State.NotLoaded -> Strings.diagEnvLsposedNotLoaded()
            else ->
                Strings.diagEnvLsposedMixed(
                    single(sysState, isSystemUi = false),
                    single(sysUiState, isSystemUi = true),
                )
        }
    }

    suspend fun export(
        context: Context,
        settings: Settings,
        deviceSettings: DeviceSettingsStore,
        hasRoot: Boolean?,
        bridge: HubBridge?,
        uri: Uri,
        backend: String = DiagnosticsCore.defaultLogBackend(deviceSettings),
        knownFiles: List<LogFile>? = null,
        schedules: com.dzshzx.zeta.core.schedule.ScheduleStore =
            com.dzshzx.zeta.core.ZetaRuntime.ifCreated()?.schedules
                ?: com.dzshzx.zeta.core.schedule.ScheduleStore(),
        notifyRules: com.dzshzx.zeta.core.notify.NotifyRuleStore =
            com.dzshzx.zeta.core.ZetaRuntime.ifCreated()?.notifyRules
                ?: com.dzshzx.zeta.core.notify.NotifyRuleStore(),
    ): Int =
        DiagnosticsCore.export(
            context = context,
            deviceSettings = deviceSettings,
            bridge = bridge,
            uri = uri,
            backend = backend,
            knownFiles = knownFiles,
            envLines = { environment(context, hasRoot, ShizukuProbe.probe(context)) },
            permLines = { snapshot ->
                PermissionHealth.items(snapshot, settings, hasRoot, schedules, notifyRules).map {
                    DiagLine(it.title, it.value)
                }
            },
        )
}
