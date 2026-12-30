package com.dzshzx.zeta.core.notify

import android.app.Notification
import android.content.ContentValues
import android.content.Context
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteOpenHelper
import android.os.Bundle
import android.os.Parcelable
import android.service.notification.StatusBarNotification
import com.dzshzx.zeta.core.AppVariant
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.PhoneNotificationItemWire
import java.io.File
import java.security.MessageDigest
import java.util.UUID
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.JsonObject

/** 一条待入库的通知快照（已展开正文，绝不打码）。 */
internal data class ArchiveInput(
    val sbnKey: String,
    val pkg: String,
    val postTime: Long,
    val title: String?,
    val body: String?,
    val ongoing: Boolean,
    val category: String?,
    val template: String? = null,
    val progressIndeterminate: Boolean = false,
    val progressMax: Int = 0,
    val progress: Int = 0,
    val groupSummary: Boolean = false,
)

/** 已落盘的全量通知记录。 */
internal data class ArchivedNotification(
    val seq: Long,
    val dedupKey: String,
    val sbnKey: String,
    val pkg: String,
    val postTime: Long,
    val title: String?,
    val body: String?,
    val ongoing: Boolean,
    val category: String?,
) {
    internal fun toWire(): PhoneNotificationItemWire =
        PhoneNotificationItemWire(
            seq = seq,
            dedupKey = dedupKey,
            sbnKey = sbnKey,
            pkg = pkg,
            postTime = postTime,
            title = title.orEmpty(),
            body = body.orEmpty(),
            ongoing = ongoing,
            category = category.orEmpty(),
        )

    fun toWireJson(): JsonObject =
        HubWireJson.encodeObject(PhoneNotificationItemWire.serializer(), toWire())

    /** 估算序列化成单条 JSON 元素的 UTF-8 字节数（含 JSON 键与分隔符余量，零分配）。 */
    fun approxWireBytes(): Int =
        160 +
            utf8ByteLength(dedupKey) +
            utf8ByteLength(sbnKey) +
            utf8ByteLength(pkg) +
            utf8ByteLength(title) +
            utf8ByteLength(body) +
            utf8ByteLength(category)
}

private fun utf8ByteLength(s: String?): Int {
    if (s.isNullOrEmpty()) return 0
    var bytes = 0
    var i = 0
    while (i < s.length) {
        val ch = s[i]
        when {
            ch.code < 0x80 -> bytes += 1
            ch.code < 0x800 -> bytes += 2
            Character.isHighSurrogate(ch) &&
                i + 1 < s.length &&
                Character.isLowSurrogate(s[i + 1]) -> {
                bytes += 4
                i++
            }
            else -> bytes += 3
        }
        i++
    }
    return bytes
}

