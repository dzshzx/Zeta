package com.dzshzx.zeta.phone.tools

import android.content.AttributionSource
import android.content.ContentProviderOperation
import android.content.ContentProviderResult
import android.content.ContentResolver
import android.content.ContentValues
import android.content.Context
import android.content.res.AssetFileDescriptor
import android.database.Cursor
import android.graphics.ImageDecoder
import android.graphics.Point
import android.net.Uri
import android.os.Binder
import android.os.Bundle
import android.os.IBinder
import android.os.ParcelFileDescriptor
import android.os.Process
import android.service.notification.StatusBarNotification
import android.util.Base64
import com.dzshzx.zeta.core.Images
import com.dzshzx.zeta.core.RootExec
import com.dzshzx.zeta.core.arr
import com.dzshzx.zeta.core.bool
import com.dzshzx.zeta.core.clipChars
import com.dzshzx.zeta.core.int
import com.dzshzx.zeta.core.obj
import com.dzshzx.zeta.core.str
import java.io.File
import java.lang.reflect.InvocationTargetException
import kotlin.system.exitProcess
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.long
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

/**
 * 读写系统 ContentProvider 和通知的 root 辅助进程。不在 Zeta 的进程里运行：[RootProvider] 经 su 用 app_process 启动它，
 * CLASSPATH 指向 Zeta 自己的 APK，做法同 [com.dzshzx.zeta.phone.VdHelper]。以 root 身份经 ActivityManager 拿到
 * Provider 的接口直接调用（和系统的 `content` 命令同一条路），所以 Zeta 不用申请日历、短信、通讯录、相册这些权限； 比 `content`
 * 命令多的是：绑定参数、行数上限对 MediaStore 也有效、带类型的结果、插入后拿得到新行的 URI、能取缩略图。 有的系统应用（小米录音机、便签）的 Provider 只认系统身份，这时以
 * system（uid 1000）起它，见 [RootProvider.run]。
 *
 * 参数是一个 JSON 请求：`{"user":0,"ops":[…]}`，每一项按 `op` 执行，结果按顺序放进 `results`，最后打出一行 [MARK] + JSON。
 * - query：uri、projection、selection、args、sort、limit、offset、maxChars → columns、rows、more
 * - batch：authority、ops（type=insert/update/delete，uri、values、refs、selection、args）→ 事务里执行，返回各项的 uri
 *   或 count
 * - image：uri、edge、video → 最长边不超过 edge 的 JPEG（base64）和宽高
 * - notifications：archive（最近移除的条数）、history、since → 当前通知；开了系统通知历史时还有最近移除的和 24 小时内的通知
 * - appTool：component、request → response（系统应用开给系统智能体的工具服务，Zeta 先绑定，见 [AppToolCall]）
 * - wake：authority → 取一下这个 Provider 再还掉，把它所在的进程拉起来（以 system 起时不受 HyperOS 关联启动管控，见
 *   [AppToolCall.bind]）
 *
 * 不写日志、不写磁盘文件，结果只经标准输出交回 Zeta。
 */
object ProviderHelper {
    const val MARK = "ZETA_PROVIDER:"

    private const val TEXT_CAP = 8_000
    private const val ROW_CAP = 2_000

    /** 通知历史最多交回这么多条（新的在前）。 */
    private const val HISTORY_CAP = 500
    private const val MAX_HISTORY_SCAN = 10_000
    private const val MAX_PROTO_FILE_BYTES = 16 * 1024 * 1024

    @JvmStatic
    fun main(args: Array<String>) {
        val reply =
            try {
                val uid = Process.myUid()
                if (uid != Process.ROOT_UID && uid != Process.SYSTEM_UID)
                    throw IllegalStateException("needs root, uid=$uid")
                val request =
                    Json.parseToJsonElement(
                            args.getOrNull(0) ?: throw IllegalArgumentException("no request"),
                        )
                        .jsonObject
                val user = request.int("user") ?: 0
                buildJsonObject {
                    put("ok", true)
                    putJsonArray("results") {
                        for (op in request.arr("ops").orEmpty()) add(
                            runCatching { run(op.jsonObject, user) }.getOrElse { failure(it) },
                        )
                    }
                }
            } catch (t: Throwable) {
                failure(t)
            }
        println(MARK + reply)
        System.out.flush()
        exitProcess(0)
    }

