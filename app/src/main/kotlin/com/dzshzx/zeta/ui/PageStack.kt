package com.dzshzx.zeta.ui

import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.navigationevent.compose.LocalNavigationEventDispatcherOwner
import com.dzshzx.zeta.ui.chat.HarnessConfigCommand
import com.dzshzx.zeta.ui.components.BackHandler
import com.dzshzx.zeta.ui.components.LocalIndicatorsActive
import com.dzshzx.zeta.ui.components.LocalPageNavigationIsolated
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.SettledPageSet
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.isSettledVisible
import com.dzshzx.zeta.ui.components.rememberSyncNavigationEventDispatcherOwner
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/** 盖在聊天页上的一页。同一种页面在栈里只有一页。界面重建时整个栈存成 JSON（见 [PageStack.Saver]）。 */
@Serializable
sealed interface AppPage {
    @Serializable data object Settings : AppPage

    /**
     * 对话所在设备的设置；[subpage] 为 [HarnessConfigCommand.Mcp] 或 [HarnessConfigCommand.Permissions] 时按
     * [cwd] 直接打开工具 [harness] 的对应子页，为 [HarnessConfigCommand.Config] 时打开设备页（[harness] 非空时直达该工具页）。
     */
    @Serializable
    data class HarnessConfig(
        val backend: String,
        val cwd: String? = null,
        val harness: String? = null,
        val subpage: HarnessConfigCommand = HarnessConfigCommand.Config,
    ) : AppPage

    @Serializable data object RemoteHosts : AppPage

    @Serializable data class Tasks(val scope: String, val task: String? = null) : AppPage

    @Serializable data class Subagent(val conversation: String, val toolUse: String) : AppPage

    @Serializable data class SwarmBoard(val conversation: String) : AppPage

    @Serializable data class AgentTreeBoard(val conversationKey: String) : AppPage

    /** 一次工作流的页面：[conversation] 是对话的 key，[run] 是哪一次。 */
    @Serializable data class Workflow(val conversation: String, val run: String) : AppPage

    @Serializable data class Artifacts(val conversation: String) : AppPage
}

/** 盖在聊天页上的页面，从下到上排：后开的在上面，画在上面，返回键先关它。 几页可以同时开着（比如设置上面再开文件预览）。 */
@Stable
class PageStack(pages: List<AppPage> = emptyList()) {
    var pages by mutableStateOf(pages)
        private set

    internal val settledOpaquePages = SettledPageSet<AppPage>()

    internal var shownPages by mutableStateOf<List<AppPage>>(emptyList())
        private set

    internal fun updateShownPages(order: List<AppPage>) {
        if (shownPages != order) shownPages = order
    }

    val occludesUnderlying: Boolean
        get() = settledOpaquePages.anySettledIn(pages)

    val any: Boolean
        get() = pages.isNotEmpty()

    /** 存在已出栈但仍在播放退场动画的页面。 */
    val hasExitingPages: Boolean
        get() = shownPages.any { it !in pages }

    /** 栈顶可见页正在退场（与 [PageStackLayerPlan.topIsExiting] 同源）；退场中途若新开页面则新页置顶，此值为假。 */
    val topIsExiting: Boolean
        get() = isTopExiting(order = drawOrder(shownPages, pages), active = pages)

    /** 存在任意活跃页或正在退场的页面：此时底层工作区必须隔离返回事件，避免隐形浮层劫持或连返穿透（SC-01 / SC-02）。 */
    val hasVisiblePages: Boolean
        get() = any || shownPages.isNotEmpty()

    val top: AppPage?
        get() = pages.lastOrNull()

    /**
     * 仅在栈顶非退场中且栈非空时弹出栈顶页，返回是否实际弹出了页面。 供 [PageStackHost]、顶层返回键与 [handleEscape]
     * 共用，防止同帧连续返回或关闭后重组前的返回事件穿透弹出下层页。
     */
    internal fun popIfNotExiting(): Boolean {
        if (topIsExiting || !any) return false
        pop()
        return true
    }

