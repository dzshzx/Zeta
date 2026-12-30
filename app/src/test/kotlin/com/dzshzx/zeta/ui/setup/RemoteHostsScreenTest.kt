package com.dzshzx.zeta.ui.setup

import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isEnabled
import androidx.compose.ui.test.isToggleable
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performTextInput
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.encodeKey
import com.dzshzx.zeta.core.hub.InMemoryHubTransport
import com.dzshzx.zeta.core.ssh.ImportedKeyStore
import com.dzshzx.zeta.core.ssh.KeyParseResult
import com.dzshzx.zeta.core.ssh.SshBridge
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.core.updateRemoteHosts
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.Fixtures
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.LocalSsh
import com.dzshzx.zeta.ui.components.ProvideAppModules
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteHostsScreenTest : ComposeUiTest() {
    @Test
    fun connectionGroupMovesExplanationToFooterAndDisablesSwitchWhileChecking() {
        val started = CountDownLatch(1)
        val release = CountDownLatch(1)
        val transport =
            InMemoryHubTransport().onCall("device.check") {
                started.countDown()
                assertTrue(release.await(5, TimeUnit.SECONDS))
                Json.parseToJsonElement("""{"status":"ok","summary":"Linux"}""")
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        runtime.deviceSettings.updateRemoteHosts(
            listOf(Fixtures.workstation.copy(connected = false)),
        )
        compose.setContent {
            ProvideAppModules(runtime) {
                ZetaTheme {
                    RemoteHostScreen(
                        id = Fixtures.workstation.id,
                        onBack = {},
                        cli = {},
                    )
                }
            }
        }
        compose.waitForIdle()
        val connectSwitch =
            isToggleable() and SemanticsMatcher.expectValue(SemanticsProperties.Role, Role.Switch)
        compose.onNode(connectSwitch, useUnmergedTree = true).assertIsEnabled()
        compose.onNodeWithText(Strings.setupRemoteConnectOff()).assertIsDisplayed()
        compose.onAllNodesWithText(RemoteHosts.OFF_NOTE).assertCountEquals(0)

        compose.onNode(connectSwitch, useUnmergedTree = true).performClick()
        compose.waitForIdle()
        compose.onNodeWithText(Strings.setupRemoteConnectOn()).assertIsDisplayed()
        compose.onAllNodesWithText(Strings.setupRemoteConnectOff()).assertCountEquals(0)

        compose.scrollListTo(Strings.setupRemoteCheck()).performClick()
        assertTrue(started.await(5, TimeUnit.SECONDS))
        awaitNodes(hasText(Strings.setupRemoteConnecting()))
        compose.onAllNodes(hasScrollToIndexAction()).onFirst().performScrollToIndex(0)
        compose.waitForIdle()
        compose.onNode(connectSwitch, useUnmergedTree = true).assertIsNotEnabled()

        release.countDown()
        awaitUi {
            compose
                .onAllNodes(connectSwitch and isEnabled(), useUnmergedTree = true)
                .fetchSemanticsNodes()
                .isNotEmpty()
        }
        compose.onNode(connectSwitch, useUnmergedTree = true).assertIsEnabled()
    }

    @Test
    fun twoStepTofuFetchesFingerprintThenProbesPinnedKeyThenAddsHost() {
        val target = "me@dev-box"
        val flow =
            launchTwoStepTofuFlow(
                target = target,
                seed = "host-one",
                onAdd = { _, hostKey ->
                    buildJsonObject {
                        put(
                            "device",
                            buildJsonObject {
                                put("id", "r-new")
                                put("target", target)
                                put("home", "/home/me")
                                put("host_key", hostKey)
                                put("settings", buildJsonObject { put("default_harness", "codex") })
                            },
                        )
                    }
                },
                onProbe = { _, _ ->
                    RemoteHosts.Probe.Ok(token = "tok-1", summary = "Linux x86_64")
                },
            )

        compose
            .onNodeWithText(
                Strings.setupRemoteConfirmFingerprintSummary(
                    target,
                    SshKey.ALGORITHM,
                    flow.fingerprint,
                ),
            )
            .assertIsDisplayed()
        assertEquals(listOf("fetch:$target"), flow.events.toList())

        compose.onNodeWithText(Strings.setupRemoteTrustAndConnect()).assertIsEnabled()
        compose.tap(Strings.setupRemoteTrustAndConnect())

        awaitNodes(hasText(Strings.setupRemoteAdded(target)))
        assertEquals(
            listOf("fetch:$target", "probe:$target:${flow.hostKey}", "add:tok-1"),
            flow.events.toList(),
        )
    }

    @Test
    fun twoStepTofuCancelAtFingerprintDialogSkipsProbeAndAdd() {
        val target = "me@cancel-box"
        val flow = launchTwoStepTofuFlow(target = target, seed = "host-cancel")

        compose.tap(Strings.commonCancel())
        awaitNodes(hasText(Strings.setupRemoteConfirmFingerprintTitle()), present = false)
        assertEquals(listOf("fetch:$target"), flow.events.toList())
    }

    @Test
    fun twoStepTofuHostKeyChangedBetweenStepsDoesNotAddAndShowsChangeNotice() {
        val target = "me@changed-box"
        val changedHostKey = encodeKey(SshKey.generate("host-step2").blob)
        val changedFingerprint = requireNotNull(RemoteHosts.fingerprint(changedHostKey))
        val flow =
            launchTwoStepTofuFlow(
                target = target,
                seed = "host-step1",
                onProbe = { _, _ -> RemoteHosts.Probe.HostKeyChanged(changedHostKey) },
            )

        compose.tap(Strings.setupRemoteTrustAndConnect())

        awaitNodes(hasText(Strings.setupRemoteFingerprintChanged()))
        compose
            .onNodeWithText(
                Strings.setupRemoteAddFingerprintChanged(flow.fingerprint, changedFingerprint),
            )
            .assertIsDisplayed()
        assertEquals(
            listOf("fetch:$target", "probe:$target:${flow.hostKey}"),
            flow.events.toList(),
        )
    }

    @Test
    fun typeAddressDialogDismissDuringExitWindowDoesNotCancelFetching() {
        val target = "me@exit-box"
        val hostKey = encodeKey(SshKey.generate("host-exit").blob)
        val fingerprint = requireNotNull(RemoteHosts.fingerprint(hostKey))
        val fetchStarted = CountDownLatch(1)
        val releaseFetch = CountDownLatch(1)
        val cancelled = AtomicBoolean(false)
        val runtime = Fixtures.readyRuntime(app)
        val fakeSsh =
            FakeSshBridge(
                keyProvider = { Fixtures.sshKey },
                keyStore = runtime.host.ssh.keyStore,
                onFetch = { requested ->
                    fetchStarted.countDown()
                    try {
                        withContext(Dispatchers.IO) {
                            assertTrue(releaseFetch.await(5, TimeUnit.SECONDS))
                        }
                    } catch (err: CancellationException) {
                        cancelled.set(true)
                        throw err
                    }
                    RemoteHosts.HostKeyFetch.Ok(
                        RemoteHosts.HostKeyInfo(
                            target = requested,
                            hostKey = hostKey,
                            fingerprint = fingerprint,
                            algorithm = SshKey.ALGORITHM,
                        ),
                    )
                },
                onProbe = { _, _ -> RemoteHosts.Probe.Ok(token = "tok", summary = "Linux") },
            )
        compose.setContent {
            ProvideAppModules(runtime, LocalSsh provides fakeSsh) {
                ZetaTheme { RemoteHostsScreen(onBack = {}) }
            }
        }
        compose.waitForIdle()

        compose.tap(Strings.setupRemoteTypeAddress())
        compose.onNode(hasSetTextAction()).performTextInput(target)
        compose.onNodeWithText(Strings.setupRemoteFetchFingerprint()).assertIsEnabled()
        compose.mainClock.autoAdvance = false
        try {
            compose.onNodeWithText(Strings.setupRemoteFetchFingerprint()).performClick()
            awaitUi { fetchStarted.count == 0L }
            compose
                .onNodeWithText(Strings.setupRemoteFetchingFingerprint(target))
                .assertIsDisplayed()
            assertTrue(
                "退场窗口内取消按钮仍在树上，用于验证非 typing 状态下的 onDismiss",
                compose
                    .onAllNodesWithText(Strings.commonCancel())
                    .fetchSemanticsNodes()
                    .isNotEmpty(),
            )
            compose.onNodeWithText(Strings.commonCancel()).performClick()
            compose.mainClock.advanceTimeByFrame()
        } finally {
            compose.mainClock.autoAdvance = true
        }
        releaseFetch.countDown()

        awaitNodes(hasText(Strings.setupRemoteConfirmFingerprintTitle()))
        assertFalse("退场窗口内误触发 onDismiss 不应取消正在进行的指纹获取", cancelled.get())
    }

    @Test
    fun typeAddressDialogDisablesFetchButtonWhenOwnKeyReadFailed() {
        val events = CopyOnWriteArrayList<String>()
        val runtime = Fixtures.readyRuntime(app)
        val fakeSsh =
            FakeSshBridge(
                keyProvider = { throw IllegalStateException("key read failed") },
                keyStore = runtime.host.ssh.keyStore,
                onFetch = { requested ->
                    events += "fetch:$requested"
                    RemoteHosts.HostKeyFetch.Failed("should not run")
                },
                onProbe = { _, _ -> RemoteHosts.Probe.Failed("unused") },
            )
        compose.setContent {
            ProvideAppModules(runtime, LocalSsh provides fakeSsh) {
                ZetaTheme { RemoteHostsScreen(onBack = {}) }
            }
        }
        awaitNodes(hasText(Strings.setupRemoteKeyError("key read failed")))

        compose.tap(Strings.setupRemoteTypeAddress())
        compose.onNodeWithText(Strings.setupRemoteNoKey()).assertIsDisplayed()
        compose.onNode(hasSetTextAction()).performTextInput("me@no-key-box")
        compose.waitForIdle()
        compose.onNodeWithText(Strings.setupRemoteFetchFingerprint()).assertIsNotEnabled()
        assertTrue("本机密钥读取失败时不得发起 fetchHostKey", events.isEmpty())
    }

    private fun launchTwoStepTofuFlow(
        target: String,
        seed: String,
        onAdd: (token: String, hostKey: String) -> JsonObject = { _, _ -> buildJsonObject {} },
        onProbe: (requested: String, expected: String) -> RemoteHosts.Probe = { _, _ ->
            RemoteHosts.Probe.Ok(token = "tok-never", summary = "Linux")
        },
    ): TofuFlowHandle {
        val events = CopyOnWriteArrayList<String>()
        val hostKey = encodeKey(SshKey.generate(seed).blob)
        val fingerprint = requireNotNull(RemoteHosts.fingerprint(hostKey))
        val transport =
            InMemoryHubTransport().onCall("add") { params ->
                val token = (params["token"] as? JsonPrimitive)?.content.orEmpty()
                events += "add:$token"
                onAdd(token, hostKey)
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val fakeSsh =
            FakeSshBridge(
                keyProvider = { Fixtures.sshKey },
                keyStore = runtime.host.ssh.keyStore,
                onFetch = { requested ->
                    events += "fetch:$requested"
                    RemoteHosts.HostKeyFetch.Ok(
                        RemoteHosts.HostKeyInfo(
                            target = requested,
                            hostKey = hostKey,
                            fingerprint = fingerprint,
                            algorithm = SshKey.ALGORITHM,
                        ),
                    )
                },
                onProbe = { requested, expected ->
                    events += "probe:$requested:$expected"
                    onProbe(requested, expected)
                },
            )
        compose.setContent {
            ProvideAppModules(runtime, LocalSsh provides fakeSsh) {
                ZetaTheme { RemoteHostsScreen(onBack = {}) }
            }
        }
        compose.waitForIdle()

        compose.tap(Strings.setupRemoteTypeAddress())
        compose.onNode(hasSetTextAction()).performTextInput(target)
        compose.tap(Strings.setupRemoteFetchFingerprint())
        awaitNodes(hasText(Strings.setupRemoteConfirmFingerprintTitle()))
        return TofuFlowHandle(hostKey = hostKey, fingerprint = fingerprint, events = events)
    }

    private class TofuFlowHandle(
        val hostKey: String,
        val fingerprint: String,
        val events: List<String>,
    )

    private class FakeSshBridge(
        private val keyProvider: () -> SshKey,
        override val keyStore: ImportedKeyStore,
        private val onFetch: suspend (String) -> RemoteHosts.HostKeyFetch,
        private val onProbe: (String, String) -> RemoteHosts.Probe,
    ) : SshBridge {
        override val key: SshKey
            get() = keyProvider()

        override fun parseKey(keyText: String, passphrase: String): KeyParseResult =
            KeyParseResult.Failed("unused")

        override suspend fun fetchHostKey(target: String): RemoteHosts.HostKeyFetch =
            onFetch(target)

        override fun probe(
            target: String,
            expectedHostKey: String,
            key: String?,
        ): RemoteHosts.Probe = onProbe(target, expectedHostKey)

        override fun dropKey(keyId: String) = Unit

        override fun dropAll() = Unit
    }
}
