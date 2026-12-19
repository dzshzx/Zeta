package com.dzshzx.zeta.core.notify

import android.app.Notification
import android.content.Context
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.MainHandler
import com.dzshzx.zeta.core.TestDir
import java.io.File
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

@Category(RobolectricTests::class)
@RunWith(RobolectricTestRunner::class)
class NotificationArchiveTest {
    @get:Rule val tempDir = TestDir("notify-archive-")

    private val context: Context
        get() = ApplicationProvider.getApplicationContext()

    private fun sample(
        sbnKey: String = "0|com.example.chat|1|null|10001",
        pkg: String = "com.example.chat",
        postTime: Long = 1_700_000_000_000L,
        title: String? = "张三",
        body: String? = "明早九点开会，验证码 123456（不打码）",
        ongoing: Boolean = false,
        category: String? = Notification.CATEGORY_MESSAGE,
        template: String? = null,
        progressIndeterminate: Boolean = false,
        progressMax: Int = 0,
        progress: Int = 0,
    ) =
        ArchiveInput(
            sbnKey = sbnKey,
            pkg = pkg,
            postTime = postTime,
            title = title,
            body = body,
            ongoing = ongoing,
            category = category,
            template = template,
            progressIndeterminate = progressIndeterminate,
            progressMax = progressMax,
            progress = progress,
        )

    @Test
    fun filtersNoiseWhilePreservingUnredactedBodyAnd128OngoingLru() {
        val filter =
            NotificationArchiveFilter(isSelfPackage = { it == "com.dzshzx.zeta" }, lruCapacity = 2)
        assertEquals("self", filter.shouldDrop(sample(pkg = "com.dzshzx.zeta")))
        assertEquals("empty", filter.shouldDrop(sample(title = "  ", body = "")))
        assertEquals(
            "transport",
            filter.shouldDrop(sample(category = Notification.CATEGORY_TRANSPORT)),
        )
        assertEquals(
            "media_style",
            filter.shouldDrop(sample(template = "android.app.Notification\$MediaStyle")),
        )
        assertEquals(
            "progress",
            filter.shouldDrop(sample(ongoing = true, category = Notification.CATEGORY_PROGRESS)),
        )
        assertEquals(
            "progress",
            filter.shouldDrop(sample(ongoing = true, progressIndeterminate = true)),
        )
        assertEquals(
            "progress",
            filter.shouldDrop(sample(ongoing = true, progressMax = 100, progress = 40)),
        )
        assertNull(
            "完成态进度通知（progress == max）应当保留",
            filter.shouldDrop(
                sample(ongoing = true, progressMax = 100, progress = 100, sbnKey = "k-done"),
            ),
        )

        // 常驻通知内容未变应去重，变更后应再次入库；LRU 容量=2 淘汰旧槽
        assertNull(filter.shouldDrop(sample(ongoing = true, sbnKey = "k1", body = "step 1")))
        assertEquals(
            "unchanged_ongoing",
            filter.shouldDrop(sample(ongoing = true, sbnKey = "k1", body = "step 1")),
        )
        assertNull(filter.shouldDrop(sample(ongoing = true, sbnKey = "k1", body = "step 2")))
        assertNull(filter.shouldDrop(sample(ongoing = true, sbnKey = "k2", body = "b")))
        assertNull(filter.shouldDrop(sample(ongoing = true, sbnKey = "k3", body = "c")))
        assertNull(
            "k1 被 LRU 淘汰后再次出现可重新记录",
            filter.shouldDrop(sample(ongoing = true, sbnKey = "k1", body = "step 2")),
        )
    }

    @Test
    fun persistsUnredactedNotificationsDeduplicatesAndResumesByWatermark() {
        val dbFile = File(tempDir.file, "notifications.db")
        val archive = NotificationArchive(context, dbFile = dbFile)
        try {
            val seq1 = archive.recordSync(sample(postTime = 1_700_000_001_000L, body = "完整明文正文A"))
            val dup = archive.recordSync(sample(postTime = 1_700_000_001_000L, body = "完整明文正文A"))
            val seq2 = archive.recordSync(sample(postTime = 1_700_000_002_000L, body = "完整明文正文B"))
            assertNotNull(seq1)
            assertNull("同 dedup_key 重复写入必须忽略", dup)
            assertNotNull(seq2)
            assertTrue(seq2!! > seq1!!)

            val rows = archive.query()
            assertEquals(2, rows.size)
            assertEquals("完整明文正文B", rows[0].body)
            assertEquals("完整明文正文A", rows[1].body)

            assertTrue(archive.hasPending("host-1"))
            val batch1 = archive.pendingBatch("host-1")
            assertEquals(listOf(seq1, seq2), batch1.map { it.seq })

            archive.ackWatermark("host-1", seq1)
            assertEquals(seq1, archive.lastAckedSeq("host-1"))
            assertEquals(listOf(seq2), archive.pendingBatch("host-1").map { it.seq })

            // 水位单调不回退
            archive.ackWatermark("host-1", 0L)
            assertEquals(seq1, archive.lastAckedSeq("host-1"))
            archive.ackWatermark("host-1", seq2)
            assertFalse(archive.hasPending("host-1"))
            // 另一台主机水位独立
            assertTrue(archive.hasPending("host-2"))
        } finally {
            archive.close()
        }
    }