    private fun failure(t: Throwable): JsonObject {
        val cause = (t as? InvocationTargetException)?.targetException ?: t
        return buildJsonObject {
            put("ok", false)
            put("error", (cause.javaClass.simpleName + ": " + cause.message.orEmpty()).take(400))
        }
    }

    private fun run(op: JsonObject, user: Int): JsonObject =
        when (op.str("op")) {
            "query" -> query(op, user)
            "batch" -> batch(op, user)
            "image" -> image(op, user)
            "notifications" -> notifications(op, user)
            "appTool" -> AppToolCall.handle(op)
            "wake" -> {
                Lease(op.str("authority") ?: throw IllegalArgumentException("no authority"), user)
                    .close()
                buildJsonObject { put("ok", true) }
            }
            else -> throw IllegalArgumentException("unknown op ${op.str("op")}")
        }

    /** 调用方身份：包名要和 uid 对得上（root 是 “root”，system 是 “android”）。 */
    private val attribution: AttributionSource by lazy {
        val uid = Process.myUid()
        AttributionSource.Builder(uid)
            .setPackageName(if (uid == Process.SYSTEM_UID) "android" else "root")
            .build()
    }
    /** 系统的 IActivityManager（隐藏接口，经反射调）；[AppToolCall.handle] 也用。 */
    val activityManager: Any by lazy {
        Class.forName("android.app.ActivityManager").getMethod("getService").invoke(null)!!
    }
    val iActivityManager: Class<*> by lazy { Class.forName("android.app.IActivityManager") }
    private val iContentProvider: Class<*> by lazy {
        Class.forName("android.content.IContentProvider")
    }

    /** 一次 Provider 引用：用完要还，不然系统一直替这个进程留着它。 */
    private class Lease(val authority: String, val user: Int) : AutoCloseable {
        private val token: IBinder = Binder()
        val provider: Any

        init {
            val holder =
                iActivityManager
                    .getMethod(
                        "getContentProviderExternal",
                        String::class.java,
                        Int::class.javaPrimitiveType,
                        IBinder::class.java,
                        String::class.java,
                    )
                    .invoke(activityManager, authority, user, token, "Zeta")
                    ?: throw IllegalStateException("no provider $authority")
            provider =
                holder.javaClass.getField("provider").get(holder)
                    ?: throw IllegalStateException("provider $authority not ready")
        }

        /** 调 IContentProvider 上第一个参数是 AttributionSource、参数个数对得上的那个方法。 */
        fun call(name: String, vararg arguments: Any?): Any? {
            val method =
                iContentProvider.methods.firstOrNull {
                    it.name == name &&
                        it.parameterCount == arguments.size + 1 &&
                        it.parameterTypes[0] == AttributionSource::class.java
                } ?: throw IllegalStateException("IContentProvider.$name not found")
            return method.invoke(provider, attribution, *arguments)
        }

        override fun close() {
            runCatching {
                iActivityManager
                    .getMethod(
                        "removeContentProviderExternalAsUser",
                        String::class.java,
                        IBinder::class.java,
                        Int::class.javaPrimitiveType,
                    )
                    .invoke(activityManager, authority, token, user)
            }
        }
    }

    private fun authorityOf(uri: Uri): String =
        uri.authority ?: throw IllegalArgumentException("uri without authority")

