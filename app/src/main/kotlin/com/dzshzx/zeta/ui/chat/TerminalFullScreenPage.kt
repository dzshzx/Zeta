package com.dzshzx.zeta.ui.chat

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.calculateEndPadding
import androidx.compose.foundation.layout.calculateStartPadding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.DisableSelection
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.core.ToolTerminalBlock
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.ProvideSelectionScrollViewport
import com.dzshzx.zeta.ui.components.SelectableText
import com.dzshzx.zeta.ui.components.TextSelectionContainer
import com.dzshzx.zeta.ui.components.applyHangingIndent
import com.dzshzx.zeta.ui.components.fill8
import com.dzshzx.zeta.ui.components.miuix.MiuixPageScaffold
import com.dzshzx.zeta.ui.components.miuix.SmallNote
import com.dzshzx.zeta.ui.components.miuix.miuixPageScroll
import com.dzshzx.zeta.ui.components.mono
import com.dzshzx.zeta.ui.components.rememberSetWrapLines
import com.dzshzx.zeta.ui.components.rememberWrapLines
import com.dzshzx.zeta.ui.components.zetaHorizontalScrollbar
import top.yukonga.miuix.kmp.basic.Text
import top.yukonga.miuix.kmp.theme.MiuixTheme

internal const val TERMINAL_FULLSCREEN_MIN_CHARS = 1_200
internal const val TERMINAL_FULLSCREEN_MIN_LINES = 16

/** 长终端输出是否应提供全屏查看入口（字符数 > 1200 或行数 > 16 或后端截断）。 */
internal fun shouldOfferTerminalFullScreen(
    term: ToolTerminalBlock,
    outputText: String = term.output.ifEmpty { term.outputDelta }.trimEnd(),
): Boolean {
    if (term.truncated) return true
    if (outputText.length > TERMINAL_FULLSCREEN_MIN_CHARS) return true
    var newlines = 0
    for (i in outputText.indices) {
        if (outputText[i] == '\n' && ++newlines > TERMINAL_FULLSCREEN_MIN_LINES) return true
    }
    return false
}

/**
 * 长终端输出全屏查看页：
 * - 逐行虚拟化 `LazyColumn`（`contentType = "term_line"`）；
 * - 支持自动换行（固定左侧行号槽 + 续行缩进对齐）与关闭折行（固定行号槽 + 统一轻量横向滚动条，无渐隐）；
 * - 运行中自动跟随尾部输出（复用 [rememberFollowBottom]）。
 */
