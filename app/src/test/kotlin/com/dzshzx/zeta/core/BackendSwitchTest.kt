package com.dzshzx.zeta.core

import android.app.Application
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.ssh.SshKey
import com.dzshzx.zeta.shots.Fixtures
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/**
 * 侧栏所在的主机（[ConversationHub.backend]）和当前对话所在的主机一起动：换主机时新对话开在那台上；
 * 打开别的主机上的会话（通知、查找），侧栏跟过去；删掉正在用的主机，回到手机。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class BackendSwitchTest {
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val remote =
        RemoteHost("r-00000001", "工作站", "dev-box", "/home/user", "/home/user/workspace")

    private fun hub(): ConversationHub =
        Fixtures.readyHub(app).also { it.settings.remoteHosts = listOf(remote) }

    private companion object {
        /** 直连主机的地址：本机一个没人听的端口，连它立刻被拒绝。选中直连主机后 hub 会在后台去连（读默认值、会话列表）， 写成外网的名字，测试就真的往外连，还要等满连接超时。 */
        const val DIRECT_TARGET = "me@127.0.0.1:1"
    }

    @Test
    fun selectingAHostStartsTheNewConversationThere() {
        val hub = hub()
        assertEquals(Backends.LOCAL, hub.backend)
        hub.selectBackend(remote.id)
        assertEquals(remote.id, hub.backend)
        assertEquals(remote.id, hub.current.backend)
        assertEquals("/home/user/workspace", hub.current.cwd)
        // 不认识的编号不动
        hub.selectBackend("r-nope")
        assertEquals(remote.id, hub.backend)
        hub.selectBackend(Backends.LOCAL)
        assertEquals(Backends.LOCAL, hub.current.backend)
    }

    @Test
    fun openingASessionOnAnotherHostMovesTheSidebarThere() {
        val hub = hub()
        val summary =
            SessionSummary(
                "s-remote",
                "/home/user/.claude/projects/-w/s-remote.jsonl",
                "/home/user/workspace/Zeta",
                "远程会话",
                "",
                0L,
                backend = remote.id,
            )
        hub.open(summary)
        assertEquals(remote.id, hub.current.backend)
        assertEquals(remote.id, hub.backend)
        // 接着开的新对话也在那台上
        val opened = hub.current
        hub.startNew()
        assertNotSame(opened, hub.current)
        assertEquals(remote.id, hub.current.backend)
    }

    /** 手机上没有 Debian：直连的主机照常能用，经 Debian 连的和手机本机都说明为什么用不了。 */
    @Test
    fun directHostsDoNotNeedDebian() {
        val hub = Fixtures.bareHub(app)
        val direct =
            RemoteHost(
                "r-00000002",
                "vps",
                DIRECT_TARGET,
                "/root",
                "/root",
                RemoteHost.Via.Direct,
                RemoteHosts.encodeKey(SshKey.generate().blob),
            )
        hub.settings.remoteHosts = listOf(remote, direct)
        assertNull(hub.shell(Backends.LOCAL))
        assertEquals("尚未配置 Linux 环境，请前往设置检查", hub.unavailable(Backends.LOCAL))
        assertNull(hub.shell(remote.id))
        assertEquals("「工作站」需经手机 Debian 连接，但 Debian 环境尚未就绪", hub.unavailable(remote.id))
        assertTrue(hub.shell(direct.id) is DirectSshShell)
        assertNull(hub.unavailable(direct.id))
        hub.selectBackend(direct.id)
        assertEquals(direct.id, hub.current.backend)
        assertEquals("/root", hub.current.cwd)
        assertEquals("该远程设备已从设置中移除", hub.unavailable("r-gone"))
    }

    /** 换手机的 Debian 环境只收掉要靠 Debian 的主机上的对话，直连主机上的照常留着。 */
    @Test
    fun redetectingDebianKeepsDirectConversations() {
        val hub = hub()
        val direct =
            RemoteHost(
                "r-00000002",
                "vps",
                DIRECT_TARGET,
                "/root",
                "/root",
                RemoteHost.Via.Direct,
                RemoteHosts.encodeKey(SshKey.generate().blob),
            )
        hub.settings.remoteHosts = listOf(remote, direct)
        hub.selectBackend(direct.id)
        val onDirect = hub.current
        hub.dropConversations()
        assertSame(onDirect, hub.current)
        assertEquals(direct.id, hub.backend)
        hub.selectBackend(remote.id)
        val viaDebian = hub.current
        hub.dropConversations()
        assertNotSame(viaDebian, hub.current)
    }

    @Test
    fun removingTheHostInUseFallsBackToThePhone() {
        val hub = hub()
        hub.selectBackend(remote.id)
        val onRemote = hub.current
        hub.updateRemoteHosts(emptyList())
        assertEquals(Backends.LOCAL, hub.backend)
        // 存着的也改回来（列表、默认值跟着换成手机的）
        assertEquals(Backends.LOCAL, hub.settings.backend)
        assertEquals(Backends.LOCAL, hub.current.backend)
        assertNotSame(onRemote, hub.current)
        // 换回手机后再选一次手机：当前对话不换
        val local = hub.current
        hub.selectBackend(Backends.LOCAL)
        assertSame(local, hub.current)
    }

    /** 换号只看那台自己的对话：经手机 Debian 连的主机上在回答，不挡手机本机换号；手机本机上在回答才挡。 */
    @Test
    fun loginChangesOnlyWaitForThatHostsOwnConversations() {
        val hub = hub()
        assertEquals(RemoteHost.Via.Debian, remote.via)
        hub.selectBackend(remote.id)
        hub.current.core { it.copy(busy = true) }
        assertFalse(hub.canChangeLogin(remote.id))
        assertTrue(hub.canChangeLogin(Backends.LOCAL))
        hub.current.core { it.copy(busy = false) }
        hub.selectBackend(Backends.LOCAL)
        hub.current.core { it.copy(busy = true) }
        assertFalse(hub.canChangeLogin(Backends.LOCAL))
        assertTrue(hub.canChangeLogin(remote.id))
    }

    /** 加主机时默认的连法：无论手机 Debian 是否就绪，都默认 Zeta 直连。 */
    @Test
    fun defaultViaIsAlwaysDirect() {
        assertEquals(RemoteHost.Via.Direct, hub().defaultVia)
        assertEquals(RemoteHost.Via.Direct, Fixtures.bareHub(app).defaultVia)
    }

    /** 改连法：那台上有对话在回答时不改；闲着时地址、主机指纹跟着换成新连法的，侧栏还在那台上，别的主机不动。 */
    @Test
    fun changingTheViaWaitsForWorkToFinish() {
        val hub = hub()
        val direct =
            RemoteHost(
                "r-00000002",
                "vps",
                DIRECT_TARGET,
                "/root",
                "/root",
                RemoteHost.Via.Direct,
                RemoteHosts.encodeKey(SshKey.generate().blob),
            )
        hub.settings.remoteHosts = listOf(remote, direct)
        hub.selectBackend(direct.id)
        val target = RemoteHosts.targetFor(direct.target, RemoteHost.Via.Debian)!!
        assertEquals("ssh://$DIRECT_TARGET", target)
        hub.current.core { it.copy(busy = true) }
        assertTrue(hub.hostWorking(direct.id))
        assertFalse(hub.changeVia(direct.id, RemoteHost.Via.Debian, target, null))
        assertEquals(direct, hub.remoteHost(direct.id))
        hub.current.core { it.copy(busy = false) }
        assertTrue(hub.changeVia(direct.id, RemoteHost.Via.Debian, target, "ignored"))
        val changed = hub.remoteHost(direct.id)!!
        assertEquals(RemoteHost.Via.Debian, changed.via)
        assertEquals(target, changed.target)
        // 经 Debian 的主机指纹由那边的 known_hosts 管，不记
        assertNull(changed.hostKey)
        assertTrue(hub.shell(direct.id) is DebianSshShell)
        assertEquals(direct.id, hub.backend)
        assertEquals(remote, hub.remoteHost(remote.id))
    }

    /**
     * 「连接」开关：关掉后那台用不了、说已断开，正在回答的当前对话留在界面上但 Zeta 放开了它（进程在那边照样跑），开关存进设置；
     * 打开后马上能用，当前对话按会话号重新打开（接上还在跑的进程）。
     */
    @Test
    fun disconnectingAHostReleasesItsConversationsUntilReconnected() {
        val hub = hub()
        hub.open(
            SessionSummary(
                "s-remote",
                "/home/user/.claude/projects/-w/s-remote.jsonl",
                "/home/user/workspace/Zeta",
                "远程会话",
                "",
                0L,
                backend = remote.id,
            ),
        )
        val opened = hub.current
        opened.core { it.copy(busy = true) }
        assertTrue(hub.hostWorking(remote.id))
        hub.setConnected(remote.id, false)
        assertFalse(hub.usable(remote.id))
        assertNull(hub.shell(remote.id))
        assertEquals("「工作站」已断开，请在设置中该设备的页面开启「连接」", hub.unavailable(remote.id))
        assertSame(opened, hub.current)
        assertFalse(hub.hostWorking(remote.id))
        assertFalse(
            RemoteHosts.decode(RemoteHosts.encode(hub.settings.remoteHosts)).single().connected,
        )
        hub.setConnected(remote.id, true)
        assertTrue(hub.usable(remote.id))
        assertTrue(hub.shell(remote.id) is DebianSshShell)
        assertNotSame(opened, hub.current)
        assertEquals("s-remote", hub.current.sessionId)
        assertEquals(remote.id, hub.current.backend)
        assertEquals(remote.id, hub.backend)
    }

    /** 连上 serve 时招呼里报的主机名记到远程设备上，没起名字的设备就叫它；空的不记，手机本机不管。 */
    @Test
    fun helloHostnameNamesTheDevice() {
        val hub = Fixtures.readyHub(app)
        val unnamed = RemoteHost("r-00000003", null, "me@10.0.0.9", "/home/me", "/home/me")
        hub.settings.remoteHosts = listOf(unnamed)
        assertEquals(RemoteHosts.displayTarget(unnamed.target), hub.backendName(unnamed.id))
        hub.helloFrom(unnamed.id)(Json.parseToJsonElement("""{"hostname":"devbox"}""").jsonObject)
        awaitMain { hub.remoteHost(unnamed.id)?.hostname == "devbox" }
        assertEquals("devbox", hub.backendName(unnamed.id))
        hub.hostnameReported(unnamed.id, " ")
        assertEquals("devbox", hub.remoteHost(unnamed.id)?.hostname)
        hub.hostnameReported(unnamed.id, "devbox2")
        assertEquals("主机名变了跟着改", "devbox2", hub.originalName(unnamed.id))
        hub.hostnameReported(Backends.LOCAL, "phone")
        assertEquals(listOf(unnamed.copy(hostname = "devbox2")), hub.settings.remoteHosts)
    }

    /** 正在发送首条消息时（items 尚未回来、sessionId 仍空，但已 active），renewBlank 和 setHostKey 都不能替换当前对话。 */
    @Test
    fun activeBlankConversationIsNotReplacedByRenewBlankOrSetHostKey() {
        val hub = Fixtures.readyHub(app)
        val direct =
            RemoteHost(
                "r-00000004",
                "vps",
                DIRECT_TARGET,
                "/root",
                "/root",
                RemoteHost.Via.Direct,
                RemoteHosts.encodeKey(SshKey.generate().blob),
            )
        hub.settings.remoteHosts = listOf(direct)
        hub.selectBackend(direct.id)
        val active = hub.current
        active.core { it.copy(busy = true) }
        assertFalse(active.notStarted)
        hub.renewBlank()
        assertSame(active, hub.current)
        hub.setHostKey(direct.id, "zeta")
        assertSame(active, hub.current)
        assertEquals("zeta", hub.remoteHost(direct.id)?.key)
    }
}