    private fun query(op: JsonObject, user: Int): JsonObject {
        val uri = Uri.parse(op.str("uri") ?: throw IllegalArgumentException("no uri"))
        val projection = op.arr("projection")?.map { (it as JsonPrimitive).content }?.toTypedArray()
        val limit = (op.int("limit") ?: 50).coerceIn(1, ROW_CAP)
        val offset = (op.int("offset") ?: 0).coerceAtLeast(0)
        val maxChars = (op.int("maxChars") ?: TEXT_CAP).coerceIn(16, TEXT_CAP)
        val queryArgs = queryArgs(op, limit, offset)
        Lease(authorityOf(uri), user).use { lease ->
            val cursor =
                lease.call("query", uri, projection, queryArgs, null) as? Cursor
                    ?: throw IllegalStateException("provider returned no cursor")
            return cursor.use { c -> rows(c, offset, limit, maxChars) }
        }
    }

    /** query 的条件、参数、排序和分页。 */
    private fun queryArgs(op: JsonObject, limit: Int, offset: Int): Bundle =
        Bundle().apply {
            op.str("selection")?.let { putString(ContentResolver.QUERY_ARG_SQL_SELECTION, it) }
            op.arr("args")?.let { args ->
                putStringArray(
                    ContentResolver.QUERY_ARG_SQL_SELECTION_ARGS,
                    args.map { (it as JsonPrimitive).content }.toTypedArray(),
                )
            }
            op.str("sort")?.let { putString(ContentResolver.QUERY_ARG_SQL_SORT_ORDER, it) }
            // 多要一行，好知道后面还有没有
            putInt(ContentResolver.QUERY_ARG_LIMIT, limit + 1)
            if (offset > 0) putInt(ContentResolver.QUERY_ARG_OFFSET, offset)
        }

    /** 把游标读成应答：列名、最多 [limit] 行（从 [offset] 起）、后面还有没有。 */
    private fun rows(c: Cursor, offset: Int, limit: Int, maxChars: Int): JsonObject {
        // 老式的 Provider 不认 limit/offset（MediaStore 认），没认的在这里自己跳过、截断
        val honored = c.extras?.getStringArray(ContentResolver.EXTRA_HONORED_ARGS).orEmpty().toSet()
        if (
            offset > 0 &&
                ContentResolver.QUERY_ARG_OFFSET !in honored &&
                !c.moveToPosition(offset - 1)
        ) {
            return buildJsonObject {
                put("ok", true)
                columns(c)
                putJsonArray("rows") {}
                put("more", false)
            }
        }
        var more = false
        return buildJsonObject {
            put("ok", true)
            columns(c)
            putJsonArray("rows") {
                var count = 0
                while (c.moveToNext()) {
                    if (count == limit) {
                        more = true
                        break
                    }
                    add(row(c, maxChars))
                    count++
                }
            }
            put("more", more)
        }
    }

    private fun kotlinx.serialization.json.JsonObjectBuilder.columns(c: Cursor) {
        putJsonArray("columns") { c.columnNames.forEach { add(JsonPrimitive(it)) } }
    }

    private fun row(c: Cursor, maxChars: Int): JsonArray = buildJsonArray {
        for (i in 0 until c.columnCount) {
            add(
                when (c.getType(i)) {
                    Cursor.FIELD_TYPE_NULL -> JsonNull
                    Cursor.FIELD_TYPE_INTEGER -> JsonPrimitive(c.getLong(i))
                    Cursor.FIELD_TYPE_FLOAT -> JsonPrimitive(c.getDouble(i))
                    Cursor.FIELD_TYPE_BLOB -> JsonNull
                    else -> JsonPrimitive(c.getString(i)?.clipChars(maxChars))
                },
            )
        }
    }

    private fun values(json: JsonObject?): ContentValues =
        ContentValues().apply {
            json?.forEach { (key, value) ->
                val p = value as? JsonPrimitive
                when {
                    p == null || p is JsonNull -> putNull(key)
                    p.isString -> put(key, p.content)
                    p.booleanOrNull != null -> put(key, if (p.booleanOrNull == true) 1 else 0)
                    p.longOrNull != null -> put(key, p.longOrNull)
                    p.doubleOrNull != null -> put(key, p.doubleOrNull)
                    else -> put(key, p.contentOrNull)
                }
            }
        }

