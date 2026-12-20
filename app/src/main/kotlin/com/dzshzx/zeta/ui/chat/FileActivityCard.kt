package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.FileActivity
import com.dzshzx.zeta.core.FileActivityKind
import com.dzshzx.zeta.core.FileActivityView
import com.dzshzx.zeta.core.FileLinkTarget
import com.dzshzx.zeta.core.ToolDetailData
import com.dzshzx.zeta.core.ToolStatus
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.FoldToggleRow
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import com.dzshzx.zeta.ui.components.miuix.pageBlock
import com.dzshzx.zeta.ui.components.miuix.rememberWorkInk
import com.dzshzx.zeta.ui.components.monoTextStyle
import top.yukonga.miuix.kmp.basic.HorizontalDivider
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal const val FILE_ACTIVITY_PREVIEW_MAX = 10
internal const val FILE_ACTIVITY_PREVIEW_HEAD = 6
internal const val FILE_ACTIVITY_PREVIEW_TAIL = 3
private const val MaxPreviewLineChars = 240
private const val MaxInlineFallbackLines = 80
private const val TruncMark = "\n…"

@Immutable
internal data class FileActivityLine(
    val lineNumber: String? = null,
    val primary: String,
    val secondary: String? = null,
)

@Immutable
internal data class FileActivityPreview(
    val head: List<FileActivityLine>,
    val tail: List<FileActivityLine>,
    val omitted: Int,
    val totalParsedLines: Int,
)

/** L1 折叠步骤行尾的等宽数字计数徽标文本（5 类只读文件工具）；无有效计数时返回 null。 */
internal fun fileActivityBadgeText(activity: FileActivity): String? =
    when (activity.kind) {
        FileActivityKind.Read -> {
            when {
                activity.startLine > 0 && activity.endLine >= activity.startLine -> {
                    val fullFromStart =
                        activity.startLine == 1 &&
                            !activity.truncated &&
                            (activity.totalLines == 0 || activity.endLine >= activity.totalLines)
                    when {
                        fullFromStart -> Strings.fileActivityLines(activity.endLine)
                        activity.startLine == activity.endLine -> "L${activity.startLine}"
                        else -> "L${activity.startLine}–${activity.endLine}"
                    }
                }
                activity.totalLines > 0 -> Strings.fileActivityLines(activity.totalLines)
                else -> null
            }
        }
        FileActivityKind.Grep -> {
            when {
                activity.matchCount > 0 && activity.fileCount > 0 ->
                    Strings.fileActivityMatchesInFiles(activity.matchCount, activity.fileCount)
                activity.matchCount > 0 -> Strings.fileActivityMatches(activity.matchCount)
                activity.fileCount > 0 -> Strings.fileActivityFiles(activity.fileCount)
                else -> Strings.fileActivityMatches(0)
            }
        }
        FileActivityKind.Glob -> Strings.fileActivityFiles(activity.fileCount)
        FileActivityKind.ListDirectory -> Strings.fileActivityEntries(activity.entryCount)
        FileActivityKind.Stat -> {
            when {
                activity.totalLines > 0 -> Strings.fileActivityLines(activity.totalLines)
                activity.entryCount > 0 -> Strings.fileActivityEntries(activity.entryCount)
                else -> null
            }
        }
    }

/** L2/L3 头部类别短标签。 */
internal fun fileActivityKindLabel(kind: FileActivityKind): String =
    when (kind) {
        FileActivityKind.Read -> Strings.fileActivityKindRead()
        FileActivityKind.Grep -> Strings.fileActivityKindGrep()
        FileActivityKind.Glob -> Strings.fileActivityKindGlob()
        FileActivityKind.ListDirectory -> Strings.fileActivityKindListDir()
        FileActivityKind.Stat -> Strings.fileActivityKindStat()
    }

/** L2/L3 头部元信息摘要（如起止行号、命中统计）。 */
internal fun fileActivityMetaText(activity: FileActivity): String? =
    when (activity.kind) {
        FileActivityKind.Read ->
            when {
                activity.startLine > 0 && activity.endLine >= activity.startLine ->
                    if (activity.totalLines > 0) {
                        Strings.fileActivityLineRangeOf(
                            activity.startLine,
                            activity.endLine,
                            activity.totalLines,
                        )
                    } else {
                        Strings.fileActivityLineRange(activity.startLine, activity.endLine)
                    }
                activity.totalLines > 0 -> Strings.fileActivityLines(activity.totalLines)
                else -> null
            }
        else -> fileActivityBadgeText(activity)
    }