/** 通知入库前的纯逻辑噪声过滤器（按 U2：绝不打码正文，仅过滤本包、空文案、媒体播放控条、高频进度条与 128 槽未变更常驻通知）。 */
internal class NotificationArchiveFilter(
    private val isSelfPackage: (String) -> Boolean = AppVariant::isZetaPackage,
    private val lruCapacity: Int = ONGOING_LRU_CAPACITY,
) {
    private val ongoingLru =
        object : LinkedHashMap<String, Pair<String, String>>(lruCapacity + 1, 0.75f, true) {
            override fun removeEldestEntry(
                eldest: MutableMap.MutableEntry<String, Pair<String, String>>?,
            ): Boolean = size > lruCapacity
        }

    /** 只读判定应丢弃的原因（不修改常驻通知 LRU）；返回 null 表示应当入库。 */
    @Synchronized
    fun dropReason(input: ArchiveInput): String? {
        if (input.pkg.isBlank() || isSelfPackage(input.pkg)) return "self"
        if (input.groupSummary) return "group_summary"
        val title = input.title?.trim().orEmpty()
        val body = input.body?.trim().orEmpty()
        if (title.isEmpty() && body.isEmpty()) return "empty"
        metaDropReason(
                pkg = input.pkg,
                groupSummary = input.groupSummary,
                category = input.category,
                template = input.template,
                ongoing = input.ongoing,
                progressIndeterminate = input.progressIndeterminate,
                progressMax = input.progressMax,
                progress = input.progress,
                isSelfPackage = isSelfPackage,
            )
            ?.let {
                return it
            }
        if (input.ongoing && input.sbnKey.isNotEmpty()) {
            if (ongoingLru[input.sbnKey] == (title to body)) return "unchanged_ongoing"
        }
        return null
    }

    /** 在确认入队或落盘成功后记录常驻通知 LRU 状态。 */
    @Synchronized
    fun markRecorded(input: ArchiveInput) {
        if (!input.ongoing || input.sbnKey.isEmpty()) return
        val title = input.title?.trim().orEmpty()
        val body = input.body?.trim().orEmpty()
        ongoingLru[input.sbnKey] = title to body
    }

    /** 返回应丢弃的原因并登记已通过的常驻通知（兼容纯过滤器单测入口）。 */
    @Synchronized
    fun shouldDrop(input: ArchiveInput): String? {
        dropReason(input)?.let {
            return it
        }
        markRecorded(input)
        return null
    }

    companion object {
        const val ONGOING_LRU_CAPACITY = 128

        private val sha256 = ThreadLocal.withInitial { MessageDigest.getInstance("SHA-256") }

        /** 无需展开正文即可判定的过滤原因（供 `fromStatusBar` 预过滤与 `shouldDrop` 共用）。 */
        internal fun metaDropReason(
            pkg: String,
            groupSummary: Boolean,
            category: String?,
            template: String?,
            ongoing: Boolean,
            progressIndeterminate: Boolean,
            progressMax: Int,
            progress: Int,
            isSelfPackage: (String) -> Boolean = AppVariant::isZetaPackage,
        ): String? {
            if (pkg.isBlank() || isSelfPackage(pkg)) return "self"
            if (groupSummary) return "group_summary"
            if (category == Notification.CATEGORY_TRANSPORT) return "transport"
            if (template?.contains("MediaStyle", ignoreCase = true) == true) return "media_style"
            if (
                ongoing &&
                    (category == Notification.CATEGORY_PROGRESS ||
                        progressIndeterminate ||
                        (progressMax > 0 && progress < progressMax))
            ) {
                return "progress"
            }
            return null
        }

        fun dedupKey(pkg: String, postTime: Long, title: String?, body: String?): String {
            val raw =
                "$pkg\u0000$postTime\u0000${title?.trim().orEmpty()}\u0000${body?.trim().orEmpty()}"
            val digest = sha256.get()!!
            digest.reset()
            return digest.digest(raw.toByteArray(Charsets.UTF_8)).toHexString().take(32)
        }
    }
}

/**
 * 手机端全量通知本地持久化库（U2）：
 * - 使用 Android SDK `SQLiteOpenHelper` + WAL，零三方依赖；
 * - 落盘于 `context.noBackupFilesDir/notifications.db`（防云备份）；
 * - 首次写入时懒建单一 daemon 写线程（空闲零线程、零轮询）；
 * - 维护 `sync_watermarks(host_id, last_acked_seq, updated_at)` 支持多远程主机幂等断点续传。
 */
