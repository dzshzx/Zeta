package com.dzshzx.zeta.ui.markdown

import org.intellij.markdown.MarkdownTokenTypes
import org.intellij.markdown.flavours.commonmark.CommonMarkMarkerProcessor
import org.intellij.markdown.flavours.gfm.GFMConstraints
import org.intellij.markdown.flavours.gfm.GFMElementTypes
import org.intellij.markdown.flavours.gfm.GFMFlavourDescriptor
import org.intellij.markdown.flavours.gfm.GFMTokenTypes
import org.intellij.markdown.flavours.gfm.StrikeThroughDelimiterParser
import org.intellij.markdown.flavours.gfm.alert.GitHubAlertMarkerProvider
import org.intellij.markdown.flavours.gfm.table.GitHubTableMarkerProvider
import org.intellij.markdown.parser.LookaheadText
import org.intellij.markdown.parser.MarkerProcessor
import org.intellij.markdown.parser.MarkerProcessorFactory
import org.intellij.markdown.parser.ProductionHolder
import org.intellij.markdown.parser.constraints.MarkdownConstraints
import org.intellij.markdown.parser.constraints.eatItselfFromString
import org.intellij.markdown.parser.constraints.extendsPrev
import org.intellij.markdown.parser.constraints.getCharsEaten
import org.intellij.markdown.parser.markerblocks.MarkerBlock
import org.intellij.markdown.parser.markerblocks.MarkerBlockImpl
import org.intellij.markdown.parser.markerblocks.MarkerBlockProvider
import org.intellij.markdown.parser.sequentialparsers.EmphasisLikeParser
import org.intellij.markdown.parser.sequentialparsers.RangesListBuilder
import org.intellij.markdown.parser.sequentialparsers.SequentialParser
import org.intellij.markdown.parser.sequentialparsers.SequentialParserManager
import org.intellij.markdown.parser.sequentialparsers.TokensCache
import org.intellij.markdown.parser.sequentialparsers.impl.AutolinkParser
import org.intellij.markdown.parser.sequentialparsers.impl.BacktickParser
import org.intellij.markdown.parser.sequentialparsers.impl.EmphStrongDelimiterParser
import org.intellij.markdown.parser.sequentialparsers.impl.ImageParser
import org.intellij.markdown.parser.sequentialparsers.impl.InlineLinkParser
import org.intellij.markdown.parser.sequentialparsers.impl.LinkParserUtil
import org.intellij.markdown.parser.sequentialparsers.impl.ReferenceLinkParser

/**
 * 聊天用的 GFM：在 intellij-markdown 的 GFM（表格、提示块、任务列表、删除线、自动链接）之上认块级公式和行内公式。
 *
 * 用法：先用 [TexMathDelimiters.normalize] 把原文里的 `\(`、`\[` 换成 `$$`，再用本类解析换好的文本；[originalSource] 是换之前的原文，
 * 用来分辨某个 `$$` 原本是不是 `\(`（那是行内公式，不能升成块级公式）。
 *
 * 产出的语法树：块级公式是与段落同级的 [GFMElementTypes.BLOCK_MATH]；段落里的 `$…$` 是 [GFMElementTypes.INLINE_MATH]， 段落里的
 * `$$…$$` 是 [GFMElementTypes.BLOCK_MATH]，两者首尾子节点都是 [GFMTokenTypes.DOLLAR]。`==高亮==` 不认。
 */
class ChatGfmFlavourDescriptor(originalSource: String) : GFMFlavourDescriptor() {
    private val original = originalSource

    override val markerProcessorFactory: MarkerProcessorFactory =
        object : MarkerProcessorFactory {
            override fun createMarkerProcessor(productionHolder: ProductionHolder) =
                ChatMarkerProcessor(productionHolder, original)
        }