internal fun fileActivityNumberWidth(kind: FileActivityKind, lines: List<FileActivityLine>): Int =
    if (kind == FileActivityKind.Read) {
        lines.maxOfOrNull { it.lineNumber?.length ?: 0 } ?: 0
    } else {
        0
    }

internal fun fileActivityEmptyText(kind: FileActivityKind): String =
    if (kind == FileActivityKind.Grep || kind == FileActivityKind.Glob) {
        Strings.fileActivityNoMatches()
    } else {
        Strings.fileActivityEmpty()
    }

internal fun FileActivity.fileLinkTarget(path: String): FileLinkTarget =
    FileLinkTarget(
        path = path,
        startLine = startLine.takeIf { it > 0 },
        endLine = endLine.takeIf { it > 0 },
    )

internal fun ToolStep.canFetchDetail(): Boolean =
    look.resultInDetail || (id.isNotEmpty() && look.hasDetail)

private fun fileActivityViewItemCount(view: FileActivityView): Int {
    if (view.empty) return 0
    return when (view.kind) {
        FileActivityKind.Read -> view.readLines.size
        FileActivityKind.Grep -> view.grepEntries.size
        FileActivityKind.Glob -> view.globPaths.size
        FileActivityKind.ListDirectory -> view.dirEntries.size
        FileActivityKind.Stat -> view.statFields.size
    }
}

private fun stripDetailHead(text: String, head: String): String {
    if (head.isEmpty()) return text
    if (text == head) return ""
    if (!text.startsWith(head)) return text
    val rest = text.substring(head.length)
    return when {
        rest.startsWith("\r\n\r\n") -> rest.substring(4)
        rest.startsWith("\n\n") -> rest.substring(2)
        rest.startsWith("\r\n") -> rest.substring(2)
        rest.startsWith("\n") -> rest.substring(1)
        else -> rest
    }
}

/** 选取复制用的纯结果正文：优先使用核心已剥离 `head` 的 `data.result`；降级或视图为空时绝不把参数 JSON 当成正文漏出。 */
internal fun fileActivityCopyText(step: ToolStep, data: ToolDetailData?): String =
    when {
        data == null -> step.resultSaid().orEmpty()
        data.result.isNotEmpty() -> data.result
        data.fileActivityView?.empty == true -> ""
        data.degraded && data.fileActivityView == null ->
            if (!step.look.resultInDetail) step.resultSaid().orEmpty() else ""
        !data.degraded &&
            data.fileActivityView == null &&
            data.head.isNotEmpty() &&
            step.look.resultInDetail &&
            step.status != ToolStatus.Running ->
            if (data.text.startsWith(data.head)) {
                stripDetailHead(data.text, data.head)
            } else {
                step.resultSaid().orEmpty()
            }
        !data.degraded &&
            data.head.isEmpty() &&
            step.look.resultInDetail &&
            step.status != ToolStatus.Running -> data.text.ifEmpty { step.resultSaid().orEmpty() }
        else -> step.resultSaid().orEmpty()
    }.trimEnd('\r', '\n')

