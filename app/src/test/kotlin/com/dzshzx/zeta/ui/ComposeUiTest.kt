package com.dzshzx.zeta.ui

import android.animation.ValueAnimator
import android.app.Application
import android.content.ComponentName
import android.os.Looper
import android.view.View
import androidx.activity.ComponentActivity
import androidx.compose.ui.MotionDurationScale
import androidx.compose.ui.test.ComposeUiTestConfig
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.compose.ui.test.junit4.ComposeContentTestRule
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.core.graphics.Insets
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.navigationevent.DirectNavigationEventInput
import androidx.navigationevent.NavigationEventDispatcher
import androidx.navigationevent.NavigationEventDispatcherOwner
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.rules.ActivityScenarioRule
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.core.ZetaRuntime
import com.dzshzx.zeta.ui.overlay.SnapshotNotifier
import java.lang.reflect.Field
import java.time.ZoneId
import java.util.TimeZone
import kotlin.coroutines.CoroutineContext
import kotlin.coroutines.EmptyCoroutineContext
import org.junit.Rule
import org.junit.rules.ExternalResource
import org.junit.rules.RuleChain
import org.junit.rules.TestRule
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

const val PhoneQualifiers = "w375dp-h817dp-port-520dpi"

const val TestNow = 1_795_095_540_000L

private val TestZone: ZoneId = ZoneId.of("Asia/Shanghai")

