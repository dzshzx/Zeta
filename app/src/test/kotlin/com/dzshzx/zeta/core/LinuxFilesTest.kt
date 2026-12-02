package com.dzshzx.zeta.core

import com.dzshzx.zeta.i18n.Strings
import java.io.File
import java.nio.file.Files
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

/**
 * 文件浏览（[LinuxFiles]）读 zeta-helper 的 ls、read：对着本机架构那份真的 zeta-helper 跑（同手机上经 [LocalHelper] 起的单次子命令），
 * 两边对输出格式的理解对不上时在这里失败；助手跑不成、输出认不出时给的说法也在这里核对。
 */
class LinuxFilesTest {
    @get:Rule val dirRule = TestDir("zeta-linux-files")
    private val dir: File
        get() = dirRule.file

    /** 本机的 zeta-helper 跑一个子命令，退出码和输出照手机上那样包成 [HelperResult]。 */
    private val helper: HelperRun = { subcommand, arguments ->
        val process =
            ProcessBuilder(listOf(TestHelper.binary.path, subcommand) + arguments)
                .apply { environment()["HOME"] = dir.path }
                .start()
        HelperResult.of(RootExec.capture(process, null, 30_000))
    }

    private fun entries(listing: LinuxListing): Map<String, LinuxEntry> {
        assertTrue("$listing", listing is LinuxListing.Entries)
        return (listing as LinuxListing.Entries).entries.associateBy { it.name }
    }

    @Test
    fun listingShowsDirectoriesFilesAndLinks() {
        val root = File(dir, "root").apply { mkdirs() }
        File(root, "d").mkdirs()
        File(root, "a.txt").writeText("hello")
        Files.createSymbolicLink(File(root, "l").toPath(), File(root, "a.txt").toPath())
        Files.createSymbolicLink(File(root, "dl").toPath(), File(root, "d").toPath())
        Files.createSymbolicLink(File(root, "b").toPath(), File(root, "gone").toPath())

        val listing = LinuxFiles.list(helper, root.path + "/./d/..")
        val all = entries(listing)
        listing as LinuxListing.Entries
        assertEquals("路径是规整过的", root.path, listing.path)
        assertEquals(5, listing.total)
        assertFalse(listing.truncated)
        assertEquals(setOf("d", "a.txt", "l", "dl", "b"), all.keys)

        val d = all.getValue("d")
        assertTrue(d.directory && !d.regular && d.link == null)
        val a = all.getValue("a.txt")
        assertTrue(a.regular && !a.directory && !a.broken)
        assertEquals(5L, a.size)
        assertTrue("修改时间是秒", a.mtime in 1..System.currentTimeMillis() / 1000 + 60)
        val l = all.getValue("l")
        assertTrue("指向文件的链接能预览", l.regular && !l.directory)
        assertEquals(File(root, "a.txt").path, l.link)
        val dl = all.getValue("dl")
        assertTrue("指向目录的链接能点进去", dl.directory && !dl.regular)
        val b = all.getValue("b")
        assertTrue("断了的链接不能预览", b.broken && !b.regular && !b.directory)
    }

    @Test
    fun listingProblemsAreSaidInTheUiLanguage() {
        val file = File(dir, "f").apply { writeText("x") }
        assertEquals(
            LinuxListing.Failed(Strings.coreFilesMissing()),
            LinuxFiles.list(helper, File(dir, "nope").path),
        )
        assertEquals(
            LinuxListing.Failed(Strings.coreFilesNotDir()),
            LinuxFiles.list(helper, file.path),
        )
        val locked = File(dir, "locked").apply { mkdirs() }
        locked.setReadable(false, false)
        locked.setExecutable(false, false)
        try {
            assertEquals(
                LinuxListing.Failed(Strings.coreFilesDeniedUser()),
                LinuxFiles.list(helper, locked.path),
            )
        } finally {
            locked.setReadable(true, false)
            locked.setExecutable(true, false)
        }
        // 助手跑不成：原因原样交给界面；输出里没有 zeta_ls 那一行：读不了这个位置
        assertEquals(
            LinuxListing.Failed("su: denied"),
            LinuxFiles.list({ _, _ -> HelperResult.Failed("su: denied") }, "/"),
        )
        assertEquals(
            LinuxListing.Failed(Strings.coreFilesCantReadPath()),
            LinuxFiles.list({ _, _ -> HelperResult.Ok("motd\n{\"type\":\"other\"}\n") }, "/"),
        )
    }

    @Test
    fun previewReadsTextAndRecognisesBinary() {
        val text = File(dir, "t.txt").apply { writeText("第一行\n第二行\n") }
        assertEquals(
            LinuxPreview.Text("第一行\n第二行\n", text.length(), false),
            LinuxFiles.read(helper, text.path),
        )
        val big =
            File(dir, "big.txt").apply { writeText("a".repeat(LinuxFiles.PREVIEW_BYTES + 10)) }
        val head = LinuxFiles.read(helper, big.path) as LinuxPreview.Text
        assertTrue("超过上限的只读开头", head.truncated)
        assertEquals(big.length(), head.size)
        assertEquals(LinuxFiles.PREVIEW_BYTES, head.text.length)
        val binary = File(dir, "b.bin").apply { writeBytes(byteArrayOf(1, 0, 2, 0, 3)) }
        assertEquals(LinuxPreview.Binary(5), LinuxFiles.read(helper, binary.path))

        assertEquals(
            LinuxPreview.Failed(Strings.coreFilesNotFile()),
            LinuxFiles.read(helper, dir.path),
        )
        assertEquals(
            LinuxPreview.Failed(Strings.coreFilesMissing()),
            LinuxFiles.read(helper, File(dir, "nope").path),
        )
        assertEquals(
            LinuxPreview.Failed(Strings.coreFilesCantReadFile()),
            LinuxFiles.read({ _, _ -> HelperResult.Ok("no json here\n") }, "/x"),
        )
    }

    @Test
    fun pathsAreNormalisedLexically() {
        assertEquals("/a/c", LinuxFiles.normalize(" /a/./b/../c/ "))
        assertEquals("退到根以上停在根", "/", LinuxFiles.normalize("../../.."))
        assertEquals("/x", LinuxFiles.normalize("x"))
        assertEquals("/a", LinuxFiles.parent("/a/b"))
        assertEquals("/", LinuxFiles.parent("/a"))
        assertNull(LinuxFiles.parent("/"))
        assertEquals("/x", LinuxFiles.child("/", "x"))
        assertEquals("/a/x", LinuxFiles.child("/a", "x"))
    }
}
