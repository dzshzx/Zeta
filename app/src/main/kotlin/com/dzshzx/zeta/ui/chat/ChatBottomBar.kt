package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ComposerDraft
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.EarlierState
import com.dzshzx.zeta.core.FileUpload
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.ui.components.DynamicInsetPadding
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalDrafts
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.miuix.BottomBarVerticalPadding
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.EdgeBarHost
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.barSafeWithImeInsets
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import java.util.UUID
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private const val DraftSaveDelayMs = 600L

@Composable
internal fun ConversationBottomOverlay(
    conversation: Conversation,
    hasItems: Boolean,
    draft: ComposerDraft,
    actions: MessageActions,
    follow: FollowBottom,
    prompts: PromptsUi,
    pathAttach: PathAttach,
    pickers: AttachmentPickers,
    sink: IntakeSink,
    find: ChatFindState,
    paneOpen: Boolean,
    flow: ChatFlowState,
    composerFocus: FocusRequester,
    onOpenClaudeConfig: ((Conversation, ClaudeConfigCommand) -> Unit)?,
    backToBottom: BackToBottomOverlayState,
) {
    val pending = conversation.pending
    val promptMinimized = flow.isPromptMinimized(pending)
    if (
        pending != null &&
            !promptMinimized &&
            !paneOpen &&
            !find.active &&
            !conversation.blockedByExternal
    ) {
        return
    }
    val bottomInsets =
        if (paneOpen) {
            barSafeInsets().only(WindowInsetsSides.Bottom)
        } else {
            barSafeWithImeInsets().only(WindowInsetsSides.Bottom)
        }
    Box(modifier = Modifier.fillMaxWidth().bottomEdgeFade()) {
        EdgeBarHost {
            val bottomModifier =
                Modifier.onSizeChanged { backToBottom.bottomBarHeightPx = it.height }
                    .windowInsetsPadding(bottomInsets)
                    .windowInsetsPadding(
                        barSafeInsets().only(WindowInsetsSides.Horizontal),
                    )
                    .padding(
                        start = CardGroupHorizontalPadding,
                        end = CardGroupHorizontalPadding,
                        top = 4.dp,
                        bottom = BottomBarVerticalPadding,
                    )
            when {
                find.active ->
                    ChatFindBar(
                        find = find,
                        earlierLeft = conversation.skippedHistory,
                        earlierProblem =
                            (conversation.earlierState as? EarlierState.Failed)?.message,
                        modifier = bottomModifier,
                        backEnabled = !paneOpen,
                    )
                conversation.blockedByExternal ->
                    ExternalSessionNotice(conversation, modifier = bottomModifier)
                pending != null && !pending.asyncQuestion ->
                    PendingPromptBar(
                        prompt = pending,
                        onExpand = { flow.expandPrompt(pending) },
                        modifier = bottomModifier,
                    )
                else ->
                    ConversationInput(
                        conversation = conversation,
                        hasItems = hasItems,
                        draft = draft,
                        actions = actions,
                        follow = follow,
                        prompts = prompts,
                        pathAttach = pathAttach,
                        flow = flow,
                        onPickImages = pickers.pickImages,
                        onTakePhoto = pickers.takePhoto,
                        onPickFiles = pickers.pickFiles,
                        onRemoveFile = sink::remove,
                        composerFocus = composerFocus,
                        onOpenClaudeConfig = onOpenClaudeConfig,
                        onTransientLaneHeight = { backToBottom.transientLaneHeightPx = it },
                        modifier = bottomModifier,
                    )
            }
        }
    }
}

