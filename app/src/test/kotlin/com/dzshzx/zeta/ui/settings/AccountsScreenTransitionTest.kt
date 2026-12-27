package com.dzshzx.zeta.ui.settings

import android.os.Looper
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performSemanticsAction
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.LoginState
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.core.hub.HubAccountsPatch
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.AccountLoginWire
import com.dzshzx.zeta.core.hub.wire.AccountRowWire
import com.dzshzx.zeta.core.hub.wire.AccountsWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.RelayRowWire
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalPageLeaving
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.Shadows.shadowOf

class AccountsScreenTransitionTest : ComposeUiTest() {
    private val transports = mutableListOf<InMemoryHubTransport>()

    @After
    fun cleanUpTransports() {
        transports.forEach { transport ->
            try {
                transport.shutdown()
            } catch (_: Throwable) {}
        }
        transports.clear()
    }

    private fun encodeAccounts(wire: AccountsWire): JsonObject =
        HubWireJson.encodeObject(AccountsWire.serializer(), wire)

    private fun settle(runtime: ZetaRuntime) {
        compose.waitForIdle()
        runtime.bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
        runtime.bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
    }

    @Test
    fun addingAndEditingGuardsEnforceMutualExclusion() {
        val target = OpenTarget(openId = 1, id = "gw")

        assertTrue(canOpenAddAccount(adding = false, editing = null))
        assertTrue(canOpenEditRelay(adding = false, editing = null))

        assertFalse(canOpenAddAccount(adding = true, editing = null))
        assertFalse(canOpenEditRelay(adding = true, editing = null))

        assertFalse(canOpenAddAccount(adding = false, editing = target))
        assertFalse(canOpenEditRelay(adding = false, editing = target))

        assertFalse(canOpenAddAccount(adding = true, editing = target))
        assertFalse(canOpenEditRelay(adding = true, editing = target))
    }

