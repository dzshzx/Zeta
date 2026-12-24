package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.isTraversalGroup
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.conv.TurnActivity
import com.dzshzx.zeta.core.formatElapsed
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.InlineTrailingVisibility
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.StatusDot
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaMotion
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.foldEnter
import com.dzshzx.zeta.ui.components.foldExit
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LabelPill
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageTopBar
import com.dzshzx.zeta.ui.components.miuix.TopBarMoreMenu
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.rememberNow
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.layout.rememberWindowLayout
import com.dzshzx.zeta.ui.pane.HostSwitcher
import com.dzshzx.zeta.ui.settings.harnessBadge
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal fun shouldShowHostSwitcher(conversation: Conversation, usable: Boolean): Boolean =
    usable && conversation.notStarted && !conversation.loadingHistory

@Composable
internal fun ChatTopBarTitle(conversation: Conversation, usable: Boolean, lane: Boolean) {
    val showSwitcher = whileStarted { shouldShowHostSwitcher(conversation, usable) }
    if (showSwitcher) {
        HostSwitcher()
    } else {
        ChatHeader(conversation = conversation, lane = lane)
    }
}

@Composable
internal fun ChatTopBar(
    listState: LazyListState?,
    onOpenPane: (() -> Unit)?,
    onNewChat: () -> Unit,
    onEnd: (() -> Unit)?,
    onOpenSettings: () -> Unit,
    onFind: (() -> Unit)?,
    onLaunch: (() -> Unit)?,
    launchActive: Boolean,
    backgroundCount: Int?,
    onBackground: () -> Unit,
    artifactCount: Int,
    onArtifacts: () -> Unit,
    onCopyLink: (() -> Unit)?,
    offline: Boolean = false,
    offlineReason: String = "",
    offlineSinceMs: Long = 0L,
    onReconnect: (() -> Unit)? = null,
    title: @Composable () -> Unit,
) {
    val isContentScrolled = remember(listState) { { listState?.canScrollBackward == true } }
    PageTopBar(
        title = "",
        isContentScrolled = isContentScrolled,
        modifier = Modifier.semantics { isTraversalGroup = true },
        centeredTitle = true,
        navigationIcon = {
            onOpenPane?.let {
                IconActionButton(
                    MiuixSymbolIcons.Sidebar,
                    Strings.chatHistory(),
                    onClick = it,
                )
            }
        },
        actions = {
            val lang = UiLanguage.current
            val entries =
                remember(
                    lang,
                    onNewChat,
                    onEnd,
                    onOpenSettings,
                    onFind,
                    onLaunch,
                    launchActive,
                    backgroundCount,
                    onBackground,
                    artifactCount,
                    onArtifacts,
                    onCopyLink,
                ) {
                    overflowEntries(
                        onNewChat = onNewChat,
                        onEnd = onEnd,
                        onOpenSettings = onOpenSettings,
                        onFind = onFind,
                        onLaunch = onLaunch,
                        launchActive = launchActive,
                        backgroundCount = backgroundCount,
                        onBackground = onBackground,
                        artifactCount = artifactCount,
                        onArtifacts = onArtifacts,
                        onCopyLink = onCopyLink,
                    )
                }
            TopBarMoreMenu(entries)
        },
        bottomContent = {
            val showOffline = offline && onReconnect != null
            val retainedReconnect = rememberRetained(onReconnect.takeIf { showOffline })
            val retainedReason = rememberRetained(offlineReason.takeIf { showOffline }) ?: ""
            val retainedSince = rememberRetained(offlineSinceMs.takeIf { showOffline }) ?: 0L
            AnimatedVisibility(
                visible = showOffline,
                enter = foldEnter(Alignment.Top),
                exit = foldExit(Alignment.Top),
                label = "offline-reconnect-strip",
            ) {
                retainedReconnect?.let { reconnect ->
                    OfflineReconnectStrip(
                        reason = if (showOffline) offlineReason else retainedReason,
                        offlineSinceMs = if (showOffline) offlineSinceMs else retainedSince,
                        onReconnect = reconnect,
                    )
                }
            }
        },
        titleContent = title,
    )
}

