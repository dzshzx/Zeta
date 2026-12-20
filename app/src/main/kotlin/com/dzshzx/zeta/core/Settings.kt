package com.dzshzx.zeta.core

import android.content.Context
import android.content.SharedPreferences
import android.view.Display
import androidx.compose.runtime.mutableStateOf
import com.dzshzx.zeta.BuildConfig
import java.io.File
import kotlin.properties.ReadWriteProperty
import kotlin.reflect.KProperty
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.longOrNull

const val MIN_INTERFACE_SCALE = 0.8f
const val MAX_INTERFACE_SCALE = 1.1f

/** 界面缩放比例（[Settings.interfaceScale]）收到允许的范围里；读写都经它。 */
fun normalizeInterfaceScale(value: Float): Float =
    if (value.isFinite()) value.coerceIn(MIN_INTERFACE_SCALE, MAX_INTERFACE_SCALE) else 1f

class Settings(private val prefs: SharedPreferences, private val owner: Any) {

    /** 「手机工具」开关变了时的回调：运行中的 `zeta-hub` 要跟着改。 */
    @Volatile private var phoneToolsObserver: (() -> Unit)? = null

    fun observePhoneTools(observer: () -> Unit) {
        phoneToolsObserver = observer
    }

    /** 手机工具后台保活开关（充电/WiFi）变了时的回调。 */
    @Volatile private var phoneKeepAliveObserver: (() -> Unit)? = null

    fun observePhoneKeepAlive(observer: () -> Unit) {
        phoneKeepAliveObserver = observer
    }

    /** 存储里全部的原始值（只读）：测试版读设备测试调短的计时器（[TestTimers]）用，不经各项设置。 */
    val stored: Map<String, *>
        get() = prefs.all

    private val reloads = ArrayList<() -> Unit>()

    private inner class Pref<T>(
        private val read: SharedPreferences.() -> T,
        private val write: SharedPreferences.Editor.(T) -> Unit,
        private val commit: Boolean,
        private val onChange: (T) -> Unit,
    ) : ReadWriteProperty<Any?, T> {
        private val state = mutableStateOf(prefs.read())

        init {
            onChange(state.value)
            reloads += { prefs.read().also { state.value = it }.let(onChange) }
        }

        override fun getValue(thisRef: Any?, property: KProperty<*>): T = state.value

        override fun setValue(thisRef: Any?, property: KProperty<*>, value: T) {
            if (value == state.value) return
            state.value = value
            val editor = prefs.edit().apply { write(value) }
            if (commit) editor.commit() else editor.apply()
            onChange(value)
        }
    }

    private fun <T> pref(
        read: SharedPreferences.() -> T,
        write: SharedPreferences.Editor.(T) -> Unit,
        commit: Boolean = false,
        onChange: (T) -> Unit = {},
    ): ReadWriteProperty<Any?, T> = Pref(read, write, commit, onChange)

    private fun pref(key: String, default: Boolean) =
        pref({ getBoolean(key, default) }, { putBoolean(key, it) })

    private fun pref(key: String, default: Float) =
        pref({ getFloat(key, default) }, { putFloat(key, it) })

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

    internal fun updateDarkThemeCache(dark: Boolean?) {
        if (dark == darkThemeCacheState.value) return
        darkThemeCacheState.value = dark
        val editor = prefs.edit()
        if (dark == null) editor.remove(KEY_DARK) else editor.putBoolean(KEY_DARK, dark)
        editor.apply()
    }

    /** 把手机工具（读屏、点按、Android 侧命令）交给 Claude。只影响之后新开的 Claude Code 进程；已经开着的对话下次重启进程时生效。 */
    var phoneTools: Boolean by
        pref(
            read = { getBoolean("phoneTools", true) },
            write = { putBoolean("phoneTools", it) },
            onChange = { phoneToolsObserver?.invoke() },
        )

    /** 充电时保持手机工具后台在线。 */
    var phoneKeepAliveCharging: Boolean by
        pref(
            read = { getBoolean("phoneKeepAliveCharging", false) },
            write = { putBoolean("phoneKeepAliveCharging", it) },
            onChange = { phoneKeepAliveObserver?.invoke() },
        )

