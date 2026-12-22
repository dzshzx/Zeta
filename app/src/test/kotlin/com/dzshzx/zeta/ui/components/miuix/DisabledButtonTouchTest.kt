package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import org.junit.Assert.assertEquals
import org.junit.Test

class DisabledButtonTouchTest : ComposeUiTest() {
    private var under = 0

    private fun showOverLayer(button: @Composable () -> Unit) {
        compose.setContent {
            ZetaTheme {
                Box(Modifier.size(200.dp), contentAlignment = Alignment.Center) {
                    Box(Modifier.matchParentSize().clickable { under++ })
                    button()
                }
            }
        }
        compose.waitForIdle()
    }

    private fun assertTapStaysOnButton() {
        compose.onNodeWithTag(TAG).assertIsNotEnabled().performClick()
        compose.waitForIdle()
        assertEquals("点不能点的按钮落到了下面那层", 0, under)
    }

    @Test
    fun disabledFlatIconButtonKeepsTap() {
        showOverLayer {
            IconActionButton(
                icon = ZetaIcons.Plus,
                contentDescription = "加",
                modifier = Modifier.testTag(TAG),
                enabled = false,
                elevated = false,
                onClick = {},
            )
        }
        assertTapStaysOnButton()
    }

    @Test
    fun busyFlatIconButtonKeepsTap() {
        showOverLayer {
            IconActionButton(
                icon = ZetaIcons.Plus,
                contentDescription = "加",
                modifier = Modifier.testTag(TAG),
                busy = true,
                elevated = false,
                onClick = {},
            )
        }
        assertTapStaysOnButton()
    }

    @Test
    fun disabledGlassIconButtonKeepsTap() {
        showOverLayer {
            IconActionButton(
                icon = ZetaIcons.Plus,
                contentDescription = "加",
                modifier = Modifier.testTag(TAG),
                enabled = false,
                elevated = true,
                onClick = {},
            )
        }
        assertTapStaysOnButton()
    }

    @Test
    fun disabledDropdownPillKeepsTap() {
        showOverLayer {
            DropdownPill(
                text = "设备",
                chevronDescription = "展开",
                onClick = {},
                modifier = Modifier.testTag(TAG),
                enabled = false,
                elevated = false,
            )
        }
        assertTapStaysOnButton()
    }

    @Test
    fun disabledActionPillKeepsTap() {
        showOverLayer {
            ActionPill(
                text = "保存",
                onClick = {},
                modifier = Modifier.testTag(TAG),
                enabled = false,
            )
        }
        assertTapStaysOnButton()
    }

    @Test
    fun loadingActionPillKeepsTap() {
        showOverLayer {
            ActionPill(
                text = "保存",
                onClick = {},
                modifier = Modifier.testTag(TAG),
                loading = true,
                primary = true,
            )
        }
        assertTapStaysOnButton()
    }

    private companion object {
        const val TAG = "button"
    }
}
