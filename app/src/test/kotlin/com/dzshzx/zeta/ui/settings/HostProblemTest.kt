package com.dzshzx.zeta.ui.settings

import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import com.dzshzx.zeta.shots.ShotTest
import org.junit.Assert.assertEquals
import org.junit.Test

class HostProblemTest : ShotTest() {
    // 刚删掉的远程主机（页面退场动画期间还在画）：手机的 Linux 环境就绪时，也不能把本机的 Linux 用户名当成这台的状态
    @Test
    fun removedRemoteHostIsNotReportedAsThePhone() {
        val hub = Fixtures.readyHub(app)
        assertEquals(
            HostState(Strings.settingsHomeDisconnected()),
            hostProblem(hub, "removed-host"),
        )
    }
}
