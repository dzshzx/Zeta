package com.dzshzx.zeta.ui.components

import org.junit.Assert.assertEquals
import org.junit.Test

class AgentAvatarTest {
    @Test
    fun sameIdentityAsDesktop() {
        assertEquals(18, agentAvatarIndex("actor-5"))
        assertEquals(11, agentAvatarIndex("检查🪐"))
        assertEquals(12, agentAvatarIndex("agent_7ffe386d-bd62-4320-8a81-90b3cb933bb2"))
    }
}
