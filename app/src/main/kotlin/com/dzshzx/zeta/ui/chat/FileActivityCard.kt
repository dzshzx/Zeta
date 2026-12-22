package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.clickable
import androidx.compose.foundation.indication
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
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
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.FoldToggleRow
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.TransparentTouchTargetBox
import com.dzshzx.zeta.ui.components.miuix.WorkCardDivider
import com.dzshzx.zeta.ui.components.miuix.WorkCardFooter
import com.dzshzx.zeta.ui.components.miuix.WorkCardFooterMinHeight
import com.dzshzx.zeta.ui.components.miuix.WorkCardFooterPadding
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import com.dzshzx.zeta.ui.components.miuix.pageBlock
import com.dzshzx.zeta.ui.components.miuix.rememberWorkInk
import com.dzshzx.zeta.ui.components.monoTextStyle
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.squircle.squircleClip
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal const val FILE_ACTIVITY_PREVIEW_MAX = 10
internal const val FILE_ACTIVITY_PREVIEW_HEAD = 6
internal const val FILE_ACTIVITY_PREVIEW_TAIL = 3
internal const val FILE_ACTIVITY_INLINE_EXPAND_MAX = 40
private const val MaxPreviewLineChars = 240
private const val MaxInlineFallbackLines = 80
private const val TruncMark = "\n…"

@Immutable
internal data class FileActivityLine(
    val lineNumber: String? = null,
    val primary: String,
    val secondary: String? = null,
    val targetPath: String? = null,
    val targetLine: Int? = null,
    val isDirectory: Boolean = false,
) {
    fun toFileLinkTarget(): FileLinkTarget? = targetPath?.let { p ->
        FileLinkTarget(path = p, startLine = targetLine, endLine = targetLine)
    }
}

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

internal fun fileActivityOmittedText(kind: FileActivityKind, omitted: Int): String =
    if (kind == FileActivityKind.Read) Strings.chatOmittedLines(omitted)
    else Strings.fileActivityOmittedEntries(omitted)

internal fun fileActivityExpandAllText(kind: FileActivityKind, count: Int): String =
    if (kind == FileActivityKind.Read) Strings.fileActivityExpandAllLines(count)
    else Strings.fileActivityExpandAllEntries(count)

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

internal fun joinDirPath(dir: String, name: String): String {
    if (name.isEmpty()) return dir
    if (
        name.startsWith("/") ||
            name.startsWith("\\\\") ||
            (name.length >= 3 && name[1] == ':' && (name[2] == '\\' || name[2] == '/'))
    ) {
        return name
    }
    if (dir.isEmpty()) return name
    if (dir.endsWith("/") || dir.endsWith("\\")) return dir + name
    if ('\\' in dir && '/' !in dir) return "$dir\\$name"
    return "$dir/$name"
}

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
            !step.running ->
            if (data.text.startsWith(data.head)) {
                stripDetailHead(data.text, data.head)
            } else {
                step.resultSaid().orEmpty()
            }
        !data.degraded && data.head.isEmpty() && step.look.resultInDetail && !step.running ->
            data.text.ifEmpty { step.resultSaid().orEmpty() }
        else -> step.resultSaid().orEmpty()
    }.trimEnd('\r', '\n')

