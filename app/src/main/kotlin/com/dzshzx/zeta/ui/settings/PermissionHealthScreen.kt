package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.Settings
import androidx.compose.foundation.layout.RowScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.PermissionHealthCore
import com.dzshzx.zeta.core.PermissionId
import com.dzshzx.zeta.core.PermissionSnapshot
import com.dzshzx.zeta.core.PermissionStatus
import com.dzshzx.zeta.core.PrivilegedBackend
import com.dzshzx.zeta.core.ShizukuAuthorizeOutcome
import com.dzshzx.zeta.core.ShizukuProbe
import com.dzshzx.zeta.core.ShizukuState
import com.dzshzx.zeta.core.shizuku.ShizukuBinderSnapshot
import com.dzshzx.zeta.core.shizuku.ShizukuBridge
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.statusTextColor
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference

@Composable
internal fun PermissionHealthScreen(
    onBack: () -> Unit,
) {
    val context = LocalContext.current
    val settings = LocalSettings.current
    val platform = LocalPlatform.current
    val scope = rememberCoroutineScope()
    var shizukuReloads by remember { mutableIntStateOf(0) }
    val bridgeSnapshot by
        ShizukuBridge.stateFlow.collectAsStateWithLifecycle(
            minActiveState = Lifecycle.State.STARTED,
        )
    val snapshot = rememberPermissionHealthSnapshot(shizukuReloads, bridgeSnapshot)
    var rootReloads by remember { mutableIntStateOf(0) }
    val hasRoot = rememberHasRoot(rootReloads)
    val backend = PermissionHealthCore.privilegedBackend(hasRoot, snapshot)
    val items =
        PermissionHealth.items(
            snapshot,
            settings,
            hasRoot,
            platform.schedules,
            platform.notifyRules,
        )
    var working by remember { mutableStateOf<Set<PermissionId>>(emptySet()) }
    var granting by remember { mutableStateOf(false) }
    var requestingShizuku by remember { mutableStateOf(false) }
    var result by remember { mutableStateOf<String?>(null) }

    fun onItemClick(item: PermissionItem) {
        when (item.id) {
            PermissionId.Root -> rootReloads++
            else ->
                fixItem(
                    context,
                    item,
                    scope,
                    onStart = { working = working + item.id },
                    onDone = { working = working - item.id },
                )
        }
    }

    val fixable = items.filter { it.rootFixable }
    MiuixPage(title = Strings.settingsPermTitle(), onBack = onBack) {
        item(key = "items") {
            PreferenceGroup(
                title = Strings.settingsPermGroup(),
                footer = Strings.settingsPermGroupFooter(),
            ) {
                items.forEach { entry ->
                    item(key = entry.id) {
                        val busy = entry.id in working
                        PermissionRow(
                            entry = entry,
                            busy = busy,
                            clickable = !busy && !granting && isActionable(entry),
                            onClick = { onItemClick(entry) },
                        )
                    }
                }
            }
        }
        if (hasRoot == false && snapshot != null) {
            item(key = "shizuku") {
                ShizukuSection(
                    shizuku = snapshot.shizuku,
                    needsHyperOsAdbInputHint =
                        PermissionHealthCore.needsHyperOsAdbInputHint(hasRoot, snapshot),
                    requesting = requestingShizuku,
                    onOpenOrRefresh = {
                        openShizukuManager(context)
                        shizukuReloads++
                    },
                    onAuthorize = {
                        if (requestingShizuku) return@ShizukuSection
                        requestingShizuku = true
                        scope.launch {
                            val outcome =
                                withContext(Dispatchers.IO) {
                                    PermissionHealthCore.requestShizukuPermission(context)
                                }
                            requestingShizuku = false
                            if (outcome == ShizukuAuthorizeOutcome.OPEN_MANAGER) {
                                openShizukuManager(context)
                            }
                            shizukuReloads++
                        }
                    },
                    onOpenDeveloperOptions = { openDeveloperOptions(context) },
                )
            }
        }
        item(key = "grant") {
            PreferenceGroup(
                footer =
                    if (backend == PrivilegedBackend.SHIZUKU) {
                        Strings.settingsPermGrantFooterShizuku()
                    } else {
                        Strings.settingsPermGrantFooter()
                    },
            ) {
                item {
                    ActionRow(
                        title = Strings.settingsPermGrantAll(),
                        summary = grantSummary(granting, result, hasRoot, backend, fixable.size),
                        enabled = fixable.isNotEmpty() && !granting && working.isEmpty(),
                        onClick = {
                            granting = true
                            result = null
                            scope.launch {
                                val failed = grantWithPrivileged(context, fixable)
                                granting = false
                                result = grantResult(failed)
                                shizukuReloads++
                            }
                        },
                    )
                }
            }
        }
    }
}