@Composable
internal fun OfflineReconnectStrip(
    reason: String,
    offlineSinceMs: Long,
    onReconnect: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val elapsedText =
        if (offlineSinceMs > 0L) {
            val ms = (rememberNow() - offlineSinceMs).coerceAtLeast(0L)
            Strings.chatOfflineElapsed(formatElapsed(ms))
        } else {
            null
        }
    Row(
        modifier =
            modifier
                .fillMaxWidth()
                .padding(horizontal = CardGroupHorizontalPadding, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        StatusDot(tone = StatusTone.Warning, breathing = false)
        Spacer(Modifier.width(8.dp))
        Row(
            modifier = Modifier.weight(1f),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (reason.isNotBlank()) {
                Text(
                    text = reason,
                    style = MiuixTheme.textStyles.footnote1.copy(fontFeatureSettings = "tnum"),
                    color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier =
                        Modifier.weight(1f, fill = false).semantics {
                            liveRegion = LiveRegionMode.Polite
                        },
                )
            }
            if (elapsedText != null) {
                Text(
                    text = if (reason.isNotBlank()) " · $elapsedText" else elapsedText,
                    style = MiuixTheme.textStyles.footnote1.copy(fontFeatureSettings = "tnum"),
                    color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        Spacer(Modifier.width(8.dp))
        LabelPill(
            text = Strings.chatReconnect(),
            icon = MiuixSymbolIcons.Refresh,
            onClick = onReconnect,
        )
    }
}

@Immutable
private data class ChatHeaderSnapshot(
    val title: String,
    val staticSubtitle: String,
    val liveActivity: TurnActivity?,
)

@Composable
private fun ChatHeader(conversation: Conversation, lane: Boolean) {
    val deviceSettings = LocalDeviceSettings.current
    val colors = MiuixTheme.colorScheme
    val compactLandscape = rememberWindowLayout().isLandscapeCompact
    val header = whileStarted {
        val liveActivity =
            conversation.turnActivity?.takeIf {
                !lane && conversation.busy && it.prominent && it.text.isNotEmpty()
            }
        val harness = conversation.harness
        val host =
            deviceSettings.backendName(conversation.backend).takeIf {
                conversation.backend.isNotEmpty()
            }
        val modelName = conversation.shownModelName
        val titled = !conversation.untitled
        val title =
            if (titled) conversation.title else "${Harnesses.shortTitle(harness)} · $modelName"
        val staticSubtitle =
            when {
                lane -> ""
                titled -> listOfNotNull(host, harnessBadge(harness), modelName).joinToString(" · ")
                else -> host.orEmpty()
            }
        ChatHeaderSnapshot(title, staticSubtitle, liveActivity)
    }
    if (compactLandscape) {
        val compactTitle =
            if (header.staticSubtitle.isNotEmpty()) "${header.title} · ${header.staticSubtitle}"
            else header.title
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.padding(horizontal = 8.dp),
        ) {
            Text(
                text = compactTitle,
                style = MiuixTheme.textStyles.headline2,
                fontWeight = ZetaFontWeight.PageTitle,
                color = colors.onBackground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false).semantics { heading() },
            )
            val retainedAct = rememberRetained(header.liveActivity)
            InlineTrailingVisibility(
                visible = header.liveActivity != null,
                expandFrom = Alignment.End,
                label = "chat-topbar-live-compact",
            ) {
                retainedAct?.let { act ->
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Spacer(Modifier.width(ZetaSpacing.Sm))
                        LiveTurnSubtitleRow(act)
                    }
                }
            }
        }
        return
    }
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        modifier = Modifier.padding(horizontal = 10.dp, vertical = 3.dp),
    ) {
        Text(
            text = header.title,
            modifier = Modifier.semantics { heading() },
            style = MiuixTheme.textStyles.headline2,
            fontWeight = ZetaFontWeight.PageTitle,
            color = colors.onBackground,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        ChatHeaderSubtitle(
            liveActivity = header.liveActivity,
            staticSubtitle = header.staticSubtitle,
        )
    }
}

@Composable
private fun ChatHeaderSubtitle(liveActivity: TurnActivity?, staticSubtitle: String) {
    Box(contentAlignment = Alignment.Center) {
        Row(Modifier.drawWithContent {}, verticalAlignment = Alignment.CenterVertically) {
            StatusDot(tone = StatusTone.Running, breathing = false)
            Text(text = " ", style = MiuixTheme.textStyles.footnote2)
        }
        ChatHeaderSubtitleContent(liveActivity, staticSubtitle)
    }
}

@Composable
private fun ChatHeaderSubtitleContent(liveActivity: TurnActivity?, staticSubtitle: String) {
    AnimatedContent(
        targetState = liveActivity,
        contentKey = { it != null },
        transitionSpec = {
            (fadeIn(ZetaMotion.EffectsFast) togetherWith fadeOut(ZetaMotion.EffectsFast)).using(
                SizeTransform(clip = false),
            )
        },
        label = "chat-header-subtitle",
    ) { act ->
        if (act != null) {
            LiveTurnSubtitleRow(act)
        } else {
            StaticModelSubtitleRow(staticSubtitle)
        }
    }
}

@Composable
private fun LiveTurnSubtitleRow(act: TurnActivity) {
    val waiting = act.kind == "prompt"
    val tone = if (waiting) StatusTone.Warning else StatusTone.Running
    val textColor = statusTextColor(tone)
    Row(verticalAlignment = Alignment.CenterVertically) {
        StatusDot(tone = tone, breathing = !waiting)
        Spacer(Modifier.width(5.dp))
        Text(
            text = act.text,
            style = MiuixTheme.textStyles.footnote2,
            fontWeight = ZetaFontWeight.Label,
            color = textColor,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier =
                Modifier.weight(1f, fill = false).semantics {
                    liveRegion = LiveRegionMode.Polite
                },
        )
        if (!waiting && act.startedAt > 0L) {
            TopBarElapsedLabel(act.startedAt, textColor)
        }
    }
}

@Composable
private fun TopBarElapsedLabel(startedAt: Long, color: Color) {
    val ms = (rememberNow() - startedAt).coerceAtLeast(0L)
    Text(
        text = " · ${formatElapsed(ms)}",
        style = MiuixTheme.textStyles.footnote2.copy(fontFeatureSettings = "tnum"),
        fontWeight = ZetaFontWeight.Label,
        color = color,
        maxLines = 1,
        softWrap = false,
        overflow = TextOverflow.Ellipsis,
    )
}

@Composable
private fun StaticModelSubtitleRow(staticSubtitle: String) {
    if (staticSubtitle.isEmpty()) return
    Text(
        text = staticSubtitle,
        style = MiuixTheme.textStyles.footnote2,
        color = MiuixTheme.colorScheme.onSurfaceVariantSummary,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
    )
}

private fun overflowEntries(
    onNewChat: () -> Unit,
    onEnd: (() -> Unit)?,
    onOpenSettings: () -> Unit,
    onFind: (() -> Unit)?,
    onLaunch: (() -> Unit)?,
    launchActive: Boolean,
    backgroundCount: Int?,
    onBackground: () -> Unit,
    artifactCount: Int,
    onArtifacts: () -> Unit,
    onCopyLink: (() -> Unit)?,
): List<MenuEntry> =
    listOf(
        MenuEntry(
            items =
                listOfNotNull(
                    MenuItem(Strings.chatNewChat(), MiuixSymbolIcons.NewMessage, onNewChat),
                    onEnd?.let { MenuItem(Strings.chatEndChat(), ZetaIcons.Exit, it) },
                    MenuItem(
                        Strings.chatFindInChat(),
                        MiuixSymbolIcons.Search,
                        { onFind?.invoke() },
                        enabled = onFind != null,
                    ),
                    onLaunch?.let {
                        MenuItem(
                            text = Strings.composerLaunch(),
                            icon = MiuixSymbolIcons.Tune,
                            onClick = it,
                            selected = launchActive,
                        )
                    },
                    backgroundCount?.let {
                        MenuItem(
                            Strings.chatStatusTabAgents(it),
                            MiuixSymbolIcons.MindMap,
                            onBackground,
                        )
                    },
                    MenuItem(
                            Strings.chatArtifactsCount(artifactCount),
                            MiuixSymbolIcons.Folder,
                            onArtifacts,
                        )
                        .takeIf { artifactCount > 0 },
                    onCopyLink?.let {
                        MenuItem(Strings.chatCopySessionLink(), MiuixSymbolIcons.Link, it)
                    },
                    MenuItem(Strings.chatSettings(), MiuixSymbolIcons.Settings, onOpenSettings),
                ),
        ),
    )
