// PhoneTools 的读屏：当前屏幕的尺寸、无障碍服务、状态行、控件列表（编号就从这里来）和截图。

package com.dzshzx.zeta.phone

import android.app.KeyguardManager
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.Rect
import android.hardware.display.DisplayManager
import android.os.PowerManager
import android.util.Base64
import android.util.DisplayMetrics
import android.view.accessibility.AccessibilityNodeInfo
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.phone.PhoneTools.Companion.clip
import com.dzshzx.zeta.phone.PhoneTools.Screen
import com.dzshzx.zeta.phone.PhoneTools.Seen
import com.dzshzx.zeta.phone.tools.toolFailure
import com.dzshzx.zeta.phone.tools.toolText
import java.io.ByteArrayOutputStream
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.add
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

/** 一次无障碍读屏快照：编号控件列表、展示行、是否截断、首控件包名、前台应用与输入法状态。 */
internal class ScreenSnapshot(
    val found: List<Seen>,
    val lines: List<String>,
    val truncated: Boolean = false,
    val packageName: String? = null,
    val topApp: String? = null,
    val imeShown: Boolean = false,
)

/** 屏幕观察极窄端口：统一封装屏幕尺寸读取、无障碍控件快照与节点来源、前台及桌面应用查询。 */
internal interface ScreenObserver {
    /** 读某块屏的物理尺寸；查不到（例如他进程虚拟屏）返回 null，调用方再问 `wm size`。 */
    fun displaySize(displayId: Int): Screen?

    /** 读某块屏当前的无障碍控件快照；无障碍服务没开返回 null。 */
    fun snapshot(displayId: Int, screen: Screen, maxNodes: Int): ScreenSnapshot?

    /** 读某块屏当前的无障碍窗口根节点；无障碍服务没开返回 null。 */
    fun roots(
        displayId: Int,
        dropCache: Boolean = true,
        enableIfOff: Boolean = false,
    ): List<AccessibilityNodeInfo>?

    /** 查某块屏最前面的应用（返回 null 时由调用方回退 `am stack list`）。 */
    fun foregroundApp(displayId: Int): String? = null

    /** 按应用名或包名匹配可启动的桌面应用。 */
    fun matchApps(query: String): List<InstalledApps.Launcher> = emptyList()

    /** 系统默认桌面的包名，问不到为 null。 */
    fun homePackage(): String? = null

    /** 包名换应用名。 */
    fun appLabel(packageName: String): String = packageName
}

internal class AndroidScreenObserver(private val context: Context) : ScreenObserver {
    private fun service(enableIfOff: Boolean): ZetaAccessibilityService? {
        ZetaAccessibilityService.instance?.let {
            return it
        }
        if (!enableIfOff || !AccessibilityGuard.enable(context)) return null
        return ZetaAccessibilityService.instance
    }

    override fun displaySize(displayId: Int): Screen? {
        val manager = context.getSystemService(DisplayManager::class.java) ?: return null
        val display = manager.getDisplay(displayId) ?: return null
        val metrics = DisplayMetrics()
        @Suppress("DEPRECATION") display.getRealMetrics(metrics)
        return if (metrics.widthPixels > 0) Screen(metrics.widthPixels, metrics.heightPixels)
        else null
    }

    override fun snapshot(displayId: Int, screen: Screen, maxNodes: Int): ScreenSnapshot? {
        val service = service(enableIfOff = true) ?: return null
        val listing = ControlListing(screen, maxNodes)
        // 读最新的：缓存里的位置可能停在页面切换动画的半路上
        service.dropCache()
        for (root in service.roots(displayId)) listing.visit(root, 0)
        return ScreenSnapshot(
            found = listing.found,
            lines = listing.lines,
            truncated = listing.truncated,
            packageName = listing.packageName,
            topApp = service.topApp(displayId),
            imeShown = service.imeShown(displayId),
        )
    }

    override fun roots(
        displayId: Int,
        dropCache: Boolean,
        enableIfOff: Boolean,
    ): List<AccessibilityNodeInfo>? {
        val service = service(enableIfOff) ?: return null
        if (dropCache) service.dropCache()
        return service.roots(displayId)
    }

    override fun matchApps(query: String): List<InstalledApps.Launcher> =
        InstalledApps.match(context, query)

    override fun homePackage(): String? = runCatching {
        val home = Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME)
        context.packageManager
            .resolveActivity(
                home,
                PackageManager.ResolveInfoFlags.of(PackageManager.MATCH_DEFAULT_ONLY.toLong()),
            )
            ?.activityInfo
            ?.packageName
    }
        .getOrNull()

    override fun appLabel(packageName: String): String =
        InstalledApps.launchable(context).firstOrNull { it.packageName == packageName }?.label
            ?: InstalledApps.label(context, packageName)
}

