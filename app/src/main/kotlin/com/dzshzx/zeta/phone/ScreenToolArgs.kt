package com.dzshzx.zeta.phone

import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.str
import kotlin.math.max
import kotlin.math.roundToInt
import kotlinx.serialization.json.JsonObject

/** 操作屏幕的工具的参数核对和系统命令输出的解析：不碰 Android，单元测试在 ScreenToolArgsTest。 */

/** 纯函数：按长边上限 [maxEdge] 计算截图缩放后的 `(width, height)`（与真机 Bitmap 缩放严格一致）。 */
internal fun computeScaledSize(physW: Int, physH: Int, maxEdge: Int): Pair<Int, Int> {
    if (physW <= 0 || physH <= 0) return 1 to 1
    val scale = minOf(1f, maxEdge / max(physW, physH).toFloat())
    return if (scale < 1f) {
        maxOf(1, (physW * scale).roundToInt()) to maxOf(1, (physH * scale).roundToInt())
    } else {
        physW to physH
    }
}

/** 参数核对的结果：对了是 [value]，不对是给代理的一句 [problem]。 */
internal class Checked<T>(val value: T?, val problem: String?) {
    companion object {
        fun <T> ok(value: T) = Checked(value, null)

        fun <T> bad(problem: String) = Checked<T>(null, problem)
    }
}

/**
 * 统一坐标空间契约：
 * - [IMAGE_PX]（默认）：直接匹配最近一次返回截图的 `image_size=W×H` 像素坐标（所见即所得，适配 OpenAI/Claude/Qwen/Skyphone）；
 * - [NORMALIZED]：0..1000 整屏归一化比例（适配 Gemini/Qwen-VL，越界直接报错不静默夹紧）；
 * - [SCREEN]：真实物理屏幕像素（向后兼容显式传参及底层设备探针测试）。
 */
internal enum class CoordinateSpace(val wire: String) {
    IMAGE_PX("image_px"),
    NORMALIZED("normalized"),
    SCREEN("screen");

    fun validatePoint(x: Int, y: Int): String? =
        when (this) {
            IMAGE_PX -> if (x < 0 || y < 0) "image_px 坐标不能为负数，收到：($x,$y)" else null
            NORMALIZED ->
                if (x !in 0..MAX_NORMALIZED || y !in 0..MAX_NORMALIZED) {
                    "normalized 坐标必须在 0..$MAX_NORMALIZED 之间，收到：($x,$y)"
                } else null
            SCREEN -> null
        }

    fun toPhysical(value: Int, extent: Int, imageExtent: Int? = null): Int {
        if (extent <= 1) return 0
        return when (this) {
            IMAGE_PX -> {
                val img = (imageExtent ?: extent).coerceAtLeast(1)
                if (img <= 1) 0
                else
                    ((value.coerceIn(0, img - 1) * (extent - 1).toDouble()) / (img - 1))
                        .roundToInt()
                        .coerceIn(0, extent - 1)
            }
            NORMALIZED ->
                ((value.coerceIn(0, MAX_NORMALIZED) * (extent - 1).toDouble()) / MAX_NORMALIZED)
                    .roundToInt()
                    .coerceIn(0, extent - 1)
            SCREEN -> value.coerceIn(0, extent - 1)
        }
    }

    companion object {
        const val MAX_NORMALIZED = 1000

        fun parse(raw: String?): Checked<CoordinateSpace> {
            val v = raw?.trim()?.lowercase()
            return when {
                v.isNullOrEmpty() || v == IMAGE_PX.wire || v == "image" -> Checked.ok(IMAGE_PX)
                v == NORMALIZED.wire -> Checked.ok(NORMALIZED)
                v == SCREEN.wire -> Checked.ok(SCREEN)
                else -> Checked.bad("coordinate_space 只能是 image_px、normalized 或 screen，收到：$raw")
            }
        }
    }
}

/** 点按、长按、输入、滚动的目标：控件编号、按文字和 id 找、或坐标（含 tap 矩形中心）。都没给是 [Unset]。 */
internal sealed interface ControlTarget {
    data class Index(val index: Int) : ControlTarget

    data class Find(val selector: ControlSelector) : ControlTarget

    data class Point(val x: Int, val y: Int, val space: CoordinateSpace) : ControlTarget

    data object Unset : ControlTarget

