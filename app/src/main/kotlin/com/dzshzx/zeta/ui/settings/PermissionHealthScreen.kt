package com.dzshzx.zeta.ui.settings

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.Settings
import androidx.compose.foundation.layout.RowScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import com.dzshzx.zeta.core.PermissionHealthCore
import com.dzshzx.zeta.core.PermissionId
import com.dzshzx.zeta.core.PermissionStatus
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.LocalSettings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.statusTextColor
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.ArrowPreference

@Composable
internal fun PermissionHealthScreen(
    onBack: () -> Unit,
    onOpenLinux: () -> Unit,
) {
    val context = LocalContext.current
    val settings = LocalSettings.current
    val deviceSettings = LocalDeviceSettings.current
    val environment = LocalPlatform.current.environment
    val scope = rememberCoroutineScope()
    val snapshot = rememberPermissionSnapshot()
    val items = PermissionHealth.items(snapshot, settings, deviceSettings, environment)
    var working by remember { mutableStateOf<Set<PermissionId>>(emptySet()) }
    var granting by remember { mutableStateOf(false) }
    var result by remember { mutableStateOf<String?>(null) }

    fun onItemClick(item: PermissionItem) {
        when (item.id) {
            PermissionId.Root -> environment.checkSetup()
            PermissionId.Linux -> onOpenLinux()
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
                            clickable =
                                !busy && !granting && isActionable(entry, environment.setup),
                            onClick = { onItemClick(entry) },
                        )
                    }
                }
            }
        }
        item(key = "grant") {
            PreferenceGroup(footer = Strings.settingsPermGrantFooter()) {
                item {
                    ActionRow(
                        title = Strings.settingsPermGrantAll(),
                        summary = grantSummary(granting, result, environment.setup, fixable.size),
                        enabled = fixable.isNotEmpty() && !granting && working.isEmpty(),
                        onClick = {
                            granting = true
                            result = null
                            scope.launch {
                                val failed = grantWithRoot(context, fixable)
                                granting = false
                                result = grantResult(failed)
                            }
                        },
                    )
                }
            }
        }
    }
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
    setup: SetupState,
    fixable: Int,
): String =
    when {
        granting -> Strings.commonGranting()
        result != null -> result
        setup == SetupState.NoRoot -> Strings.settingsPermNeedsRoot()
        setup == SetupState.Checking -> Strings.settingsPermCheckingRoot()
        fixable == 0 -> Strings.settingsPermNothingToGrant()
        else -> Strings.settingsPermFixableCount(fixable)
    }

private fun grantResult(failed: Int): String =
    if (failed == 0) Strings.settingsPermAllGranted() else Strings.settingsPermFailedCount(failed)

private suspend fun grantWithRoot(context: Context, fixable: List<PermissionItem>): Int =
    withContext(Dispatchers.IO) {
        fixable
            .filterNot { entry ->
                runCatching { PermissionHealthCore.fixWithRoot(context, entry.id) }
                    .getOrDefault(false)
            }
            .size
    }

/** 打开系统设置里管 [id] 的那一页；ROM 自带的设置页打不开（比如 MIUI 的权限页）时退回应用详情页。 */
internal fun openPermissionSettings(context: Context, id: PermissionId) {
    val intent = PermissionHealth.settingsIntent(context, id) ?: return
    runCatching { context.startActivity(intent) }
        .onFailure {
            val details =
                Intent(
                    Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                    Uri.fromParts("package", context.packageName, null),
                )
            runCatching { context.startActivity(details.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
        }
}

internal suspend fun fixPermission(context: Context, id: PermissionId, tryRoot: Boolean) {
    val ok =
        tryRoot &&
            withContext(Dispatchers.IO) {
                runCatching { PermissionHealthCore.fixWithRoot(context, id) }.getOrDefault(false)
            }
    if (!ok) openPermissionSettings(context, id)
}

private fun isActionable(item: PermissionItem, setup: SetupState): Boolean =
    when (item.id) {
        PermissionId.Root -> item.status == PermissionStatus.Missing
        PermissionId.Linux ->
            setup == SetupState.NoEnvironment || item.status == PermissionStatus.Attention
        else ->
            item.status != PermissionStatus.Ready &&
                item.status != PermissionStatus.Checking &&
                (item.rootFixable || item.status != PermissionStatus.Idle)
    }

private fun opensPage(item: PermissionItem): Boolean =
    when (item.id) {
        PermissionId.Linux -> true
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
