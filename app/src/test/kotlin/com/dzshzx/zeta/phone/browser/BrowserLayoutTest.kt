package com.dzshzx.zeta.phone.browser

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class BrowserLayoutTest {
    @Test
    fun desktopAgentDropsThePhoneAndWebViewMarks() {
        val original =
            "Mozilla/5.0 (Linux; Android 17; Pixel 9 Build/AB12; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/150.0.7500.12 Mobile Safari/537.36"
        assertEquals(
            "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/150.0.7500.12 Safari/537.36",
            BrowserLayout.Desktop.agent(original),
        )
        assertNull("手机版就用自带的标识", BrowserLayout.Mobile.agent(original))
    }

    @Test
    fun namesRoundTrip() {
        assertEquals(BrowserLayout.Desktop, BrowserLayout.of("Desktop"))
        assertNull(BrowserLayout.of("tablet"))
        assertNull(BrowserLayout.of(null as String?))
    }
}
