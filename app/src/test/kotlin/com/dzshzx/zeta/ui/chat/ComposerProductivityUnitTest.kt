package com.dzshzx.zeta.ui.chat

import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.text.TextRange
import com.dzshzx.zeta.core.AnswerItem
import com.dzshzx.zeta.core.UserItem
import com.dzshzx.zeta.core.hub.HubFileOps
import com.dzshzx.zeta.core.hub.RemoteFileEntry
import com.dzshzx.zeta.core.hub.RemoteFileListing
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** T-07 纯单测：`@file` 触发/模糊排序/深度与缓存裁剪、`files.ls` 解析及硬件键盘快捷键状态机。 */
class ComposerProductivityUnitTest {
    @Test
    fun parseMentionTriggerMatchesStartAndAfterWhitespaceOnly() {
        assertEquals(
            FileMentionTrigger(atIndex = 0, caretIndex = 1, query = ""),
            parseMentionTrigger("@", TextRange(1)),
        )
        assertEquals(
            FileMentionTrigger(atIndex = 0, caretIndex = 5, query = "comp"),
            parseMentionTrigger("@comp", TextRange(5)),
        )
        assertEquals(
            FileMentionTrigger(atIndex = 6, caretIndex = 14, query = "src/App"),
            parseMentionTrigger("check @src/App now", TextRange(14)),
        )
        assertEquals(
            FileMentionTrigger(atIndex = 6, caretIndex = 10, query = "foo"),
            parseMentionTrigger("line1\n@foo", TextRange(10)),
        )

        // 邮箱、空白隔开或非折叠选区不触发
        assertNull(parseMentionTrigger("user@example.com", TextRange(16)))
        assertNull(parseMentionTrigger("@comp ", TextRange(6)))
        assertNull(parseMentionTrigger("@comp", TextRange(1, 5)))
        assertNull(parseMentionTrigger("plain text", TextRange(5)))
    }

    @Test
    fun applyFileMentionReplacesTriggerRangeAndAvoidsDoubleSpace() {
        val t1 = parseMentionTrigger("fix @comp now", TextRange(9))!!
        assertEquals(
            "fix @ui/chat/Composer.kt now" to 25,
            applyFileMention("fix @comp now", t1, "ui/chat/Composer.kt"),
        )

        val t2 = parseMentionTrigger("fix @comp", TextRange(9))!!
        assertEquals(
            "fix @ui/chat/Composer.kt " to 25,
            applyFileMention("fix @comp", t2, "ui/chat/Composer.kt"),
        )
    }

    @Test
    fun rankMentionEntriesStrictlyPrefersBasenamePrefixOverSegmentBoundaryOverFullPath() {
        val entries =
            listOf(
                MentionFileEntry("src/c_o_m_p/misc.kt", "misc.kt"),
                MentionFileEntry("src/components/index.ts", "index.ts"),
                MentionFileEntry("ui/chat/MyComposer.kt", "MyComposer.kt"),
                MentionFileEntry("ui/chat/Composer.kt", "Composer.kt"),
            )
        val ranked = rankMentionEntries("comp", entries).map { it.relativePath }
        assertEquals("ui/chat/Composer.kt", ranked[0])
        assertTrue(
            "basename 子序列/边界应排在全路径散落匹配前: $ranked",
            ranked.indexOf("ui/chat/MyComposer.kt") < ranked.indexOf("src/c_o_m_p/misc.kt"),
        )
        assertTrue(
            "目录段边界命中应高于散落字符匹配: $ranked",
            ranked.indexOf("src/components/index.ts") < ranked.indexOf("src/c_o_m_p/misc.kt"),
        )
    }

    @Test
    fun rankMentionEntriesCapsAtTwentyResults() {
        val many = (1..60).map { MentionFileEntry("dir/file_$it.kt", "file_$it.kt") }
        assertEquals(20, rankMentionEntries("file", many).size)
        assertEquals(20, rankMentionEntries("", many).size)
    }

