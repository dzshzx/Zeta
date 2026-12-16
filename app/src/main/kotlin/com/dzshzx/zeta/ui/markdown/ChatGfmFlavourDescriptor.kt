package com.dzshzx.zeta.ui.markdown

import org.intellij.markdown.IElementType
import org.intellij.markdown.MarkdownTokenTypes
import org.intellij.markdown.flavours.commonmark.CommonMarkMarkerProcessor
import org.intellij.markdown.flavours.gfm.GFMConstraints
import org.intellij.markdown.flavours.gfm.GFMElementTypes
import org.intellij.markdown.flavours.gfm.GFMFlavourDescriptor
import org.intellij.markdown.flavours.gfm.GFMTokenTypes
import org.intellij.markdown.flavours.gfm.StrikeThroughDelimiterParser
import org.intellij.markdown.flavours.gfm.alert.GitHubAlertMarkerProvider
import org.intellij.markdown.flavours.gfm.lexer._GFMLexer
import org.intellij.markdown.flavours.gfm.table.GitHubTableMarkerProvider
import org.intellij.markdown.lexer.GeneratedLexer
import org.intellij.markdown.lexer.MarkdownLexer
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

    override fun createInlinesLexer(): MarkdownLexer = MarkdownLexer(ChatGfmLexer())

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

internal fun Char.isAsciiWord(): Boolean =
    this in 'a'..'z' || this in 'A'..'Z' || this in '0'..'9' || this == '_'

/**
 * 包装 intellij-markdown 的 [_GFMLexer]，修正 GFM 自动链接在中英文混排和行内代码里吞字的问题： `_GFMLexer` 按“非空白即延续”扫到下一个空格，导致
 * `` **`https://a.b/`**（说明） `` 把反引号、`**` 和整段中文都吃进 `GFM_AUTOLINK`，既破坏了行内代码和加粗，也把整句标成链接。这里按 GFM
 * 规则与桌面端 `mygo/ui/markdown/parser/autolink.go` 一致地截断网址边界，并把多余字符 `yypushback` 交回词法器继续切分。
 */
private class ChatGfmLexer(private val delegate: _GFMLexer = _GFMLexer()) :
    GeneratedLexer by delegate {
    private var buffer: CharSequence = ""

    override fun reset(buffer: CharSequence, start: Int, end: Int, initialState: Int) {
        this.buffer = buffer
        delegate.reset(buffer, start, end, initialState)
    }

    override fun advance(): IElementType? {
        val type = delegate.advance() ?: return null
        if (type != GFMTokenTypes.GFM_AUTOLINK) return type
        val start = delegate.tokenStart
        val end = delegate.tokenEnd
        val trimmed = trimGfmAutolinkEnd(buffer, start, end)
        if (trimmed > start && trimmed < end) {
            delegate.yypushback(end - trimmed)
        }
        return if (trimmed <= start || !hasAutolinkHost(buffer, start, trimmed)) {
            MarkdownTokenTypes.TEXT
        } else {
            type
        }
    }
}

internal fun trimGfmAutolinkEnd(text: CharSequence, start: Int, end: Int): Int {
    val rawEnd = scanAutolinkEnd(text, start, end)
    return trimAutolinkTrailing(text, start, rawEnd)
}

private fun scanAutolinkEnd(text: CharSequence, start: Int, end: Int): Int {
    var i = start
    var openBrackets = 0
    while (i < end) {
        val c = text[i]
        val cp =
            if (c.isHighSurrogate() && i + 1 < end && text[i + 1].isLowSurrogate()) {
                Character.toCodePoint(c, text[i + 1])
            } else {
                c.code
            }
        if (cp < 0x80) {
            when (c) {
                ' ',
                '\t',
                '\n',
                '\r',
                '\u000C',
                '\u000B',
                '<',
                '>',
                '`',
                '"' -> return i
                '[' -> openBrackets++
                ']' -> {
                    if (openBrackets <= 0) return i
                    openBrackets--
                }
            }
            i++
        } else {
            if (endsAutolink(cp)) return i
            i += Character.charCount(cp)
        }
    }
    return end
}

/** 非 ASCII 空白与标点（保留破折号与连接符，兼容维基百科等路径）截断自动链接，与桌面端一致。 */
private fun endsAutolink(cp: Int): Boolean {
    if (Character.isWhitespace(cp) || Character.isSpaceChar(cp)) return true
    return when (Character.getType(cp)) {
        Character.START_PUNCTUATION.toInt(),
        Character.END_PUNCTUATION.toInt(),
        Character.INITIAL_QUOTE_PUNCTUATION.toInt(),
        Character.FINAL_QUOTE_PUNCTUATION.toInt(),
        Character.OTHER_PUNCTUATION.toInt() -> true
        else -> false
    }
}

