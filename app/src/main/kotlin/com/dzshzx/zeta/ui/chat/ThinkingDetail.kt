package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.ThinkingSegment
import com.dzshzx.zeta.core.ThinkingSegmentRequest
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ThinkingStreamSplitter
import com.dzshzx.zeta.core.ThinkingTranslationKey
import com.dzshzx.zeta.core.ThinkingTranslationState
import com.dzshzx.zeta.core.ThinkingTranslationStore
import com.dzshzx.zeta.core.assignThinkingAutoBudget
import com.dzshzx.zeta.core.splitThinkingSegments
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.i18n.UiLanguage
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.LocalPageOccluded
import com.dzshzx.zeta.ui.components.LocalThinkingTranslations
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.rememberSquircleIndication
import com.dzshzx.zeta.ui.components.miuix.rememberWorkInk
import com.dzshzx.zeta.ui.components.rememberHostCoreSettings
import com.dzshzx.zeta.ui.components.whileStarted
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import com.dzshzx.zeta.ui.markdown.StreamingMarkdown
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownState
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Text

@Immutable
internal data class ThinkingControlSpec(
    val label: String,
    val onClick: (() -> Unit)?,
)

@Immutable
internal data class ThinkingSegmentPresentation(
    val index: Int,
    val segment: ThinkingSegment,
    val shownText: String,
    val isTranslated: Boolean,
)

@Immutable
internal data class ThinkingTranslationPresentation(
    val segments: List<ThinkingSegmentPresentation>,
    val control: ThinkingControlSpec?,
    val hasOpenTail: Boolean = false,
    val openTailIndex: Int = 0,
    val openTailTextProvider: (() -> String)? = null,
)

/**
 * 运行中展开思考步的增量流式分段状态持有者：
 * - [closedSegments] 与 [hasOpenTail] 仅在出现新闭合段或尾段有无切换时变更，外层 [WorkStepRow] 与标题栏不随每个流式分片重组；
 * - [openTailText] 仅由末尾 [StreamingMarkdown] 内的 `SubmitMarkdown` 读取，保持与回答正文同级的重组隔离；
 * - 切分任务在 [Dispatchers.Default] 上按 [MutableStateFlow] 合并节流并用 [ThinkingStreamSplitter] 增量执行，避免主线程
 *   O(N²) 卡顿。
 */
@Stable
internal class StreamingThinkingSegmentsState(initialText: String) {
    private val splitter = ThinkingStreamSplitter()
    private val targets = MutableStateFlow<String?>(null)
    private var lastSubmitted: String = initialText

    var closedSegments: List<ThinkingSegment> by mutableStateOf(emptyList())
        private set

    var hasOpenTail: Boolean by mutableStateOf(false)
        private set

    var openTailText: String by mutableStateOf("")
        private set

    init {
        if (initialText.isNotEmpty()) {
            publish(splitter.split(initialText))
        }
    }

    fun submit(text: String) {
        if (text == lastSubmitted) return
        lastSubmitted = text
        targets.value = text
    }

    suspend fun runSplitter() {
        targets.filterNotNull().collect { text ->
            val segs = withContext(Dispatchers.Default) { splitter.split(text) }
            publish(segs)
        }
    }

    private fun publish(segs: List<ThinkingSegment>) {
        val lastOpen = segs.lastOrNull()?.takeIf { it.open }
        val nextClosed = if (lastOpen != null) segs.dropLast(1) else segs
        if (nextClosed != closedSegments) {
            closedSegments = nextClosed
        }
        val nextHasOpen = lastOpen != null && lastOpen.text.isNotEmpty()
        if (nextHasOpen != hasOpenTail) {
            hasOpenTail = nextHasOpen
        }
        val nextOpenText = lastOpen?.text.orEmpty()
        if (nextOpenText != openTailText) {
            openTailText = nextOpenText
        }
    }
}

@Composable
private fun SubmitThinkingStream(
    state: StreamingThinkingSegmentsState,
    liveTextProvider: () -> String,
) {
    // 只有这个无界面 Unit 订阅者随流式思考正文追加重组，复刻 SubmitMarkdown 的重组隔离边界。
    val content = whileStarted(liveTextProvider)
    SideEffect { state.submit(content) }
}

private data class ThinkingManualRun(
    val seq: Long,
    val retryOnlyFailed: Boolean,
)

