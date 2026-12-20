package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.isFinite
import com.dzshzx.zeta.core.Compaction
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.NoticeDetailData
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.formatTokens
import com.dzshzx.zeta.core.noticeDetail
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LinkText
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.SheetBlockGap
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.StatLine
import com.dzshzx.zeta.ui.components.miuix.rememberCopiedFeedback
import com.dzshzx.zeta.ui.components.overflowFade
import com.dzshzx.zeta.ui.components.rememberRetained
import com.dzshzx.zeta.ui.markdown.LazyStaticMarkdown
import com.dzshzx.zeta.ui.markdown.MarkdownTone

private val CompactionCardPadding = PaddingValues(horizontal = 16.dp, vertical = 14.dp)
private val CompactionCompactViewportHeight = 400.dp
private val CompactionMinSummaryCardHeight = 200.dp
private val CompactionBoundedSummaryMinHeight = 160.dp
private val CompactionBoundedSummaryMaxHeight = 260.dp

internal fun shouldUseCompactionOuterScroll(
    hasSummaryBody: Boolean,
    availableHeight: Dp,
    statsHeight: Dp,
): Boolean {
    if (!hasSummaryBody) return true
    if (!availableHeight.isFinite) return false
    return availableHeight < CompactionCompactViewportHeight ||
        (statsHeight > 0.dp && availableHeight - statsHeight < CompactionMinSummaryCardHeight)
}

internal fun compactionBoundedSummaryMaxHeight(availableHeight: Dp): Dp =
    if (availableHeight.isFinite) {
        (availableHeight * 0.65f).coerceIn(
            CompactionBoundedSummaryMinHeight,
            CompactionBoundedSummaryMaxHeight,
        )
    } else {
        CompactionBoundedSummaryMaxHeight
    }

@Immutable
internal data class CompactionMetadata(
    val trigger: String = "",
    val preTokens: Long? = null,
    val postTokens: Long? = null,
    val postTokensExcludesSystem: Boolean = false,
    val coveredTurns: Int = 0,
) {
    val hasAnyStat: Boolean
        get() = trigger.isNotEmpty() || coveredTurns > 0 || preTokens != null || postTokens != null
}

internal fun mergeCompactionMetadata(
    initial: Compaction?,
    detail: NoticeDetailData?,
): CompactionMetadata {
    val trigger = detail?.trigger?.ifEmpty { null } ?: initial?.trigger.orEmpty()
    val preTokens = detail?.preTokens ?: initial?.preTokens
    val postTokens = detail?.postTokens ?: initial?.postTokens
    val postExcludesSystem =
        (detail?.postTokensExcludesSystem == true) || (initial?.postTokensExcludesSystem == true)
    val coveredTurns = detail?.coveredTurns?.takeIf { it > 0 } ?: initial?.coveredTurns ?: 0
    return CompactionMetadata(
        trigger = trigger,
        preTokens = preTokens,
        postTokens = postTokens,
        postTokensExcludesSystem = postExcludesSystem && postTokens != null,
        coveredTurns = coveredTurns,
    )
}

internal fun compactionTriggerLabel(trigger: String): String? =
    when (trigger) {
        "auto" -> Strings.compactionTriggerAuto()
        "manual" -> Strings.compactionTriggerManual()
        else -> null
    }

private sealed interface CompactionSummaryState {
    data object Idle : CompactionSummaryState

    data object Loading : CompactionSummaryState

    data class Loaded(val detail: NoticeDetailData) : CompactionSummaryState

    data object Failed : CompactionSummaryState
}

/**
 * 上下文压缩详情面板：仅由成功态压缩胶囊打开，按需经 `conv.notice_detail` 懒加载 64 KiB 上限内的 Markdown
 * 摘要与统计元信息，不修改底栏上下文用量圆环；缺失锚点或无明文摘要的旧记录平滑降级展示。
 */
