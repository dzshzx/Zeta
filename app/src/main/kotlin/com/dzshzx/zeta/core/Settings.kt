package com.dzshzx.zeta.core

import android.content.Context
import android.content.SharedPreferences
import android.view.Display
import androidx.compose.runtime.mutableStateOf
import com.dzshzx.zeta.BuildConfig
import kotlin.properties.ReadWriteProperty
import kotlin.reflect.KProperty

const val MIN_INTERFACE_SCALE = 0.8f
const val MAX_INTERFACE_SCALE = 1.1f

/** 界面缩放比例（[Settings.interfaceScale]）收到允许的范围里；读写都经它。 */
fun normalizeInterfaceScale(value: Float): Float =
    if (value.isFinite()) value.coerceIn(MIN_INTERFACE_SCALE, MAX_INTERFACE_SCALE) else 1f

/**
 * Android 端独有的设置（存在 SharedPreferences [FILE] 里）：Linux 环境、共享文件夹、 手机工具与后台屏开关、数字助理、界面缩放、屏幕常亮和朗读等。
 * 归属共用中枢的跨端设置（设备清单、主题、网络图、更新偏好、Claude 本地选项、排序、置顶、常用指令）均由 `zeta-hub` 持久化在 `files/hub/zeta.json`；这里仅为
 * `dark` 保留一份冷启动首帧只读缓存（[darkThemeCache]）。
 *
 * 全进程一份（[shared]，手机上经 app 的 Settings.of(context) 取）。每一项都用 [pref] 声明，底下是一份
 * mutableStateOf：界面读了就跟着变，写了马上生效，哪个线程上读写都行。备份导入（[restore]）写完存储后各项按存下来的值重读，界面不用另外刷新。
 * 存成清单的几项（定时任务、通知触发）不在这里，见 [PrefsListStore]：它们要在锁里读改写，改完还有别的事要做。
 */
class Settings(private val prefs: SharedPreferences, private val owner: Any) {

    /** 运行中 `zeta-hub` 需要的 Android 侧运行配置（`sharedFolders`、`localEnv`、`phoneTools`）变更回调。 */
    @Volatile private var runtimeConfigObserver: ((Set<String>) -> Unit)? = null

    /** 注册运行期配置变更回调；传 null 清除。 */
    fun observeRuntimeConfig(observer: ((Set<String>) -> Unit)?) {
        runtimeConfigObserver = observer
    }

    /** 存储里全部的原始值（只读）：测试版读设备测试调短的计时器（[TestTimers]）用，不经各项设置。 */
    val stored: Map<String, *>
        get() = prefs.all

    /** 各项按存储重读自己（[restore] 之后）。要在各项之前初始化。 */
    private val reloads = ArrayList<() -> Unit>()

    /**
     * 一项设置：建好时从存储读出来放进 mutableStateOf，写的时候先换掉它再存盘（[commit] 时同步写盘）。 [onChange]
     * 在读出、写入、重读后各调一次，给要把值交给别处的项用；[runtimeKey] 非空时，修改后通知运行中的 `zeta-hub`。
     */
    private inner class Pref<T>(
        private val read: SharedPreferences.() -> T,
        private val write: SharedPreferences.Editor.(T) -> Unit,
        private val commit: Boolean,
        private val onChange: (T) -> Unit,
        private val runtimeKey: String?,
    ) : ReadWriteProperty<Any?, T> {
        private val state = mutableStateOf(prefs.read())

        init {
            onChange(state.value)
            reloads += { prefs.read().also { state.value = it }.let(onChange) }
        }

        override fun getValue(thisRef: Any?, property: KProperty<*>): T = state.value

        override fun setValue(thisRef: Any?, property: KProperty<*>, value: T) {
            if (value == state.value) return // 同一个值不重写存储、不重跑 onChange，调用处不用先比较
            state.value = value
            val editor = prefs.edit().apply { write(value) }
            if (commit) editor.commit() else editor.apply()
            onChange(value)
            if (runtimeKey != null) runtimeConfigObserver?.invoke(setOf(runtimeKey))
        }
    }

    private fun <T> pref(
        read: SharedPreferences.() -> T,
        write: SharedPreferences.Editor.(T) -> Unit,
        commit: Boolean = false,
        onChange: (T) -> Unit = {},
        runtimeKey: String? = null,
    ): ReadWriteProperty<Any?, T> = Pref(read, write, commit, onChange, runtimeKey)

