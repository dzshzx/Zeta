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
import androidx.compose.runtime.Stable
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
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.AttachedPaths
import com.dzshzx.zeta.core.Attachment
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ComposerDraft
import com.dzshzx.zeta.core.ComposerDrafts
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.EarlierState
import com.dzshzx.zeta.core.FileUpload
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.ui.components.LocalDeviceSettings
import com.dzshzx.zeta.ui.components.LocalDrafts
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.miuix.BottomBarVerticalPadding
import com.dzshzx.zeta.ui.components.miuix.CardGroupHorizontalPadding
import com.dzshzx.zeta.ui.components.miuix.EdgeBarBackdropHost
import com.dzshzx.zeta.ui.components.miuix.PageLayerBackdrop
import com.dzshzx.zeta.ui.components.miuix.barSafeInsets
import com.dzshzx.zeta.ui.components.miuix.barSafeWithImeInsets
import com.dzshzx.zeta.ui.components.miuix.baseSurfaceColor
import com.dzshzx.zeta.ui.components.miuix.bottomBarGlass
import com.dzshzx.zeta.ui.components.miuix.rememberEdgeBarGlass
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.tasks.BackgroundTaskStrip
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

/** 停手这么久后把草稿存盘。 */
private const val DraftSaveDelayMs = 600L

/** 叠在 pageBlurSource 外面的底部容器：查找栏、外部会话卡、待回应收起条或输入区；毛玻璃关闭时垫底部渐隐兜底。 */
@Composable
internal fun ConversationBottomOverlay(
    conversation: Conversation,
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
    onOpenTasks: (String) -> Unit,
    onOpenSwarm: (String) -> Unit,
    onOpenAgentTree: (String) -> Unit,
    composerFocus: FocusRequester,
    onOpenClaudeConfig: ((Conversation, ClaudeConfigCommand) -> Unit)?,
    backToBottom: BackToBottomOverlayState,
    pageBackdrop: PageLayerBackdrop?,
) {
    val pending = conversation.pending
    val promptMinimized = flow.isPromptMinimized(pending)
    // 待回应弹层展开且侧栏未遮挡时底栏退让，避免悬浮卡片底边缝隙露出一截收起条或无用输入框
    if (
        pending != null &&
            !promptMinimized &&
            !paneOpen &&
            !find.active &&
            !conversation.blockedByExternal
    ) {
        return
    }
    val bottomGlass = pageBackdrop?.let { rememberEdgeBarGlass(it) }
    val fallbackFade = if (bottomGlass == null) Modifier.bottomEdgeFade() else Modifier
    // 侧栏展开时忽略全局软键盘高度，避免侧栏搜索弹出键盘把右侧被推开的聊天输入栏一并顶起
    val bottomInsets =
        if (paneOpen) {
            barSafeInsets().only(WindowInsetsSides.Bottom)
        } else {
            barSafeWithImeInsets().only(WindowInsetsSides.Bottom)
        }
    Box(modifier = Modifier.fillMaxWidth().then(fallbackFade)) {
        if (bottomGlass != null) {
            // 渐进模糊铺在独立兄弟背景层并贴齐输入浮岛上沿，绝不能挂在包含子内容的父 Box 上防自采样死循环
            Box(Modifier.matchParentSize().bottomBarGlass(bottomGlass))
        }
        EdgeBarBackdropHost(bottomGlass?.buttons) {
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
                pending != null ->
                    PendingPromptBar(
                        prompt = pending,
                        onExpand = flow::expandPrompt,
                        modifier = bottomModifier,
                    )
                else ->
                    ConversationInput(
                        conversation = conversation,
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
                        onOpenTasks = onOpenTasks,
                        onOpenSwarm = onOpenSwarm,
                        onOpenAgentTree = onOpenAgentTree,
                        composerFocus = composerFocus,
                        onOpenClaudeConfig = onOpenClaudeConfig,
                        modifier = bottomModifier,
                    )
            }
        }
    }
}

