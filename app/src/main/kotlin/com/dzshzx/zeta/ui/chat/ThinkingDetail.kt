package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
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
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.rememberHostCoreSettings
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import com.dzshzx.zeta.ui.markdown.StaticMarkdown
import com.dzshzx.zeta.ui.markdown.StreamingMarkdown
import com.dzshzx.zeta.ui.markdown.StreamingMarkdownState
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 思考步展开详情的统一收口组件（同时覆盖单步直出展开与 `WorkStepRow` 多步时间轴展开）：
 * - 流式运行中（`step.running`）走 [StreamingMarkdown] 增量排版（`enableReveal = false`、`recordHandoff =
 *   true`），绝不触发翻译，结束后无缝交接至 [StaticMarkdown]；
 * - 未展开（`!expanded`）绝不触发翻译；
 * - `step.live && thinkingTranslateReady` 首次展开自动懒翻译（`manual = false`）；
 * - `!step.live` 历史回放步绝不自动请求，仅提供轻量「翻译」按钮（`manual = true`）；
 * - 译文就绪默认替换展示并附单点轻量切换（「原文 / 译文」），失败静默回退原文并展示「重试」，绝不弹全局 Toast。
 */
@Composable
internal fun ThinkingStepDetail(
    step: ThinkingStep,
    text: String,
    expanded: Boolean,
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
        if (store != null && hostSettings != null && !step.running && text.isNotBlank()) {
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

    if (
        store != null &&
            bridge != null &&
            cacheKey != null &&
            expanded &&
            !step.running &&
            step.live &&
            ready
    ) {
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
        if (store != null && cacheKey != null && !step.running && text.isNotBlank()) {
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

    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Xs),
    ) {
        if (control != null) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.End,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                ThinkingTranslateControl(control)
            }
        }
        TextSelectionContainer(Modifier.fillMaxWidth()) {
            StaticMarkdown(
                content = shownText,
                tone = MarkdownTone.Thinking,
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}

private data class ThinkingControlSpec(
    val label: String,
    val onClick: (() -> Unit)?,
)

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

@Composable
private fun ThinkingTranslateControl(spec: ThinkingControlSpec) {
    val colors = MiuixTheme.colorScheme
    val onClick = spec.onClick
    if (onClick == null) {
        Text(
            text = spec.label,
            style = MiuixTheme.textStyles.footnote1,
            color = colors.onSurfaceVariantSummary,
            modifier = Modifier.padding(horizontal = ZetaSpacing.Xs, vertical = ZetaSpacing.Xxs),
        )
    } else {
        Text(
            text = spec.label,
            style = MiuixTheme.textStyles.footnote1,
            color = colors.primary,
            modifier =
                Modifier.clickable(role = Role.Button, onClick = onClick)
                    .padding(horizontal = ZetaSpacing.Xs, vertical = ZetaSpacing.Xxs),
        )
    }
}