    /**
     * 处理硬件键盘 `Escape` 键：若页面栈存在可见页则消费该按键；仅在栈顶非退场中（非 [topIsExiting]）时弹出栈顶页，
     * 防止退场动画期间连按穿透关闭下层页，同时不误吞退场中途新开的顶层页。
     */
    internal fun handleEscape(): Boolean {
        if (!hasVisiblePages) return false
        return if (topIsExiting) true else popIfNotExiting()
    }

    operator fun contains(page: AppPage): Boolean = page in pages

    /** 打开 [page]，放到最上面。同一种页面已经开着就挪上来（后台任务面板换成新的范围）。 */
    fun open(page: AppPage) {
        pages = pages.filterNot { it::class == page::class } + page
    }

    fun close(page: AppPage) {
        pages = pages - page
    }

    fun pop() {
        pages = pages.dropLast(1)
    }

    /** 全部收起。 */
    fun closeAll() {
        pages = emptyList()
    }

    companion object {
        /** 整个栈存成一段 JSON；读不出来（比如存的是旧格式）就当没有开着的页。 */
        val Saver: Saver<PageStack, String> =
            Saver(
                save = { stack -> Json.encodeToString(stack.pages) },
                restore = { saved ->
                    PageStack(
                        runCatching { Json.decodeFromString<List<AppPage>>(saved) }
                            .getOrDefault(emptyList()),
                    )
                },
            )
    }
}

@Composable
fun rememberPageStack(): PageStack = rememberSaveable(saver = PageStack.Saver) { PageStack() }

/** 要画的页面，从下到上：[pages] 按栈的顺序；[shown]（上一次画的）里已经关掉、还在播退场动画的， 留在它原来所在的位置上（紧挨在原来压在它下面的那页之上）。 */
fun <T> drawOrder(shown: List<T>, pages: List<T>): List<T> {
    val result = pages.toMutableList()
    var anchor = -1
    for (page in shown) {
        if (page in pages) {
            anchor = result.indexOf(page)
        } else {
            anchor += 1
            result.add(anchor, page)
        }
    }
    return result
}

internal fun <T> isTopExiting(order: List<T>, active: Collection<T>): Boolean {
    val topShown = order.lastOrNull()
    return topShown != null && topShown !in active
}

/**
 * 页面栈单层条目的显式状态快照，保证返回分发权、遮挡状态与指示器状态满足不变量：
 * - 被遮挡页绝不能启用返回分发器或指示器；
 * - 退场页绝不能向页面内容继续分发返回事件。
 */
internal data class PageStackEntryState<T : Any>(
    val entry: T,
    val active: Boolean,
    val occluded: Boolean,
    val backDispatcherEnabled: Boolean,
    val indicatorsActive: Boolean,
) {
    init {
        require(!occluded || !backDispatcherEnabled) {
            "Occluded stack entry $entry cannot enable back dispatcher"
        }
        require(!occluded || !indicatorsActive) {
            "Occluded stack entry $entry cannot enable indicators"
        }
        require(active || !backDispatcherEnabled) {
            "Exiting stack entry $entry must not dispatch back to page content"
        }
    }
}

/**
 * 页面栈返回分发与遮挡状态机输出：统一由（[pages]、[shown]、[settledOpaque]）纯函数推导， 在组合前先校验全部状态不变量。
 *
 * 核心不变量：
 * 1. 同一时刻栈内至多 1 个条目启用内容返回分发器；
 * 2. 栈顶正播退场动画（[topIsExiting]）时，[exitingBackGuardEnabled] 为真、内容返回分发器全关闭且底层保持隔离；
 * 3. 只要 [order] 非空（进场、静止、退场任一阶段），[blocksUnderlyingNavigation] 恒为真。
 */
