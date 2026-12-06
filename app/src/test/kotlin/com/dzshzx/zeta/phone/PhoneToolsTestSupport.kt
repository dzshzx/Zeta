package com.dzshzx.zeta.phone

import android.content.Context
import android.content.ContextWrapper
import android.content.SharedPreferences
import android.view.accessibility.AccessibilityNodeInfo
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import com.dzshzx.zeta.phone.tools.Shell
import java.util.concurrent.CopyOnWriteArrayList
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** 纯 JVM 内存假后台屏：实现 [AgentDisplay]，可精确控制存活、休眠、唤醒失败与意外退出回调。 */
internal class FakeAgentDisplay(
    override val displayId: Int = 7,
    override val width: Int = 1080,
    override val height: Int = 2400,
    asleep: Boolean = false,
    var wakeResult: Boolean = true,
    var dieOnFailedWake: Boolean = false,
) : AgentDisplay {
    @Volatile
    override var alive: Boolean = true
        private set

    private val _asleep = MutableStateFlow(asleep)
    override val asleep: StateFlow<Boolean> = _asleep

    @Volatile override var onGone: (() -> Unit)? = null

    var wakeCalls = 0
        private set

    var sleepCalls = 0
        private set

    var closeCalls = 0
        private set

    override fun wake(): Boolean {
        wakeCalls++
        if (!alive) return false
        if (!wakeResult) {
            if (dieOnFailedWake) alive = false
            return false
        }
        _asleep.value = false
        return true
    }

    override fun sleep() {
        sleepCalls++
        if (alive) _asleep.value = true
    }

    override fun close() {
        closeCalls++
        if (!alive) return
        alive = false
        onGone = null
    }

    /** 模拟辅助进程意外退出（不经过 [close]）。 */
    fun crash() {
        if (!alive) return
        val callback = onGone
        alive = false
        onGone = null
        callback?.invoke()
    }
}

/** 纯 JVM 假主线程投递器：同步执行即时任务，延迟任务由测试手动触发。 */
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

/** 纯 JVM 假 root shell：记录每条命令，按前缀或自定义处理器返回结果。 */
internal class RecordingShell(
    private val handler: (String) -> CommandResult = { CommandResult(0, "", "") },
) : Shell {
    val commands = CopyOnWriteArrayList<String>()

    override fun run(command: String, timeoutMs: Long): CommandResult {
        commands += command
        return handler(command)
    }
}

/** 纯 JVM 假屏幕观察端口：可切换每次读屏返回的控件编号与桌面应用列表。 */
internal class FakeScreenObserver(
    var mainSize: PhoneTools.Screen = PhoneTools.Screen(1080, 2400),
    var apps: List<InstalledApps.Launcher> = emptyList(),
    var home: String? = "com.miui.home",
    var foregroundByDisplay: MutableMap<Int, String> = HashMap(),
    var snapshotProvider: (Int, PhoneTools.Screen, Int) -> ScreenSnapshot? = { _, _, _ ->
        ScreenSnapshot(emptyList(), emptyList())
    },
    var rootsProvider: (Int, Boolean, Boolean) -> List<AccessibilityNodeInfo>? = { _, _, _ ->
        null
    },
) : ScreenObserver {
    var snapshotCalls = 0
        private set

    var rootsCalls = 0
        private set

    override fun displaySize(displayId: Int): PhoneTools.Screen? = mainSize

    override fun snapshot(
        displayId: Int,
        screen: PhoneTools.Screen,
        maxNodes: Int,
    ): ScreenSnapshot? {
        snapshotCalls++
        return snapshotProvider(displayId, screen, maxNodes)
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

/** 纯 JVM 内存 [SharedPreferences]，免起 Robolectric 即可构造真实 [Settings]。 */
internal class MemorySharedPreferences(initial: Map<String, Any?> = emptyMap()) :
    SharedPreferences {
    private val data = LinkedHashMap<String, Any?>(initial)

    override fun getAll(): MutableMap<String, *> = LinkedHashMap(data)

    override fun getString(key: String?, defValue: String?): String? =
        (data[key] as? String) ?: defValue

    @Suppress("UNCHECKED_CAST")
    override fun getStringSet(key: String?, defValues: MutableSet<String>?): MutableSet<String>? =
        (data[key] as? Set<String>)?.toMutableSet() ?: defValues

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
    settings: Settings = testSettings(),
    shell: Shell = RecordingShell(),
    clock: () -> Long = { 1_000L },
    sleep: (Long) -> Unit = {},
    main: MainThread = ImmediateMainThread(),
    observer: ScreenObserver = FakeScreenObserver(),
    beforeCreate: (PhoneTools) -> Unit = {},
    onScreenGone: () -> Unit = {},
    isBusy: (PhoneTools) -> Boolean = { false },
    onChanged: () -> Unit = {},
    createDisplay: () -> AgentDisplay = { FakeAgentDisplay() },
): PhoneTools =
    PhoneTools(
        context = testContext(),
        settings = settings,
        backend = Backends.LOCAL,
        beforeCreate = beforeCreate,
        onScreenGone = onScreenGone,
        isBusy = isBusy,
        onChanged = onChanged,
        shell = shell,
        clock = clock,
        sleep = sleep,
        main = main,
        observer = observer,
        createDisplay = createDisplay,
    )