    /** 连接 WiFi 时保持手机工具后台在线。 */
    var phoneKeepAliveWifi: Boolean by
        pref(
            read = { getBoolean("phoneKeepAliveWifi", false) },
            write = { putBoolean("phoneKeepAliveWifi", it) },
            onChange = { phoneKeepAliveObserver?.invoke() },
        )

    /** 手机工具当作“主屏”的屏幕编号。平时是 0；调试构建可以指到一块虚拟屏上，免得测试打扰用手机的人。正式版固定为 0，界面里没有入口，每次现读。 */
    val phoneDisplay: Int
        get() =
            if (BuildConfig.TEST_BUILD) prefs.getInt("phoneDisplay", Display.DEFAULT_DISPLAY)
            else Display.DEFAULT_DISPLAY

    /** Claude 打开应用时默认放到后台屏幕上，不占用主屏。立即生效：之后打开的应用放到哪块屏上。键名 backgroundScreen 是历史名字，存盘的键不改。 */
    var agentDisplay: Boolean by pref("backgroundScreen", true)

    /** 内置浏览器默认用桌面版布局；在浏览器页的菜单里改。 */
    var browserDesktop: Boolean by pref("browserDesktop", true)

    /** 顶部胶囊被拖到了哪（`CapsuleSpot.encode`），空串是没挪过。 */
    var capsuleSpot: String by
        pref(
            { getString("capsuleSpot", null).orEmpty() },
            { if (it.isEmpty()) remove("capsuleSpot") else putString("capsuleSpot", it) },
        )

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

    /** 是否每天最多自动检查一次 Android 应用更新（纯 Android 能力，存在本地 `zeta.xml`）。 */
    var autoUpdateCheck: Boolean by pref("autoUpdateCheck", true)

    /** 上次检查 Android 应用更新的毫秒时间戳。 */
    var updateCheckedAt: Long by
        pref({ getLong("updateCheckedAt", 0L) }, { putLong("updateCheckedAt", it) })

    /** 最近已发更新通知的新版本 versionCode。 */
    var updateNotified: Int by
        pref({ getInt("updateNotified", 0) }, { putInt("updateNotified", it) })

    /** 数字助理绑定的远程主机编号；null 表示未绑定，需用户在设置或助理页选择远程主机。 */
    var assistantBackend: String? by optionalString("assistantBackend")

    /** 数字助理新开的对话用的命令行工具；null 表示跟随绑定主机的默认工具。只影响数字助理开的对话。 */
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

    /** 去掉旧版留下、现在没有对应设置项的一个键。 */
    internal fun forget(key: String) = prefs.edit().remove(key).apply()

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
                    ?: run {
                        val prefs = app.getSharedPreferences(FILE, Context.MODE_PRIVATE)
                        migrateLegacyHubUpdatePrefs(prefs, File(app.filesDir, "hub/zeta.json"))
                        Settings(prefs, app).also { shared = it }
                    }
            }
        }

        /**
         * 从旧版 `files/hub/zeta.json` 一次性迁回仅限 Android 的更新偏好（`autoUpdateCheck` / `updateCheckedAt` /
         * `updateNotified`），避免老用户升级后关闭的自动检查设置静默丢失。 仅在 `zeta.xml` 尚未包含这三项时执行一次，不写 `zeta.json` 以免与
         * `zeta-hub` 并发写冲突。
         */
        private fun migrateLegacyHubUpdatePrefs(prefs: SharedPreferences, hubFile: File) {
            if (
                prefs.contains("autoUpdateCheck") ||
                    prefs.contains("updateCheckedAt") ||
                    prefs.contains("updateNotified") ||
                    !hubFile.isFile
            ) {
                return
            }
            val root =
                runCatching { Json.parseToJsonElement(hubFile.readText()).jsonObject }.getOrNull()
                    ?: return
            fun valueOf(key: String) = (root[key] as? JsonObject)?.get("v") as? JsonPrimitive
            val auto = valueOf("autoUpdateCheck")?.booleanOrNull
            val checkedAt = valueOf("updateCheckedAt")?.longOrNull
            val notified = valueOf("updateNotified")?.intOrNull
            if (auto == null && checkedAt == null && notified == null) return
            val editor = prefs.edit()
            auto?.let { editor.putBoolean("autoUpdateCheck", it) }
            checkedAt?.let { editor.putLong("updateCheckedAt", it) }
            notified?.let { editor.putInt("updateNotified", it) }
            editor.commit()
        }
    }
}
