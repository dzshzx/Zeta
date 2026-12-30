package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import com.dzshzx.zeta.core.Compaction
import com.dzshzx.zeta.core.Conversation
import com.dzshzx.zeta.core.NoticeDetailData
import com.dzshzx.zeta.core.NoticeItem
import com.dzshzx.zeta.core.formatTokens
import com.dzshzx.zeta.core.noticeDetail
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.IconActionButton
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.StatLine
import com.dzshzx.zeta.ui.components.miuix.ZetaCard
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.miuix.rememberCopiedFeedback
import com.dzshzx.zeta.ui.markdown.LazyStaticMarkdown
import com.dzshzx.zeta.ui.markdown.MarkdownTone
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private val CompactionCardPadding =
    PaddingValues(horizontal = ZetaSpacing.Lg, vertical = ZetaSpacing.MdPlus)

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
 * 上下文压缩详情整页（取代旧底部弹窗，对齐 [FileActivityPage] 与 [ArtifactDocumentPage]）： 仅由成功态压缩胶囊打开，按需经
 * `conv.notice_detail` 懒加载 64 KiB 上限内的 Markdown 摘要与统计元信息，不修改底栏上下文用量圆环；缺失锚点或无明文摘要的旧记录平滑降级展示。
 */
@Composable
fun CompactionPage(
    notice: NoticeItem,
    conversation: Conversation?,
    onBack: () -> Unit,
) {
    val bridge = LocalHubBridge.current
    val loadDetail =
        remember(bridge, conversation) {
            suspend { noticeId: String -> bridge?.noticeDetail(conversation, noticeId) }
        }
    CompactionPage(
        notice = notice,
        loadDetail = loadDetail,
        onBack = onBack,
    )
}

@Composable
internal fun CompactionPage(
    notice: NoticeItem,
    loadDetail: suspend (String) -> NoticeDetailData?,
    onBack: () -> Unit,
) {
    val noticeId = notice.id
    val hasSummary = notice.compaction?.hasSummary == true
    var reloadToken by remember(noticeId) { mutableIntStateOf(0) }
    var loadedToken by remember(noticeId) { mutableIntStateOf(-1) }
    var summaryState by
        remember(noticeId) { mutableStateOf<CompactionSummaryState>(CompactionSummaryState.Idle) }

    LaunchedEffect(noticeId, hasSummary, reloadToken, loadDetail) {
        if (noticeId.isEmpty() || !hasSummary) return@LaunchedEffect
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
    val metadata = mergeCompactionMetadata(notice.compaction, loadedDetail)
    val context = LocalContext.current
    val listState = rememberLazyListState()
    val scrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }

    MiuixPageScaffold(
        title = Strings.compactionSheetTitle(),
        subtitle = notice.said().takeIf { it.isNotBlank() }.orEmpty(),
        onBack = onBack,
        isContentScrolled = scrolled,
        actions = {
            if (summaryText.isNotEmpty()) {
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
        },
    ) { scope ->
        val padding = documentPadding(scope.contentPadding)
        LazyStaticMarkdown(
            content = summaryText,
            tone = MarkdownTone.Answer,
            modifier = Modifier.fillMaxSize().miuixPageScroll(),
            contentPadding = padding,
            listState = listState,
            header = {
                if (metadata.hasAnyStat) {
                    item(key = "compaction-stats") {
                        CompactionStatsCard(
                            metadata = metadata,
                            modifier = Modifier.padding(bottom = ZetaSpacing.MdPlus),
                        )
                    }
                }
                item(key = "compaction-summary-header") {
                    Column(
                        modifier = Modifier.fillMaxWidth().padding(bottom = ZetaSpacing.Sm),
                        verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Sm),
                    ) {
                        UsageSectionHeader(Strings.compactionSummaryTitle(), null)
                        if (summaryText.isEmpty()) {
                            CompactionSummaryFallback(
                                hasSummary = hasSummary,
                                state = activeState,
                                onRetry = { reloadToken++ },
                            )
                        }
                    }
                }
            },
            footer =
                if (loadedDetail?.truncated == true && summaryText.isNotEmpty()) {
                    {
                        item(key = "compaction-truncated") {
                            SmallNote(
                                text = Strings.compactionSummaryTruncated(),
                                modifier = Modifier.fillMaxWidth().padding(top = ZetaSpacing.Md),
                            )
                        }
                    }
                } else {
                    null
                },
        )
    }
}

@Composable
private fun CompactionStatsCard(
    metadata: CompactionMetadata,
    modifier: Modifier = Modifier,
) {
    ZetaCard(modifier = modifier.fillMaxWidth(), insideMargin = CompactionCardPadding) {
        Column(verticalArrangement = Arrangement.spacedBy(ZetaSpacing.XsPlus)) {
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
                modifier = Modifier.padding(top = ZetaSpacing.Sm),
            )
        }
    }
}

@Composable
private fun CompactionSummaryFallback(
    hasSummary: Boolean,
    state: CompactionSummaryState,
    onRetry: () -> Unit,
) {
    ZetaCard(modifier = Modifier.fillMaxWidth(), insideMargin = CompactionCardPadding) {
        when {
            !hasSummary -> SmallNote(Strings.compactionSummaryUnavailable())
            state is CompactionSummaryState.Loading ->
                LoadingPlaceholder(text = Strings.compactionSummaryLoading())
            state is CompactionSummaryState.Failed -> {
                SmallNote(Strings.compactionSummaryLoadFailed(), error = true)
                Text(
                    text = Strings.commonRetry(),
                    modifier =
                        Modifier.padding(top = ZetaSpacing.Sm)
                            .clickable(role = Role.Button, onClick = onRetry),
                    style = MiuixTheme.textStyles.body2,
                    color = MiuixTheme.colorScheme.primary,
                )
            }
            state is CompactionSummaryState.Loaded ->
                SmallNote(Strings.compactionSummaryUnavailable())
            else -> LoadingPlaceholder(text = Strings.compactionSummaryLoading())
        }
    }
}
