package com.dzshzx.zeta.ui.components.miuix

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Alignment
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
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.ComposeUiTest
import com.dzshzx.zeta.ui.app.ZetaTheme
import com.dzshzx.zeta.ui.chat.BackToBottomButton
import com.dzshzx.zeta.ui.chat.BarButton
import com.dzshzx.zeta.ui.chat.Composer
import com.dzshzx.zeta.ui.chat.EffortChip
import com.dzshzx.zeta.ui.chat.PermissionModeChip
import com.dzshzx.zeta.ui.chat.UsageButton
import com.dzshzx.zeta.ui.chat.permissionModeLabel
import com.dzshzx.zeta.ui.components.emptyStableList
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.robolectric.annotation.GraphicsMode
import top.yukonga.miuix.kmp.basic.Icon
import top.yukonga.miuix.kmp.basic.Scaffold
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
    fun elevatedIconActionButtonDisabledAndBusyClearClickSemantics() {
        val enabled = mutableStateOf(true)
        val busy = mutableStateOf(false)
        var clicks = 0
        compose.setContent {
            ZetaTheme {
                CompositionLocalProvider(LocalInFloatingBar provides true) {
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
        assertFalse("实色圆钮禁用态不应残留 OnClick 语义", SemanticsActions.OnClick in disabledNode.config)

        enabled.value = true
        busy.value = true
        compose.waitForIdle()
        val busyNode = compose.onNodeWithContentDescription("保存").fetchSemanticsNode()
        assertTrue("忙态应标记 Disabled 语义", SemanticsProperties.Disabled in busyNode.config)
        assertFalse("实色圆钮忙态不应残留 OnClick 语义", SemanticsActions.OnClick in busyNode.config)
        assertEquals("禁用和忙态都不应触发回调", 1, clicks)
    }

    @Test
    fun searchFieldExpandedUsesIconCancelButtonNotText() {
        val expanded = mutableStateOf(true)
        var cancelled = 0
        compose.setContent {
            ZetaTheme {
                SearchField(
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
                    elevated = true,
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
                                harness = Harnesses.AGY,
                                mode = "auto",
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

        val barDescriptions =
            listOf(
                Strings.composerAttach(),
                Strings.composerPermissionMode(permissionModeLabel("auto")),
                Strings.composerContextUsagePercent(50),
                Strings.composerStop(),
            )
        val stopBounds =
            compose.onNodeWithContentDescription(Strings.composerStop()).getBoundsInRoot()
        assertEquals("底栏停止键应保持 36dp 紧凑尺寸", 36f, stopBounds.height.value, 0.5f)
        for (desc in barDescriptions) {
            val bounds = compose.onNodeWithContentDescription(desc).getBoundsInRoot()
            assertEquals("$desc 宽度应与停止键一致", stopBounds.width.value, bounds.width.value, 0.5f)
            assertEquals("$desc 高度应与停止键一致", stopBounds.height.value, bounds.height.value, 0.5f)
        }
        val backBounds =
            compose.onNodeWithContentDescription(Strings.chatScrollToBottom()).getBoundsInRoot()
        assertEquals(
            "回底按钮热区高度应与底栏钮一致",
            stopBounds.height.value,
            backBounds.height.value,
            0.5f,
        )
        val permBounds =
            compose
                .onNodeWithContentDescription(
                    Strings.composerPermissionMode(permissionModeLabel("auto")),
                )
                .getBoundsInRoot()
        val usageBounds =
            compose
                .onNodeWithContentDescription(Strings.composerContextUsagePercent(50))
                .getBoundsInRoot()
        val gapToPerm = usageBounds.left.value - permBounds.right.value
        val gapToStop = stopBounds.left.value - usageBounds.right.value
        assertTrue("左侧工具应紧邻排列、右侧仅留停止键", gapToPerm < gapToStop)

        compose.onNodeWithContentDescription("测试底栏钮").performClick()
        compose.waitForIdle()
        assertEquals(1, clicks)

        enabled.value = false
        compose.waitForIdle()
        val disabledNode = compose.onNodeWithContentDescription("测试底栏钮").fetchSemanticsNode()
        assertTrue("禁用态应标记 Disabled 语义", SemanticsProperties.Disabled in disabledNode.config)
        assertFalse("实色底栏钮禁用态不应残留 OnClick 语义", SemanticsActions.OnClick in disabledNode.config)
    }

    @Test
    fun elevatedDropdownPillAndSearchInputAlignWithFloatingPillHeight() {
        compose.setContent {
            ZetaTheme {
                Column {
                    DropdownPill(
                        text = "本机",
                        chevronDescription = "切换设备",
                        onClick = {},
                        elevated = true,
                        modifier = Modifier.testTag("dropdown-elevated"),
                    )
                    DropdownPill(
                        text = "扁平",
                        chevronDescription = "切换选项",
                        onClick = {},
                        elevated = false,
                        modifier = Modifier.testTag("dropdown-plain"),
                    )
                    SearchInputField(
                        query = "",
                        onQueryChange = {},
                        expanded = false,
                        onExpandedChange = {},
                        label = "搜索",
                        elevated = true,
                        modifier = Modifier.testTag("search-elevated"),
                    )
                }
            }
        }
        compose.waitForIdle()

        val elevatedDropdownHeight =
            compose.onNodeWithTag("dropdown-elevated").getBoundsInRoot().height
        val plainDropdownHeight = compose.onNodeWithTag("dropdown-plain").getBoundsInRoot().height
        val elevatedSearchHeight = compose.onNodeWithTag("search-elevated").getBoundsInRoot().height
        assertEquals(
            "浮起态 DropdownPill 高度应对齐 FloatingPillHeight",
            FloatingPillHeight.value,
            elevatedDropdownHeight.value,
            0.5f,
        )
        assertEquals(
            "非浮起态 DropdownPill 高度应统一收敛到 36dp（ZetaControlSize.Md）",
            36.dp.value,
            plainDropdownHeight.value,
            0.5f,
        )
        assertEquals(
            "SearchInputField 高度应对齐 FloatingPillHeight",
            FloatingPillHeight.value,
            elevatedSearchHeight.value,
            0.5f,
        )
    }

    @Test
    fun disabledElevatedIconActionButtonPreservesCallerTestTagAndSemantics() {
        var clicks = 0
        compose.setContent {
            ZetaTheme {
                IconActionButton(
                    icon = MiuixSymbolIcons.Ok,
                    contentDescription = "提交",
                    modifier = Modifier.testTag("solid-submit-btn"),
                    enabled = false,
                    holdDownState = true,
                    elevated = true,
                    onClick = { clicks++ },
                )
            }
        }
        compose.waitForIdle()

        val node = compose.onNodeWithTag("solid-submit-btn").fetchSemanticsNode()
        assertEquals(Role.Button, node.config[SemanticsProperties.Role])
        assertTrue("禁用态应标记 Disabled 语义", SemanticsProperties.Disabled in node.config)
        assertFalse("实色圆钮禁用态不应残留 OnClick 语义", SemanticsActions.OnClick in node.config)
        compose.onNodeWithTag("solid-submit-btn").performClick()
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
    fun miuixPageBottomBarProvidesInFloatingBarContext() {
        var bottomInFloatingBar = false
        compose.setContent {
            ZetaTheme {
                MiuixPage(
                    title = "底栏上下文验证",
                    onBack = {},
                    bottomBar = {
                        bottomInFloatingBar = LocalInFloatingBar.current
                        Box(Modifier.fillMaxWidth().height(48.dp))
                    },
                ) {}
            }
        }
        compose.waitForIdle()

        assertTrue("底栏应下发 LocalInFloatingBar 供栏内实色浮起控件使用", bottomInFloatingBar)
    }

    @Test
    fun inPanelSurfaceClearsFloatingBarContextAndMarksComposerTools() {
        var insidePanel = false
        var insideFloatingBar = true
        var composerInPanel = false
        compose.setContent {
            ZetaTheme {
                FloatingBarHost {
                    InPanelSurface {
                        insidePanel = LocalInPanelSurface.current
                        insideFloatingBar = LocalInFloatingBar.current
                        Box(Modifier.size(48.dp).solidCapsule().testTag("panel-capsule-hit"))
                    }
                    TestComposer(tools = { composerInPanel = LocalInPanelSurface.current })
                }
            }
        }
        compose.waitForIdle()

        assertTrue("InPanelSurface 内应标记 LocalInPanelSurface", insidePanel)
        assertFalse("InPanelSurface 内应清除 LocalInFloatingBar 防止边栏样式泄漏", insideFloatingBar)
        compose.onNodeWithTag("panel-capsule-hit").fetchSemanticsNode()
        assertTrue("Composer 内部工具槽应位于 InPanelSurface 内", composerInPanel)
    }

    @Test
    fun busySolidCircleButtonBlocksClicksEvenWhenEnabledIsTrue() {
        var clicks = 0
        compose.setContent {
            ZetaTheme {
                SolidCircleButton(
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
            attachments = emptyStableList(),
            files = emptyStableList(),
            onPickMedia = {},
            onTakePhoto = {},
            onPickFiles = {},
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
    fun solidPalettePairsWithLightAndDarkThemesAndAvoidsOffscreenSquircle() {
        var squircleEnabledInTheme = true
        var lightCapsule = Color.Unspecified
        var lightSearchCapsule = Color.Unspecified
        var lightFloat = Color.Unspecified
        var lightPanel = Color.Unspecified
        var lightSecondary = Color.Unspecified
        var lightPanelStroke = Color.Unspecified
        var darkCapsule = Color.Unspecified
        var darkSearchCapsule = Color.Unspecified
        var darkFloat = Color.Unspecified
        var darkPanel = Color.Unspecified
        var darkSecondary = Color.Unspecified
        var darkPanelStroke = Color.Unspecified
        var sheetCardColor = Color.Unspecified
        var dialogCardColor = Color.Unspecified
        var darkCardColor = Color.Unspecified

        compose.setContent {
            ZetaTheme(darkTheme = false) {
                squircleEnabledInTheme = LocalSquircleEnabled.current
                lightCapsule = SolidSurface.capsuleFill()
                lightSearchCapsule = SolidSurface.searchCapsuleFill()
                lightFloat = SolidSurface.floatPanelFill()
                lightPanel = SolidSurface.panelFill()
                lightSecondary = SolidSurface.secondaryPopupFill()
                lightPanelStroke = SolidSurface.panelStrokeColor()
                Scaffold {
                    Box(Modifier.fillMaxSize()) {
                        PageBottomSheet(show = true, onDismissRequest = {}) {
                            SheetSectionCard { sheetCardColor = SolidSurface.panelCardColor() }
                        }
                        PageDialog(
                            show = true,
                            onDismissRequest = {},
                            customContent = {
                                SheetSectionCard { dialogCardColor = SolidSurface.panelCardColor() }
                            },
                        ) {}
                    }
                }
            }
            ZetaTheme(darkTheme = true) {
                darkCapsule = SolidSurface.capsuleFill()
                darkSearchCapsule = SolidSurface.searchCapsuleFill()
                darkFloat = SolidSurface.floatPanelFill()
                darkPanel = SolidSurface.panelFill()
                darkSecondary = SolidSurface.secondaryPopupFill()
                darkPanelStroke = SolidSurface.panelStrokeColor()
                darkCardColor = SolidSurface.panelCardColor()
            }
        }
        compose.waitForIdle()

        assertTrue(
            "ZetaTheme 应统一启用 Miuix 原生 G2 连续超椭圆曲线",
            squircleEnabledInTheme,
        )
        assertEquals("标准发丝线描边线宽应锁定为 0.5dp", 0.5.dp, SolidSurface.StrokeWidth.dp)
        assertEquals("HyperOS 4.0 定向高光描边线宽应锁定为 0.75dp", 0.75.dp, SolidSurface.RimWidth.dp)
        val translucentFills =
            listOf(
                "lightCapsule" to lightCapsule,
                "lightSearchCapsule" to lightSearchCapsule,
                "lightFloat" to lightFloat,
                "lightPanel" to lightPanel,
                "sheetCardColor" to sheetCardColor,
                "darkCapsule" to darkCapsule,
                "darkSearchCapsule" to darkSearchCapsule,
                "darkFloat" to darkFloat,
                "darkPanel" to darkPanel,
            )
        for ((name, color) in translucentFills) {
            assertTrue(
                "HyperOS 4.0 一级浮层令牌 $name 透明度应落在 94%–98% 校准区间：alpha=${color.alpha}",
                color.alpha in 0.93f..0.985f,
            )
        }
        val opaqueFills =
            listOf(
                "lightSecondary" to lightSecondary,
                "darkSecondary" to darkSecondary,
                "darkCardColor" to darkCardColor,
            )
        for ((name, color) in opaqueFills) {
            assertEquals("二级叠层菜单与深色面板内卡 $name 必须保持 100% 不透明防双层叠透", 1f, color.alpha, 1e-4f)
        }
        assertNotEquals("浅色搜索胶囊应与默认纯白胶囊有色阶区分", lightCapsule, lightSearchCapsule)
        assertTrue("深色搜索胶囊应略亮于默认深色胶囊", darkSearchCapsule.red > darkCapsule.red)
        assertTrue(
            "浅色底部弹层 S1 描边透明度应在 8%-12% 区间：alpha=${lightPanelStroke.alpha}",
            lightPanelStroke.alpha in 0.08f..0.12f,
        )
        assertTrue(
            "深色底部弹层 S1 描边透明度应在 16%-20% 区间：alpha=${darkPanelStroke.alpha}",
            darkPanelStroke.alpha in 0.16f..0.20f,
        )
        assertEquals("BottomSheet 与 PageDialog 应共用同一面板分组卡底色", sheetCardColor, dialogCardColor)
        assertNotEquals("浅色面板分组卡不应与面板底色同色", lightPanel, sheetCardColor)
        assertNotEquals("深色面板分组卡不应与面板底色同色", darkPanel, darkCardColor)
    }

    @Test
    fun topBarSolidButtonRendersVisiblePillOverSurface() {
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
            "顶栏圆钮应画出与页面底色区分的纯实色圆形底板：pill=#${Integer.toHexString(pillPixel)} bg=#${Integer.toHexString(bgPixel)}",
            bgPixel,
            pillPixel,
        )
    }

    @Test
    fun anchoredMenuWindowDimHasUniformEdgesWithoutOuterShadowFrame() {
        val show = mutableStateOf(false)
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Scaffold {
                    Box(Modifier.fillMaxSize().background(MiuixTheme.colorScheme.surface)) {
                        Box(Modifier.align(Alignment.Center).padding(top = 80.dp)) {
                            Box(Modifier.size(width = 120.dp, height = 36.dp))
                            AnchoredMenu(
                                show = show.value,
                                entries = listOf(MenuEntry(listOf(MenuItem("复制", onClick = {})))),
                                onDismiss = { show.value = false },
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        show.value = true
        advanceUi(1000)

        val bitmap = compose.onRoot().captureToImage().asAndroidBitmap()
        val d = compose.density.density
        // 在远离居中菜单的左上空白背景带采样：外缘（4dp/10dp）与内侧（24dp/36dp）压暗亮度必须一致，
        // 防止 OverlayListPopup(popupModifier = floatingShadow(...)) 在全屏外缘画出一圈明暗分层的阴影边框。
        val sampleY = (40.dp.value * d).toInt().coerceIn(0, bitmap.height - 1)
        val outerX = (4.dp.value * d).toInt().coerceIn(0, bitmap.width - 1)
        val midEdgeX = (12.dp.value * d).toInt().coerceIn(0, bitmap.width - 1)
        val innerX = (28.dp.value * d).toInt().coerceIn(0, bitmap.width - 1)
        val outerR = android.graphics.Color.red(bitmap.getPixel(outerX, sampleY))
        val midR = android.graphics.Color.red(bitmap.getPixel(midEdgeX, sampleY))
        val innerR = android.graphics.Color.red(bitmap.getPixel(innerX, sampleY))
        assertTrue("压暗层应把浅色背景明显压暗：innerR=$innerR", innerR < 220)
        assertTrue(
            "弹卡压暗后屏幕左缘不得出现明暗分层：outerR=$outerR midR=$midR innerR=$innerR",
            kotlin.math.abs(outerR - innerR) <= 2 && kotlin.math.abs(midR - innerR) <= 2,
        )
        val topOuterY = (4.dp.value * d).toInt().coerceIn(0, bitmap.height - 1)
        val topInnerY = (32.dp.value * d).toInt().coerceIn(0, bitmap.height - 1)
        val topOuterR = android.graphics.Color.red(bitmap.getPixel(innerX, topOuterY))
        val topInnerR = android.graphics.Color.red(bitmap.getPixel(innerX, topInnerY))
        assertTrue(
            "弹卡压暗后屏幕顶缘不得出现明暗分层：topOuterR=$topOuterR topInnerR=$topInnerR",
            kotlin.math.abs(topOuterR - topInnerR) <= 2,
        )
    }

    @Test
    fun coverAnchorMenuOpensAtAnchorAndIgnoresClicksDuringExit() {
        val show = mutableStateOf(false)
        var clicks = 0
        compose.mainClock.autoAdvance = false
        compose.setContent {
            ZetaTheme(darkTheme = false) {
                Scaffold {
                    Box(Modifier.fillMaxSize().background(MiuixTheme.colorScheme.surface)) {
                        Box(
                            Modifier.align(Alignment.TopStart).padding(start = 16.dp, top = 24.dp),
                        ) {
                            Box(Modifier.testTag("anchor").size(width = 160.dp, height = 40.dp))
                            AnchoredMenu(
                                show = show.value,
                                entries =
                                    listOf(
                                        MenuEntry(
                                            listOf(MenuItem("触发操作", onClick = { clicks++ })),
                                        ),
                                    ),
                                onDismiss = { show.value = false },
                                coverAnchor = true,
                            )
                        }
                    }
                }
            }
        }
        compose.waitForIdle()
        val anchorBounds = compose.onNodeWithTag("anchor").getBoundsInRoot()
        val rootBounds = compose.onRoot().getBoundsInRoot()

        // 锚点未发生位移时打开 coverAnchor=true 菜单，首帧即应紧贴左上锚点而非回退屏幕中央
        show.value = true
        advanceUi(400)
        val itemBounds = compose.onNodeWithText("触发操作").getBoundsInRoot()
        assertTrue(
            "coverAnchor=true 菜单应贴近顶部锚点而非回退居中：itemTop=${itemBounds.top} anchorBottom=${anchorBounds.bottom} midY=${rootBounds.height / 2}",
            itemBounds.top < rootBounds.height / 3 && itemBounds.left < rootBounds.width / 2,
        )

        // 点击触发收起后处于 140ms 淡出期间再次点击，不得二次执行 onClick
        compose.onNodeWithText("触发操作").performClick()
        advanceUi(32)
        assertEquals(1, clicks)
        compose.onNodeWithText("触发操作").performClick()
        advanceUi(300)
        assertEquals("退场动画期间再次点击不得重复触发菜单回调", 1, clicks)
    }
}
