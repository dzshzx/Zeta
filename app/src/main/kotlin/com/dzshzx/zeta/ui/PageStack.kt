package com.dzshzx.zeta.ui

import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.navigationevent.compose.LocalNavigationEventDispatcherOwner
import androidx.navigationevent.compose.rememberNavigationEventDispatcherOwner
import com.dzshzx.zeta.ui.components.LocalIndicatorsActive
import com.dzshzx.zeta.ui.components.ProvidePageOcclusion
import com.dzshzx.zeta.ui.components.SettledPageSet
import com.dzshzx.zeta.ui.components.SlideInPage
import com.dzshzx.zeta.ui.components.isSettledVisible
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/** 盖在聊天页上的一页。同一种页面在栈里只有一页。界面重建时整个栈存成 JSON（见 [PageStack.Saver]）。 */
@Serializable
sealed interface AppPage {
    @Serializable data object Settings : AppPage

    /**
     * 对话所在设备的设置；[permissionsCwd] 非空时打开工具 [harness] 的工具权限页，否则打开设备页，[harness] 非空时直接在那个工具的
     * 子页上（/config）。
     */
    @Serializable
    data class ClaudeConfig(
        val backend: String,
        val permissionsCwd: String? = null,
        val harness: String? = null,
    ) : AppPage

    @Serializable data object Linux : AppPage

    @Serializable data object Ssh : AppPage

    @Serializable data object DiskImage : AppPage

    @Serializable data object Install : AppPage

    @Serializable
    data class Login(val harness: String = com.dzshzx.zeta.core.Harnesses.DEFAULT) : AppPage

    /** 远程主机（没有 Debian 环境时从聊天页直接来）。 */
    @Serializable data object RemoteHosts : AppPage

    /** 后台任务面板：[scope] 是对话的 key（只看它的），或 AllConversations；[task] 非空时直接盖上这个任务的详情。 */
    @Serializable data class Tasks(val scope: String, val task: String? = null) : AppPage

    /** 子代理查看页：哪个对话（key）里哪一步（tool_use id）发起的子代理。 */
    @Serializable data class Subagent(val conversation: String, val toolUse: String) : AppPage

    /** 协同工作板看板页：查看对话（key）的 Antigravity `/swarm` 只读看板。 */
    @Serializable data class SwarmBoard(val conversation: String) : AppPage

    /** 多代理执行树与 `/boost` 看板页：查看对话（key）的执行树阶段与汇报流。 */
    @Serializable data class AgentTreeBoard(val conversationKey: String) : AppPage

    /** 一次工作流的页面：[conversation] 是对话的 key，[run] 是哪一次。 */
    @Serializable data class Workflow(val conversation: String, val run: String) : AppPage

    /** 对话产物页：对话（key）里 Antigravity 写下的文件。 */
    @Serializable data class Artifacts(val conversation: String) : AppPage
}

/** 盖在聊天页上的页面，从下到上排：后开的在上面，画在上面，返回键先关它。 几页可以同时开着（比如设置上面再开 Linux 环境）。 */
@Stable
class PageStack(pages: List<AppPage> = emptyList()) {
    var pages by mutableStateOf(pages)
        private set

    internal val settledOpaquePages = SettledPageSet<AppPage>()

    /** 栈顶或当前活跃栈中是否存在已进场静止的不透明页面，退出瞬间随 [pages] 同步翻为 false。 */
    val occludesUnderlying: Boolean
        get() = settledOpaquePages.anySettledIn(pages)

    val any: Boolean
        get() = pages.isNotEmpty()

    val top: AppPage?
        get() = pages.lastOrNull()

    operator fun contains(page: AppPage): Boolean = page in pages

    /** 打开 [page]，放到最上面。同一种页面已经开着就挪上来（后台任务面板换成新的范围）。 */
    fun open(page: AppPage) {
        pages = pages.filterNot { it::class == page::class } + page
    }

    fun close(page: AppPage) {
        pages = pages - page
    }

    /** 返回键：关掉最上面的一页。 */
    fun pop() {
        pages = pages.dropLast(1)
    }

    /** 全部收起。[keepSetup] 时安装和登录两页留着：它们在进行时不打断。 */
    fun closeAll(keepSetup: Boolean) {
        pages =
            if (keepSetup) pages.filter { it == AppPage.Install || it is AppPage.Login }
            else emptyList()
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

/**
 * 按 [pages] 的顺序把页面一层层盖上去，关掉的页播完退场动画再拿掉。 只有最上面那页里的返回键处理器与进度指示器生效：压在下面的页里开着的子页不抢返回键；
 * 上层存在进场静止的不透明页面时自动挂起下层被完全遮挡页面的组合更新与绘制，退场开始瞬间同步恢复。
 */
@Composable
fun <T : Any> SlideInPageStack(
    pages: List<T>,
    onBack: (() -> Unit)? = null,
    onSettledChange: ((T, Boolean) -> Unit)? = null,
    page: @Composable (T) -> Unit,
) {
    // 进入组合时已经开着的页（界面重建后恢复的）直接显示，不再播进场动画
    val restored = remember { pages.toMutableSet() }
    var shown by remember { mutableStateOf(pages) }
    val order = drawOrder(shown, pages)
    SideEffect { if (shown != order) shown = order }
    val states = remember { HashMap<T, MutableTransitionState<Boolean>>() }
    if (states.size > order.size) {
        states.keys.retainAll(order.toHashSet())
    }
    var highestOpaqueIndex = -1
    order.forEachIndexed { index, entry ->
        val state = states.getOrPut(entry) { MutableTransitionState(restored.remove(entry)) }
        val active = entry in pages
        state.targetState = active
        if (active && state.isSettledVisible) {
            highestOpaqueIndex = index
        }
    }
    val top = pages.lastOrNull()
    val currentOnSettledChange by rememberUpdatedState(onSettledChange)
    order.forEachIndexed { index, entry ->
        key(entry) {
            val visibility = states.getValue(entry)
            if (visibility.isIdle && !visibility.currentState)
                LaunchedEffect(Unit) { shown = shown - entry }
            val settledOpaque = entry in pages && visibility.isSettledVisible
            LaunchedEffect(settledOpaque) { currentOnSettledChange?.invoke(entry, settledOpaque) }
            val occluded = index < highestOpaqueIndex
            val back = rememberNavigationEventDispatcherOwner(enabled = entry == top)
            val indicatorsActive = LocalIndicatorsActive.current && entry == top && !occluded
            CompositionLocalProvider(
                LocalNavigationEventDispatcherOwner provides back,
                LocalIndicatorsActive provides indicatorsActive,
            ) {
                SlideInPage(visibility, onBack = onBack) {
                    ProvidePageOcclusion(occluded = occluded) { page(entry) }
                }
            }
        }
    }
}

/** 按 [stack] 的顺序把页面一层层盖上去，关掉的页播完退场动画再拿掉。 */
@Composable
fun PageStackHost(stack: PageStack, page: @Composable (AppPage) -> Unit) {
    LaunchedEffect(stack.pages) { stack.settledOpaquePages.retainOnly(stack.pages) }
    SlideInPageStack(
        pages = stack.pages,
        onSettledChange = stack.settledOpaquePages::setSettled,
        page = page,
    )
}
