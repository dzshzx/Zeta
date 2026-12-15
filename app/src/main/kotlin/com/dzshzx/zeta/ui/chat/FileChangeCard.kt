package com.dzshzx.zeta.ui.chat

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.core.WorkStep
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.FoldEnter
import com.dzshzx.zeta.ui.components.FoldExit
import com.dzshzx.zeta.ui.components.LocalWrapLines
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.ZetaFontWeight
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.diffAdded
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.miuix.Chevron
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.FoldBlock
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderLevel
import com.dzshzx.zeta.ui.components.miuix.FoldHeaderRow
import com.dzshzx.zeta.ui.components.miuix.FoldToggleRow
import com.dzshzx.zeta.ui.components.miuix.IconButtonSize
import com.dzshzx.zeta.ui.components.miuix.LocalLongPressMenuEnabled
import com.dzshzx.zeta.ui.components.miuix.LongPressMenu
import com.dzshzx.zeta.ui.components.miuix.MenuEntry
import com.dzshzx.zeta.ui.components.miuix.MenuItem
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import com.dzshzx.zeta.ui.components.miuix.rememberWorkInk
import com.dzshzx.zeta.ui.components.monoTextStyle
import com.dzshzx.zeta.ui.components.rememberSelectableTextBlock
import com.dzshzx.zeta.ui.components.selectableTextBlock
import com.dzshzx.zeta.ui.components.success
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private const val PreviewLines = 12

private const val MaxShownLines = 1500

private const val MaxLineChars = 400

private const val CollapsedCards = 3

@Composable
internal fun CopyPathMenu(
    path: String,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    content: @Composable () -> Unit,
) {
    if (!enabled || !LocalLongPressMenuEnabled.current || path.isBlank()) {
        if (modifier === Modifier) content()
        else Box(modifier, propagateMinConstraints = true) { content() }
        return
    }
    val context = LocalContext.current
    val label = Strings.chatCopyFilePath()
    val entries =
        remember(context, path, label) {
            listOf(
                MenuEntry(
                    items =
                        listOf(
                            MenuItem(
                                label,
                                MiuixSymbolIcons.Copy,
                                { copyText(context, "path", path) },
                            ),
                        ),
                ),
            )
        }
    LongPressMenu(entries = entries, modifier = modifier, content = content)
}