/**
 * Robolectric + Compose 界面测试基类：固定时钟与时区，提供 [compose] 规则以及等待、滚动、点按和安全区派发工具。
 *
 * 默认走 Robolectric 的 `LEGACY` 图形模式以省去 HWUI/FreeType 渲染与缓存开销；仅依赖真实 `Bitmap` 编解码、`PdfRenderer`、
 * `StaticLayout` 或既有底层排版/像素守门用例的子类须显式标注 `@GraphicsMode(GraphicsMode.Mode.NATIVE)`（由
 * [UiTestSourcesTest] 守门）；手势、IME、预测性返回、动画中间帧与视觉渐变/阴影验收一律进 `devicetest/`（见 `docs/testing.md`）。 SDK
 * 使用 Robolectric 支持的最高版本；真机系统能力（root、无障碍、悬浮窗、虚拟屏、CLI 进程）不在此层模拟，见 [Fixtures]。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37], qualifiers = PhoneQualifiers)
abstract class ComposeUiTest(motionScale: Float = 0f) {
    private val setup =
        object : ExternalResource() {
            private var defaultZone: TimeZone? = null

            override fun before() {
                // Robolectric 用例间重置主线程队列会清掉 GlobalSnapshotManager 待发消息但保留其 sent=true 标记，
                // 挂上基于主线程队列查询的快照观察者，确保后续用例的状态写入仍能可靠派发快照通知。
                SnapshotNotifier.ensureStarted()
                // View 一侧的动画（Miuix 对话框和玻璃效果用的 ValueAnimator）也直接跳到终点
                setPlatformMotionScale(0f)
                // 测试用的空 Activity 不进应用清单（免得装到手机上的包里多一个可启动入口），开测前登记给 Robolectric
                val app = ApplicationProvider.getApplicationContext<Application>()
                Shadows.shadowOf(app.packageManager)
                    .addActivityIfNotPresent(ComponentName(app, ComponentActivity::class.java))
                defaultZone = TimeZone.getDefault()
                TimeZone.setDefault(TimeZone.getTimeZone(TestZone))
                WallClock.source = { TestNow }
            }

            override fun after() {
                ZetaRuntime.ifCreated()?.host?.shutdown()
                ZetaRuntime.setForTest(null)
                TimeZone.setDefault(defaultZone)
                WallClock.source = System::currentTimeMillis
            }
        }

    /** Compose 的动画时长倍率默认按 0 算，一开始就是放完的样子；无限动画（转圈）停在固定的一帧。 需要观察动画过程的测试在构造时给 motionScale = 1。 */
    val compose: GuardedComposeRule<ActivityScenarioRule<ComponentActivity>, ComponentActivity> =
        guardedAndroidComposeRule(effectContext = FixedMotion(motionScale))

    @get:Rule val rules: RuleChain = RuleChain.outerRule(setup).around(compose)

    val app: Application
        get() = ApplicationProvider.getApplicationContext()

    protected fun setPlatformMotionScale(scale: Float) {
        ValueAnimator::class
            .java
            .getMethod("setDurationScale", Float::class.javaPrimitiveType)
            .invoke(null, scale)
    }

    fun advanceUi(ms: Long = 500) = compose.advanceUi(ms)

    /**
     * 等界面上的异步结果：每轮推一帧 Compose 时钟、执行主线程排队的消息，再看 [condition]，[timeoutMs] 毫秒内等不到就失败。页面里
     * rememberCoroutineScope 启动的协程跑在 Compose 测试的调度器上，只有推 Compose 时钟才往下走；core 的 awaitMain
     * 只执行主线程到点的消息，后台活儿（探测、读文件）慢于上一次推钟时，接续的协程就一直不跑，等这类结果要用这个。
     */
    fun awaitUi(timeoutMs: Long = 20_000, condition: () -> Boolean) {
        val deadline = System.currentTimeMillis() + timeoutMs
        while (true) {
            compose.mainClock.advanceTimeByFrame()
            shadowOf(Looper.getMainLooper()).idle()
            if (condition()) return
            if (System.currentTimeMillis() > deadline)
                throw AssertionError("等了 ${timeoutMs / 1000} 秒还没等到")
            Thread.sleep(10)
        }
    }

    /** 等后台线程投回来的结果落到界面上：有（[present]）或没有了匹配 [matcher] 的节点。 */
    fun awaitNodes(matcher: SemanticsMatcher, present: Boolean = true) = awaitUi {
        compose.onAllNodes(matcher).fetchSemanticsNodes().isNotEmpty() == present
    }

    fun SemanticsNodeInteraction.scrollIntoView(): SemanticsNodeInteraction {
        withAutoAdvance { performScrollTo() }
        return this
    }

    private fun withAutoAdvance(scroll: () -> Unit) {
        val previous = compose.mainClock.autoAdvance
        compose.mainClock.autoAdvance = true
        try {
            scroll()
        } finally {
            compose.mainClock.autoAdvance = previous
        }
    }

    fun GuardedComposeRule<*, *>.scrollListTo(text: String): SemanticsNodeInteraction {
        withAutoAdvance {
            onAllNodes(hasScrollToNodeAction()).onFirst().performScrollToNode(hasText(text))
        }
        return onNodeWithText(text)
    }

    /** 点文字是 [text] 的节点，再让时钟走过菜单、弹窗展开的动画。只认摆在界面上的节点。 */
    fun GuardedComposeRule<*, *>.tap(text: String) = tapNode(onNode(hasText(text) and IsPlaced))

    /** 节点摆在了界面上（组合了但只拿来量尺寸、没摆放的不算）。 */
    val IsPlaced = SemanticsMatcher("is placed") { it.layoutInfo.isPlaced }

    /** 界面上摆着几个文字是 [text] 的节点（只量尺寸、没摆放的不算，见 [IsPlaced]）。 */
    fun placed(text: String) =
        compose.onAllNodes(hasText(text) and IsPlaced).fetchSemanticsNodes().size

    fun dispatchWindowInsets(
        statusBars: Insets = Insets.NONE,
        navigationBars: Insets = Insets.NONE,
        displayCutout: Insets = Insets.NONE,
        ime: Insets = Insets.NONE,
        imeVisible: Boolean = ime.bottom > 0,
    ) {
        compose.runOnUiThread {
            val content = compose.activity.findViewById<View>(android.R.id.content)
            val insets =
                WindowInsetsCompat.Builder()
                    .setInsets(WindowInsetsCompat.Type.statusBars(), statusBars)
                    .setInsets(WindowInsetsCompat.Type.navigationBars(), navigationBars)
                    .setInsets(WindowInsetsCompat.Type.displayCutout(), displayCutout)
                    .setInsets(WindowInsetsCompat.Type.ime(), ime)
                    .setVisible(WindowInsetsCompat.Type.ime(), imeVisible)
                    .build()
            ViewCompat.dispatchApplyWindowInsets(content, insets)
        }
        compose.waitForIdle()
    }

    fun GuardedComposeRule<*, *>.tapNode(node: SemanticsNodeInteraction) {
        node.performClick()
        mainClock.advanceTimeBy(600)
        waitForIdle()
    }
}

