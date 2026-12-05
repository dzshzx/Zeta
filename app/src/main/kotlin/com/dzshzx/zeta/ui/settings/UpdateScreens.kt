package com.dzshzx.zeta.ui.settings

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.about.ZetaInfo
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.core.update.AppUpdates
import com.dzshzx.zeta.core.update.UpdateInstaller
import com.dzshzx.zeta.core.update.UpdateState
import com.dzshzx.zeta.core.update.UpdateStep
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.miuix.LoadingSpinner
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.NoticeRow
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.SettingsIcon
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import top.yukonga.miuix.kmp.basic.BasicComponent
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.preference.SwitchPreference
import top.yukonga.miuix.kmp.theme.MiuixTheme

/** 「关于」里的版本一行：正式版点它检查更新，右边写结果（没查成时写「重试」，原因在版本号下面）；有新版本时点它进「版本更新」页。 不检查更新的包（测试版、别人自己编的）只显示版本。 */
@Composable
internal fun VersionRow(updates: AppUpdates, onOpenUpdate: () -> Unit) {
    val version = ZetaInfo.versionName
    val icon = @Composable { SettingsIcon(MiuixSymbolIcons.Info) }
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
                // 没查成：原因写在版本号下面，右边是点了做什么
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

/** 「关于」里的自动检查更新开关（只有检查更新的包才有这一行）。 */
@Composable
internal fun AutoUpdateSwitch(hub: ConversationHub) {
    SwitchPreference(
        title = Strings.settingsAutoCheckUpdates(),
        startAction = { SettingsIcon(MiuixSymbolIcons.Update) },
        checked = hub.autoUpdateCheck,
        onCheckedChange = { hub.setAutoUpdateCheck(it) },
    )
}

/** 「版本更新」：新版本的版本号、大小，右边的胶囊按钮管下载、核对、安装（下载中显示进度），下面是更新说明。 从通知点进来时这个进程可能还没查过，就先查一次。 */
@Composable
internal fun UpdateScreen(onBack: () -> Unit) {
    val updates = AppUpdates.get(LocalContext.current)
    LaunchedEffect(Unit) { if (updates.state == UpdateState.Idle) updates.check() }
    val available = updates.state as? UpdateState.Available
    MiuixPage(title = Strings.updateTitle(), onBack = onBack) {
        if (available == null) {
            item(key = "status") {
                PreferenceGroup { item { VersionRow(updates, onOpenUpdate = {}) } }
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
                        StaticMarkdown(
                            content = available.manifest.notes.ifBlank { Strings.updateNoNotes() },
                            tone = MarkdownTone.Answer,
                            modifier =
                                Modifier.fillMaxWidth()
                                    .padding(horizontal = 16.dp, vertical = 14.dp),
                        )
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

/** 没走下去的原因；重试也没用时下面一句说怎么办（新版本一行的胶囊这时打开发布页）。 */
@Composable
private fun FailedRow(step: UpdateStep.Failed) {
    NoticeRow(
        title = step.reason,
        tone = StatusTone.Error,
        summary = if (step.retryable) null else Strings.updateNoRetry(),
    )
}

/**
 * 新版本一行：标题是版本号，说明随步骤变；失败时说明照常写大小和日期，原因在下面一行出错提示里，胶囊变成「重试」（重试也没用时是「发布页」，打开这个版本的发布页）。右边胶囊按钮的字和进度见
 * [capsule]。
 */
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

/** 胶囊按钮的字（两个字放得下）、样子和进度：点了做什么见 [ReleaseRow]。 */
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

/** 进度胶囊的样子：空闲（主题色淡底主题色字）、进行中（按进度从左往右填主题色）。 */
internal enum class CapsuleLook {
    Idle,
    Loading,
}

/**
 * 新版本一行右边的胶囊按钮：两个字或百分比，进行中时从左往右按 [progress] 填主题色。字画两层：底下一层主题色，上面一层白字只露出填了色的那一截，
 * 填充边线压在字中间时，左右两半各自看得清。
 */
@Composable
internal fun ProgressCapsule(
    text: String,
    look: CapsuleLook,
    progress: Float,
    onClick: (() -> Unit)?,
) {
    val colors = MiuixTheme.colorScheme
    val filled = if (look == CapsuleLook.Loading) progress else 0f
    val clickModifier =
        if (onClick != null) Modifier.clickable(role = Role.Button, onClick = onClick) else Modifier
    Box(
        Modifier.widthIn(min = 72.dp)
            .height(32.dp)
            .clip(CircleShape)
            .background(colors.tertiaryContainer)
            .drawBehind {
                drawRect(colors.primary, size = size.copy(width = size.width * filled))
            }
            .then(clickModifier),
        contentAlignment = Alignment.Center,
    ) {
        CapsuleText(text, colors.primary)
        if (filled > 0f) {
            Box(
                Modifier.matchParentSize()
                    .clearAndSetSemantics {}
                    .drawWithContent {
                        clipRect(right = size.width * filled) {
                            this@drawWithContent.drawContent()
                        }
                    },
                contentAlignment = Alignment.Center,
            ) {
                CapsuleText(text, colors.onPrimary)
            }
        }
    }
}

@Composable
private fun CapsuleText(text: String, color: Color) {
    Text(
        text = text,
        modifier = Modifier.padding(horizontal = 14.dp),
        style = MiuixTheme.textStyles.button,
        color = color,
        maxLines = 1,
    )
}
