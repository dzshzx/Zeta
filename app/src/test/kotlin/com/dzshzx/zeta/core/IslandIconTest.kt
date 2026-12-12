package com.dzshzx.zeta.core

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Test
import org.w3c.dom.Element
import org.w3c.dom.Node

class IslandIconTest {
    @Test
    fun islandIconCopiesTheLauncherLayers() {
        for (variant in listOf("main", "debug")) {
            val dir = "src/$variant/res/drawable"
            val launcher =
                layers("$dir/ic_launcher_background.xml") +
                    layers("$dir/ic_launcher_foreground.xml")
            val inner =
                root("$dir/ic_island_icon.xml")
                    .children()
                    .single { it.tagName == "group" }
                    .children()
                    .single { it.tagName == "group" }
            assertEquals(variant, launcher, inner.children().map(::describe))
        }
    }

    private fun root(path: String): Element =
        DocumentBuilderFactory.newInstance()
            .apply { isNamespaceAware = true }
            .newDocumentBuilder()
            .parse(File(path))
            .documentElement

    private fun layers(path: String): List<String> = root(path).children().map(::describe)

    private fun Element.children(): List<Element> =
        (0 until childNodes.length).map(childNodes::item).filterIsInstance<Element>()

    private fun describe(e: Element): String {
        val attrs =
            (0 until e.attributes.length)
                .map(e.attributes::item)
                .filter { it.nodeType == Node.ATTRIBUTE_NODE && !it.nodeName.startsWith("xmlns") }
                .map { "${it.nodeName}=${it.nodeValue}" }
                .sorted()
        return "<${e.tagName} ${attrs.joinToString(" ")}>" +
            e.children().joinToString("") { describe(it) }
    }
}
