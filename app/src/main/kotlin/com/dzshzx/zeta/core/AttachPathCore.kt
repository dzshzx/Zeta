package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.HubBridge

/** 路径可见性检查或解析失败的分类，由界面层映射成具体提示文案。 */
enum class PathProblemKind {
    DeviceUnavailable,
    Missing,
    Denied,
    Unknown,
    BadChars,
    NotAbsolute,
}

/** 输入路径的可见性解析结果。 */
sealed interface PathResolution {
    /** 对话进程看得到，可以直接引用。 */
    data class Ready(val linuxPath: String, val folder: Boolean) : PathResolution

    /** 用不了。 */
    data class Problem(
        val kind: PathProblemKind,
        val path: String? = null,
        val detail: String? = null,
    ) : PathResolution
}

object AttachPathCore {
    /** 把核心返回的 [PathKind] 映射为 [PathResolution]。 */
    fun resolutionForPathKind(kind: PathKind, linuxPath: String): PathResolution =
        when (kind) {
            PathKind.Folder -> PathResolution.Ready(linuxPath, folder = true)
            PathKind.File -> PathResolution.Ready(linuxPath, folder = false)
            PathKind.Missing -> PathResolution.Problem(PathProblemKind.Missing, path = linuxPath)
            PathKind.Denied -> PathResolution.Problem(PathProblemKind.Denied, path = linuxPath)
            PathKind.Unknown -> PathResolution.Problem(PathProblemKind.Unknown)
        }

    /** 输入的路径：按对话所在主机上的路径归一化并核验可见性。 */
    fun resolvePath(
        input: String,
        home: String?,
        checkLinux: (String) -> PathResolution,
    ): PathResolution {
        val path =
            AttachedPaths.normalize(input, home)
                ?: return PathResolution.Problem(
                    if (input.trim().let { it.startsWith("/") || it.startsWith("~") })
                        PathProblemKind.BadChars
                    else PathProblemKind.NotAbsolute,
                )
        return checkLinux(path)
    }

    /** 同上，经 [bridge] 查对话所在主机上的路径对对话进程是否可见。 */
    fun resolvePath(
        deviceSettings: DeviceSettingsStore,
        bridge: HubBridge?,
        conversation: Conversation,
        input: String,
        home: String?,
    ): PathResolution {
        val backend = conversation.backend
        val composer =
            bridge?.composer
                ?: return PathResolution.Problem(
                    PathProblemKind.DeviceUnavailable,
                    detail = deviceSettings.unavailable(backend),
                )
        return resolvePath(input, home) { path ->
            val kind = composer.checkPaths(backend, listOf(path)).firstOrNull() ?: PathKind.Unknown
            resolutionForPathKind(kind, path)
        }
    }
}
