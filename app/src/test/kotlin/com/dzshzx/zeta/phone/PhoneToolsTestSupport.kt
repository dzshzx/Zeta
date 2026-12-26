package com.dzshzx.zeta.phone

import android.content.Context
import android.content.ContextWrapper
import android.content.SharedPreferences
import android.view.accessibility.AccessibilityNodeInfo
import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.tools.Shell
import java.io.IOException
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal open class FakeAgentDisplay(
    override val displayId: Int = 7,
    override val width: Int = 1080,
    override val height: Int = 2400,
    asleep: Boolean = false,
    var wakeResult: Boolean = true,
    var dieOnFailedWake: Boolean = false,
    override val supportsRecycle: Boolean = false,
    var clearTasksResult: Boolean = true,
    /** 真正睡下、醒来的时刻记在这里（和 [FakePhone.log] 共用一份时，看得出和 root 命令谁先谁后）。 */
    private val log: MutableList<String> = CopyOnWriteArrayList(),
) : AgentDisplay {
    var clearTasksCalls = 0
        private set

    override fun clearTasks(): Boolean {
        clearTasksCalls++
        if (!alive || !supportsRecycle) return false
        log += "clearTasks"
        return clearTasksResult
    }

    @Volatile
    override var alive: Boolean = true
        internal set

    private val _asleep = MutableStateFlow(asleep)
    override val asleep: StateFlow<Boolean> = _asleep

    @Volatile override var onGone: (() -> Unit)? = null

    @Volatile override var onAsleep: (() -> Unit)? = null

    @Volatile override var onAwake: (() -> Unit)? = null

    @Volatile override var beforeWake: (() -> Unit)? = null

    var wakeCalls = 0
        private set

    var sleepCalls = 0
        private set

    var closeCalls = 0
        private set

    var injectResult: Boolean = false
    var injectOutcome: InjectOutcome? = null
    val injectedEvents = CopyOnWriteArrayList<String>()

    private fun resolveInjectOutcome(): InjectOutcome =
        injectOutcome ?: if (injectResult) InjectOutcome.INJECTED else InjectOutcome.UNAVAILABLE

    override fun injectTap(x: Int, y: Int, durationMs: Long): InjectOutcome {
        if (!alive || _asleep.value) return InjectOutcome.UNAVAILABLE
        val outcome = resolveInjectOutcome()
        if (outcome == InjectOutcome.INJECTED) injectedEvents += "tap:$x,$y,$durationMs"
        return outcome
    }

    override fun injectMultiTap(
        x: Int,
        y: Int,
        count: Int,
        gapMs: Long,
        tapMs: Long,
    ): InjectOutcome {
        if (!alive || _asleep.value) return InjectOutcome.UNAVAILABLE
        val outcome = resolveInjectOutcome()
        if (outcome == InjectOutcome.INJECTED) {
            injectedEvents += "multi_tap:$x,$y,$count,$gapMs,$tapMs"
        }
        return outcome
    }

    override fun injectSwipe(
        x1: Int,
        y1: Int,
        x2: Int,
        y2: Int,
        durationMs: Long,
        pressMs: Long,
        holdMs: Long,
    ): InjectOutcome {
        if (!alive || _asleep.value) return InjectOutcome.UNAVAILABLE
        val outcome = resolveInjectOutcome()
        if (outcome == InjectOutcome.INJECTED) {
            injectedEvents += "swipe:$x1,$y1,$x2,$y2,$durationMs,$pressMs,$holdMs"
        }
        return outcome
    }

    override fun injectKey(keyCode: Int): InjectOutcome {
        if (!alive || _asleep.value) return InjectOutcome.UNAVAILABLE
        val outcome = resolveInjectOutcome()
        if (outcome == InjectOutcome.INJECTED) injectedEvents += "key:$keyCode"
        return outcome
    }

    override fun injectTextAscii(text: String): InjectOutcome {
        if (!alive || _asleep.value) return InjectOutcome.UNAVAILABLE
        val outcome = resolveInjectOutcome()
        if (outcome == InjectOutcome.INJECTED) injectedEvents += "text_ascii:$text"
        return outcome
    }

    override fun wake(): Boolean {
        wakeCalls++
        if (!alive) return false
        if (!_asleep.value) return true
        beforeWake?.invoke()
        if (!wakeResult) {
            if (dieOnFailedWake) alive = false
            onAsleep?.invoke()
            return false
        }
        log += "wake"
        _asleep.value = false
        onAwake?.invoke()
        return true
    }

    override fun sleep() {
        sleepCalls++
        if (!alive || _asleep.value) return
        log += "sleep"
        _asleep.value = true
        onAsleep?.invoke()
    }

    override fun close() {
        closeCalls++
        if (!alive) return
        alive = false
        onGone = null
    }

    fun crash() {
        if (!alive) return
        val callback = onGone
        alive = false
        onGone = null
        callback?.invoke()
    }
}

