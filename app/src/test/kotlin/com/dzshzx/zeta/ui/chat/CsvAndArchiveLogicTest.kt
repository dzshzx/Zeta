package com.dzshzx.zeta.ui.chat

import com.dzshzx.zeta.core.hub.ArchiveEntry
import com.dzshzx.zeta.core.hub.HubFileOps
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class CsvAndArchiveLogicTest {
    @Test
    fun parsesRfc4180CsvAndTsvWithQuotesAndEscapes() {
        val csv =
            "\uFEFFName,Role,Note\r\nAlice,\"Lead, \"\"Eng\"\"\",\"Line1\nLine2\"\r\nBob,PM\r\n"
        val table = parseDelimitedTable(csv, ',')
        assertEquals(listOf("Name", "Role", "Note"), table.header)
        assertEquals(2, table.rows.size)
        assertEquals(listOf("Alice", "Lead, \"Eng\"", "Line1\nLine2"), table.rows[0])
        assertEquals(listOf("Bob", "PM"), table.rows[1])

        val tsv = "k\tv\nalpha\t10\nbeta\t20\n"
        val tsvTable = parseDelimitedTable(tsv, '\t')
        assertEquals(listOf("k", "v"), tsvTable.header)
        assertEquals(listOf(listOf("alpha", "10"), listOf("beta", "20")), tsvTable.rows)
    }

    @Test
    fun buildsArchiveTreeWithSynthesizedParentDirsAndExpandCollapse() {
        val entries =
            listOf(
                ArchiveEntry(
                    "src/main.go",
                    isDir = false,
                    size = 1200,
                    compressedSize = 400,
                    mtime = 0,
                    kind = "text",
                    mime = "text/plain",
                ),
                ArchiveEntry(
                    "README.md",
                    isDir = false,
                    size = 300,
                    compressedSize = 150,
                    mtime = 0,
                    kind = "markdown",
                    mime = "text/markdown",
                ),
                ArchiveEntry(
                    "docs/arch.svg",
                    isDir = false,
                    size = 500,
                    compressedSize = 200,
                    mtime = 0,
                    kind = "svg",
                    mime = "image/svg+xml",
                ),
            )
        val root = buildArchiveTree(entries)
        val collapsed = visibleArchiveNodes(root, emptySet())
        assertEquals(listOf("docs", "src", "README.md"), collapsed.map { it.name })
        assertTrue(collapsed[0].isDir)
        assertTrue(collapsed[1].isDir)

        val expanded = visibleArchiveNodes(root, setOf("src"))
        assertEquals(listOf("docs", "src", "main.go", "README.md"), expanded.map { it.name })
        assertEquals(1, expanded[2].depth)
    }

    @Test
    fun parsesArchiveListingJsonAndFormatsMediaTimes() {
        val obj = buildJsonObject {
            put("path", "/tmp/bundle.zip")
            put("format", "zip")
            put("total", 2)
            put("truncated", false)
            put(
                "entries",
                buildJsonArray {
                    add(
                        buildJsonObject {
                            put("path", "a/hello.txt")
                            put("dir", false)
                            put("size", 42L)
                            put("compressed_size", 30L)
                            put("mtime", 100L)
                            put("kind", "text")
                            put("mime", "text/plain")
                        },
                    )
                },
            )
        }
        val listing = HubFileOps.parseArchiveListing(obj, "/fallback.zip")
        assertEquals("/tmp/bundle.zip", listing.path)
        assertEquals("zip", listing.format)
        assertEquals(2, listing.total)
        assertEquals(1, listing.entries.size)
        assertEquals("a/hello.txt", listing.entries[0].path)

        assertEquals("00:05", formatMediaTime(5_400L))
        assertEquals("02:05", formatMediaTime(125_000L))
        assertEquals("1:01:01", formatMediaTime(3_661_000L))
    }

    @Test
    fun truncatesCsvAtMaxRowsWithoutAppendingTrailingPartialRow() {
        val text = buildString {
            append("colA,colB\n")
            for (i in 1..20_004) {
                append("r$i,v$i\n")
            }
            append("partial,\"unclosed")
        }
        val table = parseDelimitedTable(text, ',')
        assertEquals(listOf("colA", "colB"), table.header)
        assertEquals(19_999, table.rows.size)
        assertEquals(listOf("r19999", "v19999"), table.rows.last())
    }

    @Test
    fun deduplicatesDuplicateAndConflictingArchivePathsWithoutDuplicateKeys() {
        fun file(path: String, size: Long = 10L) =
            ArchiveEntry(
                path = path,
                isDir = false,
                size = size,
                compressedSize = size / 2,
                mtime = 0L,
                kind = "text",
                mime = "text/plain",
            )

        fun dir(path: String) =
            ArchiveEntry(
                path = path,
                isDir = true,
                size = 0L,
                compressedSize = 0L,
                mtime = 0L,
                kind = "",
                mime = "",
            )

        val entries =
            listOf(
                // 1) 普通文件在前，后续同路径出现隐式目录子项
                file("pkg", 10L),
                file("pkg/mod.go", 200L),
                // 2) 普通文件在前，后续同路径出现显式目录
                file("assets", 15L),
                dir("assets/"),
                // 3) 目录在前，后续出现同路径普通文件（保留目录不被覆盖或重复）
                file("docs/guide.md", 300L),
                file("docs", 50L),
                // 4) 重复普通文件路径（含 ./ 与反斜杠归一化）
                file("src/main.go", 100L),
                file("./src\\main.go", 250L),
            )

        val root = buildArchiveTree(entries)
        val collapsed = visibleArchiveNodes(root, emptySet())
        assertEquals(listOf("assets", "docs", "pkg", "src"), collapsed.map { it.fullPath })
        assertTrue(collapsed.all { it.isDir })

        val expanded = visibleArchiveNodes(root, setOf("assets", "docs", "pkg", "src"))
        assertEquals(
            listOf("assets", "docs", "docs/guide.md", "pkg", "pkg/mod.go", "src", "src/main.go"),
            expanded.map { it.fullPath },
        )
        assertEquals(250L, expanded.last().size)
        assertEquals(expanded.size, expanded.map { it.fullPath }.distinct().size)
        assertEquals(
            expanded.size,
            expanded.map { "${if (it.isDir) "d" else "f"}:${it.fullPath}" }.distinct().size,
        )
    }

    @Test
    fun csvKeepsRaggedRowsAndReportsLimits() {
        val ragged = parseDelimitedTable("h\n1,2,3\n4\n", ',')
        assertEquals(listOf("h", "", ""), ragged.header)
        assertEquals(listOf(listOf("1", "2", "3"), listOf("4")), ragged.rows)
        assertFalse(ragged.rowsTruncated)
        assertEquals(3, csvColumnWidthsDp(ragged).size)

        val long = parseDelimitedTable("h\n" + "1\n".repeat(20_001), ',')
        assertTrue(long.rowsTruncated)
        assertEquals(19_999, long.rows.size)

        assertTrue(parseDelimitedTable(",".repeat(300) + "\n1", ',').tooWide)
    }
}
