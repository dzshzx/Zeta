package com.dzshzx.zeta.core

import androidx.collection.LruCache
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import com.dzshzx.zeta.core.hub.HubBridge
import java.util.Base64
import java.util.Collections
import java.util.concurrent.ConcurrentHashMap
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** 聊天里图片的按需载入与缓存。会话记录和 Linux 里的图片从对话所在的主机（[Backends]）取回（[fetch]），缓存按主机分开：两台主机上同一个路径是两张图。 */
object ImageStore {
    private const val MAX_EDGE = 2048
    private const val MAX_DECODE_EDGE = 4096
    private const val MAX_DOWNLOAD = 12L * 1024 * 1024

    private val cache =
        object : LruCache<CacheKey, ImageBitmap>(64 * 1024 * 1024) {
            override fun sizeOf(key: CacheKey, value: ImageBitmap): Int =
                value.width * value.height * 4
        }

    private val originals =
        object : LruCache<CacheKey, ByteArray>(32 * 1024 * 1024) {
            override fun sizeOf(key: CacheKey, value: ByteArray): Int = value.size
        }

    private val failed = Collections.synchronizedSet(HashSet<CacheKey>())
    private val json = Json { ignoreUnknownKeys = true }

    private val allowed = androidx.compose.runtime.mutableStateMapOf<String, Boolean>()

    fun isAllowed(ref: ImageRef): Boolean = allowed[ref.key] == true

    fun allow(ref: ImageRef) {
        failed.remove(cacheKey(ref, ""))
        allowed[ref.key] = true
    }

    internal data class CacheKey(
        val image: String,
        val backend: String = "",
        val conversation: String = "",
        val agent: String = "",
        val conversationKey: String = "",
    )

    // 中枢重启后可能再次分配相同的 convId。按界面会话标识隔离原图、位图、失败和在途请求。
    internal fun cacheKey(
        ref: ImageRef,
        backend: String,
        convId: String = "",
        subagentId: String = "",
        conversationKey: String = "",
    ): CacheKey =
        when (ref) {
            is RemoteImage -> CacheKey(ref.key)
            is SessionImage -> CacheKey(ref.key, backend)
            is CoreImage -> CacheKey(ref.key, backend, ref.conv, subagentId, conversationKey)
            is FileImage,
            is InlineImage -> CacheKey(ref.key, backend, convId, subagentId, conversationKey)
        }

    internal fun cached(key: CacheKey): ImageBitmap? = cache.get(key)

    /** 取到过的这张图的原始字节；没取过、没取到或已被挤出缓存时为 null。 */
    internal fun original(key: CacheKey): ByteArray? = originals.get(key)

    private val loading = ConcurrentHashMap<CacheKey, Deferred<ImageBitmap?>>()

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    /** 内存里缓存的图片一共多少字节（存储页显示）：解码后的图加原始字节。 */
    fun memoryBytes(): Long = cache.size().toLong() + originals.size()

    /** 存储页的清理：清空内存里的图片、原始字节和“取不到”的记录。正在显示的图片不受影响，之后需要时重新取。 */
    fun clearMemory() {
        cache.evictAll()
        originals.evictAll()
        failed.clear()
    }

    /**
     * 取一张图。取不到的记在 [failed] 里，之后不再重取。加载 [FileImage] 时传入 [convId] 与 [subagentId]，由中枢统一在文件缺失时回退到
     * ReadFrom 工具图。
     */
    suspend fun load(
        bridge: HubBridge?,
        platform: PlatformCoordinator?,
        ref: ImageRef,
        backend: String,
        convId: String = "",
        subagentId: String = "",
        conversationKey: String = "",
    ): ImageBitmap? {
        val key = cacheKey(ref, backend, convId, subagentId, conversationKey)
        cache.get(key)?.let {
            return it
        }
        if (key in failed) return null
        val job =
            loading.computeIfAbsent(key) {
                scope.async(start = CoroutineStart.LAZY) {
                    try {
                        fetchAndKeep(bridge, platform, ref, backend, key, convId, subagentId)
                    } finally {
                        loading.remove(key)
                    }
                }
            }
        job.start()
        return job.await()
    }

    private fun fetchAndKeep(
        bridge: HubBridge?,
        platform: PlatformCoordinator?,
        ref: ImageRef,
        backend: String,
        key: CacheKey,
        convId: String,
        subagentId: String,
    ): ImageBitmap? {
        val loaded = runCatching {
            fetchBytes(bridge, platform, ref, backend, convId, subagentId)?.let {
                it to decode(it, ref)
            }
        }
            .getOrNull()
        if (loaded == null) {
            failed.add(key)
            return null
        }
        originals.put(key, loaded.first)
        cache.put(key, loaded.second)
        return loaded.second
    }

    private fun fetchBytes(
        bridge: HubBridge?,
        platform: PlatformCoordinator?,
        ref: ImageRef,
        backend: String,
        convId: String,
        subagentId: String,
    ): ByteArray? {
        if (ref is RemoteImage) return download(ref.url)
        if (ref is FileImage) {
            fetch(bridge, platform, backend, ref, convId, subagentId)?.str("data")?.let {
                return Base64.getMimeDecoder().decode(it)
            }
            return downloadViaHubFiles(bridge, backend, ref.path)
        }
        val data =
            when (ref) {
                is InlineImage -> ref.base64
                is SessionImage,
                is CoreImage ->
                    fetch(bridge, platform, backend, ref, convId, subagentId)?.str("data")
                is FileImage,
                is RemoteImage -> null
            } ?: return null
        return Base64.getMimeDecoder().decode(data)
    }

