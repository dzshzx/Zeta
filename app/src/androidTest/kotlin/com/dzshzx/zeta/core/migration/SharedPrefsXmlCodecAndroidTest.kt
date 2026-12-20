package com.dzshzx.zeta.core.migration

import android.util.Log
import java.io.ByteArrayInputStream
import java.io.StringReader
import javax.xml.XMLConstants
import javax.xml.parsers.DocumentBuilderFactory
import javax.xml.parsers.SAXParserFactory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import org.xml.sax.EntityResolver
import org.xml.sax.InputSource
import org.xml.sax.SAXException
import org.xml.sax.ext.LexicalHandler
import org.xml.sax.helpers.DefaultHandler

/** 在真实 Android ART 上核实 DOM/SAX 对 `disallow-doctype-decl` 的支持情况，并验证 fail-closed 行为。 */
class SharedPrefsXmlCodecAndroidTest {
    private companion object {
        const val TAG = "ArtXmlProbe"
        const val FEATURE_DISALLOW_DOCTYPE = "http://apache.org/xml/features/disallow-doctype-decl"
        const val FEATURE_LOAD_EXTERNAL_DTD =
            "http://apache.org/xml/features/nonvalidating/load-external-dtd"
        const val FEATURE_EXT_GENERAL = "http://xml.org/sax/features/external-general-entities"
        const val FEATURE_EXT_PARAM = "http://xml.org/sax/features/external-parameter-entities"
        const val PROP_LEXICAL_HANDLER = "http://xml.org/sax/properties/lexical-handler"

        val VALID_XML =
            """
            |<?xml version='1.0' encoding='utf-8' standalone='yes' ?>
            |<map>
            |    <!-- <!DOCTYPE comment allowed -->
            |    <int name="schemaVersion" value="2" />
            |    <string name="cwd">/workspace</string>
            |    <string name="note">&lt;!DOCTYPE html&gt; &amp; 中文</string>
            |</map>
            """
                .trimMargin()

        val DOCTYPE_CASES =
            listOf(
                "internal-dtd-unused" to
                    """<!DOCTYPE map [ <!ENTITY xxe "pwn"> ]><map><int name="schemaVersion" value="2" /></map>""",
                "internal-dtd-expanded" to
                    """<!DOCTYPE map [ <!ENTITY xxe "pwn"> ]><map><int name="schemaVersion" value="2" /><string name="leak">&xxe;</string></map>""",
                "external-dtd-system" to
                    """<!DOCTYPE map SYSTEM "file:///etc/hosts"><map><int name="schemaVersion" value="2" /></map>""",
                "external-entity-ref" to
                    """<!DOCTYPE map [ <!ENTITY ext SYSTEM "file:///etc/hosts"> ]><map><int name="schemaVersion" value="2" /><string name="leak">&ext;</string></map>""",
                "external-param-entity" to
                    """<!DOCTYPE map [ <!ENTITY % pe SYSTEM "file:///etc/hosts"> %pe; ]><map><int name="schemaVersion" value="2" /></map>""",
                "comment-prefixed-doctype" to
                    "\n<!-- leading -->\n<!DOCTYPE map SYSTEM \"file:///etc/hosts\"><map><int name=\"schemaVersion\" value=\"2\" /></map>",
            )
    }

