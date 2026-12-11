package com.dzshzx.zeta.ui.components

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.ContentTransform
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.lazy.LazyItemScope
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

/*
 * 分段标签切换内容时的过渡：新内容从所选页签那一侧滑进并淡入，旧内容往反方向滑出并淡出，时长固定（理由同 Fold.kt）。
 * 普通容器用 [TabContent]；懒加载列表的每个页签各用一份列表状态，没法整体做动画，用 [TabSwitchMotion] 只给新页签的行做进场。
 */

private const val TabSwitchMs = 220
private const val TabFadeOutMs = 120

/** 滑动距离占内容宽度的比例的倒数：滑六分之一宽，看得出方向又不晃眼。 */
private const val TabSlideDivisor = 6

/** 往后一个页签切（[forward]）时新内容从右边进，往前切从左边进。 */
private fun tabSwitchTransform(forward: Boolean): ContentTransform {
    val dir = if (forward) 1 else -1
    val enter =
        slideInHorizontally(tween(TabSwitchMs)) { w -> dir * w / TabSlideDivisor } +
            fadeIn(tween(TabSwitchMs))
    val exit =
        slideOutHorizontally(tween(TabSwitchMs)) { w -> -dir * w / TabSlideDivisor } +
            fadeOut(tween(TabFadeOutMs))
    // 不裁剪：卡片的阴影和玻璃描边在高度变化时不被切掉
    return ContentTransform(
        targetContentEnter = enter,
        initialContentExit = exit,
        sizeTransform = SizeTransform(clip = false) { _, _ -> tween(TabSwitchMs) },
    )
}

/** 按 [tab] 显示一页内容，换页签时用 [tabSwitchTransform] 过渡；方向按枚举先后定。 */
@Composable
fun <T : Enum<T>> TabContent(
    tab: T,
    label: String,
    modifier: Modifier = Modifier,
    content: @Composable (T) -> Unit,
) {
    AnimatedContent(
        targetState = tab,
        modifier = modifier,
        transitionSpec = { tabSwitchTransform(targetState.ordinal > initialState.ordinal) },
        label = label,
    ) {
        content(it)
    }
}

/**
 * 懒加载列表里换页签时新页签那些行的进场：在点页签的回调里调 [select]，新页签的行经 [enter] 包一层。 进度只在绘制阶段读，不引起重组；动画放完以后才滚出来的行
 * 直接显示，不会每滚出一行就动一下。
 */
@Stable
class TabSwitchMotion internal constructor(private val scope: CoroutineScope) {
    private var progress by mutableFloatStateOf(1f)
    // 总是和 progress 在同一处一起写，绘制层随 progress 重读，不必做成状态
    private var direction = 1f
    private var job: Job? = null

    /** 点页签的回调里用：[next] 与 [current] 不同时按枚举先后定方向、放进场，再交给 [apply] 换页签。 */
    fun <T : Enum<T>> select(current: T, next: T, apply: (T) -> Unit) {
        if (next == current) return
        switch(forward = next.ordinal > current.ordinal)
        apply(next)
    }

    /** 换页签时调用（在事件回调里，不在组合里）：先把进度置零，同一帧里新页签的行就是透明的，不会先闪一下。 */
    private fun switch(forward: Boolean) {
        direction = if (forward) 1f else -1f
        progress = 0f
        job?.cancel()
        job = scope.launch {
            animate(0f, 1f, animationSpec = tween(TabSwitchMs)) { value, _ -> progress = value }
        }
    }

    internal fun Modifier.applyEnter(): Modifier = graphicsLayer {
        val p = progress
        if (p < 1f) {
            alpha = p
            translationX = (1f - p) * direction * size.width / TabSlideDivisor
        }
    }

    /** 把 [content] 里加的每一行都包上进场效果。 */
    fun enter(base: LazyListScope, content: LazyListScope.() -> Unit) {
        EnterScope(base, this).content()
    }
}

@Composable
fun rememberTabSwitchMotion(): TabSwitchMotion {
    val scope = rememberCoroutineScope()
    return remember { TabSwitchMotion(scope) }
}

/**
 * 转交给外层列表，只是每行外面多套一层带进场效果的 [Column]（一行里有几个节点时懒加载列表本来就竖着排，换成 Column 不变；行内容照旧拿外层的 [LazyItemScope]）。
 * 包进来的行不能用 `Modifier.animateItem()`：它要挂在行的根节点上才交得到列表，隔着这层 Column 会悄悄失效（现在两个看板的行都没用）。
 */
private class EnterScope(private val base: LazyListScope, private val motion: TabSwitchMotion) :
    LazyListScope {
    // 行内容的 lambda 里 LazyItemScope 带 DSL 标记，不能隐式取外层的 motion，先放进局部变量
    override fun item(key: Any?, contentType: Any?, content: @Composable LazyItemScope.() -> Unit) {
        val m = motion
        base.item(key, contentType) {
            val itemScope = this
            TabEnterRow(m) { itemScope.content() }
        }
    }

    override fun items(
        count: Int,
        key: ((index: Int) -> Any)?,
        contentType: (index: Int) -> Any?,
        itemContent: @Composable LazyItemScope.(index: Int) -> Unit,
    ) {
        val m = motion
        base.items(count, key, contentType) { index ->
            val itemScope = this
            TabEnterRow(m) { itemScope.itemContent(index) }
        }
    }

    override fun stickyHeader(
        key: Any?,
        contentType: Any?,
        content: @Composable LazyItemScope.(Int) -> Unit,
    ) {
        val m = motion
        base.stickyHeader(key, contentType) { index ->
            val itemScope = this
            TabEnterRow(m) { itemScope.content(index) }
        }
    }
}

@Composable
private fun TabEnterRow(motion: TabSwitchMotion, content: @Composable () -> Unit) {
    // 记住修饰符：每次重组都新建闭包会让 layer 判为不同、白白重画
    val modifier = remember(motion) { with(motion) { Modifier.applyEnter() } }
    Column(modifier) { content() }
}
