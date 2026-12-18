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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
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
import com.dzshzx.zeta.ui.components.SelectableText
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
import com.dzshzx.zeta.ui.components.miuix.SquircleShape
import com.dzshzx.zeta.ui.components.miuix.ZetaCorner
import com.dzshzx.zeta.ui.components.miuix.ZetaIcons
import com.dzshzx.zeta.ui.components.miuix.pageBlock
import com.dzshzx.zeta.ui.components.miuix.rememberCopiedFeedback
import com.dzshzx.zeta.ui.components.miuix.rememberWorkInk
import com.dzshzx.zeta.ui.components.monoTextStyle
import com.dzshzx.zeta.ui.components.success
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private const val MaxShownLines = 1500

private const val MaxLineChars = 400

private const val CollapsedCards = 3

private val DiffAccentBarWidth = 2.5.dp

/** 拼出不含行号与文件头的纯改动文本，便于一键复制到剪贴板。 */
internal fun diffCopyText(diff: FileDiff): String = buildString {
    diff.hunks.forEachIndexed { hunkIndex, hunk ->
        if (hunkIndex > 0) append("\n\n")
        hunk.lines.forEachIndexed { lineIndex, line ->
            if (lineIndex > 0) append('\n')
            append(
                when (line.kind) {
                    DiffKind.Added -> '+'
                    DiffKind.Removed -> '-'
                    DiffKind.Context -> ' '
                },
            )
            append(line.text)
        }
    }
}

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
    hasCopyContent: Boolean = false,
    onCopyContent: (() -> String)? = null,
    copyKey: Any? = null,
) {
    val copyAction = onCopyContent?.takeIf { hasCopyContent }
    if (path.isBlank() && label.isNullOrBlank() && copyAction == null) return
    val colors = MiuixTheme.colorScheme
    val endPad =
        if (path.isNotBlank()) (inset - IconButtonSize.Small.inset).coerceAtLeast(0.dp) else inset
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
        } else {
            Spacer(Modifier.weight(1f))
        }
        if (copyAction != null) {
            DiffCopyContentButton(
                onCopyContent = copyAction,
                copyKey = copyKey ?: copyAction,
                tint = colors.onSurfaceVariantSummary,
            )
        }
        if (path.isNotBlank()) {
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
private fun DiffCopyContentButton(
    onCopyContent: () -> String,
    copyKey: Any?,
    tint: Color,
) {
    val context = LocalContext.current
    val (copied, markCopied) = rememberCopiedFeedback(copyKey)
    val label = if (copied) Strings.commonCopied() else Strings.chatCopyDiffContent()
    val color = if (copied) MiuixTheme.colorScheme.primary else tint
    Row(
        modifier =
            Modifier.clip(SquircleShape(ZetaCorner.Control))
                .clickable(role = Role.Button, onClickLabel = label) {
                    val text = onCopyContent()
                    if (text.isNotEmpty()) {
                        copyText(context, "diff", text)
                        markCopied()
                    }
                }
                .padding(horizontal = 6.dp, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        Icon(
            imageVector = if (copied) MiuixSymbolIcons.Ok else MiuixSymbolIcons.Copy,
            contentDescription = null,
            modifier = Modifier.size(12.dp),
            tint = color,
        )
        Text(
            text = label,
            style = MiuixTheme.textStyles.footnote2.copy(fontSize = 11.sp, lineHeight = 14.sp),
            color = color,
            maxLines = 1,
        )
    }
}

@Composable
internal fun FileEditStepRow(
    step: ToolStep,
    diff: FileDiff,
    open: Boolean,
    onOpenChange: (Boolean) -> Unit,
    place: StepPlace,
) {
    FoldBlock(
        open = open,
        bodyStart = place.bodyStart,
        header = {
            CopyPathMenu(path = step.filePath) {
                FoldHeaderRow(
                    icon = step.look.iconVector().takeIf { place != StepPlace.Nested },
                    title = place.stepTitle(step.titleSaid(), step.filePath),
                    expanded = open,
                    onClick = { onOpenChange(!open) },
                    level = FoldHeaderLevel.Step,
                    active = step.running,
                    hint = place.stepHint(step),
                    hintFromEnd = true,
                    halo = place == StepPlace.Timeline && step.highlighted(),
                    bullet = place == StepPlace.Nested,
                    iconTint = place.iconTint(step),
                ) {
                    ChangeCounts(diff.added, diff.removed, Modifier.padding(start = 8.dp))
                    ToolStatusTrail(step, place)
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
        modifier = Modifier.fillMaxWidth().padding(bottom = 6.dp),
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
internal fun ChangeCounts(added: Int, removed: Int, modifier: Modifier = Modifier) {
    val palette = rememberDiffPalette()
    val style = MiuixTheme.textStyles.footnote1.copy(fontFamily = MonoFont, fontSize = 11.5.sp)
    Row(modifier = modifier, verticalAlignment = Alignment.CenterVertically) {
        if (added > 0 || removed == 0) Text("+$added", style = style, color = palette.added)
        if (added > 0 && removed > 0) Spacer(Modifier.width(5.dp))
        if (removed > 0) Text("−$removed", style = style, color = palette.removed)
    }
}

/**
 * 一处文件改动的红绿对比：行号、增删记号、内容；长的只露头尾几行（[previewHunks]），点「查看全部」进整页（[DiffPreviewPage]），没有整页可用的地方（数字助理浮窗）在原位展开。
 * [header] 时是工作组折叠时露出的卡片：顶上一行文件名和增删行数， 点它展开或收起对比，默认收成这一行；不带 [header] 的在时间线里，标题行已经管着收起展开。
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
    val copyKey = resolved.diff.hunks
    val hasCopyContent = remember(copyKey) { copyKey.any { it.lines.isNotEmpty() } }
    val onCopyContent =
        remember(resolved.diff, hasCopyContent) {
            if (hasCopyContent) ({ diffCopyText(resolved.diff) }) else null
        }
    Column(
        modifier = modifier.fillMaxWidth().pageBlock(),
    ) {
        FileChangeCardTop(
            resolved.diff,
            header,
            open,
            hasCopyContent = hasCopyContent,
            onCopyContent = onCopyContent,
            copyKey = copyKey,
        ) {
            open = !open
        }
        AnimatedVisibility(visible = open, enter = FoldEnter, exit = FoldExit) {
            FileChangeCardBody(
                resolved.diff,
                header,
                images,
                expanded = expanded,
                onToggleExpanded = { expanded = !expanded },
                loading = resolved.loading,
                hasCopyContent = hasCopyContent,
                onCopyContent = onCopyContent,
                copyKey = copyKey,
            )
        }
    }
}

@Composable
private fun FileChangeCardTop(
    diff: FileDiff,
    header: Boolean,
    open: Boolean,
    hasCopyContent: Boolean,
    onCopyContent: (() -> String)?,
    copyKey: Any?,
    onToggle: () -> Unit,
) {
    if (header) FileChangeHeader(diff, open, onToggle)
    else {
        FilePathBar(
            path = diff.path,
            label = kindLabel(diff),
            hasCopyContent = hasCopyContent,
            onCopyContent = onCopyContent,
            copyKey = copyKey,
        )
    }
}

@Composable
private fun FileChangeCardBody(
    diff: FileDiff,
    header: Boolean,
    images: List<ImageRef>,
    expanded: Boolean,
    onToggleExpanded: () -> Unit,
    loading: Boolean = false,
    hasCopyContent: Boolean = false,
    onCopyContent: (() -> String)? = null,
    copyKey: Any? = null,
) {
    Column {
        if (header) {
            WorkCardDivider()
            FilePathBar(
                path = diff.path,
                hasCopyContent = hasCopyContent,
                onCopyContent = onCopyContent,
                copyKey = copyKey,
            )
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
    val page = LocalFilePreviewHost.current
    val long = diff.lineCount > PREVIEW_MAX
    val inPlace = expanded && page == null
    val preview =
        remember(diff, inPlace) {
            if (inPlace) DiffPreview(cutHunks(diff.hunks, 0, MaxShownLines), emptyList(), 0)
            else previewHunks(diff.hunks)
        }
    val numberWidth = remember(diff) { numberWidth(diff) }
    val showAll = { if (page != null) page.openDiff = diff else onToggleExpanded() }
    if (diff.hunks.isEmpty()) NoLinesNote(diff)
    // 紧凑预览态默认单行横滑不折行，原位全量展开与整页 DiffPreviewPage 仍遵循 LocalWrapLines。
    val wrap = inPlace && LocalWrapLines.current
    HunkList(preview, diff.numbered, numberWidth, palette, wrap, showAll)
    val hidden = diff.lineCount - MaxShownLines
    if (long) {
        WorkCardDivider()
        if (inPlace) {
            FoldToggleRow(
                text =
                    if (hidden > 0) Strings.chatCollapseHidden(hidden) else Strings.chatCollapse(),
                expanded = true,
                contentPadding = PaddingValues(horizontal = 10.dp, vertical = 7.dp),
                onToggle = showAll,
            )
        } else {
            DiffCardFooter(
                omitted = preview.omitted,
                opensPage = page != null,
                onClick = showAll,
            )
        }
    }
    if (diff.truncated) TruncatedNote()
}

@Composable
private fun DiffCardFooter(omitted: Int, opensPage: Boolean, onClick: () -> Unit) {
    val colors = MiuixTheme.colorScheme
    Row(
        modifier =
            Modifier.fillMaxWidth()
                .clickable(
                    role = Role.Button,
                    onClickLabel = if (opensPage) null else Strings.chatExpand(),
                    onClick = onClick,
                )
                .padding(horizontal = 10.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = Strings.chatViewFullDiff(),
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
        if (omitted > 0) {
            Text(
                text = Strings.chatOmittedLines(omitted),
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
            imageVector = if (opensPage) MiuixSymbolIcons.Forward else ZetaIcons.ChevronDown,
            contentDescription = null,
            modifier = Modifier.size(if (opensPage) 13.dp else 17.dp),
            tint = colors.onSurfaceVariantSummary,
        )
    }
}

@Composable
internal fun TruncatedNote() {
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
    preview: DiffPreview,
    numbered: Boolean,
    numberWidth: Int,
    palette: DiffPalette,
    wrap: Boolean,
    onShowAll: () -> Unit,
) {
    TextSelectionContainer(Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
            preview.head.forEachIndexed { index, hunk ->
                if (index > 0) HunkGap(palette)
                HunkText(hunk.lines, numbered, numberWidth, palette, wrap)
            }
            if (preview.omitted > 0) {
                HunkGap(
                    palette,
                    modifier =
                        Modifier.clickable(
                            onClickLabel = Strings.chatViewFullDiff(),
                            onClick = onShowAll,
                        ),
                )
            }
            preview.tail.forEachIndexed { index, hunk ->
                if (index > 0) HunkGap(palette)
                HunkText(hunk.lines, numbered, numberWidth, palette, wrap)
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
            ChangeCounts(diff.added, diff.removed)
            Chevron(open)
        }
    }
}

internal fun kindLabel(diff: FileDiff): String? =
    when {
        diff.created -> Strings.chatNewFile()
        diff.overwrite -> Strings.chatRewritten()
        diff.replaceAll -> Strings.chatReplaceAll()
        else -> null
    }

@Composable
internal fun HunkGap(palette: DiffPalette, text: String = "⋯", modifier: Modifier = Modifier) {
    DisableSelection {
        Box(
            modifier =
                modifier
                    .fillMaxWidth()
                    .padding(vertical = 1.dp)
                    .heightIn(min = 16.dp)
                    .background(palette.gap)
                    .padding(vertical = 2.dp),
            contentAlignment = Alignment.CenterStart,
        ) {
            Text(
                text = text,
                style =
                    MiuixTheme.textStyles.footnote2.copy(
                        fontSize = 10.5.sp,
                        lineHeight = 13.sp,
                        fontFeatureSettings = "tnum",
                    ),
                color = palette.number,
                modifier = Modifier.padding(start = 8.dp),
            )
        }
    }
}

@Composable
internal fun rememberDiffTextStyle(): TextStyle = remember {
    monoTextStyle(fontSize = 11.5.sp, lineHeight = 17.sp)
}

@Composable
private fun HunkText(
    lines: List<DiffLine>,
    numbered: Boolean,
    numberWidth: Int,
    palette: DiffPalette,
    wrap: Boolean,
) {
    val style = rememberDiffTextStyle()
    if (wrap) {
        Column(modifier = Modifier.fillMaxWidth()) {
            lines.forEach { DiffLineRow(it, numbered, numberWidth, palette, style) }
        }
        return
    }
    val gutter =
        remember(lines, numbered, numberWidth, palette) {
            gutterText(lines, numbered, numberWidth, palette)
        }
    val body = remember(lines) { lines.joinToString("\n") { displayLine(it.text) } }
    var layout by remember { mutableStateOf<TextLayoutResult?>(null) }
    Row(
        modifier =
            Modifier.fillMaxWidth().drawBehind {
                val result = layout ?: return@drawBehind
                drawLineBackgrounds(lines, result, palette)
            },
    ) {
        Gutter(gutter, style, palette)
        val scroll = rememberScrollState()
        Box(
            modifier = Modifier.weight(1f).horizontalScrollOnOverflow(scroll),
            propagateMinConstraints = true,
        ) {
            SelectableText(
                text = body,
                style = style,
                color = palette.text,
                softWrap = false,
                onTextLayout = {
                    layout = it
                },
                modifier = Modifier.padding(end = 10.dp),
            )
        }
    }
}

/** 对比里单独成行的一行：整行铺底色，长的按 [wrap] 折行。 */
@Composable
internal fun DiffLineRow(
    line: DiffLine,
    numbered: Boolean,
    numberWidth: Int,
    palette: DiffPalette,
    style: TextStyle,
    modifier: Modifier = Modifier,
    wrap: Boolean = true,
    maxChars: Int = MaxLineChars,
) {
    val highlight =
        when (line.kind) {
            DiffKind.Added -> palette.addedBackground to palette.added
            DiffKind.Removed -> palette.removedBackground to palette.removed
            DiffKind.Context -> null
        }
    val gutter =
        remember(line, numbered, numberWidth, palette) {
            buildAnnotatedString { appendGutterLine(line, numbered, numberWidth, palette) }
        }
    val text = remember(line.text, maxChars) { displayLine(line.text, maxChars) }
    val rowModifier =
        modifier.fillMaxWidth().let { base ->
            if (highlight != null) {
                val (bg, accent) = highlight
                base.background(bg).drawBehind {
                    drawRect(accent, size = Size(DiffAccentBarWidth.toPx(), size.height))
                }
            } else base
        }
    Row(modifier = rowModifier) {
        Gutter(gutter, style, palette, Modifier.alignByBaseline())
        SelectableText(
            text = text,
            style = style,
            color = palette.text,
            softWrap = wrap,
            modifier = Modifier.alignByBaseline().weight(1f).padding(end = 10.dp),
        )
    }
}

/** 行号和增删记号那一栏，不参与选字。 */
@Composable
private fun Gutter(
    text: AnnotatedString,
    style: TextStyle,
    palette: DiffPalette,
    modifier: Modifier = Modifier,
) {
    DisableSelection {
        Text(
            text,
            style = style,
            color = palette.text,
            softWrap = false,
            modifier = modifier.padding(start = 8.dp, end = 6.dp),
        )
    }
}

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
    val barWidth = DiffAccentBarWidth.toPx()
    lines.forEachIndexed { index, line ->
        val (color, accent) =
            when (line.kind) {
                DiffKind.Added -> palette.addedBackground to palette.added
                DiffKind.Removed -> palette.removedBackground to palette.removed
                DiffKind.Context -> return@forEachIndexed
            }
        if (index >= result.lineCount) return@forEachIndexed
        val top = result.getLineTop(index)
        val height = result.getLineBottom(index) - top
        drawRect(color, topLeft = Offset(0f, top), size = Size(size.width, height))
        drawRect(accent, topLeft = Offset(0f, top), size = Size(barWidth, height))
    }
}

internal fun displayLine(text: String, limit: Int = MaxLineChars): String {
    val clean = text.replace("\t", "    ").replace("\r", "").replace(' ', ' ').replace(' ', ' ')
    return if (clean.length > limit) clean.take(limit) + " …" else clean
}

internal fun numberWidth(diff: FileDiff): Int =
    if (diff.numbered) maxLineNumber(diff.hunks).toString().length else 0

private fun maxLineNumber(hunks: List<DiffHunk>): Int =
    hunks.maxOfOrNull { hunk -> hunk.lines.maxOf { maxOf(it.oldLine ?: 0, it.newLine ?: 0) } } ?: 0

internal class DiffPalette(
    val added: Color,
    val removed: Color,
    val addedBackground: Color,
    val removedBackground: Color,
    val number: Color,
    val text: Color,
    val gap: Color,
)

@Composable
internal fun rememberDiffPalette(): DiffPalette {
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
        gap = ink.copy(alpha = if (dark) 0.028f else 0.022f),
    )