    private fun batch(op: JsonObject, user: Int): JsonObject {
        val authority = op.str("authority") ?: throw IllegalArgumentException("no authority")
        val operations = ArrayList<ContentProviderOperation>()
        for (element in op.arr("ops").orEmpty()) {
            val item = element.jsonObject
            val uri = Uri.parse(item.str("uri") ?: throw IllegalArgumentException("no uri"))
            if (uri.authority != authority) throw IllegalArgumentException("uri outside $authority")
            val builder =
                when (item.str("type")) {
                    "insert" -> ContentProviderOperation.newInsert(uri)
                    "update" -> ContentProviderOperation.newUpdate(uri)
                    "delete" -> ContentProviderOperation.newDelete(uri)
                    else -> throw IllegalArgumentException("unknown type ${item.str("type")}")
                }
            if (item.str("type") != "delete") builder.withValues(values(item.obj("values")))
            item.obj("refs")?.forEach { (key, index) ->
                builder.withValueBackReference(key, (index as JsonPrimitive).content.toInt())
            }
            item.str("selection")?.let { selection ->
                builder.withSelection(
                    selection,
                    item.arr("args")?.map { (it as JsonPrimitive).content }?.toTypedArray(),
                )
            }
            item.int("expect")?.let { builder.withExpectedCount(it) }
            operations += builder.build()
        }
        Lease(authority, user).use { lease ->
            val results =
                Array<ContentProviderResult>::class
                    .java
                    .cast(
                        requireNotNull(lease.call("applyBatch", authority, operations)),
                    )
            return buildJsonObject {
                put("ok", true)
                putJsonArray("results") {
                    for (result in results) addJsonObject {
                        result.uri?.let { put("uri", it.toString()) }
                        result.count?.let { put("count", it) }
                    }
                }
            }
        }
    }

    private fun image(op: JsonObject, user: Int): JsonObject {
        val uri = Uri.parse(op.str("uri") ?: throw IllegalArgumentException("no uri"))
        val edge = (op.int("edge") ?: 1024).coerceIn(64, 2048)
        Lease(authorityOf(uri), user).use { lease ->
            // 视频取系统生成的预览帧；图片读原图再缩，系统缩略图太小，截图里的字看不清
            val file: AssetFileDescriptor =
                if (op.bool("video") == true) {
                    val options =
                        Bundle().apply {
                            putParcelable(ContentResolver.EXTRA_SIZE, Point(edge, edge))
                        }
                    lease.call("openTypedAssetFile", uri, "image/*", options, null)
                        as? AssetFileDescriptor ?: throw IllegalStateException("no preview")
                } else {
                    val fd =
                        lease.call("openFile", uri, "r", null) as? ParcelFileDescriptor
                            ?: throw IllegalStateException("cannot open")
                    AssetFileDescriptor(fd, 0, AssetFileDescriptor.UNKNOWN_LENGTH)
                }
            val decoded = file.use {
                Images.decodeWithin(
                    ImageDecoder.createSource(java.util.concurrent.Callable { file }),
                    edge,
                )
            }
            val bitmap = decoded.bitmap
            return buildJsonObject {
                put("ok", true)
                put("width", bitmap.width)
                put("height", bitmap.height)
                put("sourceWidth", decoded.sourceWidth)
                put("sourceHeight", decoded.sourceHeight)
                put("jpeg", Base64.encodeToString(Images.jpeg(bitmap, 80), Base64.NO_WRAP))
            }
        }
    }

