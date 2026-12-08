package com.dzshzx.zeta.ui.settings

import android.app.Application
import android.content.ComponentName
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.ui.SlideInPageStack
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.rules.ExternalResource
import org.junit.rules.RuleChain
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class SettingsSubPageStackTest {
    private val register =
        object : ExternalResource() {
            override fun before() {
                val app = ApplicationProvider.getApplicationContext<Application>()
                Shadows.shadowOf(app.packageManager)
                    .addActivityIfNotPresent(ComponentName(app, ComponentActivity::class.java))
            }
        }
    private val compose = createAndroidComposeRule<ComponentActivity>()

    @get:Rule val rules: RuleChain = RuleChain.outerRule(register).around(compose)

    @Test
    fun stackSaverSurvivesSingleAndMultiEntryRestoration() {
        val restoration = StateRestorationTester(compose)
        var current: List<SettingsSubPage> = emptyList()
        var setStack: (List<SettingsSubPage>) -> Unit = {}
        restoration.setContent {
            var stack by
                rememberSaveable(stateSaver = SettingsSubPageStackSaver) {
                    mutableStateOf<List<SettingsSubPage>>(emptyList())
                }
            current = stack
            setStack = { stack = it }
        }

        // 单元素列表（listOf 返回 SingletonList）恢复时不能崩
        compose.runOnIdle { setStack(listOf(SettingsSubPage.RemoteHosts)) }
        restoration.emulateSavedInstanceStateRestore()
        compose.runOnIdle { assertEquals(listOf(SettingsSubPage.RemoteHosts), current) }

        compose.runOnIdle {
            setStack(listOf(SettingsSubPage.RemoteHosts, SettingsSubPage.SshKeys))
        }
        restoration.emulateSavedInstanceStateRestore()
        compose.runOnIdle {
            assertEquals(listOf(SettingsSubPage.RemoteHosts, SettingsSubPage.SshKeys), current)
        }
    }

    @Test
    fun hostPreservesUnderlyingStateAndPopsTopOnBack() {
        var pages by mutableStateOf(listOf(SettingsSubPage.RemoteHosts))
        var remoteHostsInitCount = 0
        val lowerBackHits = mutableListOf<SettingsSubPage>()
        compose.setContent {
            SlideInPageStack(
                pages = pages,
                onBack = { pages = popSettingsSubPage(pages) },
            ) { page ->
                Box(Modifier.fillMaxSize()) {
                    if (page == SettingsSubPage.RemoteHosts) {
                        // 验证压入 SshKeys 再弹出后，RemoteHosts 的局部状态保留不重建
                        remember {
                            remoteHostsInitCount += 1
                            mutableIntStateOf(remoteHostsInitCount)
                        }
                        BackHandler { lowerBackHits += page }
                    }
                }
            }
        }
        compose.waitForIdle()
        assertEquals(1, remoteHostsInitCount)

        compose.runOnIdle { pages = pushSettingsSubPage(pages, SettingsSubPage.SshKeys) }
        compose.waitForIdle()
        assertEquals(listOf(SettingsSubPage.RemoteHosts, SettingsSubPage.SshKeys), pages)

        // 栈顶是 SshKeys：按返回只出栈 SshKeys，不触发底下 RemoteHosts 的 BackHandler
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(listOf(SettingsSubPage.RemoteHosts), pages)
        assertEquals(emptyList<SettingsSubPage>(), lowerBackHits)
        assertEquals(1, remoteHostsInitCount)

        // 此时栈顶回到 RemoteHosts：返回键由它处理
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        assertEquals(listOf(SettingsSubPage.RemoteHosts), lowerBackHits)
    }
}
