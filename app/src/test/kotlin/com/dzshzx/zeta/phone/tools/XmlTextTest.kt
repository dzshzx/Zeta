package com.dzshzx.zeta.phone.tools

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class XmlTextTest {
    @Test
    fun unescapesEntitiesAndCharacterReferences() {
        assertEquals(
            "a & b < c > d \" e ' f",
            XmlText.unescape("a &amp; b &lt; c &gt; d &quot; e &apos; f"),
        )
        assertEquals("😀 😀 𠀀", XmlText.unescape("&#128512; &#x1F600; &#131072;"))
        assertEquals("it's\n", XmlText.unescape("it&#39;s&#10;"))
        assertEquals("&lt; &#65;", XmlText.unescape("&amp;lt; &amp;#65;"))
        assertEquals("a b", XmlText.unescape("a&nbsp;b"))
        assertEquals(
            "&copy; &#99999999; &#xZZ; & x",
            XmlText.unescape("&copy; &#99999999; &#xZZ; & x"),
        )
    }

    @Test
    fun readsSharedPrefsStrings() {
        val xml =
            """
            <?xml version='1.0' encoding='utf-8' standalone='yes' ?>
            <map>
                <string name="clipboard_cipher_list">W3sidGltZSI6MX1d&#10;</string>
                <string name="a.b">x &amp; &#128512;</string>
                <string name="empty"></string>
                <int name="count" value="3" />
            </map>
            """
                .trimIndent()
        assertEquals("W3sidGltZSI6MX1d\n", XmlText.string(xml, "clipboard_cipher_list"))
        assertEquals("x & 😀", XmlText.string(xml, "a.b"))
        assertNull(XmlText.string(xml, "aXb"))
        assertEquals("", XmlText.string(xml, "empty"))
        assertNull(XmlText.string(xml, "count"))
        assertNull(XmlText.string(xml, "missing"))
    }
}