internal data class PageStackLayerPlan<T : Any>(
    val order: List<T>,
    val entries: List<PageStackEntryState<T>>,
    val highestOpaqueIndex: Int,
    val topActive: T?,
    val topShown: T?,
    val topIsExiting: Boolean,
    val blocksUnderlyingNavigation: Boolean,
    val exitingBackGuardEnabled: Boolean,
) {
    init {
        val enabledCount = entries.count { it.backDispatcherEnabled }
        require(enabledCount <= 1) {
            "At most one stack entry may enable back dispatcher, found $enabledCount"
        }
        if (exitingBackGuardEnabled) {
            require(enabledCount == 0) {
                "No stack entry may dispatch back while exit back-guard is active"
            }
            require(blocksUnderlyingNavigation) {
                "Underlying navigation must stay blocked while exit back-guard is active"
            }
        }
        if (order.isNotEmpty()) {
            require(blocksUnderlyingNavigation) {
                "Non-empty visible stack must block underlying navigation"
            }
        }
    }

    companion object {
        fun <T : Any> resolve(
            pages: List<T>,
            shown: List<T>,
            settledOpaque: Set<T>,
            parentIndicatorsActive: Boolean = true,
        ): PageStackLayerPlan<T> {
            val order = drawOrder(shown, pages)
            val activeSet = pages.toHashSet()
            var highestOpaqueIndex = -1
            order.forEachIndexed { index, entry ->
                if (entry in activeSet && entry in settledOpaque) {
                    highestOpaqueIndex = index
                }
            }
            val topActive = pages.lastOrNull()
            val topShown = order.lastOrNull()
            val topIsExiting = isTopExiting(order = order, active = activeSet)
            val entries = order.mapIndexed { index, entry ->
                val active = entry in activeSet
                val occluded = index < highestOpaqueIndex
                val isTopActive = active && entry == topActive && !topIsExiting
                PageStackEntryState(
                    entry = entry,
                    active = active,
                    occluded = occluded,
                    backDispatcherEnabled = isTopActive && !occluded,
                    indicatorsActive = parentIndicatorsActive && isTopActive && !occluded,
                )
            }
            return PageStackLayerPlan(
                order = order,
                entries = entries,
                highestOpaqueIndex = highestOpaqueIndex,
                topActive = topActive,
                topShown = topShown,
                topIsExiting = topIsExiting,
                blocksUnderlyingNavigation = order.isNotEmpty(),
                exitingBackGuardEnabled = topIsExiting,
            )
        }
    }
}

/**
 * 按 [pages] 的顺序把页面一层层盖上去，关掉的页播完退场动画再拿掉。 只有最上面那页里的返回键处理器与进度指示器生效：压在下面的页里开着的子页不抢返回键； 栈顶页退场动画期间基于
 * [shown] 保持退场返回守门，防止连按返回穿透到底层抽屉或下层页面； 上层存在进场静止的不透明页面时自动挂起下层被完全遮挡页面的组合更新与绘制，退场开始瞬间同步恢复。
 */
