package com.dzshzx.zeta.ui.settings

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.SetupState
import com.dzshzx.zeta.core.testDeviceHarness
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.Fixtures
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
