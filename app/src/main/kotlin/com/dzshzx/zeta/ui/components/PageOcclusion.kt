package com.dzshzx.zeta.ui.components

import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.graphics.drawscope.ContentDrawScope
import androidx.compose.ui.node.DrawModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.node.invalidateDraw
import androidx.compose.ui.platform.InspectorInfo
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.navigationevent.NavigationEventDispatcherOwner
import androidx.navigationevent.compose.LocalNavigationEventDispatcherOwner
import androidx.navigationevent.compose.rememberNavigationEventDispatcherOwner

@Composable
internal fun rememberSyncNavigationEventDispatcherOwner(
    enabled: Boolean,
    parent: NavigationEventDispatcherOwner? = LocalNavigationEventDispatcherOwner.current,
): NavigationEventDispatcherOwner =
    rememberNavigationEventDispatcherOwner(enabled = enabled, parent = parent).also { owner ->
        // rememberNavigationEventDispatcherOwner 内部用 LaunchedEffect 切换 isEnabled，
        // 补一次同步 SideEffect 消除进/退场首帧的 1 帧返回劫持窗口。
        SideEffect { owner.navigationEventDispatcher.isEnabled = enabled }
    }

val LocalPageOccluded = compositionLocalOf { false }

val LocalPageNavigationIsolated = compositionLocalOf { false }

internal val MutableTransitionState<Boolean>.isSettledVisible: Boolean
    get() = currentState && targetState && isIdle

internal val MutableTransitionState<Boolean>.isVisibleOrTransitioning: Boolean
    get() = targetState || currentState || !isIdle

/**
 * 单层页面的遮挡与导航隔离状态快照：将绘制/生命周期遮挡（[occluded]）与返回事件隔离（[navigationIsolated]） 收口到显式不变量模型，避免调用方用零散布尔补丁拼凑。
 *
 * 不变量：
 * 1. [occluded] 为真时，[navigationIsolated] 必为真（不可见层绝不得抢占返回键）；
 * 2. [occluded] 为真时，[indicatorsActive] 必为假（被遮挡层挂起指示器）；
 * 3. 两者均向子级单调传递（父层已遮挡或已隔离，子层不得自行解除）。
 */
internal data class PageLayerState(
    val occluded: Boolean,
    val navigationIsolated: Boolean,
    val indicatorsActive: Boolean,
) {
    init {
        require(!occluded || navigationIsolated) {
            "Occluded page layer must isolate navigation events"
        }
        require(!occluded || !indicatorsActive) {
            "Occluded page layer must suspend indicators"
        }
    }

    companion object {
        fun resolve(
            occluded: Boolean,
            isolateNavigation: Boolean,
            parentOccluded: Boolean,
            parentNavigationIsolated: Boolean,
            parentIndicatorsActive: Boolean,
        ): PageLayerState {
            val effectiveOccluded = occluded || parentOccluded
            val effectiveNavIsolated =
                isolateNavigation || effectiveOccluded || parentNavigationIsolated
            val effectiveIndicators = parentIndicatorsActive && !effectiveOccluded
            return PageLayerState(
                occluded = effectiveOccluded,
                navigationIsolated = effectiveNavIsolated,
                indicatorsActive = effectiveIndicators,
            )
        }
    }
}

@Stable
internal class SettledPageSet<T : Any> {
    private val settled = mutableStateMapOf<T, Boolean>()

    fun anySettledIn(activePages: List<T>): Boolean = activePages.any { settled[it] == true }

    fun setSettled(page: T, isSettled: Boolean) {
        if (isSettled) settled[page] = true else settled.remove(page)
    }

    fun retainOnly(activePages: List<T>) {
        if (settled.isEmpty()) return
        settled.keys.retainAll(activePages.toHashSet())
    }
}

/**
 * 遮挡与后台保活隔离宿主：
 * - [occluded] 为真时保持组合树与滚动/输入状态存活，并将子级 [LocalLifecycleOwner] 上限钳制在 CREATED，同时置 [LocalPageOccluded]
 *   为真以挂起 `whileStarted`、流式显现帧循环与指示器时钟；
 * - [isolateNavigation]（默认跟随 [occluded]，也可在进退场动画期提前设为真）为真时禁用子级
 *   [LocalNavigationEventDispatcherOwner]，彻底隔绝底层隐形浮层/查找栏按 LIFO 劫持前景页返回键（SC-01）；
 * - 经 [skipDrawWhenOccluded] 在绘制阶段直接返回，切断底层 DisplayList 重录开销；
 * - 顶层开始退场或抽屉开始拖出的同一帧同步恢复绘制，保留当前状态与无缝退场画面。
 */