    companion object {
        /**
         * [allowPoint]：是否允许 `x`/`y` 坐标；[allowRect]：是否允许 `x1`/`y1`/`x2`/`y2` 矩形中心（`tap` 专用）。 几种一起给时按
         * `node` -> `match`/`id` -> 坐标优先；`node`/`match`/`id` 免填 `coordinate_space`。
         */
        fun parse(
            a: JsonObject,
            allowPoint: Boolean,
            allowRect: Boolean = false,
        ): Checked<ControlTarget> {
            val index = a.int("node")
            if (index != null) return Checked.ok(Index(index))
            val selector = ControlSelector.of(a.str("match"), a.str("id"))
            if (selector != null) return Checked.ok(Find(selector))
            if (!allowPoint) return Checked.ok(Unset)

            val x = a.int("x")
            val y = a.int("y")
            if (x != null || y != null) {
                if (x == null || y == null) return Checked.bad("x 和 y 要一起给")
                val space = CoordinateSpace.parse(a.str("coordinate_space"))
                val sp = space.value ?: return Checked.bad(space.problem!!)
                sp.validatePoint(x, y)?.let {
                    return Checked.bad(it)
                }
                return Checked.ok(Point(x, y, sp))
            }
            if (allowRect) {
                val x1 = a.int("x1")
                val y1 = a.int("y1")
                val x2 = a.int("x2")
                val y2 = a.int("y2")
                val present = listOf(x1, y1, x2, y2).count { it != null }
                if (present > 0) {
                    if (present != 4) return Checked.bad("x1、y1、x2、y2 要一起给（按矩形中心点按）")
                    val space = CoordinateSpace.parse(a.str("coordinate_space"))
                    val sp = space.value ?: return Checked.bad(space.problem!!)
                    sp.validatePoint(x1!!, y1!!)?.let {
                        return Checked.bad(it)
                    }
                    sp.validatePoint(x2!!, y2!!)?.let {
                        return Checked.bad(it)
                    }
                    return Checked.ok(Point((x1 + x2) / 2, (y1 + y2) / 2, sp))
                }
            }
            return Checked.ok(Unset)
        }
    }
}

/** 滑动请求静态校验结果：起点终点 + 必填双坐标空间 + 时长与按住时间。 */
internal data class SwipeRequest(
    val x1: Int,
    val y1: Int,
    val x2: Int,
    val y2: Int,
    val space: CoordinateSpace,
    val durationMs: Long,
    val pressMs: Long,
) {
    companion object {
        fun parse(a: JsonObject): Checked<SwipeRequest> {
            val x1 = a.int("x1") ?: return Checked.bad("缺少 x1")
            val y1 = a.int("y1") ?: return Checked.bad("缺少 y1")
            val x2 = a.int("x2") ?: return Checked.bad("缺少 x2")
            val y2 = a.int("y2") ?: return Checked.bad("缺少 y2")
            val space = CoordinateSpace.parse(a.str("coordinate_space"))
            val sp = space.value ?: return Checked.bad(space.problem!!)
            sp.validatePoint(x1, y1)?.let {
                return Checked.bad(it)
            }
            sp.validatePoint(x2, y2)?.let {
                return Checked.bad(it)
            }
            val duration = (a.int("duration_ms") ?: 300).coerceIn(50, 5000).toLong()
            val press = GesturePlan.pressMs(a)
            return Checked.ok(SwipeRequest(x1, y1, x2, y2, sp, duration, press))
        }
    }
}

/** 交互工具进入 `act()` 前的纯静态参数校验：避免非法参数触发唤醒、等待或截屏开销。 */
internal object ScreenToolPreValidator {
    fun validate(name: String, a: JsonObject): String? =
        when (name) {
            "tap" -> {
                tapCount(a).problem
                    ?: ControlTarget.parse(a, allowPoint = true, allowRect = true).let {
                        it.problem
                            ?: if (it.value == ControlTarget.Unset)
                                "要给出 node（控件编号）、match / id（按文字或 id 找控件），或带 coordinate_space 的 x/y / x1..y2"
                            else null
                    }
            }
            "long_press" -> {
                ControlTarget.parse(a, allowPoint = true, allowRect = false).let {
                    it.problem
                        ?: if (it.value == ControlTarget.Unset)
                            "要给出 node（控件编号）、match / id（按文字或 id 找控件），或带 coordinate_space 的 x/y"
                        else null
                }
            }
            "swipe" -> SwipeRequest.parse(a).problem
            "scroll" -> {
                when {
                    ScrollDirection.parse(a.str("direction")) == null ->
                        "direction 要是 up、down、left 或 right"
                    ScrollAmount.parse(a.str("amount")) == null -> "amount 只能是 page 或 small"
                    else -> ControlTarget.parse(a, allowPoint = false).problem
                }
            }
            "type_text" -> {
                if (a.str("text") == null) "缺少 text"
                else ControlTarget.parse(a, allowPoint = false).problem
            }
            "press_key" -> {
                val raw = a.str("key").orEmpty()
                val key = raw.trim().lowercase()
                when {
                    key.isEmpty() -> "缺少 key"
                    key != "paste" && keyCommand(0, key) == null -> "不认识的按键：$raw"
                    else -> null
                }
            }
            else -> null
        }
}