/** 输入区：后台屏幕、后台任务、待办、编辑和排队几条横条，下面是输入栏，加上用量对话框。 */
@Composable
private fun ConversationInput(
    conversation: Conversation,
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
    onOpenTasks: (String) -> Unit,
    onOpenSwarm: (String) -> Unit,
    onOpenAgentTree: (String) -> Unit,
    composerFocus: FocusRequester,
    onOpenClaudeConfig: ((Conversation, ClaudeConfigCommand) -> Unit)?,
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
        // 负载标识只在对话里有了消息以后显示、去问：还没发过消息的新对话不为它连主机
        val hasMessages = whileStarted { conversation.hasItems }
        val hostCpu = rememberHostCpu(conversation.backend, active = hasMessages)
        AgentDisplayRow(conversation, Modifier.padding(bottom = 6.dp))
        BackgroundTaskStrip(
            conversation,
            onOpen = { onOpenTasks(conversation.key) },
            onOpenSwarm = { onOpenSwarm(conversation.key) },
            onOpenAgentTree = { onOpenAgentTree(conversation.key) },
            modifier = Modifier.padding(bottom = 6.dp),
        )
        TodoStrip(
            conversation.todos,
            conversation.busy,
            Modifier.padding(bottom = 6.dp),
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
            onSteer = conversation::steerNow,
            onRecall = { conversation.cancelQueued(it.uuid, recall = true) },
            onRemove = { conversation.cancelQueued(it.uuid, recall = false) },
            modifier = Modifier.padding(bottom = 6.dp),
        )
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
            // 手机上的文件夹只有手机本机的 Debian 绑得进去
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
                    modeLabel = shownModeLabel,
                )
                // 载入历史期间不能改：载完要照会话记录恢复思考强度
                EffortChip(
                    effort = conversation.effort,
                    applied = conversation.usage.appliedEffort,
                    enabled = !conversation.loadingHistory,
                    allowed = conversation.effortLevels,
                    onChange = conversation::chooseEffort,
                )
                UsageButton(conversation.usage, onClick = flow::openUsage)
                if (hasMessages) HostCpuButton({ hostCpu.value }, onClick = flow::openHostCpu)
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
            skippedHistory = conversation.skippedHistory,
            canCompact = !conversation.busy && !conversation.loadingHistory && hasMessages,
            onCompact = conversation::compact,
            onDismissRequest = { flow.dismissIf<ChatOverlay.Usage>() },
            supportsAutoCompact = Harnesses.desc(conversation.harness).caps.autoCompact,
            modelLabel = { conversation.usageModelLabel },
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

/** 未弹键盘时托在屏幕底边与输入栏下半截之间的轻渐隐，遮住手势条后的碎字而不盖住输入栏上方；弹键盘后直接透出悬浮卡片。 */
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
        MeasuredBottomInsetPadding(
            density = density,
            base = base,
            topExtra = topExtra,
            bottomExtra = bottomExtra,
            bottomPx = bottomPx,
        )
    }
}

/** 延迟到测量阶段读取 [base] 的顶/左右安全区（兼容 Scaffold 的可变留白），同时按值携带本帧实测 [bottomPx] 触发列表同帧重测。 */
@Stable
private data class MeasuredBottomInsetPadding(
    private val density: Density,
    private val base: PaddingValues,
    private val topExtra: Dp,
    private val bottomExtra: Dp,
    private val bottomPx: Int,
) : PaddingValues {
    override fun calculateLeftPadding(layoutDirection: LayoutDirection): Dp =
        base.calculateLeftPadding(layoutDirection)

    override fun calculateTopPadding(): Dp = base.calculateTopPadding() + topExtra

    override fun calculateRightPadding(layoutDirection: LayoutDirection): Dp =
        base.calculateRightPadding(layoutDirection)

    override fun calculateBottomPadding(): Dp = with(density) { bottomPx.toDp() } + bottomExtra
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

/** 发出输入栏里的内容（正在编辑旧消息时是改写那一轮）；裸设置命令经中枢识别后只开设置页、保留附件。 */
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

/** 判定 `/` 开头草稿是否为本地设置命令：进入异步前先快照附件与状态，并在不可取消块内完成回落发送以防退出组合丢消息。 */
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
        // 还不能改写：内容留在输入框里
        draft.input.setTextAndPlaceCursorAtEnd(text)
        return
    }
    draft.attachments.clear()
    draft.uploads.clear()
    // 发出去了：存着的那份马上清掉，不等停手存盘
    drafts.save(draft, cleared = true)
}

/**
 * 输入栏的内容随手存盘（[ComposerDrafts]）：内容变了、停手 [DraftSaveDelayMs] 后存一次（只挪光标不算），离开这个对话（切走、界面重建）时马上存。
 * 编辑旧消息时输入框里是那条消息，不存，存着的仍是编辑前的草稿；离开时先取消编辑，把编辑前的草稿放回来再存。
 */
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

/** 引用 Linux 里已有的一个路径（不用上传，一开始就是传好的样子）；已经引用过的不再加。 */
fun MutableList<FileUpload>.addPath(path: String) {
    if (none { it.path == path })
        add(
            FileUpload(UUID.randomUUID().toString(), AttachedPaths.label(path)).also {
                it.path = path
            },
        )
}