@Composable
fun CompactionSheet(
    notice: NoticeItem?,
    conversation: Conversation?,
    onDismissRequest: () -> Unit,
) {
    val bridge = LocalHubBridge.current
    val loadDetail =
        remember(bridge, conversation) {
            suspend { noticeId: String -> bridge?.noticeDetail(conversation, noticeId) }
        }
    CompactionSheet(
        notice = notice,
        loadDetail = loadDetail,
        onDismissRequest = onDismissRequest,
    )
}

@Composable
internal fun CompactionSheet(
    notice: NoticeItem?,
    loadDetail: suspend (String) -> NoticeDetailData?,
    onDismissRequest: () -> Unit,
) {
    val show = notice != null
    val shown = rememberRetained(notice)
    val noticeId = notice?.id.orEmpty()
    val hasSummary = notice?.compaction?.hasSummary == true
    var reloadToken by remember(shown?.id) { mutableIntStateOf(0) }
    var loadedToken by remember(shown?.id) { mutableIntStateOf(-1) }
    var summaryState by
        remember(shown?.id) { mutableStateOf<CompactionSummaryState>(CompactionSummaryState.Idle) }

    LaunchedEffect(show, noticeId, hasSummary, reloadToken, loadDetail) {
        if (!show || noticeId.isEmpty() || !hasSummary) return@LaunchedEffect
        if (summaryState is CompactionSummaryState.Loaded && loadedToken == reloadToken) {
            return@LaunchedEffect
        }
        summaryState = CompactionSummaryState.Loading
        val fetched = loadDetail(noticeId)
        if (fetched != null) {
            loadedToken = reloadToken
            summaryState = CompactionSummaryState.Loaded(fetched)
        } else {
            summaryState = CompactionSummaryState.Failed
        }
    }

    val activeState = summaryState
    val loadedDetail = (activeState as? CompactionSummaryState.Loaded)?.detail
    val summaryText =
        loadedDetail?.takeIf { it.available && it.summary.isNotBlank() }?.summary.orEmpty()
    val context = LocalContext.current

    PageBottomSheet(
        show = show,
        onDismissRequest = onDismissRequest,
        title = Strings.compactionSheetTitle(),
        scrollable = false,
        endAction =
            if (summaryText.isNotEmpty()) {
                {
                    val (copied, markCopied) = rememberCopiedFeedback(summaryText)
                    IconActionButton(
                        icon = if (copied) MiuixSymbolIcons.Ok else MiuixSymbolIcons.Copy,
                        contentDescription =
                            if (copied) Strings.commonCopied() else Strings.commonCopy(),
                    ) {
                        copyText(context, "text", summaryText)
                        markCopied()
                    }
                }
            } else {
                null
            },
    ) {
        if (shown != null) {
            val metadata = mergeCompactionMetadata(shown.compaction, loadedDetail)
            val hasSummaryBody =
                shown.compaction?.hasSummary == true &&
                    activeState is CompactionSummaryState.Loaded &&
                    activeState.detail.available &&
                    activeState.detail.summary.isNotBlank()
            var statsHeightPx by remember(shown.id) { mutableIntStateOf(0) }
            val statsHeight = with(LocalDensity.current) { statsHeightPx.toDp() }
            val outerScroll = rememberScrollState()
            LaunchedEffect(shown.id) { outerScroll.scrollTo(0) }
            BoxWithConstraints(Modifier.fillMaxWidth()) {
                val availableHeight = maxHeight
                val useOuterScroll =
                    shouldUseCompactionOuterScroll(
                        hasSummaryBody = hasSummaryBody,
                        availableHeight = availableHeight,
                        statsHeight = statsHeight,
                    )
                val containerModifier =
                    if (useOuterScroll) {
                        Modifier.fillMaxWidth()
                            .overflowFade(outerScroll)
                            .verticalScroll(outerScroll)
                    } else {
                        Modifier.fillMaxWidth()
                    }
                val boundedSummaryHeight = compactionBoundedSummaryMaxHeight(availableHeight)
                Column(
                    modifier = containerModifier,
                    verticalArrangement = Arrangement.spacedBy(SheetBlockGap),
                ) {
                    CompactionStatsCard(
                        notice = shown,
                        metadata = metadata,
                        modifier = Modifier.onSizeChanged { statsHeightPx = it.height },
                    )
                    CompactionSummaryCard(
                        hasSummary = shown.compaction?.hasSummary == true,
                        state = activeState,
                        onRetry = { reloadToken++ },
                        boundedSummaryHeight =
                            if (useOuterScroll || !availableHeight.isFinite) boundedSummaryHeight
                            else null,
                        modifier =
                            if (hasSummaryBody && !useOuterScroll && availableHeight.isFinite) {
                                Modifier.weight(1f, fill = false)
                            } else {
                                Modifier
                            },
                    )
                }
            }
        }
    }
}