internal class ImmediateMainThread : MainThread {
    data class Delayed(val action: Runnable, val delayMs: Long)

    val delayed = CopyOnWriteArrayList<Delayed>()

    override fun post(action: Runnable) = action.run()

    override fun postDelayed(action: Runnable, delayMs: Long) {
        delayed += Delayed(action, delayMs)
    }

    override fun removeCallbacks(action: Runnable) {
        delayed.removeIf { it.action === action }
    }

    override fun runOrPost(block: () -> Unit) = block()

    fun runAllDelayed() {
        val pending = delayed.toList()
        delayed.clear()
        pending.forEach { it.action.run() }
    }
}

internal class FakeDisplayInputInjector(
    var result: Boolean = true,
    var outcome: InjectOutcome? = null,
    private val onKey: (displayId: Int, keyCode: Int) -> Unit = { _, _ -> },
) : DisplayInputInjector {
    val events = CopyOnWriteArrayList<String>()
    val taps = CopyOnWriteArrayList<Pair<Int, Int>>()
    val swipes = CopyOnWriteArrayList<String>()
    val keys = CopyOnWriteArrayList<Int>()
    val displayKeys = CopyOnWriteArrayList<String>()

    private fun resolveOutcome(): InjectOutcome =
        outcome ?: if (result) InjectOutcome.INJECTED else InjectOutcome.UNAVAILABLE

    override fun injectTap(displayId: Int, x: Int, y: Int, durationMs: Long): InjectOutcome {
        events += "tap:$displayId:$x,$y:$durationMs"
        taps += x to y
        return resolveOutcome()
    }

    override fun injectSwipe(
        displayId: Int,
        x1: Int,
        y1: Int,
        x2: Int,
        y2: Int,
        durationMs: Long,
        pressMs: Long,
        holdMs: Long,
    ): InjectOutcome {
        events += "swipe:$displayId:$x1,$y1->$x2,$y2:$durationMs:$pressMs:$holdMs"
        swipes += "$displayId:$x1,$y1->$x2,$y2:$durationMs:$holdMs"
        return resolveOutcome()
    }

    override fun injectKey(displayId: Int, keyCode: Int): InjectOutcome {
        events += "key:$displayId:$keyCode"
        keys += keyCode
        displayKeys += "$displayId:$keyCode"
        onKey(displayId, keyCode)
        return resolveOutcome()
    }

    override fun injectMultiTap(
        displayId: Int,
        x: Int,
        y: Int,
        count: Int,
        gapMs: Long,
        tapMs: Long,
    ): InjectOutcome {
        events += "multi_tap:$displayId:$x,$y:$count:$gapMs:$tapMs"
        return resolveOutcome()
    }

    override fun injectTextAscii(displayId: Int, text: String): InjectOutcome {
        events += "text_ascii:$displayId:$text"
        return resolveOutcome()
    }
}

