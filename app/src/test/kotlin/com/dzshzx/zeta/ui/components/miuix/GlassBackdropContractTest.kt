package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.conv.HostCpu
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.BackToBottomButton
import com.dzshzx.zeta.ui.chat.BarButton
import com.dzshzx.zeta.ui.chat.Composer
import com.dzshzx.zeta.ui.chat.EffortChip
import com.dzshzx.zeta.ui.chat.HostCpuButton
import com.dzshzx.zeta.ui.chat.PermissionModeChip
import com.dzshzx.zeta.ui.chat.UsageButton
import com.dzshzx.zeta.ui.chat.permissionModeLabel
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.glass.GlassCardDefaults
import top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled
import top.yukonga.miuix.kmp.theme.MiuixTheme

@GraphicsMode(GraphicsMode.Mode.NATIVE)
class GlassBackdropContractTest : ComposeUiTest() {
    @Test
    fun iconActionButtonBusyKeepsSizeAndBlocksClicks() {
        val busy = mutableStateOf(false)
        var clicks = 0
        compose.setContent {
            ZetaTheme {
                IconActionButton(
                    icon = MiuixSymbolIcons.Ok,
                    contentDescription = "保存",
                    busy = busy.value,
                    onClick = { clicks++ },
                )
            }
        }
        compose.waitForIdle()
        val idleWidth =
            compose.onNodeWithContentDescription("保存").fetchSemanticsNode().boundsInRoot.width
        compose.onNodeWithContentDescription("保存").performClick()
        compose.waitForIdle()
        assertEquals(1, clicks)

        busy.value = true
        compose.waitForIdle()
        val busyWidth =
            compose.onNodeWithContentDescription("保存").fetchSemanticsNode().boundsInRoot.width
        compose.onNodeWithContentDescription("保存").performClick()
        compose.waitForIdle()

        assertEquals("busy 态按钮宽度应与常态一致", idleWidth, busyWidth, 0.5f)
        assertEquals("busy 态点击不应触发回调", 1, clicks)
    }

