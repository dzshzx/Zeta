package com.dzshzx.zeta.core

import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.dzshzx.zeta.core.hub.RemoteCwdCheck
import com.dzshzx.zeta.core.hub.RemoteDirEntry
import com.dzshzx.zeta.core.hub.RemoteDirListing
import com.dzshzx.zeta.core.hub.RemoteDirShortcut
import com.dzshzx.zeta.core.hub.RemoteDirShortcutKind
import com.dzshzx.zeta.core.hub.RemoteDirShortcuts
import com.dzshzx.zeta.i18n.Strings

/** 远程主机目录选择器的用途：决定选定核对查不成时放行还是弹窗问「仍然保存」。 */
enum class RemoteDirPickerMode {
    NewChat,
    DefaultCwd,
}

/** 目录选择器列表区与底部按钮的视觉状态（与中枢 `hub/dirpicker` 一致）。 */
enum class RemoteDirStatus {
    Ready,
    Editing,
    Problem,
    Unreachable,
}

/** 选定核对后界面要做的下一步。 */
sealed interface RemoteDirConfirmOutcome {
    data class Accepted(val path: String) : RemoteDirConfirmOutcome

    data object Blocked : RemoteDirConfirmOutcome

    data class AskSaveAnyway(val path: String, val reason: String, val off: Boolean) :
        RemoteDirConfirmOutcome
}

/** 一次开始列目录或核对的请求，附带单调递增的序号供回包去重。 */
data class RemoteDirRequest(val path: String, val seq: Long)

/** 远程主机目录选择器的纯界面状态（对应 `hub/dirpicker` 的五种状态与选定核对三种结果）。 「显示隐藏文件夹」每次新建状态恒为 false，不持久保存。 */
class RemoteDirPickerState(
    val mode: RemoteDirPickerMode,
    initialCurrent: String,
    defaultCwd: String,
    initialHome: String,
) {
    var home: String by mutableStateOf(normalizeRemotePath(initialHome, "/") ?: "/")
        private set

    var path: String by mutableStateOf(initialRemotePath(initialCurrent, defaultCwd, home))
        private set

    var input: String by mutableStateOf(path)
        private set

    var dirty: Boolean by mutableStateOf(false)
        private set

    var loading: Boolean by mutableStateOf(false)
        private set

    var checking: Boolean by mutableStateOf(false)
        private set

    var showHidden: Boolean by mutableStateOf(false)
        private set

    var entries: List<RemoteDirEntry> by mutableStateOf(emptyList())
        private set

    var truncated: Boolean by mutableStateOf(false)
        private set

    var problem: String by mutableStateOf("")
        private set

    private var invalidInput: String? = null

    var unreachable: String by mutableStateOf("")
        private set

    var shortcuts: List<RemoteDirShortcut> by mutableStateOf(fallbackShortcuts(defaultCwd, home))
        private set

    private var listSeq: Long = 0L
    private var checkSeq: Long = 0L

    val status: RemoteDirStatus
        get() =
            when {
                unreachable.isNotEmpty() -> RemoteDirStatus.Unreachable
                dirty -> RemoteDirStatus.Editing
                problem.isNotEmpty() -> RemoteDirStatus.Problem
                else -> RemoteDirStatus.Ready
            }

    /** 路径栏有未提交修改且当前是正常列表时，原列表变淡。 */
    val dimList: Boolean
        get() = status == RemoteDirStatus.Editing && problem.isEmpty()

    /** 当前目录的上级路径；在 `/` 时为 null（不显示「上级目录」）。 */
    val parent: String?
        get() = parentRemotePath(path)

    /** 按「显示隐藏文件夹」开关过滤后的文件夹列表。 */
    val visibleEntries: List<RemoteDirEntry> by derivedStateOf {
        if (showHidden) entries else entries.filterNot { it.name.startsWith(".") }
    }

    /** 点击「使用此目录」时要使用的规整绝对路径；不可用时为 null。 */
    val confirmPath: String?
        get() =
            when (status) {
                RemoteDirStatus.Ready -> path.takeIf { it.isNotEmpty() }
                RemoteDirStatus.Unreachable -> normalizeRemotePath(input, home)
                else -> null
            }

    val canConfirm: Boolean
        get() = !loading && !checking && confirmPath != null

    fun toggleShowHidden() {
        showHidden = !showHidden
    }

    fun updateInput(text: String) {
        input = text
        dirty =
            if (invalidInput != null) {
                text != invalidInput
            } else {
                text.trim() != path
            }
    }

    fun applyShortcuts(info: RemoteDirShortcuts) {
        normalizeRemotePath(info.home, "/")?.let { home = it }
        if (info.shortcuts.isNotEmpty()) shortcuts = info.shortcuts
    }

    /** 准备前往 [rawPath]；核对中或不是绝对路径时返回 null（非绝对路径会直接置为进不去态）。 */
    fun beginLoad(rawPath: String): RemoteDirRequest? {
        if (checking) return null
        listSeq++
        val norm = normalizeRemotePath(rawPath, home)
        if (norm == null) {
            dirty = false
            loading = false
            entries = emptyList()
            truncated = false
            unreachable = ""
            invalidInput = input
            problem = Strings.dirPickerNotAbsolute()
            return null
        }
        path = norm
        input = norm
        dirty = false
        loading = true
        invalidInput = null
        problem = ""
        unreachable = ""
        return RemoteDirRequest(norm, listSeq)
    }

    fun submitInput(): RemoteDirRequest? = beginLoad(input)

    fun enter(name: String): RemoteDirRequest? = beginLoad(childRemotePath(path, name))

    fun goUp(): RemoteDirRequest? = parent?.let { beginLoad(it) }

    fun reload(): RemoteDirRequest? {
        val target =
            if (status == RemoteDirStatus.Unreachable && dirty) {
                normalizeRemotePath(input, home) ?: path
            } else {
                path
            }
        return beginLoad(target)
    }

    /** 应用一次 `device.listdir` 回包；过时序号忽略。 */
    fun applyList(seq: Long, result: Result<RemoteDirListing>): Boolean {
        if (seq != listSeq) return false
        loading = false
        val listing = result.getOrElse { err ->
            entries = emptyList()
            truncated = false
            problem = ""
            unreachable = err.message?.takeIf { it.isNotEmpty() } ?: Strings.coreNotConnected()
            return true
        }
        if (listing.shortcuts.isNotEmpty()) shortcuts = listing.shortcuts
        if (listing.path.isNotEmpty()) {
            path = listing.path
            if (!dirty) input = listing.path
        }
        problem = listing.problem
        invalidInput = if (listing.problemKind == "invalid") input else null
        unreachable = listing.unreachable
        if (listing.problem.isNotEmpty() || listing.unreachable.isNotEmpty()) {
            entries = emptyList()
            truncated = false
        } else {
            entries = listing.entries
            truncated = listing.truncated
        }
        return true
    }

    /** 关闭或退场时作废所有在途列目录与选定核对请求，丢弃晚到回包。 */
    fun cancel() {
        loading = false
        checking = false
        listSeq++
        checkSeq++
    }

    /** 准备在点击「使用此目录」时核对当前路径；不可点击时返回 null。 */
    fun beginCheck(): RemoteDirRequest? {
        val target = if (canConfirm) confirmPath else null
        target ?: return null
        checking = true
        checkSeq++
        return RemoteDirRequest(target, checkSeq)
    }

    /** 应用一次 `device.checkdir` / `device.checkcwd` 回包；过时序号返回 null。 */
    fun applyCheck(
        seq: Long,
        targetPath: String,
        result: Result<RemoteCwdCheck>,
    ): RemoteDirConfirmOutcome? {
        if (seq != checkSeq) return null
        checking = false
        val check = result.getOrElse { err ->
            return handleUnchecked(
                path = targetPath,
                reason = err.message?.takeIf { it.isNotEmpty() } ?: Strings.coreNotConnected(),
                off = false,
            )
        }
        val resolved = check.path.ifEmpty { targetPath }
        if (check.problem.isNotEmpty()) {
            path = resolved
            input = resolved
            dirty = false
            entries = emptyList()
            truncated = false
            unreachable = ""
            problem = check.problem
            return RemoteDirConfirmOutcome.Blocked
        }
        if (check.off || check.unchecked.isNotEmpty()) {
            return handleUnchecked(resolved, check.unchecked, check.off)
        }
        return RemoteDirConfirmOutcome.Accepted(resolved)
    }

    private fun handleUnchecked(
        path: String,
        reason: String,
        off: Boolean,
    ): RemoteDirConfirmOutcome =
        if (mode == RemoteDirPickerMode.DefaultCwd) {
            RemoteDirConfirmOutcome.AskSaveAnyway(path = path, reason = reason, off = off)
        } else {
            RemoteDirConfirmOutcome.Accepted(path)
        }
}