@Composable
private fun ShizukuSection(
    shizuku: ShizukuState,
    needsHyperOsAdbInputHint: Boolean,
    requesting: Boolean,
    onOpenOrRefresh: () -> Unit,
    onAuthorize: () -> Unit,
    onOpenDeveloperOptions: () -> Unit,
) {
    val warningColor = statusTextColor(StatusTone.Warning, Color.Unspecified)
    PreferenceGroup(
        title = Strings.settingsPermShizukuGroup(),
        footer = Strings.settingsPermShizukuFooter(),
    ) {
        when (shizuku) {
            ShizukuState.NotInstalled -> {
                item(key = "shizuku-status") {
                    ValueRow(
                        title = Strings.settingsPermShizukuTitle(),
                        summary = Strings.settingsPermShizukuNotInstalledSummary(),
                        value = Strings.settingsPermShizukuNotInstalled(),
                    )
                }
            }
            ShizukuState.Stopped -> {
                item(key = "shizuku-status") {
                    ArrowPreference(
                        title = Strings.settingsPermShizukuTitle(),
                        summary = Strings.settingsPermShizukuStoppedSummary(),
                        endActions = {
                            PreferenceValue(
                                Strings.settingsPermShizukuStopped(),
                                color = warningColor,
                            )
                        },
                        onClick = onOpenOrRefresh,
                    )
                }
            }
            is ShizukuState.Unauthorized -> {
                item(key = "shizuku-status") {
                    ValueRow(
                        title = Strings.settingsPermShizukuTitle(),
                        summary = Strings.settingsPermShizukuUnauthorizedSummary(),
                        value = Strings.settingsPermNotGranted(),
                        color = warningColor,
                    )
                }
                item(key = "shizuku-authorize") {
                    ActionRow(
                        title = Strings.settingsPermShizukuAuthorize(),
                        summary = Strings.settingsPermShizukuAuthorizeSummary(),
                        busy = requesting,
                        enabled = !requesting,
                        onClick = onAuthorize,
                    )
                }
            }
            is ShizukuState.Ready -> {
                item(key = "shizuku-status") {
                    ValueRow(
                        title = Strings.settingsPermShizukuTitle(),
                        summary =
                            if (shizuku.uid == ShizukuState.ROOT_UID) {
                                Strings.settingsPermShizukuReadyRootSummary()
                            } else {
                                Strings.settingsPermShizukuReadyShellSummary()
                            },
                        value = Strings.settingsPermShizukuReadyValue(shizuku.uid.toString()),
                    )
                }
                if (needsHyperOsAdbInputHint) {
                    item(key = "shizuku-hyperos-adbinput") {
                        ArrowPreference(
                            title = Strings.settingsPermHyperOsAdbInputTitle(),
                            summary = Strings.settingsPermHyperOsAdbInputSummary(),
                            endActions = {
                                PreferenceValue(
                                    Strings.settingsPermHyperOsAdbInputOff(),
                                    color = warningColor,
                                )
                            },
                            onClick = onOpenDeveloperOptions,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun rememberPermissionHealthSnapshot(
    reloadKey: Int,
    bridgeSnapshot: ShizukuBinderSnapshot,
): PermissionSnapshot? {
    val app = LocalContext.current.applicationContext
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    var snapshot by remember(app) { mutableStateOf<PermissionSnapshot?>(null) }
    LaunchedEffect(lifecycle, app, reloadKey, bridgeSnapshot) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            var activeProbe = true
            while (true) {
                val probeNow = activeProbe
                activeProbe = false
                snapshot =
                    withContext(Dispatchers.IO) {
                        runCatching {
                            PermissionHealthCore.snapshot(
                                app,
                                includeShizuku = true,
                                activeShizukuProbe = probeNow,
                            )
                        }
                            .getOrNull()
                    }
                delay(1_000)
            }
        }
    }
    return snapshot
}

private fun fixItem(
    context: Context,
    item: PermissionItem,
    scope: CoroutineScope,
    onStart: () -> Unit,
    onDone: () -> Unit,
) {
    if (!item.rootFixable) {
        openPermissionSettings(context, item.id)
        return
    }
    onStart()
    scope.launch {
        fixPermission(context, item.id, tryRoot = true)
        onDone()
    }
}

@Composable
private fun PermissionRow(
    entry: PermissionItem,
    busy: Boolean,
    clickable: Boolean,
    onClick: () -> Unit,
) {
    val value: @Composable RowScope.() -> Unit = {
        PreferenceValue(
            if (busy) Strings.settingsPermWorking() else entry.value,
            color = if (busy) Color.Unspecified else permissionStatusColor(entry.status),
        )
    }
    if (clickable && opensPage(entry)) {
        ArrowPreference(
            title = entry.title,
            summary = entry.summary,
            endActions = value,
            onClick = onClick,
        )
    } else {
        BasicComponent(
            title = entry.title,
            summary = entry.summary,
            endActions = value,
            onClick = if (clickable) onClick else null,
        )
    }
}

private fun grantSummary(
    granting: Boolean,
    result: String?,
    hasRoot: Boolean?,
    backend: PrivilegedBackend,
    fixable: Int,
): String =
    when {
        granting -> Strings.commonGranting()
        result != null -> result
        backend == PrivilegedBackend.NONE && hasRoot == null -> Strings.settingsPermCheckingRoot()
        backend == PrivilegedBackend.NONE -> Strings.settingsPermNeedsRoot()
        fixable == 0 -> Strings.settingsPermNothingToGrant()
        else -> Strings.settingsPermFixableCount(fixable)
    }

private fun grantResult(failed: Int): String =
    if (failed == 0) Strings.settingsPermAllGranted() else Strings.settingsPermFailedCount(failed)

private suspend fun grantWithPrivileged(context: Context, fixable: List<PermissionItem>): Int =
    withContext(Dispatchers.IO) {
        fixable
            .filterNot { entry ->
                runCatching { PermissionHealthCore.fixWithPrivileged(context, entry.id) }
                    .getOrDefault(false)
            }
            .size
    }

private fun openShizukuManager(context: Context) {
    val intent =
        context.packageManager
            .getLaunchIntentForPackage(ShizukuProbe.MANAGER_PACKAGE)
            ?.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK) ?: return
    try {
        context.startActivity(intent)
    } catch (_: Throwable) {}
}

private fun openDeveloperOptions(context: Context) {
    val dev =
        Intent(Settings.ACTION_APPLICATION_DEVELOPMENT_SETTINGS)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    if (runCatching { context.startActivity(dev) }.isFailure) {
        val fallback = Intent(Settings.ACTION_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        try {
            context.startActivity(fallback)
        } catch (_: Throwable) {}
    }
}

/** 打开系统设置里管 [id] 的那一页；ROM 自带的设置页打不开（比如 MIUI 的权限页）时退回应用详情页。 */
internal fun openPermissionSettings(context: Context, id: PermissionId) {
    val intent = PermissionHealth.settingsIntent(context, id) ?: return
    if (runCatching { context.startActivity(intent) }.isFailure) {
        val details =
            Intent(
                Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                Uri.fromParts("package", context.packageName, null),
            )
        try {
            context.startActivity(details.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        } catch (_: Throwable) {}
    }
}

internal suspend fun fixPermission(context: Context, id: PermissionId, tryRoot: Boolean) {
    val ok =
        tryRoot &&
            withContext(Dispatchers.IO) {
                runCatching { PermissionHealthCore.fixWithPrivileged(context, id) }
                    .getOrDefault(false)
            }
    if (!ok) openPermissionSettings(context, id)
}

private fun isActionable(item: PermissionItem): Boolean =
    when (item.id) {
        PermissionId.Root -> item.status == PermissionStatus.Missing
        else ->
            item.status != PermissionStatus.Ready &&
                item.status != PermissionStatus.Checking &&
                (item.rootFixable || item.status != PermissionStatus.Idle)
    }

private fun opensPage(item: PermissionItem): Boolean =
    when (item.id) {
        PermissionId.Root -> false
        else -> !item.rootFixable
    }

private fun statusTone(status: PermissionStatus): StatusTone? =
    when (status) {
        PermissionStatus.Missing -> StatusTone.Error
        PermissionStatus.Attention -> StatusTone.Warning
        else -> null
    }

@Composable
internal fun permissionStatusColor(status: PermissionStatus): Color =
    statusTextColor(statusTone(status), Color.Unspecified)
