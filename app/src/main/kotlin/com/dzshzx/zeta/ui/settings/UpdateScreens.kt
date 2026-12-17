package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.about.ZetaInfo
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.update.AppUpdates
import com.dzshzx.zeta.core.update.UpdateInstaller
import com.dzshzx.zeta.core.update.UpdateState
import com.dzshzx.zeta.core.update.UpdateStep
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.miuix.CapsuleLook
import com.dzshzx.zeta.ui.components.miuix.LoadingSpinner
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.NoticeRow
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.ProgressCapsule
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.preference.SwitchPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Composable
internal fun VersionRow(
    updates: AppUpdates,
    onOpenUpdate: () -> Unit,
    showIcon: Boolean = true,
) {
    val version = ZetaInfo.versionName
    val icon: (@Composable () -> Unit)? =
        if (showIcon) {
            { SettingsIcon(MiuixSymbolIcons.Info) }
        } else {
            null
        }
    if (!updates.enabled) {
        BasicComponent(title = Strings.commonVersion(), summary = version, startAction = icon)
        return
    }
    val state = updates.state
    BasicComponent(
        title = Strings.commonVersion(),
        summary =
            if (state is UpdateState.CheckFailed)
                "$version\n" + Strings.updateCheckFailed(state.reason)
            else version,
        startAction = icon,
        endActions = {
            when (state) {
                UpdateState.Idle -> PreferenceValue(Strings.updateCheck())
                UpdateState.Checking -> LoadingSpinner()
                UpdateState.UpToDate -> PreferenceValue(Strings.updateUpToDate())
                is UpdateState.CheckFailed -> PreferenceValue(Strings.commonRetry())
                is UpdateState.Available ->
                    PreferenceValue(
                        Strings.updateAvailable(state.manifest.versionName),
                        color = MiuixTheme.colorScheme.primary,
                    )
            }
        },
        onClick = { if (state is UpdateState.Available) onOpenUpdate() else updates.check() },
    )
}

@Composable
internal fun AutoUpdateSwitch() {
    val settings = Settings.of(LocalContext.current)
    SwitchPreference(
        title = Strings.settingsAutoCheckUpdates(),
        startAction = { SettingsIcon(MiuixSymbolIcons.Update) },
        checked = settings.autoUpdateCheck,
        onCheckedChange = { settings.autoUpdateCheck = it },
    )
}

@Composable
internal fun UpdateScreen(onBack: () -> Unit) {
    val updates = AppUpdates.get(LocalContext.current)
    LaunchedEffect(Unit) { if (updates.state == UpdateState.Idle) updates.check() }
    val available = updates.state as? UpdateState.Available
    MiuixPage(title = Strings.updateTitle(), onBack = onBack) {
        if (available == null) {
            item(key = "status") {
                PreferenceGroup {
                    item { VersionRow(updates, onOpenUpdate = {}, showIcon = false) }
                }
            }
        } else {
            item(key = "release") {
                PreferenceGroup(footer = Strings.updateInstallNote()) {
                    item { ReleaseRow(updates, available) }
                    val step = available.step
                    if (step is UpdateStep.Failed) item { FailedRow(step) }
                }
            }
            item(key = "notes") {
                PreferenceGroup(title = Strings.updateNotes()) {
                    item {
                        TextSelectionContainer(Modifier.fillMaxWidth()) {
                            StaticMarkdown(
                                content =
                                    available.manifest.notes.ifBlank { Strings.updateNoNotes() },
                                tone = MarkdownTone.Answer,
                                modifier =
                                    Modifier.fillMaxWidth()
                                        .padding(horizontal = 16.dp, vertical = 14.dp),
                            )
                        }
                    }
                }
            }
            item(key = "current") {
                PreferenceGroup {
                    item { ValueRow(Strings.updateCurrentVersion(), ZetaInfo.versionName) }
                }
            }
        }
    }
}

@Composable
private fun FailedRow(step: UpdateStep.Failed) {
    NoticeRow(
        title = step.reason,
        tone = StatusTone.Error,
        summary = if (step.retryable) null else Strings.updateNoRetry(),
    )
}

@Composable
private fun ReleaseRow(updates: AppUpdates, available: UpdateState.Available) {
    val context = LocalContext.current
    val manifest = available.manifest
    val step = available.step
    val size = formatBytes(manifest.size)
    val summary =
        when (step) {
            UpdateStep.Ready,
            is UpdateStep.Failed ->
                listOfNotNull(
                        size,
                        manifest.publishedAt
                            .take(10)
                            .takeIf { it.length == 10 }
                            ?.let { Strings.updatePublished(it) },
                    )
                    .joinToString(" · ")
            is UpdateStep.Downloading -> Strings.updateDownloading(formatBytes(step.done), size)
            UpdateStep.Verifying -> Strings.updateVerifying()
            UpdateStep.WaitingIdle -> Strings.updateWaitingIdle()
            UpdateStep.NeedsPermission -> Strings.updateNeedsPermission()
            UpdateStep.Downloaded -> Strings.updateDownloaded()
            is UpdateStep.Installing ->
                if (step.root) Strings.updateInstallingRoot() else Strings.updateInstallingSystem()
        }
    val (label, look, progress) = capsule(step, manifest.size)
    val onCapsuleClick: (() -> Unit)? =
        when (step) {
            UpdateStep.Ready -> ({ updates.start() })
            is UpdateStep.Failed -> ({
                    if (step.retryable) updates.start()
                    else openLink(context, ZetaInfo.releaseUrl(manifest.versionName))
                })
            is UpdateStep.Downloading,
            UpdateStep.WaitingIdle -> ({ updates.cancel() })
            UpdateStep.Downloaded -> ({ updates.installNow() })
            UpdateStep.NeedsPermission -> ({
                    if (UpdateInstaller.canRequestInstalls(context)) updates.installNow()
                    else UpdateInstaller.openInstallPermission(context)
                })
            UpdateStep.Verifying,
            is UpdateStep.Installing -> null
        }
    BasicComponent(
        title = "Zeta ${manifest.versionName}",
        summary = summary,
        endActions = { ProgressCapsule(label, look, progress, onCapsuleClick) },
    )
}

internal fun capsule(step: UpdateStep, size: Long): Triple<String, CapsuleLook, Float> =
    when (step) {
        UpdateStep.Ready -> Triple(Strings.updateActionUpdate(), CapsuleLook.Idle, 0f)
        is UpdateStep.Downloading -> {
            val fraction = if (size > 0L) (step.done.toFloat() / size).coerceIn(0f, 1f) else 0f
            Triple("${(fraction * 100).toInt()}%", CapsuleLook.Loading, fraction)
        }
        UpdateStep.Verifying -> Triple(Strings.updateActionVerify(), CapsuleLook.Loading, 1f)
        UpdateStep.WaitingIdle -> Triple(Strings.commonCancel(), CapsuleLook.Idle, 0f)
        UpdateStep.NeedsPermission -> Triple(Strings.updateActionAllow(), CapsuleLook.Idle, 0f)
        UpdateStep.Downloaded -> Triple(Strings.updateActionInstall(), CapsuleLook.Idle, 0f)
        is UpdateStep.Installing -> Triple(Strings.updateActionInstall(), CapsuleLook.Loading, 1f)
        is UpdateStep.Failed ->
            Triple(
                if (step.retryable) Strings.commonRetry() else Strings.updateActionReleasePage(),
                CapsuleLook.Idle,
                0f,
            )
    }