    @Test
    fun prepareLoginAsyncCallbackDoesNotOpenLoginWhenRelayEditorOpenedFirst() {
        val entered = AtomicReference<CountDownLatch?>(null)
        val release = AtomicReference<CountDownLatch?>(null)
        val baseWire =
            AccountsWire(
                loaded = true,
                relays =
                    listOf(
                        RelayRowWire(
                            name = "gw",
                            baseUrl = "https://relay.example.com",
                            hasKey = true,
                            keyEditable = true,
                        ),
                    ),
            )
        val transport =
            InMemoryHubTransport().onCall("accounts") {
                entered.get()?.countDown()
                release.get()?.await(5, TimeUnit.SECONDS)
                encodeAccounts(baseWire)
            }
        transports += transport

        val runtime = Fixtures.readyRuntime(app, transport = transport)
        var outerBackCount = 0
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    AccountsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = { outerBackCount += 1 },
                    )
                }
            }
        }
        settle(runtime)
        compose.onNodeWithText(Strings.settingsAccountsAdd()).assertExists()
        compose.onNodeWithText(Strings.settingsRelaysAdd()).assertExists()

        // 挂起 prepareLogin 的异步 accounts 刷新
        val prepareEntered = CountDownLatch(1)
        val prepareRelease = CountDownLatch(1)
        entered.set(prepareEntered)
        release.set(prepareRelease)

        compose.onNodeWithText(Strings.settingsAccountsAdd()).performClick()
        assertTrue(prepareEntered.await(5, TimeUnit.SECONDS))

        // 模拟中枢下发 working=null 补丁后用户抢先打开中转编辑页
        val service = runtime.accounts.accounts(Fixtures.workstation.id)
        compose.runOnUiThread {
            service.applyHubPatch(
                HubAccountsPatch(
                    loaded = true,
                    state = service.state,
                    working = null,
                    problem = null,
                    loginUrl = null,
                    loginNotice = null,
                    relay = null,
                    quota = null,
                ),
            )
        }
        compose.waitForIdle()

        compose.onNodeWithText(Strings.settingsRelaysAdd()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.relayBaseUrl()).assertExists()

        // 放行 prepareLogin 异步回调：editing != null 必须阻止 adding = true
        entered.set(null)
        release.set(null)
        prepareRelease.countDown()
        settle(runtime)

        compose.onNodeWithText(Strings.relayBaseUrl()).assertExists()
        compose.onAllNodesWithText(Strings.setupLoginStart()).assertCountEquals(0)

        // 返回只关闭中转编辑页，底下不得藏着登录页，也不得穿透到外层
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        settle(runtime)
        assertEquals(0, outerBackCount)
        compose.onAllNodesWithText(Strings.relayBaseUrl()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.setupLoginStart()).assertCountEquals(0)
        compose.onNodeWithText(Strings.settingsAccountsAdd()).assertExists()
    }

    @Test
    fun loginSlideInPageBackCancelsActiveLoginFlowAndReturnsToAccounts() {
        val reply = AtomicReference(encodeAccounts(AccountsWire(loaded = true)))
        val transport =
            InMemoryHubTransport()
                .onCall("accounts") { reply.get() }
                .onCall("accounts.login") {
                    reply.set(
                        encodeAccounts(
                            AccountsWire(
                                loaded = true,
                                login =
                                    AccountLoginWire(
                                        url = "https://auth.example.com/oauth?code=true",
                                    ),
                            ),
                        ),
                    )
                    JsonObject(emptyMap())
                }
                .onCall("accounts.cancel") {
                    reply.set(encodeAccounts(AccountsWire(loaded = true)))
                    JsonObject(emptyMap())
                }
        transports += transport

        val runtime = Fixtures.readyRuntime(app, transport = transport)
        var outerBackCount = 0
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    AccountsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = { outerBackCount += 1 },
                    )
                }
            }
        }
        settle(runtime)

        compose.onNodeWithText(Strings.settingsAccountsAdd()).performClick()
        settle(runtime)
        compose.onNodeWithText(Strings.setupLoginStart()).assertExists()

        compose.onNodeWithText(Strings.setupLoginStart()).performClick()
        settle(runtime)
        val service = runtime.accounts.accounts(Fixtures.workstation.id)
        assertTrue(service.login.state is LoginState.WaitingCode)
        compose.onNodeWithText(Strings.setupLoginStep1()).assertExists()

        // 通过 SlideInPage 自身 onBack 触发系统返回：必须取消登录并收起登录页，不穿透外层
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        settle(runtime)
        assertEquals(0, outerBackCount)
        assertEquals(LoginState.Idle, service.login.state)
        assertEquals(1, transport.calls("accounts.cancel").size)
        compose.onAllNodesWithText(Strings.setupLoginStep1()).assertCountEquals(0)
        compose.onNodeWithText(Strings.settingsAccountsAdd()).assertExists()
    }

    @Test
    fun relayOverlayOccludesUnderlyingQuotaPollingAndResumesAfterBack() {
        val transport =
            InMemoryHubTransport().onCall("accounts") {
                encodeAccounts(AccountsWire(loaded = true))
            }
        transports += transport

        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.bridge.accounts.setForeground(true)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    AccountsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                    )
                }
            }
        }
        settle(runtime)

        // 打开中转编辑页后，底层 MiuixPage 被 ProvidePageOcclusion 遮挡，暂停 KeepQuotaCurrent 轮询
        compose.onNodeWithText(Strings.settingsRelaysAdd()).performClick()
        settle(runtime)
        compose.onNodeWithText(Strings.relayBaseUrl()).assertExists()

        transport.clearCalls()
        compose.mainClock.advanceTimeBy(125_000L)
        settle(runtime)
        assertEquals(0, transport.calls("accounts").size)

        // 关闭中转编辑页后，底层解除遮挡并恢复周期轮询
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        settle(runtime)
        compose.onAllNodesWithText(Strings.relayBaseUrl()).assertCountEquals(0)

        transport.clearCalls()
        compose.mainClock.advanceTimeBy(65_000L)
        settle(runtime)
        assertTrue(transport.calls("accounts").isNotEmpty())
    }

    @Test
    fun prepareLoginAsyncCallbackBlockedWhenPageBecomesLeavingAndAfterReenter() {
        val entered = AtomicReference<CountDownLatch?>(null)
        val release = AtomicReference<CountDownLatch?>(null)
        val baseWire = AccountsWire(loaded = true)
        val transport =
            InMemoryHubTransport().onCall("accounts") {
                entered.get()?.countDown()
                release.get()?.await(5, TimeUnit.SECONDS)
                encodeAccounts(baseWire)
            }
        transports += transport

        val runtime = Fixtures.readyRuntime(app, transport = transport)
        var leaving by mutableStateOf(false)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    CompositionLocalProvider(LocalPageLeaving provides leaving) {
                        AccountsScreen(
                            backend = Fixtures.workstation.id,
                            onBack = {},
                        )
                    }
                }
            }
        }
        settle(runtime)

        // 1. prepareLogin 在途期间进入退场态（LocalPageLeaving = true），回调落地不得拉起 LoginScreen
        val entered1 = CountDownLatch(1)
        val release1 = CountDownLatch(1)
        entered.set(entered1)
        release.set(release1)

        compose.onNodeWithText(Strings.settingsAccountsAdd()).performClick()
        assertTrue(entered1.await(5, TimeUnit.SECONDS))

        leaving = true
        compose.waitForIdle()

        entered.set(null)
        release.set(null)
        release1.countDown()
        settle(runtime)

        compose.onAllNodesWithText(Strings.setupLoginStart()).assertCountEquals(0)

        // 离场态下入口直接被 !latestLeaving 拦截，不打开中转编辑页也不新发 prepareLogin
        transport.clearCalls()
        compose
            .onNodeWithText(Strings.settingsRelaysAdd())
            .performSemanticsAction(SemanticsActions.OnClick)
        compose
            .onNodeWithText(Strings.settingsAccountsAdd())
            .performSemanticsAction(SemanticsActions.OnClick)
        settle(runtime)
        compose.onAllNodesWithText(Strings.relayBaseUrl()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.setupLoginStart()).assertCountEquals(0)
        assertEquals(0, transport.calls("accounts").size)

        // 2. prepareLogin 在途期间触发离场后又退场中途重进（leaving true -> false），旧 epoch 已被 SideEffect 同步作废
        leaving = false
        settle(runtime)

        val entered2 = CountDownLatch(1)
        val release2 = CountDownLatch(1)
        entered.set(entered2)
        release.set(release2)

        compose.onNodeWithText(Strings.settingsAccountsAdd()).performClick()
        assertTrue(entered2.await(5, TimeUnit.SECONDS))

        leaving = true
        compose.waitForIdle()
        leaving = false
        compose.waitForIdle()

        entered.set(null)
        release.set(null)
        release2.countDown()
        settle(runtime)

        compose.onAllNodesWithText(Strings.setupLoginStart()).assertCountEquals(0)
    }

    @Test
    fun prepareLoginAsyncCallbackBlockedAfterDisposeOrHarnessSwitch() {
        val holdHarness = AtomicReference<String?>(null)
        val entered = AtomicReference<CountDownLatch?>(null)
        val release = AtomicReference<CountDownLatch?>(null)
        val baseWire = AccountsWire(loaded = true)
        val transport =
            InMemoryHubTransport().onCall("accounts") { params ->
                val reqHarness = (params["harness"] as? JsonPrimitive)?.content
                if (reqHarness != null && reqHarness == holdHarness.get()) {
                    entered.get()?.countDown()
                    release.get()?.await(5, TimeUnit.SECONDS)
                }
                encodeAccounts(baseWire)
            }
        transports += transport

        val runtime = Fixtures.readyRuntime(app, transport = transport)
        var mounted by mutableStateOf(true)
        var harness by mutableStateOf(Harnesses.DEFAULT)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    if (mounted) {
                        AccountsScreen(
                            backend = Fixtures.workstation.id,
                            onBack = {},
                            harness = harness,
                        )
                    }
                }
            }
        }
        settle(runtime)

        // 1. 切换 harness 触发 DisposableEffect(backend, harness) onDispose，作废旧工具在途 prepareLogin
        val switchEntered = CountDownLatch(1)
        val switchRelease = CountDownLatch(1)
        holdHarness.set(Harnesses.DEFAULT)
        entered.set(switchEntered)
        release.set(switchRelease)

        compose.onNodeWithText(Strings.settingsAccountsAdd()).performClick()
        assertTrue(switchEntered.await(5, TimeUnit.SECONDS))

        harness = Harnesses.CODEX
        compose.waitForIdle()

        holdHarness.set(null)
        entered.set(null)
        release.set(null)
        switchRelease.countDown()
        settle(runtime)

        compose.onAllNodesWithText(Strings.setupLoginStart()).assertCountEquals(0)
        compose
            .onAllNodesWithText(Strings.chatSignIn(Harnesses.desc(Harnesses.CODEX).short))
            .assertCountEquals(0)

        // 2. 组件彻底离树后旧回调落地：epoch 已在 onDispose 递增拦截，重挂后不误弹 LoginScreen
        val disposeEntered = CountDownLatch(1)
        val disposeRelease = CountDownLatch(1)
        holdHarness.set(Harnesses.CODEX)
        entered.set(disposeEntered)
        release.set(disposeRelease)

        compose.onNodeWithText(Strings.settingsAccountsAdd()).performClick()
        assertTrue(disposeEntered.await(5, TimeUnit.SECONDS))

        mounted = false
        compose.waitForIdle()

        holdHarness.set(null)
        entered.set(null)
        release.set(null)
        disposeRelease.countDown()
        settle(runtime)

        compose.onAllNodesWithText(Strings.setupLoginStart()).assertCountEquals(0)

        mounted = true
        settle(runtime)
        compose.onNodeWithText(Strings.settingsAccountsAdd()).assertExists()
        compose.onAllNodesWithText(Strings.setupLoginStart()).assertCountEquals(0)
    }

    @Test
    fun prepareLoginAsyncCallbackBlockedAfterRelayOpenedAndClosed() {
        val entered = AtomicReference<CountDownLatch?>(null)
        val release = AtomicReference<CountDownLatch?>(null)
        val baseWire = AccountsWire(loaded = true)
        val transport =
            InMemoryHubTransport().onCall("accounts") {
                entered.get()?.countDown()
                release.get()?.await(5, TimeUnit.SECONDS)
                encodeAccounts(baseWire)
            }
        transports += transport

        val runtime = Fixtures.readyRuntime(app, transport = transport)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    AccountsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                    )
                }
            }
        }
        settle(runtime)

        val prepareEntered = CountDownLatch(1)
        val prepareRelease = CountDownLatch(1)
        entered.set(prepareEntered)
        release.set(prepareRelease)

        compose.onNodeWithText(Strings.settingsAccountsAdd()).performClick()
        assertTrue(prepareEntered.await(5, TimeUnit.SECONDS))

        // 中枢推送 working=null 后用户先开后关 RelayScreen，使 editing 重新回到 null
        val service = runtime.accounts.accounts(Fixtures.workstation.id)
        compose.runOnUiThread {
            service.applyHubPatch(
                HubAccountsPatch(
                    loaded = true,
                    state = service.state,
                    working = null,
                    problem = null,
                    loginUrl = null,
                    loginNotice = null,
                    relay = null,
                    quota = null,
                ),
            )
        }
        compose.waitForIdle()

        compose.onNodeWithText(Strings.settingsRelaysAdd()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.relayBaseUrl()).assertExists()

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.relayBaseUrl()).assertCountEquals(0)

        // 旧 prepareLogin 回调落地时虽然 editing == null，但 epoch 已被 onEdit 作废，绝不误弹 LoginScreen
        entered.set(null)
        release.set(null)
        prepareRelease.countDown()
        settle(runtime)

        compose.onAllNodesWithText(Strings.setupLoginStart()).assertCountEquals(0)
        compose.onNodeWithText(Strings.settingsAccountsAdd()).assertExists()
    }

    @Test
    fun prepareLoginAsyncCallbackBlockedAfterAccountActionEntry() {
        val entered = AtomicReference<CountDownLatch?>(null)
        val release = AtomicReference<CountDownLatch?>(null)
        val current =
            AccountRowWire(
                name = "alice",
                email = "alice@example.com",
                current = true,
            )
        val baseWire =
            AccountsWire(
                loaded = true,
                currentAccount = current,
                accounts = listOf(current),
            )
        val transport =
            InMemoryHubTransport().onCall("accounts") {
                entered.get()?.countDown()
                release.get()?.await(5, TimeUnit.SECONDS)
                encodeAccounts(baseWire)
            }
        transports += transport

        val runtime = Fixtures.readyRuntime(app, transport = transport)
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    AccountsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = {},
                    )
                }
            }
        }
        settle(runtime)

        val prepareEntered = CountDownLatch(1)
        val prepareRelease = CountDownLatch(1)
        entered.set(prepareEntered)
        release.set(prepareRelease)

        compose.onNodeWithText(Strings.settingsAccountsAdd()).performClick()
        assertTrue(prepareEntered.await(5, TimeUnit.SECONDS))

        // 中枢推送 working=null 后用户点登出入口并取消确认框，epoch 同样应作废旧 prepareLogin
        val service = runtime.accounts.accounts(Fixtures.workstation.id)
        compose.runOnUiThread {
            service.applyHubPatch(
                HubAccountsPatch(
                    loaded = true,
                    state = service.state,
                    working = null,
                    problem = null,
                    loginUrl = null,
                    loginNotice = null,
                    relay = null,
                    quota = null,
                ),
            )
        }
        compose.waitForIdle()

        compose.onNodeWithText(Strings.setupLogout()).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.commonCancel()).performClick()
        compose.waitForIdle()

        entered.set(null)
        release.set(null)
        prepareRelease.countDown()
        settle(runtime)

        compose.onAllNodesWithText(Strings.setupLoginStart()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.setupLoginAnother()).assertCountEquals(0)
        compose
            .onAllNodesWithText(Strings.chatSignIn(Harnesses.desc(Harnesses.DEFAULT).short))
            .assertCountEquals(0)
    }

    @Test
    fun prepareLoginSupersedesEarlierPendingRequestAndClosingFirstLoginPreventsStaleReopen() {
        val entered = AtomicReference<CountDownLatch?>(null)
        val release = AtomicReference<CountDownLatch?>(null)
        val reply = AtomicReference(encodeAccounts(AccountsWire(loaded = true)))
        val transport =
            InMemoryHubTransport()
                .onCall("accounts") {
                    entered.get()?.countDown()
                    release.get()?.await(5, TimeUnit.SECONDS)
                    reply.get()
                }
                .onCall("accounts.login") {
                    reply.set(
                        encodeAccounts(
                            AccountsWire(
                                loaded = true,
                                login =
                                    AccountLoginWire(
                                        url = "https://auth.example.com/oauth?code=true",
                                    ),
                            ),
                        ),
                    )
                    JsonObject(emptyMap())
                }
                .onCall("accounts.cancel") {
                    reply.set(encodeAccounts(AccountsWire(loaded = true)))
                    JsonObject(emptyMap())
                }
        transports += transport

        val runtime = Fixtures.readyRuntime(app, transport = transport)
        var outerBackCount = 0
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    AccountsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = { outerBackCount += 1 },
                    )
                }
            }
        }
        settle(runtime)

        // 发起首次 prepareLogin 并挂起
        val firstEntered = CountDownLatch(1)
        val firstRelease = CountDownLatch(1)
        entered.set(firstEntered)
        release.set(firstRelease)

        compose.onNodeWithText(Strings.settingsAccountsAdd()).performClick()
        assertTrue(firstEntered.await(5, TimeUnit.SECONDS))

        // 中枢推送 working=null 解锁后重复点击添加，生成新 epoch 并将第 2 次请求排入 readLane
        val service = runtime.accounts.accounts(Fixtures.workstation.id)
        compose.runOnUiThread {
            service.applyHubPatch(
                HubAccountsPatch(
                    loaded = true,
                    state = service.state,
                    working = null,
                    problem = null,
                    loginUrl = null,
                    loginNotice = null,
                    relay = null,
                    quota = null,
                ),
            )
        }
        compose.waitForIdle()

        compose.onNodeWithText(Strings.settingsAccountsAdd()).performClick()
        compose.waitForIdle()

        // 放行第 1 次请求同时挂住第 2 次请求：旧请求回调落地时 epoch 已过期，绝不提前打开首个 LoginScreen
        val secondEntered = CountDownLatch(1)
        val secondRelease = CountDownLatch(1)
        entered.set(secondEntered)
        release.set(secondRelease)
        firstRelease.countDown()

        assertTrue(secondEntered.await(5, TimeUnit.SECONDS))
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
        compose.onAllNodesWithText(Strings.setupLoginStart()).assertCountEquals(0)

        // 放行第 2 次请求后仅打开一次 LoginScreen；开始登录并点顶栏返回（dismissAdding）收起并取消登录
        entered.set(null)
        release.set(null)
        secondRelease.countDown()
        settle(runtime)

        compose.onNodeWithText(Strings.setupLoginStart()).assertExists()
        compose.onNodeWithText(Strings.setupLoginStart()).performClick()
        settle(runtime)
        assertTrue(service.login.state is LoginState.WaitingCode)

        compose.onAllNodes(hasContentDescription(Strings.commonBack())).onLast().performClick()
        settle(runtime)
        assertEquals(0, outerBackCount)
        assertEquals(LoginState.Idle, service.login.state)
        assertEquals(1, transport.calls("accounts.cancel").size)
        compose.onAllNodesWithText(Strings.setupLoginStep1()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.setupLoginStart()).assertCountEquals(0)
        compose.onNodeWithText(Strings.settingsAccountsAdd()).assertExists()
    }

    @Test
    fun relayOverlaySurvivesSavedInstanceStateRestoration() {
        val transport =
            InMemoryHubTransport().onCall("accounts") {
                encodeAccounts(AccountsWire(loaded = true))
            }
        transports += transport

        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val restoration = StateRestorationTester(compose)
        var outerBackCount = 0
        restoration.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    AccountsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = { outerBackCount += 1 },
                    )
                }
            }
        }
        settle(runtime)

        compose.onNodeWithText(Strings.settingsRelaysAdd()).performClick()
        settle(runtime)
        compose.onNodeWithText(Strings.relayBaseUrl()).assertExists()

        restoration.emulateSavedInstanceStateRestore()
        settle(runtime)
        compose.onNodeWithText(Strings.relayBaseUrl()).assertExists()

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        settle(runtime)
        assertEquals(0, outerBackCount)
        compose.onAllNodesWithText(Strings.relayBaseUrl()).assertCountEquals(0)
        compose.onNodeWithText(Strings.settingsAccountsAdd()).assertExists()
    }
}