    private fun notifications(op: JsonObject, user: Int): JsonObject {
        val binder =
            Class.forName("android.os.ServiceManager")
                .getMethod("getService", String::class.java)
                .invoke(null, Context.NOTIFICATION_SERVICE) as IBinder
        val manager =
            Class.forName("android.app.INotificationManager\$Stub")
                .getMethod("asInterface", IBinder::class.java)
                .invoke(null, binder)!!
        val api = Class.forName("android.app.INotificationManager")
        val maxChars = (op.int("maxChars") ?: 2_000).coerceIn(16, TEXT_CAP)
        val since = (op["since"] as? JsonPrimitive)?.longOrNull ?: 0
        val active =
            api.getMethod(
                    "getActiveNotificationsWithAttribution",
                    String::class.java,
                    String::class.java,
                )
                .invoke(manager, "root", null) as? Array<*>
        // 下面两样只在用户开了系统的通知历史（notification_history_enabled）时才有内容：
        // 系统留着的最近移除的通知（划掉的、应用自己撤掉的），以及 24 小时内响铃、弹出过的通知的标题和正文
        val archive = (op.int("archive") ?: 0).coerceIn(0, 500)
        val removed =
            if (archive == 0) null
            else
                runCatching {
                    api.getMethod(
                            "getHistoricalNotificationsWithAttribution",
                            String::class.java,
                            String::class.java,
                            Int::class.javaPrimitiveType,
                            Boolean::class.javaPrimitiveType,
                        )
                        .invoke(manager, "root", null, archive, false) as? Array<*>
                }
                    .getOrNull()
        val history =
            if (op.bool("history") != true) emptyList()
            else {
                val binderHistory = runCatching {
                    val result =
                        api.getMethod(
                                "getNotificationHistory",
                                String::class.java,
                                String::class.java,
                            )
                            .invoke(manager, "root", null)
                    drainNotificationHistory(result, since, maxChars)
                }
                    .getOrDefault(emptyList())
                binderHistory.ifEmpty {
                    readNotificationHistoryProtoDir(
                        File("/data/system_ce/$user/notification_history/history"),
                        since,
                        maxChars,
                    )
                }
            }
        return buildJsonObject {
            put("ok", true)
            putJsonArray("items") {
                active.orEmpty().filterIsInstance<StatusBarNotification>().forEach {
                    add(notification(it, "active", maxChars))
                }
                removed
                    .orEmpty()
                    .filterIsInstance<StatusBarNotification>()
                    .filter { it.postTime >= since }
                    .forEach { add(notification(it, "removed", maxChars)) }
                history
                    .distinct()
                    .sortedByDescending { (it["time"] as JsonPrimitive).long }
                    .take(HISTORY_CAP)
                    .forEach { add(it) }
            }
        }
    }

    /**
     * 迭代消费跨 Binder 返回的 `NotificationHistory`：跨进程反序列化后 `getNotificationsToWrite()` 为空， 必须经
     * `hasNextNotification()` / `getNextNotification()` 逐条读取。
     */
    internal fun drainNotificationHistory(
        historyObj: Any?,
        since: Long,
        maxChars: Int,
    ): List<JsonObject> {
        if (historyObj == null) return emptyList()
        val cls = historyObj.javaClass
        val hasNext = cls.getMethod("hasNextNotification")
        val getNext = cls.getMethod("getNextNotification")
        val items = ArrayList<JsonObject>()
        var cachedClass: Class<*>? = null
        var getters: HistoricalGetters? = null
        var steps = 0
        while (steps < MAX_HISTORY_SCAN && (hasNext.invoke(historyObj) as? Boolean) == true) {
            steps++
            val next = getNext.invoke(historyObj) ?: break
            val itemClass = next.javaClass
            if (getters == null || cachedClass !== itemClass) {
                cachedClass = itemClass
                getters = HistoricalGetters(itemClass)
            }
            historical(next, getters, since, maxChars)?.let(items::add)
        }
        return items
    }

