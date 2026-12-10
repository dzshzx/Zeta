package com.dzshzx.zeta.ui.settings

import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.onNodeWithText
import com.dzshzx.zeta.core.ssh.ImportedKey
import com.dzshzx.zeta.core.ssh.KeyParseResult
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

/** 验证 SSH 私钥导入在口令输错时保留待导入状态，以及弹窗错误提示与取消清理行为。 */
class SshKeyImportControllerTest : ComposeUiTest() {
    private val sampleImported =
        ImportedKey(
            id = "k1",
            name = "id_ed25519",
            publicKey = "ssh-ed25519 AAAA",
            fingerprint = "SHA256:abcdef",
            algorithm = "ED25519",
            createdAt = 1_700_000_000_000L,
        )

    private fun newController(
        parseKey: (String, String) -> KeyParseResult,
        onImported: (ImportedKey) -> Unit = {},
    ): SshKeyImportController =
        SshKeyImportController(
            scope = CoroutineScope(SupervisorJob() + Dispatchers.Unconfined),
            readUri = { Result.failure(UnsupportedOperationException()) },
            readDebian = { Result.failure(UnsupportedOperationException()) },
            parseKey = parseKey,
            saveKey = { _, _ -> sampleImported },
            onImported = onImported,
            ioDispatcher = Dispatchers.Unconfined,
        )

    @Test
    fun wrongPassphraseKeepsPendingKeyAndAllowsRetry() {
        var imported: ImportedKey? = null
        val controller =
            newController(
                parseKey = { _, pass ->
                    when (pass) {
                        "" -> KeyParseResult.NeedsPassphrase
                        "right-pass" ->
                            KeyParseResult.Ok(
                                pem = "PEM",
                                publicKey = sampleImported.publicKey,
                                fingerprint = sampleImported.fingerprint,
                                algorithm = sampleImported.algorithm,
                            )
                        else -> KeyParseResult.Failed("口令不正确")
                    }
                },
                onImported = { imported = it },
            )

        controller.importRaw("id_ed25519", "ENCRYPTED-PEM", "")
        assertFalse(controller.busy)
        assertEquals("id_ed25519", controller.pendingPassphrase?.name)
        assertNull(controller.passphraseError)
        assertNull(controller.errorNotice)

        // 输错口令：保留待导入密钥，弹出内联错误而非全局弹窗
        controller.updatePassphraseDraft("wrong-pass")
        controller.submitPassphrase()
        assertFalse(controller.busy)
        assertNotNull(controller.pendingPassphrase)
        assertEquals("id_ed25519", controller.pendingPassphrase?.name)
        assertEquals("口令不正确", controller.passphraseError)
        assertNull(controller.errorNotice)
        assertNull(imported)

        // 修改草稿清除错误，再输正确口令应成功保存并清理状态
        controller.updatePassphraseDraft("right-pass")
        assertNull(controller.passphraseError)
        controller.submitPassphrase()
        assertFalse(controller.busy)
        assertNull(controller.pendingPassphrase)
        assertNull(controller.passphraseError)
        assertEquals(sampleImported, imported)
    }

    @Test
    fun dismissPassphraseClearsPendingKeyAndError() {
        val controller =
            newController(
                parseKey = { _, pass ->
                    if (pass.isEmpty()) KeyParseResult.NeedsPassphrase
                    else KeyParseResult.Failed("bad passphrase")
                },
            )

        controller.importRaw("id_rsa", "ENCRYPTED-PEM", "")
        controller.updatePassphraseDraft("wrong")
        controller.submitPassphrase()
        assertNotNull(controller.pendingPassphrase)
        assertEquals("bad passphrase", controller.passphraseError)

        controller.dismissPassphrase()
        assertNull(controller.pendingPassphrase)
        assertEquals("", controller.passphraseDraft)
        assertNull(controller.passphraseError)
    }

    @Test
    fun initialParseFailureShowsErrorNoticeWithoutPendingPassphrase() {
        val controller = newController(parseKey = { _, _ -> KeyParseResult.Failed("invalid key") })

        controller.importRaw("broken", "NOT-A-KEY", "")
        assertFalse(controller.busy)
        assertNull(controller.pendingPassphrase)
        assertEquals("invalid key", controller.errorNotice)
    }

    @Test
    fun passphraseDialogDisplaysInlineError() {
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                MiuixPage(
                    title = Strings.sshKeyTitle(),
                    onBack = {},
                    dialogs = {
                        PassphraseDialog(
                            show = true,
                            name = "id_ed25519",
                            value = "",
                            enabled = true,
                            error = "口令不正确",
                            onValueChange = {},
                            onConfirm = {},
                            onDismiss = {},
                        )
                    },
                ) {}
            }
        }
        compose.waitForIdle()

        compose.onNodeWithText("口令不正确").assertIsDisplayed()
    }
}
