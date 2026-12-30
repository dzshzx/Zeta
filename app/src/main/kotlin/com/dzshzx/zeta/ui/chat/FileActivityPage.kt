package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.FileActivityKind
import com.dzshzx.zeta.core.FileLinkTarget
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.DisableTextSelection
import com.dzshzx.zeta.ui.components.ListNotice
import com.dzshzx.zeta.ui.components.LocalHubBridge
import com.dzshzx.zeta.ui.components.MonoFont
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.StatusTone
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.ZetaIconSize
import com.dzshzx.zeta.ui.components.ZetaSpacing
import com.dzshzx.zeta.ui.components.ZetaStroke
import com.dzshzx.zeta.ui.components.ZetaType
import com.dzshzx.zeta.ui.components.applyHangingIndent
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.miuix.LoadingPlaceholder
import com.dzshzx.zeta.ui.components.miuix.MiuixPageContentScope
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.MiuixSymbolIcons
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.WorkCardDivider
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.mono
import com.dzshzx.zeta.ui.components.rememberSetWrapLines
import com.dzshzx.zeta.ui.components.rememberWrapLines
import com.dzshzx.zeta.ui.components.zetaHorizontalScrollbar
import com.dzshzx.zeta.ui.markdown.highlightCodeLines
import com.dzshzx.zeta.ui.markdown.inferCodeLanguage
import com.dzshzx.zeta.ui.markdown.rememberSyntaxPalette
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

private const val MaxPageLineChars = 4_000

/**
 * 只读文件工具 L3 全屏阅读页（对齐 [DiffPreviewPage] 与 [ArtifactDocumentPage]）：
 * - 整屏 [MiuixPageScaffold] + [LazyColumn] 无弹窗套卡片，彻底释放横纵视野；
 * - `read` 类型支持语法高亮、真实行号栏、跟随全局 [rememberWrapLines] 切换折行或同步横滚；
 * - `grep` / `glob` / `list_directory` 命中项可直接点击打开对应文件并定位行号；
 * - 右上角菜单统一收口「打开原文件 / 复制全部内容 / 复制路径 / 自动换行」。
 */
