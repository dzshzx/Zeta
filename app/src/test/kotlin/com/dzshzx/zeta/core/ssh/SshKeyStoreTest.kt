package com.dzshzx.zeta.core.ssh

import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.Fixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment

@RunWith(RobolectricTestRunner::class)
class SshKeyStoreTest {
    @Test
    fun deleteImportedKeyResetsAffectedHostsToAuto() {
        val app = RuntimeEnvironment.getApplication()
        val hub = Fixtures.readyHub(app)
        val store = hub.ssh.keyStore as MemorySshKeyStore
        val k1 = store.save("id_work", "PEM1", "ssh-ed25519 AAA1", "SHA256:fp1", "ssh-ed25519")
        val k2 = store.save("id_home", "PEM2", "ssh-ed25519 AAA2", "SHA256:fp2", "ssh-ed25519")
        val hostKey = RemoteHosts.encodeKey(SshKey.generate().blob)
        val h1 =
            RemoteHost(
                "r-11111111",
                "工作机",
                "me@10.0.0.1",
                "/home/me",
                "/home/me",
                RemoteHost.Via.Direct,
                hostKey,
                key = k1.id,
            )
        val h2 =
            RemoteHost(
                "r-22222222",
                "家里机",
                "me@10.0.0.2",
                "/home/me",
                "/home/me",
                RemoteHost.Via.Direct,
                hostKey,
                key = k2.id,
            )
        hub.settings.remoteHosts = listOf(h1, h2)

        assertEquals(listOf("工作机"), hub.hostsUsingKey(k1.id).map { it.name })
        hub.deleteImportedKey(k1.id)

        assertNull(store.find(k1.id))
        assertNull(hub.remoteHost(h1.id)?.key)
        assertEquals(k2.id, hub.remoteHost(h2.id)?.key)
    }

    @Test
    fun corruptedKeyThrowsUnifiedMessage() {
        val store = MemorySshKeyStore()
        val saved = store.save("id_bad", "PEM", "ssh-ed25519 AAA", "SHA256:bad", "ssh-ed25519")
        assertTrue(store.isReadable(saved.id))
        store.corrupt(saved.id)
        assertFalse(store.isReadable(saved.id))
        val err = assertThrows(InvalidImportedKeyException::class.java) { store.readPem(saved.id) }
        assertEquals(Strings.sshImportedKeyInvalid(), err.message)
    }

    @Test
    fun debianKeyListParsing() {
        assertEquals(
            listOf("id_ed25519", "id_rsa"),
            DebianSshKeys.parseList("id_rsa\n id_ed25519 \nid_rsa\n../bad\n"),
        )
        assertEquals("my_key", DebianSshKeys.defaultName("/home/me/.ssh/my_key"))
    }
}
