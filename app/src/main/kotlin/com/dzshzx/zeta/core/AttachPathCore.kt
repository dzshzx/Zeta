package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.HubBridge
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** 路径可见性检查或解析失败的分类，由界面层映射成具体提示文案。 */
enum class PathProblemKind {
    DeviceUnavailable,
    NoLinuxEnv,
    IsFolder,
    IsFileNotFolder,
    Missing,
    Denied,
    Unknown,
    BadChars,
    NotAbsolute,
    PhoneNotShared,
}

/** 引用文件夹 / 输入路径的可见性解析结果。 */
sealed interface PathResolution {
    /** 对话进程看得到，可以直接引用。 */
    data class Ready(val linuxPath: String, val folder: Boolean) : PathResolution

    /** 在共享文件夹里，但进程启动时还没有这个共享文件夹。 */
    data class NeedsRestart(val linuxPath: String, val folder: Boolean) : PathResolution

    /** Linux 里看不到，加为共享文件夹 [name] 后就在 `/mnt/shared/[name]`；[problem] 非空时不能加。 */
    data class NeedsShare(val name: String, val problem: String?) : PathResolution

    /** 用不了。 */
    data class Problem(
        val kind: PathProblemKind,
        val path: String? = null,
        val detail: String? = null,
    ) : PathResolution {
        val missing: Boolean
            get() = kind == PathProblemKind.Missing
    }
}

/** 添加共享文件夹并立即核验可见性的结果。 */
sealed interface ShareCheckResult {
    data object Ok : ShareCheckResult

    data object NoLinuxEnv : ShareCheckResult

    data class ValidationProblem(val message: String) : ShareCheckResult

    data object Denied : ShareCheckResult

    data object Unknown : ShareCheckResult

    data object NotMounted : ShareCheckResult
}

/**
 * 附件路径可见性检查、共享目录映射、`media_rw` 组自愈与核心重启编排。
 *
 * 所有判断逻辑提供可注入依赖的纯 JVM 入口，便于不依赖真实设备进行单元测试。
 */
object AttachPathCore {
    /** 把核心返回的 [PathKind] 映射为 [PathResolution]。 */
    fun resolutionForPathKind(
        kind: PathKind,
        linuxPath: String,
        wantFolder: Boolean?,
    ): PathResolution =
        when (kind) {
            PathKind.Folder ->
                if (wantFolder == false) PathResolution.Problem(PathProblemKind.IsFolder)
                else PathResolution.Ready(linuxPath, folder = true)
            PathKind.File ->
                if (wantFolder == true) PathResolution.Problem(PathProblemKind.IsFileNotFolder)
                else PathResolution.Ready(linuxPath, folder = false)
            PathKind.FolderNotInProcess ->
                if (wantFolder == false) PathResolution.Problem(PathProblemKind.IsFolder)
                else PathResolution.NeedsRestart(linuxPath, folder = true)
            PathKind.FileNotInProcess ->
                if (wantFolder == true) PathResolution.Problem(PathProblemKind.IsFileNotFolder)
                else PathResolution.NeedsRestart(linuxPath, folder = false)
            PathKind.Missing -> PathResolution.Problem(PathProblemKind.Missing, path = linuxPath)
            PathKind.Denied -> PathResolution.Problem(PathProblemKind.Denied, path = linuxPath)
            PathKind.Unknown -> PathResolution.Problem(PathProblemKind.Unknown)
        }

    /** 查路径可见性；手机本机的共享目录读不了时尝试补进 `media_rw` 组再查一次。 */
    fun checkLinux(
        linuxPath: String,
        wantFolder: Boolean?,
        isLocal: Boolean,
        checkPath: (String) -> PathKind,
        ensureMediaGroup: () -> Boolean,
    ): PathResolution {
        var kind = checkPath(linuxPath)
        if (
            isLocal &&
                kind == PathKind.Denied &&
                linuxPath.startsWith(SharedFolders.LINUX_ROOT + "/") &&
                ensureMediaGroup()
        ) {
            kind = checkPath(linuxPath)
        }
        return resolutionForPathKind(kind, linuxPath, wantFolder)
    }

    /** 查对话所在主机上的路径 [linuxPath] 对对话进程是否可见。 */
    fun checkLinux(
        settings: Settings,
        deviceSettings: DeviceSettingsStore,
        bridge: HubBridge?,
        conversation: Conversation,
        linuxPath: String,
        wantFolder: Boolean?,
    ): PathResolution {
        val composer =
            bridge?.composer
                ?: return PathResolution.Problem(
                    PathProblemKind.DeviceUnavailable,
                    detail = deviceSettings.unavailable(conversation.backend),
                )
        val config = settings.env?.takeIf { conversation.backend == Backends.LOCAL }
        return checkLinux(
            linuxPath = linuxPath,
            wantFolder = wantFolder,
            isLocal = config != null,
            checkPath = { path ->
                composer.checkPaths(conversation.backend, listOf(path)).firstOrNull()
                    ?: PathKind.Unknown
            },
            ensureMediaGroup = { config != null && SharedFolders.ensureMediaGroup(config) },
        )
    }