@Composable
private fun ConversationInput(
    conversation: Conversation,
    hasItems: Boolean,
    draft: ComposerDraft,
    actions: MessageActions,
    follow: FollowBottom,
    prompts: PromptsUi,
    pathAttach: PathAttach,
    flow: ChatFlowState,
    onPickImages: () -> Unit,
    onTakePhoto: () -> Unit,
    onPickFiles: () -> Unit,
    onRemoveFile: (FileUpload) -> Unit,
    composerFocus: FocusRequester,
    onOpenClaudeConfig: ((Conversation, ClaudeConfigCommand) -> Unit)?,
    onTransientLaneHeight: (Int) -> Unit = {},
    modifier: Modifier = Modifier,
) {
    val deviceSettings = LocalDeviceSettings.current
    val drafts = LocalDrafts.current
    val bridge = LocalHubBridge.current
    val scope = rememberCoroutineScope()
    val input = draft.input
    val attachments = draft.attachments
    val uploads = draft.uploads
    Column(modifier = modifier) {
        val hostCpu = rememberHostCpu(conversation.backend, active = hasItems)
        ComposerStatusLane(
            conversation = conversation,
            follow = follow,
            flow = flow,
            modifier = Modifier.padding(bottom = 6.dp),
            onTransientHeightPx = onTransientLaneHeight,
        )
        actions.editing?.let {
            EditStrip(
                it,
                onCancel = actions::cancelEdit,
                modifier = Modifier.padding(bottom = 6.dp),
            )
        }
        QueueStrip(
            queued = conversation.queued,
            steering = conversation.steering,
            waitNote = { conversation.turnActivity?.queueNote },
            onSteer = conversation::steerNow,
            onRecall = { conversation.cancelQueued(it.uuid, recall = true) },
            onRemove = { conversation.cancelQueued(it.uuid, recall = false) },
            modifier = Modifier.padding(bottom = 6.dp),
        )
        conversation.pending
            ?.takeIf { it.asyncQuestion }
            ?.let { question ->
                PendingPromptBar(
                    question,
                    onExpand = { flow.expandPrompt(question) },
                    modifier = Modifier.padding(bottom = 6.dp),
                )
            }
        val voice = rememberHoldToTalk()
        val openConfig = onOpenClaudeConfig?.takeIf { actions.editing == null }
        val slashController =
            rememberHubSlash(
                conversation = conversation,
                input = input,
                allowSettings = openConfig != null,
                bridge = bridge,
            )
        Composer(
            state = input,
            busy = conversation.busy,
            enabled = !conversation.loadingHistory && !conversation.rewinding,
            attachments = attachments,
            files = uploads,
            slash = slashController.state,
            onPickSlash = slashController.onPick,
            onPickImages = onPickImages,
            onTakePhoto = onTakePhoto,
            onPickFiles = onPickFiles,
            onPickFolder = pathAttach::openFolder.takeIf { conversation.backend == Backends.LOCAL },
            onEnterPath = pathAttach::openPath,
            onOpenPrompts = prompts::open,
            onRemoveAttachment = { attachments.remove(it) },
            onRemoveFile = onRemoveFile,
            onSend = { text ->
                sendDraft(
                    text,
                    drafts,
                    conversation,
                    draft,
                    actions,
                    follow,
                    openConfig,
                    bridge,
                    scope,
                    flow,
                )
            },
            onStop = conversation::interrupt,
            harness = conversation.harness,
            tools = {
                val shownMode = conversation.shownPermissionMode
                val shownModeLabel = conversation.permissionModeLabel
                PermissionModeChip(
                    harness = conversation.harness,
                    mode = shownMode,
                    modes = conversation.permissionModes,
                    allowAll = conversation.allowAll,
                    onChange = conversation::choosePermissionMode,
                    onAllowAll = conversation::setAllowAll,
                    permissions = conversation.permissions,
                    onPermission = conversation::togglePermission,
                    modeLabel = shownModeLabel,
                )
                if (hasItems) ModelButton(conversation)
                EffortChip(
                    effort = conversation.appliedEffort,
                    modes = conversation.effortModes,
                    enabled = !conversation.loadingHistory,
                    allowed = conversation.effortLevels.orEmpty(),
                    onChange = conversation::chooseEffort,
                    ultracode = conversation.ultracode,
                    onUltracode = conversation::setUltracode,
                    speed = conversation.speed,
                    onSpeed = conversation::chooseSpeed,
                )
                UsageButton(conversation.usage, onClick = flow::openUsage)
                if (hasItems && !LocalComposerNarrow.current)
                    HostCpuButton({ hostCpu.value }, onClick = flow::openHostCpu)
            },
            voice = voice,
            focus = composerFocus,
        )
        val viewingCpu = flow.overlay is ChatOverlay.HostCpu
        val viewingUsage = flow.overlay is ChatOverlay.Usage
        HostCpuDialog(
            visible = viewingCpu,
            host = deviceSettings.backendName(conversation.backend),
            cpu = { hostCpu.value },
            onDismissRequest = { flow.dismissIf<ChatOverlay.HostCpu>() },
        )
        UsageDialog(
            visible = viewingUsage,
            usage = conversation.usage,
            canCompact = !conversation.busy && !conversation.loadingHistory && hasItems,
            onCompact = conversation::compact,
            onDismissRequest = { flow.dismissIf<ChatOverlay.Usage>() },
            quota = {
                QuotaDialogSection(
                    backend = conversation.backend,
                    visible = viewingUsage,
                    harness = conversation.harness,
                    onRelogin = flow::openRelogin,
                )
            },
        )
    }
}

