package com.dzshzx.zeta.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AttachedPathsTest {
    @Test
    fun referenceEntriesRoundTrip() {
        val folder = AttachedPaths.reference("/workspace/zeta/zeta", folder = true)
        assertEquals("@/workspace/zeta/zeta/", folder)
        assertTrue(AttachedPaths.isFolder(folder))
        assertEquals("/workspace/zeta/zeta", AttachedPaths.path(folder))
        assertEquals("zeta", AttachedPaths.label(folder))

        val file = AttachedPaths.reference("/workspace/zeta/notes.md", folder = false)
        assertTrue(AttachedPaths.isReference(file))
        assertFalse(AttachedPaths.isFolder(file))
        assertEquals("/workspace/zeta/notes.md", AttachedPaths.path(file))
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
        assertTrue(AttachedPaths.isImage("@/sdcard/DCIM/b.heif"))
        assertFalse(AttachedPaths.isImage("@/sdcard/DCIM.png/"))
        assertFalse(AttachedPaths.isImage("/tmp/report.pdf"))
    }

    @Test
    fun normalizeTypedPaths() {
        assertEquals("/workspace/zeta", AttachedPaths.normalize("  /workspace//zeta/ "))
        assertEquals("/workspace", AttachedPaths.normalize("/workspace/zeta/.."))
        assertEquals("/home/u/x", AttachedPaths.normalize("~/x", home = "/home/u"))
        assertEquals("/home/u", AttachedPaths.normalize("~", home = "/home/u"))
        assertEquals("/", AttachedPaths.normalize("/"))
        assertNull(AttachedPaths.normalize("relative/path"))
        assertNull(AttachedPaths.normalize("~/x"))
        assertNull(AttachedPaths.normalize("/.."))
        assertEquals("/a\"b", AttachedPaths.normalize("/a\"b"))
        assertNull(AttachedPaths.normalize("/a\nb"))
    }
}