/** 将核心下发的 [FileActivityView] 映射为展示行列表（纯渲染，不做任何 CLI 输出正则解析）。 */
internal fun fileActivityLinesFromView(
    view: FileActivityView,
    maxLineChars: Int = MaxPreviewLineChars,
    limit: Int = Int.MAX_VALUE,
): List<FileActivityLine> {
    if (view.empty || limit <= 0) return emptyList()
    return when (view.kind) {
        FileActivityKind.Read -> {
            val count = minOf(view.readLines.size, limit)
            ArrayList<FileActivityLine>(count).apply {
                for (i in 0 until count) {
                    val line = view.readLines[i]
                    add(
                        FileActivityLine(
                            lineNumber = line.num.takeIf { it > 0 }?.toString(),
                            primary = displayLine(line.text, maxLineChars),
                        ),
                    )
                }
            }
        }
        FileActivityKind.Grep -> {
            val count = minOf(view.grepEntries.size, limit)
            ArrayList<FileActivityLine>(count).apply {
                for (i in 0 until count) {
                    val entry = view.grepEntries[i]
                    if (entry.line > 0) {
                        val lineNo = entry.line.toString()
                        add(
                            FileActivityLine(
                                lineNumber = lineNo,
                                primary = "${entry.path}:$lineNo",
                                secondary =
                                    entry.text
                                        .takeIf { it.isNotEmpty() }
                                        ?.let {
                                            displayLine(it, maxLineChars)
                                        },
                            ),
                        )
                    } else {
                        add(FileActivityLine(primary = displayLine(entry.path, maxLineChars)))
                    }
                }
            }
        }
        FileActivityKind.Glob -> {
            val count = minOf(view.globPaths.size, limit)
            ArrayList<FileActivityLine>(count).apply {
                for (i in 0 until count) {
                    add(FileActivityLine(primary = displayLine(view.globPaths[i], maxLineChars)))
                }
            }
        }
        FileActivityKind.ListDirectory -> {
            val count = minOf(view.dirEntries.size, limit)
            ArrayList<FileActivityLine>(count).apply {
                for (i in 0 until count) {
                    val entry = view.dirEntries[i]
                    val text =
                        entry.raw.ifEmpty { if (entry.isDir) "${entry.name}/" else entry.name }
                    add(FileActivityLine(primary = displayLine(text, maxLineChars)))
                }
            }
        }
        FileActivityKind.Stat -> {
            val count = minOf(view.statFields.size, limit)
            ArrayList<FileActivityLine>(count).apply {
                for (i in 0 until count) {
                    val field = view.statFields[i]
                    val text =
                        if (field.key.isNotEmpty()) "${field.key}: ${field.value}" else field.value
                    add(FileActivityLine(primary = displayLine(text, maxLineChars)))
                }
            }
        }
    }
}

/** 将核心下发的 [FileActivityView] 转为头尾预览；`omitted > 0` 时按 `headCount` 切分头尾。 */
internal fun fileActivityPreviewFromView(
    view: FileActivityView,
    maxLineChars: Int = MaxPreviewLineChars,
): FileActivityPreview {
    val lines = fileActivityLinesFromView(view, maxLineChars)
    if (lines.isEmpty()) {
        return FileActivityPreview(emptyList(), emptyList(), omitted = 0, totalParsedLines = 0)
    }
    if (view.omitted > 0) {
        val headCount = view.headCount.coerceIn(0, lines.size)
        return FileActivityPreview(
            head = lines.subList(0, headCount),
            tail = lines.subList(headCount, lines.size),
            omitted = view.omitted,
            totalParsedLines = lines.size + view.omitted,
        )
    }
    return FileActivityPreview(
        head = lines,
        tail = emptyList(),
        omitted = 0,
        totalParsedLines = lines.size,
    )
}

/** 无核心视图时的纯文本兜底逐行映射，不做任何 CLI 输出解析。 */
internal fun plainFileActivityLines(
    rawText: String,
    maxLineChars: Int = MaxPreviewLineChars,
    limit: Int = Int.MAX_VALUE,
): List<FileActivityLine> {
    if (limit <= 0) return emptyList()
    val clean = rawText.removeSuffix(TruncMark).trimEnd('\r', '\n')
    if (clean.isEmpty()) return emptyList()
    val out = ArrayList<FileActivityLine>(minOf(limit, 16))
    var start = 0
    while (out.size < limit) {
        val nl = clean.indexOf('\n', start)
        if (nl < 0) {
            out.add(
                FileActivityLine(
                    primary = displayLine(clean.substring(start).removeSuffix("\r"), maxLineChars),
                ),
            )
            break
        }
        out.add(
            FileActivityLine(
                primary = displayLine(clean.substring(start, nl).removeSuffix("\r"), maxLineChars),
            ),
        )
        start = nl + 1
    }
    return out
}

private fun countPlainLines(rawText: String): Int {
    val clean = rawText.removeSuffix(TruncMark).trimEnd('\r', '\n')
    if (clean.isEmpty()) return 0
    var count = 1
    for (i in 0 until clean.length) {
        if (clean[i] == '\n') count++
    }
    return count
}

