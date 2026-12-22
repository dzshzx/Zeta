package com.dzshzx.zeta.ui.chat

import android.graphics.Rect as AndroidRect
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.indication
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.nativeCanvas
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.dzshzx.zeta.core.DiffHunk
import com.dzshzx.zeta.core.DiffKind
import com.dzshzx.zeta.core.DiffLine
import com.dzshzx.zeta.core.FileDiff
import com.dzshzx.zeta.core.FileLinkTarget
import com.dzshzx.zeta.core.ImageRef
import com.dzshzx.zeta.core.ToolStep
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.applyHangingIndent
import com.dzshzx.zeta.ui.components.copyText
import com.dzshzx.zeta.ui.components.diffAdded
import com.dzshzx.zeta.ui.components.horizontalScrollOnOverflow
import com.dzshzx.zeta.ui.components.isDark
import com.dzshzx.zeta.ui.components.lockHorizontalDrag
import com.dzshzx.zeta.ui.components.miuix.CopyIconButton
import com.dzshzx.zeta.ui.components.miuix.FlatIconButton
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
import com.dzshzx.zeta.ui.components.miuix.WorkCardDivider
import com.dzshzx.zeta.ui.components.miuix.WorkCardFooter
import com.dzshzx.zeta.ui.components.miuix.WorkCardFooterMinHeight
import com.dzshzx.zeta.ui.components.miuix.WorkCardFooterPadding
import com.dzshzx.zeta.ui.components.miuix.nestedBlock
import com.dzshzx.zeta.ui.components.miuix.pageBlock
import com.dzshzx.zeta.ui.components.miuix.rememberCopiedFeedback
import com.dzshzx.zeta.ui.components.miuix.transparentTouchHeight
import com.dzshzx.zeta.ui.components.monoTextStyle
import com.dzshzx.zeta.ui.components.rememberWrapLines
import com.dzshzx.zeta.ui.components.statusTextColor
import com.dzshzx.zeta.ui.components.success
import com.dzshzx.zeta.ui.components.zetaHorizontalScrollbar
import com.dzshzx.zeta.ui.markdown.LocalOpenFileLink
import com.dzshzx.zeta.ui.markdown.SyntaxPalette
import com.dzshzx.zeta.ui.markdown.rememberSyntaxPalette
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private const val MaxShownLines = 1500

private const val MaxLineChars = 400

private val DiffAccentBarWidth = 2.5.dp

internal const val DIFF_GUTTER_TAG = "diff_line_gutter"

/** 可选上下文行读取委托（供 `HunkGap` 点击展开读取原文件行；未注入时默认走 `LocalHubBridge.current?.files?.read`）。 */
internal val LocalDiffContextLoader =
    staticCompositionLocalOf<(suspend (backend: String, path: String) -> List<String>?)?> { null }

private fun DiffKind.marker(): Char =
    when (this) {
        DiffKind.Added -> '+'
        DiffKind.Removed -> '-'
        DiffKind.Context -> ' '
    }

/** 拼出不含行号与文件头的纯改动文本，便于一键复制到剪贴板。 */
internal fun diffCopyText(diff: FileDiff): String = buildString {
    diff.hunks.forEachIndexed { hunkIndex, hunk ->
        if (hunkIndex > 0) append("\n\n")
        hunk.lines.forEachIndexed { lineIndex, line ->
            if (lineIndex > 0) append('\n')
            append(line.kind.marker())
            append(line.text)
        }
    }
}

@Composable
internal fun rememberDiffContextExpander(
    diffPath: String,
    cacheKey: Any? = diffPath,
): DiffContextExpander {
    val hub = LocalHubBridge.current
    val backend = LocalBackend.current
    val customLoader = LocalDiffContextLoader.current
    val coroutineScope = rememberCoroutineScope()
    val canLoad =
        diffPath.isNotBlank() && (customLoader != null || (hub != null && backend.isNotBlank()))
    return remember(cacheKey, diffPath, backend, hub, customLoader, coroutineScope) {
        DiffContextExpander(
            canLoad = canLoad,
            loadLines = {
                when {
                    customLoader != null -> customLoader(backend, diffPath)
                    hub != null && backend.isNotBlank() ->
                        withContext(Dispatchers.IO) {
                            hub.files
                                .read(backend, diffPath)
                                .getOrNull()
                                ?.takeIf { !it.isBinary }
                                ?.text
                                ?.lines()
                        }
                    else -> null
                }
            },
            scope = coroutineScope,
        )
    }
}

