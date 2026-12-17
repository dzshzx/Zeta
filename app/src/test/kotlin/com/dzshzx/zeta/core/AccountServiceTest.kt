package com.dzshzx.zeta.core

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.hub.HubBridge
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.hub.wire.AccountLoginWire
import com.dzshzx.zeta.core.hub.wire.AccountRowWire
import com.dzshzx.zeta.core.hub.wire.AccountsWire
import com.dzshzx.zeta.core.hub.wire.HubWireJson
import com.dzshzx.zeta.core.hub.wire.RelayRowWire
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37])
class AccountServiceTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private lateinit var transport: InMemoryHubTransport
    private lateinit var bridge: HubBridge
    private lateinit var service: AccountService

    @Volatile private var accountsReply: JsonObject = encodeAccounts(AccountsWire(loaded = true))

    @Before
    fun setUp() {
        transport =
            InMemoryHubTransport()
                .setSnapshot(
                    com.dzshzx.zeta.core.hub.wire.StateWire(
                        seq = 1L,
                        backend = "r-1",
                        devices =
                            listOf(
                                com.dzshzx.zeta.core.hub.wire.DeviceWire(
                                    id = "r-1",
                                    customName = "工作站",
                                    target = "me@dev-box",
                                    home = "/home/u",
                                    defaultCwd = "/home/u",
                                ),
                            ),
                    ),
                )
        transport.onCall("accounts") { accountsReply }
        val settings = Settings.of(app)
        val deviceSettings =
            DeviceSettingsStore(settings = settings).also {
                it.updateRemoteHosts(
                    listOf(RemoteHost("r-1", "工作站", "me@dev-box", "/home/u", "/home/u")),
                )
            }
        val accounts = AccountsStore(deviceSettings = deviceSettings, bridgeProvider = { bridge })
        bridge =
            HubBridge(
                deviceSettings = deviceSettings,
                accounts = accounts,
                isForeground = { true },
            ) {
                transport
            }
        bridge.bindClient(transport)
        bridge.start()
        flush()
        service = accounts.accounts("r-1")
    }

    @After
    fun tearDown() {
        bridge.close()
        transport.shutdown()
    }

    private val login: LoginFlow
        get() = service.login

    private fun flush() {
        bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
    }

    private fun encodeAccounts(
        wire: AccountsWire,
        draft: JsonObject? = null,
    ): JsonObject {
        val base = HubWireJson.encodeObject(AccountsWire.serializer(), wire)
        if (draft == null) return base
        return JsonObject(base + ("draft" to draft))
    }

    @Test
    fun addSwitchAndRemoveAccountsThroughHubBridge() {
        val rowA =
            AccountRowWire(
                name = "claude",
                email = "a@example.com",
                subscription = "max",
                current = true,
            )
        val rowB = AccountRowWire(name = "claude-b", email = "b@example.com", subscription = "max")
        val accA = ClaudeAccount("claude", "a@example.com", "", "", "max")
        val accB = ClaudeAccount("claude-b", "b@example.com", "", "", "max")
        accountsReply = encodeAccounts(AccountsWire(loaded = true, accounts = listOf(rowA)))

        service.refresh()
        flush()
        assertEquals("a@example.com", service.state?.current?.email)
        assertEquals("claude", service.state?.current?.id)

        accountsReply =
            encodeAccounts(
                AccountsWire(
                    loaded = true,
                    accounts = listOf(rowA.copy(current = false)),
                    login =
                        AccountLoginWire(
                            url = "https://claude.ai/oauth/authorize?code=true&state=fake",
                        ),
                ),
            )
        login.start()
        flush()
        assertEquals(1, transport.calls("accounts.login").size)
        val waiting = login.state as LoginState.WaitingCode
        assertEquals("https://claude.ai/oauth/authorize?code=true&state=fake", waiting.url)

        login.submit("only-half")
        flush()
        assertTrue(transport.calls("accounts.code").isEmpty())
        assertEquals(waiting.url, (login.state as LoginState.WaitingCode).url)
        assertTrue((login.state as LoginState.WaitingCode).notice!!.contains("授权码不完整"))

        accountsReply =
            encodeAccounts(
                AccountsWire(
                    loaded = true,
                    accounts = listOf(rowB.copy(current = true), rowA.copy(current = false)),
                ),
            )
        login.submit("good#code")
        flush()
        assertEquals("good#code", transport.lastCall("accounts.code")?.params?.str("code"))
        assertEquals("b@example.com", service.state?.current?.email)
        assertEquals(listOf("claude-b", "claude"), service.state!!.all.map { it.id })

        accountsReply =
            encodeAccounts(
                AccountsWire(loaded = true, accounts = listOf(rowA, rowB)),
            )
        service.switchTo(accA)
        flush()
        assertEquals("claude", transport.lastCall("accounts.switch")?.params?.str("name"))
        assertEquals("a@example.com", service.state?.current?.email)
        assertNull(service.problem)

        accountsReply = encodeAccounts(AccountsWire(loaded = true, accounts = listOf(rowA)))
        service.remove(accB)
        flush()
        assertEquals("claude-b", transport.lastCall("accounts.remove")?.params?.str("name"))
        assertTrue(service.state!!.all.none { it.id == "claude-b" })
    }

    @Test
    fun blockerAndCancelFlowPropagateFromBridge() {
        val blocker = "其他位置还运行着 1 个 Claude Code（如终端中的 claude），其中 1 个正在进行，请先退出。"
        accountsReply =
            encodeAccounts(AccountsWire(loaded = true, accounts = emptyList(), blocker = blocker))

        var opened = false
        service.prepareLogin { opened = true }
        flush()
        assertTrue("被挡着时不该打开登录页", !opened)
        assertEquals(blocker, service.problem)

        service.dismissProblem()
        flush()
        assertNull(service.problem)
        assertEquals(1, transport.calls("accounts.dismiss").size)

        accountsReply =
            encodeAccounts(
                AccountsWire(
                    loaded = true,
                    login =
                        AccountLoginWire(
                            url = "https://claude.ai/oauth/authorize?code=true&state=fake",
                        ),
                ),
            )
        login.start()
        flush()
        accountsReply = encodeAccounts(AccountsWire(loaded = true))
        login.cancel()
        flush()
        assertEquals(LoginState.Idle, login.state)
        assertEquals(1, transport.calls("accounts.cancel").size)
    }

    @Test
    fun staleLoginSavedWhileStartingIsIgnored() {
        accountsReply = encodeAccounts(AccountsWire(loaded = true, loginSaved = "codex-b"))
        login.start()
        flush()
        assertEquals(LoginState.Starting, login.state)

        accountsReply =
            encodeAccounts(
                AccountsWire(
                    loaded = true,
                    login = AccountLoginWire(url = "https://auth.openai.com/oauth/authorize?x=1"),
                ),
            )
        service.refresh()
        flush()
        assertTrue(login.state is LoginState.WaitingCode)
    }

    @Test
    fun loginOutcomeFollowsHubLoginSaved() {
        val waiting =
            encodeAccounts(
                AccountsWire(
                    loaded = true,
                    login = AccountLoginWire(url = "https://auth.openai.com/oauth/authorize?x=1"),
                ),
            )
        accountsReply = waiting
        login.start()
        flush()
        assertTrue(login.state is LoginState.WaitingCode)

        accountsReply = encodeAccounts(AccountsWire(loaded = true))
        service.refresh()
        flush()
        assertEquals(LoginState.Idle, login.state)

        accountsReply = waiting
        login.start()
        flush()
        accountsReply = encodeAccounts(AccountsWire(loaded = true, loginSaved = "codex-b"))
        service.refresh()
        flush()
        assertEquals(LoginState.Done, login.state)
        assertEquals(0, transport.calls("accounts.cancel").size)
    }

    @Test
    fun relayActionsDelegateToBridge() {
        val draft = RelayDraft(name = "gw", baseUrl = "https://relay.example.com", key = "sk-test")
        accountsReply =
            encodeAccounts(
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
                ),
                draft = buildJsonObject { put("saved", true) },
            )
        var saveErr: String? = "unset"
        service.saveRelay(draft, true) { saveErr = it }
        flush()
        assertNull(saveErr)
        assertEquals("gw", transport.lastCall("relay.draft")?.params?.str("name"))
        assertEquals(1, transport.calls("relay.save").size)

        val relay =
            ClaudeRelay(
                name = "gw",
                baseUrl = "https://relay.example.com",
                model = "",
                hasKey = true,
                keyEditable = true,
                current = false,
            )
        service.switchTo(relay)
        flush()
        assertEquals("gw", transport.lastCall("relay.switch")?.params?.str("name"))

        accountsReply = encodeAccounts(AccountsWire(loaded = true, relays = emptyList()))
        var removeErr: String? = "unset"
        service.removeRelay(relay) { removeErr = it }
        flush()
        assertNull(removeErr)
        assertEquals("gw", transport.lastCall("relay.remove")?.params?.str("name"))
    }

    @Test
    fun logoutDelegatesToBridgeAndHandlesFailure() {
        service.logout()
        flush()
        flush()
        assertEquals(1, transport.calls("accounts.logout").size)
        assertNull(service.working)
        assertNull(service.problem)

        transport.failCall("accounts.logout", "busy process")
        service.logout()
        flush()
        assertEquals(2, transport.calls("accounts.logout").size)
        assertNull(service.working)
        assertEquals("busy process", service.problem)
    }
}
