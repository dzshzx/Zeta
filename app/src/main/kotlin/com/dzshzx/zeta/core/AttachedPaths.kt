package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.i18n.Strings

/**
 * 随消息附带的 Linux 路径。[UserItem.files]、发送、排队和撤回时传的都是“附件说明”字符串，有两种：
 * - 以 / 开头：复制进 Linux 环境的文件（~/.cache/zeta/files/…）。消息里写成 `[Attached file: 路径]`，Claude 自己用工具去读。
 * - 以 @ 开头：引用 Linux 里本来就有的路径，结尾带 / 的是文件夹。消息里写成 `[Attached file: @"路径"]` 或 `[Attached
 *   folder: @"路径"]`。
 *
 * 引用用 Claude Code 自己的 @ 提及（2.1.327 实测，stream-json 输入也认）：前面是空白的 `@"路径"` 会被当成提及，
 * 文件把内容附进上下文（太大的只告诉模型去读），文件夹附上一层目录清单；路径不存在就只剩这行文字，模型照样看得到路径。
 * 带引号的写法里路径可以有空格，结尾的标点也不会被当成句读剥掉，所以路径里不能有双引号。
 */
object AttachedPaths {

    /** 引用 Linux 里的 [path]（已归一化的绝对路径）。 */
    fun reference(path: String, folder: Boolean): String =
        if (folder) "@" + path.trimEnd('/') + "/" else "@$path"

    fun isReference(entry: String): Boolean = entry.startsWith("@")

    fun isFolder(entry: String): Boolean = entry.startsWith("@") && entry.endsWith("/")

    /** 图片文件的扩展名：回答里写的这类路径当图显示，附件里的这类文件在输入栏和气泡里画成缩略图。 */
    val ImageSuffixes = setOf("png", "jpg", "jpeg", "webp", "gif", "bmp", "heic", "avif")

    /** 附件是不是图片文件（按扩展名）。只是界面上画成图：发出去的仍是文件，Claude Code 自己读原图。 */
    fun isImage(entry: String): Boolean =
        !isFolder(entry) && path(entry).substringAfterLast('.', "").lowercase() in ImageSuffixes

    /** 附件说明对应的 Linux 路径。 */
    fun path(entry: String): String =
        when {
            isFolder(entry) -> entry.substring(1, entry.length - 1).ifEmpty { "/" }
            isReference(entry) -> entry.substring(1)
            else -> entry
        }

    /** 附件小标签上显示的名字：路径的最后一段。 */
    fun label(entry: String): String =
        path(entry).trimEnd('/').substringAfterLast('/').ifEmpty { "/" }

    /**
     * 用户输入的 Linux 路径：去掉首尾空白，`~` 换成家目录，按字面消掉 `.` 和 `..`，去掉结尾的 /。 不是绝对路径、带控制字符或双引号（写不进 @"…"）的返回 null。
     */
    fun normalize(raw: String, home: String? = null): String? {
        var text = raw.trim()
        if (home != null && (text == "~" || text.startsWith("~/")))
            text = home.trimEnd('/') + text.substring(1)
        if (!text.startsWith("/") || text.any { it < ' ' || it == '\u007f' || it == '"' })
            return null
        val segments = ArrayList<String>()
        for (segment in text.split('/')) {
            when (segment) {
                "",
                "." -> Unit
                ".." ->
                    if (segments.isEmpty()) return null else segments.removeAt(segments.lastIndex)
                else -> segments += segment
            }
        }
        return "/" + segments.joinToString("/")
    }
}

/** 在远程主机用户（和对话的命令行进程）眼里，一个路径是什么。 */
enum class PathKind {
    Folder,
    File,
    Missing,
    /** 在，但这个用户读不了。 */
    Denied,
    /** 查不成。 */
    Unknown,
}

/** 对话的工作目录进不去（没有这个目录、不是目录或没有权限）时给用户的话。 */
object CwdProblem {
    /** 进不去时聊天页上的提示：说清命令行工具没启动、是哪台上的哪个目录、去哪改。 */
    fun notice(deviceSettings: DeviceSettingsStore, backend: String, cwd: String): String =
        Strings.coreCwdNoticeRemote(deviceSettings.backendName(backend), cwd)

    /** 要把 [path] 设成主机 [backend] 上的工作目录：进不去时返回给用户的原因，进得去（或那台这会儿查不了）返回 null。耗时，别在主线程调用。 */
    fun check(
        deviceSettings: DeviceSettingsStore,
        bridge: HubBridge?,
        backend: String,
        path: String,
    ): String? {
        val kind = bridge?.composer?.checkPaths(backend, listOf(path))?.firstOrNull() ?: return null
        return when (kind) {
            PathKind.Missing ->
                Strings.coreCwdMissingRemote(deviceSettings.backendName(backend), path)
            PathKind.File -> Strings.coreCwdIsFile(path)
            PathKind.Denied ->
                Strings.coreCwdDeniedRemote(deviceSettings.backendName(backend), path)
            else -> null
        }
    }
}