    override val sequentialParserManager: SequentialParserManager =
        object : SequentialParserManager() {
            override fun getParserSequence(): List<SequentialParser> =
                listOf(
                    AutolinkParser(listOf(MarkdownTokenTypes.AUTOLINK, GFMTokenTypes.GFM_AUTOLINK)),
                    BacktickParser(),
                    ChatMathParser(),
                    ImageParser(),
                    InlineLinkParser(),
                    ReferenceLinkParser(),
                    EmphasisLikeParser(EmphStrongDelimiterParser(), StrikeThroughDelimiterParser()),
                )
        }
}

/**
 * GFM 的块解析（提示块、表格、任务列表勾选框）加上块级公式。intellij-markdown 的 GFM 块处理器不能继承，这里在 CommonMark 处理器上 按同样的方式装配 GFM
 * 的块提供者，并把列表项开头的 `[ ]`、`[x]` 记成 [GFMTokenTypes.CHECK_BOX]。
 */
private class ChatMarkerProcessor(holder: ProductionHolder, original: String) :
    CommonMarkMarkerProcessor(holder, GFMConstraints.BASE) {
    private val providers =
        listOf(BlockMathProvider(original), GitHubAlertMarkerProvider()) +
            super.getMarkerBlockProviders() +
            GitHubTableMarkerProvider()

    override fun getMarkerBlockProviders(): List<MarkerBlockProvider<StateInfo>> = providers

    override fun populateConstraintsTokens(
        pos: LookaheadText.Position,
        constraints: MarkdownConstraints,
        productionHolder: ProductionHolder,
    ) {
        val line = pos.currentLine
        val bracket =
            if (constraints is GFMConstraints && constraints.hasCheckbox()) {
                line.indexOf('[', maxOf(pos.offsetInCurrentLine, 0))
            } else {
                -1
            }
        if (bracket < 0) {
            super.populateConstraintsTokens(pos, constraints, productionHolder)
            return
        }
        val type =
            when (constraints.types.lastOrNull()) {
                '>' -> MarkdownTokenTypes.BLOCK_QUOTE
                '.',
                ')' -> MarkdownTokenTypes.LIST_NUMBER
                else -> MarkdownTokenTypes.LIST_BULLET
            }
        val lineStart = pos.offset - pos.offsetInCurrentLine
        val middle = lineStart + bracket
        val end = minOf(lineStart + constraints.getCharsEaten(line), pos.nextLineOrEofOffset)
        productionHolder.addProduction(
            listOf(
                SequentialParser.Node(pos.offset..middle, type),
                SequentialParser.Node(middle..end, GFMTokenTypes.CHECK_BOX),
            ),
        )
    }
}

/** 一个确认能闭合的块级公式：开、关定界符的位置，以及它覆盖到哪一行的行尾。 */
private class BlockMathPlan(
    val open: Int,
    val pieces: List<IntRange>,
    val close: Int,
    val end: Int,
)

/**
 * 块级公式 `$$`：容器里的行首、最多 3 个空格缩进、恰好两个 `$`。要先往下看到闭合才认（没闭合的几行按普通 Markdown 解析）， 途中遇到代码围栏行、中间夹着 `$$`
 * 的行或离开当前容器都不认。
 */