internal fun PhoneTools.screen(): Screen? {
    if (onAgentDisplay) return screenRef?.takeIf { it.alive }?.let { Screen(it.width, it.height) }
    observer.displaySize(display)?.let {
        return it
    }
    // 别的进程建的虚拟屏应用自己看不到，问系统
    val out = root("wm size -d $display").stdout
    val size = Regex("(\\d+)x(\\d+)").findAll(out).lastOrNull() ?: return null
    return Screen(size.groupValues[1].toInt(), size.groupValues[2].toInt())
}

internal fun PhoneTools.service(): ZetaAccessibilityService? {
    ZetaAccessibilityService.instance?.let {
        return it
    }
    // 开关开着但服务没连上（刚装好、被系统断开）：用 root 把它打开
    if (!AccessibilityGuard.enable(context)) return null
    return ZetaAccessibilityService.instance
}

private fun PhoneTools.stateLine(screen: Screen): String {
    val notes = if (onAgentDisplay) emptyList() else mainScreenNotes()
    val where = if (onAgentDisplay) "后台屏幕（display $display，用户看不到，除非在 Zeta 里打开查看）" else "主屏"
    val landscape = if (screen.width > screen.height) "，横屏" else ""
    return "$where ${screen.modelWidth}×${screen.modelHeight}（截图坐标）$landscape" +
        notes.joinToString("") { "；$it" }
}

/** 在主屏上操作时状态行补的几句：屏幕关着、锁着屏、后台屏幕上还开着应用。 */
private fun PhoneTools.mainScreenNotes(): List<String> {
    val power = context.getSystemService(PowerManager::class.java)
    val guard = context.getSystemService(KeyguardManager::class.java)
    val other = screenRef?.takeIf { it.alive }
    return buildList {
        if (display == 0 && power?.isInteractive == false)
            add("屏幕是关着的（可以用 shell 执行 input keyevent WAKEUP）")
        if (display == 0 && guard?.isKeyguardLocked == true) add("手机处于锁屏状态")
        if (other != null) {
            add(
                "后台屏幕上还开着" +
                    (agentDisplayApp?.let { " $it" } ?: "应用") +
                    (if (other.asleep.value) "，在休眠" else "") +
                    "（screen 传 display: background 切过去）",
            )
        }
    }
}

/** 当前屏幕最上面的界面（`包名/.类名`），经 root 读任务栈。 */
private fun PhoneTools.topActivity(): String? {
    val tasks = rootTasks().filter { it.displayId == display }
    return (tasks.firstOrNull { it.visible } ?: tasks.firstOrNull())
        ?.topActivity
        ?.let(SystemOutput::shortComponent)
}

/** [detail]：screen 主动看屏时多报前台的界面（要多跑一次 root 命令，动作之后的观察不报）。 */
private fun PhoneTools.describe(screen: Screen, maxNodes: Int, detail: Boolean = false): String {
    val snap =
        observer.snapshot(display, screen, maxNodes)
            ?: run {
                forget()
                return stateLine(screen) +
                    "\n无障碍服务没有开启，读不到控件列表（只能靠截图和坐标操作）。请用户到 Zeta 的 设置 → 手机操作 里开启。"
            }
    latest = snap.found
    // 最上层的应用窗口比第一个控件准：主屏上排在最前的是状态栏
    val front =
        (if (detail) topActivity() else null)
            ?: snap.topApp
            ?: observer.foregroundApp(display)
            ?: snap.packageName
    return buildString {
        append(stateLine(screen))
        front?.let { append("；前台应用 ").append(it) }
        if (snap.imeShown) append("；输入法键盘开着")
        append('\n')
        if (snap.lines.isEmpty()) append("（没有读到控件。可能是游戏、视频这类自绘界面，用 screenshot=true 看截图。）")
        else append(snap.lines.joinToString("\n"))
        if (snap.truncated)
            append("\n…控件太多，只列了前 ").append(maxNodes).append(" 个（可以调大 max_nodes，或滚动后再看）")
    }
}

/** describe 走一遍控件树时攒下的：按编号操作用的控件、给 Claude 的每一行、截没截断、第一个列出的控件所在的包。 */
private class ControlListing(private val screen: Screen, private val maxNodes: Int) {
    val found = ArrayList<Seen>()
    val lines = ArrayList<String>()
    var truncated = false
    var packageName: String? = null