internal class FakePrivilegedRpc(
    var injectOutcome: InjectOutcome = InjectOutcome.INJECTED,
    var listTasksHandler: () -> RpcResult = { RpcResult.Ok("") },
    var moveTaskHandler: (taskId: Int, targetDisplayId: Int) -> RpcResult = { _, _ ->
        RpcResult.Ok("")
    },
    var startActivityHandler: (StartActivityCall) -> RpcResult = { RpcResult.Ok("0") },
    var resolveActivityHandler: (ResolveActivityCall) -> RpcResult = {
        RpcResult.Ok("com.example.browser/.Main")
    },
    var statusBarHandler: (action: String) -> RpcResult = { RpcResult.Ok("") },
    var displaySizeHandler: (displayId: Int) -> RpcResult = { RpcResult.Ok("1080 2400") },
    var captureDisplayHandler:
        (
            displayId: Int,
            maxEdge: Int,
            quality: Int,
            rejectSecure: Boolean,
            computeGrid: Boolean,
        ) -> CaptureDisplayOutcome =
        { _, _, _, _, _ ->
            CaptureDisplayOutcome.Unavailable
        },
    var wmsCaptureExcludeActive: Boolean = false,
    var multiTapHandler:
        (displayId: Int, x: Int, y: Int, count: Int, gapMs: Long, tapMs: Long) -> RpcResult =
        { _, _, _, _, _, _ ->
            RpcResult.Ok("")
        },
    var textAsciiHandler: (displayId: Int, text: String) -> RpcResult = { _, _ ->
        RpcResult.Ok("")
    },
) : PrivilegedRpc {
    data class StartActivityCall(
        val displayId: Int,
        val userId: Int,
        val flags: Int,
        val noAnim: Boolean,
        val action: String?,
        val category: String?,
        val uri: String?,
        val pkg: String?,
        val component: String?,
    )

    data class ResolveActivityCall(
        val userId: Int,
        val action: String?,
        val uri: String?,
        val pkg: String?,
    )

    val events = CopyOnWriteArrayList<String>()
    val startCalls = CopyOnWriteArrayList<StartActivityCall>()
    val resolveCalls = CopyOnWriteArrayList<ResolveActivityCall>()
    val moveCalls = CopyOnWriteArrayList<Pair<Int, Int>>()
    val statusBarCalls = CopyOnWriteArrayList<String>()
    val displaySizeCalls = CopyOnWriteArrayList<Int>()
    val captureDisplayCalls = CopyOnWriteArrayList<String>()
    val listTaskCalls = java.util.concurrent.atomic.AtomicInteger(0)
    val multiTapCalls = CopyOnWriteArrayList<String>()
    val textAsciiCalls = CopyOnWriteArrayList<String>()

    override fun injectTap(displayId: Int, x: Int, y: Int, durationMs: Long): InjectOutcome {
        events += "tap:$displayId:$x,$y:$durationMs"
        return injectOutcome
    }

    override fun injectMultiTap(
        displayId: Int,
        x: Int,
        y: Int,
        count: Int,
        gapMs: Long,
        tapMs: Long,
    ): InjectOutcome =
        PrivilegedDaemonClient.toInjectOutcome(
            injectMultiTapResult(displayId, x, y, count, gapMs, tapMs),
        )

    override fun injectMultiTapResult(
        displayId: Int,
        x: Int,
        y: Int,
        count: Int,
        gapMs: Long,
        tapMs: Long,
    ): RpcResult {
        val entry = "multi_tap:$displayId:$x,$y:$count:$gapMs:$tapMs"
        events += entry
        multiTapCalls += entry
        return multiTapHandler(displayId, x, y, count, gapMs, tapMs)
    }

    override fun injectSwipe(
        displayId: Int,
        x1: Int,
        y1: Int,
        x2: Int,
        y2: Int,
        durationMs: Long,
        pressMs: Long,
        holdMs: Long,
    ): InjectOutcome {
        events += "swipe:$displayId:$x1,$y1->$x2,$y2:$durationMs:$pressMs:$holdMs"
        return injectOutcome
    }

    override fun injectKey(displayId: Int, keyCode: Int): InjectOutcome {
        events += "key:$displayId:$keyCode"
        return injectOutcome
    }

    override fun injectTextAscii(displayId: Int, text: String): InjectOutcome =
        PrivilegedDaemonClient.toInjectOutcome(injectTextAsciiResult(displayId, text))

    override fun injectTextAsciiResult(displayId: Int, text: String): RpcResult {
        val entry = "text_ascii:$displayId:$text"
        events += entry
        textAsciiCalls += entry
        return textAsciiHandler(displayId, text)
    }

    override fun listTasks(): List<RootTask>? =
        (listTasksResult() as? RpcResult.Ok)?.let { ok ->
            runCatching { PrivilegedActions.decodeTasksTsv(ok.payload) }.getOrNull()
        }

    override fun listTasksResult(): RpcResult {
        listTaskCalls.incrementAndGet()
        events += "list_tasks"
        return listTasksHandler()
    }

    override fun moveTask(taskId: Int, targetDisplayId: Int): RpcResult {
        events += "move_task:$taskId->$targetDisplayId"
        moveCalls += taskId to targetDisplayId
        return moveTaskHandler(taskId, targetDisplayId)
    }

    override fun startActivity(
        displayId: Int,
        userId: Int,
        flags: Int,
        noAnim: Boolean,
        action: String?,
        category: String?,
        uri: String?,
        pkg: String?,
        component: String?,
    ): RpcResult {
        val call =
            StartActivityCall(
                displayId,
                userId,
                flags,
                noAnim,
                action,
                category,
                uri,
                pkg,
                component,
            )
        events += "start_activity:$displayId:${component ?: pkg ?: action}"
        startCalls += call
        return startActivityHandler(call)
    }

    override fun resolveActivity(
        userId: Int,
        action: String?,
        uri: String?,
        pkg: String?,
    ): RpcResult {
        val call = ResolveActivityCall(userId, action, uri, pkg)
        events += "resolve_activity:$userId:${action.orEmpty()}:${uri.orEmpty()}:${pkg.orEmpty()}"
        resolveCalls += call
        return resolveActivityHandler(call)
    }

    override fun statusBar(action: String): RpcResult {
        events += "statusbar:$action"
        statusBarCalls += action
        return statusBarHandler(action)
    }

    override fun displaySize(displayId: Int): Pair<Int, Int>? {
        val res = displaySizeResult(displayId) as? RpcResult.Ok ?: return null
        val sp = res.payload.indexOf(' ')
        if (sp <= 0) return null
        val w = res.payload.substring(0, sp).toIntOrNull() ?: return null
        val h = res.payload.substring(sp + 1).trim().toIntOrNull() ?: return null
        return if (w > 0 && h > 0) w to h else null
    }

    override fun displaySizeResult(displayId: Int): RpcResult {
        events += "display_size:$displayId"
        displaySizeCalls += displayId
        return displaySizeHandler(displayId)
    }

    override fun captureDisplay(
        displayId: Int,
        maxEdge: Int,
        quality: Int,
        rejectSecure: Boolean,
        computeGrid: Boolean,
    ): CaptureDisplayOutcome {
        val entry = "capture_display:$displayId:$maxEdge:$quality:$rejectSecure:$computeGrid"
        events += entry
        captureDisplayCalls += entry
        return captureDisplayHandler(displayId, maxEdge, quality, rejectSecure, computeGrid)
    }

    override fun isWmsCaptureExcludeActive(context: Context): Boolean = wmsCaptureExcludeActive
}

