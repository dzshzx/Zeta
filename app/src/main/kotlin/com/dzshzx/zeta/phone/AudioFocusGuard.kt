package com.dzshzx.zeta.phone

import android.content.Context
import com.dzshzx.zeta.core.CommandResult
import com.dzshzx.zeta.core.RootExec
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.phone.tools.PrivilegedShell
import com.dzshzx.zeta.phone.tools.Shell
import kotlin.concurrent.thread

/**
 * AppOps 读写后端抽象：默认走 [DaemonFirstAppOpsBackend]（优先常驻特权守护，遇权限/服务/通道故障时无缝回落 [ShellAppOpsBackend]）；
 * 纯单测可直接注入假实现或 [ShellAppOpsBackend]。
 */
internal interface AppOpsBackend {
    sealed interface GetResult {
        data class Ok(val modes: AudioFocusGuard.Modes) : GetResult

        data object NoUid : GetResult

        data object TransientError : GetResult
    }

    fun get(user: Int, packageName: String, opCode: Int): GetResult

    fun set(user: Int, packageName: String, opCode: Int, mode: String): Boolean
}

/** 通过 `cmd appops` Shell 命令读写的回退后端。 */
internal class ShellAppOpsBackend(private val shell: Shell) : AppOpsBackend {
    override fun get(user: Int, packageName: String, opCode: Int): AppOpsBackend.GetResult =
        AudioFocusGuard.parseGetResult(exec("get", user, packageName, opCode, null))

    override fun set(user: Int, packageName: String, opCode: Int, mode: String): Boolean =
        exec("set", user, packageName, opCode, mode).exitCode == 0

    private fun exec(
        verb: String,
        user: Int,
        packageName: String,
        opCode: Int,
        mode: String?,
    ): CommandResult = runCatching {
        val opName =
            if (opCode == PrivilegedActions.OP_TAKE_AUDIO_FOCUS) AudioFocusGuard.OP
            else opCode.toString()
        shell.run(
            "cmd appops $verb --user $user ${RootExec.quote(packageName)} $opName" +
                (mode?.let { " $it" } ?: ""),
            AudioFocusGuard.ROOT_TIMEOUT_MS,
        )
    }
        .getOrElse { CommandResult(-1, "", it.toString()) }
}

/**
 * 守护优先的 AppOps 后端：
 * - `ERR_NO_UID` 直接映射 [AppOpsBackend.GetResult.NoUid]（触发 `FORGET`，不回落 Shell）；
 * - `ERR_PERM` 记录单实例权限降级标志并无缝回落 [ShellAppOpsBackend]，后续同类调用不再重复打失败 RPC；
 * - `Unavailable`、`Uncertain`、`ERR_NO_SERVICE` 等临时/服务异常无缝回落 [ShellAppOpsBackend]。
 */
internal class DaemonFirstAppOpsBackend(
    private val daemon: PrivilegedDaemonClient,
    fallbackShell: Shell,
) : AppOpsBackend {
    private val fallback = ShellAppOpsBackend(fallbackShell)
    @Volatile private var permDegraded = false

    override fun get(user: Int, packageName: String, opCode: Int): AppOpsBackend.GetResult {
        if (permDegraded) return fallback.get(user, packageName, opCode)
        return when (val res = daemon.appOpsGet(user, packageName, opCode)) {
            is RpcResult.Ok -> {
                val parsed = PrivilegedDaemonClient.parseAppOpsOk(res.payload)
                if (parsed != null) {
                    AppOpsBackend.GetResult.Ok(
                        AudioFocusGuard.Modes(
                            packageMode = parsed.packageMode,
                            uidMode = parsed.uidMode,
                            defaultMode = parsed.defaultMode,
                        ),
                    )
                } else {
                    fallback.get(user, packageName, opCode)
                }
            }
            is RpcResult.Err ->
                when (res.code) {
                    PrivilegedActions.ERR_NO_UID -> AppOpsBackend.GetResult.NoUid
                    PrivilegedActions.ERR_BAD_ARGS -> AppOpsBackend.GetResult.TransientError
                    PrivilegedActions.ERR_PERM -> {
                        permDegraded = true
                        fallback.get(user, packageName, opCode)
                    }
                    else -> fallback.get(user, packageName, opCode)
                }
            RpcResult.Unavailable,
            RpcResult.Uncertain -> fallback.get(user, packageName, opCode)
        }
    }

    override fun set(user: Int, packageName: String, opCode: Int, mode: String): Boolean {
        if (permDegraded) return fallback.set(user, packageName, opCode, mode)
        return when (val res = daemon.appOpsSet(user, packageName, opCode, mode)) {
            is RpcResult.Ok -> true
            is RpcResult.Err ->
                when (res.code) {
                    PrivilegedActions.ERR_NO_UID,
                    PrivilegedActions.ERR_BAD_ARGS -> false
                    PrivilegedActions.ERR_PERM -> {
                        permDegraded = true
                        fallback.set(user, packageName, opCode, mode)
                    }
                    else -> fallback.set(user, packageName, opCode, mode)
                }
            RpcResult.Unavailable,
            RpcResult.Uncertain -> fallback.set(user, packageName, opCode, mode)
        }
    }
}

