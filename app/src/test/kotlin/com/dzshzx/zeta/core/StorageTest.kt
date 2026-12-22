package com.dzshzx.zeta.core

import java.io.File
import java.nio.file.Files
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test

class StorageTest {
    @get:Rule val rootRule = TestDir("zeta-cache")
    @get:Rule val outsideRule = TestDir("zeta-cache-outside")
    private val root: File
        get() = rootRule.file

    private val outside: File
        get() = outsideRule.file

    @Before
    fun setUp() {
        File(outside, "keep.txt").writeText("keep")
    }

    private fun json(text: String): JsonObject = Json.parseToJsonElement(text).jsonObject

    @Test
    fun groupsAndKindsFollowAgyFirstCutover() {
        assertEquals(
            listOf(StorageGroup.Zeta, StorageGroup.Agy, StorageGroup.Codex),
            StorageGroup.entries,
        )
        assertEquals(
            listOf(StorageKind.AgyCache, StorageKind.AgyOrphan, StorageKind.AgyLogs),
            StorageKind.entries.filter { it.group == StorageGroup.Agy },
        )
        assertEquals(
            listOf(StorageKind.CodexLogs),
            StorageKind.entries.filter { it.group == StorageGroup.Codex },
        )
        assertEquals(StorageKind.AgyCache, StorageKind.of("agy-cache"))
        assertEquals(StorageKind.AgyOrphan, StorageKind.of("agy-orphan"))
        assertEquals(StorageKind.AgyLogs, StorageKind.of("agy-logs"))
        assertEquals(StorageKind.CodexLogs, StorageKind.of("codex-logs"))
        assertNull(StorageKind.of("claude-residue"))
        assertNull(StorageKind.of("claude-debug"))
    }

    @Test
    fun parsesTheScanResult() {
        val result =
            json(
                """
                {"kinds":[
                  {"key":"agy-cache","bytes":9000,"files":3,"freeable":8000,"items":2,"busy":null,"parts":[{"name":"cache","bytes":5000,"items":1},{"name":"scratch","bytes":3000,"items":1}]},
                  {"key":"agy-orphan","bytes":6000,"files":4,"freeable":4000,"items":2,"busy":null,"parts":[{"name":"conversations","bytes":2500,"items":1},{"name":"brain","bytes":1500,"items":1}]},
                  {"key":"agy-logs","bytes":1200,"files":2,"freeable":1200,"items":2,"busy":"agy","parts":[]},
                  {"key":"codex-logs","bytes":0,"files":0,"freeable":0,"items":0,"busy":null,"parts":[],"error":true}],
                 "projects":[
                  {"dir":"__codex__","bytes":100,"files":2,"sessions":1,"cwd":"Codex"},
                  {"dir":"__agy__","bytes":1000,"files":9,"sessions":4,"cwd":"Antigravity"}]}
                """,
            )
        val report = Storage.parseReport(result)
        val cache = report.remote.getValue("agy-cache")
        assertEquals(8000, cache.freeable)
        assertEquals(listOf("cache", "scratch"), cache.parts.map { it.name })
        val orphan = report.remote.getValue("agy-orphan")
        assertEquals(4000, orphan.freeable)
        assertEquals(listOf("conversations", "brain"), orphan.parts.map { it.name })
        assertEquals("agy", report.remote.getValue("agy-logs").busy)
        assertTrue(report.remote.getValue("codex-logs").failed)
        assertEquals(
            listOf(ProjectUsage.AGY_DIR, ProjectUsage.CODEX_DIR),
            report.projects.map { it.dir },
        )
        assertEquals(1100, report.projectBytes)
        val agy = report.projects[0]
        assertEquals(StorageGroup.Agy, agy.group)
        assertEquals(Harnesses.title(Harnesses.AGY), agy.label)
        assertEquals("~/.gemini/antigravity-cli", agy.subtitlePath)
        val codex = report.projects[1]
        assertEquals(StorageGroup.Codex, codex.group)
        assertEquals(Harnesses.title(Harnesses.CODEX), codex.label)
        assertEquals("~/.codex", codex.subtitlePath)
        val agyNoCwd = ProjectUsage(ProjectUsage.AGY_DIR, "", 50, 1)
        assertEquals(Harnesses.title(Harnesses.AGY), agyNoCwd.label)
        assertEquals("~/.gemini/antigravity-cli", agyNoCwd.subtitlePath)
        val codexNoCwd = ProjectUsage(ProjectUsage.CODEX_DIR, "", 50, 1)
        assertEquals(Harnesses.title(Harnesses.CODEX), codexNoCwd.label)
        assertEquals("~/.codex", codexNoCwd.subtitlePath)
        val fallback =
            ProjectUsage(
                "-tmp-unknown-5000--workspace-demo-fddb288d-ee63-439a-904b-692d6c77e5e3-scratchpad",
                "",
                7000,
                0,
            )
        assertNull(fallback.group)
        assertEquals("-tmp-unknown-500…e5e3-scratchpad", fallback.label)
        assertEquals(fallback.label, fallback.subtitlePath)
        assertTrue(Storage.parseReport(json("{}")).remote.isEmpty())
    }

