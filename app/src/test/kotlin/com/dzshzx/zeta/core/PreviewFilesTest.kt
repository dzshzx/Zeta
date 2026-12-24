package com.dzshzx.zeta.core

import com.dzshzx.zeta.core.conv.ArtifactKind
import com.dzshzx.zeta.core.hub.RemoteFileStat
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

class PreviewFilesTest {
    @get:Rule val tempDir = TestDir("zeta-preview-files")

    @Test
    fun resolveHtmlAssetPathAllowsSameDirAndSubdirsOnly() {
        val doc = "/home/user/report/index.html"
        assertEquals("/home/user/report/style.css", resolveHtmlAssetPath(doc, "style.css"))
        assertEquals("/home/user/report/中文名 .js", resolveHtmlAssetPath(doc, "中文名%20.js"))
        assertEquals("/home/user/report/图+📄 1.svg", resolveHtmlAssetPath(doc, "图+📄%201.svg"))
        assertNull(resolveHtmlAssetPath(doc, "bad%ZZ.css"))
        assertEquals("/home/user/report/style.css", resolveHtmlAssetPath(doc, "./style.css"))
        assertEquals(
            "/home/user/report/assets/app.js",
            resolveHtmlAssetPath(doc, "assets/app.js?v=42#main"),
        )
        assertEquals(
            "/home/user/report/img/chart.svg",
            resolveHtmlAssetPath(doc, "img/./chart.svg"),
        )
        assertEquals(
            "C:\\work\\site\\assets\\a.png",
            resolveHtmlAssetPath("C:\\work\\site\\index.html", "assets/a.png"),
        )
    }

    @Test
    fun resolveHtmlAssetPathRejectsTraversalSchemesAndUnsafePaths() {
        val doc = "/home/user/report/index.html"
        assertNull(resolveHtmlAssetPath(doc, "../secret.txt"))
        assertNull(resolveHtmlAssetPath(doc, "assets/../../secret.txt"))
        assertNull(resolveHtmlAssetPath(doc, "assets/../other.js"))
        assertNull(resolveHtmlAssetPath(doc, "%2e%2e/secret.txt"))
        assertNull(resolveHtmlAssetPath(doc, "assets/%2E%2E%2Fsecret.txt"))
        assertNull(resolveHtmlAssetPath(doc, "/etc/passwd"))
        assertNull(resolveHtmlAssetPath(doc, "//evil.example/a.js"))
        assertNull(resolveHtmlAssetPath(doc, "a\\b.png"))
        assertNull(resolveHtmlAssetPath(doc, "..\\secret.txt"))
        assertNull(resolveHtmlAssetPath(doc, "https://evil.example/a.js"))
        assertNull(resolveHtmlAssetPath(doc, "http://evil.example/a.js"))
        assertNull(resolveHtmlAssetPath(doc, "file:///etc/passwd"))
        assertNull(resolveHtmlAssetPath(doc, "javascript:alert(1)"))
        assertNull(resolveHtmlAssetPath(doc, "data:text/plain,hi"))
        assertNull(resolveHtmlAssetPath(doc, "C:/Windows/win.ini"))
        assertNull(resolveHtmlAssetPath(doc, "a\u0000b.png"))
        assertNull(resolveHtmlAssetPath(doc, "a%00b.png"))
        assertNull(resolveHtmlAssetPath(doc, "assets/"))
        assertNull(resolveHtmlAssetPath(doc, ""))
    }

    @Test
    fun classifyFileClickActionDispatchesByKindDirAndSizeThreshold() {
        fun stat(
            kind: String = "",
            isDir: Boolean = false,
            size: Long = 1024L,
        ) =
            RemoteFileStat(
                path = "/tmp/file",
                name = "file",
                isDir = isDir,
                size = size,
                mtime = 100L,
                kind = kind,
                mime = "",
            )

        assertEquals(FileOpenAction.Directory, classifyFileClickAction(stat(isDir = true)))
        assertEquals(FileOpenAction.Image, classifyFileClickAction(stat(kind = ArtifactKind.IMAGE)))
        assertEquals(FileOpenAction.Image, classifyFileClickAction(stat(kind = ArtifactKind.SVG)))
        for (kind in listOf(ArtifactKind.IMAGE, ArtifactKind.SVG)) {
            assertEquals(
                FileOpenAction.ConfirmDownload(true),
                classifyFileClickAction(stat(kind, size = MAX_PREVIEW_FILE_BYTES + 1)),
            )
        }
        assertEquals(
            FileOpenAction.Document,
            classifyFileClickAction(stat(kind = ArtifactKind.MARKDOWN)),
        )
        assertEquals(
            FileOpenAction.Document,
            classifyFileClickAction(stat(kind = ArtifactKind.TEXT)),
        )
        assertEquals(
            FileOpenAction.Html,
            classifyFileClickAction(stat(kind = ArtifactKind.HTML, size = MAX_PREVIEW_FILE_BYTES)),
        )
        assertEquals(
            FileOpenAction.ConfirmDownload(tooLargeForPreview = true),
            classifyFileClickAction(
                stat(kind = ArtifactKind.HTML, size = MAX_PREVIEW_FILE_BYTES + 1),
            ),
        )
        assertEquals(
            FileOpenAction.Pdf,
            classifyFileClickAction(stat(kind = ArtifactKind.PDF, size = MAX_PREVIEW_FILE_BYTES)),
        )
        assertEquals(
            FileOpenAction.ConfirmDownload(tooLargeForPreview = true),
            classifyFileClickAction(
                stat(kind = ArtifactKind.PDF, size = MAX_PREVIEW_FILE_BYTES + 1),
            ),
        )
        assertEquals(
            FileOpenAction.ConfirmDownload(tooLargeForPreview = false),
            classifyFileClickAction(stat(kind = ArtifactKind.BINARY, size = 128L)),
        )
    }