@Composable
internal fun TerminalFullScreenPage(
    terminal: ToolTerminalBlock,
    onBack: () -> Unit,
) {
    val wrapLines = rememberWrapLines()
    val setWrapLines = rememberSetWrapLines()
    val outputText =
        remember(terminal) { terminal.output.ifEmpty { terminal.outputDelta }.trimEnd() }
    val lines =
        remember(outputText) { if (outputText.isEmpty()) emptyList() else outputText.split('\n') }
    val listState = rememberLazyListState()
    val follow =
        rememberFollowBottom(
            listState = listState,
            following = terminal.running,
            active = terminal.running,
        )
    val scrolled by remember(listState) { derivedStateOf { listState.canScrollBackward } }
    val statusPart =
        when {
            terminal.running -> Strings.tasksStateRunning()
            terminal.exitCode != null && terminal.exitCode != 0 ->
                Strings.chatExitCode(terminal.exitCode)
            terminal.signal.isNotBlank() -> terminal.signal
            else -> null
        }
    val subtitle =
        listOfNotNull(
                terminal.cwd.ifBlank { null },
                statusPart,
                if (lines.isNotEmpty()) Strings.fileActivityLines(lines.size) else null,
            )
            .joinToString(" · ")
    val title = terminal.command.ifBlank { Strings.chatTerminalFullscreen() }

    MiuixPageScaffold(
        title = title,
        subtitle = subtitle,
        onBack = onBack,
        isContentScrolled = scrolled,
        actions = {
            FilePreviewMenu {
                if (outputText.isNotEmpty()) copyAll("terminal", outputText)
                wrapToggle(wrapLines) { setWrapLines(!wrapLines) }
            }
        },
    ) { scope ->
        val colors = MiuixTheme.colorScheme
        val mono = MiuixTheme.textStyles.footnote1.mono()
        val numberStyle = remember(mono) { mono.copy(fontFeatureSettings = "tnum") }
        val direction = LocalLayoutDirection.current
        val density = LocalDensity.current
        val measurer = rememberTextMeasurer()
        val charAdvancePx =
            remember(mono, density) {
                measurer
                    .measure("0", style = mono, softWrap = false, maxLines = 1)
                    .size
                    .width
                    .coerceAtLeast(1)
                    .toFloat()
            }
        val charWidthSp =
            remember(charAdvancePx, density) { with(density) { charAdvancePx.toSp() } }
        val gutterDigits = remember(lines.size) { maxOf(lines.size.toString().length, 2) }
        val gutterWidth = remember(gutterDigits) { (gutterDigits * 8 + 18).dp }
        val dividerColor = colors.fill8
        val hScroll = rememberScrollState()
        val noWrapLayout = rememberNoWrapLayout(lines = lines, style = mono, wrapLines = wrapLines)
        val contentPadding =
            PaddingValues(
                top = scope.contentPadding.calculateTopPadding() + 4.dp,
                bottom = scope.contentPadding.calculateBottomPadding() + 20.dp,
            )
        val sideMod =
            Modifier.padding(
                start = scope.contentPadding.calculateStartPadding(direction),
                end = scope.contentPadding.calculateEndPadding(direction),
            )

        BoxWithConstraints(
            modifier =
                Modifier.fillMaxSize()
                    .then(sideMod)
                    .then(
                        if (!wrapLines) {
                            Modifier.zetaHorizontalScrollbar(
                                scrollState = hScroll,
                                bottomInset = scope.contentPadding.calculateBottomPadding() + 4.dp,
                                startInset = gutterWidth,
                            )
                        } else {
                            Modifier
                        },
                    ),
        ) {
            val codeWidthPx =
                with(density) {
                    (maxWidth - gutterWidth - 22.dp).toPx().coerceAtLeast(charAdvancePx)
                }
            val availableCols = (codeWidthPx / charAdvancePx).toInt().coerceAtLeast(1)

            ProvideSelectionScrollViewport(
                scrollable = listState,
                contentPadding = contentPadding,
                onSelectionChange = follow::onSelectionChange,
                modifier = Modifier.fillMaxSize(),
            ) {
                TextSelectionContainer(Modifier.fillMaxSize(), scrollsInternally = true) {
                    LazyColumn(
                        state = listState,
                        modifier =
                            Modifier.fillMaxSize()
                                .miuixPageScroll()
                                .followBottom(follow, listState),
                        contentPadding = contentPadding,
                    ) {
                        if (terminal.truncated) {
                            item(key = "truncated", contentType = "term_notice") {
                                SmallNote(
                                    Strings.fileActivityTruncatedNote(),
                                    Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                                )
                            }
                        }
                        itemsIndexed(
                            lines,
                            key = { idx, _ -> idx },
                            contentType = { _, _ -> "term_line" },
                        ) { index, rawLine ->
                            val clean = remember(rawLine) { displayLine(rawLine, 4_000) }
                            val indented =
                                remember(clean, wrapLines, charWidthSp, availableCols) {
                                    if (wrapLines) {
                                        applyHangingIndent(
                                            AnnotatedString(clean),
                                            charWidthSp,
                                            availableCols,
                                        )
                                    } else {
                                        AnnotatedString(clean)
                                    }
                                }
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(vertical = 1.dp),
                                verticalAlignment = Alignment.Top,
                            ) {
                                DisableSelection {
                                    Text(
                                        text = (index + 1).toString(),
                                        style = numberStyle,
                                        color = colors.onBackgroundVariant,
                                        textAlign = TextAlign.End,
                                        maxLines = 1,
                                        modifier =
                                            Modifier.width(gutterWidth)
                                                .drawBehind {
                                                    val x = size.width - 0.5.dp.toPx()
                                                    drawLine(
                                                        color = dividerColor,
                                                        start = Offset(x, 0f),
                                                        end = Offset(x, size.height),
                                                        strokeWidth = 0.5.dp.toPx(),
                                                    )
                                                }
                                                .padding(end = 8.dp),
                                    )
                                }
                                if (wrapLines) {
                                    SelectableText(
                                        text = indented,
                                        style = mono,
                                        color = colors.onBackground,
                                        softWrap = true,
                                        modifier =
                                            Modifier.weight(1f).padding(start = 10.dp, end = 12.dp),
                                    )
                                } else {
                                    Box(
                                        modifier = Modifier.weight(1f).horizontalScroll(hScroll),
                                    ) {
                                        SelectableText(
                                            text = indented,
                                            style = mono,
                                            color = colors.onBackground,
                                            softWrap = false,
                                            modifier =
                                                Modifier.width(noWrapLayout.width)
                                                    .padding(start = 10.dp, end = 16.dp),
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
}