    @Test
    fun crawlRemoteMentionFilesHonorsDepthIgnoreListAndCap() = runBlocking {
        val tree =
            mapOf(
                "/repo" to
                    listOf(
                        RemoteFileEntry(".git", isDir = true),
                        RemoteFileEntry("node_modules", isDir = true),
                        RemoteFileEntry("build", isDir = true),
                        RemoteFileEntry(".gradle", isDir = true),
                        RemoteFileEntry("src", isDir = true),
                        RemoteFileEntry("README.md", isDir = false),
                    ),
                "/repo/src" to
                    listOf(
                        RemoteFileEntry("ui", isDir = true),
                        RemoteFileEntry("Main.kt", isDir = false),
                    ),
                "/repo/src/ui" to
                    listOf(
                        RemoteFileEntry("deep", isDir = true),
                        RemoteFileEntry("Composer.kt", isDir = false),
                    ),
                "/repo/src/ui/deep" to listOf(RemoteFileEntry("TooDeep.kt", isDir = false)),
            )
        val visited = mutableListOf<String>()
        val entries =
            crawlRemoteMentionFiles(
                backend = "/repo-backend",
                cwd = "/repo",
                fetch = { _, path ->
                    visited += path
                    val list = tree[path].orEmpty()
                    Result.success(
                        RemoteFileListing(path, list.size, truncated = false, entries = list),
                    )
                },
            )
        val paths = entries.map { it.relativePath }
        assertTrue("README.md" in paths)
        assertTrue("src/Main.kt" in paths)
        assertTrue("src/ui/Composer.kt" in paths)
        assertFalse(
            "忽略目录不得遍历",
            visited.any {
                it.contains(".git") ||
                    it.contains("node_modules") ||
                    it.contains("build") ||
                    it.contains(".gradle")
            },
        )
        assertFalse("超过 depth=2 的子目录不得展开", "src/ui/deep/TooDeep.kt" in paths)

        // 500 条上限验证
        val huge = (1..700).map { RemoteFileEntry("f$it.kt", isDir = false) }
        val capped =
            crawlRemoteMentionFiles(
                backend = "b",
                cwd = "/huge",
                fetch = { _, path ->
                    Result.success(
                        RemoteFileListing(path, huge.size, truncated = false, entries = huge),
                    )
                },
            )
        assertEquals(MAX_MENTION_ENTRIES, capped.size)
    }

    @Test
    fun fileMentionCacheExpiresAfterThirtySecondsPerBackendAndCwd() {
        var now = 1_000L
        val cache = FileMentionCache(clockMs = { now }, ttlMs = MENTION_CACHE_TTL_MS)
        val listA = listOf(MentionFileEntry("a.kt", "a.kt"))
        cache.put("local", "/repoA", listA)

        assertEquals(listA, cache.get("local", "/repoA"))
        assertNull(cache.get("local", "/repoB"))
        assertNull(cache.get("remote", "/repoA"))

        now += 29_999L
        assertEquals(listA, cache.get("local", "/repoA"))
        now += 1L
        assertNull("超过 30 秒后缓存必须失效", cache.get("local", "/repoA"))
    }

    @Test
    fun crawlRemoteMentionFilesStopsImmediatelyWhenCancelled() = runBlocking {
        val visited = mutableListOf<String>()
        var cancelled = false
        val job = launch {
            try {
                crawlRemoteMentionFiles(
                    backend = "local",
                    cwd = "/repo",
                    fetch = { _, path ->
                        visited += path
                        if (path == "/repo") {
                            Result.success(
                                RemoteFileListing(
                                    path = path,
                                    total = 2,
                                    truncated = false,
                                    entries =
                                        listOf(
                                            RemoteFileEntry("a", isDir = true),
                                            RemoteFileEntry("b", isDir = true),
                                        ),
                                ),
                            )
                        } else {
                            // 在第一层子目录即取消协程，后续子目录 /repo/b 不得再被抓取
                            throw CancellationException("cancelled mid-crawl")
                        }
                    },
                )
            } catch (_: CancellationException) {
                cancelled = true
            }
        }
        job.join()
        assertTrue(cancelled)
        assertEquals(listOf("/repo", "/repo/a"), visited)
    }

