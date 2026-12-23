package com.dzshzx.zeta.phone

import android.graphics.Rect
import com.dzshzx.zeta.phone.PhoneTools.Missing
import com.dzshzx.zeta.phone.PhoneTools.Screen
import com.dzshzx.zeta.phone.PhoneTools.Seen

/**
 * 动手前把编号 [index] 落到现在的屏幕上：控件还在原处就用它现在的位置；列表滚过、刷新过，对象已经换成别的内容时，按原来的样子在屏上找回来，
 * 找不回来就不动手，把新画面交回去（[Missing]）。没有这个编号返回 null。
 */
internal fun PhoneTools.target(
    screen: Screen,
    index: Int,
    notes: MutableList<String>,
): Seen? {
    val item = listed(index) ?: return null
    val node = item.node ?: return item
    val wanted = item.identity ?: return item
    val whole = Box(0, 0, screen.width, screen.height)
    val refreshed = runCatching { node.refresh() }.getOrDefault(false)
    val targetDisplay = requireLiveDisplayId()
    var isAlive = refreshed && node.isVisibleToUser
    var searchedRoots = false
    // 软键盘遮挡底部控件时 node.refresh() 为 true 但 isVisibleToUser 变为 false：
    // 先核对 observer.cover 排除上层业务弹窗（绝不盲按 back 误关弹窗），再收起键盘并重新刷新核对，且不重复二次全树扫描
    if (refreshed && !node.isVisibleToUser && observer.imeShown(targetDisplay)) {
        if (
            observer.cover(targetDisplay, node.windowId, item.centerX, item.centerY) == Cover.Window
        ) {
            throw Missing("这个控件被上面弹出来的窗口盖住了，这次没有执行：先处理弹窗（不相干的就关掉），再继续")
        }
        pressKey("back", notes)
        sleep(KEYBOARD_GONE_MS)
        isAlive = runCatching { node.refresh() }.getOrDefault(false) && node.isVisibleToUser
        if (isAlive) {
            val afterIme = ControlReader(IDENTITY_NODES).read(node)
            if (afterIme != null && ControlIdentity.of(afterIme, node.windowId, whole) == wanted) {
                notes += "控件被输入法键盘挡着，先收起了键盘"
                return moved(item, Rect().also(node::getBoundsInScreen))
            }
        }
        if (wanted.findable) {
            searchedRoots = true
            val afterImeFound =
                ScreenControls.identical(
                    observer
                        .roots(requireLiveDisplayId(), dropCache = true, enableIfOff = false)
                        .orEmpty(),
                    wanted,
                    whole,
                )
            if (afterImeFound != null) {
                notes += "控件被输入法键盘挡着，先收起了键盘"
                return moved(
                    Seen(afterImeFound.node, afterImeFound.bounds),
                    afterImeFound.bounds,
                    label = item.label,
                    identity = wanted,
                )
            }
        }
        // 已收键盘且未命中，清空 isAlive 避免下方再用过期节点重复读
        isAlive = false
    }
    val now = if (isAlive) ControlReader(IDENTITY_NODES).read(node) else null
    if (now != null && ControlIdentity.of(now, node.windowId, whole) == wanted)
        return moved(item, Rect().also(node::getBoundsInScreen))
    val again =
        if (!searchedRoots && wanted.findable)
            ScreenControls.identical(
                observer
                    .roots(requireLiveDisplayId(), dropCache = true, enableIfOff = false)
                    .orEmpty(),
                wanted,
                whole,
            )
        else null
    if (again == null) throw Missing("编号 $index 的控件已经不在了（页面变了，或者列表滚走了），这次没有执行。下面是现在的画面，按新的编号来")
    notes += "编号 $index 的控件挪了地方，按原来的样子找回来的"
    return moved(
        Seen(again.node, again.bounds),
        again.bounds,
        label = item.label,
        identity = wanted,
    )
}

private fun moved(
    item: Seen,
    bounds: Rect,
    label: String? = item.label,
    identity: ControlIdentity? = item.identity,
) = Seen(item.node, bounds.centerX(), bounds.centerY(), label, item.password, identity)

/** 目标的中心能不能碰到：被弹窗盖住就不动手，把画面交回去；[touching]（要真的按在屏上）时被键盘挡着就先收起键盘，再按新位置来。 */
internal fun PhoneTools.reachable(item: Seen, touching: Boolean, notes: MutableList<String>): Seen {
    val node = item.node ?: return item
    val where = { at: Seen ->
        observer.cover(requireLiveDisplayId(), node.windowId, at.centerX, at.centerY)
    }
    when (where(item)) {
        null -> return item
        Cover.Window -> throw Missing("这个控件被上面弹出来的窗口盖住了，这次没有执行：先处理弹窗（不相干的就关掉），再继续")
        Cover.Keyboard -> if (!touching) return item
    }
    pressKey("back", notes)
    sleep(KEYBOARD_GONE_MS)
    if (!runCatching { node.refresh() }.getOrDefault(false))
        throw Missing("收起键盘以后这个控件不在了，这次没有执行。下面是现在的画面")
    val now = moved(item, Rect().also(node::getBoundsInScreen))
    if (where(now) != null) throw Missing("这个控件还被盖着，这次没有执行。下面是现在的画面")
    notes += "控件被输入法键盘挡着，先收起了键盘"
    return now
}

/** 核对一个控件最多读它下面这么多个：一条列表的字够用了。 */
private const val IDENTITY_NODES = 40
private const val KEYBOARD_GONE_MS = 400L
