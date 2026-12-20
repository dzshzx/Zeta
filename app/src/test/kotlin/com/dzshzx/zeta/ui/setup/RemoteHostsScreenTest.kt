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
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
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
                        claude = {},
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
        val events = CopyOnWriteArrayList<String>()
        val hostKey = encodeKey(SshKey.generate("host-one").blob)
        val fingerprint = requireNotNull(RemoteHosts.fingerprint(hostKey))
        val target = "me@dev-box"
        val transport =
            InMemoryHubTransport().onCall("add") { params ->
                val token = (params["token"] as? JsonPrimitive)?.content.orEmpty()
                events += "add:$token"
                buildJsonObject {
                    put(
                        "device",
                        buildJsonObject {
                            put("id", "r-new")
                            put("target", target)
                            put("home", "/home/me")
                            put("host_key", hostKey)
                            put("default_harness", "codex")
                        },
                    )
                }
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val fakeSsh =
            FakeSshBridge(
                key = Fixtures.sshKey,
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
                    RemoteHosts.Probe.Ok(token = "tok-1", summary = "Linux x86_64")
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
        compose
            .onNodeWithText(
                Strings.setupRemoteConfirmFingerprintSummary(target, SshKey.ALGORITHM, fingerprint),
            )
            .assertIsDisplayed()
        assertEquals(listOf("fetch:$target"), events.toList())

        compose.onNodeWithText(Strings.setupRemoteTrustAndConnect()).assertIsEnabled()
        compose.tap(Strings.setupRemoteTrustAndConnect())

        awaitNodes(hasText(Strings.setupRemoteAdded(target)))
        assertEquals(
            listOf("fetch:$target", "probe:$target:$hostKey", "add:tok-1"),
            events.toList(),
        )
    }

    @Test
    fun twoStepTofuCancelAtFingerprintDialogSkipsProbeAndAdd() {
        val events = CopyOnWriteArrayList<String>()
        val hostKey = encodeKey(SshKey.generate("host-cancel").blob)
        val fingerprint = requireNotNull(RemoteHosts.fingerprint(hostKey))
        val target = "me@cancel-box"
        val transport =
            InMemoryHubTransport().onCall("add") { params ->
                val token = (params["token"] as? JsonPrimitive)?.content.orEmpty()
                events += "add:$token"
                buildJsonObject {}
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val fakeSsh =
            FakeSshBridge(
                key = Fixtures.sshKey,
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
                    RemoteHosts.Probe.Ok(token = "tok-never", summary = "Linux")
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
        compose.tap(Strings.commonCancel())
        awaitNodes(hasText(Strings.setupRemoteConfirmFingerprintTitle()), present = false)
        assertEquals(listOf("fetch:$target"), events.toList())
    }

    @Test
    fun twoStepTofuHostKeyChangedBetweenStepsDoesNotAddAndShowsChangeNotice() {
        val events = CopyOnWriteArrayList<String>()
        val expectedHostKey = encodeKey(SshKey.generate("host-step1").blob)
        val changedHostKey = encodeKey(SshKey.generate("host-step2").blob)
        val expectedFingerprint = requireNotNull(RemoteHosts.fingerprint(expectedHostKey))
        val changedFingerprint = requireNotNull(RemoteHosts.fingerprint(changedHostKey))
        val target = "me@changed-box"
        val transport =
            InMemoryHubTransport().onCall("add") { params ->
                val token = (params["token"] as? JsonPrimitive)?.content.orEmpty()
                events += "add:$token"
                buildJsonObject {}
            }
        val runtime = Fixtures.readyRuntime(app, transport = transport)
        val fakeSsh =
            FakeSshBridge(
                key = Fixtures.sshKey,
                keyStore = runtime.host.ssh.keyStore,
                onFetch = { requested ->
                    events += "fetch:$requested"
                    RemoteHosts.HostKeyFetch.Ok(
                        RemoteHosts.HostKeyInfo(
                            target = requested,
                            hostKey = expectedHostKey,
                            fingerprint = expectedFingerprint,
                            algorithm = SshKey.ALGORITHM,
                        ),
                    )
                },
                onProbe = { requested, expected ->
                    events += "probe:$requested:$expected"
                    RemoteHosts.Probe.HostKeyChanged(changedHostKey)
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
        compose.tap(Strings.setupRemoteTrustAndConnect())

        awaitNodes(hasText(Strings.setupRemoteFingerprintChanged()))
        compose
            .onNodeWithText(
                Strings.setupRemoteAddFingerprintChanged(expectedFingerprint, changedFingerprint),
            )
            .assertIsDisplayed()
        assertEquals(listOf("fetch:$target", "probe:$target:$expectedHostKey"), events.toList())
    }

    private class FakeSshBridge(
        override val key: SshKey,
        override val keyStore: ImportedKeyStore,
        private val onFetch: suspend (String) -> RemoteHosts.HostKeyFetch,
        private val onProbe: (String, String) -> RemoteHosts.Probe,
    ) : SshBridge {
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