    @Test
    fun fileMentionCacheDeduplicatesConcurrentInFlightFetchesAndAppliesEmptyCooldown() =
        runBlocking {
            var now = 10_000L
            val cache =
                FileMentionCache(
                    clockMs = { now },
                    ttlMs = MENTION_CACHE_TTL_MS,
                    emptyCooldownMs = MENTION_EMPTY_COOLDOWN_MS,
                    dispatcher = Dispatchers.Default,
                )
            val fetchCount = AtomicInteger(0)
            val started = CompletableDeferred<Unit>()
            val release = CompletableDeferred<Unit>()
            val expected = listOf(MentionFileEntry("ui/chat/Composer.kt", "Composer.kt"))

            // 模拟连续快速敲键 `@Composer`（9 次并发/取消前 8 个等待者）：远程爬取只执行 1 次
            val earlyWaiters =
                (1..8).map {
                    async {
                        cache.getOrFetch("local", "/repo") {
                            fetchCount.incrementAndGet()
                            started.complete(Unit)
                            release.await()
                            expected
                        }
                    }
                }
            started.await()
            val finalWaiter = async {
                cache.getOrFetch("local", "/repo") {
                    fetchCount.incrementAndGet()
                    expected
                }
            }
            earlyWaiters.forEach { it.cancelAndJoin() }
            release.complete(Unit)
            assertEquals(expected, finalWaiter.await())
            assertEquals("9 次并发敲键必须单飞合并为 1 次抓取", 1, fetchCount.get())

            // 空目录/抓取失败写入短冷却（5s），冷却期内不再重复刷屏
            val emptyCount = AtomicInteger(0)
            assertEquals(
                emptyList<MentionFileEntry>(),
                cache.getOrFetch("local", "/empty") {
                    emptyCount.incrementAndGet()
                    emptyList()
                },
            )
            assertEquals(
                emptyList<MentionFileEntry>(),
                cache.getOrFetch("local", "/empty") {
                    emptyCount.incrementAndGet()
                    emptyList()
                },
            )
            assertEquals("空目录冷却期内不得重复抓取", 1, emptyCount.get())
            now += MENTION_EMPTY_COOLDOWN_MS
            cache.getOrFetch("local", "/empty") {
                emptyCount.incrementAndGet()
                emptyList()
            }
            assertEquals("超过冷却期后允许重试", 2, emptyCount.get())
            cache.clear()
        }

    @Test
    fun canDispatchChatShortcutBlocksWhenOverlayOrFullScreenOpen() {
        assertTrue(
            canDispatchChatShortcut(
                pagesOpen = false,
                paneOpen = false,
                hasOverlay = false,
                fullScreenEditorOpen = false,
            ),
        )
        assertFalse(
            canDispatchChatShortcut(
                pagesOpen = true,
                paneOpen = false,
                hasOverlay = false,
                fullScreenEditorOpen = false,
            ),
        )
        assertFalse(
            canDispatchChatShortcut(
                pagesOpen = false,
                paneOpen = true,
                hasOverlay = false,
                fullScreenEditorOpen = false,
            ),
        )
        assertFalse(
            canDispatchChatShortcut(
                pagesOpen = false,
                paneOpen = false,
                hasOverlay = true,
                fullScreenEditorOpen = false,
            ),
        )
        assertFalse(
            canDispatchChatShortcut(
                pagesOpen = false,
                paneOpen = false,
                hasOverlay = false,
                fullScreenEditorOpen = true,
            ),
        )
    }

    @Test
    fun hubFileOpsParsesFilesLsJsonPayload() {
        val raw =
            Json.parseToJsonElement(
                    """
                    {
                      "path": "/home/box/repo",
                      "total": 2,
                      "truncated": false,
                      "entries": [
                        {"name": "src", "dir": true, "kind": "dir", "size": 0, "mtime": 1700000000},
                        {"name": "build.gradle.kts", "dir": false, "kind": "file", "size": 1024, "mtime": 1700000010}
                      ]
                    }
                    """
                        .trimIndent(),
                )
                .jsonObject
        val listing = HubFileOps.parseDirListing(raw, fallbackPath = "/fallback")
        assertEquals("/home/box/repo", listing.path)
        assertEquals(2, listing.total)
        assertFalse(listing.truncated)
        assertEquals(2, listing.entries.size)
        assertTrue(listing.entries[0].isDir)
        assertEquals("build.gradle.kts", listing.entries[1].name)
        assertEquals(1024L, listing.entries[1].size)
    }