    /**
     * root 只读兜底：直接解析系统 `/data/system_ce/<user>/notification_history/history/` 下的 AOSP
     * `NotificationHistoryProto` 二进制文件，不写入也不修改任何系统文件。
     */
    internal fun readNotificationHistoryProtoDir(
        dir: File,
        since: Long,
        maxChars: Int,
    ): List<JsonObject> {
        if (!dir.isDirectory) return emptyList()
        val files =
            dir.listFiles()
                ?.filter { f ->
                    f.isFile &&
                        !f.name.endsWith(".bak") &&
                        !f.name.endsWith(".tmp") &&
                        f.length() in 1..MAX_PROTO_FILE_BYTES
                }
                ?.sortedByDescending { it.name } ?: return emptyList()
        val items = ArrayList<JsonObject>()
        for (file in files) {
            val bytes = runCatching { file.readBytes() }.getOrNull() ?: continue
            runCatching { parseNotificationHistoryProto(bytes, since, maxChars) }
                .getOrNull()
                ?.let(items::addAll)
        }
        return items
    }

    private data class RawProtoNotification(
        val pkg: String?,
        val pkgIndex: Int?,
        val postedTimeMs: Long?,
        val title: String?,
        val text: String?,
    )

    /** 净室解码 AOSP `NotificationHistoryProto`（字段号见 `notificationhistory.proto`）。 */
    internal fun parseNotificationHistoryProto(
        bytes: ByteArray,
        since: Long,
        maxChars: Int,
    ): List<JsonObject> {
        val stringPool = ArrayList<String>()
        val raw = ArrayList<RawProtoNotification>()
        val reader = ProtoCursor(bytes, 0, bytes.size)
        while (!reader.eof) {
            val tag = reader.readVarint() ?: break
            val fieldNumber = (tag ushr 3).toInt()
            val wireType = (tag and 0x7L).toInt()
            when {
                fieldNumber == 1 && wireType == WIRE_LENGTH_DELIMITED -> {
                    val sub = reader.readSubMessage() ?: break
                    parseStringPool(sub, stringPool)
                }
                fieldNumber == 3 && wireType == WIRE_LENGTH_DELIMITED -> {
                    val sub = reader.readSubMessage() ?: break
                    raw += parseProtoNotification(sub)
                }
                else -> if (!reader.skipField(wireType)) break
            }
        }
        val items = ArrayList<JsonObject>(raw.size)
        for (entry in raw) {
            val time = entry.postedTimeMs ?: continue
            if (time < since) continue
            val pkg =
                entry.pkg ?: entry.pkgIndex?.let { idx -> stringPool.getOrNull(idx - 1) } ?: ""
            items += buildJsonObject {
                put("pkg", pkg)
                put("time", time)
                put("state", "history")
                entry.title?.let { put("title", it.clipChars(maxChars)) }
                entry.text?.let { put("text", it.clipChars(maxChars)) }
            }
        }
        return items
    }

    private fun parseStringPool(cursor: ProtoCursor, out: MutableList<String>) {
        while (!cursor.eof) {
            val tag = cursor.readVarint() ?: break
            val fieldNumber = (tag ushr 3).toInt()
            val wireType = (tag and 0x7L).toInt()
            if (fieldNumber == 2 && wireType == WIRE_LENGTH_DELIMITED) {
                val value = cursor.readString() ?: break
                out += value
            } else if (!cursor.skipField(wireType)) {
                break
            }
        }
    }

    private fun parseProtoNotification(cursor: ProtoCursor): RawProtoNotification {
        var pkg: String? = null
        var pkgIndex: Int? = null
        var postedTimeMs: Long? = null
        var title: String? = null
        var text: String? = null
        while (!cursor.eof) {
            val tag = cursor.readVarint() ?: break
            val fieldNumber = (tag ushr 3).toInt()
            val wireType = (tag and 0x7L).toInt()
            when {
                fieldNumber == 1 && wireType == WIRE_LENGTH_DELIMITED ->
                    pkg = cursor.readString() ?: break
                fieldNumber == 2 && wireType == WIRE_VARINT ->
                    pkgIndex = (cursor.readVarint() ?: break).toInt()
                fieldNumber == 9 && wireType == WIRE_VARINT ->
                    postedTimeMs = cursor.readVarint() ?: break
                fieldNumber == 10 && wireType == WIRE_LENGTH_DELIMITED ->
                    title = cursor.readString() ?: break
                fieldNumber == 11 && wireType == WIRE_LENGTH_DELIMITED ->
                    text = cursor.readString() ?: break
                else -> if (!cursor.skipField(wireType)) break
            }
        }
        return RawProtoNotification(pkg, pkgIndex, postedTimeMs, title, text)
    }