    @Test
    fun parsesSessionsBiggestFirst() {
        val result =
            json(
                """
                {"sessions":[
                  {"id":"a","file":"/p/a/transcript.jsonl","bytes":10,"updated":2,"live":false},
                  {"id":"b","file":"/p/b/transcript.jsonl","bytes":30,"updated":1,"live":true}],
                 "rest":96800}
                """,
            )
        val (sessions, rest) = Storage.parseSessions(result)
        assertEquals(listOf("b", "a"), sessions.map { it.id })
        assertTrue(sessions.first().live)
        assertEquals(96800, rest)
    }

    @Test
    fun parsesCleanOutcome() {
        val outcome =
            Storage.parseCleaned(
                json("""{"key":"tmp","freed":4096,"removed":2,"failed":1,"busy":null}"""),
            )
        assertEquals(CleanOutcome(4096, 2, 1, null), outcome)
        assertEquals("npm", Storage.parseCleaned(json("""{"key":"npm","busy":"npm"}""")).busy)
    }

    @Test
    fun keepArgumentsOnlyPassSessionIds() {
        assertEquals(
            listOf("aaaaaaaa-1111-4222-8333-444444444444"),
            Storage.keepArguments(
                listOf(
                    "aaaaaaaa-1111-4222-8333-444444444444",
                    "../x",
                    "\$(id)",
                    "aaaaaaaa-1111-4222-8333-444444444444",
                    "",
                ),
            ),
        )
    }

    @Test
    fun formatsSizesLikeSystemSettings() {
        assertEquals("0 B", formatBytes(0))
        assertEquals("999 B", formatBytes(999))
        assertEquals("1 KB", formatBytes(1000))
        assertEquals("1.5 KB", formatBytes(1500))
        assertEquals("12.3 MB", formatBytes(12_340_000))
        assertEquals("100 MB", formatBytes(100_000_000))
        assertEquals("1 MB", formatBytes(999_600))
        assertEquals("9.65 GB", formatBytes(9_654_209_000))
    }

    @Test
    fun partNameKeepsDirectoryNamesVerbatim() {
        assertEquals("其他", Storage.partName("other"))
        for (dir in
            listOf(
                "cache",
                "scratch",
                "crashes",
                "conversations",
                "annotations",
                "presence",
                "brain",
                "claude",
                "projects",
            )) {
            assertEquals(dir, Storage.partName(dir))
        }
    }