internal sealed interface WaitRequest {
    /** 干等 [ms] 毫秒。 */
    data class Time(val ms: Long) : WaitRequest

    /** 等对得上 [selector] 的控件出现（[gone] 时等它消失）。 */
    data class Control(val selector: ControlSelector, val gone: Boolean, val timeoutMs: Long) :
        WaitRequest

    /** 等 [app]（包名或应用名）到当前屏幕的最前面。 */
    data class App(val app: String, val timeoutMs: Long) : WaitRequest

    companion object {
        const val DEFAULT_TIMEOUT_MS = 10_000L

        fun parse(a: JsonObject): Checked<WaitRequest> {
            val selector = ControlSelector.of(a.str("match"), a.str("id"))
            val app = a.str("app")?.trim()?.takeIf { it.isNotEmpty() }
            val gone = a.bool("gone") == true
            val timeout =
                (a.int("timeout_ms")?.toLong() ?: DEFAULT_TIMEOUT_MS).coerceIn(500, 60_000)
            return when {
                selector != null && app != null -> Checked.bad("match/id 和 app 只能等一样")
                selector != null -> Checked.ok(Control(selector, gone, timeout))
                gone -> Checked.bad("gone 要和 match 或 id 一起用")
                app != null -> Checked.ok(App(app, timeout))
                else ->
                    Checked.ok(
                        Time(
                            ((a.int("duration_ms") ?: a.int("timeout_ms"))?.toLong() ?: 1000L)
                                .coerceIn(100, 30_000),
                        ),
                    )
            }
        }
    }
}

/** open_app 要打开什么：应用（[app]），或者交给系统的 intent（[action] 加上数据 [uri]，可以限定由 [app] 处理）。 */
internal class OpenRequest(val app: String?, val uri: String?, val action: String?) {
    /** 走 intent，而不是从桌面图标启动。 */
    val isIntent: Boolean
        get() = uri != null || action != null

    /** 实际用的 intent 动作：给了 uri 没给动作就是 VIEW。 */
    val intentAction: String
        get() = action ?: VIEW

    companion object {
        const val VIEW = "android.intent.action.VIEW"
        private val SCHEME = Regex("^[A-Za-z][A-Za-z0-9+.-]*:.+")
        private val ACTION = Regex("^[A-Za-z_][A-Za-z0-9_]*(\\.[A-Za-z0-9_]+)+$")
        private val HARMLESS_APP_ACTIONS =
            setOf(
                "main",
                "view",
                "launch",
                "open_app",
                "android.intent.action.main",
                "android.intent.action.view",
            )

        fun parse(a: JsonObject): Checked<OpenRequest> {
            val app = (a.str("app") ?: a.str("package"))?.trim()?.takeIf { it.isNotEmpty() }
            val uri = a.str("uri")?.trim()?.takeIf { it.isNotEmpty() }
            val rawAction = a.str("action")?.trim()?.takeIf { it.isNotEmpty() }
            val action =
                if (
                    app != null &&
                        uri == null &&
                        rawAction != null &&
                        rawAction.lowercase() in HARMLESS_APP_ACTIONS
                ) {
                    null
                } else rawAction
            if (app == null && uri == null && action == null)
                return Checked.bad("要给 app（应用名或包名）、uri 或 action 之一")
            if (uri != null && (!SCHEME.matches(uri) || uri.any { it == '\n' || it == '\u0000' })) {
                return Checked.bad("uri 要带 scheme，比如 https://…、tel:…、geo:…，或应用自己的 deep link")
            }
            if (action != null && !ACTION.matches(action))
                return Checked.bad("action 要是完整的 intent 动作名，比如 android.settings.WIFI_SETTINGS")
            return Checked.ok(OpenRequest(app, uri, action))
        }

        /**
         * 只在主屏上打开、不放到后台屏幕的包：系统默认的桌面 [home]（问不到时为 null）、Zeta 自己（[self]）、系统界面， 和系统本身（选择打开方式的界面也在里面）。
         */
        fun mainOnly(home: String?, self: String): Set<String> =
            setOfNotNull("android", "com.android.systemui", self, home)
    }
}