    private const val WIRE_VARINT = 0
    private const val WIRE_FIXED64 = 1
    private const val WIRE_LENGTH_DELIMITED = 2
    private const val WIRE_FIXED32 = 5

    private class ProtoCursor(
        private val data: ByteArray,
        private var pos: Int,
        private val limit: Int,
    ) {
        val eof: Boolean
            get() = pos >= limit

        fun readVarint(): Long? {
            var result = 0L
            var shift = 0
            while (shift < 64) {
                if (pos >= limit) return null
                val b = data[pos++].toInt()
                result = result or ((b and 0x7f).toLong() shl shift)
                if ((b and 0x80) == 0) return result
                shift += 7
            }
            return null
        }

        private inline fun <T> readLengthRange(block: (start: Int, length: Int) -> T): T? {
            val len = readVarint() ?: return null
            if (len < 0L || len > (limit - pos).toLong()) return null
            val start = pos
            val n = len.toInt()
            pos += n
            return block(start, n)
        }

        fun readSubMessage(): ProtoCursor? = readLengthRange { start, n ->
            ProtoCursor(data, start, start + n)
        }

        fun readString(): String? = readLengthRange { start, n ->
            String(data, start, n, Charsets.UTF_8)
        }

        fun skipField(wireType: Int): Boolean =
            when (wireType) {
                WIRE_VARINT -> readVarint() != null
                WIRE_FIXED64 -> skipBytes(8L)
                WIRE_LENGTH_DELIMITED -> {
                    val len = readVarint() ?: return false
                    skipBytes(len)
                }
                WIRE_FIXED32 -> skipBytes(4L)
                else -> false
            }

        private fun skipBytes(count: Long): Boolean {
            if (count < 0L || count > (limit - pos).toLong()) return false
            pos += count.toInt()
            return true
        }
    }

    private class HistoricalGetters(cls: Class<*>) {
        val postedTimeMs = runCatching { cls.getMethod("getPostedTimeMs") }.getOrNull()
        val pkg = runCatching { cls.getMethod("getPackage") }.getOrNull()
        val title = runCatching { cls.getMethod("getTitle") }.getOrNull()
        val text = runCatching { cls.getMethod("getText") }.getOrNull()
    }

    /** NotificationHistory.HistoricalNotification（隐藏类，经反射读）：只有包名、时间、标题、正文。 */
    private fun historical(
        item: Any,
        getters: HistoricalGetters,
        since: Long,
        maxChars: Int,
    ): JsonObject? {
        fun invoke(method: java.lang.reflect.Method?): Any? = method?.let {
            runCatching { it.invoke(item) }.getOrNull()
        }
        val time = invoke(getters.postedTimeMs) as? Long ?: return null
        if (time < since) return null
        return buildJsonObject {
            put("pkg", invoke(getters.pkg)?.toString().orEmpty())
            put("time", time)
            put("state", "history")
            invoke(getters.title)?.toString()?.let { put("title", it.clipChars(maxChars)) }
            invoke(getters.text)?.toString()?.let { put("text", it.clipChars(maxChars)) }
        }
    }