/** 固定的动画时长倍率，放进测试的 effect 协程上下文：0 时动画一开始就是放完的样子，1 时按真实时长走。 */
class FixedMotion(override val scaleFactor: Float) : MotionDurationScale

internal fun createTestNavInput():
    Pair<NavigationEventDispatcherOwner, DirectNavigationEventInput> {
    val dispatcher = NavigationEventDispatcher()
    val input = DirectNavigationEventInput()
    dispatcher.addInput(input)
    val owner =
        object : NavigationEventDispatcherOwner {
            override val navigationEventDispatcher = dispatcher
        }
    return owner to input
}

private const val EmptyRootWaitMessage =
    "无已注册的活跃 Compose 根时调用 waitForIdle() 会触发 Compose 2 秒空等；非 Compose 推进请用 bridge.flush() 或 shadowOf(Looper.getMainLooper()).idle()"

inline fun <reified A : ComponentActivity> guardedAndroidComposeRule(
    effectContext: CoroutineContext = EmptyCoroutineContext,
): GuardedComposeRule<ActivityScenarioRule<A>, A> =
    GuardedComposeRule(createAndroidComposeRule<A>(ComposeUiTestConfig(effectContext)))

fun guardedComposeRule():
    GuardedComposeRule<ActivityScenarioRule<ComponentActivity>, ComponentActivity> =
    guardedAndroidComposeRule<ComponentActivity>()

class GuardedComposeRule<R : TestRule, A : ComponentActivity>(
    private val raw: AndroidComposeTestRule<R, A>,
) : ComposeContentTestRule by raw {
    val activityRule: R
        get() = raw.activityRule

    val activity: A
        get() = raw.activity

    internal fun advanceUi(ms: Long = 500) {
        check(raw.hasRegisteredComposeRoots()) { EmptyRootWaitMessage }
        waitForIdle()
        shadowOf(Looper.getMainLooper()).idle()
        mainClock.advanceTimeBy(ms)
        shadowOf(Looper.getMainLooper()).idle()
        if (raw.hasRegisteredComposeRoots()) {
            waitForIdle()
        }
    }

    override fun waitForIdle() {
        check(raw.hasRegisteredComposeRoots()) { EmptyRootWaitMessage }
        raw.waitForIdle()
    }

    override suspend fun awaitIdle() {
        check(raw.hasRegisteredComposeRoots()) { EmptyRootWaitMessage }
        raw.awaitIdle()
    }

    override fun <T> runOnIdle(action: () -> T): T {
        check(raw.hasRegisteredComposeRoots()) { EmptyRootWaitMessage }
        return raw.runOnIdle(action)
    }
}

private fun AndroidComposeTestRule<*, *>.hasRegisteredComposeRoots(): Boolean {
    val environmentField =
        javaClass.findField("environment")
            ?: error("未找到 AndroidComposeTestRule.environment 字段，无法检查活跃 Compose 根")
    val environment = environmentField.get(this) ?: return false
    val registryField =
        environment.javaClass.findField("composeRootRegistry")
            ?: error("未找到 AndroidComposeUiTestEnvironment.composeRootRegistry 字段，无法检查活跃 Compose 根")
    val registry =
        registryField.get(environment)
            ?: error("AndroidComposeUiTestEnvironment.composeRootRegistry 为空")
    val getRegisteredComposeRoots = runCatching {
        registry.javaClass.getMethod("getRegisteredComposeRoots")
    }
        .getOrElse {
            error("未找到 ComposeRootRegistry.getRegisteredComposeRoots() 方法，无法检查活跃 Compose 根")
        }
    val roots =
        getRegisteredComposeRoots.invoke(registry) as? Collection<*>
            ?: error("ComposeRootRegistry.getRegisteredComposeRoots() 返回类型非 Collection")
    return roots.isNotEmpty()
}

private fun Class<*>.findField(name: String): Field? {
    var current: Class<*>? = this
    while (current != null) {
        try {
            return current.getDeclaredField(name).apply { isAccessible = true }
        } catch (_: NoSuchFieldException) {
            current = current.superclass
        }
    }
    return null
}