/** 严格单按钮互斥优先级状态枚举，方便单测直接锁死 5 级优先级规则。 */
internal enum class ThinkingControlKind {
    Translating,
    Retry,
    Continue,
    ShowOriginal,
    ShowTranslation,
    Translate,
}

/**
 * 计算标题行严格单按钮互斥优先级（从高到低）：
 * 1. 存在在途翻译段 → [ThinkingControlKind.Translating]（不可点）；
 * 2. 无在途且存在失败段 → [ThinkingControlKind.Retry]（仅补翻失败段）；
 * 3. 无在途、无失败且存在超出 24k 自动预算的未翻剩余段 → [ThinkingControlKind.Continue]；
 * 4. 已有 ≥1 段译文 → [ThinkingControlKind.ShowOriginal] / [ThinkingControlKind.ShowTranslation]；
 * 5. 其余（未译 / 历史回放 / 全跳过 / 全 disabled）→ [ThinkingControlKind.Translate]。
 */
internal fun selectThinkingControlKind(
    states: List<ThinkingTranslationState>,
    withinAutoBudget: List<Boolean>,
    showOriginal: Boolean,
    canManualRequest: Boolean,
    autoEligible: Boolean,
): ThinkingControlKind? {
    if (states.isEmpty()) return null
    val anyLoading = states.any { it is ThinkingTranslationState.Loading }
    if (anyLoading) return ThinkingControlKind.Translating

    val anyFailed = states.any { it is ThinkingTranslationState.Failed }
    if (anyFailed) return if (canManualRequest) ThinkingControlKind.Retry else null

    val anyTranslated = states.any { it is ThinkingTranslationState.Translated }
    val anyAttempted = states.any { it !is ThinkingTranslationState.Idle }
    val anyRemainingIdle =
        states.indices.any { i ->
            states[i] is ThinkingTranslationState.Idle &&
                (!autoEligible || (i < withinAutoBudget.size && !withinAutoBudget[i]))
        }
    if (canManualRequest && anyRemainingIdle && (autoEligible || anyAttempted)) {
        return ThinkingControlKind.Continue
    }

    if (anyTranslated) {
        return if (showOriginal) ThinkingControlKind.ShowTranslation
        else ThinkingControlKind.ShowOriginal
    }

    return if (canManualRequest) ThinkingControlKind.Translate else null
}

/**
 * 思考步段级流式翻译状态与标题行单按钮控件的统一收口（供 [WorkStepRow] 同时驱动标题行独立按钮与展开正文）：
 * - 未展开（`!expanded`）或正文为空时直接短路返回，零订阅、零切分、零请求、零露出；
 * - 展开态运行中（`step.running && liveThinking != null`）经 `whileStarted` 读取实时流文本并按前缀确定性切分；
 * - `step.live && thinkingTranslateReady` 自动按序并发最多 2 段翻译（累计 24,000 code points 预算）；
 * - `!step.live` 历史回放步绝不自动请求，点击「翻译」后走同一自上而下分段流式流程（`manual = true` 绕过 24k 上限）；
 * - 折叠 / 离开 / `occluded` / 退后台（`repeatOnLifecycle(STARTED)` 退出）立即停止派发后续未发出段队列；
 * - 标题行严格单按钮按 5 级互斥优先级切换，失败段静默回退原文并支持单段补翻。
 */
