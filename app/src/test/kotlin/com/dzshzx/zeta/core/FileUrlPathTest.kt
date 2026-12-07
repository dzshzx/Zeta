package com.dzshzx.zeta.core

import com.dzshzx.zeta.ui.markdown.conversationLinkId
import com.dzshzx.zeta.ui.markdown.safeLinkUrl
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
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
}