    private fun notification(sbn: StatusBarNotification, state: String, maxChars: Int): JsonObject {
        val n = sbn.notification
        val extras = n.extras
        fun text(key: String) = extras.getCharSequence(key)?.toString()?.clipChars(maxChars)
        val lines =
            extras
                .getCharSequenceArray(android.app.Notification.EXTRA_TEXT_LINES)
                ?.joinToString("\n")
        val messages = runCatching {
            extras
                .getParcelableArray(
                    android.app.Notification.EXTRA_MESSAGES,
                    android.os.Parcelable::class.java,
                )
                ?.mapNotNull { message ->
                    val bundle = message as? Bundle ?: return@mapNotNull null
                    val body = bundle.getCharSequence("text")?.toString() ?: return@mapNotNull null
                    val sender = bundle.getCharSequence("sender")?.toString()
                    if (sender.isNullOrBlank()) body else "$sender: $body"
                }
                ?.takeLast(5)
                ?.joinToString("\n")
        }
            .getOrNull()
        return buildJsonObject {
            put("key", sbn.key)
            put("pkg", sbn.packageName)
            put("time", sbn.postTime)
            put("state", state)
            put("ongoing", n.flags and android.app.Notification.FLAG_ONGOING_EVENT != 0)
            put("summary", n.flags and android.app.Notification.FLAG_GROUP_SUMMARY != 0)
            text(android.app.Notification.EXTRA_TITLE)?.let { put("title", it) }
            text(android.app.Notification.EXTRA_TEXT)?.let { put("text", it) }
            text(android.app.Notification.EXTRA_BIG_TEXT)?.let { put("big", it) }
            text(android.app.Notification.EXTRA_SUB_TEXT)?.let { put("sub", it) }
            (messages ?: lines)?.let { put("lines", it.clipChars(maxChars)) }
        }
    }
}

/**
 * Zeta 这一侧：经 su 起一次 [ProviderHelper]，交给它一组操作，等它把结果交回来。每次约一秒（启动 app_process）。 结果只在内存里交给调用方，不写日志、不缓存。
 */
internal object RootProvider {
    /**
     * 执行 [ops]，返回与之一一对应的结果；整个调用失败时抛出异常，message 是给人看的原因。 [system]：以 system（uid
     * 1000）身份起辅助进程。小米录音机、便签这类系统应用的 Provider 只认系统身份的调用方， 对 root 一律返回空。uid 要在进程启动前换好，见 [appProcess]。
     */
    fun run(
        context: Context,
        ops: List<JsonObject>,
        timeoutMs: Long = 30_000,
        system: Boolean = false,
    ): List<JsonObject> {
        val request = buildJsonObject {
            put("user", RootExec.androidUser)
            put("ops", JsonArray(ops))
        }
            .toString()
        val script =
            appProcess(
                context.applicationInfo.sourceDir,
                ProviderHelper::class.java.name,
                listOf(request),
                if (system) Process.SYSTEM_UID else null,
            )
        val result = RootExec.run(script, timeoutMs)
        if (result.timedOut) throw IllegalStateException("读取超时（${timeoutMs / 1000} 秒）")
        val line =
            result.stdout.lineSequence().lastOrNull { it.startsWith(ProviderHelper.MARK) }
                ?: throw IllegalStateException(
                    "root 辅助进程没有结果（退出码 ${result.exitCode}）" +
                        result.stderr.trim().take(200).let { if (it.isEmpty()) "" else "：$it" },
                )
        val reply = Json.parseToJsonElement(line.removePrefix(ProviderHelper.MARK)).jsonObject
        if (reply.bool("ok") != true)
            throw IllegalStateException(reply.str("error") ?: "root 辅助进程失败")
        return reply.arr("results").orEmpty().map { it.jsonObject }
    }

    /** 只执行一项，失败时抛出异常。 */
    fun one(
        context: Context,
        op: JsonObject,
        timeoutMs: Long = 30_000,
        system: Boolean = false,
    ): JsonObject {
        val result = run(context, listOf(op), timeoutMs, system).single()
        if (result.bool("ok") != true) throw IllegalStateException(result.str("error") ?: "失败")
        return result
    }

    /** 把 query 的结果变成按列名取值的行。 */
    fun rows(result: JsonObject): List<Map<String, JsonElement>> {
        val columns = result.arr("columns").orEmpty().map { (it as JsonPrimitive).content }
        return result.arr("rows").orEmpty().map { row -> columns.zip(row as JsonArray).toMap() }
    }
}