@Composable
internal fun rememberThinkingTranslationPresentation(
    step: ThinkingStep,
    text: String,
    expanded: Boolean,
    liveThinking: ((ThinkingStep) -> ThinkingStep)? = null,
): ThinkingTranslationPresentation {
    if (!expanded || (text.isBlank() && !(step.running && liveThinking != null))) {
        return ThinkingTranslationPresentation(segments = emptyList(), control = null)
    }

    val useLiveStream = step.running && liveThinking != null
    val streamState =
        if (useLiveStream) {
            val state =
                remember(step.id) {
                    val initial =
                        Snapshot.withoutReadObservation { liveThinking(step).text }.ifEmpty { text }
                    StreamingThinkingSegmentsState(initial)
                }
            val latestLiveThinking by rememberUpdatedState(liveThinking)
            val latestStep by rememberUpdatedState(step)
            val latestFallbackText by rememberUpdatedState(text)
            SubmitThinkingStream(state) {
                latestLiveThinking(latestStep).text.ifEmpty { latestFallbackText }
            }
            LaunchedEffect(state) { state.runSplitter() }
            state
        } else {
            if (text.isBlank()) {
                return ThinkingTranslationPresentation(segments = emptyList(), control = null)
            }
            null
        }

    val backend =
        LocalBackend.current.ifEmpty {
            LocalToolDetailContext.current.conversation?.backend.orEmpty()
        }
    val bridge = LocalHubBridge.current
    val store = LocalThinkingTranslations.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val occluded = LocalPageOccluded.current
    val hostSettings = rememberHostCoreSettings(backend)
    val ready = hostSettings?.thinkingTranslateReady == true
    val targetLocale = UiLanguage.current

    val segments =
        if (streamState != null) {
            streamState.closedSegments
        } else {
            remember(text, step.running) { splitThinkingSegments(text, step.running) }
        }
    val hasOpenTail = streamState?.hasOpenTail == true
    val openTailTextProvider =
        if (streamState != null) {
            remember(streamState) { { streamState.openTailText } }
        } else {
            null
        }
    val budgetSegments = remember(segments) { assignThinkingAutoBudget(segments) }

    val baseUrl = hostSettings?.thinkingTranslateBaseUrl.orEmpty()
    val model = hostSettings?.thinkingTranslateModel.orEmpty()
    val reasoningEffort = hostSettings?.thinkingTranslateReasoningEffort.orEmpty()
    val keyRev = hostSettings?.thinkingTranslateKeyRev ?: 0L

    val segmentKeys =
        remember(
            store != null,
            hostSettings != null,
            backend,
            targetLocale,
            baseUrl,
            model,
            reasoningEffort,
            keyRev,
            budgetSegments,
        ) {
            if (store != null && hostSettings != null) {
                budgetSegments.map { item ->
                    ThinkingTranslationKey(
                        backend = backend,
                        targetLocale = targetLocale,
                        baseUrl = baseUrl,
                        model = model,
                        keyRev = keyRev,
                        contentHash = ThinkingTranslationStore.hashContent(item.segment.text),
                        reasoningEffort = reasoningEffort,
                    )
                }
            } else {
                emptyList()
            }
        }

    val segmentStates =
        if (store != null && segmentKeys.isNotEmpty()) {
            store.observeAll(segmentKeys)
        } else {
            emptyList()
        }

    val showOriginal =
        if (store != null) {
            store.observeStepShowOriginal(backend, step.id)
        } else {
            false
        }

    val autoRequests =
        remember(segmentKeys, budgetSegments) {
            if (segmentKeys.isEmpty()) {
                emptyList()
            } else {
                buildList {
                    for (i in budgetSegments.indices) {
                        if (budgetSegments[i].withinAutoBudget) {
                            add(
                                ThinkingSegmentRequest(
                                    key = segmentKeys[i],
                                    text = budgetSegments[i].segment.text,
                                ),
                            )
                        }
                    }
                }
            }
        }
    val autoRequestKeys = remember(autoRequests) { autoRequests.map { it.key } }
    val manualRequests =
        remember(segmentKeys, budgetSegments) {
            if (segmentKeys.isEmpty()) {
                emptyList()
            } else {
                budgetSegments.mapIndexed { i, item ->
                    ThinkingSegmentRequest(key = segmentKeys[i], text = item.segment.text)
                }
            }
        }
    val latestAutoRequests by rememberUpdatedState(autoRequests)
    val latestManualRequests by rememberUpdatedState(manualRequests)

    var manualSeq by remember(step.id, backend) { mutableLongStateOf(0L) }
    var manualRun by
        remember(
            step.id,
            backend,
            targetLocale,
            baseUrl,
            model,
            reasoningEffort,
            keyRev,
        ) {
            mutableStateOf<ThinkingManualRun?>(null)
        }

    // 实时思考步（含运行中刚闭合的前序段与已结束步）：展开且 ready 时自动按序分段翻译（24k 预算内）
    if (store != null && bridge != null && autoRequestKeys.isNotEmpty() && step.live && ready) {
        LaunchedEffect(store, bridge, autoRequestKeys, step.live, ready, lifecycleOwner, occluded) {
            if (occluded) return@LaunchedEffect
            lifecycleOwner.lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
                store.driveSegments(
                    requests = latestAutoRequests,
                    manual = false,
                    bridge = bridge,
                )
            }
        }
    }

    // 手动触发（「翻译」/「继续翻译」/「重试」）：同样受折叠、离开、occluded 与 STARTED 生命周期门控
    val activeManualRun = manualRun
    if (store != null && bridge != null && ready && activeManualRun != null) {
        LaunchedEffect(store, bridge, activeManualRun, ready, lifecycleOwner, occluded) {
            if (occluded) {
                manualRun = null
                return@LaunchedEffect
            }
            lifecycleOwner.lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
                try {
                    store.driveSegments(
                        requests = latestManualRequests,
                        manual = true,
                        bridge = bridge,
                        retryOnlyFailed = activeManualRun.retryOnlyFailed,
                    )
                } finally {
                    if (manualRun?.seq == activeManualRun.seq) {
                        manualRun = null
                    }
                }
            }
        }
    }

    val stateBySegIndex =
        remember(budgetSegments, segmentStates) {
            if (segmentStates.isEmpty()) {
                emptyMap()
            } else {
                buildMap(budgetSegments.size) {
                    for (i in budgetSegments.indices) {
                        put(budgetSegments[i].segmentIndex, segmentStates[i])
                    }
                }
            }
        }

    val presentationSegments =
        remember(segments, stateBySegIndex, showOriginal) {
            segments.mapIndexed { index, seg ->
                val state = stateBySegIndex[index]
                val translatedText =
                    if (
                        !showOriginal &&
                            state is ThinkingTranslationState.Translated &&
                            state.text.isNotBlank()
                    ) {
                        state.text
                    } else {
                        null
                    }
                ThinkingSegmentPresentation(
                    index = index,
                    segment = seg,
                    shownText = translatedText ?: seg.text,
                    isTranslated = translatedText != null,
                )
            }
        }

    val withinBudgetFlags = remember(budgetSegments) { budgetSegments.map { it.withinAutoBudget } }
    val controlKind =
        if (store != null && segmentKeys.isNotEmpty()) {
            selectThinkingControlKind(
                states = segmentStates,
                withinAutoBudget = withinBudgetFlags,
                showOriginal = showOriginal,
                canManualRequest = ready && bridge != null,
                autoEligible = step.live && ready,
            )
        } else {
            null
        }

    val onTranslateAll =
        remember(step.id, backend) {
            {
                val nextSeq = ++manualSeq
                manualRun = ThinkingManualRun(seq = nextSeq, retryOnlyFailed = false)
            }
        }
    val onRetryFailed =
        remember(step.id, backend) {
            {
                val nextSeq = ++manualSeq
                manualRun = ThinkingManualRun(seq = nextSeq, retryOnlyFailed = true)
            }
        }
    val onToggle =
        remember(store, backend, step.id) {
            {
                store?.toggleStepShowOriginal(backend, step.id)
                Unit
            }
        }
    val control = controlKind?.let { kind ->
        buildThinkingControlSpec(
            kind = kind,
            onTranslateAll = onTranslateAll,
            onRetryFailed = onRetryFailed,
            onToggle = onToggle,
        )
    }

    return ThinkingTranslationPresentation(
        segments = presentationSegments,
        control = control,
        hasOpenTail = hasOpenTail,
        openTailIndex = segments.size,
        openTailTextProvider = openTailTextProvider,
    )
}