    private fun pref(key: String, default: Boolean) =
        pref({ getBoolean(key, default) }, { putBoolean(key, it) })

    private fun pref(key: String, default: Float) =
        pref({ getFloat(key, default) }, { putFloat(key, it) })

    /** 没设过时为 null；写 null 删掉这一项。 */
    private fun optionalString(key: String) =
        pref({ getString(key, null) }, { if (it == null) remove(key) else putString(key, it) })

    private fun stringSet(key: String, commit: Boolean = false) =
        pref({ getStringSet(key, null)?.toSet().orEmpty() }, { putStringSet(key, it) }, commit)

    private val darkThemeCacheState =
        mutableStateOf(if (prefs.contains(KEY_DARK)) prefs.getBoolean(KEY_DARK, false) else null)

    init {
        reloads += {
            darkThemeCacheState.value =
                if (prefs.contains(KEY_DARK)) prefs.getBoolean(KEY_DARK, false) else null
        }
    }

    /**
     * 外观深浅色的冷启动首帧只读缓存（null 跟随系统，true 深色，false 浅色）： 仅由中枢推送/更新 `dark` 时单向刷新（[updateDarkThemeCache]），
     * 不反向推回中枢，避免 Activity 首帧渲染前等待 `zeta-hub` 拉起而闪屏。
     */
    val darkThemeCache: Boolean?
        get() = darkThemeCacheState.value

    /** 单向刷新冷启动首帧用的深浅色缓存（仅在读到或写入中枢 `dark` 后调用）。 */
    internal fun updateDarkThemeCache(dark: Boolean?) {
        if (dark == darkThemeCacheState.value) return
        darkThemeCacheState.value = dark
        val editor = prefs.edit()
        if (dark == null) editor.remove(KEY_DARK) else editor.putBoolean(KEY_DARK, dark)
        editor.apply()
    }

    /**
     * 共享文件夹（JSON 数组）。改动对之后进入环境的命令生效，已经在跑的对话看不到新加的。 进入环境的脚本要用这份清单，而 LinuxEnv 拿不到 Settings：每次变了都交给
     * [SharedFolders.current]。
     */
    var sharedFolders: List<SharedFolder> by
        pref(
            read = { SharedFolders.decode(getString("sharedFolders", null)) },
            write = { putString("sharedFolders", SharedFolders.encode(it)) },
            onChange = { SharedFolders.current = it },
            runtimeKey = "sharedFolders",
        )

    /** Linux 环境和默认工作目录；还没识别出环境时为 null。 */
    var env: LinuxEnvConfig? by
        pref(
            read = {
                getString("user", null)?.let { user ->
                    val home = getString("home", "/root")!!
                    LinuxEnvConfig(
                        rootfs = getString("rootfs", LinuxEnv.OWN_ROOTFS)!!,
                        user = user,
                        uid = getInt("uid", 0),
                        gid = getInt("gid", 0),
                        home = home,
                        defaultCwd = getString("cwd", null) ?: home,
                    )
                }
            },
            write = { value ->
                if (value == null) {
                    remove("user")
                } else {
                    putString("rootfs", value.rootfs)
                        .putString("user", value.user)
                        .putInt("uid", value.uid)
                        .putInt("gid", value.gid)
                        .putString("home", value.home)
                        .putString("cwd", value.defaultCwd)
                }
            },
            runtimeKey = "localEnv",
        )

    /** 把手机工具（读屏、点按、Android 侧命令）交给 Claude。只影响之后新开的 Claude Code 进程；已经开着的对话下次重启进程时生效。 */
    var phoneTools: Boolean by
        pref(
            read = { getBoolean("phoneTools", true) },
            write = { putBoolean("phoneTools", it) },
            runtimeKey = "phoneTools",
        )

    /** 手机工具当作“主屏”的屏幕编号。平时是 0；调试构建可以指到一块虚拟屏上，免得测试打扰用手机的人。正式版固定为 0，界面里没有入口，每次现读。 */
    val phoneDisplay: Int
        get() =
            if (BuildConfig.TEST_BUILD) prefs.getInt("phoneDisplay", Display.DEFAULT_DISPLAY)
            else Display.DEFAULT_DISPLAY

