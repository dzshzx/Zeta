package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.FixMethodOrder
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.junit.runners.MethodSorters
import org.robolectric.RobolectricTestRunner

/** 上一个用例登记的 [ZetaRuntime] 不留到下一个用例（清空见 [com.dzshzx.zeta.ZetaTestApplication]）。两个用例按名字顺序在同一个进程里跑。 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@FixMethodOrder(MethodSorters.NAME_ASCENDING)
class ZetaRuntimeIsolationTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()

    @Test
    fun a_leavesARuntimeBehind() {
        testRuntime(
            app,
            transport = InMemoryHubTransport(),
            keyFactory = { Fixtures.sshKey },
            keyStore = MemorySshKeyStore(),
            registerProcess = true,
        )
        assertNotNull(ZetaRuntime.ifCreated())
    }

    @Test
    fun b_nextTestStartsWithoutIt() {
        assertNull("上一个用例登记的运行时留到了这个用例里", ZetaRuntime.ifCreated())
    }
}