private fun buildThinkingControlSpec(
    kind: ThinkingControlKind,
    onTranslateAll: () -> Unit,
    onRetryFailed: () -> Unit,
    onToggle: () -> Unit,
): ThinkingControlSpec =
    when (kind) {
        ThinkingControlKind.Translating ->
            ThinkingControlSpec(label = Strings.chatThinkingTranslating(), onClick = null)
        ThinkingControlKind.Retry ->
            ThinkingControlSpec(
                label = Strings.chatThinkingRetryTranslate(),
                onClick = onRetryFailed,
            )
        ThinkingControlKind.Continue ->
            ThinkingControlSpec(
                label = Strings.chatThinkingContinueTranslate(),
                onClick = onTranslateAll,
            )
        ThinkingControlKind.ShowOriginal ->
            ThinkingControlSpec(
                label = Strings.chatThinkingShowOriginal(),
                onClick = onToggle,
            )
        ThinkingControlKind.ShowTranslation ->
            ThinkingControlSpec(
                label = Strings.chatThinkingShowTranslation(),
                onClick = onToggle,
            )
        ThinkingControlKind.Translate ->
            ThinkingControlSpec(
                label = Strings.chatThinkingTranslate(),
                onClick = onTranslateAll,
            )
    }

/**
 * 思考步展开正文的统一分段渲染组件（外层单个 [TextSelectionContainer] 支持跨段选择复制）：
 * - 每个已闭合段（`!open`）按稳定 `key(step.id, seg.index)` 独立走 [StaticMarkdown]（直通围栏代码块、原文/失败段显示原文，已译段显示译文）；
 * - 仅 `step.running == true` 时的末尾未闭合段（`open == true`）走 [StreamingMarkdown]，彻底规避前缀追加不变量冲突与全量重排抖动。
 */