    @Test
    fun previewFileCacheKeyVariesByVersionAndCleansExpiredAndOversizedEntries() {
        val k1 = PreviewFileCache.cacheKey("local", "/tmp/report.pdf", mtime = 100L, size = 10L)
        val k2 = PreviewFileCache.cacheKey("local", "/tmp/report.pdf", mtime = 101L, size = 10L)
        val k3 = PreviewFileCache.cacheKey("ssh:box", "/tmp/report.pdf", mtime = 100L, size = 10L)
        assertTrue(k1.endsWith(".pdf"))
        assertNotEquals(k1, k2)
        assertNotEquals(k1, k3)

        val dir = File(tempDir.file, "preview_files").apply { mkdirs() }
        val now = 10_000_000_000L
        val old =
            File(dir, "old.pdf").apply {
                writeBytes(ByteArray(100))
                setLastModified(now - 8L * 24 * 60 * 60 * 1000)
            }
        val staleTmp =
            File(dir, "broken.pdf.tmp").apply {
                writeBytes(ByteArray(50))
                setLastModified(now - 2L * 60 * 60 * 1000)
            }
        val olderFresh =
            File(dir, "older.pdf").apply {
                writeBytes(ByteArray(120))
                setLastModified(now - 2_000L)
            }
        val newestFresh =
            File(dir, "newest.pdf").apply {
                writeBytes(ByteArray(120))
                setLastModified(now - 500L)
            }

        PreviewFileCache.cleanOld(
            dir = dir,
            maxAgeMs = 7L * 24 * 60 * 60 * 1000,
            maxTotalBytes = 150L,
            nowMs = now,
        )

        assertTrue(!old.exists())
        assertTrue(!staleTmp.exists())
        assertTrue(!olderFresh.exists())
        assertTrue(newestFresh.exists())
    }

    @Test
    fun fileExportNormalizesMimeAndSafeNames() {
        assertEquals(
            "text/html",
            FileExport.normalizeMimeType("text/html; charset=utf-8", "a.html"),
        )
        assertEquals("image/svg+xml", FileExport.normalizeMimeType(null, "logo.svg"))
        assertEquals(
            "application/pdf",
            FileExport.normalizeMimeType("application/octet-stream", "a.pdf"),
        )
        assertEquals("text/javascript", FileExport.normalizeMimeType(null, "app.js"))
        assertEquals("text/css", FileExport.normalizeMimeType(null, "style.css"))
        assertEquals("video/3gpp", FileExport.normalizeMimeType(null, "clip.3gp"))
        assertEquals("report_v1.xlsx", FileExport.safeDownloadName("/tmp/dir/report_v1.xlsx"))
        assertEquals("download", FileExport.safeDownloadName(".."))
        assertNotNull(FileExport.safeDownloadName("a/b/c\u0001.bin"))
    }

    @Test
    fun attachedPathsAndFileUploadRecognizeVideosByExtensionOrMime() {
        for (path in
            listOf(
                "/tmp/clip.mp4",
                "/tmp/CLIP.MOV",
                "@/srv/demo.webm",
                "/tmp/movie.mkv",
                "/tmp/sample.m4v",
                "/tmp/video.ogv",
                "/tmp/phone.3gp",
            )) {
            assertTrue("应识别为视频：$path", AttachedPaths.isVideo(path))
        }
        for (path in
            listOf("/tmp/photo.png", "/tmp/note.txt", "/tmp/song.mp3", "@/tmp/clip.mp4/")) {
            assertTrue("不应识别为视频：$path", !AttachedPaths.isVideo(path))
        }
        assertTrue(FileUpload("v1", "100001", mimeType = "video/mp4").isVideo)
        assertTrue(FileUpload("v2", "clip.mp4", rawName = "clip.mp4").isVideo)
        assertTrue(!FileUpload("f1", "report.pdf", mimeType = "application/pdf").isVideo)
    }
}