    /** Claude 打开应用时默认放到后台屏幕上，不占用主屏。立即生效：之后打开的应用放到哪块屏上。键名 backgroundScreen 是历史名字，存盘的键不改。 */
    var agentDisplay: Boolean by pref("backgroundScreen", true)

    /**
     * 为后台运行禁掉了音频焦点、还没恢复的应用（“包名=原来的设置”，见 AudioFocusGuard）。 同步写盘：先记下再改，改完马上被杀，下次启动也知道要改回什么。不要在界面线程上写。
     */
    var mutedApps: Set<String> by stringSet("mutedApps", commit = true)

    /** 一轮回答完了自动朗读（见 core/voice/ReadAloud.kt）。 */
    var autoReadAnswers: Boolean by pref("autoReadAnswers", false)

    /** 外观：界面缩放比例（1 为系统默认大小）。界面读写时按 normalizeInterfaceScale 收到允许的范围里。 */
    var interfaceScale: Float by pref("interfaceScale", 1f)

    /** 对话进行中、Zeta 在前台时保持屏幕常亮。 */
    var keepScreenOn: Boolean by pref("keepScreenOn", true)

    /** 数字助理新开的对话用的命令行工具；null 表示跟随手机本机默认工具。只影响数字助理开的对话。 */
    var assistantHarness: String? by optionalString("assistantHarness")

    /** 数字助理新开的对话用的模型；null 表示跟随 Claude Code（新对话的默认模型）。只影响数字助理开的对话。 */
    var assistantModel: String? by optionalString("assistantModel")

    /** 数字助理新开的对话用的思考强度；null 表示跟随 Claude Code（按模型存的默认）。只影响数字助理开的对话。 */
    var assistantEffort: String? by optionalString("assistantEffort")

    /**
     * 测试版调试应用内更新用的覆盖（[com.dzshzx.zeta.core.update.UpdateTrust]）：清单地址、信任的签名证书（SHA-256）。
     * 只由调试工具（tools/vd prefs-set）写，界面里没有入口，每次现读；正式版不读。
     */
    val updateDevManifest: String?
        get() = prefs.getString("updateDevManifest", null)?.takeIf { it.isNotBlank() }

    val updateDevCert: String?
        get() =
            prefs.getString("updateDevCert", null)?.trim()?.lowercase()?.takeIf { it.isNotEmpty() }

    /** 存下来的全部设置的一份快照（备份导出、导入前比对用）。 */
    fun snapshot(): Map<String, *> = HashMap(prefs.all)

    /** 备份导入：一次写入这些项，值为 null 的删掉；写成了各项按存下来的值重读。写完才返回，成功返回 true。 */
    fun restore(values: Map<String, Any?>): Boolean {
        val editor = prefs.edit()
        for ((key, value) in values) {
            when (value) {
                null -> editor.remove(key)
                is Boolean -> editor.putBoolean(key, value)
                is Int -> editor.putInt(key, value)
                is Long -> editor.putLong(key, value)
                is Float -> editor.putFloat(key, value)
                is String -> editor.putString(key, value)
                is Set<*> -> editor.putStringSet(key, value.filterIsInstance<String>().toSet())
                else -> return false
            }
        }
        if (!editor.commit()) return false
        reloads.forEach { it() }
        val runtimeKeys = buildSet {
            if ("sharedFolders" in values) add("sharedFolders")
            if ("phoneTools" in values) add("phoneTools")
            if ("cwd" in values || "user" in values || "rootfs" in values) add("localEnv")
        }
        if (runtimeKeys.isNotEmpty()) runtimeConfigObserver?.invoke(runtimeKeys)
        return true
    }

    companion object {
        /** 设置文件的名字（shared_prefs/zeta.xml）。别处要往里存东西的（各个 [PrefsListStore]、闹钟登记、无障碍守护）也用它。 */
        const val FILE = "zeta"
        private const val KEY_DARK = "dark"

        @Volatile private var shared: Settings? = null

        /** 本进程的那一份设置，存在 SharedPreferences [FILE] 里；换了 Application（单元测试里每个用例）就换一份。 */
        fun of(context: Context): Settings {
            val app = context.applicationContext
            shared
                ?.takeIf { it.owner === app }
                ?.let {
                    return it
                }
            return synchronized(this) {
                shared?.takeIf { it.owner === app }
                    ?: Settings(app.getSharedPreferences(FILE, Context.MODE_PRIVATE), app).also {
                        shared = it
                    }
            }
        }
    }
}
