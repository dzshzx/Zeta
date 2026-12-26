package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.dzshzx.zeta.core.ThinkingStep
import com.dzshzx.zeta.core.ThinkingTranslationKey
import com.dzshzx.zeta.core.ThinkingTranslationState
import com.dzshzx.zeta.core.ThinkingTranslationStore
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
import com.dzshzx.zeta.ui.components.miuix.rememberWorkInk
import com.dzshzx.zeta.ui.components.rememberHostCoreSettings
import com.dzshzx.zeta.ui.components.tonalFill
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import com.dzshzx.zeta.ui.markdown.StreamingMarkdown
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownState
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.squircle.squircleClip
import top.yukonga.miuix.kmp.theme.MiuixTheme

@Immutable
internal data class ThinkingControlSpec(
    val label: String,
    val onClick: (() -> Unit)?,
)

@Immutable
internal data class ThinkingTranslationPresentation(
    val shownText: String,
    val control: ThinkingControlSpec?,
)

/**
 * 思考步翻译状态与标题行控件的统一收口（供 [WorkStepRow] 同时驱动标题行独立按钮与展开正文）：
 * - 未展开（`!expanded`）、流式运行中（`step.running`）或正文为空时直接短路返回，零订阅、零请求、零露出；
 * - `step.live && thinkingTranslateReady` 首次展开自动懒翻译（`manual = false`）；
 * - `!step.live` 历史回放步绝不自动请求，仅提供轻量「翻译」按钮（`manual = true`）；
 * - 译文就绪默认替换展示并附单点轻量切换（「原文 / 译文」），失败静默回退原文并展示「重试」，绝不弹全局 Toast。
 */
@Composable
internal fun rememberThinkingTranslationPresentation(
    step: ThinkingStep,
    text: String,
    expanded: Boolean,
): ThinkingTranslationPresentation {
    if (!expanded || step.running || text.isBlank()) {
        return ThinkingTranslationPresentation(shownText = text, control = null)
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

    val cacheKey =
        if (store != null && hostSettings != null) {
            val contentHash = remember(text) { ThinkingTranslationStore.hashContent(text) }
            ThinkingTranslationKey(
                backend = backend,
                targetLocale = targetLocale,
                baseUrl = hostSettings.thinkingTranslateBaseUrl,
                model = hostSettings.thinkingTranslateModel,
                keyRev = hostSettings.thinkingTranslateKeyRev,
                contentHash = contentHash,
            )
        } else {
            null
        }

    val translationState =
        if (store != null && cacheKey != null) {
            store.observe(cacheKey)
        } else {
            ThinkingTranslationState.Idle
        }

    if (store != null && bridge != null && cacheKey != null && step.live && ready) {
        LaunchedEffect(store, bridge, cacheKey, lifecycleOwner, occluded) {
            if (occluded) return@LaunchedEffect
            lifecycleOwner.lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
                store.requestAuto(cacheKey, text, bridge)
            }
        }
    }

    val shownText =
        when (translationState) {
            is ThinkingTranslationState.Translated ->
                if (translationState.showOriginal) text else translationState.text
            else -> text
        }

    val control =
        if (store != null && cacheKey != null) {
            resolveThinkingControl(
                state = translationState,
                canManualRequest = ready && bridge != null,
                onTranslate = {
                    if (bridge != null) store.requestManual(cacheKey, text, bridge)
                },
                onToggle = { store.toggleShowOriginal(cacheKey) },
            )
        } else {
            null
        }

    return ThinkingTranslationPresentation(shownText = shownText, control = control)
}

/**
 * 思考步展开正文的统一收口组件（同时覆盖单步直出展开与 `WorkStepRow` 多步时间轴展开）：
 * - 流式运行中（`step.running`）走 [StreamingMarkdown] 增量排版，结束后无缝交接至 [StaticMarkdown]；
 * - 译文/原文切换按钮已收口至思考块标题行 [ThinkingTranslateControl]，正文上方不再独立占行。
 */
@Composable
internal fun ThinkingStepDetail(
    step: ThinkingStep,
    text: String,
    shownText: String,
    liveText: (() -> String)? = null,
) {
    if (step.running) {
        val streamingState = remember(step.id) { StreamingMarkdownState() }
        val latestText by rememberUpdatedState(text)
        val latestLiveText by rememberUpdatedState(liveText)
        DisposableEffect(streamingState) {
            streamingState.attachContent()
            onDispose { streamingState.detachContent() }
        }
        TextSelectionContainer(Modifier.fillMaxWidth()) {
            StreamingMarkdown(
                state = streamingState,
                contentProvider = { latestLiveText?.invoke() ?: latestText },
                isStreaming = true,
                tone = MarkdownTone.Thinking,
                modifier = Modifier.fillMaxWidth(),
            )
        }
        return
    }
    TextSelectionContainer(Modifier.fillMaxWidth()) {
        StaticMarkdown(
            content = shownText,
            tone = MarkdownTone.Thinking,
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

private fun resolveThinkingControl(
    state: ThinkingTranslationState,
    canManualRequest: Boolean,
    onTranslate: () -> Unit,
    onToggle: () -> Unit,
): ThinkingControlSpec? =
    when (state) {
        ThinkingTranslationState.Loading ->
            ThinkingControlSpec(label = Strings.chatThinkingTranslating(), onClick = null)
        is ThinkingTranslationState.Translated ->
            ThinkingControlSpec(
                label =
                    if (state.showOriginal) Strings.chatThinkingShowTranslation()
                    else Strings.chatThinkingShowOriginal(),
                onClick = onToggle,
            )
        is ThinkingTranslationState.Failed ->
            if (canManualRequest) {
                ThinkingControlSpec(
                    label = Strings.chatThinkingRetryTranslate(),
                    onClick = onTranslate,
                )
            } else {
                null
            }
        ThinkingTranslationState.Idle,
        ThinkingTranslationState.Skipped,
        ThinkingTranslationState.TooLong,
        ThinkingTranslationState.Disabled ->
            if (canManualRequest) {
                ThinkingControlSpec(
                    label = Strings.chatThinkingTranslate(),
                    onClick = onTranslate,
                )
            } else {
                null
            }
    }

/**
 * 紧邻思考块标题折角右侧的独立翻译控件：
 * - 外层透明命中区铺满 [FoldHeaderLevel.Step.minHeight]，不撑高标题行且与左侧折叠点击区隔离；
 * - 可点态使用低噪微底色胶囊（`squircleClip + background(tonalFill)` 避开离屏层）；
 * - 不可点的「正在翻译…」加载态去底色，退为纯弱灰文字。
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
                    .padding(horizontal = ZetaSpacing.Xs),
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
                    .squircleClip(ZetaCorner.Control)
                    .clickable(role = Role.Button, onClick = onClick)
                    .padding(horizontal = ZetaSpacing.Xs),
            contentAlignment = Alignment.Center,
        ) {
            Box(
                modifier =
                    Modifier.squircleClip(ZetaCorner.Compact)
                        .background(MiuixTheme.colorScheme.tonalFill)
                        .padding(horizontal = ZetaSpacing.Sm, vertical = ZetaSpacing.Xxs),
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
}