/** 规整远程 POSIX 路径：`~` 展开成 [home]，只收绝对路径，按 POSIX 规则消去 `.` 与 `..`。 */
fun normalizeRemotePath(raw: String, home: String): String? {
    var text = raw.trim()
    val cleanHome = home.trim().takeIf { it.startsWith("/") }
    if (cleanHome != null) {
        if (text == "~") text = cleanHome
        else if (text.startsWith("~/")) text = cleanHome.trimEnd('/') + text.substring(1)
    }
    if (!text.startsWith("/") || text.any { it < ' ' || it == '\u007f' }) return null
    return LinuxFiles.normalize(text)
}

/** 打开选择器时停在的初始目录：优先当前值，空时退回默认目录、家目录、根目录。 */
fun initialRemotePath(current: String, defaultCwd: String, home: String): String {
    val cleanHome = normalizeRemotePath(home, "/") ?: "/"
    return normalizeRemotePath(current, cleanHome)
        ?: normalizeRemotePath(defaultCwd, cleanHome)
        ?: cleanHome
}

fun parentRemotePath(path: String): String? =
    if (path.isEmpty() || path == "/") null else LinuxFiles.parent(path)

fun childRemotePath(directory: String, name: String): String =
    LinuxFiles.child(directory.ifEmpty { "/" }, name)

/** 中枢 `device.dirshortcuts` 返回前先用本地已有的默认/家/根兜底，避免首次打开快捷栏跳动。 */
private fun fallbackShortcuts(defaultCwd: String, home: String): List<RemoteDirShortcut> {
    val cleanHome = normalizeRemotePath(home, "/") ?: "/"
    val seen = LinkedHashSet<String>()
    val out = ArrayList<RemoteDirShortcut>(3)
    normalizeRemotePath(defaultCwd, cleanHome)?.let {
        if (seen.add(it)) out += RemoteDirShortcut(RemoteDirShortcutKind.Default, it)
    }
    if (seen.add(cleanHome)) out += RemoteDirShortcut(RemoteDirShortcutKind.Home, cleanHome)
    if (seen.add("/")) out += RemoteDirShortcut(RemoteDirShortcutKind.Root, "/")
    return out
}