/** 系统里的一个任务栈（`am stack list` 的一段）。[topActivity] 是最上面的界面，`包名/类名`。 */
internal class RootTask(
    val id: Int,
    val displayId: Int,
    val packageName: String?,
    val visible: Boolean,
    val topActivity: String?,
)

internal object SystemOutput {
    private val ROOT_TASK = Regex("^RootTask id=(\\d+) .*displayId=(-?\\d+)")
    private val TASK = Regex("^\\s+taskId=\\d+: ([^/\\s]+)/\\S* .*visible=(true|false)")
    private val TOP = Regex("topActivity=ComponentInfo\\{([^}\\s]+)\\}")

    /** 解析 `am stack list`：最上层的在前。 */
    fun rootTasks(out: String): List<RootTask> {
        val list = ArrayList<RootTask>()
        var id = -1
        var displayId = -1
        var packageName: String? = null
        var visible = false
        var top: String? = null
        fun flush() {
            if (id >= 0) list += RootTask(id, displayId, packageName, visible, top)
        }
        for (line in out.lineSequence()) {
            val head = ROOT_TASK.find(line)
            if (head != null) {
                flush()
                id = head.groupValues[1].toInt()
                displayId = head.groupValues[2].toInt()
                packageName = null
                visible = false
                top = null
                continue
            }
            val task = TASK.find(line) ?: continue
            if (packageName == null) {
                packageName = task.groupValues[1]
                top = TOP.find(line)?.groupValues?.get(1)
            }
            if (task.groupValues[2] == "true") visible = true
        }
        flush()
        return list
    }

    /** `包名/包名.ui.Main` 缩成 `包名/.ui.Main`，和 am、dumpsys 的写法一样。 */
    fun shortComponent(component: String): String {
        val packageName = component.substringBefore('/')
        val cls = component.substringAfter('/', "")
        return if (cls.startsWith("$packageName.")) "$packageName/" + cls.removePrefix(packageName)
        else component
    }

    /**
     * 解析 `cmd package resolve-activity --brief`：最后一行是 `包名/类名`；没有应用能处理时是 “No activity found”，返回
     * null。 有几个应用都能处理、没设默认时，结果是系统的选择界面。
     */
    fun resolvedComponent(out: String): String? =
        out.lineSequence()
            .map { it.trim() }
            .lastOrNull { it.isNotEmpty() }
            ?.takeIf { '/' in it && ' ' !in it && '=' !in it }

    /** 系统的“选择用哪个应用打开”界面（几个应用都能处理、没设默认时）。 */
    fun isChooser(component: String): Boolean {
        val packageName = component.substringBefore('/')
        return packageName == "android" ||
            packageName == "com.android.intentresolver" ||
            component.endsWith("ResolverActivity")
    }
}

/**
 * 填完输入框后重新读取的内容对不对得上：
 * - 完全一致直接通过；
 * - 清空场景：读回为空或仅剩提示词（hint）算通过；
 * - 常规文本：仅归一化 Unicode 双向/格式控制符与不换行空格，绝不剥离普通空格、负号或连字符；
 * - 纯数字/金额/电话：保留负号；含小数点或负号时仅忽略千分位逗号与空白；无符号纯数字/电话允许常见分隔符（`-()–—,`）， 且长度 ≥ 7
 *   位（典型手机号/座机号）时允许输入框自动补国际区号前缀（`+`、`00`、`1`、`86` 且前缀长度 1..4），严防吞旧残留数字与截断。
 */
internal fun textLanded(expected: String, actual: String?, hint: String?): Boolean {
    val now = actual.orEmpty()
    if (now == expected) return true
    if (expected.isEmpty()) return now.isEmpty() || now == hint
    val cleanExp = stripBidiAndNbsp(expected)
    val cleanNow = stripBidiAndNbsp(now)
    if (cleanExp == cleanNow) return true
    if (!isNumericLike(cleanExp)) return false
    val expTrim = cleanExp.trimStart()
    val nowTrim = cleanNow.trimStart()
    val expNeg = expTrim.startsWith('-')
    if (expNeg != nowTrim.startsWith('-')) return false
    if (expNeg || '.' in cleanExp || '.' in cleanNow) {
        return stripNumericGrouping(cleanExp) == stripNumericGrouping(cleanNow)
    }
    val digitsExp = stripPhoneFormatting(cleanExp)
    val digitsNow = stripPhoneFormatting(cleanNow)
    if (digitsExp.isEmpty() || digitsNow.isEmpty()) return false
    if (!digitsExp.all { it.isDigit() } || !digitsNow.all { it.isDigit() }) return false
    if (digitsNow == digitsExp) return true
    if (digitsExp.length >= 7 && digitsNow.endsWith(digitsExp)) {
        val prefix = digitsNow.dropLast(digitsExp.length)
        val plausibleCountryCode =
            prefix.length in 1..4 &&
                (nowTrim.startsWith("+") ||
                    prefix.startsWith("00") ||
                    prefix == "1" ||
                    prefix == "86")
        if (plausibleCountryCode) return true
    }
    return false
}

