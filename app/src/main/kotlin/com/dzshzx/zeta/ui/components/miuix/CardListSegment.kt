package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyScopeMarker
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import top.yukonga.miuix.kmp.basic.CardDefaults
import top.yukonga.miuix.kmp.basic.SmallTitle
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 一张卡片里的一行，卡片跨好几个列表项：几百行的长列表（运行日志、日志全文）逐行放进 LazyColumn 时用， [PreferenceGroup]
 * 要一次组合整组，放不了这么多。[index]、[count] 定这一行在卡片里的位置：头一行画上面两个圆角，末一行画下面两个圆角并和下一张卡片隔 12dp；和 [PreferenceGroup]
 * 一样行间不画分隔线。卡片下面紧跟说明文字（[FooterHint]）时传 [footerBelow]，末一行改留 8dp（同 [PreferenceGroup]）。
 */
@Composable
fun CardListSegment(
    index: Int,
    count: Int,
    modifier: Modifier = Modifier,
    footerBelow: Boolean = false,
    content: @Composable ColumnScope.() -> Unit,
) {
    val last = index == count - 1
    val bottomPadding =
        when {
            !last -> 0.dp
            footerBelow -> CardFooterGap
            else -> CardGroupBottomGap
        }
    Column(
        modifier
            .fillMaxWidth()
            .padding(horizontal = CardGroupHorizontalPadding)
            .padding(bottom = bottomPadding)
            .then(segmentSurface(first = index == 0, last = last)),
        content = content,
    )
}

/** [cardListGroup] 花括号里的写法：可混排单行 [item] 与数据段 [items]，容器自动算出总行数、头尾圆角与底部 [FooterHint] 间距。 */
@LazyScopeMarker
interface CardListGroupScope {
    fun item(
        key: Any,
        contentType: Any? = "card_item",
        content: @Composable ColumnScope.() -> Unit,
    )

    fun <T> items(
        items: List<T>,
        key: (index: Int, item: T) -> Any,
        contentType: (index: Int, item: T) -> Any? = { _, _ -> "card_row" },
        itemContent: @Composable ColumnScope.(index: Int, item: T) -> Unit,
    )
}

private class CardListGroupScopeImpl(private val groupKey: String) : CardListGroupScope {
    private var count = 0
    val isEmpty: Boolean
        get() = count == 0

    private val emitters =
        mutableListOf<LazyListScope.(offset: Int, total: Int, footerBelow: Boolean) -> Int>()

    override fun item(
        key: Any,
        contentType: Any?,
        content: @Composable ColumnScope.() -> Unit,
    ) {
        val itemKey = "$groupKey:item:$key"
        count += 1
        emitters += { offset, total, footerBelow ->
            item(key = itemKey, contentType = contentType) {
                CardListSegment(offset, total, footerBelow = footerBelow, content = content)
            }
            offset + 1
        }
    }

    override fun <T> items(
        items: List<T>,
        key: (index: Int, item: T) -> Any,
        contentType: (index: Int, item: T) -> Any?,
        itemContent: @Composable ColumnScope.(index: Int, item: T) -> Unit,
    ) {
        if (items.isEmpty()) return
        val prefix = "$groupKey:items:"
        count += items.size
        emitters += { offset, total, footerBelow ->
            itemsIndexed(
                items,
                key = { index, item -> "$prefix${key(index, item)}" },
                contentType = contentType,
            ) { index, item ->
                CardListSegment(offset + index, total, footerBelow = footerBelow) {
                    itemContent(index, item)
                }
            }
            offset + items.size
        }
    }

    fun emitTo(scope: LazyListScope, footerBelow: Boolean) {
        var offset = 0
        for (emit in emitters) offset = scope.emit(offset, count, footerBelow)
    }
}

/**
 * 跨多个 LazyColumn 条目的圆角卡片分组：可选分类标题 [title]、任意混排的单行与列表段，以及紧接卡片的底注 [footer]。 容器自动以 [key]
 * 隔离组内键空间、汇总总行数并给头尾行画圆角、自动给有底注的末行留 [CardFooterGap]（8dp），调用方不再手算 `offset`、`count` 与
 * `footerBelow`；组内无任何行时不渲染孤立的标题或底注。
 */
fun LazyListScope.cardListGroup(
    key: String,
    title: String? = null,
    footer: String? = null,
    footerModifier: Modifier = Modifier,
    content: CardListGroupScope.() -> Unit,
) {
    val scope = CardListGroupScopeImpl(key).apply(content)
    if (scope.isEmpty) return
    if (title != null) {
        item(key = "$key:title", contentType = "card_title") {
            SmallTitle(text = title, modifier = Modifier.semantics { heading() })
        }
    }
    scope.emitTo(this, footerBelow = footer != null)
    if (footer != null) {
        item(key = "$key:footer", contentType = "card_footer") {
            FooterHint(summary = footer, modifier = footerModifier)
        }
    }
}

private val TopSquircleShape: Shape =
    SquircleOutlineShape(CardDefaults.CornerRadius, CardDefaults.CornerRadius, 0.dp, 0.dp)
private val BottomSquircleShape: Shape =
    SquircleOutlineShape(0.dp, 0.dp, CardDefaults.CornerRadius, CardDefaults.CornerRadius)
private val SingleSquircleShape: Shape = SquircleOutlineShape(CardDefaults.CornerRadius)

private val TopRoundedShape: Shape =
    RoundedCornerShape(topStart = CardDefaults.CornerRadius, topEnd = CardDefaults.CornerRadius)
private val BottomRoundedShape: Shape =
    RoundedCornerShape(
        bottomEnd = CardDefaults.CornerRadius,
        bottomStart = CardDefaults.CornerRadius,
    )
private val SingleRoundedShape: Shape = RoundedCornerShape(CardDefaults.CornerRadius)

@Composable
private fun segmentSurface(first: Boolean, last: Boolean): Modifier {
    val color = MiuixTheme.colorScheme.surfaceContainer
    if (!first && !last) return Modifier.background(color)
    val squircle = LocalSquircleEnabled.current
    val shape =
        when {
            first && last -> if (squircle) SingleSquircleShape else SingleRoundedShape
            first -> if (squircle) TopSquircleShape else TopRoundedShape
            else -> if (squircle) BottomSquircleShape else BottomRoundedShape
        }
    return Modifier.clip(shape).background(color)
}
