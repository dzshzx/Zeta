package com.dzshzx.zeta.ui.settings

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.testDeviceHarness
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HostProblemTest {
    // 刚删掉的远程主机（页面退场动画期间还在画）：手机的 Linux 环境就绪时，也不能把本机的 Linux 用户名当成这台的状态
    @Test
    fun removedRemoteHostIsNotReportedAsThePhone() {
        val app = ApplicationProvider.getApplicationContext<Application>()
        testDeviceHarness(app).use { harness ->
            assertEquals(
                HostState(Strings.settingsHomeDisconnected()),
                hostProblem(
                    deviceSettings = harness.deviceSettings,
                    backend = "removed-host",
                    setup = SetupState.Ready,
                    linuxUser = Fixtures.env.user,
                ),
            )
        }
    }
}