internal class RecordingShell(
    private val handler: (String) -> CommandResult = { CommandResult(0, "", "") },
) : Shell {
    val commands = CopyOnWriteArrayList<String>()

    override fun run(command: String, timeoutMs: Long): CommandResult {
        commands += command
        return handler(command)
    }
}

/**
 * 一台假手机：按 AOSP 的样子回答 `cmd appops` 的 get、set，和 `am` 的开应用、列任务、挪任务。 [modes] 是包级模式（没有就是没设过、也没用过），
 * [uidModes] 是 uid 级的。[defaultMode] 是 TAKE_AUDIO_FOCUS 的默认模式：Android 17 的 HyperOS 上是
 * foreground，老系统是 allow。[log] 按先后记下每条命令，也给 [FakeAudioStore]、[FakeAgentDisplay] 记它们的动作，用来核对先后顺序。
 */
internal class FakePhone(val defaultMode: String = "foreground") : Shell {
    /** 屏 [display] 上的一个任务。 */
    data class Task(val id: Int, val packageName: String, val display: Int)

    val installed = mutableSetOf("com.miui.player", "com.example.video", "com.example.radio")
    val modes = HashMap<String, String>()
    val uidModes = HashMap<String, String>()
    var rootWorks = true

    /** 用户收回了 root：su 连起都起不来。 */
    var rootGone = false
    var setWorks = true

    /** 还能查成几次任务列表，之后都超时。 */
    var taskListsLeft = Int.MAX_VALUE

    /** 开着的任务，最上层的在前。 */
    val tasks = CopyOnWriteArrayList<Task>()
    val log = CopyOnWriteArrayList<String>()
    private var lastTask = 0