/** 去掉末尾标点、未配对的 `)` 以及形如 `&amp;`、`&sup2;`、`&#123;` 的实体尾巴（同 GFM 6.5 与桌面端 `autolinkDelim`）。 */
private fun trimAutolinkTrailing(text: CharSequence, start: Int, rawEnd: Int): Int {
    var openParen = 0
    var closeParen = 0
    for (i in start until rawEnd) {
        when (text[i]) {
            '(' -> openParen++
            ')' -> closeParen++
        }
    }
    var end = rawEnd
    while (end > start) {
        when (text[end - 1]) {
            ')' -> {
                if (closeParen <= openParen) return end
                closeParen--
                end--
            }
            '?',
            '!',
            '.',
            ',',
            ':',
            '*',
            '_',
            '~',
            '\'',
            '"' -> end--
            ';' -> {
                var k = end - 2
                while (k > start && text[k].isAsciiAlphaNum()) k--
                if (k > start && text[k] == '#') k--
                val bodyStart = if (k + 1 < end - 1 && text[k + 1] == '#') k + 2 else k + 1
                end = if (bodyStart < end - 1 && text[k] == '&') k else end - 1
            }
            else -> return end
        }
    }
    return end
}

private fun hasAutolinkHost(text: CharSequence, start: Int, end: Int): Boolean {
    var sep = -1
    var i = start
    while (i + 2 < end) {
        val c = text[i]
        if (c == ':' && text[i + 1] == '/' && text[i + 2] == '/') {
            sep = i
            break
        }
        if (!c.isAsciiLetter()) break
        i++
    }
    if (sep > start) {
        val hostStart = sep + 3
        val hostEnd = findHostEnd(text, hostStart, end)
        return isValidAutolinkDomain(text, hostStart, hostEnd, requireDot = false)
    }
    if (end - start > 4 && text.regionMatches(start, "www.", 0, 4, ignoreCase = true)) {
        val hostEnd = findHostEnd(text, start, end)
        return isValidAutolinkDomain(text, start + 4, hostEnd, requireDot = true)
    }
    return false
}

private fun findHostEnd(text: CharSequence, start: Int, end: Int): Int {
    var i = start
    while (i < end) {
        when (text[i]) {
            '/',
            '?',
            '#',
            ':' -> return i
        }
        i++
    }
    return end
}

/** 校验自动链接的主机名（参考 GFM 6.5 与桌面端 `checkDomain`）：非空、无空标签或非法字符、末尾两段不含 `_`。 */
private fun isValidAutolinkDomain(
    text: CharSequence,
    start: Int,
    end: Int,
    requireDot: Boolean,
): Boolean {
    if (end <= start) return false
    var dots = 0
    var labelLen = 0
    var prevUnderscores = 0
    var currUnderscores = 0
    var i = start
    while (i < end) {
        val c = text[i]
        val cp =
            if (c.isHighSurrogate() && i + 1 < end && text[i + 1].isLowSurrogate()) {
                Character.toCodePoint(c, text[i + 1])
            } else {
                c.code
            }
        when {
            cp == '.'.code -> {
                if (labelLen == 0) return false
                dots++
                prevUnderscores = currUnderscores
                currUnderscores = 0
                labelLen = 0
            }
            cp == '_'.code -> {
                currUnderscores++
                labelLen++
            }
            cp == '-'.code -> {
                if (labelLen == 0) return false
                labelLen++
            }
            cp < 0x80 -> {
                if (!c.isAsciiAlphaNum()) return false
                labelLen++
            }
            else -> {
                if (Character.isWhitespace(cp) || Character.isSpaceChar(cp) || endsAutolink(cp)) {
                    return false
                }
                labelLen++
            }
        }
        i += Character.charCount(cp)
    }
    if (labelLen == 0) return false
    if (requireDot && dots == 0) return false
    if ((prevUnderscores > 0 || currUnderscores > 0) && dots <= 10) return false
    return true
}

private fun Char.isAsciiLetter(): Boolean = this in 'a'..'z' || this in 'A'..'Z'

private fun Char.isAsciiAlphaNum(): Boolean = isAsciiLetter() || this in '0'..'9'