    @Test
    fun syncControllerZeroCallsWhenNoBacklogAndResumesOnProviderReady() {
        val dbFile = File(tempDir.file, "sync.db")
        val archive = NotificationArchive(context, dbFile = dbFile)
        val sent = ArrayList<JsonObject>()
        var failNext = false
        val sync =
            NotificationSyncController(
                archive = archive,
                deviceName = { "Xiaomi 17" },
                deviceId = { "abcdef012345" },
                sendBatch = { _, params ->
                    if (failNext) return@NotificationSyncController null
                    sent += params
                    val items = params["items"] as JsonArray
                    val maxSeq = items.maxOf { it.jsonObject["seq"]!!.jsonPrimitive.long }
                    buildJsonObject {
                        put("acked_max_seq", maxSeq)
                        put("accepted", items.size)
                        put("deduped", 0)
                    }
                },
                main = MainHandler(),
                runAsync = { it() },
                debounceMs = 0L,
            )
        try {
            sync.attach()
            // 无积压时建连不发任何 RPC
            sync.onProviderReady("devbox")
            assertTrue("无积压时不得发送同步 RPC", sent.isEmpty())

            // 先记一条通知但模拟失败（水位不前移），再重连补传成功
            failNext = true
            val seq1 = archive.recordSync(sample(postTime = 1_700_000_010_000L, body = "离线通知1"))!!
            sync.syncBackend("devbox")
            assertEquals(0L, archive.lastAckedSeq("devbox"))

            failNext = false
            sync.onProviderReady("devbox")
            assertEquals(1, sent.size)
            assertEquals(seq1, archive.lastAckedSeq("devbox"))
            assertFalse(archive.hasPending("devbox"))
            assertEquals(archive.archiveId(), sent[0]["archive_id"]!!.jsonPrimitive.content)

            // 断连后清空就绪主机：新通知不触发防抖同步
            sync.onDisconnected()
            val seq2 = archive.recordSync(sample(postTime = 1_700_000_020_000L, body = "离线通知2"))!!
            sync.onNotificationArchived()
            assertEquals(1, sent.size)
            assertEquals(seq1, archive.lastAckedSeq("devbox"))
            assertTrue(seq2 > seq1)
        } finally {
            sync.close()
            archive.close()
        }
    }

    @Test
    fun dropReasonIsReadOnlyAndArchiveIdPersistsAcrossReopenAndSyncClampsAck() {
        val filter = NotificationArchiveFilter(isSelfPackage = { false }, lruCapacity = 2)
        val ongoing = sample(ongoing = true, sbnKey = "k-rw", body = "step 1")
        assertNull(filter.dropReason(ongoing))
        assertNull("仅 dropReason 不得提前写入 LRU", filter.dropReason(ongoing))
        filter.markRecorded(ongoing)
        assertEquals("unchanged_ongoing", filter.dropReason(ongoing))

        val dbFile = File(tempDir.file, "meta.db")
        val firstId: String
        val first = NotificationArchive(context, dbFile = dbFile)
        try {
            firstId = first.archiveId()
            assertTrue(firstId.isNotBlank())
            val seq1 = first.recordSync(sample(postTime = 1_700_000_100_000L, body = "第一条"))!!
            val sync =
                NotificationSyncController(
                    archive = first,
                    deviceName = { "Xiaomi 17" },
                    deviceId = { "abcdef012345" },
                    sendBatch = { _, _ ->
                        buildJsonObject {
                            put("acked_max_seq", seq1 + 999L)
                            put("accepted", 1)
                            put("deduped", 0)
                        }
                    },
                    main = MainHandler(),
                    runAsync = { it() },
                    debounceMs = 0L,
                )
            sync.syncBackend("devbox")
            assertEquals("水位必须钳位到本批最后一条 seq", seq1, first.lastAckedSeq("devbox"))
            sync.close()
        } finally {
            first.close()
        }

        val reopened = NotificationArchive(context, dbFile = dbFile)
        try {
            assertEquals("重开同库必须保留 archive_id", firstId, reopened.archiveId())
        } finally {
            reopened.close()
        }
    }
}