private class BlockMathProvider(private val original: String) :
    MarkerBlockProvider<MarkerProcessor.StateInfo> {
    private var cachedOffset = Int.MIN_VALUE
    private var cachedConstraints: MarkdownConstraints? = null
    private var cachedPlan: BlockMathPlan? = null

    override fun createMarkerBlocks(
        pos: LookaheadText.Position,
        productionHolder: ProductionHolder,
        stateInfo: MarkerProcessor.StateInfo,
    ): List<MarkerBlock> {
        val plan = plan(pos, stateInfo.currentConstraints) ?: return emptyList()
        val nodes = ArrayList<SequentialParser.Node>()
        nodes += SequentialParser.Node(plan.open..plan.open + 2, GFMTokenTypes.DOLLAR)
        for (piece in plan.pieces) {
            if (piece.last > piece.first)
                nodes += SequentialParser.Node(piece, MarkdownTokenTypes.TEXT)
        }
        nodes += SequentialParser.Node(plan.close..plan.close + 2, GFMTokenTypes.DOLLAR)
        productionHolder.addProduction(nodes)
        return listOf(
            BlockMathMarkerBlock(stateInfo.currentConstraints, productionHolder, plan.end),
        )
    }

    override fun interruptsParagraph(
        pos: LookaheadText.Position,
        constraints: MarkdownConstraints,
    ): Boolean = plan(pos, constraints) != null

    private fun plan(
        pos: LookaheadText.Position,
        constraints: MarkdownConstraints,
    ): BlockMathPlan? {
        if (pos.offset == cachedOffset && constraints == cachedConstraints) return cachedPlan
        val computed = computePlan(pos, constraints)
        cachedOffset = pos.offset
        cachedConstraints = constraints
        cachedPlan = computed
        return computed
    }

    private fun computePlan(
        pos: LookaheadText.Position,
        constraints: MarkdownConstraints,
    ): BlockMathPlan? {
        if (!MarkerBlockProvider.isStartOfLineWithConstraints(pos, constraints)) return null
        val line = pos.currentLineFromPosition
        val lead = MarkerBlockProvider.passSmallIndent(line)
        if (!isOpener(line, lead)) return null
        val open = pos.offset + lead
        if (original.startsWith("\\(", open)) return null
        val restStart = open + 2
        val rest = line.subSequence(lead + 2, line.length)
        val closeAt = closingDollars(rest)
        if (closeAt != null) {
            if (closeAt < 0) return null
            val piece = restStart..restStart + closeAt
            if (rest.subSequence(0, closeAt).isBlank()) return null
            return BlockMathPlan(open, listOf(piece), restStart + closeAt, pos.nextLineOrEofOffset)
        }
        if (findUnescapedDollars(rest) >= 0) return null
        return planLines(
            pos,
            constraints,
            open,
            restStart..pos.nextLineOrEofOffset,
            rest.isNotBlank(),
        )
    }

    private fun planLines(
        pos: LookaheadText.Position,
        constraints: MarkdownConstraints,
        open: Int,
        first: IntRange,
        firstFilled: Boolean,
    ): BlockMathPlan? {
        val pieces = arrayListOf(first)
        var filled = firstFilled
        var linePos = pos.nextLinePosition()
        while (linePos != null) {
            val (start, content) = lineContent(linePos, constraints) ?: return null
            val closeAt = closingDollars(content)
            if (closeAt != null) {
                if (closeAt < 0) return null
                pieces += start..start + closeAt
                filled = filled || content.substring(0, closeAt).isNotBlank()
                return if (filled) {
                    BlockMathPlan(open, pieces, start + closeAt, linePos.nextLineOrEofOffset)
                } else {
                    null
                }
            }
            if (findUnescapedDollars(content) >= 0) return null
            pieces += start..linePos.nextLineOrEofOffset
            filled = filled || content.isNotBlank()
            linePos = linePos.nextLinePosition()
        }
        return null
    }

    /** 公式里的下一行去掉容器前缀后的（起始偏移，内容）；离开了当前容器或是代码围栏行时 null。 */
    private fun lineContent(
        linePos: LookaheadText.Position,
        constraints: MarkdownConstraints,
    ): Pair<Int, String>? {
        val next = constraints.applyToNextLine(linePos)
        if (!next.extendsPrev(constraints)) return null
        val content = next.eatItselfFromString(linePos.currentLine).toString()
        if (TexMathDelimiters.fenceAfterLine(null, content) != null) return null
        return linePos.offset + 1 + next.getCharsEaten(linePos.currentLine) to content
    }

    private fun isOpener(line: CharSequence, lead: Int): Boolean =
        line.length >= lead + 2 &&
            line[lead] == '$' &&
            line[lead + 1] == '$' &&
            line.getOrNull(lead + 2) != '$'
}

/**
 * 这一行（[from]..[to] 区间）是不是以闭合的 `$$` 结尾：不是时 null；以 `$$` 结尾但条件不满足（前面紧挨 `$`、被转义、中间夹着 `$$`）时 -1；满足时返回结尾
 * `$$` 在 [text] 里的位置。
 */