@Composable
private fun Modifier.bottomEdgeFade(): Modifier {
    val surface = baseSurfaceColor()
    val ime = WindowInsets.ime
    val navBars = WindowInsets.navigationBars
    return drawWithCache {
        val fadeHeight = (navBars.getBottom(this) + 48.dp.toPx()).coerceAtMost(size.height)
        val top = size.height - fadeHeight
        val brush =
            if (fadeHeight > 0f) {
                Brush.verticalGradient(
                    0f to Color.Transparent,
                    0.72f to surface.copy(alpha = 0.92f),
                    1f to surface,
                    startY = top,
                    endY = size.height,
                )
            } else null
        onDrawBehind {
            if (brush == null || ime.getBottom(this) > 0) return@onDrawBehind
            drawRect(brush = brush, topLeft = Offset(0f, top), size = Size(size.width, fadeHeight))
        }
    }
}

@Composable
internal fun rememberBottomBarPadding(
    base: PaddingValues,
    topExtra: Dp = 0.dp,
    bottomExtra: Dp = 0.dp,
    bottomPx: Int,
): PaddingValues {
    val density = LocalDensity.current
    return remember(base, topExtra, bottomExtra, bottomPx, density) {
        DynamicInsetPadding(
            density = density,
            base = base,
            topExtra = topExtra,
            bottomExtra = bottomExtra,
            bottomPx = { bottomPx },
        )
    }
}

private data class DraftSendSnapshot(
    val images: List<Attachment>,
    val files: List<String>,
    val attachmentCount: Int,
    val attachments: List<Attachment>,
    val uploads: List<FileUpload>,
) {
    companion object {
        fun capture(draft: ComposerDraft): DraftSendSnapshot =
            DraftSendSnapshot(
                images = draft.outgoingImages(),
                files = draft.outgoingFiles(),
                attachmentCount = draft.attachments.size + draft.uploads.size,
                attachments = draft.attachments.toList(),
                uploads = draft.uploads.toList(),
            )
    }
}

private fun sendDraft(
    text: String,
    drafts: ComposerDrafts,
    conversation: Conversation,
    draft: ComposerDraft,
    actions: MessageActions,
    follow: FollowBottom,
    openConfig: ((Conversation, ClaudeConfigCommand) -> Unit)?,
    bridge: HubBridge?,
    scope: CoroutineScope,
    flow: ChatFlowState,
) {
    if (openConfig != null && text.trimStart().startsWith("/")) {
        sendSlashCandidate(
            text = text,
            drafts = drafts,
            conversation = conversation,
            draft = draft,
            actions = actions,
            follow = follow,
            openConfig = openConfig,
            bridge = bridge,
            scope = scope,
            flow = flow,
        )
        return
    }
    dispatchSendDraft(text, drafts, conversation, draft, actions, follow, flow)
}

