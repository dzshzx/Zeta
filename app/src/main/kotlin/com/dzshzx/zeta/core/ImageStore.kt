package com.dzshzx.zeta.core

import android.graphics.ImageDecoder
import androidx.collection.LruCache
import androidx.compose.ui.graphics.asImageBitmap
import com.dzshzx.zeta.core.hub.HubBridge
import java.io.File
import java.io.OutputStream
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

/** 一张图未经缩放的原图：保存、分享和重新解码用。 */
internal sealed interface ImageOriginal {
    /** 文件开头一段，够认出是哪种图片。 */
    val head: ByteArray

    /** 占多少内存。 */
    val memoryBytes: Int

    fun decode(edge: Int, cropPx: Int): Images.Decoded

    fun writeTo(out: OutputStream)

    class Bytes(val bytes: ByteArray) : ImageOriginal {
        override val head: ByteArray
            get() = bytes

        override val memoryBytes: Int
            get() = bytes.size

        override fun decode(edge: Int, cropPx: Int) = Images.decodeWithin(bytes, edge, cropPx)

        override fun writeTo(out: OutputStream) = out.write(bytes)
    }

    /** 内容留在磁盘上：解码时按目标大小取样，保存时整份拷过去。构造时读一次文件头，阻塞。 */
    class LocalFile(val file: File) : ImageOriginal {
        override val head: ByteArray =
            file.inputStream().use { it.readNBytes(SvgDecoder.HEAD_BYTES) }

        override val memoryBytes: Int
            get() = head.size

        override fun decode(edge: Int, cropPx: Int) =
            // 矢量图要整份解析，只能读进来
            if (Images.isSvg(head)) Images.decodeWithin(file.readBytes(), edge, cropPx)
            else Images.decodeWithin(ImageDecoder.createSource(file), edge, cropPx)

        override fun writeTo(out: OutputStream) {
            file.inputStream().use { it.copyTo(out) }
        }
    }
}

/** 聊天里图片的按需载入与缓存。会话记录和主机上的图片从对话所在的主机取回（[fetch]），缓存按主机分开：两台主机上同一个路径是两张图。 */
object ImageStore {
    private const val MAX_EDGE = 2048
    private const val MAX_DECODE_EDGE = 4096
    private const val MAX_DOWNLOAD = 12L * 1024 * 1024
    private const val PICTURE_BUDGET = 64 * 1024 * 1024
    private const val ORIGINAL_BUDGET = 32 * 1024 * 1024

    /** 同一来源只缓存一份位图。大图能用作缩略图，反过来须从原始字节重新解码。 */
    internal class Picture(decoded: Images.Decoded, val original: ImageOriginal, request: Int) {
        val bitmap = decoded.bitmap.asImageBitmap()
        val size = decoded.bitmap.allocationByteCount + original.memoryBytes
        private val cropPx = if (decoded.fullSize) 0 else request

        fun fits(request: Int) = cropPx == 0 || request in 1..cropPx
    }

    // 可见的缓存位图必须能取回对应原图供保存、分享。位图淘汰后才把原图移到单独的缓存，滚回去时免得再下载。
    private val cache =
        object : LruCache<CacheKey, Picture>(PICTURE_BUDGET) {
            override fun sizeOf(key: CacheKey, value: Picture): Int = value.size

            override fun entryRemoved(
                evicted: Boolean,
                key: CacheKey,
                oldValue: Picture,
                newValue: Picture?,
            ) {
                if (evicted) keepOriginal(key, oldValue.original)
            }
        }

    private val originals =
        object : LruCache<CacheKey, ImageOriginal.Bytes>(ORIGINAL_BUDGET) {
            override fun sizeOf(key: CacheKey, value: ImageOriginal.Bytes): Int = value.memoryBytes
        }

