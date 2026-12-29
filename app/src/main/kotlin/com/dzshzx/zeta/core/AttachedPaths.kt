package com.dzshzx.zeta.core

/**
 * 随消息附带的 Linux 路径。[UserItem.files]、发送、排队和撤回时传的都是“附件说明”字符串，有两种：
 * - 以 / 开头：复制到主机上的文件（~/.cache/zeta/files/…）。消息里写成 `[Attached file: 路径]`，图片由主机直接交给引擎，其余由代理按需读取。
 * - 以 @ 开头：引用 Linux 里本来就有的路径，结尾带 / 的是文件夹。消息里写成 `[Attached file: @路径]` 或 `[Attached folder: 路径]`。
 */
object AttachedPaths {

    /** 引用 Linux 里的 [path]（已归一化的绝对路径）。 */
    fun reference(path: String, folder: Boolean): String =
        if (folder) "@" + path.trimEnd('/') + "/" else "@$path"

    fun isReference(entry: String): Boolean = entry.startsWith("@")

    fun isFolder(entry: String): Boolean = entry.startsWith("@") && entry.endsWith("/")

    /** 图片文件的扩展名：回答里写的这类路径当图显示，附件里的这类文件在输入栏和气泡里画成缩略图。 */
    val ImageSuffixes = setOf("png", "jpg", "jpeg", "webp", "gif", "bmp", "heic", "heif", "avif")

    /** 附件是不是图片文件（按扩展名）。只是界面上画成图：发出去的仍是文件，CLI 自己读原图。 */
    fun isImage(entry: String): Boolean =
        !isFolder(entry) && path(entry).substringAfterLast('.', "").lowercase() in ImageSuffixes

    /** 视频文件的扩展名：输入栏和消息气泡里按视频附件展示并支持点开播放预览。 */
    val VideoSuffixes = setOf("mp4", "webm", "mov", "m4v", "mkv", "ogv", "3gp")

    /** 附件是不是视频文件（按扩展名）。发出去的仍是原文件，由代理按需处理。 */
    fun isVideo(entry: String): Boolean =
        !isFolder(entry) && path(entry).substringAfterLast('.', "").lowercase() in VideoSuffixes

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

    /** 用户输入的 Linux 路径：去掉首尾空白，`~` 换成家目录，按字面消掉 `.` 和 `..`，去掉结尾的 /。 不是绝对路径或带控制字符的返回 null。 */
    fun normalize(raw: String, home: String? = null): String? {
        var text = raw.trim()
        if (home != null && (text == "~" || text.startsWith("~/")))
            text = home.trimEnd('/') + text.substring(1)
        if (!text.startsWith("/") || text.any { it < ' ' || it == '\u007f' }) return null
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