private fun stripBidiAndNbsp(text: String): String =
    buildString(text.length) {
        for (c in text) {
            when {
                c.category == CharCategory.FORMAT -> continue
                c == '\u00A0' -> append(' ')
                else -> append(c)
            }
        }
    }

private fun isNumericLike(text: String): Boolean {
    var hasDigit = false
    for (c in text) {
        when {
            c.isDigit() -> hasDigit = true
            c.isWhitespace() || c in NUMERIC_ALLOWED_CHARS -> continue
            else -> return false
        }
    }
    return hasDigit
}

private fun stripNumericGrouping(text: String): String =
    buildString(text.length) {
        for (c in text) {
            if (c.isWhitespace() || c == ',') continue
            append(c)
        }
    }

private fun stripPhoneFormatting(text: String): String =
    buildString(text.length) {
        for (c in text) {
            if (c.isWhitespace() || c in PHONE_FORMATTING_DELIMITERS) continue
            append(c)
        }
    }

private const val NUMERIC_ALLOWED_CHARS = "-()+–—.,"
private const val PHONE_FORMATTING_DELIMITERS = "-()+–—,"

/** tap 的 count：连着点几下（2 是双击）。没给是 1。 */
internal fun tapCount(a: JsonObject): Checked<Int> {
    val count = a.int("count") ?: return Checked.ok(1)
    return if (count in 1..MultiTap.MAX) Checked.ok(count)
    else Checked.bad("count 只能是 1 到 ${MultiTap.MAX}（2 是双击）")
}

/**
 * 连点的节奏：每下按 [TAP_MS]，抬起后隔 [GAP_MS] 再按下一下。系统认双击要两下按下相隔不到 300 毫秒、 前一下抬起到后一下按下至少 40
 * 毫秒（ViewConfiguration 的 DOUBLE_TAP_TIMEOUT、DOUBLE_TAP_MIN_TIME），这里两下按下相隔 120 毫秒。
 */
internal object MultiTap {
    const val MAX = 3
    const val TAP_MS = 50L
    const val GAP_MS = 70L

    /** 每一下从手势开始算起什么时候按下。 */
    fun starts(count: Int): List<Long> = (0 until count).map { it * (TAP_MS + GAP_MS) }
}

/** swipe 的 hold_ms（拖动）：先在起点按住多久再走，0 是普通的滑动。 */
internal object GesturePlan {
    const val MAX_PRESS_MS = 5_000L

    /** 拖动到终点后再按住多久才松手：放下的位置要停一下才认（桌面图标、可拖动的列表）。 */
    const val DROP_HOLD_MS = 300L

    /** 起点按住多久：没给是 0，最多 [MAX_PRESS_MS]。 */
    fun pressMs(a: JsonObject): Long = (a.int("hold_ms")?.toLong() ?: 0L).coerceIn(0, MAX_PRESS_MS)
}

/**
 * 没有无障碍手势时的拖动：用 input 的 motionevent 一步步按下、按住 [pressMs]、分几步挪、松手。`input draganddrop` 按下后只等一个长按时长就挪，
 * 和应用自己的长按计时差不多同时到，常常认不成长按；input 每条命令要几百毫秒，所以挪得慢，拖放够用。
 */
internal object DragCommand {
    const val STEPS = 4

    fun motionEvents(display: Int, stroke: Stroke, pressMs: Long): String {
        val (x1, y1, x2, y2) = stroke
        val moves =
            (1..STEPS).joinToString("; ") { i ->
                "input -d $display motionevent MOVE ${x1 + (x2 - x1) * i / STEPS} ${y1 + (y2 - y1) * i / STEPS}"
            }
        val seconds = String.format(java.util.Locale.ROOT, "%.3f", pressMs / 1000.0)
        return "input -d $display motionevent DOWN $x1 $y1 && sleep $seconds && $moves; " +
            "sleep 0.3; input -d $display motionevent UP $x2 $y2"
    }
}