    override fun run(command: String, timeoutMs: Long): CommandResult {
        log += command
        if (rootGone) throw IOException("Cannot run program \"su\"")
        if (!rootWorks) return CommandResult(1, "", "su: permission denied")
        return when {
            command.startsWith("cmd appops ") -> appops(command.split(' '))
            command == "am stack list" -> taskList()
            command.startsWith("am start ") -> {
                val component = command.substringAfter(" -n ").substringBefore(' ').trim('\'')
                val display = command.substringAfter("--display ").substringBefore(' ').toInt()
                open(component.substringBefore('/'), display)
                CommandResult(0, "", "")
            }
            command.startsWith("am display move-stack ") -> {
                val (id, display) = command.split(' ').takeLast(2).map { it.toInt() }
                open(tasks.single { it.id == id }.packageName, display)
                CommandResult(0, "", "")
            }
            else -> CommandResult(0, "", "")
        }
    }

    /** 应用 [packageName] 到了屏 [display] 的最上层：已经开着就连任务一起挪过去。 */
    fun open(packageName: String, display: Int) {
        val id = tasks.firstOrNull { it.packageName == packageName }?.id ?: ++lastTask
        tasks.removeIf { it.id == id }
        tasks.add(0, Task(id, packageName, display))
    }

    private fun taskList(): CommandResult {
        if (taskListsLeft-- <= 0) return CommandResult(-1, "", CommandResult.TIMEOUT)
        val out =
            tasks.joinToString("\n") { task ->
                val top = tasks.first { it.display == task.display } == task
                "RootTask id=${task.id} bounds=[0,0][1080,2400] displayId=${task.display} userId=0\n" +
                    "  taskId=${task.id}: ${task.packageName}/.Main bounds=[0,0][1080,2400] userId=0 " +
                    "visible=$top topActivity=ComponentInfo{${task.packageName}/.Main}"
            }
        return CommandResult(0, out, "")
    }

    private fun appops(parts: List<String>): CommandResult {
        val pkg = parts[5].trim('\'')
        if (pkg !in installed) return CommandResult(255, "", "Error: No UID for $pkg in user 0")
        return when (parts[2]) {
            "get" -> {
                val out = buildString {
                    uidModes[pkg]?.let { append("Uid mode: TAKE_AUDIO_FOCUS: $it\n") }
                    val mode = modes[pkg]
                    when {
                        mode != null -> append("TAKE_AUDIO_FOCUS: $mode; time=+3m12s ago\n")
                        uidModes[pkg] == null ->
                            append("No operations.\nDefault mode: $defaultMode\n")
                    }
                }
                CommandResult(0, out, "")
            }
            "set" -> {
                if (!setWorks) return CommandResult(1, "", "timeout")
                modes[pkg] = parts[7]
                CommandResult(0, "", "")
            }
            else -> CommandResult(1, "", "unknown")
        }
    }

    fun mode(pkg: String): String = modes[pkg] ?: defaultMode
}

internal class FakeAudioStore(
    initial: Set<String> = emptySet(),
    private val log: MutableList<String>? = null,
) : AudioFocusGuard.Store {
    var entries: Set<String> = initial

    override fun load(): Set<String> = entries

    override fun save(entries: Set<String>) {
        this.entries = entries
        log?.add("save $entries")
    }
}