private fun plainFileActivityPreview(
    rawText: String,
    maxLineChars: Int = MaxPreviewLineChars,
): FileActivityPreview {
    val clean = rawText.removeSuffix(TruncMark).trimEnd('\r', '\n')
    if (clean.isEmpty()) {
        return FileActivityPreview(emptyList(), emptyList(), omitted = 0, totalParsedLines = 0)
    }
    val head = ArrayList<FileActivityLine>(FILE_ACTIVITY_PREVIEW_MAX)
    var start = 0
    var headEnd = 0
    var truncated = false
    while (true) {
        val nl = clean.indexOf('\n', start)
        if (nl < 0) {
            head.add(
                FileActivityLine(
                    primary = displayLine(clean.substring(start).removeSuffix("\r"), maxLineChars),
                ),
            )
            break
        }
        head.add(
            FileActivityLine(
                primary = displayLine(clean.substring(start, nl).removeSuffix("\r"), maxLineChars),
            ),
        )
        start = nl + 1
        if (head.size == FILE_ACTIVITY_PREVIEW_HEAD) {
            headEnd = start
        }
        if (head.size == FILE_ACTIVITY_PREVIEW_MAX) {
            truncated = true
            break
        }
    }
    if (!truncated) {
        return FileActivityPreview(
            head = head,
            tail = emptyList(),
            omitted = 0,
            totalParsedLines = head.size,
        )
    }
    val tail = ArrayList<FileActivityLine>(FILE_ACTIVITY_PREVIEW_TAIL)
    var tailEnd = clean.length
    var tailStart = clean.length
    repeat(FILE_ACTIVITY_PREVIEW_TAIL) {
        val nl = clean.lastIndexOf('\n', tailEnd - 1)
        val lineStart = if (nl < 0) 0 else nl + 1
        tail.add(
            FileActivityLine(
                primary =
                    displayLine(
                        clean.substring(lineStart, tailEnd).removeSuffix("\r"),
                        maxLineChars,
                    ),
            ),
        )
        tailStart = lineStart
        tailEnd = nl
    }
    tail.reverse()
    var omitted = 0
    for (i in headEnd until tailStart) {
        if (clean[i] == '\n') omitted++
    }
    return FileActivityPreview(
        head = head.subList(0, FILE_ACTIVITY_PREVIEW_HEAD),
        tail = tail,
        omitted = omitted,
        totalParsedLines = FILE_ACTIVITY_PREVIEW_HEAD + omitted + FILE_ACTIVITY_PREVIEW_TAIL,
    )
}

/** L1 折叠态工具行尾的 `tnum` 计数徽标，仅在只读文件工具成功完成且存在有效计数时绘制。 */
@Composable
internal fun FileActivityBadge(step: ToolStep, modifier: Modifier = Modifier) {
    val activity = step.look.fileActivity ?: return
    if (step.status != ToolStatus.Success) return
    val text = fileActivityBadgeText(activity) ?: return
    Text(
        text = text,
        style =
            MiuixTheme.textStyles.footnote1.copy(
                fontSize = 11.5.sp,
                fontFeatureSettings = "tnum",
            ),
        color = rememberWorkInk().muted,
        maxLines = 1,
        modifier = modifier.padding(start = 8.dp),
    )
}

/**
 * 只读文件工具（`read`/`grep`/`glob`/`list_directory`/`stat`）L2 结构化头尾预览卡片。 严格不使用 `verticalScroll`，避免与聊天列表
 * `LazyColumn` 发生嵌套纵向滚动冲突；长结果仅展示头尾若干行，点击底部或省略条打开 L3 [FileActivitySheet]。
 */
