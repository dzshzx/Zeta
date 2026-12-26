package com.dzshzx.zeta.ui.markdown

import androidx.compose.runtime.Immutable
import androidx.compose.ui.text.AnnotatedString

/**
 * 解析好的一段 Markdown：顶层块按原文顺序排列。块对象不可变，同一个解析会话里没变的块复用同一个对象，Compose 据此跳过它们。
 *
 * 每个块都带 [MarkdownBlock.start]：块在消息原文里的起始字符偏移。它是块的身份（逐字显现的进度、懒加载列表的键），同一文档里按画出的顺序递增，查找据此排先后。
 */
@Immutable class MarkdownDocument internal constructor(val blocks: List<MarkdownBlock>)

sealed interface MarkdownBlock {
    /** 块在原文里的起始偏移。 */
    val start: Int
}

sealed interface MarkdownTextBlock : MarkdownBlock {
    val text: AnnotatedString

    /** 段落里的行内公式，按出现顺序；排版失败的公式不在这里，按原文显示。 */
    val maths: List<InlineMath>
}

/**
 * 段落里的一个行内公式：占 [MarkdownTextBlock.text] 的 `[start, end)`，那段文字是公式原文（复制、朗读、查找用）， 并且以
 * `appendInlineContent(id, 原文)` 写入，画的时候整段换成 [id] 对应的占位内容（排好的公式）。
 */
@Immutable
class InlineMath
internal constructor(
    /** 这段文字的行内内容键，同一个文字块里各不相同。 */
    val id: String,
    val start: Int,
    val end: Int,
    val latex: String,
    internal val layout: MathLayout,
    internal val padStart: Boolean,
    internal val padEnd: Boolean,
)

@Immutable
class MarkdownParagraph
internal constructor(
    override val start: Int,
    override val text: AnnotatedString,
    override val maths: List<InlineMath>,
) : MarkdownTextBlock

@Immutable
class MarkdownHeading
internal constructor(
    override val start: Int,
    val level: Int,
    override val text: AnnotatedString,
    override val maths: List<InlineMath>,
) : MarkdownTextBlock

@Immutable
class MarkdownCodeBlock
internal constructor(
    override val start: Int,
    val language: String?,
    val code: String,
    val closed: Boolean = true,
    /** 内容就是 [code]，已闭合且认得语言时带语法高亮。 */
    override val text: AnnotatedString = AnnotatedString(code),
) : MarkdownTextBlock {
    override val maths: List<InlineMath>
        get() = emptyList()
}

@Immutable
class MarkdownTableCell
internal constructor(
    override val start: Int,
    override val text: AnnotatedString,
    override val maths: List<InlineMath>,
) : MarkdownTextBlock

@Immutable
class MarkdownQuote internal constructor(override val start: Int, val blocks: List<MarkdownBlock>) :
    MarkdownBlock

enum class MarkdownAlertKind {
    Note,
    Tip,
    Important,
    Warning,
    Caution,
}

@Immutable
class MarkdownAlert
internal constructor(
    override val start: Int,
    val kind: MarkdownAlertKind,
    val blocks: List<MarkdownBlock>,
) : MarkdownBlock

@Immutable
class MarkdownList
internal constructor(
    override val start: Int,
    val ordered: Boolean,
    /** 松散列表：项之间或项内部的块之间有空行。 */
    val loose: Boolean,
    val items: List<MarkdownListItem>,
) : MarkdownBlock {
    /** 列表中是否存在任务复选框项（构造期一次预计算，避免 UI 线程按项 O(N²) 扫描）。 */
    internal val hasTaskItem: Boolean = items.any { it.checked != null }

    /** 有序列表最大序号十进制位数（构造期一次预计算，供序号槽宽 O(1) 复用）。 */
    internal val maxNumberDigits: Int =
        if (ordered) {
            (items.maxOfOrNull { it.number } ?: 1).coerceAtLeast(1).toString().length
        } else {
            1
        }
}

/** 列表的一项。[number] 只对有序列表有意义；[checked] 为 null 时不是任务项。 */
@Immutable
class MarkdownListItem
internal constructor(
    val start: Int,
    val number: Int,
    val checked: Boolean?,
    val blocks: List<MarkdownBlock>,
)

enum class MarkdownColumnAlign {
    Start,
    Center,
    End,
}

@Immutable
class MarkdownTable
internal constructor(
    override val start: Int,
    val alignments: List<MarkdownColumnAlign>,
    val header: List<MarkdownTableCell>,
    /** 每一行都和表头一样多列：多的丢掉，少的补空单元格。 */
    val rows: List<List<MarkdownTableCell>>,
) : MarkdownBlock

/** 独立的块级公式。[layout] 为 null 表示排版失败，按 [source]（原文，含原定界符）显示。 */
@Immutable
class MarkdownMath
internal constructor(
    override val start: Int,
    val latex: String,
    val source: String,
    internal val layout: MathLayout?,
) : MarkdownBlock

@Immutable class MarkdownRule internal constructor(override val start: Int) : MarkdownBlock

/** Markdown 内的 `carousel` 四反引号轮播块：每页是一组普通 Markdown 块（支持嵌套代码块与图片）。 */
@Immutable
class MarkdownCarousel
internal constructor(
    override val start: Int,
    val slides: List<List<MarkdownBlock>>,
) : MarkdownBlock

/** 独立段落中的本地/产物图片（产物文档与轮播页直接渲染光栅图与 SVG）。 */
@Immutable
class MarkdownImageBlock
internal constructor(
    override val start: Int,
    val path: String,
    val alt: String = "",
) : MarkdownBlock

/** 聊天流中指向本地音视频的 `![说明](路径)` 拆出的紧凑媒体卡片。 */
@Immutable
class MarkdownMediaBlock
internal constructor(
    override val start: Int,
    val path: String,
    val caption: String = "",
    val isVideo: Boolean = false,
) : MarkdownBlock

/** 交互式小网页嵌入卡片（来自 `<agent-embed ...>` 或 Codex `visualize` 标记）。 */
@Immutable
class MarkdownEmbedBlock
internal constructor(
    override val start: Int,
    val path: String,
    val title: String = "",
) : MarkdownBlock