@Composable
internal fun ThinkingStepDetail(
    step: ThinkingStep,
    segments: List<ThinkingSegmentPresentation>,
    hasOpenTail: Boolean = false,
    openTailIndex: Int = segments.size,
    openTailTextProvider: (() -> String)? = null,
    fallbackText: String = step.text,
) {
    val visibleSegments = remember(segments) { segments.filter { it.shownText.isNotEmpty() } }
    val renderStreamTail = step.running && hasOpenTail && openTailTextProvider != null
    TextSelectionContainer(Modifier.fillMaxWidth()) {
        if (visibleSegments.isEmpty() && !renderStreamTail) {
            if (step.running) {
                val streamingState = remember(step.id) { StreamingMarkdownState() }
                val latestText by rememberUpdatedState(fallbackText)
                DisposableEffect(streamingState) {
                    streamingState.attachContent()
                    onDispose { streamingState.detachContent() }
                }
                StreamingMarkdown(
                    state = streamingState,
                    contentProvider = { latestText },
                    isStreaming = true,
                    tone = MarkdownTone.Thinking,
                    modifier = Modifier.fillMaxWidth(),
                )
            } else {
                StaticMarkdown(
                    content = fallbackText,
                    tone = MarkdownTone.Thinking,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            return@TextSelectionContainer
        }

        Column(
            modifier = Modifier.fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
        ) {
            for (item in visibleSegments) {
                key(step.id, item.index) {
                    if (step.running && item.segment.open) {
                        val streamingState =
                            remember(step.id, item.index) { StreamingMarkdownState() }
                        val latestOpenText by rememberUpdatedState(item.shownText)
                        DisposableEffect(streamingState) {
                            streamingState.attachContent()
                            onDispose { streamingState.detachContent() }
                        }
                        StreamingMarkdown(
                            state = streamingState,
                            contentProvider = { latestOpenText },
                            isStreaming = true,
                            tone = MarkdownTone.Thinking,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    } else {
                        StaticMarkdown(
                            content = item.shownText,
                            tone = MarkdownTone.Thinking,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
            }
            if (renderStreamTail) {
                key(step.id, "open", openTailIndex) {
                    val streamingState =
                        remember(step.id, openTailIndex) { StreamingMarkdownState() }
                    DisposableEffect(streamingState) {
                        streamingState.attachContent()
                        onDispose { streamingState.detachContent() }
                    }
                    StreamingMarkdown(
                        state = streamingState,
                        contentProvider = openTailTextProvider,
                        isStreaming = true,
                        tone = MarkdownTone.Thinking,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            }
        }
    }
}

/**
 * 紧邻思考块标题折角右侧的独立翻译控件：
 * - 外层透明命中区铺满 [FoldHeaderLevel.Step.minHeight]，不撑高标题行且与左侧折叠点击区隔离；
 * - 无底色或边框包裹，可点态与加载态保持统一左缘留白，仅以字重和中性灰度层次区分可点与不可点状态。
 */
@Composable
internal fun ThinkingTranslateControl(
    spec: ThinkingControlSpec,
    modifier: Modifier = Modifier,
) {
    val ink = rememberWorkInk()
    val caption = ZetaType.Caption
    val labelStyle = remember(caption) { caption.copy(fontWeight = ZetaFontWeight.Label) }
    val onClick = spec.onClick
    if (onClick == null) {
        Box(
            modifier =
                modifier
                    .heightIn(min = FoldHeaderLevel.Step.minHeight)
                    .padding(horizontal = ZetaSpacing.Sm),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = spec.label,
                style = caption,
                color = ink.subtle,
                maxLines = 1,
                softWrap = false,
            )
        }
    } else {
        Box(
            modifier =
                modifier
                    .heightIn(min = FoldHeaderLevel.Step.minHeight)
                    .clickable(
                        interactionSource = remember { MutableInteractionSource() },
                        indication = rememberSquircleIndication(ZetaCorner.Control),
                        role = Role.Button,
                        onClick = onClick,
                    )
                    .padding(horizontal = ZetaSpacing.Sm),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = spec.label,
                style = labelStyle,
                color = ink.muted,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}