    fun visit(node: AccessibilityNodeInfo, depth: Int) {
        if (depth > 60) return
        if (!node.isVisibleToUser) return
        val label = node.text?.toString()?.trim().orEmpty()
        val description = node.contentDescription?.toString()?.trim().orEmpty()
        if (isInteresting(node, label, description)) {
            if (found.size >= maxNodes) {
                truncated = true
                return
            }
            add(node, label, description)
        }
        for (i in 0 until node.childCount) {
            val child = runCatching { node.getChild(i) }.getOrNull() ?: continue
            visit(child, depth + 1)
        }
    }

    /** 列出一个控件：没有大小的不列。 */
    private fun add(node: AccessibilityNodeInfo, label: String, description: String) {
        val bounds = Rect().also(node::getBoundsInScreen)
        if (bounds.width() <= 0 || bounds.height() <= 0) return
        if (packageName == null) packageName = node.packageName?.toString()
        lines += line(node, label, description, bounds)
        found += Seen(node, bounds)
    }

    /** 控件列表里的一行：编号、类名、文字、描述、id、中心位置（截图坐标）和状态。 */
    private fun line(
        node: AccessibilityNodeInfo,
        label: String,
        description: String,
        bounds: Rect,
    ): String = buildString {
        append('[').append(found.size).append("] ")
        append(node.className?.toString()?.substringAfterLast('.') ?: "View")
        if (label.isNotEmpty()) append(" \"").append(clip(label)).append('"')
        if (description.isNotEmpty() && description != label)
            append(" 描述=\"").append(clip(description)).append('"')
        node.viewIdResourceName?.substringAfterLast('/')?.let { append(" id=").append(it) }
        append(" (")
            .append(screen.toModel(bounds.centerX()))
            .append(',')
            .append(screen.toModel(bounds.centerY()))
            .append(')')
        val flags = flags(node)
        if (flags.isNotEmpty()) append(' ').append(flags.joinToString("·"))
    }

    /** 有文字、有描述或者能操作的控件才列出来。 */
    private fun isInteresting(
        node: AccessibilityNodeInfo,
        label: String,
        description: String,
    ): Boolean =
        label.isNotEmpty() ||
            description.isNotEmpty() ||
            node.isClickable ||
            node.isLongClickable ||
            node.isEditable ||
            node.isScrollable ||
            node.isCheckable

    /** 控件的状态：能怎么操作、勾没勾选、选没选中等。 */
    private fun flags(node: AccessibilityNodeInfo): List<String> {
        val flags = ArrayList<String>()
        if (node.isClickable) flags += "可点"
        if (node.isLongClickable) flags += "可长按"
        if (node.isEditable) flags += "可输入"
        if (node.isScrollable) flags += "可滚动"
        if (node.isCheckable) flags += if (node.isChecked) "已勾选" else "未勾选"
        if (node.isSelected) flags += "已选中"
        if (node.isFocused) flags += "有焦点"
        if (!node.isEnabled) flags += "不可用"
        if (node.isPassword) flags += "密码"
        return flags
    }
}

internal fun PhoneTools.observe(
    screenshot: Boolean,
    maxNodes: Int,
    notes: List<String> = emptyList(),
    detail: Boolean = false,
): JsonObject {
    val woke = slot.takeWokeNote()
    lostAgentDisplay()?.let {
        return toolFailure((woke + notes + it).joinToString("\n"))
    }
    val screen = screen() ?: return toolFailure("找不到编号为 $display 的屏幕")
    val tree = (woke + notes + describe(screen, maxNodes, detail)).joinToString("\n")
    if (!screenshot) return toolText(tree)
    val image = capture(screen) ?: return toolText("$tree\n（截图失败）")
    return buildJsonObject {
        putJsonArray("content") {
            add(
                buildJsonObject {
                    put("type", "text")
                    put("text", tree)
                },
            )
            add(
                buildJsonObject {
                    put("type", "image")
                    put("data", image)
                    put("mimeType", "image/jpeg")
                },
            )
        }
    }
}

/** 截图，缩到“截图坐标”的大小，JPEG，base64。 */
private fun PhoneTools.capture(screen: Screen): String? {
    val raw: Bitmap =
        if (onAgentDisplay) (screenRef as? VirtualScreen)?.capture() ?: return null
        else
            ZetaAccessibilityService.instance?.screenshot(display)
                ?: run {
                    // 没有无障碍服务时，主屏可以经 root 截
                    if (display != 0) return null
                    ScreenCapture.rootScreencap() ?: return null
                }
    val scaled =
        if (screen.scale < 1f)
            Bitmap.createScaledBitmap(raw, screen.modelWidth, screen.modelHeight, true)
        else raw
    val out = ByteArrayOutputStream()
    scaled.compress(Bitmap.CompressFormat.JPEG, 80, out)
    return Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP)
}