    /** 手机上的目录 [path] 在 Linux 里能不能被对话看到；看不到时给出共享它要用的名字。 */
    fun resolveFolder(
        path: String,
        shares: List<SharedFolder>,
        rootfs: String?,
        checkLinux: (String) -> PathResolution,
    ): PathResolution {
        if (rootfs == null) return PathResolution.Problem(PathProblemKind.NoLinuxEnv)
        val linux =
            AttachedPaths.linuxPathFor(path, shares, rootfs)
                ?: return PathResolution.NeedsShare(
                    SharedFolders.defaultName(path, shares),
                    SharedFolders.sourceProblem(path, shares, rootfs),
                )
        return checkLinux(linux)
    }

    fun resolveFolder(
        settings: Settings,
        deviceSettings: DeviceSettingsStore,
        bridge: HubBridge?,
        conversation: Conversation,
        path: String,
    ): PathResolution {
        val config = settings.env ?: return PathResolution.Problem(PathProblemKind.NoLinuxEnv)
        return resolveFolder(
            path = path,
            shares = settings.sharedFolders,
            rootfs = config.rootfs,
            checkLinux = { linux ->
                checkLinux(settings, deviceSettings, bridge, conversation, linux, wantFolder = true)
            },
        )
    }

    /** 输入的路径：先当对话所在主机上的路径查；手机本机上没有的话，看它是不是手机上能对应到 Linux 的目录。 */
    fun resolvePath(
        input: String,
        home: String?,
        isLocal: Boolean,
        shares: List<SharedFolder>,
        rootfs: String?,
        checkLinux: (String) -> PathResolution,
    ): PathResolution {
        val path =
            AttachedPaths.normalize(input, home)
                ?: return PathResolution.Problem(
                    if (input.trim().let { it.startsWith("/") || it.startsWith("~") })
                        PathProblemKind.BadChars
                    else PathProblemKind.NotAbsolute,
                )
        val direct = checkLinux(path)
        if (direct !is PathResolution.Problem || !direct.missing) return direct
        if (!isLocal || rootfs == null) return direct
        val mapped = AttachedPaths.linuxPathFor(path, shares, rootfs)?.takeIf { it != path }
        if (mapped != null) return checkLinux(mapped)
        if (SharedFolders.bindSource(path).startsWith("/data/media/")) {
            return PathResolution.Problem(PathProblemKind.PhoneNotShared)
        }
        return direct
    }

    fun resolvePath(
        settings: Settings,
        deviceSettings: DeviceSettingsStore,
        bridge: HubBridge?,
        conversation: Conversation,
        input: String,
        home: String?,
    ): PathResolution {
        if (bridge == null) {
            return PathResolution.Problem(
                PathProblemKind.DeviceUnavailable,
                detail = deviceSettings.unavailable(conversation.backend),
            )
        }
        val config = settings.env?.takeIf { conversation.backend == Backends.LOCAL }
        return resolvePath(
            input = input,
            home = home,
            isLocal = config != null,
            shares = settings.sharedFolders,
            rootfs = config?.rootfs,
            checkLinux = { linux ->
                checkLinux(settings, deviceSettings, bridge, conversation, linux, wantFolder = null)
            },
        )
    }

    /** 把 [path] 加为共享文件夹 [name]，按需补 `media_rw` 组并确认新进入环境读得到。 */
    fun shareAndCheck(
        path: String,
        name: String,
        shares: List<SharedFolder>,
        rootfs: String?,
        saveShares: (List<SharedFolder>) -> Unit,
        ensureMediaGroup: () -> Boolean,
        checkShared: (String) -> PathKind,
    ): ShareCheckResult {
        if (rootfs == null) return ShareCheckResult.NoLinuxEnv
        val problem =
            SharedFolders.sourceProblem(path, shares, rootfs)
                ?: SharedFolders.nameProblem(name, shares)
        if (problem != null) return ShareCheckResult.ValidationProblem(problem)
        saveShares(shares + SharedFolder(name, path))
        if (SharedFolders.isMediaStorage(path)) ensureMediaGroup()
        return when (checkShared("${SharedFolders.LINUX_ROOT}/$name")) {
            PathKind.Folder -> ShareCheckResult.Ok
            PathKind.Denied -> ShareCheckResult.Denied
            PathKind.Unknown -> ShareCheckResult.Unknown
            else -> ShareCheckResult.NotMounted
        }
    }

    fun shareAndCheck(settings: Settings, path: String, name: String): ShareCheckResult {
        val config = settings.env ?: return ShareCheckResult.NoLinuxEnv
        return shareAndCheck(
            path = path,
            name = name,
            shares = settings.sharedFolders,
            rootfs = config.rootfs,
            saveShares = { settings.sharedFolders = it },
            ensureMediaGroup = { SharedFolders.ensureMediaGroup(config) },
            checkShared = { target -> PathCheck.check(EnvShell(config), target, null) },
        )
    }

    /** 结束对话进程（[end] 时）并让新挂载生效的核心接管。 */
    suspend fun renewCore(
        platform: PlatformCoordinator,
        conversation: Conversation,
        end: Boolean,
        fallbackError: String,
    ): HelperResult {
        val done = CompletableDeferred<HelperResult>()
        val takeover: () -> Unit = {
            done.complete(
                runCatching { platform.helper("core-takeover", backend = conversation.backend) }
                    .getOrElse { HelperResult.Failed(it.message ?: fallbackError) },
            )
        }
        if (end) conversation.shutdown(takeover) else withContext(Dispatchers.IO) { takeover() }
        return done.await()
    }
}