class AccountsScreenTransitionMotionTest : ComposeUiTest(motionScale = 1f) {
    private val transports = mutableListOf<InMemoryHubTransport>()

    @After
    fun cleanUpTransports() {
        transports.forEach { transport ->
            try {
                transport.shutdown()
            } catch (_: Throwable) {}
        }
        transports.clear()
    }

    private fun encodeAccounts(wire: AccountsWire): JsonObject =
        HubWireJson.encodeObject(AccountsWire.serializer(), wire)

    private fun flushUi(runtime: ZetaRuntime) {
        compose.waitForIdle()
        runtime.bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
    }

    private fun step(runtime: ZetaRuntime, ms: Long) {
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(ms)
        runtime.bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
    }

    private fun settleMotion(runtime: ZetaRuntime) {
        step(runtime, 1_200L)
        step(runtime, 32L)
    }

    @Test
    fun openingLoginMidRelayExitKeepsLoginActiveAndBackCancelsLogin() {
        val reply = AtomicReference(encodeAccounts(AccountsWire(loaded = true)))
        val transport =
            InMemoryHubTransport()
                .onCall("accounts") { reply.get() }
                .onCall("accounts.login") {
                    reply.set(
                        encodeAccounts(
                            AccountsWire(
                                loaded = true,
                                login =
                                    AccountLoginWire(
                                        url = "https://auth.example.com/oauth?code=true",
                                    ),
                            ),
                        ),
                    )
                    JsonObject(emptyMap())
                }
                .onCall("accounts.cancel") {
                    reply.set(encodeAccounts(AccountsWire(loaded = true)))
                    JsonObject(emptyMap())
                }
        transports += transport

        val runtime = Fixtures.readyRuntime(app, transport = transport)
        var outerBackCount = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    AccountsScreen(
                        backend = Fixtures.workstation.id,
                        onBack = { outerBackCount += 1 },
                    )
                }
            }
        }
        flushUi(runtime)
        settleMotion(runtime)
        compose.onNodeWithText(Strings.settingsAccountsAdd()).assertExists()
        compose.onNodeWithText(Strings.settingsRelaysAdd()).assertExists()

        // 1. 打开 RelayScreen 并等待进场动画静止
        compose.onNodeWithText(Strings.settingsRelaysAdd()).performClick()
        settleMotion(runtime)
        compose.onNodeWithText(Strings.relayBaseUrl()).assertExists()

        // 2. 按返回关闭 RelayScreen，仅推进 32ms 进入退场动画中段（RelayScreen 仍在组合树中退场）
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        step(runtime, 32L)
        assertEquals(0, outerBackCount)
        compose.onNodeWithText(Strings.relayBaseUrl()).assertExists()

        // 3. RelayScreen 退场中段触发添加账号：常驻 SlideInPageStack 将 Login 置于退出中的 Relay 之上
        compose
            .onNodeWithText(Strings.settingsAccountsAdd())
            .performSemanticsAction(SemanticsActions.OnClick)
        flushUi(runtime)
        step(runtime, 16L)
        compose.onNodeWithText(Strings.relayBaseUrl()).assertExists()
        compose.onNodeWithText(Strings.setupLoginStart()).assertExists()

        // 4. 在 RelayScreen 仍处于退场中段时启动登录并按系统返回：前景 Login 不被反向导航隔离，也不被旧页退场守门吞掉
        compose
            .onNodeWithText(Strings.setupLoginStart())
            .performSemanticsAction(SemanticsActions.OnClick)
        flushUi(runtime)
        step(runtime, 16L)
        val service = runtime.accounts.accounts(Fixtures.workstation.id)
        assertTrue(service.login.state is LoginState.WaitingCode)
        compose.onNodeWithText(Strings.relayBaseUrl()).assertExists()
        compose.onNodeWithText(Strings.setupLoginStep1()).assertExists()

        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        flushUi(runtime)
        assertEquals(0, outerBackCount)
        assertEquals(LoginState.Idle, service.login.state)
        assertEquals(1, transport.calls("accounts.cancel").size)

        // 5. 退场动画全部收尾后回到干净的 AccountsScreen，不残留两层子页且不穿透外层
        settleMotion(runtime)
        assertEquals(0, outerBackCount)
        compose.onAllNodesWithText(Strings.setupLoginStep1()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.setupLoginStart()).assertCountEquals(0)
        compose.onAllNodesWithText(Strings.relayBaseUrl()).assertCountEquals(0)
        compose.onNodeWithText(Strings.settingsAccountsAdd()).assertExists()
    }
}