@Composable
fun ProvidePageOcclusion(
    occluded: Boolean,
    modifier: Modifier = Modifier.fillMaxSize(),
    isolateNavigation: Boolean = occluded,
    content: @Composable () -> Unit,
) {
    val layer =
        PageLayerState.resolve(
            occluded = occluded,
            isolateNavigation = isolateNavigation,
            parentOccluded = LocalPageOccluded.current,
            parentNavigationIsolated = LocalPageNavigationIsolated.current,
            parentIndicatorsActive = LocalIndicatorsActive.current,
        )
    val parentOwner = LocalLifecycleOwner.current
    val childOwner =
        remember(parentOwner) { OccludedLifecycleOwner(parentOwner.lifecycle, layer.occluded) }
    DisposableEffect(parentOwner, childOwner) {
        childOwner.attach()
        onDispose { childOwner.detach() }
    }
    SideEffect { childOwner.setOccludedSync(layer.occluded) }
    val parentNavOwner = LocalNavigationEventDispatcherOwner.current
    val childNavOwner =
        if (parentNavOwner != null) {
            rememberSyncNavigationEventDispatcherOwner(
                enabled = !layer.navigationIsolated,
                parent = parentNavOwner,
            )
        } else {
            null
        }
    val providers =
        if (childNavOwner != null) {
            arrayOf(
                LocalPageOccluded provides layer.occluded,
                LocalPageNavigationIsolated provides layer.navigationIsolated,
                LocalLifecycleOwner provides childOwner,
                LocalNavigationEventDispatcherOwner provides childNavOwner,
                LocalIndicatorsActive provides layer.indicatorsActive,
            )
        } else {
            arrayOf(
                LocalPageOccluded provides layer.occluded,
                LocalPageNavigationIsolated provides layer.navigationIsolated,
                LocalLifecycleOwner provides childOwner,
                LocalIndicatorsActive provides layer.indicatorsActive,
            )
        }
    CompositionLocalProvider(*providers) {
        Box(
            modifier
                .skipDrawWhenOccluded(layer.occluded)
                .shieldSemanticsAndFocusWhen(layer.occluded),
        ) {
            content()
        }
    }
}

internal fun Modifier.shieldSemanticsAndFocusWhen(occluded: Boolean): Modifier =
    if (occluded) {
        clearAndSetSemantics {}.focusProperties { onEnter = { cancelFocusChange() } }.focusGroup()
    } else {
        this
    }

@Composable
fun ProvidePageOcclusion(
    occluded: () -> Boolean,
    modifier: Modifier = Modifier.fillMaxSize(),
    isolateNavigation: () -> Boolean = occluded,
    content: @Composable () -> Unit,
) {
    ProvidePageOcclusion(
        occluded = occluded(),
        modifier = modifier,
        isolateNavigation = isolateNavigation(),
        content = content,
    )
}

internal class OccludedLifecycleOwner(
    private val parent: Lifecycle,
    initialOccluded: Boolean,
    enforceMainThread: Boolean = true,
) : LifecycleOwner {
    private val registry =
        if (enforceMainThread) LifecycleRegistry(this) else LifecycleRegistry.createUnsafe(this)
    private var occluded = initialOccluded
    private var detached = false
    private val observer = LifecycleEventObserver { _, _ -> sync() }

    init {
        sync()
    }

    override val lifecycle: Lifecycle
        get() = registry

    fun attach() {
        if (detached) return
        sync()
        parent.addObserver(observer)
    }

    fun detach() {
        if (detached) return
        detached = true
        parent.removeObserver(observer)
        if (
            registry.currentState != Lifecycle.State.DESTROYED &&
                registry.currentState != Lifecycle.State.INITIALIZED
        ) {
            registry.currentState = Lifecycle.State.DESTROYED
        }
    }

    fun setOccludedSync(value: Boolean) {
        if (detached) return
        if (occluded == value && registry.currentState != Lifecycle.State.INITIALIZED) return
        occluded = value
        sync()
    }

    private fun sync() {
        if (detached) return
        val parentState = parent.currentState
        if (parentState == Lifecycle.State.DESTROYED) {
            if (
                registry.currentState != Lifecycle.State.DESTROYED &&
                    registry.currentState != Lifecycle.State.INITIALIZED
            ) {
                registry.currentState = Lifecycle.State.DESTROYED
            }
            return
        }
        val target =
            if (occluded && parentState.isAtLeast(Lifecycle.State.CREATED)) {
                Lifecycle.State.CREATED
            } else {
                parentState
            }
        if (registry.currentState != target) {
            registry.currentState = target
        }
    }
}

internal fun Modifier.skipDrawWhenOccluded(occluded: Boolean): Modifier =
    this then OccludedDrawElement(occluded)

private class OccludedDrawElement(private val occluded: Boolean) :
    ModifierNodeElement<OccludedDrawNode>() {
    override fun create(): OccludedDrawNode = OccludedDrawNode(occluded)

    override fun update(node: OccludedDrawNode) {
        node.updateOccluded(occluded)
    }

    override fun InspectorInfo.inspectableProperties() {
        name = "skipDrawWhenOccluded"
        properties["occluded"] = occluded
    }

    override fun equals(other: Any?): Boolean =
        this === other || (other is OccludedDrawElement && occluded == other.occluded)

    override fun hashCode(): Int = occluded.hashCode()
}

private class OccludedDrawNode(private var occluded: Boolean) : Modifier.Node(), DrawModifierNode {
    fun updateOccluded(next: Boolean) {
        if (occluded == next) return
        occluded = next
        invalidateDraw()
    }

    override fun ContentDrawScope.draw() {
        if (occluded) return
        drawContent()
    }
}