/**
 * 后台屏幕上的应用不抢音频焦点：应用在醒着的后台屏幕上时，用 appops 把它的 TAKE_AUDIO_FOCUS 设成 ignore，
 * 它在那边放声音也拿不到焦点，用户在主屏上听的东西不会被停掉。离开后台屏幕时改回原来的模式： 到了主屏上（show_to_user、open_app
 * 开到主屏、用户自己在主屏上打开它），或者它所在的后台屏幕都睡下或关了；屏再醒来时，还在上面的应用重新禁（[mute]）。
 *
 * - 只改原来是平常模式的：allow，或者 foreground（在前台才给焦点，Android 17 的 HyperOS 上几乎所有应用都是它）。 设成 ignore、deny、default
 *   的，和 uid 级单独设过的不碰；正开在主屏前台（用户正在用）的也不改。 改回时写回读到的那个模式，不一律写 allow。
 * - 改之前先把“包名=原来的模式”记进设置（测试版和正式版的设置各是各的，各还原各的）。Zeta 中途被杀、 或某次没改回去，进程启动和后台屏幕新建、睡下、关闭时补上。被强行停止或卸载以后，要等
 *   Zeta 的进程再启动才补得上。
 * - 改回之前先看它还是不是 ignore：期间被别人改过、或者应用重装过，就不覆盖，只丢掉记录。
 *
 * 每个进程一份（[of]）。要调特权守护或 root 命令，不要在界面线程上调用（[onWindowShown] 除外，它自己另起线程）。
 */