internal class NotificationArchive
internal constructor(
    context: Context,
    dbFile: File = File(context.noBackupFilesDir, DB_NAME),
    private val filter: NotificationArchiveFilter = NotificationArchiveFilter(),
) {
    private val helper = DbHelper(context.applicationContext, dbFile.absolutePath)
    private val queue = LinkedBlockingQueue<ArchiveInput>(WRITE_QUEUE_CAP)
    private val writerStarted = AtomicBoolean(false)
    private val closed = AtomicBoolean(false)
    private val listeners = CopyOnWriteArrayList<() -> Unit>()
    private val archiveIdLock = Any()
    @Volatile private var cachedArchiveId: String? = null

    /** 当前归档库的持久化 UUID（首次读取时生成并写入 `meta` 表，删库重建后自动更换）。 */
    fun archiveId(): String {
        if (closed.get()) return ""
        cachedArchiveId?.let {
            return it
        }
        return synchronized(archiveIdLock) {
            if (closed.get()) return@synchronized ""
            cachedArchiveId?.let {
                return@synchronized it
            }
            val db = helper.writableDatabase
            ensureMetaTable(db)
            val existing =
                db.query(
                        "meta",
                        arrayOf("value"),
                        "key = ?",
                        arrayOf(META_ARCHIVE_ID),
                        null,
                        null,
                        null,
                        "1",
                    )
                    .use { c ->
                        if (c.moveToFirst()) c.getString(0)?.takeIf { it.isNotBlank() } else null
                    }
            val resolved =
                existing
                    ?: UUID.randomUUID().toString().also { generated ->
                        val cv =
                            ContentValues().apply {
                                put("key", META_ARCHIVE_ID)
                                put("value", generated)
                            }
                        db.insertWithOnConflict(
                            "meta",
                            null,
                            cv,
                            SQLiteDatabase.CONFLICT_IGNORE,
                        )
                    }
            cachedArchiveId = resolved
            resolved
        }
    }

    fun addOnInsertedListener(listener: () -> Unit) {
        listeners += listener
    }

    fun removeOnInsertedListener(listener: () -> Unit) {
        listeners -= listener
    }

    /** 异步入库（在通知监听回调中调用，不阻塞主线程）；仅在入队成功后更新常驻 LRU 并懒启动单写线程。 */
    fun record(input: ArchiveInput) {
        if (closed.get()) return
        if (filter.dropReason(input) != null) return
        if (!queue.offer(input)) return
        filter.markRecorded(input)
        ensureWriter()
    }

    /** 同步入库（单测或直接导入用）；被过滤或去重忽略时返回 null，新入库后更新常驻 LRU 并返回 seq。 */
    fun recordSync(input: ArchiveInput): Long? {
        if (closed.get()) return null
        if (filter.dropReason(input) != null) return null
        val seq = insertRow(input) ?: return null
        filter.markRecorded(input)
        notifyInserted()
        return seq
    }

    private fun ensureWriter() {
        if (!writerStarted.compareAndSet(false, true)) return
        Thread(
                {
                    while (!closed.get()) {
                        val item = runCatching { queue.take() }.getOrNull() ?: break
                        if (closed.get()) break
                        val inserted = runCatching { insertRow(item) }.getOrNull()
                        if (inserted != null) notifyInserted()
                    }
                },
                "zeta-notify-archive",
            )
            .apply { isDaemon = true }
            .start()
    }

    private fun notifyInserted() {
        for (l in listeners) {
            runCatching { l() }
        }
    }

    private fun insertRow(input: ArchiveInput): Long? {
        val title = input.title?.trim()?.takeIf { it.isNotEmpty() }
        val body = input.body?.trim()?.takeIf { it.isNotEmpty() }
        val dedup = NotificationArchiveFilter.dedupKey(input.pkg, input.postTime, title, body)
        val cv =
            ContentValues().apply {
                put("dedup_key", dedup)
                put("sbn_key", input.sbnKey)
                put("pkg", input.pkg)
                put("post_time", input.postTime)
                put("title", title)
                put("body", body)
                put("ongoing", if (input.ongoing) 1 else 0)
                put("category", input.category)
            }
        val db = helper.writableDatabase
        val seq = db.insertWithOnConflict("notifications", null, cv, SQLiteDatabase.CONFLICT_IGNORE)
        return seq.takeIf { it > 0 }
    }

    /** 按时间窗口（含 start、不含 end）与可选包名/关键词查询本地归档通知，按 post_time 倒序。 */
    fun query(
        startMs: Long? = null,
        endMs: Long? = null,
        pkg: String? = null,
        limit: Int = 500,
    ): List<ArchivedNotification> {
        if (closed.get()) return emptyList()
        val where = ArrayList<String>()
        val args = ArrayList<String>()
        startMs?.let {
            where += "post_time >= ?"
            args += it.toString()
        }
        endMs?.let {
            where += "post_time < ?"
            args += it.toString()
        }
        pkg?.takeIf { it.isNotBlank() }
            ?.let {
                where += "pkg = ?"
                args += it
            }
        val selection = where.takeIf { it.isNotEmpty() }?.joinToString(" AND ")
        val db = helper.readableDatabase
        val out = ArrayList<ArchivedNotification>()
        db.query(
                "notifications",
                COLUMNS,
                selection,
                args.takeIf { it.isNotEmpty() }?.toTypedArray(),
                null,
                null,
                "post_time DESC, seq DESC",
                limit.coerceIn(1, 2_000).toString(),
            )
            .use { c ->
                while (c.moveToNext()) out += readRow(c)
            }
        return out
    }

    fun lastAckedSeq(hostId: String): Long {
        if (closed.get() || hostId.isBlank()) return 0L
        val db = helper.readableDatabase
        db.query(
                "sync_watermarks",
                arrayOf("last_acked_seq"),
                "host_id = ?",
                arrayOf(hostId),
                null,
                null,
                null,
                "1",
            )
            .use { c ->
                return if (c.moveToFirst()) c.getLong(0) else 0L
            }
    }

    fun hasPending(hostId: String): Boolean {
        if (closed.get() || hostId.isBlank()) return false
        val after = lastAckedSeq(hostId)
        val db = helper.readableDatabase
        db.query(
                "notifications",
                arrayOf("seq"),
                "seq > ?",
                arrayOf(after.toString()),
                null,
                null,
                "seq ASC",
                "1",
            )
            .use { c ->
                return c.moveToFirst()
            }
    }

    /** 取指定主机尚未确认的一批待同步通知（按 seq 升序，<= maxItems 且估算负载 <= maxBytes）。 */
    fun pendingBatch(
        hostId: String,
        maxItems: Int = MAX_BATCH_ITEMS,
        maxBytes: Int = MAX_BATCH_BYTES,
    ): List<ArchivedNotification> {
        if (closed.get() || hostId.isBlank()) return emptyList()
        val after = lastAckedSeq(hostId)
        val db = helper.readableDatabase
        val out = ArrayList<ArchivedNotification>()
        var usedBytes = 256
        db.query(
                "notifications",
                COLUMNS,
                "seq > ?",
                arrayOf(after.toString()),
                null,
                null,
                "seq ASC",
                maxItems.coerceIn(1, MAX_BATCH_ITEMS).toString(),
            )
            .use { c ->
                while (c.moveToNext()) {
                    val row = readRow(c)
                    val est = row.approxWireBytes()
                    if (out.isNotEmpty() && usedBytes + est > maxBytes) break
                    out += row
                    usedBytes += est
                }
            }
        return out
    }

    /** 单调推进指定主机的同步水位（单条原子 upsert）。 */
    fun ackWatermark(hostId: String, ackedMaxSeq: Long, nowMs: Long = System.currentTimeMillis()) {
        if (closed.get() || hostId.isBlank() || ackedMaxSeq <= 0L) return
        val db = helper.writableDatabase
        db.execSQL(
            """
            INSERT INTO sync_watermarks(host_id, last_acked_seq, updated_at)
            VALUES (?, ?, ?)
            ON CONFLICT(host_id) DO UPDATE SET
                last_acked_seq = MAX(last_acked_seq, excluded.last_acked_seq),
                updated_at = excluded.updated_at
            """
                .trimIndent(),
            arrayOf<Any>(hostId, ackedMaxSeq, nowMs),
        )
    }

    fun close() {
        closed.set(true)
        listeners.clear()
        runCatching { helper.close() }
    }

    private fun readRow(c: android.database.Cursor): ArchivedNotification =
        ArchivedNotification(
            seq = c.getLong(0),
            dedupKey = c.getString(1),
            sbnKey = c.getString(2),
            pkg = c.getString(3),
            postTime = c.getLong(4),
            title = c.getString(5),
            body = c.getString(6),
            ongoing = c.getInt(7) != 0,
            category = c.getString(8),
        )

    private class DbHelper(context: Context, dbPath: String) :
        SQLiteOpenHelper(context, dbPath, null, DB_VERSION) {
        override fun onConfigure(db: SQLiteDatabase) {
            super.onConfigure(db)
            db.enableWriteAheadLogging()
        }

        override fun onCreate(db: SQLiteDatabase) {
            db.execSQL(
                """
                CREATE TABLE IF NOT EXISTS notifications (
                    seq INTEGER PRIMARY KEY AUTOINCREMENT,
                    dedup_key TEXT NOT NULL UNIQUE,
                    sbn_key TEXT NOT NULL,
                    pkg TEXT NOT NULL,
                    post_time INTEGER NOT NULL,
                    title TEXT,
                    body TEXT,
                    ongoing INTEGER NOT NULL,
                    category TEXT
                )
                """
                    .trimIndent(),
            )
            db.execSQL(
                "CREATE INDEX IF NOT EXISTS idx_notifications_post_time ON notifications(post_time DESC)",
            )
            db.execSQL(
                "CREATE INDEX IF NOT EXISTS idx_notifications_pkg_time ON notifications(pkg, post_time DESC)",
            )
            db.execSQL(
                "CREATE INDEX IF NOT EXISTS idx_notifications_seq ON notifications(seq)",
            )
            db.execSQL(
                """
                CREATE TABLE IF NOT EXISTS sync_watermarks (
                    host_id TEXT PRIMARY KEY,
                    last_acked_seq INTEGER NOT NULL,
                    updated_at INTEGER NOT NULL
                )
                """
                    .trimIndent(),
            )
            ensureMetaTable(db)
        }

        override fun onUpgrade(db: SQLiteDatabase, oldVersion: Int, newVersion: Int) {
            if (oldVersion < 2) {
                ensureMetaTable(db)
            }
        }
    }

    companion object {
        const val DB_NAME = "notifications.db"
        const val DB_VERSION = 2
        const val META_ARCHIVE_ID = "archive_id"
        const val MAX_BATCH_ITEMS = 100
        const val MAX_BATCH_BYTES = 240 * 1024
        private const val WRITE_QUEUE_CAP = 1_024

        private fun ensureMetaTable(db: SQLiteDatabase) {
            db.execSQL(
                """
                CREATE TABLE IF NOT EXISTS meta (
                    key TEXT PRIMARY KEY,
                    value TEXT NOT NULL
                )
                """
                    .trimIndent(),
            )
        }

        private val COLUMNS =
            arrayOf(
                "seq",
                "dedup_key",
                "sbn_key",
                "pkg",
                "post_time",
                "title",
                "body",
                "ongoing",
                "category",
            )

        @Volatile private var instance: NotificationArchive? = null

        fun shared(context: Context): NotificationArchive =
            instance
                ?: synchronized(this) {
                    instance
                        ?: NotificationArchive(context.applicationContext).also { instance = it }
                }

        /** 从系统 [StatusBarNotification] 提取完整未打码的通知内容（先预过滤元信息，避免无效展开消息数组）。 */
        fun fromStatusBar(sbn: StatusBarNotification): ArchiveInput {
            val n = sbn.notification
            val extras = n.extras ?: Bundle.EMPTY
            val pkg = sbn.packageName.orEmpty()
            val ongoing =
                n.flags and
                    (Notification.FLAG_ONGOING_EVENT or Notification.FLAG_FOREGROUND_SERVICE) != 0
            val groupSummary = n.flags and Notification.FLAG_GROUP_SUMMARY != 0
            val template = extras.getString(Notification.EXTRA_TEMPLATE)
            val progressIndeterminate =
                extras.getBoolean(Notification.EXTRA_PROGRESS_INDETERMINATE, false)
            val progressMax = extras.getInt(Notification.EXTRA_PROGRESS_MAX, 0)
            val progress = extras.getInt(Notification.EXTRA_PROGRESS, 0)
            if (
                NotificationArchiveFilter.metaDropReason(
                    pkg = pkg,
                    groupSummary = groupSummary,
                    category = n.category,
                    template = template,
                    ongoing = ongoing,
                    progressIndeterminate = progressIndeterminate,
                    progressMax = progressMax,
                    progress = progress,
                ) != null
            ) {
                return ArchiveInput(
                    sbnKey = sbn.key.orEmpty(),
                    pkg = pkg,
                    postTime = sbn.postTime,
                    title = null,
                    body = null,
                    ongoing = ongoing,
                    category = n.category,
                    template = template,
                    progressIndeterminate = progressIndeterminate,
                    progressMax = progressMax,
                    progress = progress,
                    groupSummary = groupSummary,
                )
            }
            fun text(key: String) = extras.getCharSequence(key)?.toString().orEmpty().trim()
            val messages = runCatching {
                extras
                    .getParcelableArray(Notification.EXTRA_MESSAGES, Parcelable::class.java)
                    ?.mapNotNull { message ->
                        val bundle = message as? Bundle ?: return@mapNotNull null
                        val body =
                            bundle.getCharSequence("text")?.toString() ?: return@mapNotNull null
                        val sender = bundle.getCharSequence("sender")?.toString()
                        if (sender.isNullOrBlank()) body else "$sender: $body"
                    }
                    ?.joinToString("\n")
            }
                .getOrNull()
                .orEmpty()
            val lines =
                extras
                    .getCharSequenceArray(Notification.EXTRA_TEXT_LINES)
                    ?.joinToString("\n")
                    .orEmpty()
            val body =
                listOf(
                        text(Notification.EXTRA_BIG_TEXT),
                        messages,
                        lines,
                        text(Notification.EXTRA_TEXT),
                    )
                    .filter { it.isNotBlank() }
                    .maxByOrNull { it.length }
            val title =
                text(Notification.EXTRA_TITLE)
                    .ifBlank { text(Notification.EXTRA_TITLE_BIG) }
                    .ifBlank { null }
            val sub = text(Notification.EXTRA_SUB_TEXT).ifBlank { null }
            val fullTitle = listOfNotNull(title, sub).joinToString(" · ").ifEmpty { null }
            return ArchiveInput(
                sbnKey = sbn.key.orEmpty(),
                pkg = pkg,
                postTime = sbn.postTime,
                title = fullTitle,
                body = body,
                ongoing = ongoing,
                category = n.category,
                template = template,
                progressIndeterminate = progressIndeterminate,
                progressMax = progressMax,
                progress = progress,
                groupSummary = groupSummary,
            )
        }
    }
}
