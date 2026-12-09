package com.dzshzx.zeta.ui.components.miuix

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
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.GraphicsLayerScope
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.test.getBoundsInRoot
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.height
import androidx.compose.ui.unit.width
import com.dzshzx.zeta.core.Harnesses
import com.dzshzx.zeta.core.UsageView
import com.dzshzx.zeta.core.conv.HostCpu
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.shots.ShotTest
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
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNotSame
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.blur.Backdrop

/**
 * 毛玻璃背景传递与图标按钮忙态的确定性契约测试：
 * - 保证 MiuixPage / PageTopBar 顶栏槽拿到与内容区同一份页面背景，不因漏包 PageBlurHost 静默退化成实底；
 * - 保证在 PageBlurHost 下脱离顶栏的玻璃 IconActionButton 自动拿到 LocalPageBackdrop 且正常响应点击；
 * - 保证 IconActionButton 的 busy 态保持原尺寸并拦截点击。
 */
class GlassBackdropContractTest : ShotTest() {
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
    fun pageTopBarGlassControlsSampleEdgeBarBackdropInSeries() {
        var pageBackdrop: Backdrop? = null
        var navEffectiveBackdrop: Backdrop? = null
        var actionEffectiveBackdrop: Backdrop? = null
        var actionPageBackdrop: Backdrop? = null
        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val recorded = rememberPageBackdrop()
                pageBackdrop = recorded
                PageTopBar(
                    title = "顶栏串联验证",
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
        assertNotNull("顶栏左侧槽应拿到边栏合成背景", navEffectiveBackdrop)
        assertNotNull("顶栏右侧槽应拿到边栏合成背景", actionEffectiveBackdrop)
        assertNotSame("顶栏左侧玻璃按钮必须串联采样边栏合成背景而非原始页面图", pageBackdrop, navEffectiveBackdrop)
        assertNotSame("顶栏右侧玻璃按钮必须串联采样边栏合成背景而非原始页面图", pageBackdrop, actionEffectiveBackdrop)
        assertSame("顶栏左右两侧按钮应共享同一份边栏合成背景", navEffectiveBackdrop, actionEffectiveBackdrop)
        assertSame("顶栏内的 LocalPageBackdrop 仍应指向原始页面背景供弹出菜单使用", pageBackdrop, actionPageBackdrop)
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
    fun miuixPageBottomBarProvidesEdgeBackdropAndInGlassBarContext() {
        var pageBackdrop: Backdrop? = null
        var bottomEffectiveBackdrop: Backdrop? = null
        var bottomInGlassBar = false
        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                MiuixPage(
                    title = "底栏串联验证",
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
        assertNotNull("底栏应拿到边栏合成背景", bottomEffectiveBackdrop)
        assertNotSame("底栏玻璃控件应串联采样边栏合成背景而非原始页面图", pageBackdrop, bottomEffectiveBackdrop)
        assertTrue("底栏应下发 LocalInGlassTopBar 供栏内玻璃控件使用", bottomInGlassBar)
    }

    @Test
    fun glassPanelSuppressesNestedBackdropSamplingWhileKeepingPageBackdropForPopups() {
        var outsideBackdrop: Backdrop? = null
        var insideBackdrop: Backdrop? = null
        var insidePageBackdrop: Backdrop? = null
        var insideEdgeBackdrop: Backdrop? = null
        var insideGlassTopBar = true
        var modalOnGlassPanel = true
        var modalBackdrop: Backdrop? = null
        var composerToolsBackdrop: Backdrop? = null
        var composerInGlassPanel = false
        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val page = rememberPageBackdrop()
                val modalPage = rememberPageBackdrop()
                PageBlurHost(page) {
                    val edge = rememberEdgeBarGlass(page!!)
                    EdgeBarBackdropHost(edge.buttons) {
                        outsideBackdrop = currentGlassBackdrop()
                        OnGlassPanel {
                            insideBackdrop = currentGlassBackdrop()
                            insidePageBackdrop = LocalPageBackdrop.current
                            insideEdgeBackdrop = LocalEdgeBarBackdrop.current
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

        assertNotNull("玻璃面板外应能取到边栏合成背景", outsideBackdrop)
        assertNull("OnGlassPanel 内应禁止二次采样底层背景", insideBackdrop)
        assertNull("OnGlassPanel 内应清除 LocalEdgeBarBackdrop", insideEdgeBackdrop)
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
    fun clearGlassStylesGuardContrastAgainstOppositeToneBackdrops() {
        var lightBrightness = 0f
        var lightColorWhite = 0f
        var darkDarker = 0f
        compose.setContent {
            ZetaTheme(darkTheme = false, windowBackdrop = true) {
                val light = ClearGlass.style()
                lightBrightness = light.blend.brightness
                lightColorWhite = light.inner.colorWhite
            }
            ZetaTheme(darkTheme = true, windowBackdrop = true) {
                val dark = ClearGlass.style()
                darkDarker = dark.blend.darker
            }
        }
        compose.waitForIdle()

        assertTrue("浅色玻璃应配置暗背景托亮避免黑底黑图标", lightBrightness > 0f && lightColorWhite > 0f)
        assertTrue("深色玻璃应开启亮背景自适应压暗避免白底白图标", darkDarker > 0f)
    }

    @Test
    fun bottomBarShrinkInvalidatesPinnedGlassPanelBackdropDraw() {
        val expanded = mutableStateOf(true)
        var drawCount = 0
        var panelTopY = Float.NaN
        var edgeGlass: EdgeBarGlass? = null
        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val page = rememberPageBackdrop()
                Box(Modifier.size(320.dp, 600.dp)) {
                    Box(Modifier.fillMaxSize().pageBlurSource(page))
                    val bottomGlass = rememberEdgeBarGlass(page!!)
                    edgeGlass = bottomGlass
                    val countingBackdrop =
                        remember(bottomGlass.buttons) {
                            CountingBackdrop(bottomGlass.buttons) { drawCount++ }
                        }
                    Box(Modifier.align(Alignment.BottomCenter).fillMaxWidth()) {
                        Box(Modifier.matchParentSize().bottomBarGlass(bottomGlass))
                        EdgeBarBackdropHost(countingBackdrop) {
                            Column(Modifier.fillMaxWidth()) {
                                CollapsibleEdgeBarSpacer(expanded::value)
                                Box(
                                    Modifier.fillMaxWidth()
                                        .height(80.dp)
                                        .onGloballyPositioned {
                                            panelTopY = it.positionInWindow().y
                                        }
                                        .chatPanelSurface(),
                                )
                            }
                        }
                    }
                }
            }
        }
        compose.waitForIdle()

        val glass = edgeGlass!!
        val boundsBefore = glass.bounds
        val topBefore = panelTopY
        val drawsBefore = drawCount
        assertTrue("初始绘制应采样边栏背景", drawsBefore > 0)

        expanded.value = false
        compose.waitForIdle()

        val boundsAfter = glass.bounds
        assertEquals("贴底浮岛自身窗口纵坐标应保持不变", topBefore, panelTopY, 0.5f)
        assertTrue("收起上方条后底栏背景应明显变矮", boundsAfter.size.height < boundsBefore.size.height)
        assertTrue(
            "收起上方条后底栏背景顶边应下移",
            boundsAfter.positionInWindow.y > boundsBefore.positionInWindow.y,
        )
        assertTrue(
            "底栏缩高但贴底浮岛位置未变时仍应重录采样偏移（前=$drawsBefore，后=$drawCount）",
            drawCount > drawsBefore,
        )
    }

    @Test
    fun edgeBarGlassPreservesGeometryWhenPageBackdropRebuildsWithoutRelayout() {
        val useSecondPage = mutableStateOf(false)
        var currentGlass: EdgeBarGlass? = null
        compose.setContent {
            ZetaTheme(windowBackdrop = true) {
                val pageA = rememberPageBackdrop()!!
                val pageB = rememberPageBackdrop()!!
                val activePage = if (useSecondPage.value) pageB else pageA
                Box(Modifier.size(320.dp, 600.dp)) {
                    Box(Modifier.fillMaxSize().pageBlurSource(activePage))
                    val bottomGlass = rememberEdgeBarGlass(activePage)
                    currentGlass = bottomGlass
                    Box(Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(80.dp)) {
                        Box(Modifier.matchParentSize().bottomBarGlass(bottomGlass))
                    }
                }
            }
        }
        compose.waitForIdle()

        val first = checkNotNull(currentGlass)
        assertNotNull("初始定位后应记录边栏坐标", first.geometry.coordinates)
        assertTrue("初始定位后应记录非零边栏高度", first.bounds.size.height > 0)

        useSecondPage.value = true
        compose.waitForIdle()

        val second = checkNotNull(currentGlass)
        assertNotSame("页面背景换新实例时应返回新的不可变 EdgeBarGlass", first, second)
        assertSame("页面背景换新实例且布局未变时应复用既有几何状态", first.geometry, second.geometry)
        assertNotNull("换新实例后底层绘制坐标不应重置为 null", second.geometry.coordinates)
        assertEquals("换新实例后边栏边界快照应保持一致", first.bounds, second.bounds)
    }
}

@Composable
private fun CollapsibleEdgeBarSpacer(expanded: () -> Boolean) {
    if (expanded()) Box(Modifier.fillMaxWidth().height(160.dp))
}

private class CountingBackdrop(
    private val delegate: Backdrop,
    private val onDraw: () -> Unit,
) : Backdrop by delegate {
    override fun DrawScope.drawBackdrop(
        density: Density,
        coordinates: LayoutCoordinates?,
        layerBlock: (GraphicsLayerScope.() -> Unit)?,
        downscaleFactor: Float,
    ) {
        onDraw()
        with(delegate) { drawBackdrop(density, coordinates, layerBlock, downscaleFactor) }
    }
}
