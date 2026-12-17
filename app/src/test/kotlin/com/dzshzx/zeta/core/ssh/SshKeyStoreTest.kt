package com.dzshzx.zeta.core.ssh

import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.DeviceSettingsStore
import com.dzshzx.zeta.core.RemoteHost
import com.dzshzx.zeta.core.RemoteHosts
import com.dzshzx.zeta.core.Settings
import com.dzshzx.zeta.core.updateRemoteHosts
import com.dzshzx.zeta.i18n.Strings
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment

@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
class SshKeyStoreTest {
    @Test
    fun deleteImportedKeyResetsAffectedHostsToAuto() {
        val app = RuntimeEnvironment.getApplication()
        val store = MemorySshKeyStore()
        val deviceSettings =
            DeviceSettingsStore(
                settings = Settings.of(app),
                onDeleteImportedKeyFromStore = { store.delete(it) },
            )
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
                hostKey,
                key = k2.id,
            )
        deviceSettings.updateRemoteHosts(listOf(h1, h2))

        assertEquals(listOf("工作机"), deviceSettings.hostsUsingKey(k1.id).map { it.name })
        deviceSettings.deleteImportedKey(k1.id)

        assertNull(store.find(k1.id))
        assertNull(deviceSettings.remoteHost(h1.id)?.key)
        assertEquals(k2.id, deviceSettings.remoteHost(h2.id)?.key)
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
}
