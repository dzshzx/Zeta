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

/** 选取复制用的纯结果正文：优先使用核心已剥离 `head` 的 `data.result`； 核心标明视图为空或已提供 `head` 时不把参数 JSON 当成正文漏出。 */
internal fun fileActivityCopyText(step: ToolStep, data: ToolDetailData?): String =
    when {
        data == null -> step.resultSaid().orEmpty()
        data.result.isNotEmpty() -> data.result
        data.fileActivityView?.empty == true -> ""
        data.head.isEmpty() && step.look.resultInDetail && step.status != ToolStatus.Running ->
            data.text.ifEmpty { step.resultSaid().orEmpty() }
        else -> step.resultSaid().orEmpty()
    }.trimEnd('\r', '\n')

/** 将核心下发的 [FileActivityView] 映射为展示行列表（纯渲染，不做任何 CLI 输出正则解析）。 */
internal fun fileActivityLinesFromView(
    view: FileActivityView,
    maxLineChars: Int = MaxPreviewLineChars,
): List<FileActivityLine> {
    if (view.empty) return emptyList()
    return when (view.kind) {
        FileActivityKind.Read ->
            view.readLines.map { line ->
                FileActivityLine(
                    lineNumber = line.num.takeIf { it > 0 }?.toString(),
                    primary = displayLine(line.text, maxLineChars),
                )
            }
        FileActivityKind.Grep ->
            view.grepEntries.map { entry ->
                if (entry.line > 0) {
                    val lineNo = entry.line.toString()
                    FileActivityLine(
                        lineNumber = lineNo,
                        primary = "${entry.path}:$lineNo",
                        secondary =
                            entry.text
                                .takeIf { it.isNotEmpty() }
                                ?.let {
                                    displayLine(it, maxLineChars)
                                },
                    )
                } else {
                    FileActivityLine(primary = displayLine(entry.path, maxLineChars))
                }
            }
        FileActivityKind.Glob ->
            view.globPaths.map { path ->
                FileActivityLine(primary = displayLine(path, maxLineChars))
            }
        FileActivityKind.ListDirectory ->
            view.dirEntries.map { entry ->
                val text = entry.raw.ifEmpty { if (entry.isDir) "${entry.name}/" else entry.name }
                FileActivityLine(primary = displayLine(text, maxLineChars))
            }
        FileActivityKind.Stat ->
            view.statFields.map { field ->
                val text =
                    if (field.key.isNotEmpty()) "${field.key}: ${field.value}" else field.value
                FileActivityLine(primary = displayLine(text, maxLineChars))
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
): List<FileActivityLine> {
    val clean = rawText.removeSuffix(TruncMark).trimEnd('\r', '\n')
    if (clean.isEmpty()) return emptyList()
    return clean.split('\n').map { FileActivityLine(primary = displayLine(it, maxLineChars)) }
}

private fun plainFileActivityPreview(
    rawText: String,
    maxLineChars: Int = MaxPreviewLineChars,
): FileActivityPreview {
    val lines = plainFileActivityLines(rawText, maxLineChars)
    if (lines.isEmpty()) {
        return FileActivityPreview(emptyList(), emptyList(), omitted = 0, totalParsedLines = 0)
    }
    if (lines.size <= FILE_ACTIVITY_PREVIEW_MAX) {
        return FileActivityPreview(
            head = lines,
            tail = emptyList(),
            omitted = 0,
            totalParsedLines = lines.size,
        )
    }
    return FileActivityPreview(
        head = lines.subList(0, FILE_ACTIVITY_PREVIEW_HEAD),
        tail = lines.subList(lines.size - FILE_ACTIVITY_PREVIEW_TAIL, lines.size),
        omitted = lines.size - FILE_ACTIVITY_PREVIEW_HEAD - FILE_ACTIVITY_PREVIEW_TAIL,
        totalParsedLines = lines.size,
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
            (detail?.fileActivityView?.omitted ?: step.fileActivityPreview?.omitted ?: 0) > 0 &&
            (step.look.resultInDetail || (step.id.isNotEmpty() && step.look.hasDetail)) &&
            bridge != null
    val inlineFullDetail = rememberToolDetailData(step, load = fetchInlineFull, full = true)
    val effectiveDetail =
        if (fetchInlineFull && inlineFullDetail != null) inlineFullDetail else detail
    val activeView = effectiveDetail?.fileActivityView ?: step.fileActivityPreview
    val stepResult = step.resultSaid()
    val copyText =
        remember(stepResult, step.status, step.look.resultInDetail, effectiveDetail) {
            fileActivityCopyText(step, effectiveDetail)
        }
    val preview =
        remember(activeView, copyText, inlineExpanded, filePreview != null) {
            if (inlineExpanded && filePreview == null) {
                val expandedLines =
                    when {
                        activeView != null && activeView.omitted == 0 ->
                            fileActivityLinesFromView(activeView)
                        copyText.isNotEmpty() -> plainFileActivityLines(copyText)
                        activeView != null -> fileActivityLinesFromView(activeView)
                        else -> emptyList()
                    }
                val capped = expandedLines.take(MaxInlineFallbackLines)
                FileActivityPreview(
                    head = capped,
                    tail = emptyList(),
                    omitted = (expandedLines.size - capped.size).coerceAtLeast(0),
                    totalParsedLines = expandedLines.size,
                )
            } else if (activeView != null) {
                fileActivityPreviewFromView(activeView)
            } else {
                plainFileActivityPreview(copyText)
            }
        }
    val loading =
        effectiveDetail == null &&
            activeView == null &&
            copyText.isEmpty() &&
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
                preview.omitted > 0 ||
                    isTruncated ||
                    extraLines > 0 ||
                    preview.totalParsedLines > 0 ||
                    canOpenFile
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
            } else if (preview.omitted > 0 || inlineExpanded) {
                FoldToggleRow(
                    text = if (inlineExpanded) Strings.chatCollapse() else Strings.chatExpand(),
                    expanded = inlineExpanded,
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 7.dp),
                    onToggle = openSheetOrExpand,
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
                modifier = modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 1.dp),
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
                .heightIn(min = 38.dp)
                .clickable(role = Role.Button, onClick = onClick)
                .padding(horizontal = 10.dp, vertical = 9.dp),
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