private fun sendSlashCandidate(
    text: String,
    drafts: ComposerDrafts,
    conversation: Conversation,
    draft: ComposerDraft,
    actions: MessageActions,
    follow: FollowBottom,
    openConfig: (Conversation, ClaudeConfigCommand) -> Unit,
    bridge: HubBridge?,
    scope: CoroutineScope,
    flow: ChatFlowState,
) {
    val harness = conversation.harness
    if (bridge == null) {
        val target = ClaudeConfigCommand.fallback(text, harness)
        if (target != null) {
            drafts.save(draft)
            openConfig(conversation, target)
            return
        }
        dispatchSendDraft(text, drafts, conversation, draft, actions, follow, flow)
        return
    }
    val convId = bridge.convIdOf(conversation)
    val snap = DraftSendSnapshot.capture(draft)
    scope.launch(start = CoroutineStart.UNDISPATCHED) {
        withContext(NonCancellable) {
            val raw =
                withContext(Dispatchers.IO) {
                    bridge.composer.resolveSettingsCommand(
                        convId = convId,
                        text = text,
                        editing = false,
                        harness = harness,
                    )
                }
            val target =
                if (raw != null) ClaudeConfigCommand.fromHubName(raw)
                else ClaudeConfigCommand.fallback(text, harness)
            if (target != null) {
                drafts.save(draft)
                if (scope.isActive) openConfig(conversation, target)
            } else {
                sendCapturedDraft(text, snap, drafts, conversation, draft, follow, scope, flow)
            }
        }
    }
}

private fun sendCapturedDraft(
    text: String,
    snap: DraftSendSnapshot,
    drafts: ComposerDrafts,
    conversation: Conversation,
    draft: ComposerDraft,
    follow: FollowBottom,
    scope: CoroutineScope,
    flow: ChatFlowState,
) {
    if (scope.isActive) follow.resume()
    conversation.send(
        text = text,
        attachments = snap.images,
        files = snap.files,
        attachmentCount = snap.attachmentCount,
        onConfirmEnd = flow::openEndConfirm,
    )
    draft.attachments.removeAll(snap.attachments)
    draft.uploads.removeAll(snap.uploads)
    drafts.save(draft, cleared = draft.isEmpty())
}

private fun dispatchSendDraft(
    text: String,
    drafts: ComposerDrafts,
    conversation: Conversation,
    draft: ComposerDraft,
    actions: MessageActions,
    follow: FollowBottom,
    flow: ChatFlowState,
) {
    val images = draft.outgoingImages()
    val files = draft.outgoingFiles()
    follow.resume()
    if (actions.editing == null) {
        conversation.send(
            text = text,
            attachments = images,
            files = files,
            attachmentCount = draft.attachments.size + draft.uploads.size,
            onConfirmEnd = flow::openEndConfirm,
        )
    } else if (!actions.submitEdit(text, images, files)) {
        draft.input.setTextAndPlaceCursorAtEnd(text)
        return
    }
    draft.attachments.clear()
    draft.uploads.clear()
    drafts.save(draft, cleared = true)
}

@Composable
internal fun SaveDraft(drafts: ComposerDrafts, draft: ComposerDraft, actions: MessageActions) {
    LaunchedEffect(draft) {
        snapshotFlow {
                if (actions.editing != null) null
                else
                    listOf(
                        draft.input.text.toString(),
                        draft.attachments.map { it.id },
                        draft.uploads.map { it.path to it.failed },
                    )
            }
            .drop(1)
            .collectLatest { shape ->
                if (shape == null) return@collectLatest
                delay(DraftSaveDelayMs)
                drafts.save(draft)
            }
    }
    DisposableEffect(draft) {
        onDispose {
            actions.cancelEdit()
            drafts.save(draft)
        }
    }
}

fun MutableList<FileUpload>.addPath(path: String) {
    if (none { it.path == path })
        add(
            FileUpload(UUID.randomUUID().toString(), AttachedPaths.label(path)).also {
                it.path = path
            },
        )
}