    private val failed = Collections.synchronizedSet(HashSet<CacheKey>())
    // 解码失败只影响当前请求尺寸，不能挡住同一来源的其他尺寸。
    private val failedDecodes = LruCache<CacheKey, Set<Int>>(128)
    private val json = Json { ignoreUnknownKeys = true }

    private val allowed = androidx.compose.runtime.mutableStateMapOf<String, Boolean>()

    fun isAllowed(ref: ImageRef): Boolean = allowed[ref.key] == true

    fun allow(ref: ImageRef) {
        val key = cacheKey(ref, "")
        failed.remove(key)
        synchronized(failedDecodes) { failedDecodes.remove(key) }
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
            is RemoteImage,
            is LocalImage -> CacheKey(ref.key)
            is SessionImage -> CacheKey(ref.key, backend)
            is CoreImage -> CacheKey(ref.key, backend, ref.conv, subagentId, conversationKey)
            is FileImage,
            is InlineImage -> CacheKey(ref.key, backend, convId, subagentId, conversationKey)
        }

    internal fun cached(key: CacheKey, cropPx: Int = 0): Picture? =
        cache.get(key)?.takeIf { it.fits(cropPx) }

    /** 取到过的这张图的原图；没取过、没取到或已被挤出缓存时为 null。 */
    internal fun original(key: CacheKey): ImageOriginal? =
        cache.get(key)?.original ?: originals.get(key)

    /** 本地文件的原图随时能从磁盘再读，不占这份缓存。 */
    private fun keepOriginal(key: CacheKey, original: ImageOriginal) {
        if (original is ImageOriginal.Bytes && original.memoryBytes <= ORIGINAL_BUDGET)
            originals.put(key, original)
    }

    private class Load(val cropPx: Int, val result: Deferred<Picture?>)

    private val loading = ConcurrentHashMap<CacheKey, Load>()

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    /** 内存里缓存的图片一共多少字节（存储页显示）：解码后的图加原始字节。 */
    fun memoryBytes(): Long = cache.size().toLong() + originals.size()

    /** 存储页的清理：清空内存里的图片、原始字节和“取不到”的记录。正在显示的图片不受影响，之后需要时重新取。 */
    fun clearMemory() {
        cache.evictAll()
        originals.evictAll()
        failed.clear()
        synchronized(failedDecodes) { failedDecodes.evictAll() }
    }

    /**
     * 取一张图。取不到的记在 [failed] 里，之后不再重取。加载 [FileImage] 时传入 [convId] 与 [subagentId]，由中枢统一在文件缺失时回退到
     * ReadFrom 工具图。
     */
    internal suspend fun load(
        bridge: HubBridge?,
        ref: ImageRef,
        backend: String,
        convId: String = "",
        subagentId: String = "",
        conversationKey: String = "",
        cropPx: Int = 0,
    ): Picture? {
        val key = cacheKey(ref, backend, convId, subagentId, conversationKey)
        // 大小图并发时共享同一次取图。若先解出的是缩略图，只有需要更大尺寸的调用会再解码。
        while (true) {
            cached(key, cropPx)?.let {
                return it
            }
            if (
                key in failed ||
                    synchronized(failedDecodes) { failedDecodes.get(key)?.contains(cropPx) == true }
            )
                return null
            val job =
                loading.computeIfAbsent(key) {
                    newLoad(key, ref, cropPx) {
                        if (ref is LocalImage)
                            ref.file.takeIf { it.isFile }?.let(ImageOriginal::LocalFile)
                        else
                            fetchBytes(bridge, ref, backend, convId, subagentId)
                                ?.let(ImageOriginal::Bytes)
                    }
                }
            val picture = job.result.await()
            if (picture == null) {
                if (job.cropPx == cropPx) return null
            } else if (picture.fits(cropPx)) return picture
        }
    }

    private fun newLoad(
        key: CacheKey,
        ref: ImageRef,
        cropPx: Int,
        fetch: () -> ImageOriginal?,
    ): Load =
        Load(
            cropPx,
            scope.async(start = CoroutineStart.LAZY) {
                try {
                    fetchAndKeep(key, ref, cropPx, fetch)
                } finally {
                    loading.remove(key)
                }
            },
        )