@Composable
internal fun FileActivityCard(
    step: ToolStep,
    activity: FileActivity,
    detail: ToolDetailData?,
    place: StepPlace,
    modifier: Modifier = Modifier,
) {
    val filePreview = LocalFilePreviewHost.current
    val bridge = LocalHubBridge.current
    val saveKey = step.id.ifEmpty { "${activity.kind.wire}:${step.filePath}" }
    var showSheet by rememberSaveable(saveKey) { mutableStateOf(false) }
    var sheetMounted by remember(saveKey) { mutableStateOf(showSheet) }
    var inlineExpanded by rememberSaveable(saveKey) { mutableStateOf(false) }
    LaunchedEffect(showSheet) {
        if (showSheet) sheetMounted = true
    }

    val fetchInlineFull =
        inlineExpanded &&
            filePreview == null &&
            step.status != ToolStatus.Running &&
            (detail?.fileActivityView?.omitted ?: step.fileActivityPreview?.omitted ?: 0) > 0 &&
            step.canFetchDetail() &&
            bridge != null
    val inlineFullDetail =
        if (fetchInlineFull) rememberToolDetailData(step, load = true, full = true) else null
    val effectiveDetail =
        if (fetchInlineFull && inlineFullDetail != null) inlineFullDetail else detail
    val activeView = effectiveDetail?.fileActivityView ?: step.fileActivityPreview
    val stepResult = step.resultSaid()
    val needFallback =
        activeView == null ||
            (inlineExpanded &&
                filePreview == null &&
                activeView.omitted > 0 &&
                !(fetchInlineFull && inlineFullDetail == null))
    val fallbackText =
        remember(
            needFallback,
            stepResult,
            step.status,
            step.look.resultInDetail,
            effectiveDetail,
        ) {
            if (needFallback) fileActivityCopyText(step, effectiveDetail) else ""
        }
    val preview =
        remember(activeView, fallbackText, inlineExpanded, filePreview != null) {
            if (inlineExpanded && filePreview == null) {
                if (activeView != null && activeView.omitted > 0 && fallbackText.isEmpty()) {
                    fileActivityPreviewFromView(activeView)
                } else {
                    val (capped, totalLines) =
                        when {
                            activeView != null && activeView.omitted == 0 ->
                                fileActivityLinesFromView(
                                    activeView,
                                    limit = MaxInlineFallbackLines,
                                ) to fileActivityViewItemCount(activeView)
                            fallbackText.isNotEmpty() ->
                                plainFileActivityLines(
                                    fallbackText,
                                    limit = MaxInlineFallbackLines,
                                ) to countPlainLines(fallbackText)
                            else -> emptyList<FileActivityLine>() to 0
                        }
                    FileActivityPreview(
                        head = capped,
                        tail = emptyList(),
                        omitted = (totalLines - capped.size).coerceAtLeast(0),
                        totalParsedLines = totalLines,
                    )
                }
            } else if (activeView != null) {
                fileActivityPreviewFromView(activeView)
            } else {
                plainFileActivityPreview(fallbackText)
            }
        }
    val loading =
        effectiveDetail == null &&
            activeView == null &&
            fallbackText.isEmpty() &&
            bridge != null &&
            step.look.resultInDetail &&
            step.status != ToolStatus.Running
    val isTruncated = activity.truncated || effectiveDetail?.truncated == true
    val canOpenFile =
        activity.kind == FileActivityKind.Read && step.filePath.isNotBlank() && filePreview != null
    val extraLines =
        when {
            preview.omitted > 0 -> preview.omitted
            activity.kind == FileActivityKind.Read &&
                activity.totalLines > preview.totalParsedLines &&
                preview.totalParsedLines > 0 -> activity.totalLines - preview.totalParsedLines
            effectiveDetail != null &&
                effectiveDetail.totalLines > preview.totalParsedLines &&
                preview.totalParsedLines > 0 ->
                effectiveDetail.totalLines - preview.totalParsedLines
            else -> 0
        }
    val openSheetOrExpand = {
        if (filePreview != null) {
            sheetMounted = true
            showSheet = true
        } else {
            inlineExpanded = !inlineExpanded
        }
    }
    val openSourceFile = {
        if (canOpenFile) {
            filePreview.openFileLink(activity.fileLinkTarget(step.filePath))
        }
    }
    val surface = if (place == StepPlace.Flat) Modifier.nestedBlock() else Modifier.pageBlock()
    val numberWidth =
        remember(preview, activity.kind) {
            maxOf(
                fileActivityNumberWidth(activity.kind, preview.head),
                fileActivityNumberWidth(activity.kind, preview.tail),
            )
        }
    val showFooter =
        !loading &&
            if (filePreview != null) {
                isTruncated || extraLines > 0 || preview.totalParsedLines > 0 || canOpenFile
            } else {
                preview.omitted > 0 || inlineExpanded
            }

    Column(modifier = modifier.fillMaxWidth().then(surface)) {
        FileActivityHeader(
            path = step.filePath,
            activity = activity,
            canOpenFile = canOpenFile,
            onOpenFile = openSourceFile,
        )
        HorizontalDivider(thickness = 0.5.dp, color = rememberWorkInk().border)
        when {
            loading -> {
                SmallNote(
                    Strings.commonReading(),
                    Modifier.padding(horizontal = 10.dp, vertical = 8.dp),
                )
            }
            preview.totalParsedLines == 0 -> {
                SmallNote(
                    fileActivityEmptyText(activity.kind),
                    Modifier.padding(horizontal = 10.dp, vertical = 8.dp),
                )
            }
            else -> {
                FileActivityPreviewBody(
                    kind = activity.kind,
                    preview = preview,
                    numberWidth = numberWidth,
                    onClickOmitted = openSheetOrExpand,
                )
            }
        }
        if (isTruncated && preview.omitted == 0 && !showFooter) {
            SmallNote(
                Strings.fileActivityTruncatedNote(),
                Modifier.padding(horizontal = 10.dp).padding(bottom = 8.dp),
            )
        }
        if (showFooter) {
            HorizontalDivider(thickness = 0.5.dp, color = rememberWorkInk().border)
            if (filePreview != null) {
                FileActivityFooter(
                    omitted = preview.omitted,
                    extraLines = extraLines,
                    onClick = openSheetOrExpand,
                )
            } else {
                FoldToggleRow(
                    text = if (inlineExpanded) Strings.chatCollapse() else Strings.chatExpand(),
                    expanded = inlineExpanded,
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 10.dp),
                    onToggle = openSheetOrExpand,
                    minHeight = 40.dp,
                    trailing =
                        if (!inlineExpanded && preview.omitted > 0) {
                            Strings.chatOmittedLines(preview.omitted)
                        } else {
                            null
                        },
                )
            }
        }
    }

    if (filePreview != null && sheetMounted) {
        FileActivitySheet(
            show = showSheet,
            step = step,
            activity = activity,
            previewDetail = detail,
            onDismissRequest = { showSheet = false },
            onDismissFinished = { if (!showSheet) sheetMounted = false },
        )
    }
}