    @Test
    fun glassIconActionButtonDisabledAndBusyClearClickSemantics() {
        val enabled = mutableStateOf(true)
        val busy = mutableStateOf(false)
        var clicks = 0
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(LocalInGlassTopBar provides true) {
                    IconActionButton(
                        icon = MiuixSymbolIcons.Ok,
                        contentDescription = "保存",
                        enabled = enabled.value,
                        busy = busy.value,
                        onClick = { clicks++ },
                    )
                }
            }
        }
        compose.waitForIdle()
        compose.onNodeWithContentDescription("保存").performClick()
        compose.waitForIdle()
        assertEquals(1, clicks)

        enabled.value = false
        compose.waitForIdle()
        val disabledNode = compose.onNodeWithContentDescription("保存").fetchSemanticsNode()
        assertTrue("禁用态应标记 Disabled 语义", SemanticsProperties.Disabled in disabledNode.config)
        assertFalse("玻璃圆钮禁用态不应残留 OnClick 语义", SemanticsActions.OnClick in disabledNode.config)

        enabled.value = true
        busy.value = true
        compose.waitForIdle()
        val busyNode = compose.onNodeWithContentDescription("保存").fetchSemanticsNode()
        assertTrue("忙态应标记 Disabled 语义", SemanticsProperties.Disabled in busyNode.config)
        assertFalse("玻璃圆钮忙态不应残留 OnClick 语义", SemanticsActions.OnClick in busyNode.config)
        assertEquals("禁用和忙态都不应触发回调", 1, clicks)
    }

    @Test
    fun glassSearchFieldExpandedUsesIconCancelButtonNotText() {
        val expanded = mutableStateOf(true)
        var cancelled = 0
        compose.setContent {
            ZetaTheme {
                GlassSearchField(
                    query = "",
                    onQueryChange = {},
                    expanded = expanded.value,
                    onExpandedChange = { expanded.value = it },
                    label = "搜索对话",
                    cancelDescription = "取消搜索",
                    onCancel = {
                        cancelled++
                        expanded.value = false
                    },
                    glass = true,
                )
            }
        }
        compose.waitForIdle()

        compose.onNodeWithContentDescription("取消搜索").performClick()
        compose.waitForIdle()
        assertEquals("点击图标取消钮应触发取消回调", 1, cancelled)
        assertFalse("取消后应退出展开态", expanded.value)
    }

    @Test
    fun dialogOptionRowDistinguishesRadioAndCheckboxSemantics() {
        val radioPicked = mutableStateOf(false)
        val checkboxPicked = mutableStateOf(false)
        compose.setContent {
            ZetaTheme {
                Column {
                    DialogOptionRow(
                        title = "单选项",
                        checked = radioPicked.value,
                        onCheckedChange = { radioPicked.value = it },
                        kind = DialogOptionKind.Radio,
                    )
                    DialogOptionRow(
                        title = "多选项",
                        checked = checkboxPicked.value,
                        onCheckedChange = { checkboxPicked.value = it },
                        kind = DialogOptionKind.Checkbox,
                        showDivider = true,
                    )
                }
            }
        }
        compose.waitForIdle()

        val radioBefore = compose.onNodeWithText("单选项").fetchSemanticsNode()
        assertEquals(Role.RadioButton, radioBefore.config[SemanticsProperties.Role])
        assertEquals(false, radioBefore.config[SemanticsProperties.Selected])

        val checkBefore = compose.onNodeWithText("多选项").fetchSemanticsNode()
        assertEquals(Role.Checkbox, checkBefore.config[SemanticsProperties.Role])
        assertEquals(ToggleableState.Off, checkBefore.config[SemanticsProperties.ToggleableState])

        compose.onNodeWithText("单选项").performClick()
        compose.onNodeWithText("多选项").performClick()
        compose.waitForIdle()

        assertTrue("点击单选行后应变为选中", radioPicked.value)
        assertTrue("点击多选行后应变为勾选", checkboxPicked.value)
        assertEquals(
            ToggleableState.On,
            compose
                .onNodeWithText("多选项")
                .fetchSemanticsNode()
                .config[SemanticsProperties.ToggleableState],
        )
    }

    @Test
    fun composerBarButtonsShareUnifiedSizeAndDisabledSemantics() {
        val enabled = mutableStateOf(true)
        var clicks = 0
        compose.setContent {
            ZetaTheme {
                Column {
                    TestComposer(
                        busy = true,
                        tools = {
                            PermissionModeChip(
                                harness = Harnesses.CLAUDE,
                                mode = "bypassPermissions",
                                onChange = {},
                            )
                            EffortChip(
                                effort = "high",
                                allowed = listOf("low", "medium", "high"),
                                onChange = {},
                            )
                            UsageButton(
                                UsageView(
                                    fraction = 0.5f,
                                    context = "100K / 200K · 50.0%",
                                    contextKnown = true,
                                ),
                                onClick = {},
                            )
                            HostCpuButton({ HostCpu(50, 8) }, onClick = {})
                        },
                    )
                    BarButton(
                        description = "测试底栏钮",
                        enabled = enabled.value,
                        onClick = { clicks++ },
                    ) {
                        Icon(ZetaIcons.Plus, contentDescription = null)
                    }
                    BackToBottomButton(visible = true, onClick = {})
                }
            }
        }
        compose.waitForIdle()

        val descriptions =
            listOf(
                Strings.composerAttach(),
                Strings.composerPermissionMode(permissionModeLabel("bypassPermissions")),
                Strings.composerContextUsagePercent(50),
                Strings.chatDeviceLoadCpu(50),
                Strings.composerStop(),
                Strings.chatScrollToBottom(),
            )
        val stopBounds =
            compose.onNodeWithContentDescription(Strings.composerStop()).getBoundsInRoot()
        for (desc in descriptions) {
            val bounds = compose.onNodeWithContentDescription(desc).getBoundsInRoot()
            assertEquals("$desc 宽度应与停止键一致", stopBounds.width.value, bounds.width.value, 0.5f)
            assertEquals("$desc 高度应与停止键一致", stopBounds.height.value, bounds.height.value, 0.5f)
        }
        val usageBounds =
            compose
                .onNodeWithContentDescription(Strings.composerContextUsagePercent(50))
                .getBoundsInRoot()
        val cpuBounds =
            compose.onNodeWithContentDescription(Strings.chatDeviceLoadCpu(50)).getBoundsInRoot()
        val gapToUsage = cpuBounds.left.value - usageBounds.right.value
        val gapToStop = stopBounds.left.value - cpuBounds.right.value
        assertTrue("负载按钮应排在左侧上下文圆环之后，右侧仅留停止键", gapToUsage < gapToStop)

        compose.onNodeWithContentDescription("测试底栏钮").performClick()
        compose.waitForIdle()
        assertEquals(1, clicks)

        enabled.value = false
        compose.waitForIdle()
        val disabledNode = compose.onNodeWithContentDescription("测试底栏钮").fetchSemanticsNode()
        assertTrue("禁用态应标记 Disabled 语义", SemanticsProperties.Disabled in disabledNode.config)
        assertFalse("玻璃底栏钮禁用态不应残留 OnClick 语义", SemanticsActions.OnClick in disabledNode.config)
    }

    @Test
    fun glassDropdownPillAndSearchInputAlignWithGlassPillHeight() {
        compose.setContent {
            ZetaTheme {
                Column {
                    DropdownPill(
                        text = "本机",
                        chevronDescription = "切换设备",
                        onClick = {},
                        glass = true,
                        modifier = Modifier.testTag("dropdown-glass"),
                    )
                    DropdownPill(
                        text = "非玻璃",
                        chevronDescription = "切换选项",
                        onClick = {},
                        glass = false,
                        modifier = Modifier.testTag("dropdown-plain"),
                    )
                    GlassSearchInputField(
                        query = "",
                        onQueryChange = {},
                        expanded = false,
                        onExpandedChange = {},
                        label = "搜索",
                        glass = true,
                        modifier = Modifier.testTag("search-glass"),
                    )
                }
            }
        }
        compose.waitForIdle()

        val glassDropdownHeight = compose.onNodeWithTag("dropdown-glass").getBoundsInRoot().height
        val plainDropdownHeight = compose.onNodeWithTag("dropdown-plain").getBoundsInRoot().height
        val glassSearchHeight = compose.onNodeWithTag("search-glass").getBoundsInRoot().height
        assertEquals(
            "玻璃态 DropdownPill 高度应对齐 GlassPillGroupHeight",
            GlassPillGroupHeight.value,
            glassDropdownHeight.value,
            0.5f,
        )
        assertEquals(
            "非玻璃态 DropdownPill 高度应保持 38dp",
            38.dp.value,
            plainDropdownHeight.value,
            0.5f,
        )
        assertEquals(
            "GlassSearchInputField 高度应对齐 GlassPillGroupHeight",
            GlassPillGroupHeight.value,
            glassSearchHeight.value,
            0.5f,
        )
    }

    @Test
    fun disabledGlassIconActionButtonPreservesCallerTestTagAndSemantics() {
        var clicks = 0
        compose.setContent {
            ZetaTheme {
                IconActionButton(
                    icon = MiuixSymbolIcons.Ok,
                    contentDescription = "提交",
                    modifier = Modifier.testTag("glass-submit-btn"),
                    enabled = false,
                    holdDownState = true,
                    glass = true,
                    onClick = { clicks++ },
                )
            }
        }
        compose.waitForIdle()

        val node = compose.onNodeWithTag("glass-submit-btn").fetchSemanticsNode()
        assertEquals(Role.Button, node.config[SemanticsProperties.Role])
        assertTrue("禁用态应标记 Disabled 语义", SemanticsProperties.Disabled in node.config)
        assertFalse("玻璃圆钮禁用态不应残留 OnClick 语义", SemanticsActions.OnClick in node.config)
        compose.onNodeWithTag("glass-submit-btn").performClick()
        compose.waitForIdle()
        assertEquals(0, clicks)
    }

    @Test
    fun disabledComposerSendButtonExposesDisabledSemanticsAndBlocksPassThrough() {
        var underlayClicks = 0
        var sends = 0
        compose.setContent {
            ZetaTheme {
                Box(Modifier.clickable { underlayClicks++ }) {
                    TestComposer(onSend = { sends++ })
                }
            }
        }
        compose.waitForIdle()

        val sendNode = compose.onNodeWithContentDescription(Strings.composerSend())
        val semantics = sendNode.fetchSemanticsNode()
        assertEquals(Role.Button, semantics.config[SemanticsProperties.Role])
        assertTrue("禁用发送键应标记 Disabled 语义", SemanticsProperties.Disabled in semantics.config)
        assertFalse("禁用发送键不应残留 OnClick 语义", SemanticsActions.OnClick in semantics.config)
        sendNode.performClick()
        compose.waitForIdle()
        assertEquals("禁用发送键不应触发发送", 0, sends)
        assertEquals("禁用发送键应拦截触摸不穿透到底层", 0, underlayClicks)
    }

    @Test
    fun miuixPageBottomBarProvidesInGlassBarContext() {
        var bottomInGlassBar = false
        compose.setContent {
            ZetaTheme {
                MiuixPage(
                    title = "底栏上下文验证",
                    onBack = {},
                    bottomBar = {
                        bottomInGlassBar = LocalInGlassTopBar.current
                        Box(Modifier.fillMaxWidth().height(48.dp))
                    },
                ) {}
            }
        }
        compose.waitForIdle()

        assertTrue("底栏应下发 LocalInGlassTopBar 供栏内玻璃控件使用", bottomInGlassBar)
    }

    @Test
    fun onGlassPanelClearsTopBarContextAndRoutesNestedGlassToFallback() {
        var insideOnGlassPanel = false
        var insideGlassTopBar = true
        var fallbackInvoked = 0
        var composerInGlassPanel = false
        compose.setContent {
            ZetaTheme {
                EdgeBarHost {
                    OnGlassPanel {
                        insideOnGlassPanel = LocalOnGlassPanel.current
                        insideGlassTopBar = LocalInGlassTopBar.current
                        Box(
                            Modifier.size(48.dp)
                                .clearGlass(
                                    shape = CapsuleGlassShape,
                                    fallback = {
                                        fallbackInvoked++
                                        Modifier.testTag("panel-fallback-hit")
                                    },
                                ),
                        )
                    }
                    TestComposer(tools = { composerInGlassPanel = LocalOnGlassPanel.current })
                }
            }
        }
        compose.waitForIdle()

        assertTrue("OnGlassPanel 内应标记 LocalOnGlassPanel", insideOnGlassPanel)
        assertFalse("OnGlassPanel 内应清除 LocalInGlassTopBar 防止边栏样式泄漏", insideGlassTopBar)
        assertTrue("OnGlassPanel 内 clearGlass 应走调用方 fallback", fallbackInvoked > 0)
        compose.onNodeWithTag("panel-fallback-hit").fetchSemanticsNode()
        assertTrue("Composer 内部工具槽应位于 OnGlassPanel 内", composerInGlassPanel)
    }

    @Test
    fun busyClearGlassButtonBlocksClicksEvenWhenEnabledIsTrue() {
        var clicks = 0
        compose.setContent {
            ZetaTheme {
                ClearGlassButton(
                    onClick = { clicks++ },
                    busy = true,
                    busyLabel = "处理中",
                ) {
                    Icon(ZetaIcons.Plus, contentDescription = null)
                }
            }
        }
        compose.waitForIdle()

        val node = compose.onNodeWithContentDescription("处理中").fetchSemanticsNode()
        assertTrue("busy=true 时应标记 Disabled 语义", SemanticsProperties.Disabled in node.config)
        assertFalse("busy=true 时不应残留 OnClick 语义", SemanticsActions.OnClick in node.config)
        compose.onNodeWithContentDescription("处理中").performClick()
        compose.waitForIdle()
        assertEquals("busy=true 时不应触发点击", 0, clicks)
    }

    @Composable
    private fun TestComposer(
        busy: Boolean = false,
        onSend: (String) -> Unit = {},
        tools: @Composable () -> Unit = {},
    ) {
        Composer(
            state = TextFieldState(),
            busy = busy,
            enabled = true,
            attachments = emptyList(),
            files = emptyList(),
            onPickImages = {},
            onTakePhoto = {},
            onPickFiles = {},
            onPickFolder = null,
            onEnterPath = {},
            onOpenPrompts = {},
            onRemoveAttachment = {},
            onRemoveFile = {},
            onSend = onSend,
            onStop = {},
            tools = tools,
        )
    }

    @Test
    fun translucentGlassPalettePairsWithLightAndDarkThemes() {
        var squircleEnabledInTheme = true
        var lightCapsule = Color.Unspecified
        var lightSearchCapsule = Color.Unspecified
        var lightFloat = Color.Unspecified
        var lightPanel = Color.Unspecified
        var lightSecondary = Color.Unspecified
        var darkCapsule = Color.Unspecified
        var darkSearchCapsule = Color.Unspecified
        var darkFloat = Color.Unspecified
        var darkPanel = Color.Unspecified
        var darkSecondary = Color.Unspecified
        var sheetCardColor = Color.Unspecified
        var dialogCardColor = Color.Unspecified
        var darkCardColor = Color.Unspecified
        var expectedDarkCardColor = Color.Unspecified

        compose.setContent {
            ZetaTheme(darkTheme = false) {
                squircleEnabledInTheme = LocalSquircleEnabled.current
                lightCapsule = ClearGlass.capsuleFill()
                lightSearchCapsule = ClearGlass.searchCapsuleFill()
                lightFloat = ClearGlass.floatPanelFill()
                lightPanel = ClearGlass.panelFill()
                lightSecondary = ClearGlass.secondaryPopupFill()
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        PageBottomSheet(show = true, onDismissRequest = {}) {
                            GlassSectionCard { sheetCardColor = ClearGlass.panelCardColor() }
                        }
                        PageDialog(
                            show = true,
                            onDismissRequest = {},
                            customContent = {
                                GlassSectionCard { dialogCardColor = ClearGlass.panelCardColor() }
                            },
                        ) {}
                    }
                }
            }
            ZetaTheme(darkTheme = true) {
                darkCapsule = ClearGlass.capsuleFill()
                darkSearchCapsule = ClearGlass.searchCapsuleFill()
                darkFloat = ClearGlass.floatPanelFill()
                darkPanel = ClearGlass.panelFill()
                darkSecondary = ClearGlass.secondaryPopupFill()
                darkCardColor = ClearGlass.panelCardColor()
                expectedDarkCardColor = GlassCardDefaults.color()
            }
        }
        compose.waitForIdle()

        assertFalse("主界面默认应关闭着色器离屏超椭圆以走硬件解析圆角", squircleEnabledInTheme)
        assertTrue(
            "浅色胶囊底色应保持高可读半透明：alpha=${lightCapsule.alpha}",
            lightCapsule.alpha in 0.94f..0.98f,
        )
        assertTrue(
            "浅色搜索胶囊应与默认白胶囊同透明度且色相有区分",
            lightSearchCapsule.alpha == lightCapsule.alpha && lightSearchCapsule != lightCapsule,
        )
        assertEquals("浅色浮岛与胶囊应统一不透明度档位", lightCapsule.alpha, lightFloat.alpha, 1e-4f)
        assertTrue(
            "浅色面板底色应高于浮岛透明度且保持半透明",
            lightPanel.alpha > lightFloat.alpha && lightPanel.alpha < 0.995f,
        )
        assertEquals("浅色二级弹出菜单应使用不透明底色防止叠字重影", 1f, lightSecondary.alpha, 1e-4f)
        assertTrue("深色胶囊底色应保持高可读半透明：alpha=${darkCapsule.alpha}", darkCapsule.alpha in 0.92f..0.96f)
        assertTrue(
            "深色搜索胶囊应与普通胶囊同透明度且略亮于侧栏底板",
            darkSearchCapsule.alpha == darkCapsule.alpha && darkSearchCapsule.red > darkCapsule.red,
        )
        assertEquals("深色浮岛与胶囊应统一不透明度档位", darkCapsule.alpha, darkFloat.alpha, 1e-4f)
        assertTrue(
            "深色面板底色应高于浮岛透明度且保持半透明",
            darkPanel.alpha > darkFloat.alpha && darkPanel.alpha < 0.98f,
        )
        assertEquals("深色二级弹出菜单应使用不透明底色防止叠字重影", 1f, darkSecondary.alpha, 1e-4f)
        val shadow = ClearGlass.shadow()
        assertTrue("玻璃投影半径应收窄避免大范围灰晕：radius=${shadow.radius}", shadow.radius in 16f..28f)
        assertTrue(
            "玻璃投影透明度应柔和克制：alpha=${shadow.color.alpha}",
            shadow.color.alpha in 0.015f..0.035f,
        )
        assertEquals("BottomSheet 与 PageDialog 应共用同一面板分组卡底色", sheetCardColor, dialogCardColor)
        assertEquals("深色面板分组卡应复用 GlassCardDefaults.color()", expectedDarkCardColor, darkCardColor)
        assertNotEquals("浅色面板分组卡不应与面板底色同色", lightPanel, sheetCardColor)
        assertNotEquals("深色面板分组卡不应与面板底色同色", darkPanel, darkCardColor)
    }

    @Test
    fun topBarGlassButtonRendersVisibleTranslucentPillOverSurface() {
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Box(Modifier.fillMaxSize().background(MiuixTheme.colorScheme.surface)) {
                    PageTopBar(
                        title = "顶栏圆钮",
                        isContentScrolled = false,
                        navigationIcon = {
                            IconActionButton(
                                icon = ZetaIcons.Plus,
                                contentDescription = "打开侧栏",
                                onClick = {},
                            )
                        },
                    )
                }
            }
        }
        compose.waitForIdle()

        val bitmap = compose.onRoot().captureToImage().asAndroidBitmap()
        val bounds = compose.onNodeWithContentDescription("打开侧栏").getBoundsInRoot()
        val d = compose.density.density
        val pillX = (((bounds.left + bounds.right) * 0.5f).value * d).toInt()
        val pillY = ((bounds.top + 5.dp).value * d).toInt()
        val bgX = ((bounds.right + 12.dp).value * d).toInt()
        val bgY = pillY
        val pillPixel = bitmap.getPixel(pillX, pillY)
        val bgPixel = bitmap.getPixel(bgX, bgY)
        assertNotEquals(
            "顶栏圆钮应画出与页面底色区分的半透明圆形底板：pill=#${Integer.toHexString(pillPixel)} bg=#${Integer.toHexString(bgPixel)}",
            bgPixel,
            pillPixel,
        )
    }
}
