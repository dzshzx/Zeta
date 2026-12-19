package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.FileActivity
import com.dzshzx.zeta.core.FileActivityKind
import com.dzshzx.zeta.core.ToolDetailData
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.miuix.ButtonBar
import com.dzshzx.zeta.ui.components.miuix.ButtonBarAction
import com.dzshzx.zeta.ui.components.miuix.ButtonRole
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.GlassSectionCard
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.PageBottomSheet
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.monoTextStyle
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private const val MaxSheetLineChars = 2000

/**
 * 只读文件工具 L3 全量检视底部面板（U9=A）：
 * - 使用 `PageBottomSheet(scrollable = false) + LazyColumn` 支持最多 2000 行 / 256 KiB 流畅滚动；
 * - 经 `conv.tool_detail(full = true)` 拉取完整正文（隔离 `ToolDetailCacheKey.full = true` 缓存键）；
 * - `read` 类型支持一键直达 [FilePreviewHostState] 打开原文件并定位起止行。
 */
@Composable
internal fun FileActivitySheet(
    show: Boolean,
    step: ToolStep,
    activity: FileActivity,
    previewDetail: ToolDetailData? = null,
    onDismissRequest: () -> Unit,
    onDismissFinished: (() -> Unit)? = null,
) {
    val context = LocalContext.current
    val filePreview = LocalFilePreviewHost.current
    val bridge = LocalHubBridge.current
    val shouldFetchFull = show && step.status != ToolStatus.Running && step.canFetchDetail()
    val fullDetail = rememberToolDetailData(step, load = shouldFetchFull, full = true)
    val activeView =
        fullDetail?.fileActivityView ?: previewDetail?.fileActivityView ?: step.fileActivityPreview
    val stepResult = step.resultSaid()
    val fullText =
        remember(stepResult, step.status, step.look.resultInDetail, fullDetail, previewDetail) {
            fileActivityCopyText(step, fullDetail ?: previewDetail)
        }
    val lines =
        remember(activeView, if (activeView == null) fullText else null) {
            if (activeView != null) {
                fileActivityLinesFromView(activeView, maxLineChars = MaxSheetLineChars)
            } else {
                plainFileActivityLines(fullText, maxLineChars = MaxSheetLineChars)
            }
        }
    val waitingForFull = shouldFetchFull && fullDetail == null && bridge != null
    val fallbackOmitted = waitingForFull && (activeView?.omitted ?: 0) > 0
    val loading = waitingForFull && (lines.isEmpty() || fallbackOmitted)
    val isTruncated = fullDetail?.truncated == true || activity.truncated
    val totalLines =
        (fullDetail?.totalLines ?: 0).takeIf { it > 0 }
            ?: activity.totalLines.takeIf { it > 0 }
            ?: 0
    val canOpenFile =
        activity.kind == FileActivityKind.Read && step.filePath.isNotBlank() && filePreview != null
    val title = step.titleSaid().ifBlank { fileActivityKindLabel(activity.kind) }
    val meta = fileActivityMetaText(activity)
    val numberWidth =
        remember(lines, activity.kind) { fileActivityNumberWidth(activity.kind, lines) }
    val style = remember { monoTextStyle(fontSize = 12.sp, lineHeight = 18.sp) }
    val numberStyle = remember(style) { style.copy(fontFeatureSettings = "tnum") }
    val palette = rememberDiffPalette()

    val openSourceAction =
        if (canOpenFile) {
            ButtonBarAction(
                text = Strings.fileActivityOpenFile(),
                role = ButtonRole.Primary,
                onClick = {
                    onDismissRequest()
                    filePreview.openFileLink(activity.fileLinkTarget(step.filePath))
                },
            )
        } else {
            null
        }
    val copyContentAction =
        if (!loading && fullText.isNotEmpty()) {
            ButtonBarAction(
                text = Strings.fileActivityCopyContent(),
                role = if (openSourceAction == null) ButtonRole.Primary else ButtonRole.Normal,
                onClick = { copyText(context, "content", fullText) },
            )
        } else {
            null
        }
    val copyPathAction =
        if (openSourceAction == null && step.filePath.isNotBlank()) {
            ButtonBarAction(
                text = Strings.chatCopyFilePath(),
                role = if (copyContentAction == null) ButtonRole.Primary else ButtonRole.Normal,
                onClick = { copyText(context, "path", step.filePath) },
            )
        } else {
            null
        }

    PageBottomSheet(
        show = show,
        onDismissRequest = onDismissRequest,
        onDismissFinished = onDismissFinished,
        title = title,
        scrollable = false,
        headerBottomContent =
            if (step.filePath.isNotBlank() || meta != null) {
                { FileActivitySheetMetaBar(path = step.filePath, meta = meta) }
            } else {
                null
            },
        bottomBar =
            if (copyPathAction != null || copyContentAction != null || openSourceAction != null) {
                { ButtonBar(copyPathAction, copyContentAction, openSourceAction) }
            } else {
                null
            },
    ) {
        if (isTruncated && !loading) {
            SmallNote(
                text =
                    if (totalLines > 0) Strings.fileActivityTruncatedSummary(totalLines)
                    else Strings.fileActivityTruncatedNote(),
                modifier = Modifier.fillMaxWidth().padding(horizontal = 4.dp),
            )
        }
        when {
            loading -> {
                LoadingPlaceholder(
                    modifier = Modifier.fillMaxWidth().padding(vertical = 24.dp),
                    fill = false,
                )
            }
            lines.isEmpty() -> {
                GlassSectionCard(insideMargin = PaddingValues(14.dp)) {
                    SmallNote(
                        fileActivityEmptyText(activity.kind),
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            }
            else -> {
                val listState = rememberLazyListState()
                GlassSectionCard(
                    modifier = Modifier.weight(1f, fill = false),
                    insideMargin = PaddingValues(vertical = 8.dp),
                ) {
                    ProvideSelectionScrollViewport(
                        scrollable = listState,
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        TextSelectionContainer(Modifier.fillMaxWidth(), scrollsInternally = true) {
                            LazyColumn(
                                state = listState,
                                modifier = Modifier.fillMaxWidth(),
                                contentPadding = PaddingValues(vertical = 2.dp),
                            ) {
                                itemsIndexed(
                                    items = lines,
                                    key = { index, _ -> index },
                                ) { _, line ->
                                    FileActivityLineRow(
                                        kind = activity.kind,
                                        line = line,
                                        numberWidth = numberWidth,
                                        style = style,
                                        numberStyle = numberStyle,
                                        palette = palette,
                                        compact = false,
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun FileActivitySheetMetaBar(path: String, meta: String?) {
    val colors = MiuixTheme.colorScheme
    Column(
        modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (path.isNotBlank()) {
                Text(
                    text = path,
                    style =
                        MiuixTheme.textStyles.footnote2.copy(
                            fontFamily = MonoFont,
                            fontSize = 11.5.sp,
                        ),
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.MiddleEllipsis,
                    modifier = Modifier.weight(1f),
                )
                CopyIconButton(
                    text = path,
                    size = IconButtonSize.Mini,
                    tint = colors.onSurfaceVariantSummary,
                    contentDescription = Strings.chatCopyFilePath(),
                )
            } else if (meta != null) {
                Text(
                    text = meta,
                    style =
                        MiuixTheme.textStyles.footnote2.copy(
                            fontSize = 11.5.sp,
                            fontFeatureSettings = "tnum",
                        ),
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        if (path.isNotBlank() && meta != null) {
            Text(
                text = meta,
                style =
                    MiuixTheme.textStyles.footnote2.copy(
                        fontSize = 11.sp,
                        fontFeatureSettings = "tnum",
                    ),
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
            )
        }
    }
}