internal class DiffContextExpander(
    val canLoad: Boolean,
    private val loadLines: suspend () -> List<String>?,
    private val scope: kotlinx.coroutines.CoroutineScope,
) {
    private val lock = Any()
    private var cachedSourceLines: List<String>? = null
    private var inFlightLoad: Deferred<List<String>?>? = null
    val expandedByGapId = mutableStateMapOf<String, List<DiffLine>>()
    val remainingByGapId = mutableStateMapOf<String, HunkGapRange?>()
    val loadingGapIds = mutableStateMapOf<String, Boolean>()

    fun currentRange(initial: HunkGapRange): HunkGapRange? =
        if (remainingByGapId.containsKey(initial.gapId)) remainingByGapId[initial.gapId]
        else initial

    private fun obtainLoad(): Deferred<List<String>?> {
        var shouldStart = false
        val deferred =
            synchronized(lock) {
                cachedSourceLines?.let {
                    return CompletableDeferred(it)
                }
                inFlightLoad
                    ?.takeIf { !it.isCancelled }
                    ?.let {
                        return it
                    }
                val created =
                    scope.async(start = CoroutineStart.LAZY) {
                        try {
                            val loaded = loadLines()
                            synchronized(lock) {
                                if (!loaded.isNullOrEmpty()) {
                                    cachedSourceLines = loaded
                                }
                            }
                            loaded
                        } catch (ce: CancellationException) {
                            throw ce
                        } catch (_: Throwable) {
                            null
                        } finally {
                            val self = coroutineContext[Job]
                            synchronized(lock) {
                                if (inFlightLoad === self) {
                                    inFlightLoad = null
                                }
                            }
                        }
                    }
                inFlightLoad = created
                created.invokeOnCompletion {
                    synchronized(lock) {
                        if (inFlightLoad === created) {
                            inFlightLoad = null
                        }
                    }
                }
                shouldStart = true
                created
            }
        if (shouldStart) deferred.start()
        return deferred
    }

    fun expand(initial: HunkGapRange) {
        if (!canLoad || !initial.expandable || loadingGapIds[initial.gapId] == true) return
        val active = currentRange(initial) ?: return
        loadingGapIds[initial.gapId] = true
        val loadDeferred = obtainLoad()
        scope.launch {
            try {
                val source = loadDeferred.await()
                if (source.isNullOrEmpty()) return@launch
                val (added, remaining) = expandGapFromSource(active, source)
                if (added.isNotEmpty()) {
                    val prev = expandedByGapId[initial.gapId].orEmpty()
                    expandedByGapId[initial.gapId] = prev + added
                }
                remainingByGapId[initial.gapId] = remaining
            } finally {
                loadingGapIds.remove(initial.gapId)
            }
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
    showDivider: Boolean = false,
    linkPathByDefault: Boolean = true,
    trailing: (@Composable () -> Unit)? = null,
) {
    val hasPath = path.isNotBlank()
    if (!hasPath && label.isNullOrBlank() && trailing == null) return
    val colors = MiuixTheme.colorScheme
    val endPad =
        when {
            hasPath || trailing != null -> (inset - IconButtonSize.Mini.inset).coerceAtLeast(0.dp)
            else -> inset
        }
    val bar: @Composable (Modifier) -> Unit = { rowModifier ->
        Row(
            modifier =
                rowModifier
                    .fillMaxWidth()
                    .padding(start = inset, end = endPad, top = 4.dp, bottom = 2.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (!label.isNullOrBlank()) {
                Text(
                    text = label,
                    style = MiuixTheme.textStyles.footnote2.copy(fontSize = 11.sp),
                    color = colors.onSurfaceVariantSummary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            if (hasPath) {
                val openFileLink = if (linkPathByDefault) LocalOpenFileLink.current else null
                CopyPathMenu(path = path, modifier = Modifier.weight(1f)) {
                    Text(
                        text = path,
                        modifier =
                            if (openFileLink != null) {
                                Modifier.clickable(role = Role.Button) {
                                    openFileLink(FileLinkTarget(path))
                                }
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
                Spacer(Modifier.weight(1f))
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
            trailing?.invoke()
        }
    }
    if (showDivider) {
        Column(modifier = modifier.fillMaxWidth()) {
            bar(Modifier)
            WorkCardDivider()
        }
    } else {
        bar(modifier)
    }
}

internal val copyPathButtonIcon
    get() = MiuixSymbolIcons.Link

internal val copyDiffContentButtonIcon
    get() = MiuixSymbolIcons.Copy

@Composable
private fun DiffCopyContentButton(
    onCopyContent: () -> String,
    copyKey: Any?,
    tint: Color,
) {
    val context = LocalContext.current
    val (copied, markCopied) = rememberCopiedFeedback(copyKey)
    ChatActionSlot {
        FlatIconButton(
            icon = if (copied) MiuixSymbolIcons.Ok else copyDiffContentButtonIcon,
            contentDescription =
                if (copied) Strings.commonCopied() else Strings.chatCopyDiffContent(),
            size = IconButtonSize.Mini,
            tint = if (copied) MiuixTheme.colorScheme.primary else tint,
            maxTopBleed = 4.dp,
        ) {
            val text = onCopyContent()
            if (text.isNotEmpty()) {
                copyText(context, "diff", text)
                markCopied()
            }
        }
    }
}

@Composable
internal fun FileEditStepRow(
    step: ToolStep,
    diffs: List<FileDiff>,
    open: Boolean,
    onOpenChange: (Boolean) -> Unit,
    place: StepPlace,
) {
    val totalAdded = remember(diffs) { diffs.sumOf { it.added } }
    val totalRemoved = remember(diffs) { diffs.sumOf { it.removed } }
    val showLocations =
        step.locations.isNotEmpty() &&
            (step.locations.any { it.line != null && it.line > 0 } ||
                step.locations.size > diffs.size)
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
                    ChangeCounts(totalAdded, totalRemoved, Modifier.padding(start = 8.dp))
                    ToolStatusTrail(step, place)
                }
            }
        },
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (diffs.size >= 2) {
                MultiFileDiffSummaryRow(diffs = diffs)
            }
            if (showLocations) {
                ToolLocationsSection(step.locations, place)
            }
            diffs.forEachIndexed { index, diff ->
                key(diff.path.ifEmpty { index }) {
                    FileChangeCard(
                        diff = diff,
                        images = if (index == 0) step.images else emptyList(),
                        stepId = step.id,
                        running = step.running,
                        detailVer = step.look.detailVer,
                        onPage = place != StepPlace.Flat,
                    )
                }
            }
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
 * 供审批弹层（PR-10 `PromptSheet`）等内嵌场景复用的彩色语法 + 词级 Diff 预览接口（Seam A）：
 * - 默认限制展示最多 [maxLines] 行，遵循 `rememberWrapLines()`（折行态固定行号槽 + 续行对齐，非折行态统一轻量横向滚动条、零渐隐）；
 * - 超过 [maxLines] 行且提供 [onOpenFull]（或存在 `LocalFilePreviewHost`）时底部露出「查看完整 Diff」入口。
 */
@Composable
internal fun DiffPreviewEmbed(
    diff: FileDiff,
    modifier: Modifier = Modifier,
    maxLines: Int = 24,
    onOpenFull: (() -> Unit)? = null,
) {
    val palette = rememberDiffPalette()
    val syntaxPalette = rememberSyntaxPalette()
    val host = LocalFilePreviewHost.current
    val capped = maxLines.coerceAtLeast(1)
    val preview =
        remember(diff, capped) {
            if (diff.lineCount <= capped) {
                DiffPreview(diff.hunks, emptyList(), 0)
            } else {
                val headCount = (capped * 2 / 3).coerceAtLeast(1)
                val tailCount = (capped - headCount).coerceAtLeast(1)
                DiffPreview(
                    head = cutHunks(diff.hunks, 0, headCount),
                    tail = cutHunks(diff.hunks, diff.lineCount - tailCount, diff.lineCount),
                    omitted = (diff.lineCount - headCount - tailCount).coerceAtLeast(0),
                )
            }
        }
    val numberWidth = remember(diff) { numberWidth(diff) }
    val openFullAction = onOpenFull ?: host?.let { h -> { h.openDiff = diff } }
    Column(modifier = modifier.fillMaxWidth().nestedBlock()) {
        if (diff.path.isNotBlank() || diff.added > 0 || diff.removed > 0) {
            FilePathBar(
                path = diff.path,
                label = kindLabel(diff),
                showDivider = true,
                linkPathByDefault = false,
                trailing = { ChangeCounts(diff.added, diff.removed) },
            )
        }
        if (diff.hunks.isEmpty()) {
            NoLinesNote(diff)
        } else {
            HunkList(
                preview = preview,
                filePath = diff.path,
                numbered = diff.numbered,
                numberWidth = numberWidth,
                palette = palette,
                syntaxPalette = syntaxPalette,
                expander = null,
            )
        }
        if (diff.lineCount > capped && openFullAction != null) {
            WorkCardDivider()
            WorkCardFooter(
                text = Strings.chatViewFullDiff(),
                countLabel = null,
                onClick = openFullAction,
            )
        }
    }
}

/**
 * 一处文件改动的红绿对比：行号、增删记号、语法着色 + 词级行内 Diff；长的只露头尾几行（[previewHunks]），点「查看全部」进整页（[DiffPreviewPage]），
 * 没有整页可用的地方（数字助理浮窗）在原位展开。放在时间线步骤详情内，外层标题行已管着收起展开。
 */
@Composable
fun FileChangeCard(
    diff: FileDiff,
    modifier: Modifier = Modifier,
    images: List<ImageRef> = emptyList(),
    stepId: String = "",
    running: Boolean = false,
    detailVer: String = "",
    onPage: Boolean = true,
) {
    val saveKey =
        if (stepId.isNotEmpty()) "$stepId:${diff.path}"
        else "${diff.path}:${diff.lineCount}:${diff.added}"
    // 提升到 FileChangeCard 层保存，避免延迟对比重拉期间短暂切到 DeferredDiffNote 时卸载 ChangeBody 重置展开态。
    var expanded by rememberSaveable(saveKey) { mutableStateOf(false) }
    val resolved =
        rememberToolDiff(
            stepId = stepId,
            diff = diff,
            running = running,
            load = true,
            detailVer = detailVer,
        )
    val copyKey = resolved.diff.hunks
    val onCopyContent =
        remember(resolved.diff) {
            if (resolved.diff.hunks.any { it.lines.isNotEmpty() }) ({ diffCopyText(resolved.diff) })
            else null
        }
    val copyTrailing: (@Composable () -> Unit)? =
        remember(onCopyContent, copyKey) {
            onCopyContent?.let { copy ->
                {
                    DiffCopyContentButton(
                        onCopyContent = copy,
                        copyKey = copyKey,
                        tint = MiuixTheme.colorScheme.onSurfaceVariantSummary,
                    )
                }
            }
        }
    val diffLabel = kindLabel(resolved.diff)
    Column(
        modifier = modifier.fillMaxWidth().let { if (onPage) it.pageBlock() else it.nestedBlock() },
    ) {
        FilePathBar(
            path = resolved.diff.path,
            label = diffLabel,
            showDivider = true,
            trailing = copyTrailing,
        )
        if (resolved.diff.deferred) {
            DeferredDiffNote(loading = resolved.loading)
        } else {
            ChangeBody(
                resolved.diff,
                expanded = expanded,
                onToggleExpanded = { expanded = !expanded },
            )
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
    val syntaxPalette = rememberSyntaxPalette()
    val page = LocalFilePreviewHost.current
    val long = diff.lineCount > PREVIEW_MAX
    val inPlace = expanded && page == null
    val expander = rememberDiffContextExpander(diff.path, cacheKey = diff to inPlace)
    val preview =
        remember(diff, inPlace) {
            if (inPlace) DiffPreview(cutHunks(diff.hunks, 0, MaxShownLines), emptyList(), 0)
            else previewHunks(diff.hunks)
        }
    val numberWidth = remember(diff) { numberWidth(diff) }
    val showAll = { if (page != null) page.openDiff = diff else onToggleExpanded() }
    if (diff.hunks.isEmpty()) NoLinesNote(diff)
    HunkList(
        preview = preview,
        filePath = diff.path,
        numbered = diff.numbered,
        numberWidth = numberWidth,
        palette = palette,
        syntaxPalette = syntaxPalette,
        expander = expander,
    )
    val hidden = diff.lineCount - MaxShownLines
    if (long) {
        WorkCardDivider()
        if (page != null) {
            WorkCardFooter(
                text = Strings.chatViewFullDiff(),
                countLabel = null,
                onClick = showAll,
            )
        } else {
            FoldToggleRow(
                text =
                    when {
                        !inPlace -> Strings.chatExpand()
                        hidden > 0 -> Strings.chatCollapseHidden(hidden)
                        else -> Strings.chatCollapse()
                    },
                expanded = inPlace,
                contentPadding = WorkCardFooterPadding,
                onToggle = showAll,
                minHeight = WorkCardFooterMinHeight,
            )
        }
    }
    if (diff.truncated) TruncatedNote()
}

@Composable
internal fun TruncatedNote() {
    SmallNote(
        Strings.chatDiffClipped(),
        Modifier.padding(horizontal = 10.dp).padding(bottom = 8.dp),
    )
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
    filePath: String,
    numbered: Boolean,
    numberWidth: Int,
    palette: DiffPalette,
    syntaxPalette: SyntaxPalette,
    expander: DiffContextExpander?,
) {
    TextSelectionContainer(Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
            preview.head.forEachIndexed { index, hunk ->
                if (index > 0) {
                    val prev = preview.head[index - 1]
                    val gapId = "head:$index"
                    ExpandableHunkGapSection(
                        prev = prev,
                        next = hunk,
                        gapId = gapId,
                        filePath = filePath,
                        numbered = numbered,
                        numberWidth = numberWidth,
                        palette = palette,
                        syntaxPalette = syntaxPalette,
                        expander = expander,
                    )
                }
                HunkText(hunk.lines, filePath, numbered, numberWidth, palette, syntaxPalette)
            }
            if (preview.omitted > 0) {
                HunkGap(palette, Strings.chatOmittedLines(preview.omitted))
            }
            preview.tail.forEachIndexed { index, hunk ->
                if (index > 0) {
                    val prev = preview.tail[index - 1]
                    val gapId = "tail:$index"
                    ExpandableHunkGapSection(
                        prev = prev,
                        next = hunk,
                        gapId = gapId,
                        filePath = filePath,
                        numbered = numbered,
                        numberWidth = numberWidth,
                        palette = palette,
                        syntaxPalette = syntaxPalette,
                        expander = expander,
                    )
                }
                HunkText(hunk.lines, filePath, numbered, numberWidth, palette, syntaxPalette)
            }
        }
    }
}

@Composable
private fun ExpandableHunkGapSection(
    prev: DiffHunk,
    next: DiffHunk,
    gapId: String,
    filePath: String,
    numbered: Boolean,
    numberWidth: Int,
    palette: DiffPalette,
    syntaxPalette: SyntaxPalette,
    expander: DiffContextExpander?,
) {
    val baseGap = remember(prev, next, numbered) { hunkGapLines(prev, next, numbered) }
    val initialRange =
        remember(prev, next, numbered, gapId) {
            hunkGapRange(prev, next, numbered, gapId)
        }
    val expandedLines = expander?.expandedByGapId?.get(gapId).orEmpty()
    if (expandedLines.isNotEmpty()) {
        HunkText(expandedLines, filePath, numbered, numberWidth, palette, syntaxPalette)
    }
    val activeRange =
        if (initialRange != null && expander != null) expander.currentRange(initialRange)
        else initialRange
    val exhausted =
        initialRange != null &&
            expander != null &&
            expander.remainingByGapId.containsKey(initialRange.gapId) &&
            activeRange == null
    val shownGap =
        when {
            activeRange != null -> activeRange.count
            exhausted || expandedLines.isNotEmpty() -> 0
            else -> baseGap
        }
    if (shownGap > 0 || (expandedLines.isEmpty() && baseGap == 0 && !exhausted)) {
        val canExpand =
            activeRange != null &&
                activeRange.expandable &&
                initialRange != null &&
                initialRange.expandable &&
                expander != null &&
                expander.canLoad
        val loading = expander?.loadingGapIds?.get(gapId) == true
        HunkGap(
            palette = palette,
            text = if (loading) Strings.commonReading() else hunkGapText(shownGap),
            gapCount = shownGap,
            onExpand = if (canExpand && !loading) ({ expander.expand(initialRange) }) else null,
        )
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
internal fun HunkGap(
    palette: DiffPalette,
    text: String = "⋯",
    modifier: Modifier = Modifier,
    gapCount: Int = 0,
    onExpand: (() -> Unit)? = null,
) {
    DisableSelection {
        val gapRow: @Composable (Modifier, Modifier, Dp, Boolean) -> Unit =
            { outerMod, bgMod, minHeight, showIcon ->
                Row(
                    modifier =
                        outerMod
                            .fillMaxWidth()
                            .padding(vertical = 1.dp)
                            .background(palette.gap)
                            .then(bgMod)
                            .heightIn(min = minHeight)
                            .padding(horizontal = 8.dp, vertical = 2.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    if (showIcon) {
                        Icon(
                            imageVector = MiuixSymbolIcons.ExpandMore1,
                            contentDescription = null,
                            modifier = Modifier.size(11.dp),
                            tint = palette.number,
                        )
                    }
                    Text(
                        text = text,
                        style =
                            MiuixTheme.textStyles.footnote2.copy(
                                fontSize = 10.5.sp,
                                lineHeight = 13.sp,
                                fontFeatureSettings = "tnum",
                            ),
                        color = palette.number,
                    )
                }
            }
        if (onExpand != null) {
            val interaction = remember { MutableInteractionSource() }
            Box(
                modifier =
                    modifier
                        .fillMaxWidth()
                        .transparentTouchHeight(visualMinHeight = 32.dp)
                        .clickable(
                            interactionSource = interaction,
                            indication = null,
                            role = Role.Button,
                            onClickLabel =
                                if (gapCount > 0) Strings.chatExpandContextLines(gapCount)
                                else null,
                            onClick = onExpand,
                        ),
                contentAlignment = Alignment.Center,
            ) {
                gapRow(
                    Modifier,
                    Modifier.indication(interaction, LocalIndication.current),
                    32.dp,
                    true,
                )
            }
        } else {
            gapRow(modifier, Modifier, 16.dp, false)
        }
    }
}

@Composable
internal fun rememberDiffTextStyle(): TextStyle = remember {
    monoTextStyle(fontSize = 11.5.sp, lineHeight = 17.sp)
}

@Composable
internal fun rememberDiffCharAdvancePx(style: TextStyle): Float {
    val measurer = rememberTextMeasurer()
    val density = LocalDensity.current
    return remember(style, density) {
        measurer
            .measure("0", style = style, softWrap = false, maxLines = 1)
            .size
            .width
            .coerceAtLeast(1)
            .toFloat()
    }
}

@Composable
internal fun rememberDiffGutterWidth(
    numbered: Boolean,
    numberWidth: Int,
    charAdvancePx: Float,
): Dp {
    val density = LocalDensity.current
    return remember(numbered, numberWidth, charAdvancePx, density) {
        val chars = (if (numbered) numberWidth + 2 else 1)
        with(density) { (chars * charAdvancePx).toDp() } + 16.dp
    }
}

@Composable
private fun HunkText(
    lines: List<DiffLine>,
    filePath: String,
    numbered: Boolean,
    numberWidth: Int,
    palette: DiffPalette,
    syntaxPalette: SyntaxPalette,
) {
    val style = rememberDiffTextStyle()
    val highlighted =
        remember(lines, filePath, syntaxPalette, palette) {
            highlightDiffHunkLines(lines, filePath, syntaxPalette, palette, MaxLineChars)
        }
    val density = LocalDensity.current
    val charAdvancePx = rememberDiffCharAdvancePx(style)
    val charWidthSp = remember(charAdvancePx, density) { with(density) { charAdvancePx.toSp() } }
    val gutterWidth = rememberDiffGutterWidth(numbered, numberWidth, charAdvancePx)

    if (rememberWrapLines()) {
        BoxWithConstraints(modifier = Modifier.fillMaxWidth()) {
            val codeWidthPx =
                with(density) {
                    (maxWidth - gutterWidth - 10.dp).toPx().coerceAtLeast(charAdvancePx)
                }
            val availableCols = (codeWidthPx / charAdvancePx).toInt().coerceAtLeast(1)
            Column(modifier = Modifier.fillMaxWidth().lockHorizontalDrag()) {
                lines.forEachIndexed { idx, line ->
                    DiffLineRow(
                        line = line,
                        numbered = numbered,
                        numberWidth = numberWidth,
                        palette = palette,
                        style = style,
                        highlightedText = highlighted[idx],
                        wrap = true,
                        charWidthSp = charWidthSp,
                        availableCols = availableCols,
                        gutterWidth = gutterWidth,
                    )
                }
            }
        }
        return
    }
    val gutter =
        remember(lines, numbered, numberWidth, palette) {
            gutterText(lines, numbered, numberWidth, palette)
        }
    val body =
        remember(highlighted) {
            buildAnnotatedString {
                highlighted.forEachIndexed { index, annotated ->
                    if (index > 0) append('\n')
                    append(annotated)
                }
            }
        }
    var layout by remember { mutableStateOf<TextLayoutResult?>(null) }
    val clipBounds = remember { AndroidRect() }
    val scroll = rememberScrollState()
    Row(
        modifier =
            Modifier.fillMaxWidth().lockHorizontalDrag().drawBehind {
                val result = layout ?: return@drawBehind
                drawLineBackgrounds(lines, result, palette, clipBounds)
            },
    ) {
        Gutter(gutter, style, palette, Modifier.width(gutterWidth))
        Box(
            modifier =
                Modifier.weight(1f)
                    .zetaHorizontalScrollbar(scroll)
                    .horizontalScrollOnOverflow(scroll),
            propagateMinConstraints = true,
        ) {
            SelectableText(
                text = body,
                style = style,
                color = palette.text,
                softWrap = false,
                onTextLayout = { layout = it },
                modifier = Modifier.padding(end = 10.dp),
            )
        }
    }
}

/**
 * 对比里单独成行的一行：
 * - 整行铺底色并画左侧全高 [DiffAccentBarWidth] 强调条；
 * - 折行态（[wrap] = true）：固定左侧行号槽顶对齐视觉第一行，正文附加 [applyHangingIndent] 续行缩进，语法与词级 Diff 高亮跨折行完全不断裂；
 * - 非折行态（[wrap] = false）且传入 [sharedHorizontalScroll] 时：左侧行号槽保持固定不随代码横滚。
 */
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
    highlightedText: AnnotatedString? = null,
    charWidthSp: TextUnit = TextUnit.Unspecified,
    availableCols: Int = 80,
    gutterWidth: Dp = Dp.Unspecified,
    sharedHorizontalScroll: androidx.compose.foundation.ScrollState? = null,
    noWrapCodeWidth: Dp = Dp.Unspecified,
    noWrapSoftWrap: Boolean = false,
) {
    val gutter =
        remember(line, numbered, numberWidth, palette) {
            buildAnnotatedString { appendGutterLine(line, numbered, numberWidth, palette) }
        }
    val baseAnnotated =
        highlightedText
            ?: remember(line.text, maxChars) { AnnotatedString(displayLine(line.text, maxChars)) }
    val displayAnnotated =
        remember(baseAnnotated, wrap, charWidthSp, availableCols) {
            if (wrap && charWidthSp != TextUnit.Unspecified) {
                applyHangingIndent(baseAnnotated, charWidthSp, availableCols)
            } else {
                baseAnnotated
            }
        }
    val rowModifier =
        modifier.fillMaxWidth().let { base ->
            val bg: Color
            val accent: Color
            when (line.kind) {
                DiffKind.Added -> {
                    bg = palette.addedBackground
                    accent = palette.added
                }
                DiffKind.Removed -> {
                    bg = palette.removedBackground
                    accent = palette.removed
                }
                DiffKind.Context -> return@let base
            }
            base.background(bg).drawBehind {
                drawRect(accent, size = Size(DiffAccentBarWidth.toPx(), size.height))
            }
        }
    val gutterMod = if (gutterWidth != Dp.Unspecified) Modifier.width(gutterWidth) else Modifier
    Row(modifier = rowModifier, verticalAlignment = Alignment.Top) {
        Gutter(gutter, style, palette, gutterMod)
        if (!wrap && sharedHorizontalScroll != null) {
            Box(modifier = Modifier.weight(1f).horizontalScroll(sharedHorizontalScroll)) {
                SelectableText(
                    text = displayAnnotated,
                    style = style,
                    color = palette.text,
                    softWrap = noWrapSoftWrap,
                    modifier =
                        Modifier.let {
                                if (noWrapCodeWidth != Dp.Unspecified) it.width(noWrapCodeWidth)
                                else it
                            }
                            .padding(end = 12.dp),
                )
            }
        } else {
            SelectableText(
                text = displayAnnotated,
                style = style,
                color = palette.text,
                softWrap = wrap,
                modifier = Modifier.weight(1f).padding(end = 10.dp),
            )
        }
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
        Box(modifier) {
            Text(
                text,
                style = style,
                color = palette.text,
                softWrap = false,
                modifier = Modifier.padding(start = 8.dp, end = 6.dp).testTag(DIFF_GUTTER_TAG),
            )
        }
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
        val number =
            (if (line.kind == DiffKind.Removed) line.oldLine else line.newLine)?.takeIf { it > 0 }
        withStyle(SpanStyle(color = palette.number)) {
            append((number?.toString() ?: "").padStart(numberWidth))
        }
        append(' ')
    }
    val marker = line.kind.marker()
    when (line.kind) {
        DiffKind.Added -> withStyle(SpanStyle(color = palette.added)) { append(marker) }
        DiffKind.Removed -> withStyle(SpanStyle(color = palette.removed)) { append(marker) }
        DiffKind.Context -> append(marker)
    }
}

private fun DrawScope.drawLineBackgrounds(
    lines: List<DiffLine>,
    result: TextLayoutResult,
    palette: DiffPalette,
    clipBounds: AndroidRect,
) {
    val maxIndex = minOf(lines.lastIndex, result.lineCount - 1)
    if (maxIndex < 0) return
    if (!drawContext.canvas.nativeCanvas.getClipBounds(clipBounds) || clipBounds.isEmpty) return
    val firstLine =
        (result.getLineForVerticalPosition(clipBounds.top.toFloat()) - 1).coerceAtLeast(0)
    val lastLine =
        (result.getLineForVerticalPosition(clipBounds.bottom.toFloat()) + 1).coerceAtMost(maxIndex)
    val barWidth = DiffAccentBarWidth.toPx()
    for (index in firstLine..lastLine) {
        val bg: Color
        val accent: Color
        when (lines[index].kind) {
            DiffKind.Added -> {
                bg = palette.addedBackground
                accent = palette.added
            }
            DiffKind.Removed -> {
                bg = palette.removedBackground
                accent = palette.removed
            }
            DiffKind.Context -> continue
        }
        val top = result.getLineTop(index)
        val height = result.getLineBottom(index) - top
        drawRect(bg, topLeft = Offset(0f, top), size = Size(size.width, height))
        drawRect(accent, topLeft = Offset(0f, top), size = Size(barWidth, height))
    }
}

internal fun displayLine(text: String, limit: Int = MaxLineChars): String {
    val clean =
        if (text.needsDisplayClean()) {
            text
                .replace("\t", "    ")
                .replace("\r", "")
                .replace('\u2028', ' ')
                .replace('\u2029', ' ')
        } else {
            text
        }
    return if (clean.length > limit) clean.take(limit) + " …" else clean
}

private fun String.needsDisplayClean(): Boolean {
    for (i in indices) {
        when (this[i]) {
            '\t',
            '\r',
            '\u2028',
            '\u2029' -> return true
        }
    }
    return false
}

internal fun numberWidth(diff: FileDiff): Int =
    if (diff.numbered) maxLineNumber(diff.hunks).toString().length else 0

private fun maxLineNumber(hunks: List<DiffHunk>): Int =
    hunks.maxOfOrNull { hunk ->
        hunk.lines.maxOfOrNull { maxOf(it.oldLine ?: 0, it.newLine ?: 0) } ?: 0
    } ?: 0

internal class DiffPalette(
    val added: Color,
    val removed: Color,
    val addedBackground: Color,
    val removedBackground: Color,
    val addedWordBackground: Color,
    val removedWordBackground: Color,
    val number: Color,
    val text: Color,
    val gap: Color,
)

@Composable
internal fun rememberDiffPalette(): DiffPalette {
    val dark = MiuixTheme.colorScheme.isDark
    val ink = MiuixTheme.colorScheme.onBackground
    val error = statusTextColor(StatusTone.Error)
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
        addedWordBackground = success.copy(alpha = if (dark) 0.38f else 0.28f),
        removedWordBackground = error.copy(alpha = if (dark) 0.40f else 0.26f),
        number = ink.copy(alpha = if (dark) 0.38f else 0.36f),
        text = ink.copy(alpha = if (dark) 0.88f else 0.84f),
        gap = ink.copy(alpha = if (dark) 0.028f else 0.022f),
    )
