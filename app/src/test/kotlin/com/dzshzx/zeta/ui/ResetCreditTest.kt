package com.dzshzx.zeta.ui

import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.hub.HubAccountsDecoder
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.QuotaDialogSection
import com.dzshzx.zeta.ui.chat.UsageDialog
import com.dzshzx.zeta.ui.components.ProvideAppModules
import com.dzshzx.zeta.ui.settings.AccountsScreen
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Scaffold

class ResetCreditTest : ComposeUiTest() {
    @Test fun resetCreditRequiresConfirmation() = checkResetCredit(false)

    @Test fun usagePanelOnlyShowsCount() = checkResetCredit(true)

    private fun checkResetCredit(inChat: Boolean) {
        val runtime = Fixtures.readyRuntime(app)
        val patch =
            HubAccountsDecoder.decode(
                Json.parseToJsonElement(
                        """
        {"loaded":true,"accounts":[{"name":"codex","email":"user@example.com","current":true,"plan":"ChatGPT Pro 200"}],
        "quota":{"plan":"ChatGPT Pro 200","windows":[
        {"label":"5 小时","percent":"100%","used":1.0,"severity":"critical","reset":"2 小时后重置"},
        {"label":"每周 · 全部模型","percent":"73%","used":0.73,"severity":"normal","reset":"3 天后重置"}],
        "footnote":"刚刚更新","reset_credit":{"label":"重置卡 · 剩余 2 张","action":"使用","key":"first","title":"使用 1 张重置卡？","confirm":"将重置当前账号的 Codex 额度。重置成功后会消耗 1 张卡。","note":""}}}
        """,
                    )
                    .jsonObject,
            )
        val quota = runtime.accounts.quota(Backends.LOCAL, Harnesses.CODEX)
        runtime.accounts.accounts(Backends.LOCAL, Harnesses.CODEX).applyHubPatch(patch)
        quota.applyHubPatch(patch)
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ProvideAppModules(runtime) {
                    if (inChat) {
                        Scaffold {
                            UsageDialog(
                                true,
                                UsageView(
                                    fraction = 0.05f,
                                    context = "10K / 200K · 5.0%",
                                    contextKnown = true,
                                ),
                                true,
                                {},
                                {},
                            ) {
                                QuotaDialogSection(Backends.LOCAL, true, Harnesses.CODEX)
                            }
                        }
                    } else AccountsScreen(Backends.LOCAL, {}, Harnesses.CODEX)
                }
            }
        }
        advanceUi()
        compose.onNodeWithText("重置卡 · 剩余 2 张").assertExists()
        if (inChat) {
            compose.onNodeWithText("使用").assertDoesNotExist()
            compose.onNodeWithText("使用 1 张重置卡？").assertDoesNotExist()
            return
        }
        compose.onNodeWithText("使用").performClick()
        advanceUi()
        compose.onNodeWithText("使用 1 张重置卡？").assertExists()
        compose.onNodeWithText("取消").performClick()
        advanceUi()
        compose.onNodeWithText("使用 1 张重置卡？").assertDoesNotExist()
        compose.onNodeWithText("使用").performClick()
        advanceUi()
        val view = requireNotNull(patch.quota)
        val zero =
            requireNotNull(view.resetCredit).copy(key = "", action = "", label = "重置卡 · 剩余 0 张")
        compose.runOnIdle { quota.received(view.copy(resetCredit = zero)) }
        advanceUi()
        compose.onNodeWithText("使用 1 张重置卡？").assertDoesNotExist()
        compose.onNodeWithText("使用").assertDoesNotExist()
        compose.onNodeWithText("重置卡 · 剩余 0 张").assertExists()
    }
}