internal open class FakeScreenObserver(
    var mainSize: PhoneTools.Screen = PhoneTools.Screen(1080, 2400),
    var displaySizes: Map<Int, PhoneTools.Screen> = emptyMap(),
    var apps: List<InstalledApps.Launcher> = emptyList(),
    var home: String? = "com.miui.home",
    var foregroundByDisplay: MutableMap<Int, String> = HashMap(),
    var snapshotProvider: (Int, PhoneTools.Screen, Int) -> ScreenSnapshot? = { _, _, _ ->
        ScreenSnapshot(emptyList(), emptyList())
    },
    var snapshotResultProvider: ((Int, PhoneTools.Screen, Int) -> SnapshotResult)? = null,
    var rootsProvider: (Int, Boolean, Boolean) -> List<AccessibilityNodeInfo>? = { _, _, _ ->
        null
    },
    var mainLocked: Boolean = false,
    var deviceLockedState: Boolean = false,
    var imeOpen: Boolean = false,
    var clipboardWrites: MutableList<String> = CopyOnWriteArrayList(),
    var clipboardWriteRecords: MutableList<Pair<String, Boolean>> = CopyOnWriteArrayList(),
    var onWriteClipboard: ((String, Boolean) -> Unit)? = null,
    var clipboardWriteResult: Boolean = true,
    var fakeScreenshotBase64: String? = null,
    var fakeVisionGridProvider: (() -> ByteArray?)? = null,
    var passwordTyping: Boolean = false,
    var coverProvider: (Int, Int, Int, Int) -> Cover? = { _, _, _, _ -> null },
    var returnNullDisplaySize: Boolean = false,
) : ScreenObserver {
    override fun cover(displayId: Int, windowId: Int, x: Int, y: Int): Cover? =
        coverProvider(displayId, windowId, x, y)

    override fun locked(displayId: Int): Boolean = mainLocked

    override fun deviceLocked(): Boolean = deviceLockedState

    override fun imeShown(displayId: Int): Boolean = imeOpen

    override fun writeClipboard(text: String, sensitive: Boolean): Boolean {
        onWriteClipboard?.invoke(text, sensitive)
        clipboardWrites += text
        clipboardWriteRecords += text to sensitive
        return clipboardWriteResult
    }

    override fun captureBase64(displayId: Int, screen: PhoneTools.Screen): String? =
        fakeScreenshotBase64

    override fun captureVisionGrid(displayId: Int, screen: PhoneTools.Screen): ByteArray? =
        fakeVisionGridProvider?.invoke()

    override fun typingPassword(displayId: Int): Boolean = passwordTyping

    var snapshotCalls = 0
        private set

    var rootsCalls = 0
        private set

    override fun displaySize(displayId: Int): PhoneTools.Screen? =
        displaySizes[displayId] ?: if (returnNullDisplaySize) null else mainSize

    override fun snapshot(
        displayId: Int,
        screen: PhoneTools.Screen,
        maxNodes: Int,
    ): ScreenSnapshot? {
        snapshotCalls++
        return snapshotProvider(displayId, screen, maxNodes)
    }

    override fun snapshotResult(
        displayId: Int,
        screen: PhoneTools.Screen,
        maxNodes: Int,
    ): SnapshotResult {
        val override =
            snapshotResultProvider ?: return super.snapshotResult(displayId, screen, maxNodes)
        snapshotCalls++
        return override(displayId, screen, maxNodes)
    }

    override fun roots(
        displayId: Int,
        dropCache: Boolean,
        enableIfOff: Boolean,
    ): List<AccessibilityNodeInfo>? {
        rootsCalls++
        return rootsProvider(displayId, dropCache, enableIfOff)
    }

    override fun foregroundApp(displayId: Int): String? = foregroundByDisplay[displayId]

    override fun matchApps(query: String): List<InstalledApps.Launcher> {
        val q = query.trim()
        apps
            .filter { it.packageName == q || it.label.equals(q, ignoreCase = true) }
            .takeIf { it.isNotEmpty() }
            ?.let {
                return it
            }
        return apps.filter {
            it.label.contains(q, ignoreCase = true) || it.packageName.contains(q, ignoreCase = true)
        }
    }

    override fun homePackage(): String? = home

    override fun appLabel(packageName: String): String =
        apps.firstOrNull { it.packageName == packageName }?.label ?: packageName
}

internal class MemorySharedPreferences(initial: Map<String, Any?> = emptyMap()) :
    SharedPreferences {
    private val data = LinkedHashMap<String, Any?>(initial)

    override fun getAll(): MutableMap<String, *> = LinkedHashMap(data)

    override fun getString(key: String?, defValue: String?): String? =
        (data[key] as? String) ?: defValue

    override fun getStringSet(key: String?, defValues: MutableSet<String>?): MutableSet<String>? =
        data[key]?.let { values -> (values as Set<*>).mapTo(linkedSetOf()) { it as String } }
            ?: defValues

    override fun getInt(key: String?, defValue: Int): Int = (data[key] as? Int) ?: defValue

    override fun getLong(key: String?, defValue: Long): Long = (data[key] as? Long) ?: defValue

    override fun getFloat(key: String?, defValue: Float): Float = (data[key] as? Float) ?: defValue

    override fun getBoolean(key: String?, defValue: Boolean): Boolean =
        (data[key] as? Boolean) ?: defValue

    override fun contains(key: String?): Boolean = key in data

    override fun edit(): SharedPreferences.Editor = EditorImpl()

    override fun registerOnSharedPreferenceChangeListener(
        listener: SharedPreferences.OnSharedPreferenceChangeListener?,
    ) = Unit

    override fun unregisterOnSharedPreferenceChangeListener(
        listener: SharedPreferences.OnSharedPreferenceChangeListener?,
    ) = Unit

    private inner class EditorImpl : SharedPreferences.Editor {
        private val pending = LinkedHashMap<String, Any?>()
        private var clearAll = false

        override fun putString(key: String?, value: String?) = apply {
            if (key != null) pending[key] = value
        }

        override fun putStringSet(key: String?, values: MutableSet<String>?) = apply {
            if (key != null) pending[key] = values?.toSet()
        }

        override fun putInt(key: String?, value: Int) = apply {
            if (key != null) pending[key] = value
        }

        override fun putLong(key: String?, value: Long) = apply {
            if (key != null) pending[key] = value
        }

        override fun putFloat(key: String?, value: Float) = apply {
            if (key != null) pending[key] = value
        }

        override fun putBoolean(key: String?, value: Boolean) = apply {
            if (key != null) pending[key] = value
        }

        override fun remove(key: String?) = apply { if (key != null) pending[key] = null }

        override fun clear() = apply { clearAll = true }

        override fun commit(): Boolean {
            apply()
            return true
        }

        override fun apply() {
            if (clearAll) data.clear()
            for ((k, v) in pending) if (v == null) data.remove(k) else data[k] = v
        }
    }
}