@Composable
fun <T : Any> SlideInPageStack(
    pages: List<T>,
    onBack: (() -> Unit)? = null,
    onSettledChange: ((T, Boolean) -> Unit)? = null,
    onShownChange: ((List<T>) -> Unit)? = null,
    page: @Composable (T) -> Unit,
) {
    val restored = remember { pages.toMutableSet() }
    var shown by remember { mutableStateOf(pages) }
    val order = drawOrder(shown, pages)
    val orderSet = remember(order) { order.toHashSet() }
    val states = remember { HashMap<T, MutableTransitionState<Boolean>>() }
    val scrubbingPages = remember { mutableStateMapOf<T, Boolean>() }
    val currentOnShownChange by rememberUpdatedState(onShownChange)
    SideEffect {
        if (shown != order) shown = order
        if (states.keys.any { it !in orderSet }) {
            states.keys.retainAll(orderSet)
        }
        if (scrubbingPages.keys.any { it !in orderSet }) {
            scrubbingPages.keys.retainAll(orderSet)
        }
        currentOnShownChange?.invoke(order)
    }
    DisposableEffect(Unit) { onDispose { currentOnShownChange?.invoke(emptyList()) } }
    val settledOpaque = buildSet {
        order.forEach { entry ->
            val state = states.getOrPut(entry) { MutableTransitionState(restored.remove(entry)) }
            val active = entry in pages
            state.targetState = active
            if (active && state.isSettledVisible && scrubbingPages[entry] != true) add(entry)
        }
    }
    val plan =
        PageStackLayerPlan.resolve(
            pages = pages,
            shown = order,
            settledOpaque = settledOpaque,
            parentIndicatorsActive = LocalIndicatorsActive.current,
        )
    val currentOnSettledChange by rememberUpdatedState(onSettledChange)
    plan.entries.forEach { entryState ->
        val entry = entryState.entry
        key(entry) {
            val visibility = states.getValue(entry)
            if (visibility.isIdle && !visibility.currentState)
                LaunchedEffect(Unit) { shown = shown - entry }
            val settled =
                entryState.active && visibility.isSettledVisible && scrubbingPages[entry] != true
            LaunchedEffect(settled) { currentOnSettledChange?.invoke(entry, settled) }
            val back =
                rememberSyncNavigationEventDispatcherOwner(
                    enabled = entryState.backDispatcherEnabled,
                )
            CompositionLocalProvider(
                LocalNavigationEventDispatcherOwner provides back,
                LocalPageNavigationIsolated provides
                    (LocalPageNavigationIsolated.current || !entryState.backDispatcherEnabled),
                LocalIndicatorsActive provides entryState.indicatorsActive,
            ) {
                SlideInPage(
                    state = visibility,
                    onBack = onBack,
                    onBackScrubChange = { active ->
                        if (active) scrubbingPages[entry] = true else scrubbingPages.remove(entry)
                    },
                ) {
                    ProvidePageOcclusion(occluded = entryState.occluded) { page(entry) }
                }
            }
        }
    }
    // 栈顶退场动画期间仍留在 shown 中，保活守门吸收二次返回，避免穿透关闭底层抽屉或下层页（SC-02）。
    BackHandler(enabled = plan.exitingBackGuardEnabled) {}
}

/**
 * 单子页滑入宿主：统一包裹底页遮挡/导航隔离与单元素 [SlideInPageStack]。通过延迟 lambda [page]
 * 读取当前子页，避免调用方在顶层订阅子页状态导致底页随开关子页整页重组； [stackKey] 变化时重建隔离栈状态。
 */
@Composable
fun <T : Any> SlideInSubPageHost(
    page: () -> T?,
    onClose: (T) -> Unit,
    stackKey: Any = Unit,
    base: @Composable () -> Unit,
    overlay: @Composable (entry: T, close: () -> Unit) -> Unit,
) {
    val currentPage = page()
    val pages = remember(currentPage) { listOfNotNull(currentPage) }
    val latestPage by rememberUpdatedState(page)
    val latestOnClose by rememberUpdatedState(onClose)
    val settled = remember(stackKey) { SettledPageSet<T>() }
    var shown by remember(stackKey) { mutableStateOf<List<T>>(emptyList()) }
    LaunchedEffect(stackKey, pages) { settled.retainOnly(pages) }
    Box(Modifier.fillMaxSize()) {
        ProvidePageOcclusion(
            occluded = { settled.anySettledIn(pages) },
            isolateNavigation = { pages.isNotEmpty() || shown.isNotEmpty() },
        ) {
            base()
        }
        key(stackKey) {
            SlideInPageStack(
                pages = pages,
                onBack = remember { { latestPage()?.let(latestOnClose) } },
                onSettledChange = settled::setSettled,
                onShownChange = { shown = it },
            ) { entry ->
                val closeEntry =
                    remember(entry) { { if (latestPage() == entry) latestOnClose(entry) } }
                overlay(entry, closeEntry)
            }
        }
    }
}

@Composable
fun PageStackHost(stack: PageStack, page: @Composable (AppPage) -> Unit) {
    LaunchedEffect(stack.pages) { stack.settledOpaquePages.retainOnly(stack.pages) }
    SlideInPageStack(
        pages = stack.pages,
        onBack = { stack.popIfNotExiting() },
        onSettledChange = stack.settledOpaquePages::setSettled,
        onShownChange = stack::updateShownPages,
        page = page,
    )
}