@Composable
internal fun FileActivityPage(
    target: FileActivityPageTarget,
    onBack: () -> Unit,
) {
    val step = target.step
    val activity = target.activity
    val previewDetail = target.previewDetail
    val filePreview = LocalFilePreviewHost.current
    val bridge = LocalHubBridge.current
    val wrapLines = rememberWrapLines()
    val setWrapLines = rememberSetWrapLines()

    val shouldFetchFull = !step.running && step.canFetchDetail()
    val fullDetail = rememberToolDetailData(step, load = shouldFetchFull, full = true)
    val activeView =
        fullDetail?.fileActivityView ?: previewDetail?.fileActivityView ?: step.fileActivityPreview
    val stepResult = step.resultSaid()
    val fullText =
        remember(stepResult, step.status, step.look.resultInDetail, fullDetail, previewDetail) {
            fileActivityCopyText(step, fullDetail ?: previewDetail)
        }
    val lines =
        remember(activeView, step.filePath, if (activeView == null) fullText else null) {
            if (activeView != null) {
                fileActivityLinesFromView(
                    view = activeView,
                    baseDir = step.filePath,
                    maxLineChars = MaxPageLineChars,
                )
            } else {
                plainFileActivityLines(fullText, maxLineChars = MaxPageLineChars)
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
    val title =
        if (activity.kind == FileActivityKind.Read) {
            pathName(step.filePath).ifBlank {
                step.titleSaid().ifBlank { fileActivityKindLabel(activity.kind) }
            }
        } else {
            step.titleSaid().ifBlank {
                fileActivityKindLabel(activity.kind)
            }
        }
    val subtitle = fileActivityMetaText(activity).orEmpty()
    val listState = rememberLazyListState()
    val scrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }
    val supportsWrapToggle =
        activity.kind == FileActivityKind.Read ||
            activity.kind == FileActivityKind.Grep ||
            activeView == null

    val openSourceFile = {
        if (canOpenFile) {
            filePreview.openFileLink(activity.fileLinkTarget(step.filePath))
        }
    }
    val openItemTarget: (FileLinkTarget) -> Unit = { link ->
        filePreview?.openFileLink(link)
    }

    MiuixPageScaffold(
        title = title,
        subtitle = subtitle,
        onBack = onBack,
        isContentScrolled = scrolled,
        actions = {
            FilePreviewMenu {
                if (canOpenFile) {
                    action(
                        Strings.fileActivityOpenFile(),
                        MiuixSymbolIcons.Forward,
                        openSourceFile,
                    )
                }
                if (!loading && fullText.isNotEmpty()) {
                    copyAll("content", fullText)
                }
                copyPath(step.filePath)
                if (supportsWrapToggle) {
                    wrapToggle(wrapLines) { setWrapLines(!wrapLines) }
                }
            }
        },
    ) { scope ->
        when {
            loading -> {
                LoadingPlaceholder(
                    modifier = Modifier.fillMaxSize().padding(scope.contentPadding),
                    fill = true,
                )
            }
            lines.isEmpty() -> {
                FileActivityPageList(
                    path = step.filePath,
                    isTruncated = isTruncated,
                    totalLines = totalLines,
                    listState = listState,
                    scope = scope,
                    onOpenSourceFile = if (canOpenFile) openSourceFile else null,
                ) {
                    item(key = "empty", contentType = "file_activity_empty") {
                        SmallNote(
                            fileActivityEmptyText(activity.kind),
                            Modifier.padding(
                                horizontal = ZetaSpacing.Lg,
                                vertical = ZetaSpacing.Xl,
                            ),
                        )
                    }
                }
            }
            activity.kind == FileActivityKind.Read -> {
                FileActivityReadPageBody(
                    lines = lines,
                    path = step.filePath,
                    isTruncated = isTruncated,
                    totalLines = totalLines,
                    wrapLines = wrapLines,
                    listState = listState,
                    scope = scope,
                    onOpenSourceFile = if (canOpenFile) openSourceFile else null,
                )
            }
            else -> {
                FileActivityListPageBody(
                    kind = activity.kind,
                    lines = lines,
                    path = step.filePath,
                    isTruncated = isTruncated,
                    totalLines = totalLines,
                    wrapLines = wrapLines,
                    listState = listState,
                    scope = scope,
                    onOpenLink = if (filePreview != null) openItemTarget else null,
                )
            }
        }
    }
}

@Composable
private fun FileActivityPageList(
    path: String,
    isTruncated: Boolean,
    totalLines: Int,
    listState: LazyListState,
    scope: MiuixPageContentScope,
    onOpenSourceFile: (() -> Unit)? = null,
    viewportOverlayModifier: Modifier = Modifier,
    content: LazyListScope.() -> Unit,
) {
    val direction = LocalLayoutDirection.current
    val contentPadding =
        PaddingValues(
            top = scope.contentPadding.calculateTopPadding(),
            bottom = scope.contentPadding.calculateBottomPadding() + 20.dp,
        )
    val sideMod =
        Modifier.padding(
            start = scope.contentPadding.calculateStartPadding(direction),
            end = scope.contentPadding.calculateEndPadding(direction),
        )

    ProvideSelectionScrollViewport(
        scrollable = listState,
        contentPadding = contentPadding,
        modifier = Modifier.fillMaxSize().then(sideMod).then(viewportOverlayModifier),
    ) {
        TextSelectionContainer(Modifier.fillMaxSize(), scrollsInternally = true) {
            LazyColumn(
                state = listState,
                modifier = Modifier.fillMaxSize().miuixPageScroll(),
                contentPadding = contentPadding,
            ) {
                if (path.isNotBlank()) {
                    item(key = "path-strip", contentType = "file_activity_path") {
                        DisableTextSelection {
                            FilePathBar(
                                path = path,
                                inset = 16.dp,
                                showDivider = true,
                                linkPathByDefault = false,
                            )
                        }
                    }
                }
                if (isTruncated) {
                    item(key = "truncated-banner", contentType = "file_activity_truncated") {
                        DisableTextSelection {
                            FileActivityPageTruncatedBanner(totalLines, onOpenSourceFile)
                        }
                    }
                }
                content()
            }
        }
    }
}

@Composable
private fun FileActivityReadPageBody(
    lines: List<FileActivityLine>,
    path: String,
    isTruncated: Boolean,
    totalLines: Int,
    wrapLines: Boolean,
    listState: LazyListState,
    scope: MiuixPageContentScope,
    onOpenSourceFile: (() -> Unit)?,
) {
    val colors = MiuixTheme.colorScheme
    val mono = MiuixTheme.textStyles.footnote1.mono()
    val numberStyle = remember(mono) { mono.copy(fontFeatureSettings = "tnum") }
    val palette = rememberSyntaxPalette()
    val rawTexts = remember(lines) { lines.map { it.primary } }
    val plainLines = remember(rawTexts) { rawTexts.map(::AnnotatedString) }
    var highlighted by remember(rawTexts, path, palette) { mutableStateOf(plainLines) }
    LaunchedEffect(rawTexts, path, palette) {
        if (rawTexts.isEmpty() || inferCodeLanguage(path) == null) {
            highlighted = plainLines
        } else {
            highlighted =
                withContext(Dispatchers.Default) {
                    highlightCodeLines(rawTexts, path, palette)
                }
        }
    }
    val hasNumbers = remember(lines) { lines.any { !it.lineNumber.isNullOrEmpty() } }
    val gutterDigits =
        remember(lines) { maxOf(lines.maxOfOrNull { it.lineNumber?.length ?: 0 } ?: 0, 2) }
    val gutterWidth = remember(gutterDigits) { (gutterDigits * 8 + 18).dp }
    val dividerColor = colors.fill8
    val horizontalScrollState = rememberScrollState()
    val noWrapLayout = rememberNoWrapLayout(lines = rawTexts, style = mono, wrapLines = wrapLines)
    val density = LocalDensity.current
    val charAdvancePx = rememberDiffCharAdvancePx(mono)
    val charWidthSp = remember(charAdvancePx, density) { with(density) { charAdvancePx.toSp() } }
    val scrollbarMod =
        if (!wrapLines) {
            Modifier.zetaHorizontalScrollbar(
                scrollState = horizontalScrollState,
                bottomInset = scope.contentPadding.calculateBottomPadding() + 4.dp,
                startInset = if (hasNumbers) gutterWidth else 0.dp,
            )
        } else {
            Modifier
        }

    BoxWithConstraints(Modifier.fillMaxSize()) {
        val codePadStart = if (hasNumbers) 10.dp else 16.dp
        val codeWidthPx =
            with(density) {
                (maxWidth - (if (hasNumbers) gutterWidth else 0.dp) - codePadStart - 12.dp)
                    .toPx()
                    .coerceAtLeast(charAdvancePx)
            }
        val availableCols = (codeWidthPx / charAdvancePx).toInt().coerceAtLeast(1)

        FileActivityPageList(
            path = path,
            isTruncated = isTruncated,
            totalLines = totalLines,
            listState = listState,
            scope = scope,
            onOpenSourceFile = onOpenSourceFile,
            viewportOverlayModifier = scrollbarMod,
        ) {
            itemsIndexed(
                highlighted,
                key = { index, _ -> index },
                contentType = { _, _ -> "file_code_line" },
            ) { index, annotated ->
                CodeGutterLineRow(
                    text = annotated,
                    lineNumber = lines[index].lineNumber,
                    showGutter = hasNumbers,
                    gutterWidth = gutterWidth,
                    dividerColor = dividerColor,
                    style = mono,
                    numberStyle = numberStyle,
                    textColor = colors.onBackground,
                    numberColor = colors.onBackgroundVariant,
                    wrapLines = wrapLines,
                    charWidthSp = charWidthSp,
                    availableCols = availableCols,
                    horizontalScrollState = horizontalScrollState,
                    noWrapWidth = noWrapLayout.width,
                    noWrapSoftWrap =
                        noWrapLayout.hasOverflow &&
                            estimateVisualColumns(annotated.text) > noWrapLayout.maxColumns,
                    codePadStart = codePadStart,
                )
            }
        }
    }
}

/**
 * 固定左侧行号槽（可选）+ 右侧代码/终端文本行，供 [FileActivityPage] 与 [TerminalFullScreenPage] 共用：
 * - `wrapLines = true` 时正文应用 [applyHangingIndent] 续行缩进；
 * - `wrapLines = false` 时右侧绑定共享 [horizontalScrollState] 并保持左侧行号槽固定。
 */
@Composable
internal fun CodeGutterLineRow(
    text: AnnotatedString,
    lineNumber: String?,
    showGutter: Boolean,
    gutterWidth: Dp,
    dividerColor: Color,
    style: TextStyle,
    numberStyle: TextStyle,
    textColor: Color,
    numberColor: Color,
    wrapLines: Boolean,
    charWidthSp: TextUnit,
    availableCols: Int,
    horizontalScrollState: ScrollState,
    noWrapWidth: Dp,
    noWrapSoftWrap: Boolean = false,
    codePadStart: Dp = if (showGutter) 10.dp else 16.dp,
) {
    val displayAnnotated =
        remember(text, wrapLines, charWidthSp, availableCols) {
            if (wrapLines) {
                applyHangingIndent(text, charWidthSp, availableCols)
            } else {
                text
            }
        }
    Row(
        modifier = Modifier.fillMaxWidth().padding(vertical = 1.dp),
        verticalAlignment = Alignment.Top,
    ) {
        if (showGutter) {
            DisableTextSelection {
                Text(
                    text = lineNumber.orEmpty(),
                    style = numberStyle,
                    color = numberColor,
                    textAlign = TextAlign.End,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier =
                        Modifier.width(gutterWidth)
                            .drawBehind {
                                val stroke = ZetaStroke.Hairline.dp.toPx()
                                val x = size.width - stroke
                                drawLine(
                                    color = dividerColor,
                                    start = Offset(x, 0f),
                                    end = Offset(x, size.height),
                                    strokeWidth = stroke,
                                )
                            }
                            .padding(end = ZetaSpacing.Sm),
                )
            }
        }
        if (wrapLines) {
            SelectableText(
                text = displayAnnotated,
                style = style,
                color = textColor,
                softWrap = true,
                modifier = Modifier.weight(1f).padding(start = codePadStart, end = ZetaSpacing.Md),
            )
        } else {
            Box(
                modifier = Modifier.weight(1f).horizontalScroll(horizontalScrollState),
            ) {
                SelectableText(
                    text = displayAnnotated,
                    style = style,
                    color = textColor,
                    softWrap = noWrapSoftWrap,
                    modifier =
                        Modifier.width(noWrapWidth)
                            .padding(start = codePadStart, end = ZetaSpacing.Lg),
                )
            }
        }
    }
}

@Composable
private fun FileActivityListPageBody(
    kind: FileActivityKind,
    lines: List<FileActivityLine>,
    path: String,
    isTruncated: Boolean,
    totalLines: Int,
    wrapLines: Boolean,
    listState: LazyListState,
    scope: MiuixPageContentScope,
    onOpenLink: ((FileLinkTarget) -> Unit)?,
) {
    val colors = MiuixTheme.colorScheme
    val mono = MiuixTheme.textStyles.footnote1.mono()
    val numberStyle = remember(mono) { mono.copy(fontFeatureSettings = "tnum") }
    val microBase = ZetaType.Micro
    val metaStyle = remember(microBase) { microBase.copy(fontFamily = MonoFont) }

    FileActivityPageList(
        path = path,
        isTruncated = isTruncated,
        totalLines = totalLines,
        listState = listState,
        scope = scope,
    ) {
        itemsIndexed(
            lines,
            key = { index, _ -> index },
            contentType = { _, _ -> "file_list_line" },
        ) { index, line ->
            val link = remember(line) { line.toFileLinkTarget() }
            val clickableMod =
                if (link != null && onOpenLink != null) {
                    Modifier.clickable(role = Role.Button) {
                        onOpenLink(link)
                    }
                } else {
                    Modifier
                }
            when (kind) {
                FileActivityKind.Grep -> {
                    Column(
                        modifier =
                            Modifier.fillMaxWidth()
                                .then(clickableMod)
                                .padding(horizontal = ZetaSpacing.Lg, vertical = ZetaSpacing.Sm),
                        verticalArrangement = Arrangement.spacedBy(ZetaSpacing.Xxs),
                    ) {
                        SelectableText(
                            text = line.primary,
                            style = numberStyle,
                            color =
                                if (link != null && onOpenLink != null) colors.primary
                                else colors.onSurfaceVariantSummary,
                            maxLines = 1,
                            overflow = TextOverflow.MiddleEllipsis,
                        )
                        if (line.secondary != null) {
                            SelectableText(
                                text = line.secondary,
                                style = mono,
                                color = colors.onBackground,
                                softWrap = wrapLines,
                                maxLines = if (wrapLines) Int.MAX_VALUE else 1,
                                overflow =
                                    if (wrapLines) TextOverflow.Clip else TextOverflow.Ellipsis,
                            )
                        }
                    }
                    if (index < lines.lastIndex) {
                        Box(Modifier.padding(horizontal = ZetaSpacing.Lg)) { WorkCardDivider() }
                    }
                }
                FileActivityKind.Glob,
                FileActivityKind.ListDirectory -> {
                    Row(
                        modifier =
                            Modifier.fillMaxWidth()
                                .then(clickableMod)
                                .padding(horizontal = ZetaSpacing.Lg, vertical = 9.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(ZetaSpacing.SmPlus),
                    ) {
                        Icon(
                            imageVector =
                                if (line.isDirectory) MiuixSymbolIcons.Folder
                                else MiuixSymbolIcons.File,
                            contentDescription = null,
                            modifier = Modifier.size(ZetaIconSize.Md),
                            tint = colors.onSurfaceVariantSummary,
                        )
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(1.dp),
                        ) {
                            SelectableText(
                                text = line.primary,
                                style = mono,
                                color = colors.onBackground,
                                maxLines = 1,
                                overflow = TextOverflow.MiddleEllipsis,
                            )
                            if (line.secondary != null) {
                                SelectableText(
                                    text = line.secondary,
                                    style = metaStyle,
                                    color = colors.onSurfaceVariantSummary,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                        if (link != null && onOpenLink != null) {
                            Icon(
                                imageVector = MiuixSymbolIcons.ChevronForward,
                                contentDescription = null,
                                modifier = Modifier.size(ZetaIconSize.Sm),
                                tint = colors.onBackgroundVariant,
                            )
                        }
                    }
                    if (index < lines.lastIndex) {
                        Box(Modifier.padding(horizontal = ZetaSpacing.Lg)) { WorkCardDivider() }
                    }
                }
                else -> {
                    Row(
                        modifier =
                            Modifier.fillMaxWidth()
                                .padding(
                                    horizontal = ZetaSpacing.Lg,
                                    vertical = ZetaSpacing.XsPlus,
                                ),
                        verticalAlignment = Alignment.Top,
                    ) {
                        SelectableText(
                            text = line.primary,
                            style = mono,
                            color = colors.onBackground,
                            softWrap = true,
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun FileActivityPageTruncatedBanner(
    totalLines: Int,
    onOpenSourceFile: (() -> Unit)? = null,
) {
    val text =
        if (totalLines > 0) Strings.fileActivityTruncatedSummary(totalLines)
        else Strings.fileActivityTruncatedNote()
    Box(modifier = Modifier.fillMaxWidth().padding(top = ZetaSpacing.Sm)) {
        ListNotice(
            text = text,
            tone = StatusTone.Neutral,
            summary = if (onOpenSourceFile != null) Strings.fileActivityOpenFile() else null,
            onClick = onOpenSourceFile,
        )
    }
}