internal fun closingDollars(text: CharSequence, from: Int = 0, to: Int = text.length): Int? {
    var end = to
    while (end > from && text[end - 1].let { it == ' ' || it == '\t' || it == '\r' }) end--
    if (end - from < 2 || text[end - 1] != '$' || text[end - 2] != '$') return null
    val at = end - 2
    if (at > from && text[at - 1] == '$') return -1
    if (backslashesBefore(text, from, at) % 2 == 1) return -1
    if (findUnescapedDollars(text, from, at) >= 0) return -1
    return at
}

/** 在 [text] 的 `[from, to)` 里找第一处未转义的 `$$`，没有时返回 -1。 */
internal fun findUnescapedDollars(text: CharSequence, from: Int = 0, to: Int = text.length): Int {
    var i = from
    while (i < to - 1) {
        when {
            text[i] == '\\' -> i += 2
            text[i] == '$' && text[i + 1] == '$' -> return i
            else -> i++
        }
    }
    return -1
}

private fun backslashesBefore(text: CharSequence, from: Int, at: Int): Int {
    var n = 0
    while (at - n - 1 >= from && text[at - n - 1] == '\\') n++
    return n
}

/** 块级公式本身：不解析里面的行，到预先算好的闭合行行尾结束。 */
private class BlockMathMarkerBlock(
    constraints: MarkdownConstraints,
    holder: ProductionHolder,
    private val end: Int,
) : MarkerBlockImpl(constraints, holder.mark()) {
    override fun allowsSubBlocks(): Boolean = false

    override fun isInterestingOffset(pos: LookaheadText.Position): Boolean = true

    override fun calcNextInterestingOffset(pos: LookaheadText.Position): Int =
        pos.nextLineOrEofOffset

    override fun getDefaultAction(): MarkerBlock.ClosingAction = MarkerBlock.ClosingAction.DONE

    override fun doProcessToken(
        pos: LookaheadText.Position,
        currentConstraints: MarkdownConstraints,
    ): MarkerBlock.ProcessingResult =
        if (pos.offset >= end) MarkerBlock.ProcessingResult.DEFAULT
        else MarkerBlock.ProcessingResult.CANCEL

    override fun getDefaultNodeType() = GFMElementTypes.BLOCK_MATH
}

/**
 * 行内公式：在行内代码、自动链接之后、链接和强调之前认；链接文字和链接目标里的 `$` 不算。从左到右给开头找结尾：
 * - `$$` 开头的结尾是后面第一个 `$$`（跳过单个 `$`），中间不能全是空白；
 * - `$` 开头要求后面紧跟非空白、前面不是 ASCII 字母数字、`_`、`$`；结尾只能是紧接着的下一个美元记号，且它是单个 `$`、前面不是空白、后面不是 ASCII
 *   字母数字、`_`、`$`。下一个记号当不了结尾时这个 `$` 只是货币符号。
 */
private class ChatMathParser : SequentialParser {
    override fun parse(
        tokens: TokensCache,
        rangesToGlue: List<IntRange>,
    ): SequentialParser.ParsingResult {
        val result = SequentialParser.ParsingResultBuilder()
        if (!hasAtLeastTwoDollars(tokens, rangesToGlue)) {
            return result.withFurtherProcessing(rangesToGlue)
        }
        val all = collectTokens(tokens, rangesToGlue)
        val links = linkRanges(tokens, rangesToGlue)
        val dollars = all.filter {
            it.type == GFMTokenTypes.DOLLAR && links.none { r -> it.index in r }
        }
        val consumed = consumeMathPairs(tokens.originalText, dollars, result)
        val delegate = RangesListBuilder()
        for (token in all) if (token.index !in consumed) delegate.put(token.index)
        return result.withFurtherProcessing(delegate.get())
    }

    private fun hasAtLeastTwoDollars(tokens: TokensCache, rangesToGlue: List<IntRange>): Boolean {
        var seen = 0
        var probe: TokensCache.Iterator = tokens.RangesListIterator(rangesToGlue)
        while (probe.type != null) {
            if (probe.type == GFMTokenTypes.DOLLAR && ++seen >= 2) return true
            probe = probe.advance()
        }
        return false
    }