@Composable
internal fun FilePathBar(
    path: String,
    modifier: Modifier = Modifier,
    label: String? = null,
    inset: Dp = 8.dp,
) {
    if (path.isBlank() && label.isNullOrBlank()) return
    val colors = MiuixTheme.colorScheme
    val endPad = (inset - IconButtonSize.Small.inset).coerceAtLeast(0.dp)
    Row(
        modifier =
            modifier.fillMaxWidth().padding(start = inset, end = endPad, top = 4.dp, bottom = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        if (!label.isNullOrBlank()) {
            Text(
                text = label,
                style = MiuixTheme.textStyles.footnote2.copy(fontSize = 11.sp),
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
            )
        }
        if (path.isNotBlank()) {
            Text(
                text = path,
                style =
                    MiuixTheme.textStyles.footnote2.copy(fontFamily = MonoFont, fontSize = 11.sp),
                color = colors.onSurfaceVariantSummary,
                maxLines = 1,
                overflow = TextOverflow.MiddleEllipsis,
                modifier = Modifier.weight(1f),
            )
            CopyIconButton(
                text = path,
                size = IconButtonSize.Small,
                tint = colors.onSurfaceVariantSummary,
                contentDescription = Strings.chatCopyFilePath(),
            )
        }
    }
}

@Composable
fun FileEditStepRow(step: ToolStep, diff: FileDiff) {
    var open by rememberSaveable(step.id) { mutableStateOf(false) }
    FoldBlock(
        open = open,
        header = {
            CopyPathMenu(path = step.filePath) {
                FoldHeaderRow(
                    icon = step.look.iconVector(),
                    title = step.titleSaid(),
                    expanded = open,
                    onClick = { open = !open },
                    level = FoldHeaderLevel.Step,
                    active = step.running,
                ) {
                    ChangeCounts(diff, Modifier.padding(start = 8.dp))
                    StepElapsedLabel(step)
                }
            }
        },
    ) {
        FileChangeCard(
            diff = diff,
            header = false,
            images = step.images,
            stepId = step.id,
            running = step.running,
            detailVer = step.look.detailVer,
        )
    }
}

@Composable
fun CollapsedFileChanges(steps: List<WorkStep>, onShowAll: () -> Unit) {
    val changes = steps.mapNotNull {
        (it as? ToolStep)?.let { step ->
            step.diff?.let { diff -> Triple(step, diff, step.images) }
        }
    }
    if (changes.isEmpty()) return
    Column(
        modifier = Modifier.fillMaxWidth().padding(start = 14.dp, end = 14.dp, bottom = 10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        changes.take(CollapsedCards).forEachIndexed { index, (step, diff, images) ->
            key(step.id.ifEmpty { "${diff.path}:$index" }) {
                FileChangeCard(
                    diff = diff,
                    header = true,
                    images = images,
                    stepId = step.id,
                    running = step.running,
                    detailVer = step.look.detailVer,
                )
            }
        }
        if (changes.size > CollapsedCards) {
            FoldToggleRow(
                text = Strings.chatMoreChanges(changes.size - CollapsedCards),
                expanded = false,
                contentPadding = PaddingValues(vertical = 4.dp),
                onToggle = onShowAll,
            )
        }
    }
}

@Composable
private fun ChangeCounts(diff: FileDiff, modifier: Modifier = Modifier) {
    val palette = rememberDiffPalette()
    val style = MiuixTheme.textStyles.footnote1.copy(fontFamily = MonoFont, fontSize = 11.5.sp)
    Row(modifier = modifier, verticalAlignment = Alignment.CenterVertically) {
        if (diff.added > 0 || diff.removed == 0)
            Text("+${diff.added}", style = style, color = palette.added)
        if (diff.added > 0 && diff.removed > 0) Spacer(Modifier.width(5.dp))
        if (diff.removed > 0) Text("−${diff.removed}", style = style, color = palette.removed)
    }
}

/**
 * 一处文件改动的红绿对比：行号、增删记号、内容；长的先只露前 [PreviewLines] 行。 [header] 时是工作组折叠时露出的卡片：顶上一行文件名和增删行数，
 * 点它展开或收起对比，默认收成这一行；不带 [header] 的在时间线里，标题行已经管着收起展开。
 */
@Composable
fun FileChangeCard(
    diff: FileDiff,
    header: Boolean,
    modifier: Modifier = Modifier,
    images: List<ImageRef> = emptyList(),
    stepId: String = "",
    running: Boolean = false,
    detailVer: String = "",
) {
    val saveKey = stepId.ifEmpty { "${diff.path}:${diff.lineCount}:${diff.added}" }
    var open by rememberSaveable(saveKey, header) { mutableStateOf(!header) }
    // 提升到 FileChangeCard 层保存，避免延迟对比重拉期间短暂切到 DeferredDiffNote 时卸载 ChangeBody 重置展开态。
    var expanded by rememberSaveable(saveKey) { mutableStateOf(false) }
    val resolved =
        rememberToolDiff(
            stepId = stepId,
            diff = diff,
            running = running,
            load = open,
            detailVer = detailVer,
        )
    Column(
        modifier = modifier.fillMaxWidth().nestedBlock(),
    ) {
        FileChangeCardTop(resolved.diff, header, open) { open = !open }
        AnimatedVisibility(visible = open, enter = FoldEnter, exit = FoldExit) {
            FileChangeCardBody(
                resolved.diff,
                header,
                images,
                expanded = expanded,
                onToggleExpanded = { expanded = !expanded },
                loading = resolved.loading,
            )
        }
    }
}

@Composable
private fun FileChangeCardTop(
    diff: FileDiff,
    header: Boolean,
    open: Boolean,
    onToggle: () -> Unit,
) {
    if (header) FileChangeHeader(diff, open, onToggle)
    else FilePathBar(path = diff.path, label = kindLabel(diff))
}

@Composable
private fun FileChangeCardBody(
    diff: FileDiff,
    header: Boolean,
    images: List<ImageRef>,
    expanded: Boolean,
    onToggleExpanded: () -> Unit,
    loading: Boolean = false,
) {
    Column {
        if (header) {
            WorkCardDivider()
            FilePathBar(path = diff.path)
        }
        if (diff.deferred) {
            DeferredDiffNote(loading = loading)
        } else {
            ChangeBody(diff, expanded, onToggleExpanded)
        }
        images.forEach { ChatImage(it) }
    }
}

@Composable
private fun DeferredDiffNote(loading: Boolean) {
    SmallNote(
        if (loading) Strings.commonReading() else Strings.chatNoChanges(),
        Modifier.padding(horizontal = 10.dp, vertical = 8.dp),
    )
}

@Composable
private fun ChangeBody(diff: FileDiff, expanded: Boolean, onToggleExpanded: () -> Unit) {
    val palette = rememberDiffPalette()
    val long = diff.lineCount > PreviewLines
    val limit =
        when {
            !long -> diff.lineCount
            expanded -> MaxShownLines
            else -> PreviewLines
        }
    val shown = remember(diff, limit) { takeLines(diff.hunks, limit) }
    val numberWidth = remember(diff) { numberWidth(diff) }
    if (diff.hunks.isEmpty()) NoLinesNote(diff)
    HunkList(shown, diff.numbered, numberWidth, palette)
    val hidden = diff.lineCount - shown.sumOf { it.lines.size }
    if (long) {
        FoldToggleRow(
            text =
                when {
                    !expanded -> Strings.chatShowAllChanges(diff.lineCount)
                    hidden > 0 -> Strings.chatCollapseHidden(hidden)
                    else -> Strings.chatCollapse()
                },
            expanded = expanded,
            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 7.dp),
            onToggle = onToggleExpanded,
        )
    }
    if (diff.truncated) TruncatedNote()
}

@Composable
private fun TruncatedNote() {
    SmallNote(
        Strings.chatDiffClipped(),
        Modifier.padding(horizontal = 10.dp).padding(bottom = 8.dp),
    )
}

@Composable
fun WorkCardDivider() {
    Box(Modifier.fillMaxWidth().height(0.5.dp).background(rememberWorkInk().border))
}

@Composable
private fun NoLinesNote(diff: FileDiff) {
    SmallNote(
        if (diff.created) Strings.chatEmptyFile() else Strings.chatNoChanges(),
        Modifier.padding(horizontal = 10.dp, vertical = 8.dp),
    )
}

@Composable
private fun HunkList(
    shown: List<DiffHunk>,
    numbered: Boolean,
    numberWidth: Int,
    palette: DiffPalette,
) {
    TextSelectionContainer(Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
            shown.forEachIndexed { index, hunk ->
                if (index > 0) HunkGap(palette)
                HunkText(hunk.lines, numbered, numberWidth, palette)
            }
        }
    }
}

