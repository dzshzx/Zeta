package com.dzshzx.zeta.ui.components

import androidx.compose.animation.core.MutableTransitionState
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
import androidx.compose.ui.graphics.drawscope.ContentDrawScope
import androidx.compose.ui.node.DrawModifierNode
import androidx.compose.ui.node.ModifierNodeElement
import androidx.compose.ui.node.invalidateDraw
import androidx.compose.ui.platform.InspectorInfo
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.LifecycleRegistry
import androidx.lifecycle.compose.LocalLifecycleOwner

val LocalPageOccluded = compositionLocalOf { false }

internal val MutableTransitionState<Boolean>.isSettledVisible: Boolean
    get() = currentState && targetState && isIdle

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
 * - 经 [skipDrawWhenOccluded] 在绘制阶段直接返回，切断底层 DisplayList 重录与 `PageLayerBackdrop` 录制开销；
 * - 顶层开始退场或抽屉开始拖出的同一帧同步恢复，保留当前状态与无缝退场画面。
 */
@Composable
fun ProvidePageOcclusion(
    occluded: Boolean,
    modifier: Modifier = Modifier.fillMaxSize(),
    content: @Composable () -> Unit,
) {
    val effectiveOccluded = occluded || LocalPageOccluded.current
    val parentOwner = LocalLifecycleOwner.current
    val childOwner =
        remember(parentOwner) { OccludedLifecycleOwner(parentOwner.lifecycle, effectiveOccluded) }
    DisposableEffect(parentOwner, childOwner) {
        childOwner.attach()
        onDispose { childOwner.detach() }
    }
    SideEffect { childOwner.setOccludedSync(effectiveOccluded) }
    CompositionLocalProvider(
        LocalPageOccluded provides effectiveOccluded,
        LocalLifecycleOwner provides childOwner,
        LocalIndicatorsActive provides (LocalIndicatorsActive.current && !effectiveOccluded),
    ) {
        Box(modifier.skipDrawWhenOccluded(effectiveOccluded)) { content() }
    }
}

@Composable
fun ProvidePageOcclusion(
    occluded: () -> Boolean,
    modifier: Modifier = Modifier.fillMaxSize(),
    content: @Composable () -> Unit,
) {
    ProvidePageOcclusion(occluded = occluded(), modifier = modifier, content = content)
}

private class OccludedLifecycleOwner(
    private val parent: Lifecycle,
    initialOccluded: Boolean,
) : LifecycleOwner {
    private val registry = LifecycleRegistry(this)
    private var occluded = initialOccluded
    private val observer = LifecycleEventObserver { _, _ -> sync() }

    init {
        sync()
    }

    override val lifecycle: Lifecycle
        get() = registry

    fun attach() {
        sync()
        parent.addObserver(observer)
    }

    fun detach() {
        parent.removeObserver(observer)
    }

    fun setOccludedSync(value: Boolean) {
        if (occluded == value && registry.currentState != Lifecycle.State.INITIALIZED) return
        occluded = value
        sync()
    }

    private fun sync() {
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