internal class AudioFocusGuard(
    private val backend: AppOpsBackend,
    private val store: Store,
    private val user: Int,
) {
    constructor(
        shell: Shell,
        store: Store,
        user: Int,
    ) : this(backend = ShellAppOpsBackend(shell), store = store, user = user)

    /** 记录存在哪：一项一个“包名=原来的模式”。写完要已写入磁盘：记录是为了 Zeta 被杀以后还原用的。 */
    interface Store {
        fun load(): Set<String>

        fun save(entries: Set<String>)
    }

    /** `cmd appops get <包名> TAKE_AUDIO_FOCUS` 读出来的：包级模式（没设过、也没用过时是 null）、uid 级模式、这个操作的默认模式。 */
    class Modes(val packageMode: String?, val uidMode: String?, val defaultMode: String?)

    /** 改回时怎么做。 */
    enum class Restore {
        /** 还是 ignore：写回原来的模式。 */
        WRITE,

        /** 已经不是 ignore（被别人改过、重装过）或者应用没了：不写，丢掉记录。 */
        FORGET,

        /** 读不出来（没有 root、超时）：记录留着，下次再补。 */
        LATER,
    }

    private enum class MuteOutcome {
        MUTED,
        SKIPPED_MAIN_FOREGROUND,
        SKIPPED_POLICY,
        TRANSIENT_FAILURE,
    }

    private val lock = Any()
    private val stateLock = Any()

    private var loaded: MutableMap<String, String>? = null
    /** 内存缓存：记录近期确认不可改（policy skip）或已查询过原模式的包，避免重复 `appops_get` IPC。 */
    private val skippedPolicyPackages = HashSet<String>()

    private class VirtualDisplayHook(
        val mainForeground: () -> String?,
        val onForegroundPackage: (String) -> Unit,
    )

    private val owners = HashMap<String, MutableSet<Int>>()
    private val virtualDisplays = HashMap<Int, VirtualDisplayHook>()
    private val lastVirtualPackage = HashMap<Int, String>()
    private val attemptedUnmuted = HashMap<Int, MutableSet<String>>()
    private val displayGen = HashMap<Int, Long>()
    private var nextVirtualGen = 0L

    @Volatile private var mutedNow: Set<String> = emptySet()

    private fun records(): MutableMap<String, String> =
        loaded
            ?: decode(store.load()).toMutableMap().also {
                loaded = it
                mutedNow = it.keys.toSet()
            }

    private fun save(records: MutableMap<String, String>) {
        store.save(encode(records))
        mutedNow = records.keys.toSet()
    }

    /**
     * [packageName] 要开到后台屏幕 [display] 上，或者这块屏要醒来、它还在上面：先禁掉它的音频焦点。已经禁着就只记下这块屏也要它。 [mainForeground]
     * 给出主屏前台的应用，正好是它（用户正在用）就不改。返回禁着没有。
     */
    fun mute(packageName: String, display: Int, mainForeground: () -> String?): Boolean =
        synchronized(lock) {
            muteAttemptLocked(packageName, display, mainForeground) == MuteOutcome.MUTED
        }

    private fun muteAttemptLocked(
        packageName: String,
        display: Int,
        mainForeground: () -> String?,
    ): MuteOutcome {
        if (!validPackage(packageName)) return MuteOutcome.SKIPPED_POLICY
        val records = records()
        if (packageName !in records) {
            if (mainForeground() == packageName) return MuteOutcome.SKIPPED_MAIN_FOREGROUND
            if (packageName in skippedPolicyPackages) return MuteOutcome.SKIPPED_POLICY
            val getResult = backend.get(user, packageName, PrivilegedActions.OP_TAKE_AUDIO_FOCUS)
            val modes =
                when (getResult) {
                    is AppOpsBackend.GetResult.Ok -> getResult.modes
                    AppOpsBackend.GetResult.NoUid -> {
                        skippedPolicyPackages += packageName
                        return MuteOutcome.SKIPPED_POLICY
                    }
                    AppOpsBackend.GetResult.TransientError -> return MuteOutcome.TRANSIENT_FAILURE
                }
            val original = originalMode(modes)
            if (original == null) {
                skippedPolicyPackages += packageName
                return MuteOutcome.SKIPPED_POLICY
            }
            // 先记下再改：异步落盘，改完被杀由启动期 restoreLeftovers() 兜底
            records[packageName] = original
            save(records)
            if (!backend.set(user, packageName, PrivilegedActions.OP_TAKE_AUDIO_FOCUS, IGNORE)) {
                // 没改成也可能其实改了：按留下的记录处理，还是 ignore 就改回去
                restoreLocked(packageName)
                return MuteOutcome.TRANSIENT_FAILURE
            }
        }
        owners.getOrPut(packageName, ::HashSet) += display
        return MuteOutcome.MUTED
    }

    /** [packageName] 到了主屏上：不管为哪块后台屏幕改的，都改回去。同时清掉虚拟屏侧的同包缓存，下次回到虚拟屏时会重新静音。 */
    fun movedToMain(packageName: String): Unit =
        synchronized(lock) {
            skippedPolicyPackages.remove(packageName)
            clearVirtualPackageLocked(packageName)
            if (packageName !in records()) return
            owners.remove(packageName)
            restoreLocked(packageName)
        }

    /** 后台屏幕 [display] 睡下或关了：只为它改的改回去，顺带补上留下来的。 */
    fun screenGone(display: Int) =
        synchronized(lock) {
            clearVirtualDisplayLocked(display)
            owners.values.forEach { it.remove(display) }
            owners.values.removeAll { it.isEmpty() }
            if (owners.isEmpty()) skippedPolicyPackages.clear()
            restoreLeftoversLocked()
        }

    /** 补还原：记着改过、但没有哪块活着的后台屏幕要它的。进程启动、后台屏幕新建时调用。 */
    fun restoreLeftovers() = synchronized(lock) { restoreLeftoversLocked() }

    /** 登记一块活跃虚拟屏：收到该屏窗口切换事件时自动追踪跨应用跳转、刷新顶层包名并补静音。 */
    fun registerVirtualDisplay(
        displayId: Int,
        mainForeground: () -> String?,
        onForegroundPackage: (String) -> Unit,
    ) =
        synchronized(stateLock) {
            virtualDisplays[displayId] = VirtualDisplayHook(mainForeground, onForegroundPackage)
            lastVirtualPackage.remove(displayId)
            attemptedUnmuted.remove(displayId)
            displayGen[displayId] = ++nextVirtualGen
        }

    /** 虚拟屏休眠或释放后注销跨应用追踪。 */
    fun unregisterVirtualDisplay(displayId: Int) = clearVirtualDisplayLocked(displayId)

    private fun clearVirtualDisplayLocked(displayId: Int) =
        synchronized(stateLock) {
            virtualDisplays.remove(displayId)
            lastVirtualPackage.remove(displayId)
            attemptedUnmuted.remove(displayId)
            displayGen.remove(displayId)
        }

    private fun clearVirtualPackageLocked(packageName: String) =
        synchronized(stateLock) {
            lastVirtualPackage.entries.removeAll { it.value == packageName }
            attemptedUnmuted.values.forEach { it.remove(packageName) }
            attemptedUnmuted.entries.removeAll { it.value.isEmpty() }
        }

    /**
     * 无障碍服务看到 [packageName] 的窗口出现在 [displayId] 上：
     * - 主屏（[mainDisplay]）：若是已禁音频焦点的包，另起线程改回去（用户自己在主屏打开了它）；
     * - 活跃虚拟屏：按 `(displayId, packageName)` 跟踪已尝试状态与单调序号 `gen`，避免主屏前台同包时反复起线程， 同时在临时 `appops`
     *   失败时清理重试标记，且仅当 `gen` 仍为当前值时刷新顶层应用名。
     */
    fun onWindowShown(packageName: String?, displayId: Int, mainDisplay: () -> Int) {
        if (packageName == null) return
        if (displayId == mainDisplay()) {
            if (packageName !in mutedNow) return
            thread(name = "zeta-audio-focus", isDaemon = true) { movedToMain(packageName) }
            return
        }
        if (!validPackage(packageName) || packageName in VIRTUAL_IGNORED_PACKAGES) return
        val (hook, gen) =
            synchronized(stateLock) {
                val activeHook = virtualDisplays[displayId] ?: return
                val prev = lastVirtualPackage[displayId]
                if (prev == packageName) {
                    if (
                        packageName in mutedNow ||
                            packageName in attemptedUnmuted[displayId].orEmpty()
                    ) {
                        return
                    }
                } else {
                    lastVirtualPackage[displayId] = packageName
                    attemptedUnmuted.remove(displayId)
                }
                attemptedUnmuted.getOrPut(displayId, ::HashSet) += packageName
                val currentGen = ++nextVirtualGen
                displayGen[displayId] = currentGen
                activeHook to currentGen
            }
        thread(name = "zeta-audio-focus", isDaemon = true) {
            val notify =
                synchronized(lock) {
                    val stillActive =
                        synchronized(stateLock) { virtualDisplays[displayId] === hook }
                    if (!stillActive) return@synchronized false
                    val outcome = muteAttemptLocked(packageName, displayId, hook.mainForeground)
                    synchronized(stateLock) {
                        if (
                            outcome == MuteOutcome.TRANSIENT_FAILURE &&
                                lastVirtualPackage[displayId] == packageName
                        ) {
                            attemptedUnmuted[displayId]?.remove(packageName)
                            if (attemptedUnmuted[displayId]?.isEmpty() == true) {
                                attemptedUnmuted.remove(displayId)
                            }
                        }
                        virtualDisplays[displayId] === hook && displayGen[displayId] == gen
                    }
                }
            if (notify) hook.onForegroundPackage(packageName)
        }
    }

    private fun restoreLeftoversLocked() {
        records().keys.filter { it !in owners }.forEach(::restoreLocked)
    }

    private fun restoreLocked(packageName: String) {
        val records = records()
        val original = records[packageName] ?: return
        when (
            restoreAction(backend.get(user, packageName, PrivilegedActions.OP_TAKE_AUDIO_FOCUS))
        ) {
            Restore.WRITE ->
                if (
                    !backend.set(user, packageName, PrivilegedActions.OP_TAKE_AUDIO_FOCUS, original)
                ) {
                    return
                }
            Restore.LATER -> return
            Restore.FORGET -> Unit
        }
        records.remove(packageName)
        save(records)
    }

    companion object {
        const val OP = "TAKE_AUDIO_FOCUS"
        const val IGNORE = "ignore"

        /** 应用平常的模式：没单独设过时是其中之一（老系统默认 allow，新系统默认 foreground）。只改这两种。 */
        private val USUAL = setOf("allow", "foreground")

        private const val FALLBACK = "allow"

        internal const val ROOT_TIMEOUT_MS = 10_000L

        private val OP_LINE = Regex("^$OP: (\\w+)")
        private val PACKAGE = Regex("^[A-Za-z][A-Za-z0-9_]*(\\.[A-Za-z0-9_]+)+$")
        private val VIRTUAL_IGNORED_PACKAGES = setOf("android", "com.android.systemui")

        /** 能写回去的原模式。default（MODE_DEFAULT）不在里面：音频焦点只认 noteOp 给出的 allow， 写回 default 应用就再也拿不到焦点。 */
        private val RESTORABLE = setOf("allow", "foreground", "deny")

        @Volatile private var shared: AudioFocusGuard? = null

        /** 本进程的那一份。 */
        fun of(context: Context): AudioFocusGuard =
            shared
                ?: synchronized(this) {
                    shared
                        ?: AudioFocusGuard(
                                backend =
                                    DaemonFirstAppOpsBackend(
                                        PrivilegedDaemonClient.forContext(context),
                                        PrivilegedShell,
                                    ),
                                store = SettingsStore(Settings.of(context)),
                                user = RootExec.androidUser,
                            )
                            .also { shared = it }
                }

        /** 已经建好的那一份；还没有时是 null（那就还没禁过谁，进程启动时的补还原会建它）。 */
        val current: AudioFocusGuard?
            get() = shared

        fun validPackage(packageName: String): Boolean = PACKAGE.matches(packageName)

        /**
         * 解析 `cmd appops get --user <用户> <包名> TAKE_AUDIO_FOCUS`。可能的样子： `No operations.` 加 `Default
         * mode: foreground`（没设过、也没用过）；`TAKE_AUDIO_FOCUS: foreground; time=…`（包级）； 前面多一行 `Uid mode:
         * TAKE_AUDIO_FOCUS: ignore`（uid 级单独设过）。读不懂（出错、空的）返回 null。
         */
        fun parse(output: String): Modes? {
            var packageMode: String? = null
            var uidMode: String? = null
            var defaultMode: String? = null
            var none = false
            for (raw in output.lineSequence()) {
                val line = raw.trim()
                when {
                    line.startsWith("Uid mode:") ->
                        OP_LINE.find(line.removePrefix("Uid mode:").trim())?.let {
                            uidMode = it.groupValues[1]
                        }
                    line == "No operations." -> none = true
                    line.startsWith("Default mode:") ->
                        defaultMode = line.substringAfter(':').trim().takeIf { it.isNotEmpty() }
                    else -> OP_LINE.find(line)?.let { packageMode = it.groupValues[1] }
                }
            }
            return if (packageMode == null && uidMode == null && !none) null
            else Modes(packageMode, uidMode, defaultMode)
        }

        /** 要不要改、改回时写什么：是平常模式时返回它；单独设过、读不懂、不知道默认模式时返回 null，不改。 */
        fun originalMode(modes: Modes?): String? {
            modes ?: return null
            if (modes.uidMode != null) return null
            val current = modes.packageMode ?: modes.defaultMode ?: return null
            return current.takeIf { it in USUAL }
        }

        /** 把 `cmd appops get` 的结果转成结构化 [AppOpsBackend.GetResult]。 */
        internal fun parseGetResult(result: CommandResult): AppOpsBackend.GetResult {
            val modes = parse(result.stdout)
            return when {
                modes != null -> AppOpsBackend.GetResult.Ok(modes)
                // 应用卸载了：它的 appops 也跟着没了
                "No UID for" in result.stderr || "No UID for" in result.stdout ->
                    AppOpsBackend.GetResult.NoUid
                else -> AppOpsBackend.GetResult.TransientError
            }
        }

        /** 改回之前读到 [current]（后端结构化结果）时怎么做。 */
        fun restoreAction(current: AppOpsBackend.GetResult): Restore =
            when (current) {
                is AppOpsBackend.GetResult.Ok ->
                    if (current.modes.packageMode == IGNORE) Restore.WRITE else Restore.FORGET
                AppOpsBackend.GetResult.NoUid -> Restore.FORGET
                AppOpsBackend.GetResult.TransientError -> Restore.LATER
            }

        /** 改回之前读到 [current]（`appops get` 的结果）时怎么做。 */
        fun restoreAction(current: CommandResult): Restore = restoreAction(parseGetResult(current))

        /** 设置里的记录读成“包名 → 原来的模式”。包名不对的丢掉；写不回去的模式按 [FALLBACK] 还原。 */
        fun decode(entries: Set<String>): Map<String, String> =
            entries
                .mapNotNull { entry ->
                    val packageName = entry.substringBefore('=')
                    val mode = entry.substringAfter('=', "")
                    if (validPackage(packageName))
                        packageName to (mode.takeIf { it in RESTORABLE } ?: FALLBACK)
                    else null
                }
                .toMap()

        fun encode(records: Map<String, String>): Set<String> =
            records.mapTo(LinkedHashSet()) { (packageName, mode) -> "$packageName=$mode" }
    }

    private class SettingsStore(private val settings: Settings) : Store {
        override fun load(): Set<String> = settings.mutedApps

        override fun save(entries: Set<String>) {
            settings.mutedApps = entries
        }
    }
}
