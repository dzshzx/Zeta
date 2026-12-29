package com.dzshzx.zeta.phone.tools

import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.phone.browser.AgentBrowser
import com.dzshzx.zeta.phone.browser.BrowserLayout
import com.dzshzx.zeta.phone.browser.BrowserRequest
import kotlinx.serialization.json.JsonObject

/** Zeta 内置浏览器：一个工具，用 action 区分动作。实现在 [AgentBrowser]。 */
internal object BrowserTools : PhoneToolGroup {
    const val NAME = "browser"

    override val tools: List<PhoneTool> =
        listOf(
            tool(
                NAME,
                { Strings.phoneToolBrowser() },
                "Zeta's built-in web browser (Android WebView), driven off-screen; the user can watch it in Zeta and take over. " +
                    "Use it for phone-side web pages or mobile login/cookies (or instead of WebFetch when no desktop browser tool is available and a page needs JavaScript or interaction). Cookies stay inside Zeta. " +
                    "open, click, type, scroll, back, forward, reload and wait return a page view: numbered interactive elements in or just below the viewport, plus the visible text. " +
                    "Element numbers stay valid on the same page. read returns the full page text in chunks (offset). " +
                    "screenshot returns an image of the viewport; click also takes x/y in its pixels. Pages use a desktop layout by default; layout switches to the phone version, which reloads the page and invalidates element numbers and screenshot coordinates. " +
                    "Only http(s) pages; downloads, popups and file uploads are blocked.",
            ) {
                schema(required = listOf("action")) {
                    enumProp("action", BrowserRequest.ACTIONS, "What to do.")
                    prop("url", "string", "open: the address (https:// is assumed when missing).")
                    prop(
                        "element",
                        "integer",
                        "click / type: element number from the latest page view. scroll: scroll this element into view.",
                    )
                    prop(
                        "x",
                        "integer",
                        "click: x in screenshot pixels, with y, when the element is not listed.",
                    )
                    prop("y", "integer", "click: y in screenshot pixels.")
                    prop(
                        "text",
                        "string",
                        "type: text that replaces the field's content (for a select: the option to pick). wait: wait until this text appears.",
                    )
                    prop("submit", "boolean", "type: press Enter afterwards (submits the form).")
                    enumProp(
                        "direction",
                        listOf("up", "down"),
                        "scroll: page direction, default down.",
                    )
                    enumProp(
                        "layout",
                        BrowserLayout.IDS,
                        "open / reload: page layout. open without it uses the user's setting (desktop unless they changed it); reload without it keeps the current one.",
                    )
                    prop("offset", "integer", "read: character offset to continue from.")
                    prop(
                        "ms",
                        "integer",
                        "wait: milliseconds (default 1000; with text it is the timeout, default 10000; max 15000).",
                    )
                }
            },
        )

    override fun call(call: CallContext, name: String, input: JsonObject): JsonObject =
        AgentBrowser.execute(call.context, input)

    override fun title(name: String, input: JsonObject): String = BrowserRequest.title(input)
}