@Composable
private fun FileChangeHeader(diff: FileDiff, open: Boolean, onToggle: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    CopyPathMenu(path = diff.path) {
        Row(
            modifier =
                Modifier.fillMaxWidth()
                    .clickable(
                        onClickLabel = if (open) Strings.chatCollapse() else Strings.chatExpand(),
                        onClick = onToggle,
                    )
                    .padding(start = 10.dp, end = 10.dp, top = 7.dp, bottom = 7.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Icon(
                imageVector = MiuixSymbolIcons.Edit,
                contentDescription = null,
                modifier = Modifier.size(14.dp),
                tint = rememberWorkInk().icon,
            )
            Spacer(Modifier.width(7.dp))
            Row(
                modifier = Modifier.weight(1f),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = diff.path.substringAfterLast('/'),
                    style =
                        MiuixTheme.textStyles.body2.copy(
                            fontSize = 13.sp,
                            fontWeight = ZetaFontWeight.ItemTitle,
                        ),
                    color = colors.onBackground.copy(alpha = 0.86f),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                kindLabel(diff)?.let { label ->
                    Spacer(Modifier.width(6.dp))
                    Text(
                        label,
                        style = MiuixTheme.textStyles.footnote2.copy(fontSize = 11.sp),
                        color = colors.onSurfaceVariantSummary,
                        maxLines = 1,
                    )
                }
            }
            Spacer(Modifier.width(8.dp))
            ChangeCounts(diff)
            Chevron(open)
        }
    }
}

private fun kindLabel(diff: FileDiff): String? =
    when {
        diff.created -> Strings.chatNewFile()
        diff.overwrite -> Strings.chatRewritten()
        diff.replaceAll -> Strings.chatReplaceAll()
        else -> null
    }

@Composable
private fun HunkGap(palette: DiffPalette) {
    DisableSelection {
        Box(
            modifier =
                Modifier.fillMaxWidth()
                    .padding(vertical = 2.dp)
                    .heightIn(min = 18.dp)
                    .background(palette.gap)
                    .padding(vertical = 2.dp),
            contentAlignment = Alignment.CenterStart,
        ) {
            Text(
                text = "⋯",
                style = MiuixTheme.textStyles.footnote2.copy(fontSize = 11.sp, lineHeight = 14.sp),
                color = palette.number,
                modifier = Modifier.padding(start = 10.dp),
            )
        }
    }
}

@Composable
private fun HunkText(
    lines: List<DiffLine>,
    numbered: Boolean,
    numberWidth: Int,
    palette: DiffPalette,
) {
    val style = remember { monoTextStyle(fontSize = 11.5.sp, lineHeight = 17.sp) }
    if (LocalWrapLines.current) {
        WrappedHunkText(lines, numbered, numberWidth, palette, style)
        return
    }
    val gutter =
        remember(lines, numbered, numberWidth, palette) {
            gutterText(lines, numbered, numberWidth, palette)
        }
    val body = remember(lines) { lines.joinToString("\n") { displayLine(it.text) } }
    var layout by remember { mutableStateOf<TextLayoutResult?>(null) }
    val selectable = rememberSelectableTextBlock()
    Row(
        modifier =
            Modifier.fillMaxWidth().drawBehind {
                val result = layout ?: return@drawBehind
                drawLineBackgrounds(lines, result, palette)
            },
    ) {
        DisableSelection {
            Text(
                gutter,
                style = style,
                color = palette.text,
                softWrap = false,
                modifier = Modifier.padding(start = 8.dp, end = 6.dp),
            )
        }
        val scroll = rememberScrollState()
        Box(
            modifier = Modifier.weight(1f).horizontalScrollOnOverflow(scroll),
            propagateMinConstraints = true,
        ) {
            Text(
                text = body,
                style = style,
                color = palette.text,
                softWrap = false,
                onTextLayout = {
                    layout = it
                    selectable?.onTextLayout(it)
                },
                modifier = Modifier.padding(end = 10.dp).selectableTextBlock(selectable),
            )
        }
    }
}

@Composable
private fun WrappedHunkText(
    lines: List<DiffLine>,
    numbered: Boolean,
    numberWidth: Int,
    palette: DiffPalette,
    style: TextStyle,
) {
    Column(modifier = Modifier.fillMaxWidth()) {
        lines.forEach { line ->
            val bg =
                when (line.kind) {
                    DiffKind.Added -> palette.addedBackground
                    DiffKind.Removed -> palette.removedBackground
                    DiffKind.Context -> null
                }
            val gutter =
                remember(line, numbered, numberWidth, palette) {
                    gutterLine(line, numbered, numberWidth, palette)
                }
            val text = remember(line.text) { displayLine(line.text) }
            val selectable = rememberSelectableTextBlock()
            Row(
                modifier =
                    Modifier.fillMaxWidth().let { if (bg != null) it.background(bg) else it },
            ) {
                DisableSelection {
                    Text(
                        gutter,
                        style = style,
                        color = palette.text,
                        softWrap = false,
                        modifier = Modifier.alignByBaseline().padding(start = 8.dp, end = 6.dp),
                    )
                }
                Text(
                    text = text,
                    style = style,
                    color = palette.text,
                    softWrap = true,
                    onTextLayout = { selectable?.onTextLayout(it) },
                    modifier =
                        Modifier.alignByBaseline()
                            .weight(1f)
                            .padding(end = 10.dp)
                            .selectableTextBlock(selectable),
                )
            }
        }
    }
}

private fun gutterLine(
    line: DiffLine,
    numbered: Boolean,
    numberWidth: Int,
    palette: DiffPalette,
): AnnotatedString = buildAnnotatedString { appendGutterLine(line, numbered, numberWidth, palette) }

private fun gutterText(
    lines: List<DiffLine>,
    numbered: Boolean,
    numberWidth: Int,
    palette: DiffPalette,
): AnnotatedString = buildAnnotatedString {
    lines.forEachIndexed { index, line ->
        if (index > 0) append('\n')
        appendGutterLine(line, numbered, numberWidth, palette)
    }
}

private fun AnnotatedString.Builder.appendGutterLine(
    line: DiffLine,
    numbered: Boolean,
    numberWidth: Int,
    palette: DiffPalette,
) {
    if (numbered) {
        val number = if (line.kind == DiffKind.Removed) line.oldLine else line.newLine
        withStyle(SpanStyle(color = palette.number)) {
            append((number?.toString() ?: "").padStart(numberWidth))
        }
        append(' ')
    }
    when (line.kind) {
        DiffKind.Added -> withStyle(SpanStyle(color = palette.added)) { append('+') }
        DiffKind.Removed -> withStyle(SpanStyle(color = palette.removed)) { append('-') }
        DiffKind.Context -> append(' ')
    }
}

private fun DrawScope.drawLineBackgrounds(
    lines: List<DiffLine>,
    result: TextLayoutResult,
    palette: DiffPalette,
) {
    lines.forEachIndexed { index, line ->
        val color =
            when (line.kind) {
                DiffKind.Added -> palette.addedBackground
                DiffKind.Removed -> palette.removedBackground
                DiffKind.Context -> return@forEachIndexed
            }
        if (index >= result.lineCount) return@forEachIndexed
        val top = result.getLineTop(index)
        drawRect(
            color,
            topLeft = Offset(0f, top),
            size = Size(size.width, result.getLineBottom(index) - top),
        )
    }
}

private fun displayLine(text: String): String {
    val clean = text.replace("\t", "    ").replace("\r", "").replace(' ', ' ').replace(' ', ' ')
    return if (clean.length > MaxLineChars) clean.take(MaxLineChars) + " …" else clean
}

private fun takeLines(hunks: List<DiffHunk>, limit: Int): List<DiffHunk> {
    var left = limit
    val result = ArrayList<DiffHunk>()
    for (hunk in hunks) {
        if (left <= 0) break
        result.add(if (hunk.lines.size <= left) hunk else DiffHunk(hunk.lines.take(left)))
        left -= hunk.lines.size
    }
    return result
}

private fun numberWidth(diff: FileDiff): Int =
    if (diff.numbered) maxLineNumber(diff.hunks).toString().length else 0

private fun maxLineNumber(hunks: List<DiffHunk>): Int =
    hunks.maxOfOrNull { hunk -> hunk.lines.maxOf { maxOf(it.oldLine ?: 0, it.newLine ?: 0) } } ?: 0

private class DiffPalette(
    val added: Color,
    val removed: Color,
    val addedBackground: Color,
    val removedBackground: Color,
    val number: Color,
    val text: Color,
    val gap: Color,
)

@Composable
private fun rememberDiffPalette(): DiffPalette {
    val dark = MiuixTheme.colorScheme.isDark
    val ink = MiuixTheme.colorScheme.onBackground
    val error = MiuixTheme.colorScheme.error
    val success = MiuixTheme.colorScheme.success
    val added = MiuixTheme.colorScheme.diffAdded
    return remember(dark, ink, error, success, added) {
        diffPalette(dark, ink, error, success, added)
    }
}

private fun diffPalette(
    dark: Boolean,
    ink: Color,
    error: Color,
    success: Color,
    added: Color,
): DiffPalette =
    DiffPalette(
        added = added,
        removed = if (dark) error.copy(alpha = 0.95f) else error,
        addedBackground = success.copy(alpha = if (dark) 0.17f else 0.12f),
        removedBackground = error.copy(alpha = if (dark) 0.18f else 0.10f),
        number = ink.copy(alpha = if (dark) 0.38f else 0.36f),
        text = ink.copy(alpha = if (dark) 0.88f else 0.84f),
        gap = ink.copy(alpha = if (dark) 0.04f else 0.03f),
    )