    @Test
    fun keyboardShortcutsResolveAllBindingsAndIgnoreKeyUpOrUnmodifiedEnter() {
        assertEquals(
            ChatShortcutAction.Send,
            resolveChatShortcut(Key.Enter, KeyEventType.KeyDown, true, false, false, false),
        )
        assertEquals(
            ChatShortcutAction.Send,
            resolveChatShortcut(Key.NumPadEnter, KeyEventType.KeyDown, false, true, false, false),
        )
        assertNull(
            "普通 Enter 留给输入框换行",
            resolveChatShortcut(Key.Enter, KeyEventType.KeyDown, false, false, false, false),
        )
        assertNull(
            "KeyUp 不重复触发",
            resolveChatShortcut(Key.Enter, KeyEventType.KeyUp, true, false, false, false),
        )
        assertEquals(
            ChatShortcutAction.OpenSessionSearch,
            resolveChatShortcut(Key.K, KeyEventType.KeyDown, true, false, false, false),
        )
        assertEquals(
            ChatShortcutAction.OpenSessionSearch,
            resolveChatShortcut(Key.K, KeyEventType.KeyDown, false, true, false, false),
        )
        assertEquals(
            ChatShortcutAction.NewChat,
            resolveChatShortcut(Key.N, KeyEventType.KeyDown, true, false, false, false),
        )
        assertEquals(
            ChatShortcutAction.OpenFind,
            resolveChatShortcut(Key.F, KeyEventType.KeyDown, false, true, false, false),
        )
        assertEquals(
            ChatShortcutAction.Escape,
            resolveChatShortcut(Key.Escape, KeyEventType.KeyDown, false, false, false, false),
        )
        assertEquals(
            ChatShortcutAction.PrevUserTurn,
            resolveChatShortcut(Key.DirectionUp, KeyEventType.KeyDown, false, false, true, false),
        )
        assertEquals(
            ChatShortcutAction.NextUserTurn,
            resolveChatShortcut(Key.DirectionDown, KeyEventType.KeyDown, false, false, true, false),
        )
    }

    @Test
    fun escapeActionFollowsStrictPriorityOrder() {
        assertEquals(
            EscapeAction.DismissFullScreenEditor,
            resolveEscapeAction(
                fullScreenEditorOpen = true,
                hasOverlay = true,
                findOpen = true,
                paneOpen = true,
                streaming = true,
            ),
        )
        assertEquals(
            EscapeAction.DismissOverlay,
            resolveEscapeAction(
                hasOverlay = true,
                findOpen = true,
                paneOpen = true,
                streaming = true,
            ),
        )
        assertEquals(
            EscapeAction.CloseFind,
            resolveEscapeAction(findOpen = true, paneOpen = true, streaming = true),
        )
        assertEquals(
            EscapeAction.ClosePane,
            resolveEscapeAction(paneOpen = true, streaming = true),
        )
        assertEquals(EscapeAction.StopStreaming, resolveEscapeAction(streaming = true))
        assertEquals(EscapeAction.None, resolveEscapeAction())
    }

    @Test
    fun adjacentUserTurnIndexNavigatesBetweenUserMessages() {
        val items =
            listOf(
                UserItem(id = "u1", text = "first"),
                AnswerItem(id = "a1", text = "reply 1", streaming = false),
                UserItem(id = "u2", text = "second"),
                AnswerItem(id = "a2", text = "reply 2", streaming = false),
                UserItem(id = "u3", text = "third"),
            )
        // leading = 0: user turns at 0, 2, 4
        assertEquals(
            2,
            resolveAdjacentUserTurnIndex(items, firstVisibleItemIndex = 4, leading = 0, delta = -1),
        )
        assertEquals(
            0,
            resolveAdjacentUserTurnIndex(items, firstVisibleItemIndex = 2, leading = 0, delta = -1),
        )
        assertNull(
            resolveAdjacentUserTurnIndex(items, firstVisibleItemIndex = 0, leading = 0, delta = -1),
        )
        assertEquals(
            2,
            resolveAdjacentUserTurnIndex(items, firstVisibleItemIndex = 0, leading = 0, delta = 1),
        )
        assertEquals(
            4,
            resolveAdjacentUserTurnIndex(items, firstVisibleItemIndex = 3, leading = 0, delta = 1),
        )
        assertNull(
            resolveAdjacentUserTurnIndex(items, firstVisibleItemIndex = 4, leading = 0, delta = 1),
        )

        // leading = 1: user turns at 1, 3, 5
        assertNotNull(
            resolveAdjacentUserTurnIndex(items, firstVisibleItemIndex = 0, leading = 1, delta = 1),
        )
        assertEquals(
            1,
            resolveAdjacentUserTurnIndex(items, firstVisibleItemIndex = 0, leading = 1, delta = 1),
        )
        assertEquals(
            3,
            resolveAdjacentUserTurnIndex(items, firstVisibleItemIndex = 5, leading = 1, delta = -1),
        )
    }
}