@Composable
private fun FileActivityHeader(
    path: String,
    activity: FileActivity,
    canOpenFile: Boolean,
    onOpenFile: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val kindLabel = fileActivityKindLabel(activity.kind)
    val meta = fileActivityMetaText(activity)
    val hasPath = path.isNotBlank()
    Row(
        modifier =
            Modifier.fillMaxWidth().padding(start = 10.dp, end = 6.dp, top = 4.dp, bottom = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        Text(
            text = kindLabel,
            style = MiuixTheme.textStyles.footnote2.copy(fontSize = 11.sp),
            color = colors.onSurfaceVariantSummary,
            maxLines = 1,
        )
        if (hasPath) {
            CopyPathMenu(path = path, modifier = Modifier.weight(1f)) {
                Text(
                    text = path,
                    style =
                        MiuixTheme.textStyles.footnote2.copy(
                            fontFamily = MonoFont,
                            fontSize = 11.sp,
                        ),
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.MiddleEllipsis,
                )
            }
        } else if (meta != null) {
            Text(
                text = meta,
                style =
                    MiuixTheme.textStyles.footnote2.copy(
                        fontSize = 11.sp,
                        fontFeatureSettings = "tnum",
                    ),
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
        } else {
            Spacer(Modifier.weight(1f))
        }
        if (hasPath && meta != null && activity.kind == FileActivityKind.Read) {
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
        if (canOpenFile) {
            Box(
                modifier =
                    Modifier.size(28.dp)
                        .clip(SquircleShape(ZetaCorner.Control))
                        .clickable(
                            role = Role.Button,
                            onClickLabel = Strings.fileActivityOpenFile(),
                            onClick = onOpenFile,
                        ),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = MiuixSymbolIcons.Forward,
                    contentDescription = Strings.fileActivityOpenFile(),
                    modifier = Modifier.size(14.dp),
                    tint = colors.primary,
                )
            }
        }
        if (hasPath) {
            CopyIconButton(
                text = path,
                size = IconButtonSize.Mini,
                tint = colors.onSurfaceVariantSummary,
                contentDescription = Strings.chatCopyFilePath(),
            )
        }
    }
}

@Composable
private fun FileActivityPreviewBody(
    kind: FileActivityKind,
    preview: FileActivityPreview,
    numberWidth: Int,
    onClickOmitted: () -> Unit,
) {
    val style = remember { monoTextStyle(fontSize = 11.5.sp, lineHeight = 16.5.sp) }
    val numberStyle = remember(style) { style.copy(fontFeatureSettings = "tnum") }
    val palette = rememberDiffPalette()
    TextSelectionContainer(Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
            preview.head.forEach { line ->
                FileActivityLineRow(
                    kind = kind,
                    line = line,
                    numberWidth = numberWidth,
                    style = style,
                    numberStyle = numberStyle,
                    palette = palette,
                    compact = true,
                )
            }
            if (preview.omitted > 0) {
                HunkGap(
                    palette = palette,
                    modifier =
                        Modifier.clickable(
                            role = Role.Button,
                            onClickLabel = Strings.fileActivityViewFull(),
                            onClick = onClickOmitted,
                        ),
                )
            }
            preview.tail.forEach { line ->
                FileActivityLineRow(
                    kind = kind,
                    line = line,
                    numberWidth = numberWidth,
                    style = style,
                    numberStyle = numberStyle,
                    palette = palette,
                    compact = true,
                )
            }
        }
    }
}

@Composable
internal fun FileActivityLineRow(
    kind: FileActivityKind,
    line: FileActivityLine,
    numberWidth: Int,
    style: TextStyle,
    numberStyle: TextStyle,
    palette: DiffPalette,
    compact: Boolean,
    modifier: Modifier = Modifier,
) {
    when (kind) {
        FileActivityKind.Read -> {
            Row(
                modifier = modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 1.dp),
                verticalAlignment = Alignment.Top,
            ) {
                if (numberWidth > 0 && line.lineNumber != null) {
                    DisableSelection {
                        Text(
                            text = line.lineNumber.padStart(numberWidth),
                            style = numberStyle,
                            color = palette.number,
                            softWrap = false,
                            maxLines = 1,
                            modifier = Modifier.padding(end = 8.dp),
                        )
                    }
                }
                SelectableText(
                    text = line.primary,
                    style = style,
                    color = palette.text,
                    softWrap = true,
                    maxLines = if (compact) 2 else Int.MAX_VALUE,
                    overflow = if (compact) TextOverflow.Ellipsis else TextOverflow.Clip,
                    modifier = Modifier.weight(1f),
                )
            }
        }
        FileActivityKind.Grep -> {
            Column(
                modifier = modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 2.dp),
            ) {
                Text(
                    text = line.primary,
                    style = numberStyle,
                    color = if (line.secondary != null) palette.number else palette.text,
                    maxLines = 1,
                    overflow = TextOverflow.MiddleEllipsis,
                )
                if (line.secondary != null) {
                    SelectableText(
                        text = line.secondary,
                        style = style,
                        color = palette.text,
                        softWrap = !compact,
                        maxLines = if (compact) 2 else Int.MAX_VALUE,
                        overflow = if (compact) TextOverflow.Ellipsis else TextOverflow.Clip,
                        modifier = Modifier.padding(top = 1.dp),
                    )
                }
            }
        }
        FileActivityKind.Glob,
        FileActivityKind.ListDirectory,
        FileActivityKind.Stat -> {
            Row(
                modifier = modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 1.5.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                SelectableText(
                    text = line.primary,
                    style = style,
                    color = palette.text,
                    softWrap = !compact,
                    maxLines = if (compact) 1 else Int.MAX_VALUE,
                    overflow = if (compact) TextOverflow.MiddleEllipsis else TextOverflow.Clip,
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@Composable
private fun FileActivityFooter(
    omitted: Int,
    extraLines: Int,
    onClick: () -> Unit,
) {
    val colors = MiuixTheme.colorScheme
    val countLabel =
        when {
            omitted > 0 -> Strings.chatOmittedLines(omitted)
            extraLines > 0 -> Strings.fileActivityMoreLines(extraLines)
            else -> null
        }
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .heightIn(min = 40.dp)
                .clickable(role = Role.Button, onClick = onClick)
                .padding(horizontal = 10.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = Strings.fileActivityViewFull(),
            style =
                MiuixTheme.textStyles.footnote1.copy(
                    fontSize = 12.sp,
                    fontWeight = ZetaFontWeight.Label,
                ),
            color = colors.primary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        if (countLabel != null) {
            Text(
                text = countLabel,
                style =
                    MiuixTheme.textStyles.footnote2.copy(
                        fontSize = 11.sp,
                        fontFeatureSettings = "tnum",
                    ),
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
                modifier = Modifier.padding(start = 8.dp, end = 4.dp),
            )
        }
        Icon(
            imageVector = MiuixSymbolIcons.ChevronForward,
            contentDescription = null,
            modifier = Modifier.size(15.dp),
            tint = colors.onSurfaceVariantSummary,
        )
    }
}
