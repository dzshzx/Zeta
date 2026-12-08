package com.dzshzx.zeta.ui.settings

import android.app.Application
import android.content.ComponentName
import androidx.activity.ComponentActivity
import androidx.compose.foundation.layout.Column
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performSemanticsAction
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.diag.HubExit
import com.dzshzx.zeta.core.diag.HubExitLog
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Rule
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.rules.ExternalResource
import org.junit.rules.RuleChain
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.annotation.Config

/**
 * 诊断页「zeta-hub 子进程」一组照退出记录列出累计退出、连续启动失败和每一次退出的进程号，点开一次退出的详情有退出码。 记录怎么算由
 * ZetaHubClientTest、HubExitsTest 管。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class HubExitsPageTest {
    private val register =
        object : ExternalResource() {
            override fun before() {
                val app = ApplicationProvider.getApplicationContext<Application>()
                Shadows.shadowOf(app.packageManager)
                    .addActivityIfNotPresent(ComponentName(app, ComponentActivity::class.java))
            }
        }
    private val compose = createComposeRule()

    @get:Rule val rules: RuleChain = RuleChain.outerRule(register).around(compose)

    private val now = System.currentTimeMillis()

    /** 一次运行满门槛后被 kill -9，接着三次起来很快就被 kill -9（连续启动失败到 3 次）。 */
    private val log =
        HubExitLog().apply {
            record(HubExit(now - 60_000, 4123, 45_000, 137, false, true, "", ""))
            listOf(4200L, 4300L, 4400L).forEachIndexed { i, pid ->
                failed(HubExit(now - 30_000 + i * 1_000L, pid, 2_000, 137, false, true, "", ""))
            }
        }

    @Test
    fun groupListsCountsAndPidsAndDetailShowsTheExitCode() {
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                var open by remember { mutableStateOf<HubExit?>(null) }
                val shown = open
                if (shown == null) Column { HubExitsGroup(log.snapshot()) { open = it } }
                else HubExitPage(shown, onBack = { open = null })
            }
        }
        compose.onNodeWithText("zeta-hub 子进程").assertExists()
        compose.onNodeWithText("累计退出").assertExists()
        compose.onNodeWithText("4 次").assertExists()
        compose.onNodeWithText("连续启动失败").assertExists()
        compose.onNodeWithText("3 次").assertExists()
        listOf(4123, 4200, 4300, 4400).forEach {
            compose.onNode(hasText("PID $it", substring = true)).assertExists()
        }

        compose
            .onNode(hasText("PID 4123", substring = true))
            .performSemanticsAction(SemanticsActions.OnClick)
        compose.onNodeWithText("退出码").assertExists()
        compose.onNodeWithText("137").assertExists()
        compose.onNodeWithText("4123").assertExists()
    }
}