    private fun collectTokens(
        tokens: TokensCache,
        rangesToGlue: List<IntRange>,
    ): List<TokensCache.Iterator> {
        val all = ArrayList<TokensCache.Iterator>()
        var iterator: TokensCache.Iterator = tokens.RangesListIterator(rangesToGlue)
        while (iterator.type != null) {
            all += iterator
            iterator = iterator.advance()
        }
        return all
    }

    private fun consumeMathPairs(
        text: CharSequence,
        dollars: List<TokensCache.Iterator>,
        result: SequentialParser.ParsingResultBuilder,
    ): Set<Int> {
        val consumed = HashSet<Int>()
        var d = 0
        while (d < dollars.size) {
            val close = closerFor(text, dollars, d)
            if (close < 0) {
                d++
                continue
            }
            val open = dollars[d]
            val end = dollars[close]
            val type =
                if (open.length == 2) GFMElementTypes.BLOCK_MATH else GFMElementTypes.INLINE_MATH
            result.withNode(SequentialParser.Node(open.index..end.index + 1, type))
            for (k in open.index..end.index) consumed += k
            d = close + 1
        }
        return consumed
    }

    /** 第 [d] 个美元记号配上的结尾在 [dollars] 里的下标，配不上时 -1。 */
    private fun closerFor(text: CharSequence, dollars: List<TokensCache.Iterator>, d: Int): Int {
        val open = dollars[d]
        when (open.length) {
            2 -> {
                val close =
                    (d + 1 until dollars.size).firstOrNull { dollars[it].length == 2 } ?: return -1
                return if (filled(text, open, dollars[close])) close else -1
            }
            1 -> {
                if (!canOpen(text, open) || d + 1 >= dollars.size) return -1
                val close = dollars[d + 1]
                return if (canClose(text, close) && filled(text, open, close)) d + 1 else -1
            }
            else -> return -1
        }
    }

    private fun filled(
        text: CharSequence,
        open: TokensCache.Iterator,
        close: TokensCache.Iterator,
    ) = text.subSequence(open.end, close.start).isNotBlank()

    private fun canOpen(text: CharSequence, token: TokensCache.Iterator): Boolean {
        val next = text.getOrNull(token.end) ?: return false
        if (next.isWhitespace()) return false
        val prev = text.getOrNull(token.start - 1) ?: return true
        return !prev.isAsciiWord() && prev != '$'
    }

    private fun canClose(text: CharSequence, token: TokensCache.Iterator): Boolean {
        if (token.length != 1) return false
        val prev = text.getOrNull(token.start - 1) ?: return false
        if (prev.isWhitespace()) return false
        val next = text.getOrNull(token.end) ?: return true
        return !next.isAsciiWord() && next != '$'
    }

    /** 链接（行内、引用式）占的记号区间：里面的 `$` 不当公式。 */
    private fun linkRanges(tokens: TokensCache, rangesToGlue: List<IntRange>): List<IntRange> {
        val found = ArrayList<IntRange>()
        val scanIndex = LinkParserUtil.ScanIndex(tokens, rangesToGlue)
        var iterator: TokensCache.Iterator = tokens.RangesListIterator(rangesToGlue)
        while (iterator.type != null) {
            if (iterator.type == MarkdownTokenTypes.LBRACKET) {
                val link =
                    InlineLinkParser.parseInlineLink(iterator, scanIndex = scanIndex)
                        ?: ReferenceLinkParser.parseReferenceLink(iterator, scanIndex)
                if (link != null) {
                    found += iterator.index..link.iteratorPosition.index
                    iterator = link.iteratorPosition.advance()
                    continue
                }
            }
            iterator = iterator.advance()
        }
        return found
    }
}

/** ASCII 字母、数字或下划线：贴着它们的 `$` 不开、不关公式。 */
internal fun Char.isAsciiWord(): Boolean =
    this in 'a'..'z' || this in 'A'..'Z' || this in '0'..'9' || this == '_'