    @Test
    fun probeArtDomAndSaxCapabilitiesAndDocTypeField() {
        val domFactory = DocumentBuilderFactory.newInstance()
        Log.i(TAG, "DOM factory=${domFactory.javaClass.name}")
        probe("DOM isXIncludeAware=false") { domFactory.isXIncludeAware = false }
        probe("DOM isExpandEntityReferences=false") { domFactory.isExpandEntityReferences = false }
        probe("DOM SECURE_PROCESSING=true") {
            domFactory.setFeature(XMLConstants.FEATURE_SECURE_PROCESSING, true)
        }
        val domDisallowSupported =
            probe("DOM disallow-doctype-decl=true") {
                domFactory.setFeature(FEATURE_DISALLOW_DOCTYPE, true)
            }
        probe("DOM load-external-dtd=false") {
            domFactory.setFeature(FEATURE_LOAD_EXTERNAL_DTD, false)
        }
        probe("DOM external-general-entities=false") {
            domFactory.setFeature(FEATURE_EXT_GENERAL, false)
        }
        probe("DOM external-parameter-entities=false") {
            domFactory.setFeature(FEATURE_EXT_PARAM, false)
        }

        // 若当前 ART 的 DOM 工厂不支持 disallow-doctype-decl，确认 doc.doctype 与 SAX startDTD 至少提供有效防线。
        val saxFactory = SAXParserFactory.newInstance()
        Log.i(TAG, "SAX factory=${saxFactory.javaClass.name}")
        val saxDisallowSupported =
            probe("SAX disallow-doctype-decl=true") {
                saxFactory.setFeature(FEATURE_DISALLOW_DOCTYPE, true)
            }
        probe("SAX external-general-entities=false") {
            saxFactory.setFeature(FEATURE_EXT_GENERAL, false)
        }
        probe("SAX external-parameter-entities=false") {
            saxFactory.setFeature(FEATURE_EXT_PARAM, false)
        }

        var saxLexicalSupported = false
        try {
            val parser = SAXParserFactory.newInstance().newSAXParser()
            parser.setProperty(PROP_LEXICAL_HANDLER, NoopLexicalHandler())
            saxLexicalSupported = true
        } catch (err: Throwable) {
            Log.i(TAG, "SET[SAX lexical-handler]: ERR ${err.javaClass.name}: ${err.message}")
        }
        Log.i(TAG, "SET[SAX lexical-handler]: supported=$saxLexicalSupported")

        assertTrue(
            "ART 必须至少支持 DOM/SAX disallow-doctype-decl 或 SAX lexical-handler 之一",
            domDisallowSupported || saxDisallowSupported || saxLexicalSupported,
        )

        if (!domDisallowSupported) {
            // 实测确认 Android ART Harmony DOM 在返回内部/外部 DOCTYPE 文档时 doc.doctype 非空。
            val internalAndExternal = DOCTYPE_CASES.filter { it.first != "external-param-entity" }
            for ((name, xml) in internalAndExternal) {
                val fresh = DocumentBuilderFactory.newInstance()
                fresh.isNamespaceAware = false
                try {
                    fresh.isXIncludeAware = false
                } catch (_: UnsupportedOperationException) {}
                fresh.isExpandEntityReferences = false
                val builder = fresh.newDocumentBuilder()
                builder.setEntityResolver(
                    EntityResolver { _, _ -> InputSource(StringReader("")) },
                )
                val doc = builder.parse(ByteArrayInputStream(xml.toByteArray(Charsets.UTF_8)))
                Log.i(TAG, "DOM_DIRECT[$name]: doctype=${doc.doctype?.name}")
                assertNotNull("ART DOM 解析 $name 时 doc.doctype 应非空", doc.doctype)
            }
        }
    }

    @Test
    fun parseAndFastScanAcceptValidXmlIncludingEscapedDoctypeText() {
        val bytes = VALID_XML.toByteArray(Charsets.UTF_8)
        val parsed = SharedPrefsXmlCodec.parse(bytes)
        assertEquals(PrefValue.IntVal(2), parsed["schemaVersion"])
        assertEquals(PrefValue.Str("/workspace"), parsed["cwd"])
        assertEquals(PrefValue.Str("<!DOCTYPE html> & 中文"), parsed["note"])
        assertEquals(2, SharedPrefsXmlCodec.scanSchemaVersionFast(bytes))
    }

    @Test
    fun parseAndFastScanRejectAllDoctypeAndExternalEntitiesFailClosed() {
        for ((name, xml) in DOCTYPE_CASES) {
            val bytes = xml.toByteArray(Charsets.UTF_8)
            val err =
                assertThrows(
                    "ART 上 SharedPrefsXmlCodec.parse 必须 fail-closed 拒绝 $name",
                    MigrationException::class.java,
                ) {
                    SharedPrefsXmlCodec.parse(bytes)
                }
            Log.i(TAG, "PARSE_REJECT[$name]: ${err.message}")
            assertNull(
                "ART 上 SharedPrefsXmlCodec.scanSchemaVersionFast 必须拒绝 $name",
                SharedPrefsXmlCodec.scanSchemaVersionFast(bytes),
            )
        }
    }

    private fun probe(label: String, action: () -> Unit): Boolean =
        try {
            action()
            Log.i(TAG, "SET[$label]: OK")
            true
        } catch (err: Throwable) {
            Log.i(TAG, "SET[$label]: ERR ${err.javaClass.name}: ${err.message}")
            false
        }

    private class NoopLexicalHandler : DefaultHandler(), LexicalHandler {
        override fun startDTD(name: String?, publicId: String?, systemId: String?) {
            throw SAXException("unexpected DTD")
        }

        override fun endDTD() {}

        override fun startEntity(name: String?) {}

        override fun endEntity(name: String?) {}

        override fun startCDATA() {}

        override fun endCDATA() {}

        override fun comment(ch: CharArray?, start: Int, length: Int) {}
    }
}
