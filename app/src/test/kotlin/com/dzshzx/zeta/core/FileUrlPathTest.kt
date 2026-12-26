package com.dzshzx.zeta.core

import com.dzshzx.zeta.ui.markdown.conversationLinkId
import com.dzshzx.zeta.ui.markdown.safeLinkUrl
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class FileUrlPathTest {
    @Test
    fun parsesFileUrls() {
        assertEquals("/home/u/proj/main.go", fileUrlPath("file:///home/u/proj/main.go"))
        assertEquals("/home/u/proj/main.go", fileUrlPath("file:///home/u/proj/main.go#L10-L20"))
        assertEquals("/home/u/notes.md", fileUrlPath("file:///home/u/notes.md?foo=1#sec"))
        assertEquals(
            "/home/u/my dir/说明.md",
            fileUrlPath("file:///home/u/my%20dir/%E8%AF%B4%E6%98%8E.md"),
        )
        assertEquals("/etc/hosts", fileUrlPath("file://localhost/etc/hosts"))
        assertEquals("/tmp/a.txt", fileUrlPath("FILE:///tmp/a.txt"))
        assertEquals("C:/Users/u/notes.md", fileUrlPath("file:///C:/Users/u/notes.md#L5"))
        assertEquals("d:/work/a.go", fileUrlPath("file:///d:/work/a.go"))
        assertEquals("//fileserver/share/doc.txt", fileUrlPath("file://fileserver/share/doc.txt"))
        assertEquals("/tmp/100%done.txt", fileUrlPath("file:///tmp/100%done.txt#L1"))
        assertEquals("/tmp/a+b.txt", fileUrlPath("file:///tmp/a+b.txt"))
    }

    @Test
    fun rejectsNonFileOrEmptyUrls() {
        assertNull(fileUrlPath("https://example.com/a.go"))
        assertNull(fileUrlPath("/home/u/main.go"))
        assertNull(fileUrlPath("file://"))
        assertNull(fileUrlPath("file://localhost"))
    }

    @Test
    fun extractsCopyableFileNameAndHidesInvalidOrRedundantPaths() {
        assertEquals("main.go", copyableFileName("/home/u/proj/main.go"))
        assertEquals("README.md", copyableFileName("/README.md"))
        assertEquals("notes.md", copyableFileName("sub/dir/notes.md"))
        assertEquals("Makefile", copyableFileName("./Makefile"))
        assertEquals(".gitignore", copyableFileName("/home/u/.gitignore"))
        assertEquals(
            "zeta-task-05.land.log",
            copyableFileName("/var/log/zeta-task-05.land.log"),
        )
        assertEquals("说明 (1).md", copyableFileName("/home/u/my dir/说明 (1).md"))
        assertEquals("notes.md", copyableFileName("C:/Users/u/notes.md"))
        assertEquals("notes.md", copyableFileName("""C:\Users\u\notes.md"""))
        assertEquals("report.xlsx", copyableFileName("""C:\Users/u\dir/report.xlsx"""))
        assertEquals("doc.txt", copyableFileName("//fileserver/share/doc.txt"))
        assertEquals("doc.txt", copyableFileName("""\\fileserver\share\dir\doc.txt"""))
        assertEquals("a.txt", copyableFileName("//wsl$/Ubuntu/a.txt"))
        assertEquals("a.txt", copyableFileName("///a.txt"))

        for (hidden in
            listOf(
                "",
                "   ",
                "README.md",
                "/home/u/proj/",
                """C:\Users\u\""",
                "/",
                """\""",
                "C:",
                "C:/",
                """C:\""",
                "//fileserver",
                "//fileserver/share",
                "//fileserver/share/",
                """\\fileserver\share""",
                "//wsl$/Ubuntu",
                "/home/u/.",
                "/home/u/..",
                ".",
                "..",
            )) {
            assertNull(hidden, copyableFileName(hidden))
        }
    }

    @Test
    fun safeLinkUrlAllowsValidFileUrlsOnly() {
        assertEquals(
            "file:///home/u/proj/main.go#L10-L20",
            safeLinkUrl("file:///home/u/proj/main.go#L10-L20"),
        )
        assertEquals("https://example.com/doc", safeLinkUrl("https://example.com/doc"))
        assertNull(safeLinkUrl("file://"))
        assertNull(safeLinkUrl("file://localhost"))
        assertNull(safeLinkUrl("javascript:alert(1)"))
        assertEquals(
            "conversation://11112222-aaaa-bbbb-cccc-1234567890ab",
            safeLinkUrl("conversation://11112222-aaaa-bbbb-cccc-1234567890ab"),
        )
        assertEquals(
            "11112222-aaaa-bbbb-cccc-1234567890ab",
            conversationLinkId("CONVERSATION://11112222-aaaa-bbbb-cccc-1234567890ab"),
        )
        assertNull(safeLinkUrl("conversation://bad"))
        assertNull(safeLinkUrl("conversation://../x"))
    }

    @Test
    fun parsesFileLinkTargetsAndLineRanges() {
        assertEquals(
            FileLinkTarget("/home/u/main.go", 12, 12),
            parseFileLinkTarget("file:///home/u/main.go#L12"),
        )
        assertEquals(
            FileLinkTarget("/home/u/main.go", 10, 20),
            parseFileLinkTarget("file:///home/u/main.go#L10-L20"),
        )
        assertEquals(
            FileLinkTarget("/home/u/main.go", 10, 20),
            parseFileLinkTarget("file:///home/u/main.go#L10C4-L20C8"),
        )
        assertEquals(
            FileLinkTarget("/home/u/main.go", 12, 12),
            parseFileLinkTarget("file:///home/u/main.go:12:5"),
        )
        assertEquals(
            FileLinkTarget("/home/u/main.go", 12, 18),
            parseFileLinkTarget("file:///home/u/main.go:12-18"),
        )
        assertEquals(
            FileLinkTarget("/home/u/main.go", 15, 15),
            parseFileLinkTarget("file:///home/u/main.go#L15-L5"),
        )
        assertEquals(
            FileLinkTarget("C:/Users/u/main.go", 7, 7),
            parseFileLinkTarget("file:///C:/Users/u/main.go:7"),
        )
        // 无扩展名路径末尾的 :2026 不应被误截断成行号
        assertEquals(
            FileLinkTarget("/home/u/out/release:2026", null, null),
            parseFileLinkTarget("file:///home/u/out/release:2026"),
        )
        assertEquals(
            "file:///home/u/my%20file.go#L10-L20",
            toCanonicalFileUrl(FileLinkTarget("/home/u/my file.go", 10, 20)),
        )
    }

    @Test
    fun resolvesLocalFileReferencesWithoutFalsePositives() {
        assertEquals(
            FileLinkTarget("/work/repo/src/a.go", 12, 12),
            resolveLocalFileReference("src/a.go:12", cwd = "/work/repo", home = "/home/u"),
        )
        assertEquals(
            FileLinkTarget("/home/u/notes.md", 5, 9),
            resolveLocalFileReference("~/notes.md#L5-L9", cwd = "/work/repo", home = "/home/u"),
        )
        assertEquals(
            FileLinkTarget("/abs/path/app.kt", 42, 42),
            resolveLocalFileReference("/abs/path/app.kt:42:3", cwd = "", home = ""),
        )
        // 严禁误触时间、主机端口、URL 或普通词
        assertNull(
            resolveLocalFileReference(
                "12:30",
                cwd = "/work",
                home = "/home/u",
                requireLineSpec = true,
            ),
        )
        assertNull(
            resolveLocalFileReference(
                "localhost:8080",
                cwd = "/work",
                home = "/home/u",
                requireLineSpec = true,
            ),
        )
        assertNull(
            resolveLocalFileReference(
                "example.com:443",
                cwd = "/work",
                home = "/home/u",
                requireLineSpec = true,
            ),
        )
        assertNull(
            resolveLocalFileReference(
                "https://example.com/a.go:12",
                cwd = "/work",
                home = "/home/u",
            ),
        )
        assertNull(resolveLocalFileReference("foo.bar", cwd = "/work", home = "/home/u"))
        // 裸域名前缀、数字扩展名、纯点号标识符在代码跨度下不应误判为本地文件链接
        assertNull(
            resolveLocalFileReference(
                "github.com/org/repo/main.go:12",
                cwd = "/work",
                home = "/home/u",
            ),
        )
        assertNull(
            resolveLocalFileReference("api/v1.0:2", cwd = "/work", home = "/home/u"),
        )
        for (ident in listOf("console.log", "process.env", "data.sum", "mutex.lock", "x.c")) {
            assertNull(
                ident,
                resolveLocalFileReference(
                    ident,
                    cwd = "/work",
                    home = "/home/u",
                    requireSlashOrLineSpec = true,
                ),
            )
        }
        assertEquals(
            FileLinkTarget("/work/src/console.log", null, null),
            resolveLocalFileReference(
                "src/console.log",
                cwd = "/work",
                home = "/home/u",
                requireSlashOrLineSpec = true,
            ),
        )
    }

    @Test
    fun apkGuardAndNewFileKindsClassifyProperly() {
        org.junit.Assert.assertTrue(FileExport.isApk("app-release.apk"))
        org.junit.Assert.assertTrue(FileExport.isApk("App.APK"))
        org.junit.Assert.assertTrue(
            FileExport.isApk("download", "application/vnd.android.package-archive"),
        )
        org.junit.Assert.assertFalse(FileExport.isApk("report.xlsx"))
        org.junit.Assert.assertFalse(FileExport.isApk("bundle.zip"))

        assertEquals(FileOpenAction.Audio, classifyFileClickAction("audio", 1024L))
        assertEquals(FileOpenAction.Video, classifyFileClickAction("video", 1024L))
        assertEquals(FileOpenAction.Csv, classifyFileClickAction("csv", 1024L))
        assertEquals(FileOpenAction.Archive, classifyFileClickAction("archive", 1024L))
        assertEquals(
            FileOpenAction.ConfirmDownload(tooLargeForPreview = true),
            classifyFileClickAction("video", MAX_PREVIEW_FILE_BYTES + 1L),
        )
        assertEquals("audio/mpeg", FileExport.normalizeMimeType(null, "clip.mp3"))
        assertEquals("video/mp4", FileExport.normalizeMimeType(null, "demo.mp4"))
        assertEquals("text/tab-separated-values", FileExport.normalizeMimeType(null, "data.tsv"))
    }

    @Test
    fun errorReasonFallsBackToClassNameWhenMessageIsBlank() {
        assertEquals("boom", errorReason(IllegalStateException("boom")))
        assertEquals("IllegalStateException", errorReason(IllegalStateException("   ")))
        assertEquals("RuntimeException", errorReason(RuntimeException()))
    }

    @Test
    fun readFileTextBoundedRespectsUtf8Boundaries() {
        withTestDir("bounded-read") { dir ->
            val file = File(dir, "sample.txt").apply { writeText("图📄文", Charsets.UTF_8) }
            val r6 = readFileTextBounded(file, maxBytes = 6)
            assertTrue(r6.truncated)
            assertEquals("图", r6.text)

            val r7 = readFileTextBounded(file, maxBytes = 7)
            assertTrue(r7.truncated)
            assertEquals("图📄", r7.text)

            val full = readFileTextBounded(file, maxBytes = 64)
            assertFalse(full.truncated)
            assertEquals("图📄文", full.text)
            assertEquals(10L, full.totalBytes)
        }
    }

    @Test
    fun normalizesWindowsBackslashesAndProtectsDriveRoot() {
        assertEquals(
            FileLinkTarget("C:/work/repo/src/a.kt", 12, 12),
            resolveLocalFileReference(
                "src\\a.kt:12",
                cwd = "C:\\work\\repo",
                home = "C:\\Users\\alice\\",
            ),
        )
        assertEquals(
            FileLinkTarget("C:/work/shared/b.go", 4, 4),
            resolveLocalFileReference(
                "..\\shared\\b.go:4",
                cwd = "C:\\work\\repo",
                home = "",
            ),
        )
        assertEquals(
            FileLinkTarget("C:/Users/alice/docs/plan.md", 3, 5),
            resolveLocalFileReference(
                "~/docs\\plan.md#L3-L5",
                cwd = "C:\\work\\repo",
                home = "C:\\Users\\alice\\",
            ),
        )
        assertEquals(
            FileLinkTarget("C:/escape.txt", 1, 1),
            resolveLocalFileReference(
                "..\\..\\..\\escape.txt:1",
                cwd = "C:\\work\\repo",
                home = "",
            ),
        )
        assertEquals(
            FileLinkTarget("C:/a/c.kt", 5, 5),
            resolveLocalFileReference("C:\\a\\b\\..\\c.kt:5", cwd = "", home = ""),
        )
        assertEquals(
            FileLinkTarget("D:/top.kt", 9, 9),
            resolveLocalFileReference("D:/repo/../../../top.kt:9", cwd = "", home = ""),
        )
    }

    @Test
    fun encodedLineMarksStayInFileName() {
        assertEquals(FileLinkTarget("/a/notes#1"), parseFileLinkTarget("file:///a/notes%231"))
        assertEquals(FileLinkTarget("/a/log.txt:12"), parseFileLinkTarget("file:///a/log.txt%3A12"))
        assertEquals(
            FileLinkTarget("/a/b c.kt", 3, 5),
            parseFileLinkTarget("file:///a/b%20c.kt#L3-L5"),
        )
    }

    @Test
    fun unusualHostNamesAreKept() {
        assertEquals("//wsl$/Ubuntu/a.txt", fileUrlPath("file://wsl$/Ubuntu/a.txt"))
        assertEquals("//my_srv/s/a.txt", fileUrlPath("file://my_srv/s/a.txt"))
    }

    @Test
    fun linkTargetsAreDecodedOnceAndMayContainSpaces() {
        fun target(raw: String) =
            resolveLocalFileReference(raw, "/work", "/home/u", isLinkTarget = true)
        assertEquals(FileLinkTarget("/a/My File.md"), target("/a/My%20File.md"))
        assertEquals(FileLinkTarget("/a/My File.html"), target("/a/My File.html"))
        assertEquals(FileLinkTarget("/work/a b.kt", 7, 7), target("a%20b.kt:7"))
        assertNull(resolveLocalFileReference("/a/My File.md", "/work", "/home/u"))
    }

    @Test
    fun inlineCodeWithCodePunctuationIsNotAFile() {
        for (code in
            listOf(
                "localhost:8080/index.html",
                "user@host:/a/b.txt",
                "s3:bucket/a.txt",
                "app/{a,b}.kt",
                "a/b.json,c/d.json",
            )) {
            assertNull(
                code,
                resolveLocalFileReference(code, "/work", "/home/u", requireSlashOrLineSpec = true),
            )
        }
        assertEquals(
            FileLinkTarget("C:/a/b.txt", 3, 3),
            resolveLocalFileReference(
                "C:/a/b.txt:3",
                "/work",
                "/home/u",
                requireSlashOrLineSpec = true,
            ),
        )
    }

    @Test
    fun readFileTextBoundedDetectsEncodingAndBinary() {
        val file = File.createTempFile("zeta-text", ".txt")
        try {
            val gbk = "名称,数量".toByteArray(charset("GBK"))
            file.writeBytes(gbk)
            assertEquals("名称,数量", readFileTextBounded(file).text)
            // 截断点落在一个汉字中间
            assertEquals("名称,数", readFileTextBounded(file, maxBytes = gbk.size - 1).text)
            file.writeBytes(
                byteArrayOf(0xff.toByte(), 0xfe.toByte()) + "a,中".toByteArray(Charsets.UTF_16LE),
            )
            assertEquals("a,中", readFileTextBounded(file).text)
            file.writeBytes(byteArrayOf(0x61, 0, 0x62))
            assertTrue(readFileTextBounded(file).binary)
        } finally {
            file.delete()
        }
    }

    @Test
    fun cacheTrimKeepsRecentlyUsedFiles() =
        withTestDir("zeta-cache") { dir ->
            val now = System.currentTimeMillis()
            val old = File(dir, "old").apply { writeBytes(ByteArray(10)) }
            old.setLastModified(now - 2 * 60 * 60 * 1000)
            val recent = File(dir, "recent").apply { writeBytes(ByteArray(10)) }
            PreviewFileCache.cleanOld(
                dir,
                maxTotalBytes = 1,
                nowMs = now,
                keepRecentMs = 60 * 60 * 1000,
            )
            assertFalse(old.exists())
            assertTrue(recent.exists())
        }
}