    private inline fun fetchAndKeep(
        key: CacheKey,
        ref: ImageRef,
        cropPx: Int,
        fetch: () -> ImageOriginal?,
    ): Picture? {
        val previous = cache.get(key)
        if (previous != null && previous.fits(cropPx)) return previous
        val cached = previous?.original ?: originals.get(key)
        val original = cached ?: runCatching { fetch() }.getOrNull()
        if (original == null) {
            failed.add(key)
            return null
        }
        val loaded =
            runCatching {
                Picture(original.decode(decodeMaxEdge(ref), cropPx), original, cropPx)
            }
                .onFailure {
                    if (it is Exception) {
                        synchronized(failedDecodes) {
                            failedDecodes.put(key, failedDecodes.get(key).orEmpty() + cropPx)
                        }
                    }
                }
                .getOrNull() ?: return null
        // 新取得的原图已经能解码，先前损坏响应留下的失败记录不再适用。
        if (cached == null) synchronized(failedDecodes) { failedDecodes.remove(key) }
        // 大图解码失败不影响已有缩略图；超出预算的单张图不能把整批其他位图挤掉。
        if (loaded.size <= PICTURE_BUDGET) {
            originals.remove(key)
            cache.put(key, loaded)
        } else if (previous == null) {
            keepOriginal(key, original)
        }
        return loaded
    }

    private fun fetchBytes(
        bridge: HubBridge?,
        ref: ImageRef,
        backend: String,
        convId: String,
        subagentId: String,
    ): ByteArray? {
        if (ref is RemoteImage) return download(ref.url)
        if (ref is FileImage) {
            fetch(bridge, backend, ref, convId, subagentId)?.str("data")?.let {
                return Base64.getMimeDecoder().decode(it)
            }
            return downloadViaHubFiles(bridge, backend, ref.path)
        }
        val data =
            when (ref) {
                is InlineImage -> ref.base64
                is SessionImage,
                is CoreImage -> fetch(bridge, backend, ref, convId, subagentId)?.str("data")
                is FileImage,
                is LocalImage,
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
     * 文件图经中枢 `image` RPC 读取，文件缺失时回退到主对话或 [subagentId] 子代理的 ReadFrom 工具图。
     */
    fun fetch(
        bridge: HubBridge?,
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
            is FileImage -> fetchFileImage(bridge, backend, ref, convId, subagentId)
            else -> null
        }

    private fun fetchFileImage(
        bridge: HubBridge?,
        backend: String,
        ref: FileImage,
        convId: String,
        subagentId: String,
    ): JsonObject? {
        // 省略编号会让中枢查前台会话。后台会话尚未绑定时只尝试文件本身。
        if (convId.isNotEmpty()) {
            bridge
                ?.conversations
                ?.fetchFileImage(convId, ref.path, subagentId, ref.maxEdge, ref.minEdge)
                ?.let {
                    return it
                }
        }
        return fromCore(
            bridge,
            backend,
            "images.file",
            buildJsonObject {
                put("path", ref.path)
                if (ref.maxEdge > 0) put("max_edge", ref.maxEdge)
                if (ref.minEdge > 0) put("min_edge", ref.minEdge)
            },
        )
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

    internal fun decodeMaxEdge(ref: ImageRef): Int =
        when {
            ref is SessionImage && ref.minEdge > 0 ->
                if (ref.maxEdge > 0) ref.maxEdge.coerceIn(MAX_EDGE, MAX_DECODE_EDGE)
                else MAX_DECODE_EDGE
            ref is FileImage && ref.minEdge > 0 ->
                if (ref.maxEdge > 0) ref.maxEdge.coerceIn(MAX_EDGE, MAX_DECODE_EDGE)
                else MAX_DECODE_EDGE
            else -> MAX_EDGE
        }
}