@Composable
private fun CompactionStatsCard(
    notice: NoticeItem,
    metadata: CompactionMetadata,
    modifier: Modifier = Modifier,
) {
    GlassSectionCard(modifier = modifier, insideMargin = CompactionCardPadding) {
        if (!metadata.hasAnyStat) {
            SmallNote(notice.said())
            return@GlassSectionCard
        }
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            compactionTriggerLabel(metadata.trigger)?.let { triggerLabel ->
                StatLine(Strings.compactionTrigger(), triggerLabel)
            }
            if (metadata.coveredTurns > 0) {
                StatLine(
                    Strings.compactionCoveredTurns(),
                    Strings.composerTurnCount(metadata.coveredTurns),
                )
            }
            metadata.preTokens?.let { pre ->
                StatLine(Strings.compactionPreTokens(), formatTokens(pre))
            }
            metadata.postTokens?.let { post ->
                StatLine(Strings.compactionPostTokens(), formatTokens(post))
            }
        }
        if (metadata.postTokensExcludesSystem) {
            SmallNote(
                text = Strings.compactionPostExcludesSystem(),
                modifier = Modifier.padding(top = 8.dp),
            )
        }
    }
}

@Composable
private fun CompactionSummaryCard(
    hasSummary: Boolean,
    state: CompactionSummaryState,
    onRetry: () -> Unit,
    boundedSummaryHeight: Dp? = null,
    modifier: Modifier = Modifier,
) {
    GlassSectionCard(modifier = modifier, insideMargin = CompactionCardPadding) {
        UsageSectionHeader(Strings.compactionSummaryTitle(), null)
        when {
            !hasSummary -> SmallNote(Strings.compactionSummaryUnavailable())
            state is CompactionSummaryState.Loading ->
                LoadingPlaceholder(text = Strings.compactionSummaryLoading())
            state is CompactionSummaryState.Failed -> {
                SmallNote(Strings.compactionSummaryLoadFailed(), error = true)
                LinkText(
                    text = Strings.commonRetry(),
                    onClick = onRetry,
                    modifier = Modifier.padding(top = 8.dp),
                )
            }
            state is CompactionSummaryState.Loaded -> {
                val detail = state.detail
                if (detail.available && detail.summary.isNotBlank()) {
                    val summaryModifier =
                        if (boundedSummaryHeight != null) {
                            Modifier.fillMaxWidth().heightIn(max = boundedSummaryHeight)
                        } else {
                            Modifier.weight(1f, fill = false).fillMaxWidth()
                        }
                    LazyStaticMarkdown(
                        content = detail.summary,
                        tone = MarkdownTone.Answer,
                        modifier = summaryModifier,
                        fade = true,
                    )
                    if (detail.truncated) {
                        SmallNote(
                            text = Strings.compactionSummaryTruncated(),
                            modifier = Modifier.padding(top = 8.dp),
                        )
                    }
                } else {
                    SmallNote(Strings.compactionSummaryUnavailable())
                }
            }
            else -> LoadingPlaceholder(text = Strings.compactionSummaryLoading())
        }
    }
}
