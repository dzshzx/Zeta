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

private val AgyShowingLinesRegex = Regex("""^Showing lines (\d+)-(\d+) of (\d+)""")
private val ClaudeCatLineRegex = Regex("""^\s*(\d+)[→\t](.*)$""")
private val GrepMatchLineRegex = Regex("""^(.+?):(\d+)(?::\d+)?:(.*)$""")
private val LsTotalLineRegex = Regex("""^total\s+\d+$""")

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

/** 仅剥离 `conv.tool_detail` 在 `head` 与结果之间拼入的单个分隔符，保留结果正文开头的空行避免行号偏移。 */
private fun stripSingleHeadSeparator(rest: String): String =
    when {
        rest.startsWith("\r\n\r\n") -> rest.substring(4)
        rest.startsWith("\n\n") -> rest.substring(2)
        rest.startsWith("\r\n") -> rest.substring(2)
        rest.startsWith("\n") -> rest.substring(1)
        else -> rest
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

/** 从 `ToolDetailData` 与步骤本地结果中拆出纯结果正文（剥离 `head` 参数 JSON，且绝不把空输出/运行中步骤的参数 JSON 漏成结果）。 */
internal fun extractFileActivityResult(step: ToolStep, data: ToolDetailData?): String {
    val raw =
        when {
            data == null -> step.resultSaid().orEmpty()
            data.head.isNotEmpty() && data.text.startsWith(data.head) ->
                stripSingleHeadSeparator(data.text.removePrefix(data.head))
            data.head.isNotEmpty() -> data.text
            step.status == ToolStatus.Running -> step.resultSaid().orEmpty()
            step.look.resultInDetail -> data.text.ifEmpty { step.resultSaid().orEmpty() }
            else -> step.resultSaid().orEmpty()
        }
    return raw.trimEnd('\r', '\n')
}

/** 将文件工具结果按类别解析为结构化行列表，供 L3 `LazyColumn` 与逻辑单测使用。 */
internal fun parseFileActivityLines(
    activity: FileActivity,
    rawText: String,
    maxLineChars: Int = MaxPreviewLineChars,
): List<FileActivityLine> {
    val clean = stripFileActivityTruncMark(rawText)
    if (clean.isBlank()) return emptyList()
    return when (activity.kind) {
        FileActivityKind.Read -> parseReadLines(activity, clean, maxLineChars)
        FileActivityKind.Grep -> parseGrepLines(clean, maxLineChars)
        FileActivityKind.Glob -> parseGlobLines(clean, maxLineChars)
        FileActivityKind.ListDirectory -> parseListDirLines(clean, maxLineChars)
        FileActivityKind.Stat -> parseStatLines(clean, maxLineChars)
    }
}

/** L2 专用的快速头尾采样解析：超出阈值时跳过中间行正则与格式化，仅解析头尾若干行。 */
internal fun parseFileActivityPreview(
    activity: FileActivity,
    rawText: String,
    maxLineChars: Int = MaxPreviewLineChars,
): FileActivityPreview {
    val clean = stripFileActivityTruncMark(rawText)
    if (clean.isBlank()) {
        return FileActivityPreview(emptyList(), emptyList(), omitted = 0, totalParsedLines = 0)
    }
    return when (activity.kind) {
        FileActivityKind.Read -> previewReadLines(activity, clean, maxLineChars)
        FileActivityKind.Grep ->
            previewFilteredLines(clean, skipEmptySearch = true, keep = { it != "--" }) {
                parseGrepLine(it, maxLineChars)
            }
        FileActivityKind.Glob ->
            previewFilteredLines(
                clean,
                skipEmptySearch = true,
                keep = { !(it.startsWith("Found ") && it.endsWith(" results")) },
            ) {
                FileActivityLine(primary = displayLine(it, maxLineChars))
            }
        FileActivityKind.ListDirectory ->
            previewFilteredLines(
                clean,
                skipEmptySearch = false,
                keep = { !LsTotalLineRegex.matches(it) && !it.startsWith("Summary:") },
            ) {
                FileActivityLine(primary = displayLine(it, maxLineChars))
            }
        FileActivityKind.Stat ->
            previewFilteredLines(clean, skipEmptySearch = false, keep = { true }) {
                FileActivityLine(primary = displayLine(it, maxLineChars))
            }
    }
}

private fun previewReadLines(
    activity: FileActivity,
    clean: String,
    maxLineChars: Int,
): FileActivityPreview {
    val rawLines = clean.split('\n')
    val startIndex =
        if (rawLines.isNotEmpty() && AgyShowingLinesRegex.containsMatchIn(rawLines[0].trim())) 1
        else 0
    val count = (rawLines.size - startIndex).coerceAtLeast(0)
    val baseLine = activity.startLine.takeIf { it > 0 } ?: 1
    if (count <= FILE_ACTIVITY_PREVIEW_MAX) {
        val all = ArrayList<FileActivityLine>(count)
        for (i in 0 until count) {
            all += parseReadLine(rawLines[startIndex + i], baseLine + i, maxLineChars)
        }
        return FileActivityPreview(
            head = all,
            tail = emptyList(),
            omitted = 0,
            totalParsedLines = count,
        )
    }
    val head = ArrayList<FileActivityLine>(FILE_ACTIVITY_PREVIEW_HEAD)
    for (i in 0 until FILE_ACTIVITY_PREVIEW_HEAD) {
        head += parseReadLine(rawLines[startIndex + i], baseLine + i, maxLineChars)
    }
    val tail = ArrayList<FileActivityLine>(FILE_ACTIVITY_PREVIEW_TAIL)
    val tailStart = count - FILE_ACTIVITY_PREVIEW_TAIL
    for (i in tailStart until count) {
        tail += parseReadLine(rawLines[startIndex + i], baseLine + i, maxLineChars)
    }
    return FileActivityPreview(
        head = head,
        tail = tail,
        omitted = count - FILE_ACTIVITY_PREVIEW_HEAD - FILE_ACTIVITY_PREVIEW_TAIL,
        totalParsedLines = count,
    )
}

private fun previewFilteredLines(
    clean: String,
    skipEmptySearch: Boolean,
    keep: (String) -> Boolean,
    parse: (String) -> FileActivityLine,
): FileActivityPreview {
    if (skipEmptySearch && isEmptySearchResult(clean)) {
        return FileActivityPreview(emptyList(), emptyList(), omitted = 0, totalParsedLines = 0)
    }
    val kept = ArrayList<String>()
    var pos = 0
    val len = clean.length
    while (pos <= len) {
        val nl = clean.indexOf('\n', pos)
        val end = if (nl < 0) len else nl
        val trimmed = clean.substring(pos, end).trim()
        if (trimmed.isNotEmpty() && keep(trimmed)) {
            kept += trimmed
        }
        if (nl < 0) break
        pos = nl + 1
    }
    val count = kept.size
    if (count <= FILE_ACTIVITY_PREVIEW_MAX) {
        return FileActivityPreview(
            head = kept.map(parse),
            tail = emptyList(),
            omitted = 0,
            totalParsedLines = count,
        )
    }
    val head = ArrayList<FileActivityLine>(FILE_ACTIVITY_PREVIEW_HEAD)
    for (i in 0 until FILE_ACTIVITY_PREVIEW_HEAD) head += parse(kept[i])
    val tail = ArrayList<FileActivityLine>(FILE_ACTIVITY_PREVIEW_TAIL)
    for (i in count - FILE_ACTIVITY_PREVIEW_TAIL until count) tail += parse(kept[i])
    return FileActivityPreview(
        head = head,
        tail = tail,
        omitted = count - FILE_ACTIVITY_PREVIEW_HEAD - FILE_ACTIVITY_PREVIEW_TAIL,
        totalParsedLines = count,
    )
}

internal fun previewFileActivityLines(lines: List<FileActivityLine>): FileActivityPreview {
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

private fun stripFileActivityTruncMark(raw: String): String =
    raw.removeSuffix(TruncMark).trimEnd('\r', '\n')

private fun isEmptySearchResult(text: String): Boolean {
    val lower = text.trim().lowercase()
    return lower == "no files found" ||
        lower == "no matches found" ||
        lower.startsWith("no matches found") ||
        lower.startsWith("found 0 ")
}

private fun parseReadLine(raw: String, fallbackLine: Int, maxLineChars: Int): FileActivityLine {
    val m = ClaudeCatLineRegex.matchEntire(raw)
    return if (m != null) {
        FileActivityLine(
            lineNumber = m.groupValues[1],
            primary = displayLine(m.groupValues[2], maxLineChars),
        )
    } else {
        FileActivityLine(
            lineNumber = fallbackLine.toString(),
            primary = displayLine(raw, maxLineChars),
        )
    }
}

private fun parseReadLines(
    activity: FileActivity,
    clean: String,
    maxLineChars: Int,
): List<FileActivityLine> {
    val rawLines = clean.split('\n')
    val startIndex =
        if (rawLines.isNotEmpty() && AgyShowingLinesRegex.containsMatchIn(rawLines[0].trim())) 1
        else 0
    val count = (rawLines.size - startIndex).coerceAtLeast(0)
    val baseLine = activity.startLine.takeIf { it > 0 } ?: 1
    val out = ArrayList<FileActivityLine>(count)
    for (i in 0 until count) {
        out += parseReadLine(rawLines[startIndex + i], baseLine + i, maxLineChars)
    }
    return out
}

private fun parseGrepLine(trimmed: String, maxLineChars: Int): FileActivityLine {
    val m = GrepMatchLineRegex.matchEntire(trimmed)
    return if (m != null) {
        val file = m.groupValues[1]
        val lineNo = m.groupValues[2]
        val snippet = m.groupValues[3].trim()
        FileActivityLine(
            lineNumber = lineNo,
            primary = "$file:$lineNo",
            secondary = snippet.takeIf { it.isNotEmpty() }?.let { displayLine(it, maxLineChars) },
        )
    } else {
        FileActivityLine(primary = displayLine(trimmed, maxLineChars))
    }
}

private fun parseGrepLines(clean: String, maxLineChars: Int): List<FileActivityLine> {
    if (isEmptySearchResult(clean)) return emptyList()
    val out = ArrayList<FileActivityLine>()
    for (raw in clean.split('\n')) {
        val trimmed = raw.trim()
        if (trimmed.isEmpty() || trimmed == "--") continue
        out += parseGrepLine(trimmed, maxLineChars)
    }
    return out
}

private fun parseGlobLines(clean: String, maxLineChars: Int): List<FileActivityLine> {
    if (isEmptySearchResult(clean)) return emptyList()
    val out = ArrayList<FileActivityLine>()
    for (raw in clean.split('\n')) {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) continue
        if (trimmed.startsWith("Found ") && trimmed.endsWith(" results")) continue
        out += FileActivityLine(primary = displayLine(trimmed, maxLineChars))
    }
    return out
}

private fun parseListDirLines(clean: String, maxLineChars: Int): List<FileActivityLine> {
    val out = ArrayList<FileActivityLine>()
    for (raw in clean.split('\n')) {
        val trimmed = raw.trim()
        if (trimmed.isEmpty() || LsTotalLineRegex.matches(trimmed)) continue
        if (trimmed.startsWith("Summary:")) continue
        out += FileActivityLine(primary = displayLine(trimmed, maxLineChars))
    }
    return out
}

private fun parseStatLines(clean: String, maxLineChars: Int): List<FileActivityLine> =
    clean
        .split('\n')
        .map { it.trim() }
        .filter { it.isNotEmpty() }
        .map { FileActivityLine(primary = displayLine(it, maxLineChars)) }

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

    val stepResult = step.resultSaid()
    val resultText =
        remember(stepResult, step.status, step.look.resultInDetail, detail) {
            extractFileActivityResult(step, detail)
        }
    val preview =
        remember(activity, resultText, inlineExpanded, filePreview != null) {
            if (inlineExpanded && filePreview == null) {
                val all = parseFileActivityLines(activity, resultText)
                val capped = all.take(MaxInlineFallbackLines)
                FileActivityPreview(
                    head = capped,
                    tail = emptyList(),
                    omitted = (all.size - capped.size).coerceAtLeast(0),
                    totalParsedLines = all.size,
                )
            } else {
                parseFileActivityPreview(activity, resultText)
            }
        }
    val loading =
        detail == null &&
            resultText.isEmpty() &&
            bridge != null &&
            step.look.resultInDetail &&
            step.status != ToolStatus.Running
    val isTruncated = activity.truncated || detail?.truncated == true
    val canOpenFile =
        activity.kind == FileActivityKind.Read && step.filePath.isNotBlank() && filePreview != null
    val extraLines =
        when {
            preview.omitted > 0 -> preview.omitted
            activity.kind == FileActivityKind.Read &&
                activity.totalLines > preview.totalParsedLines &&
                preview.totalParsedLines > 0 -> activity.totalLines - preview.totalParsedLines
            detail != null &&
                detail.totalLines > preview.totalParsedLines &&
                preview.totalParsedLines > 0 -> detail.totalLines - preview.totalParsedLines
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
