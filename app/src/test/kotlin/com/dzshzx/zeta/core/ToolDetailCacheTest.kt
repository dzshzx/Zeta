package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.hub.wire.ChatItemWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.NoticeDetailReplyWire
import com.dzshzx.zeta.core.hub.wire.ToolDetailReplyWire
import kotlinx.serialization.SerializationException
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class ToolDetailCacheTest {
    @Test
    fun defaultMaxBytesIs8MiB() {
        assertEquals(8L * 1024L * 1024L, ToolDetailCache.DEFAULT_MAX_BYTES)
        val cache = ToolDetailCache()
        assertEquals(8L * 1024L * 1024L, cache.maxBytes)
    }

    @Test
    fun fullKeyIsolatesL2PreviewFromL3FullDetail() {
        val cache = ToolDetailCache()
        val l2Key =
            ToolDetailCacheKey(
                langTag = "zh-Hans",
                subagentId = "",
                stepId = "read-1",
                promptId = "",
                resultInDetail = true,
                detailVer = "v1",
                full = false,
            )
        val l3Key = l2Key.copy(full = true)

        val l2Data = ToolDetailData(text = "clipped preview\n…", truncated = true)
        val l3Data =
            ToolDetailData(
                text = "full 2000-line file content",
                truncated = false,
                totalLines = 2000,
                totalBytes = 80_000,
            )

        cache.put(l2Key, l2Data)
        assertEquals(l2Data, cache.get(l2Key))
        assertNull("L3 key must not read L2 cached preview", cache.get(l3Key))

        cache.put(l3Key, l3Data)
        assertEquals(l2Data, cache.get(l2Key))
        assertEquals(l3Data, cache.get(l3Key))
        assertEquals(2, cache.entryCount)
    }

    @Test
    fun lruEvictsLeastRecentlyUsedWhenExceedingByteBudget() {
        val sample = ToolDetailData(text = "x".repeat(100))
        val entryBytes = ToolDetailCache.estimateBytes(sample)
        // Budget fits at most 2 entries, not 3.
        val cache = ToolDetailCache(maxBytes = entryBytes * 2 + 10)

        val k1 = ToolDetailCacheKey("zh-Hans", "", "s1", "", full = false)
        val k2 = ToolDetailCacheKey("zh-Hans", "", "s2", "", full = false)
        val k3 = ToolDetailCacheKey("zh-Hans", "", "s3", "", full = false)

        cache.put(k1, sample.copy(text = "1".repeat(100)))
        cache.put(k2, sample.copy(text = "2".repeat(100)))
        assertEquals(2, cache.entryCount)

        // Touch k1 with get() so k2 becomes LRU; peek() must not promote k2.
        assertNotNull(cache.get(k1))
        assertNotNull(cache.peek(k2))

        cache.put(k3, sample.copy(text = "3".repeat(100)))
        assertEquals(2, cache.entryCount)
        assertTrue(cache.sizeBytes <= cache.maxBytes)
        assertNotNull("k1 was recently accessed and should remain", cache.get(k1))
        assertNull("k2 was LRU and peek must not promote it", cache.get(k2))
        assertNotNull("k3 was newly inserted and should remain", cache.get(k3))

        // touch() promotes k3 so k1 becomes LRU when k4 is inserted.
        cache.touch(k3)
        val k4 = ToolDetailCacheKey("zh-Hans", "", "s4", "", full = false)
        cache.put(k4, sample.copy(text = "4".repeat(100)))
        assertEquals(2, cache.entryCount)
        assertNull("k1 should be evicted after touch(k3)", cache.get(k1))
        assertNotNull("k3 was promoted by touch() and should remain", cache.get(k3))
        assertNotNull("k4 was newly inserted and should remain", cache.get(k4))

        // touch() on missing key is a safe no-op.
        cache.touch(ToolDetailCacheKey("zh-Hans", "", "missing", "", full = false))
        assertEquals(2, cache.entryCount)

        cache.clear()
        assertEquals(0, cache.entryCount)
        assertEquals(0L, cache.sizeBytes)
    }

    @Test
    fun oversizedEntryDoesNotEvictExistingEntriesOrExceedBudget() {
        val small = ToolDetailData(text = "a".repeat(20))
        val smallBytes = ToolDetailCache.estimateBytes(small)
        val cache = ToolDetailCache(maxBytes = smallBytes * 2)
        val k1 = ToolDetailCacheKey("en", "", "s1", "")
        cache.put(k1, small)

        val huge = ToolDetailData(text = "z".repeat(2000))
        val kHuge = ToolDetailCacheKey("en", "", "huge", "", full = true)
        cache.put(kHuge, huge)

        assertNull(cache.get(kHuge))
        assertEquals(small, cache.get(k1))
        assertEquals(smallBytes, cache.sizeBytes)
    }

    @Test
    fun estimateBytesIncludesResultAndFileActivityView() {
        val base = ToolDetailData(text = "head")
        val withResult = base.copy(result = "r".repeat(500))
        val view =
            FileActivityView(
                kind = FileActivityKind.Read,
                readLines = (1..20).map { FileActivityReadLine(it, "line-$it-content") },
                headCount = 6,
                omitted = 11,
            )
        val withView = withResult.copy(fileActivityView = view)
        val baseBytes = ToolDetailCache.estimateBytes(base)
        val withResultBytes = ToolDetailCache.estimateBytes(withResult)
        val withViewBytes = ToolDetailCache.estimateBytes(withView)
        assertTrue(withResultBytes > baseBytes)
        assertEquals(1000L, withResultBytes - baseBytes)
        assertTrue(withViewBytes > withResultBytes)
        assertEquals(view.estimatedBytes(), withViewBytes - withResultBytes)

        val grepView =
            FileActivityView(
                kind = FileActivityKind.Grep,
                grepEntries = listOf(FileActivityGrepEntry("src/A.kt", 10, 2, "match")),
            )
        val globView = FileActivityView(kind = FileActivityKind.Glob, globPaths = listOf("a.kt"))
        val dirView =
            FileActivityView(
                kind = FileActivityKind.ListDirectory,
                dirEntries =
                    listOf(FileActivityDirEntry("dir", isDir = true, raw = "drwxr-xr-x dir")),
            )
        val statView =
            FileActivityView(
                kind = FileActivityKind.Stat,
                statFields = listOf(FileActivityStatField("size", "4096")),
            )
        assertTrue(grepView.estimatedBytes() > 64L)
        assertTrue(globView.estimatedBytes() > 64L)
        assertTrue(dirView.estimatedBytes() > 64L)
        assertTrue(statView.estimatedBytes() > 64L)
    }

    @Test
    fun fileActivityAndCompactionRoundTripThroughChatItemJson() {
        val kinds =
            listOf(
                FileActivity(
                    kind = FileActivityKind.Read,
                    startLine = 10,
                    endLine = 40,
                    totalLines = 200,
                    truncated = true,
                ),
                FileActivity(
                    kind = FileActivityKind.Grep,
                    matchCount = 12,
                    fileCount = 3,
                ),
                FileActivity(
                    kind = FileActivityKind.Glob,
                    fileCount = 8,
                    truncated = true,
                ),
                FileActivity(
                    kind = FileActivityKind.ListDirectory,
                    entryCount = 15,
                ),
                FileActivity(
                    kind = FileActivityKind.Stat,
                    totalLines = 50,
                ),
            )
        val steps = kinds.mapIndexed { idx, fa ->
            ToolStep(
                id = "fa-$idx",
                name = "Tool$idx",
                input = null,
                status = ToolStatus.Success,
                result = null,
                look =
                    ToolLook(
                        icon = if (fa.kind == FileActivityKind.ListDirectory) "folder" else "file",
                        title = "Step $idx",
                        path = "/w/file$idx.kt",
                        fileActivity = fa,
                    ),
            )
        }
        val work = WorkItem("w-fa", steps)
        val decodedWork =
            HubWireJson.decode(ChatItemWire.serializer(), chatItemJson(work), "chat_item")
                .toChatItem() as WorkItem
        assertEquals(kinds, decodedWork.steps.map { (it as ToolStep).look.fileActivity })

        val compaction =
            Compaction(
                trigger = "auto",
                preTokens = 148_200L,
                postTokens = 21_400L,
                postTokensExcludesSystem = true,
                coveredTurns = 14,
                hasSummary = true,
            )
        val okNotice =
            NoticeItem(
                id = "n-compact-ok",
                text = "已自动压缩上下文",
                error = false,
                code = NoticeCode.AUTO_COMPACTED,
                compaction = compaction,
            )
        val decodedNotice =
            HubWireJson.decode(ChatItemWire.serializer(), chatItemJson(okNotice), "chat_item")
                .toChatItem() as NoticeItem
        assertTrue(decodedNotice.isCompaction)
        assertEquals(compaction, decodedNotice.compaction)

        val errNotice =
            NoticeItem(
                id = "n-compact-err",
                text = "压缩失败",
                error = true,
                code = NoticeCode.COMPACTED,
                compaction = compaction,
            )
        assertFalse(
            "failed notice must never be treated as success compaction capsule",
            errNotice.isCompaction,
        )
    }

    @Test
    fun degradedDetailIsNotCached() {
        val cache = ToolDetailCache()
        val key =
            ToolDetailCacheKey(
                langTag = "zh-Hans",
                subagentId = "",
                stepId = "read-degraded",
                promptId = "",
                resultInDetail = true,
                detailVer = "v1",
                full = false,
            )
        cache.put(key, ToolDetailData(text = "{\"path\":\"/secret\"}", degraded = true))
        assertNull("degraded detail must never enter ToolDetailCache", cache.get(key))
        assertEquals(0, cache.entryCount)
        assertEquals(0L, cache.sizeBytes)
    }

    @Test
    fun strictContractCoversToolDetailAndNoticeDetailWire() {
        val toolWire =
            HubWireJson.strictContractJson.decodeFromString(
                ToolDetailReplyWire.serializer(),
                """
                {
                  "text": "preview",
                  "head": "src/A.kt",
                  "result": "ok",
                  "file_activity_view": {
                    "kind": "read",
                    "read_lines": [{"num": 1, "text": "package demo"}],
                    "head_count": 1,
                    "omitted": 9
                  },
                  "diff": {
                    "path": "src/A.kt",
                    "numbered": true,
                    "added": 1,
                    "removed": 0,
                    "line_count": 1,
                    "hunks": [{"lines": [{"kind": "added", "text": "val x = 1", "new": 1}]}]
                  },
                  "truncated": true,
                  "total_lines": 10,
                  "total_bytes": 256,
                  "degraded": false
                }
                """
                    .trimIndent(),
            )
        assertEquals("preview", toolWire.text)
        assertEquals("src/A.kt", toolWire.head)
        assertEquals(
            FileActivityKind.Read,
            toolWire.fileActivityView?.toFileActivityViewOrNull()?.kind,
        )
        assertEquals(1, toolWire.diff?.toFileDiff()?.hunks?.size)
        assertTrue(toolWire.truncated)
        assertEquals(10, toolWire.totalLines)
        assertEquals(256, toolWire.totalBytes)

        val noticeWire =
            HubWireJson.strictContractJson.decodeFromString(
                NoticeDetailReplyWire.serializer(),
                """
                {
                  "summary": "已压缩 14 轮对话",
                  "available": true,
                  "truncated": false,
                  "trigger": "auto",
                  "pre_tokens": 148200,
                  "post_tokens": 21400,
                  "post_tokens_excludes_system": true,
                  "covered_turns": 14
                }
                """
                    .trimIndent(),
            )
        assertEquals("已压缩 14 轮对话", noticeWire.summary)
        assertTrue(noticeWire.available)
        assertEquals(148_200L, noticeWire.preTokens)
        assertEquals(21_400L, noticeWire.postTokens)
        assertTrue(noticeWire.postTokensExcludesSystem)
        assertEquals(14, noticeWire.coveredTurns)

        assertThrows(SerializationException::class.java) {
            HubWireJson.strictContractJson.decodeFromString(
                ToolDetailReplyWire.serializer(),
                """{"text":"ok","drift":true}""",
            )
        }
        assertThrows(SerializationException::class.java) {
            HubWireJson.strictContractJson.decodeFromString(
                NoticeDetailReplyWire.serializer(),
                """{"summary":"ok","available":true,"drift":1}""",
            )
        }
    }
}