    private fun downloadViaHubFiles(
        bridge: HubBridge?,
        backend: String,
        path: String,
    ): ByteArray? {
        val files = bridge?.files ?: return null
        val temp = java.io.File.createTempFile("zeta-img-", ".tmp")
        return try {
            val downloaded =
                files.download(backend, path, temp, limitBytes = MAX_PREVIEW_FILE_BYTES).getOrNull()
            if (
                downloaded == null ||
                    !temp.isFile ||
                    temp.length() <= 0L ||
                    temp.length() > MAX_PREVIEW_FILE_BYTES
            ) {
                return null
            }
            temp.readBytes()
        } finally {
            temp.delete()
        }
    }

    private fun download(url: String): ByteArray? {
        val connection = java.net.URL(url).openConnection() as java.net.HttpURLConnection
        return try {
            connection.connectTimeout = 15_000
            connection.readTimeout = 20_000
            connection.instanceFollowRedirects = true
            connection.setRequestProperty("User-Agent", "Mozilla/5.0 (Android) Zeta")
            connection.setRequestProperty("Accept", "image/*")
            if (connection.responseCode !in 200..299) return null
            if (connection.contentLengthLong > MAX_DOWNLOAD) return null
            val out = java.io.ByteArrayOutputStream()
            connection.inputStream.use { input ->
                val buffer = ByteArray(64 * 1024)
                while (true) {
                    val n = input.read(buffer)
                    if (n < 0) break
                    out.write(buffer, 0, n)
                    if (out.size() > MAX_DOWNLOAD) return null
                }
            }
            out.toByteArray()
        } finally {
            connection.disconnect()
        }
    }

    /**
     * 让主机 [backend] 取一张会话记录里的（[SessionImage]，核心的 `sessions.image`）、核心里对话条目中只带键的（[CoreImage]，核心的
     * `conv.image`）或主机上文件里的（[FileImage]）图：应答里有 base64 的 data；没取到、别的种类是 null。阻塞。
     *
     * 手机本机文件先尝试 zeta-helper 的 `file-image`（实时挂载 `/mnt/shared` 共享目录），失败后经中枢 `image` RPC
     * 统一读取并在文件缺失时回退到主对话或 [subagentId] 子代理的 ReadFrom 工具图；非本机后端直接走中枢 `image` RPC。
     */
    fun fetch(
        bridge: HubBridge?,
        platform: PlatformCoordinator?,
        backend: String,
        ref: ImageRef,
        convId: String = "",
        subagentId: String = "",
    ): JsonObject? =
        when (ref) {
            is SessionImage -> fromCore(bridge, backend, "sessions.image", sessionImageParams(ref))
            is CoreImage ->
                fromCore(
                    bridge,
                    backend,
                    "conv.image",
                    buildJsonObject {
                        put("key", ref.conv)
                        put("image", ref.image)
                    },
                )
            is FileImage -> fetchFileImage(bridge, platform, backend, ref.path, convId, subagentId)
            else -> null
        }

    private fun fetchFileImage(
        bridge: HubBridge?,
        platform: PlatformCoordinator?,
        backend: String,
        path: String,
        convId: String,
        subagentId: String,
    ): JsonObject? {
        if (backend == Backends.LOCAL && platform != null) {
            fromHelper(platform, "file-image", listOf(path))?.let {
                return it
            }
        }
        // 省略编号会让中枢查前台会话。后台会话尚未绑定时只尝试文件本身。
        if (convId.isNotEmpty()) {
            bridge?.conversations?.fetchFileImage(convId, path, subagentId)?.let {
                return it
            }
        }
        return if (backend == Backends.LOCAL) null
        else fromCore(bridge, backend, "images.file", buildJsonObject { put("path", path) })
    }

    /** 核心 `sessions.image` 取 [ref] 的参数：要缩略图时按需带 `max_edge` / `min_edge`，原图不带（老核心照旧给原图）。 */
    internal fun sessionImageParams(ref: SessionImage): JsonObject = buildJsonObject {
        put("file", ref.file)
        put("ref", ref.ref)
        if (ref.maxEdge > 0) put("max_edge", ref.maxEdge)
        if (ref.minEdge > 0) put("min_edge", ref.minEdge)
    }

    private fun fromCore(
        bridge: HubBridge?,
        backend: String,
        method: String,
        params: JsonObject,
    ): JsonObject? =
        runCatching { bridge?.callCore(backend, method, params) }.getOrNull() as? JsonObject

    private fun fromHelper(
        platform: PlatformCoordinator,
        subcommand: String,
        arguments: List<String>,
    ): JsonObject? {
        val output =
            platform
                .helper(subcommand, arguments, timeoutMs = 60_000, backend = Backends.LOCAL)
                .outputOrNull ?: return null
        val line = output.lineSequence().firstOrNull { it.startsWith("{") } ?: return null
        return json.parseToJsonElement(line) as? JsonObject
    }

    internal fun decodeMaxEdge(ref: ImageRef): Int =
        if (ref is SessionImage && ref.minEdge > 0) {
            if (ref.maxEdge > 0) ref.maxEdge.coerceIn(MAX_EDGE, MAX_DECODE_EDGE)
            else MAX_DECODE_EDGE
        } else {
            MAX_EDGE
        }

    private fun decode(bytes: ByteArray, ref: ImageRef): ImageBitmap =
        Images.decodeWithin(bytes, decodeMaxEdge(ref)).bitmap.asImageBitmap()
}
