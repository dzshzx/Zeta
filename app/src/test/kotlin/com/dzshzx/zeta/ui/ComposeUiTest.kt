package com.dzshzx.zeta.ui

import android.animation.ValueAnimator
import android.app.Application
import android.content.ComponentName
import android.os.Looper
import android.view.View
import androidx.activity.ComponentActivity
import androidx.compose.ui.MotionDurationScale
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.hasScrollToNodeAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.compose.ui.test.junit4.v2.createAndroidComposeRule
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.core.graphics.Insets
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.rules.ActivityScenarioRule
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.core.ZetaRuntime
import java.time.ZoneId
import java.util.TimeZone
import org.junit.Rule
import org.junit.experimental.categories.Category
import org.junit.rules.ExternalResource
import org.junit.rules.RuleChain
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** 和手机（Xiaomi 17：1220×2656 像素，520 dpi）一样大的屏。 */
const val PhoneQualifiers = "w375dp-h817dp-port-520dpi"

/** 界面测试里的固定基准时刻：2026-11-19（星期四）21:39，北京时间。 */
const val TestNow = 1_795_095_540_000L

/** 界面测试使用的固定时区：钟点和「今天」不随运行机器的时区变化。 */
private val TestZone: ZoneId = ZoneId.of("Asia/Shanghai")

/**
 * Robolectric + Compose 界面测试基类：固定时钟与时区，提供 [compose] 规则以及等待、滚动、点按和安全区派发工具。
 *
 * 默认走 Robolectric 的 `LEGACY` 图形模式以省去 HWUI/FreeType
 * 渲染与缓存开销；断言真实文字折行/字号缩放（`fontScale`）、像素采样（`captureToImage`）、 毛玻璃背景录制（`rememberPageBackdrop`）或真实
 * `Bitmap` 编解码的子类须显式标注 `@GraphicsMode(GraphicsMode.Mode.NATIVE)`（由 [UiTestSourcesTest] 守门）。 SDK 使用
 * Robolectric 支持的最高版本；真机系统能力（root、无障碍、悬浮窗、虚拟屏、Claude 进程）不在此层模拟，见 [Fixtures]。
 */
@RunWith(RobolectricTestRunner::class)
@Category(RobolectricTests::class)
@Config(sdk = [37], qualifiers = PhoneQualifiers)
abstract class ComposeUiTest(motionScale: Float = 0f) {
    private val setup =
        object : ExternalResource() {
            private var defaultZone: TimeZone? = null

            override fun before() {
                // View 一侧的动画（Miuix 对话框和玻璃效果用的 ValueAnimator）也直接跳到终点
                ValueAnimator::class
                    .java
                    .getMethod("setDurationScale", Float::class.javaPrimitiveType)
                    .invoke(null, 0f)
                // 测试用的空 Activity 不进应用清单（免得装到手机上的包里多一个可启动入口），开测前登记给 Robolectric
                val app = ApplicationProvider.getApplicationContext<Application>()
                Shadows.shadowOf(app.packageManager)
                    .addActivityIfNotPresent(ComponentName(app, ComponentActivity::class.java))
                // 每次运行都会变的内容换成固定值：当前时刻与时区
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
    val compose:
        AndroidComposeTestRule<ActivityScenarioRule<ComponentActivity>, ComponentActivity> =
        createAndroidComposeRule(effectContext = FixedMotion(motionScale))

    @get:Rule val rules: RuleChain = RuleChain.outerRule(setup).around(compose)

    /** 当前测试的 Application（每个测试一份新的）。 */
    val app: Application
        get() = ApplicationProvider.getApplicationContext()

    /**
     * 把 Compose 虚拟时钟往前拨 [ms] 毫秒（动画、弹窗、去抖到点）并排空主线程消息，不做真实时间休眠。 等待后台线程（`Dispatchers.Default`/`IO`、中枢
     * RPC 等）投回界面的结果一律改用 [awaitUi] 或 [awaitNodes]。
     */
    fun advanceUi(ms: Long = 500) {
        compose.waitForIdle()
        compose.mainClock.advanceTimeBy(ms)
        shadowOf(Looper.getMainLooper()).idle()
        compose.waitForIdle()
    }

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

    /**
     * 把节点滚进屏幕，代替 performScrollTo。时钟不自动前进时 performScrollTo 会不断重发滚动导致内存耗尽；滚动期间临时开启时钟自动推进，结束后恢复原设置。
     */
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

    /** 把懒加载列表滚到文字是 [text] 的那一项，返回那个节点。和 [scrollIntoView] 一样在滚动期间临时开启时钟自动推进，结束后恢复原设置。 */
    fun AndroidComposeTestRule<*, *>.scrollListTo(text: String): SemanticsNodeInteraction {
        withAutoAdvance {
            onAllNodes(hasScrollToNodeAction()).onFirst().performScrollToNode(hasText(text))
        }
        return onNodeWithText(text)
    }

    /** 点文字是 [text] 的节点，再让时钟走过菜单、弹窗展开的动画。只认摆在界面上的节点。 */
    fun AndroidComposeTestRule<*, *>.tap(text: String) = tapNode(onNode(hasText(text) and IsPlaced))

    /** 节点摆在了界面上（组合了但只拿来量尺寸、没摆放的不算）。 */
    val IsPlaced = SemanticsMatcher("is placed") { it.layoutInfo.isPlaced }

    /** 界面上摆着几个文字是 [text] 的节点（只量尺寸、没摆放的不算，见 [IsPlaced]）。 */
    fun placed(text: String) =
        compose.onAllNodes(hasText(text) and IsPlaced).fetchSemanticsNodes().size

    /** 向根内容视图派发指定的窗口安全区（状态栏、导航栏、屏幕挖孔与软键盘及可见性），供安全区和跨容器对齐测试复用。 */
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

    /** 同 [tap]，点的是给定的节点（比如按描述找的图标按钮）。 */
    fun AndroidComposeTestRule<*, *>.tapNode(node: SemanticsNodeInteraction) {
        node.performClick()
        mainClock.advanceTimeBy(600)
        waitForIdle()
    }
}

/** 固定的动画时长倍率，放进测试的 effect 协程上下文：0 时动画一开始就是放完的样子，1 时按真实时长走。 */
class FixedMotion(override val scaleFactor: Float) : MotionDurationScale