    @Test
    fun confirmSaysWhatHowMuchAndWhatStays() {
        val cacheUsage =
            StorageUsage(
                9000,
                8000,
                2,
                listOf(StoragePart("cache", 5000, 1), StoragePart("scratch", 3000, 1)),
            )
        val cacheText = Storage.confirmMessage(StorageKind.AgyCache, cacheUsage)
        assertTrue(cacheText.startsWith("删除："))
        assertTrue(cacheText.contains("预计可释放约 8 KB（2 项）"))
        assertTrue(cacheText.contains("其中："))
        assertTrue(cacheText.contains("cache 5 KB"))
        assertTrue(cacheText.contains("scratch 3 KB"))
        assertTrue(cacheText.contains("\n保留："))

        val singleCache =
            Storage.confirmMessage(
                StorageKind.AgyCache,
                StorageUsage(4000, 4000, 1, listOf(StoragePart("crashes", 4000, 1))),
            )
        assertTrue(singleCache.contains("其中：crashes 4 KB"))

        val singleOrphan =
            Storage.confirmMessage(
                StorageKind.AgyOrphan,
                StorageUsage(3000, 3000, 1, listOf(StoragePart("brain", 3000, 1))),
            )
        assertTrue(singleOrphan.contains("其中：brain 3 KB"))

        val singleLog =
            Storage.confirmMessage(
                StorageKind.AgyLogs,
                StorageUsage(2000, 2000, 1, listOf(StoragePart("log", 2000, 1))),
            )
        assertFalse(singleLog.contains("其中："))

        val multiLog =
            Storage.confirmMessage(
                StorageKind.CodexLogs,
                StorageUsage(
                    5000,
                    5000,
                    2,
                    listOf(StoragePart("log", 3000, 1), StoragePart("other", 2000, 1)),
                ),
            )
        assertTrue(multiLog.contains("log 3 KB"))
        assertTrue(multiLog.contains("其他 2 KB"))

        for (kind in StorageKind.entries) assertTrue(
            kind.name,
            Storage.confirmMessage(kind, StorageUsage(1, 1, 1)).contains("\n保留："),
        )
    }

    @Test
    fun summariesAndOutcomes() {
        assertEquals("正在读取…", Storage.summary(StorageKind.AgyCache, null))
        assertEquals(
            "agy 正在运行，请稍后清理",
            Storage.summary(StorageKind.AgyCache, StorageUsage(1, 1, 1, busy = "agy")),
        )
        assertEquals("无可清理内容", Storage.summary(StorageKind.AgyOrphan, StorageUsage(5)))
        assertEquals(
            "可清理 2 KB（3 项）",
            Storage.summary(StorageKind.AgyLogs, StorageUsage(5000, 2000, 3)),
        )
        assertEquals(
            "已释放 2 KB",
            Storage.outcomeText(StorageKind.CodexLogs, CleanOutcome(2000, 3)),
        )
        assertTrue(
            Storage.outcomeText(StorageKind.AgyOrphan, CleanOutcome(2000, 3, failed = 1))
                .contains("1 项未删除"),
        )
        assertEquals(
            "agy 正在运行，本次跳过清理${StorageKind.AgyCache.title}",
            Storage.outcomeText(StorageKind.AgyCache, CleanOutcome(0, 0, busy = "agy")),
        )
    }

    private fun aged(file: File, ago: Long = 60 * 60 * 1000L): File {
        file.walkBottomUp().forEach { it.setLastModified(System.currentTimeMillis() - ago) }
        return file
    }

    @Test
    fun androidCacheDeletesOldEntriesWithoutFollowingLinks() {
        File(root, "shots").mkdirs()
        File(root, "shots/a.png").writeBytes(ByteArray(3000))
        Files.createSymbolicLink(File(root, "shots/escape").toPath(), outside.toPath())
        aged(File(root, "shots"))
        aged(File(root, "old.bin").apply { writeBytes(ByteArray(2000)) })
        File(root, "fresh.bin").writeBytes(ByteArray(1000))
        Files.createSymbolicLink(File(root, "link").toPath(), outside.toPath())
        aged(
            File(root, AndroidCache.WEBVIEW).apply {
                mkdirs()
                File(this, "data").writeBytes(ByteArray(500))
            },
        )

        val (total, freeable) = AndroidCache.scan(root)
        assertEquals(6500, total)
        assertEquals(5000, freeable)
        assertEquals(5000, AndroidCache.clean(root))
        assertFalse(File(root, "shots").exists())
        assertFalse(File(root, "old.bin").exists())
        assertTrue(File(root, "fresh.bin").exists())
        assertTrue(Files.isSymbolicLink(File(root, "link").toPath()))
        assertTrue(File(root, "${AndroidCache.WEBVIEW}/data").exists())
        assertTrue(File(outside, "keep.txt").exists())
    }

    @Test
    fun androidCacheRootThatIsALinkIsLeftAlone() {
        val linked = File(root, "linked-cache")
        Files.createSymbolicLink(linked.toPath(), outside.toPath())
        aged(File(outside, "keep.txt"))
        assertEquals(0, AndroidCache.clean(linked))
        assertTrue(File(outside, "keep.txt").exists())
    }
}
