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
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.GraphicsLayerScope
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.layout.LayoutCoordinates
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
import androidx.compose.ui.unit.Density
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
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Scaffold
import top.yukonga.miuix.kmp.blur.Backdrop
import top.yukonga.miuix.kmp.blur.rememberLayerBackdrop
import top.yukonga.miuix.kmp.glass.GlassCardDefaults
import top.yukonga.miuix.kmp.theme.MiuixTheme

/**
 * 毛玻璃背景传递与图标按钮忙态的确定性契约测试：
 * - 保证 MiuixPage / PageTopBar 顶栏槽拿到与内容区同一份页面背景，不因漏包 PageBlurHost 静默退化成实底；
 * - 保证在 PageBlurHost 下脱离顶栏的玻璃 IconActionButton 自动拿到 LocalPageBackdrop 且正常响应点击；
 * - 保证 IconActionButton 的 busy 态保持原尺寸并拦截点击。
 */
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class GlassBackdropContractTest : ComposeUiTest() {
    @Test
    fun miuixPageTopBarActionsReceiveSameBackdropAsContent() {
        var topBarBackdrop: Backdrop? = null
        var contentBackdrop: Backdrop? = null
        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                MiuixPage(
                    title = "测试页",
                    onBack = {},
                    actions = { topBarBackdrop = LocalPageBackdrop.current },
                ) {
                    item { contentBackdrop = LocalPageBackdrop.current }
                }
            }
        }
        compose.waitForIdle()

        assertNotNull("开启毛玻璃时内容区应有页面背景", contentBackdrop)
        assertNotNull("MiuixPage 顶栏 actions 槽应能读到页面背景（供顶栏菜单毛玻璃使用）", topBarBackdrop)
        assertSame("顶栏 actions 槽与内容区应共享同一份页面背景", contentBackdrop, topBarBackdrop)
    }

    @Test
    fun standaloneGlassIconActionButtonUsesPageBackdropFromHost() {
        var hostBackdrop: Backdrop? = null
        var clicks = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val backdrop = rememberPageBackdrop()
                PageBlurHost(backdrop) {
                    hostBackdrop = LocalPageBackdrop.current
                    IconActionButton(
                        icon = ZetaIcons.ArrowDown,
                        contentDescription = "回到底部",
                        glass = true,
                        onClick = { clicks++ },
                    )
                }
            }
        }
        compose.waitForIdle()

        assertNotNull("PageBlurHost 内应能拿到页面背景供脱离顶栏的玻璃圆钮使用", hostBackdrop)
        compose.onNodeWithContentDescription("回到底部").performClick()
        compose.waitForIdle()
        assertEquals(1, clicks)
    }

    @Test
    fun iconActionButtonBusyKeepsSizeAndBlocksClicks() {
        val busy = mutableStateOf(false)
        var clicks = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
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
            ZetaTheme(windowBackdrop = false) {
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
    fun pageTopBarGlassControlsSamplePageBackdropDirectly() {
        var pageBackdrop: Backdrop? = null
        var navEffectiveBackdrop: Backdrop? = null
        var actionEffectiveBackdrop: Backdrop? = null
        var actionPageBackdrop: Backdrop? = null
        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val recorded = rememberPageBackdrop()
                pageBackdrop = recorded
                PageTopBar(
                    title = "顶栏直采验证",
                    isContentScrolled = true,
                    backdrop = recorded,
                    navigationIcon = { navEffectiveBackdrop = currentGlassBackdrop() },
                    actions = {
                        actionEffectiveBackdrop = currentGlassBackdrop()
                        actionPageBackdrop = LocalPageBackdrop.current
                    },
                )
            }
        }
        compose.waitForIdle()

        assertNotNull("测试环境开启毛玻璃后应有页面背景", pageBackdrop)
        assertSame("顶栏左侧玻璃按钮应直接采样页面背景", pageBackdrop, navEffectiveBackdrop)
        assertSame("顶栏右侧玻璃按钮应直接采样页面背景", pageBackdrop, actionEffectiveBackdrop)
        assertSame("顶栏内的 LocalPageBackdrop 应指向原始页面背景供弹出菜单使用", pageBackdrop, actionPageBackdrop)
    }

    @Test
    fun glassSearchFieldExpandedUsesIconCancelButtonNotText() {
        val expanded = mutableStateOf(true)
        var cancelled = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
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
            ZetaTheme(windowBackdrop = false) {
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
            ZetaTheme(windowBackdrop = false) {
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
                                applied = "high",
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
            ZetaTheme(windowBackdrop = false) {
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
                        backdrop = null,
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
            ZetaTheme(windowBackdrop = false) {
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
            ZetaTheme(windowBackdrop = false) {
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
    fun miuixPageBottomBarProvidesPageBackdropAndInGlassBarContext() {
        var pageBackdrop: Backdrop? = null
        var bottomEffectiveBackdrop: Backdrop? = null
        var bottomInGlassBar = false
        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                MiuixPage(
                    title = "底栏直采验证",
                    onBack = {},
                    bottomBar = {
                        bottomEffectiveBackdrop = currentGlassBackdrop()
                        bottomInGlassBar = LocalInGlassTopBar.current
                        Box(Modifier.fillMaxWidth().height(48.dp))
                    },
                ) {
                    item { pageBackdrop = LocalPageBackdrop.current }
                }
            }
        }
        compose.waitForIdle()

        assertNotNull("测试环境开启毛玻璃后应有页面背景", pageBackdrop)
        assertSame("底栏玻璃控件应直接采样页面背景", pageBackdrop, bottomEffectiveBackdrop)
        assertTrue("底栏应下发 LocalInGlassTopBar 供栏内玻璃控件使用", bottomInGlassBar)
    }

    @Test
    fun glassPanelSuppressesNestedBackdropSamplingWhileKeepingPageBackdropForPopups() {
        var pageRef: Backdrop? = null
        var outsideBackdrop: Backdrop? = null
        var insideBackdrop: Backdrop? = null
        var insidePageBackdrop: Backdrop? = null
        var insideGlassTopBar = true
        var modalOnGlassPanel = true
        var modalBackdrop: Backdrop? = null
        var composerToolsBackdrop: Backdrop? = null
        var composerInGlassPanel = false
        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val page = rememberPageBackdrop()
                val modalPage = rememberPageBackdrop()
                pageRef = page
                PageBlurHost(page) {
                    EdgeBarHost {
                        outsideBackdrop = currentGlassBackdrop()
                        OnGlassPanel {
                            insideBackdrop = currentGlassBackdrop()
                            insidePageBackdrop = LocalPageBackdrop.current
                            insideGlassTopBar = LocalInGlassTopBar.current
                            // 模拟从输入浮岛打开全屏看图页（PageBlurHost 需隔断外层 OnGlassPanel）
                            PageBlurHost(modalPage) {
                                modalOnGlassPanel = LocalOnGlassPanel.current
                                modalBackdrop = currentGlassBackdrop()
                            }
                        }
                        TestComposer(
                            tools = {
                                composerInGlassPanel = LocalOnGlassPanel.current
                                composerToolsBackdrop = currentGlassBackdrop()
                            },
                        )
                    }
                }
            }
        }
        compose.waitForIdle()

        assertSame("玻璃面板外应直接采样页面背景", pageRef, outsideBackdrop)
        assertNull("OnGlassPanel 内应禁止二次采样底层背景", insideBackdrop)
        assertFalse("OnGlassPanel 内应清除 LocalInGlassTopBar 防止边栏样式泄漏", insideGlassTopBar)
        assertNotNull("OnGlassPanel 内仍应保留 LocalPageBackdrop 供弹出菜单取样", insidePageBackdrop)
        assertFalse("OnGlassPanel 内开启的新 PageBlurHost 应重置 LocalOnGlassPanel", modalOnGlassPanel)
        assertNotNull("新 PageBlurHost 内的玻璃按钮应能正常取到新页面背景", modalBackdrop)
        assertTrue("Composer 内部工具槽应位于 OnGlassPanel 内", composerInGlassPanel)
        assertNull("Composer 内部按钮不应绕过输入浮岛二次采样底栏背景", composerToolsBackdrop)
    }

    @Test
    fun busyClearGlassButtonBlocksClicksEvenWhenEnabledIsTrue() {
        var clicks = 0
        compose.setContent {
            ZetaTheme(windowBackdrop = false) {
                ClearGlassButton(
                    onClick = { clicks++ },
                    backdrop = null,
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
    fun softGlowGlassMaterialsPairWithLightAndDarkThemes() {
        var lightThinBlur = 0f
        var darkThinBlur = 0f
        var lightFloatBlur = 0f
        var darkFloatBlur = 0f
        var lightPanelBlur = 0f
        var darkPanelBlur = 0f
        var squircleEnabledInTheme = true
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = true) {
                lightThinBlur = ClearGlass.thinMaterial().blurRadius.value
                lightFloatBlur = ClearGlass.floatPanelMaterial().blurRadius.value
                lightPanelBlur = ClearGlass.panelMaterial().blurRadius.value
                squircleEnabledInTheme = top.yukonga.miuix.kmp.squircle.LocalSquircleEnabled.current
            }
            ZetaTheme(darkTheme = true, windowBackdrop = true) {
                darkThinBlur = ClearGlass.thinMaterial().blurRadius.value
                darkFloatBlur = ClearGlass.floatPanelMaterial().blurRadius.value
                darkPanelBlur = ClearGlass.panelMaterial().blurRadius.value
            }
        }
        compose.waitForIdle()

        assertFalse("主界面默认应关闭着色器离屏超椭圆以走轻量路径圆角", squircleEnabledInTheme)
        assertTrue(
            "浅色/深色边栏均应启用 puredThinGlass 20dp 降采样模糊",
            lightThinBlur == 20f && darkThinBlur == 20f,
        )
        assertTrue(
            "输入浮岛应采用 popupViewGlass 60dp 柔光磨砂",
            lightFloatBlur == 60f && darkFloatBlur == 60f,
        )
        assertTrue("底部面板应采用 dialogGlass 60dp 柔光磨砂", lightPanelBlur == 60f && darkPanelBlur == 60f)
    }

    @Test
    fun pageTopBarEmitsFloatingStateOnlyWhenContentScrolled() {
        var unscrolledFloating = true
        var scrolledFloating = false
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = true) {
                val backdrop = rememberPageBackdrop()
                PageTopBar(
                    title = "顶栏浮动态",
                    isContentScrolled = false,
                    backdrop = backdrop,
                    navigationIcon = { unscrolledFloating = LocalGlassBarFloating.current },
                )
                PageTopBar(
                    title = "顶栏滚动态",
                    isContentScrolled = true,
                    backdrop = backdrop,
                    navigationIcon = { scrolledFloating = LocalGlassBarFloating.current },
                )
            }
        }
        compose.waitForIdle()

        assertFalse("停在顶部时顶栏圆钮浮动标记应为 false（走静态圆底、不跑实时模糊）", unscrolledFloating)
        assertTrue("内容滚入顶栏下方时应浮现柔光圆底", scrolledFloating)
    }

    @Test
    fun restingTopBarButtonRendersCircularPillWithoutSamplingBackdrop() {
        var scrolled by mutableStateOf(false)
        var drawBackdropCalls = 0
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = true) {
                val real = rememberPageBackdrop()!!
                val countingBackdrop =
                    object : Backdrop by real {
                        override fun DrawScope.drawBackdrop(
                            density: Density,
                            coordinates: LayoutCoordinates?,
                            layerBlock: (GraphicsLayerScope.() -> Unit)?,
                            downscaleFactor: Float,
                        ) {
                            drawBackdropCalls++
                            with(real) {
                                drawBackdrop(density, coordinates, layerBlock, downscaleFactor)
                            }
                        }
                    }
                Box(Modifier.fillMaxSize()) {
                    Box(
                        Modifier.fillMaxSize()
                            .background(MiuixTheme.colorScheme.surface)
                            .pageBlurSource(real),
                    )
                    PageTopBar(
                        title = "顶栏圆钮",
                        isContentScrolled = scrolled,
                        backdrop = countingBackdrop,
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

        assertEquals("停在顶部时顶栏圆钮应使用静态圆底，零 drawBackdrop 背景采样", 0, drawBackdropCalls)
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
            "停在顶部时顶栏圆钮仍应画出与页面底色区分的圆形底板：pill=#${Integer.toHexString(pillPixel)} bg=#${Integer.toHexString(bgPixel)}",
            bgPixel,
            pillPixel,
        )

        scrolled = true
        compose.waitForIdle()
        assertTrue("内容滚入顶栏下方后应开启实时背景采样柔光圆底", drawBackdropCalls > 0)
    }

    @Test
    fun clearGlassAndPanelCardsRespectBlurDisabledFallbackHierarchy() {
        var drawBackdropCalls = 0
        var fallbackInvoked = 0
        var lightBlurOffCard = Color.Unspecified
        var lightBlurOffPanel = Color.Unspecified
        var darkBlurOffCard = Color.Unspecified
        var darkBlurOffPanel = Color.Unspecified
        var lightNullBackdropCard = Color.Unspecified
        var lightNullBackdropPanel = Color.Unspecified
        var darkNullBackdropCard = Color.Unspecified
        var darkNullBackdropPanel = Color.Unspecified

        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                lightBlurOffCard = ClearGlass.panelCardColor()
                lightBlurOffPanel = ClearGlass.panelFallbackColor()
                val raw = rememberLayerBackdrop()
                val countingBackdrop =
                    object : Backdrop by raw {
                        override fun DrawScope.drawBackdrop(
                            density: Density,
                            coordinates: LayoutCoordinates?,
                            layerBlock: (GraphicsLayerScope.() -> Unit)?,
                            downscaleFactor: Float,
                        ) {
                            drawBackdropCalls++
                            with(raw) {
                                drawBackdrop(density, coordinates, layerBlock, downscaleFactor)
                            }
                        }
                    }
                Box(Modifier.fillMaxSize()) {
                    Box(
                        Modifier.size(48.dp)
                            .clearGlass(
                                backdrop = countingBackdrop,
                                shape = CapsuleGlassShape,
                                fallback = {
                                    fallbackInvoked++
                                    Modifier.testTag("fallback-hit")
                                },
                            ),
                    )
                }
            }
            ZetaTheme(darkTheme = true, windowBackdrop = false) {
                darkBlurOffCard = ClearGlass.panelCardColor()
                darkBlurOffPanel = ClearGlass.panelFallbackColor()
            }
            ZetaTheme(darkTheme = false, windowBackdrop = true) {
                lightNullBackdropCard = ClearGlass.panelCardColor()
                lightNullBackdropPanel = ClearGlass.panelFallbackColor()
            }
            ZetaTheme(darkTheme = true, windowBackdrop = true) {
                darkNullBackdropCard = ClearGlass.panelCardColor()
                darkNullBackdropPanel = ClearGlass.panelFallbackColor()
            }
        }
        compose.waitForIdle()

        assertTrue("关闭毛玻璃时即使传入非空 Backdrop 也应走调用方 fallback", fallbackInvoked > 0)
        compose.onNodeWithTag("fallback-hit").fetchSemanticsNode()
        assertEquals("关闭毛玻璃时不应对传入 Backdrop 发起实时 drawBackdrop 采样", 0, drawBackdropCalls)
        assertNotEquals("浅色关闭毛玻璃回退模式下弹层分组卡不应与底板同色", lightBlurOffPanel, lightBlurOffCard)
        assertNotEquals("深色关闭毛玻璃回退模式下弹层分组卡不应与底板同色", darkBlurOffPanel, darkBlurOffCard)
        assertNotEquals("浅色无页面背景时弹层分组卡不应与底板同色", lightNullBackdropPanel, lightNullBackdropCard)
        assertNotEquals("深色无页面背景时弹层分组卡不应与底板同色", darkNullBackdropPanel, darkNullBackdropCard)
    }

    @Test
    fun sheetsAndDialogsKeepLiveGlassCardColorAcrossRootScaffoldOverlay() {
        var liveSheetCardColor = Color.Unspecified
        var liveDialogCardColor = Color.Unspecified
        var expectedLiveGlassCardColor = Color.Unspecified
        var expectedPaneCardColor = Color.Unspecified
        var blurOffSheetCardColor = Color.Unspecified
        var blurOffDialogCardColor = Color.Unspecified
        var blurOffPanelFallbackColor = Color.Unspecified
        var nullBackdropSheetCardColor = Color.Unspecified
        var nullBackdropDialogCardColor = Color.Unspecified
        var nullBackdropPanelFallbackColor = Color.Unspecified

        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = true) {
                expectedLiveGlassCardColor = GlassCardDefaults.color()
                Scaffold {
                    PageBlurHost(rememberPageBackdrop()) {
                        Box(Modifier.fillMaxSize()) {
                            PageBottomSheet(show = true, onDismissRequest = {}) {
                                GlassSectionCard {
                                    liveSheetCardColor = ClearGlass.panelCardColor()
                                }
                            }
                            PageDialog(
                                show = true,
                                onDismissRequest = {},
                                customContent = {
                                    GlassSectionCard {
                                        liveDialogCardColor = ClearGlass.panelCardColor()
                                    }
                                },
                            ) {}
                        }
                    }
                }
            }
            ZetaTheme(darkTheme = false, windowBackdrop = false) {
                expectedPaneCardColor = paneCardColor()
                blurOffPanelFallbackColor = ClearGlass.panelFallbackColor()
                Scaffold {
                    PageBlurHost(rememberPageBackdrop()) {
                        Box(Modifier.fillMaxSize()) {
                            PageBottomSheet(show = true, onDismissRequest = {}) {
                                GlassSectionCard {
                                    blurOffSheetCardColor = ClearGlass.panelCardColor()
                                }
                            }
                            PageDialog(
                                show = true,
                                onDismissRequest = {},
                                customContent = {
                                    GlassSectionCard {
                                        blurOffDialogCardColor = ClearGlass.panelCardColor()
                                    }
                                },
                            ) {}
                        }
                    }
                }
            }
            ZetaTheme(darkTheme = false, windowBackdrop = true) {
                nullBackdropPanelFallbackColor = ClearGlass.panelFallbackColor()
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        PageBottomSheet(show = true, onDismissRequest = {}) {
                            GlassSectionCard {
                                nullBackdropSheetCardColor = ClearGlass.panelCardColor()
                            }
                        }
                        PageDialog(
                            show = true,
                            onDismissRequest = {},
                            customContent = {
                                GlassSectionCard {
                                    nullBackdropDialogCardColor = ClearGlass.panelCardColor()
                                }
                            },
                        ) {}
                    }
                }
            }
        }
        compose.waitForIdle()

        assertEquals(
            "跨越根 Scaffold 后，有背景的实时柔光 BottomSheet 内分组卡应保持 GlassCardDefaults 半透明底色",
            expectedLiveGlassCardColor,
            liveSheetCardColor,
        )
        assertEquals(
            "跨越根 Scaffold 后，有背景的实时柔光 PageDialog 内分组卡应保持 GlassCardDefaults 半透明底色",
            expectedLiveGlassCardColor,
            liveDialogCardColor,
        )
        assertEquals(
            "关闭毛玻璃回退模式下 BottomSheet 分组卡应等于 paneCardColor",
            expectedPaneCardColor,
            blurOffSheetCardColor,
        )
        assertNotEquals(
            "关闭毛玻璃回退模式下 BottomSheet 分组卡不应与底板同色",
            blurOffPanelFallbackColor,
            blurOffSheetCardColor,
        )
        assertEquals(
            "关闭毛玻璃回退模式下 PageDialog 分组卡应等于 paneCardColor",
            expectedPaneCardColor,
            blurOffDialogCardColor,
        )
        assertNotEquals(
            "关闭毛玻璃回退模式下 PageDialog 分组卡不应与底板同色",
            blurOffPanelFallbackColor,
            blurOffDialogCardColor,
        )
        assertEquals(
            "无页面背景回退模式下 BottomSheet 分组卡应等于 paneCardColor",
            expectedPaneCardColor,
            nullBackdropSheetCardColor,
        )
        assertNotEquals(
            "无页面背景回退模式下 BottomSheet 分组卡不应与底板同色",
            nullBackdropPanelFallbackColor,
            nullBackdropSheetCardColor,
        )
        assertEquals(
            "无页面背景回退模式下 PageDialog 分组卡应等于 paneCardColor",
            expectedPaneCardColor,
            nullBackdropDialogCardColor,
        )
        assertNotEquals(
            "无页面背景回退模式下 PageDialog 分组卡不应与底板同色",
            nullBackdropPanelFallbackColor,
            nullBackdropDialogCardColor,
        )
    }
}