/** 将核心下发的 [FileActivityView] 映射为展示行列表（纯渲染，不做任何 CLI 输出正则解析）。 */
internal fun fileActivityLinesFromView(
    view: FileActivityView,
    baseDir: String = "",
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
                    val targetPath = entry.path.takeIf { it.isNotEmpty() }
                    if (entry.line > 0) {
                        val lineNo = entry.line.toString()
                        add(
                            FileActivityLine(
                                lineNumber = lineNo,
                                primary = "${entry.path}:$lineNo",
                                secondary =
                                    entry.text
                                        .takeIf { it.isNotEmpty() }
                                        ?.let { displayLine(it, maxLineChars) },
                                targetPath = targetPath,
                                targetLine = entry.line,
                            ),
                        )
                    } else {
                        add(
                            FileActivityLine(
                                primary = displayLine(entry.path, maxLineChars),
                                targetPath = targetPath,
                            ),
                        )
                    }
                }
            }
        }
        FileActivityKind.Glob -> {
            val count = minOf(view.globPaths.size, limit)
            ArrayList<FileActivityLine>(count).apply {
                for (i in 0 until count) {
                    val p = view.globPaths[i]
                    add(
                        FileActivityLine(
                            primary = displayLine(p, maxLineChars),
                            targetPath = p.takeIf { it.isNotEmpty() },
                        ),
                    )
                }
            }
        }
        FileActivityKind.ListDirectory -> {
            val count = minOf(view.dirEntries.size, limit)
            ArrayList<FileActivityLine>(count).apply {
                for (i in 0 until count) {
                    val entry = view.dirEntries[i]
                    val hasRawWithMeta = entry.raw.isNotEmpty() && entry.meta.isNotEmpty()
                    val label =
                        when {
                            hasRawWithMeta -> entry.raw
                            entry.name.isNotEmpty() ->
                                if (entry.isDir) "${entry.name}/" else entry.name
                            else -> entry.raw
                        }
                    val targetPath =
                        if (!entry.isDir && baseDir.isNotBlank() && entry.name.isNotBlank()) {
                            joinDirPath(baseDir, entry.name)
                        } else {
                            null
                        }
                    add(
                        FileActivityLine(
                            primary = displayLine(label, maxLineChars),
                            secondary =
                                if (hasRawWithMeta) null else entry.meta.takeIf { it.isNotEmpty() },
                            targetPath = targetPath,
                            isDirectory = entry.isDir,
                        ),
                    )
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
    baseDir: String = "",
    maxLineChars: Int = MaxPreviewLineChars,
): FileActivityPreview {
    val lines = fileActivityLinesFromView(view, baseDir = baseDir, maxLineChars = maxLineChars)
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
        overflow = TextOverflow.Ellipsis,
        modifier = modifier.padding(start = 8.dp),
    )
}

/**
 * 只读文件工具（`read`/`grep`/`glob`/`list_directory`/`stat`）L2 结构化头尾预览卡片：
 * - 短结果（≤10 行/项且未截断）：直接完整展示，无中缝无底栏；
 * - 中短结果（11–40 行/项且未截断）：中缝纯视觉标注省略计数，底栏单一灰字「展开全部 N 行/项」原位展开；
 * - 长结果（>40 行/项或已截断）：中缝纯视觉标注省略计数，底栏单一蓝字「查看完整内容 >」滑入全屏 [FileActivityPage]；
 * - 无整页宿主的数字助理浮窗降级为原位展开（上限 80 行）。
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
    var inlineExpanded by rememberSaveable(saveKey) { mutableStateOf(false) }

    val baseView = detail?.fileActivityView ?: step.fileActivityPreview
    val baseTruncated = activity.truncated || detail?.truncated == true
    val stepResult = step.resultSaid()
    val baseFallbackText =
        remember(
            baseView == null,
            stepResult,
            step.status,
            step.look.resultInDetail,
            detail,
        ) {
            if (baseView == null) fileActivityCopyText(step, detail) else ""
        }
    val basePreview =
        remember(baseView, step.filePath, baseFallbackText) {
            if (baseView != null) {
                fileActivityPreviewFromView(baseView, baseDir = step.filePath)
            } else {
                plainFileActivityPreview(baseFallbackText)
            }
        }
    val baseTotalCount = basePreview.totalParsedLines
    val inlineCap =
        if (filePreview == null) MaxInlineFallbackLines else FILE_ACTIVITY_INLINE_EXPAND_MAX
    val canInlineExpand =
        filePreview == null ||
            (!baseTruncated && baseTotalCount in 1..FILE_ACTIVITY_INLINE_EXPAND_MAX)

    val fetchInlineFull =
        inlineExpanded &&
            canInlineExpand &&
            !step.running &&
            (baseView?.omitted ?: 0) > 0 &&
            step.canFetchDetail() &&
            bridge != null
    val inlineFullDetail = rememberToolDetailData(step, load = fetchInlineFull, full = true)
    val effectiveDetail =
        if (fetchInlineFull && inlineFullDetail != null) inlineFullDetail else detail
    val activeView = effectiveDetail?.fileActivityView ?: step.fileActivityPreview
    val needExpandedFallback =
        inlineExpanded &&
            canInlineExpand &&
            (activeView == null ||
                (activeView.omitted > 0 && !(fetchInlineFull && inlineFullDetail == null)))
    val canOpenFile =
        activity.kind == FileActivityKind.Read && step.filePath.isNotBlank() && filePreview != null
    val needCopyText = needExpandedFallback || !canOpenFile
    val copyText =
        remember(
            effectiveDetail === detail && baseView == null,
            baseFallbackText,
            needCopyText,
            stepResult,
            step.status,
            step.look.resultInDetail,
            effectiveDetail,
        ) {
            when {
                effectiveDetail === detail && baseView == null -> baseFallbackText
                needCopyText -> fileActivityCopyText(step, effectiveDetail)
                else -> ""
            }
        }
    val preview =
        remember(
            basePreview,
            activeView,
            step.filePath,
            copyText,
            inlineExpanded,
            canInlineExpand,
            needExpandedFallback,
            inlineCap,
        ) {
            if (!inlineExpanded || !canInlineExpand) {
                basePreview
            } else if (activeView != null && activeView.omitted == 0) {
                val capped =
                    fileActivityLinesFromView(
                        activeView,
                        baseDir = step.filePath,
                        limit = inlineCap,
                    )
                val total = fileActivityViewItemCount(activeView)
                FileActivityPreview(
                    head = capped,
                    tail = emptyList(),
                    omitted = (total - capped.size).coerceAtLeast(0),
                    totalParsedLines = total,
                )
            } else if (needExpandedFallback && copyText.isNotEmpty()) {
                val capped = plainFileActivityLines(copyText, limit = inlineCap)
                val total = countPlainLines(copyText)
                FileActivityPreview(
                    head = capped,
                    tail = emptyList(),
                    omitted = (total - capped.size).coerceAtLeast(0),
                    totalParsedLines = total,
                )
            } else {
                basePreview
            }
        }
    val loading =
        effectiveDetail == null &&
            activeView == null &&
            copyText.isEmpty() &&
            bridge != null &&
            step.look.resultInDetail &&
            !step.running
    val isTruncated = activity.truncated || effectiveDetail?.truncated == true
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
    val openFullPage = {
        if (filePreview != null) {
            filePreview.openFileActivity =
                FileActivityPageTarget(step = step, activity = activity, previewDetail = detail)
        }
    }
    val openSourceFile = {
        if (canOpenFile) {
            filePreview.openFileLink(activity.fileLinkTarget(step.filePath))
        }
    }
    val openItemLink: ((FileLinkTarget) -> Unit)? = filePreview?.let { host ->
        { link -> host.openFileLink(link) }
    }
    val surface = if (place == StepPlace.Flat) Modifier.nestedBlock() else Modifier.pageBlock()
    val numberWidth =
        remember(preview, activity.kind) {
            maxOf(
                fileActivityNumberWidth(activity.kind, preview.head),
                fileActivityNumberWidth(activity.kind, preview.tail),
            )
        }
    val expandingFull = fetchInlineFull && inlineFullDetail == null
    val showInlineFooter = !loading && canInlineExpand && (preview.omitted > 0 || inlineExpanded)
    val showPageFooter =
        !loading && !canInlineExpand && (preview.omitted > 0 || isTruncated || extraLines > 0)

    Column(modifier = modifier.fillMaxWidth().then(surface)) {
        FileActivityHeader(
            path = step.filePath,
            activity = activity,
            canOpenFile = canOpenFile,
            onOpenFile = openSourceFile,
            copyContent = copyText.takeIf { !loading && !canOpenFile && it.isNotEmpty() },
        )
        WorkCardDivider()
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
                    inlineExpanded = inlineExpanded && canInlineExpand,
                    onOpenLink = openItemLink,
                )
            }
        }
        if (showInlineFooter) {
            WorkCardDivider()
            FoldToggleRow(
                text =
                    when {
                        expandingFull -> Strings.commonReading()
                        inlineExpanded -> Strings.chatCollapse()
                        filePreview != null && baseTotalCount > 0 ->
                            fileActivityExpandAllText(activity.kind, baseTotalCount)
                        else -> Strings.chatExpand()
                    },
                expanded = inlineExpanded && !expandingFull,
                contentPadding = WorkCardFooterPadding,
                onToggle = { inlineExpanded = !inlineExpanded },
                minHeight = WorkCardFooterMinHeight,
            )
        } else if (showPageFooter) {
            WorkCardDivider()
            WorkCardFooter(
                text = Strings.fileActivityViewFull(),
                countLabel =
                    if (preview.omitted == 0 && extraLines > 0) {
                        Strings.fileActivityMoreLines(extraLines)
                    } else {
                        null
                    },
                onClick = openFullPage,
            )
        }
        if (
            !loading && isTruncated && !showPageFooter && (preview.omitted == 0 || inlineExpanded)
        ) {
            SmallNote(
                Strings.fileActivityTruncatedNote(),
                Modifier.padding(horizontal = 10.dp).padding(bottom = 8.dp),
            )
        }
    }
}

@Composable
internal fun FileActivityHeader(
    path: String,
    activity: FileActivity,
    canOpenFile: Boolean,
    onOpenFile: () -> Unit,
    copyContent: String?,
) {
    val colors = MiuixTheme.colorScheme
    val hasPath = path.isNotBlank()
    Row(
        modifier =
            Modifier.fillMaxWidth().padding(start = 10.dp, end = 6.dp, top = 4.dp, bottom = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (hasPath) {
            CopyPathMenu(path = path, modifier = Modifier.weight(1f)) {
                Text(
                    text = path,
                    modifier =
                        if (canOpenFile) {
                            Modifier.clickable(
                                role = Role.Button,
                                onClickLabel = Strings.fileActivityOpenFile(),
                                onClick = onOpenFile,
                            )
                        } else {
                            Modifier
                        },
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
        } else {
            val kindLabel = fileActivityKindLabel(activity.kind)
            val meta = fileActivityMetaText(activity)
            val summary = if (meta != null) "$kindLabel · $meta" else kindLabel
            Text(
                text = summary,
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
        }
        if (hasPath) {
            ChatActionSlot {
                CopyIconButton(
                    text = path,
                    size = IconButtonSize.Mini,
                    tint = colors.onSurfaceVariantSummary,
                    contentDescription = Strings.chatCopyFilePath(),
                    icon = copyPathButtonIcon,
                    clipLabel = "path",
                    maxTopBleed = 4.dp,
                )
            }
        }
        if (canOpenFile) {
            ChatActionSlot {
                val openInteraction = remember { MutableInteractionSource() }
                TransparentTouchTargetBox(
                    visualWidth = 28.dp,
                    visualHeight = 28.dp,
                    maxTopBleed = 4.dp,
                    interactiveModifier =
                        Modifier.semantics {
                                contentDescription = Strings.fileActivityOpenFile()
                            }
                            .clickable(
                                interactionSource = openInteraction,
                                indication = null,
                                role = Role.Button,
                                onClick = onOpenFile,
                            ),
                ) {
                    Box(
                        modifier =
                            Modifier.size(28.dp)
                                .squircleClip(ZetaCorner.Control)
                                .indication(openInteraction, LocalIndication.current),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = MiuixSymbolIcons.Forward,
                            contentDescription = null,
                            modifier = Modifier.size(14.dp),
                            tint = colors.primary,
                        )
                    }
                }
            }
        } else if (copyContent != null) {
            ChatActionSlot {
                CopyIconButton(
                    text = copyContent,
                    size = IconButtonSize.Mini,
                    tint = colors.onSurfaceVariantSummary,
                    contentDescription = Strings.fileActivityCopyContent(),
                    clipLabel = "content",
                    maxTopBleed = 4.dp,
                )
            }
        }
    }
}

@Composable
private fun FileActivityPreviewBody(
    kind: FileActivityKind,
    preview: FileActivityPreview,
    numberWidth: Int,
    inlineExpanded: Boolean,
    onOpenLink: ((FileLinkTarget) -> Unit)?,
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
                    compact = !inlineExpanded,
                    onOpenLink = onOpenLink,
                )
            }
            if (preview.omitted > 0) {
                HunkGap(
                    palette = palette,
                    text = fileActivityOmittedText(kind, preview.omitted),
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
                    compact = !inlineExpanded,
                    onOpenLink = onOpenLink,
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
    onOpenLink: ((FileLinkTarget) -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    val colors = MiuixTheme.colorScheme
    val link = line.toFileLinkTarget()
    val rowClick =
        if (link != null && onOpenLink != null) {
            Modifier.clickable(role = Role.Button) { onOpenLink(link) }
        } else {
            Modifier
        }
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
                            overflow = TextOverflow.Ellipsis,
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
                modifier =
                    modifier
                        .fillMaxWidth()
                        .then(rowClick)
                        .padding(horizontal = 10.dp, vertical = 2.dp),
            ) {
                Text(
                    text = line.primary,
                    style = numberStyle,
                    color =
                        if (link != null && onOpenLink != null) colors.primary
                        else if (line.secondary != null) palette.number else palette.text,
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
        FileActivityKind.ListDirectory -> {
            Row(
                modifier =
                    modifier
                        .fillMaxWidth()
                        .then(rowClick)
                        .padding(horizontal = 10.dp, vertical = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Icon(
                    imageVector =
                        if (line.isDirectory) MiuixSymbolIcons.Folder else MiuixSymbolIcons.File,
                    contentDescription = null,
                    modifier = Modifier.size(13.dp),
                    tint = palette.number,
                )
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
