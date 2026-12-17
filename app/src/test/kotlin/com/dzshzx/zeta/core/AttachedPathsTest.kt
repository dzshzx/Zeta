package com.dzshzx.zeta.core

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AttachedPathsTest {
    @Test
    fun referenceEntriesRoundTrip() {
        val folder = AttachedPaths.reference("/workspace/claude/zeta", folder = true)
        assertEquals("@/workspace/claude/zeta/", folder)
        assertTrue(AttachedPaths.isFolder(folder))
        assertEquals("/workspace/claude/zeta", AttachedPaths.path(folder))
        assertEquals("zeta", AttachedPaths.label(folder))

        val file = AttachedPaths.reference("/workspace/claude/notes.md", folder = false)
        assertTrue(AttachedPaths.isReference(file))
        assertFalse(AttachedPaths.isFolder(file))
        assertEquals("/workspace/claude/notes.md", AttachedPaths.path(file))
        assertEquals("notes.md", AttachedPaths.label(file))

        val root = AttachedPaths.reference("/", folder = true)
        assertEquals("/", AttachedPaths.path(root))
        assertEquals("/", AttachedPaths.label(root))

        val upload = "/home/u/.cache/zeta/files/ab12cd34/报告.pdf"
        assertFalse(AttachedPaths.isReference(upload))
        assertEquals(upload, AttachedPaths.path(upload))
        assertEquals("报告.pdf", AttachedPaths.label(upload))
    }

    @Test
    fun imageEntriesByExtension() {
        assertTrue(AttachedPaths.isImage("/home/zeta/.cache/zeta/files/ab12cd34/IMG_1.JPG"))
        assertTrue(AttachedPaths.isImage("@/sdcard/DCIM/a.heic"))
        assertFalse(AttachedPaths.isImage("@/sdcard/DCIM.png/"))
        assertFalse(AttachedPaths.isImage("/tmp/report.pdf"))
    }

    @Test
    fun normalizeTypedPaths() {
        assertEquals("/workspace/claude", AttachedPaths.normalize("  /workspace//claude/ "))
        assertEquals("/workspace", AttachedPaths.normalize("/workspace/claude/.."))
        assertEquals("/home/u/x", AttachedPaths.normalize("~/x", home = "/home/u"))
        assertEquals("/home/u", AttachedPaths.normalize("~", home = "/home/u"))
        assertEquals("/", AttachedPaths.normalize("/"))
        assertNull(AttachedPaths.normalize("relative/path"))
        assertNull(AttachedPaths.normalize("~/x"))
        assertNull(AttachedPaths.normalize("/.."))
        assertNull(AttachedPaths.normalize("/a\"b"))
        assertNull(AttachedPaths.normalize("/a\nb"))
    }

    @Test
    fun androidPathsMapIntoLinux() {
        val shares =
            listOf(
                SharedFolder("sdcard", "/sdcard"),
                SharedFolder("Download", "/storage/emulated/0/Download"),
            )
        val rootfs = "/data/local/zeta/debian/rootfs"
        assertEquals(
            "/workspace/claude",
            AttachedPaths.linuxPathFor("/data/local/zeta/workspace/claude", shares, rootfs),
        )
        assertEquals(
            "/workspace",
            AttachedPaths.linuxPathFor("/data/local/zeta/workspace", shares, rootfs),
        )
        assertEquals(
            "/data/local/tmp/other/claude",
            AttachedPaths.linuxPathFor("/data/local/tmp/other/claude", shares, rootfs),
        )
        assertEquals(
            "/data/local/tmp/x",
            AttachedPaths.linuxPathFor("/data/local/tmp/x", shares, rootfs),
        )
        assertEquals(
            "/home/dzshzx",
            AttachedPaths.linuxPathFor("$rootfs/home/dzshzx", shares, rootfs),
        )
        assertEquals(
            "/mnt/shared/Download/a",
            AttachedPaths.linuxPathFor("/sdcard/Download/a", shares, rootfs),
        )
        assertEquals(
            "/mnt/shared/sdcard/DCIM",
            AttachedPaths.linuxPathFor("/storage/emulated/0/DCIM", shares, rootfs),
        )
        assertEquals("/mnt/shared/sdcard", AttachedPaths.linuxPathFor("/sdcard", shares, rootfs))
        assertNull(
            AttachedPaths.linuxPathFor(
                "/sdcard/DCIM",
                listOf(SharedFolder("Download", "/sdcard/Download")),
                rootfs,
            ),
        )
        assertNull(
            AttachedPaths.linuxPathFor(
                "/sdcard/Downloads",
                listOf(SharedFolder("Download", "/sdcard/Download")),
                rootfs,
            ),
        )
        assertNull(AttachedPaths.linuxPathFor("relative", shares, rootfs))
    }

    @Test
    fun linuxPathsMapToAndroid() {
        val shares = listOf(SharedFolder("Download", "/storage/emulated/0/Download"))
        val rootfs = "/data/local/zeta/debian/rootfs"
        fun map(path: String, root: String? = rootfs) =
            AttachedPaths.androidPathFor(path, shares, root, home = "/home/zeta")
        assertEquals("/data/local/zeta/workspace/a.apk", map("/workspace/a.apk"))
        assertEquals("/data/local/zeta/workspace", map("/workspace/"))
        assertEquals("/data/media/0/Download/x.apk", map("/mnt/shared/Download/x.apk"))
        assertEquals("$rootfs/home/zeta/app.apk", map("~/app.apk"))
        assertEquals("$rootfs/tmp/b.apk", map("/tmp/./c/../b.apk"))
        assertEquals("$rootfs/mnt/shared/Other/x", map("/mnt/shared/Other/x"))
        assertEquals("/data/local/tmp/x.apk", map("/data/local/tmp/x.apk"))
        assertEquals("/sdcard/Download/x.apk", map("/sdcard/Download/x.apk"))
        assertEquals("/storage/emulated/0/x.apk", map("/storage/emulated/0/x.apk"))
        assertEquals("/sdcard/x", map("/sdcard/x", root = null))
        assertNull(map("/home/zeta/x", root = null))
        assertNull(map("relative.apk"))
        assertNull(map("/../x"))
    }

    @Test
    fun pathCheckParsesScriptOutput() {
        assertEquals(listOf(PathKind.Folder), PathCheck.parse("motd line\nzeta_path folder\n"))
        assertEquals(
            listOf(
                PathKind.File,
                PathKind.Missing,
                PathKind.Denied,
                PathKind.FolderNotInProcess,
                PathKind.FileNotInProcess,
                PathKind.Unknown,
            ),
            PathCheck.parse(
                "zeta_path file\nzeta_path missing\nzeta_path denied\nzeta_path hidden-folder\nzeta_path hidden-file\nzeta_path ???",
            ),
        )
        assertEquals(emptyList<PathKind>(), PathCheck.parse(""))
        assertTrue(
            PathCheck.command(listOf("/a b/it's"), null).endsWith(" zeta-path '' '/a b/it'\\''s'"),
        )
        assertTrue(
            PathCheck.command(listOf("/x", "/y"), "host-1")
                .endsWith(" zeta-path 'host-1' '/x' '/y'"),
        )
    }

    @Test
    fun pathCheckScriptFollowsZetaName() {
        assertFalse(PathCheck.Script.contains(".cache/zeta/"))
        assertTrue(PathCheck.Script.contains("\${ZETA_NAME:-zeta}"))
    }

    @Test
    fun pathCheckScriptRunsInShell() {
        TestDeps.require(
            "/bin/sh 和 /proc",
            File("/bin/sh").canExecute() && File("/proc/self/root").exists(),
        )
        withTestDir("zeta-path") { home ->
            val dir = File(home, "a dir").apply { mkdirs() }
            val file = File(dir, "it's.txt").apply { writeText("x") }
            val key = "host-1"
            File(home, ".cache/zeta/hosts/$key")
                .apply { mkdirs() }
                .resolve("pid")
                .writeText(ProcessHandle.current().pid().toString())
            fun runAll(paths: List<String>, hostKey: String?): List<PathKind> {
                val process =
                    ProcessBuilder(
                            listOf("sh", "-c", PathCheck.Script, "zeta-path", hostKey.orEmpty()) +
                                paths,
                        )
                        .apply {
                            environment()["HOME"] = home.path
                            environment().remove("ZETA_NAME")
                        }
                        .redirectErrorStream(true)
                        .start()
                return PathCheck.parse(
                    process.inputStream.bufferedReader().readText().also { process.waitFor() },
                )
            }
            fun run(path: String, hostKey: String?): PathKind =
                runAll(listOf(path), hostKey).single()
            assertEquals(PathKind.Folder, run(dir.path, null))
            assertEquals(PathKind.Folder, run(dir.path, key))
            assertEquals(PathKind.File, run(file.path, key))
            assertEquals(PathKind.Missing, run(dir.path + "/nope", key))
            assertEquals(PathKind.Folder, run(dir.path, "no-such-host"))
            assertEquals(
                listOf(PathKind.File, PathKind.Missing, PathKind.Folder),
                runAll(listOf(file.path, dir.path + "/gone", dir.path), null),
            )
            if (System.getProperty("user.name") != "root" && file.setReadable(false, false)) {
                try {
                    assertEquals(PathKind.Denied, run(file.path, key))
                } finally {
                    file.setReadable(true)
                }
            }
        }
    }
}