internal fun testContext(packageName: String = "com.dzshzx.zeta.dev"): Context =
    object : ContextWrapper(null) {
        override fun getPackageName(): String = packageName
    }

internal fun testSettings(prefs: Map<String, Any?> = emptyMap()): Settings =
    Settings(MemorySharedPreferences(prefs), Any())

internal fun mcpToolCall(
    name: String,
    arguments: JsonObject = JsonObject(emptyMap()),
    id: Int = 1,
): JsonObject = buildJsonObject {
    put("jsonrpc", "2.0")
    put("id", id)
    put("method", "tools/call")
    put(
        "params",
        buildJsonObject {
            put("name", name)
            put("arguments", arguments)
        },
    )
}

internal fun toolResult(reply: JsonObject): JsonObject = reply.obj("result")!!

internal fun toolTextOf(reply: JsonObject): String {
    val content = toolResult(reply)["content"] as? JsonArray ?: return ""
    return (content.firstOrNull() as? JsonObject)?.str("text").orEmpty()
}

internal fun toolIsError(reply: JsonObject): Boolean = toolResult(reply).bool("isError") == true

internal fun testPhoneTools(
    context: Context = testContext(),
    settings: Settings = testSettings(),
    backend: String = "r-1",
    shell: Shell = RecordingShell(),
    clock: () -> Long = { 1_000L },
    sleep: (Long) -> Unit = {},
    main: MainThread = ImmediateMainThread(),
    observer: ScreenObserver = FakeScreenObserver(),
    mainInput: DisplayInputInjector = NoopInputInjector,
    privileged: PrivilegedRpc? = null,
    hideOverlaysForCapture: (Int, () -> CaptureDisplayOutcome) -> CaptureDisplayOutcome =
        { _, block ->
            block()
        },
    beforeCreate: (PhoneTools) -> Unit = {},
    onScreenGone: () -> Unit = {},
    isBusy: (PhoneTools) -> Boolean = { false },
    onChanged: () -> Unit = {},
    createDisplay: () -> AgentDisplay = { FakeAgentDisplay() },
    audio: AudioFocusGuard = AudioFocusGuard(shell, FakeAudioStore(), user = 0),
    slowAppMemory: SlowA11yAppMemory = SlowA11yAppMemory(),
): PhoneTools {
    val effectiveMainInput =
        if (mainInput !== NoopInputInjector) mainInput else privileged ?: NoopInputInjector
    val effectivePrivileged =
        privileged ?: (effectiveMainInput as? PrivilegedRpc) ?: NoopPrivilegedRpc
    return PhoneTools(
        context = context,
        settings = settings,
        backend = backend,
        beforeCreate = beforeCreate,
        onScreenGone = onScreenGone,
        isBusy = isBusy,
        onChanged = onChanged,
        shell = shell,
        clock = clock,
        sleep = sleep,
        main = main,
        observer = observer,
        mainInput = effectiveMainInput,
        privileged = effectivePrivileged,
        hideOverlaysForCapture = hideOverlaysForCapture,
        createDisplay = createDisplay,
        audioProvider = { audio },
        slowAppMemory = slowAppMemory,
    )
}
