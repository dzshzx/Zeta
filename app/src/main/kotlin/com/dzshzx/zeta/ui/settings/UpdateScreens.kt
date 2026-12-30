package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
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
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.miuix.ActionPill
import com.dzshzx.zeta.ui.components.miuix.LoadingSpinner
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.NoticeRow
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.components.miuix.SwitchPreference
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.LinearProgressIndicator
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
                                        .padding(
                                            horizontal = ZetaSpacing.Lg,
                                            vertical = ZetaSpacing.MdPlus,
                                        ),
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
    val fraction =
        if (step is UpdateStep.Downloading) downloadFraction(step.done, manifest.size) else 0f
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
            is UpdateStep.Downloading -> {
                val percent = (fraction * 100).toInt()
                "${Strings.updateDownloading(formatBytes(step.done), size)} · $percent%"
            }
            UpdateStep.Verifying -> Strings.updateVerifying()
            UpdateStep.WaitingIdle -> Strings.updateWaitingIdle()
            UpdateStep.NeedsPermission -> Strings.updateNeedsPermission()
            UpdateStep.Downloaded -> Strings.updateDownloaded()
            is UpdateStep.Installing ->
                if (step.root) Strings.updateInstallingRoot() else Strings.updateInstallingSystem()
        }
    BasicComponent(
        title = "Zeta ${manifest.versionName}",
        summary = summary,
        endActions = {
            when (step) {
                UpdateStep.Ready ->
                    ActionPill(
                        text = Strings.updateActionUpdate(),
                        primary = true,
                        onClick = updates::start,
                    )
                is UpdateStep.Downloading,
                UpdateStep.WaitingIdle ->
                    ActionPill(text = Strings.commonCancel(), onClick = updates::cancel)
                UpdateStep.Verifying,
                is UpdateStep.Installing -> LoadingSpinner()
                UpdateStep.NeedsPermission ->
                    ActionPill(
                        text = Strings.updateActionAllow(),
                        primary = true,
                        onClick = {
                            if (UpdateInstaller.canRequestInstalls(context)) updates.installNow()
                            else UpdateInstaller.openInstallPermission(context)
                        },
                    )
                UpdateStep.Downloaded ->
                    ActionPill(
                        text = Strings.updateActionInstall(),
                        primary = true,
                        onClick = updates::installNow,
                    )
                is UpdateStep.Failed ->
                    ActionPill(
                        text =
                            if (step.retryable) Strings.commonRetry()
                            else Strings.updateActionReleasePage(),
                        primary = true,
                        onClick = {
                            if (step.retryable) updates.start()
                            else openLink(context, ZetaInfo.releaseUrl(manifest.versionName))
                        },
                    )
            }
        },
        bottomAction =
            if (step is UpdateStep.Downloading) {
                {
                    LinearProgressIndicator(
                        progress = { fraction },
                        modifier =
                            Modifier.semantics {
                                progressBarRangeInfo =
                                    ProgressBarRangeInfo(fraction.coerceIn(0f, 1f), 0f..1f)
                            },
                    )
                }
            } else null,
    )
}

internal fun downloadFraction(done: Long, size: Long): Float =
    if (size > 0L) (done.toFloat() / size).coerceIn(0f, 1f) else 0f
