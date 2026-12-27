package com.dzshzx.zeta.ui.components

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.navigationevent.DirectNavigationEventInput
import androidx.navigationevent.NavigationEvent
import androidx.navigationevent.NavigationEventDispatcher
import androidx.navigationevent.NavigationEventDispatcherOwner
import androidx.navigationevent.compose.LocalNavigationEventDispatcherOwner
import com.dzshzx.zeta.RobolectricTests
import com.dzshzx.zeta.ui.ComposeUiTest
import kotlinx.coroutines.Job
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.job
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.experimental.categories.Category

@Category(RobolectricTests::class)
class PredictiveBackHandlerTest : ComposeUiTest() {
    private fun createDispatcher():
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

    private data class HierarchicalDispatcher(
        val root: NavigationEventDispatcher,
        val parent: NavigationEventDispatcher,
        val childOwner: NavigationEventDispatcherOwner,
        val input: DirectNavigationEventInput,
    )

    private fun createHierarchicalDispatcher(): HierarchicalDispatcher {
        val root = NavigationEventDispatcher()
        val input = DirectNavigationEventInput()
        root.addInput(input)
        val parent = NavigationEventDispatcher(parent = root)
        val child = NavigationEventDispatcher(parent = parent)
        val childOwner =
            object : NavigationEventDispatcherOwner {
                override val navigationEventDispatcher = child
            }
        return HierarchicalDispatcher(
            root = root,
            parent = parent,
            childOwner = childOwner,
            input = input,
        )
    }

    @Test
    fun disablingMidGestureDoesNotFireOnCancelAndCancelsSuspendedProgress() {
        val (owner, input) = createDispatcher()
        var enabled by mutableStateOf(true)
        var cancels = 0
        var backs = 0
        var activeProgressJob: Job? = null
        var progressCancelled = false
        val progressSeen = mutableListOf<Float>()

        compose.setContent {
            CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                PredictiveBackHandler(
                    enabled = enabled,
                    onProgress = { progress, _ ->
                        progressSeen += progress
                        activeProgressJob = currentCoroutineContext().job
                        try {
                            awaitCancellation()
                        } finally {
                            progressCancelled = true
                        }
                    },
                    onCancel = { cancels++ },
                    onBack = { backs++ },
                )
            }
        }
        compose.waitForIdle()

        // 场景 1：中途禁用后在禁用期派发 backCancelled()，不得触发 onCancel，随后干净重启用应照常取消
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.4f),
            )
        }
        compose.waitForIdle()
        assertNotNull("手势进行中应已启动挂起中的 onProgress 协程", activeProgressJob)
        assertTrue(activeProgressJob!!.isActive)
        assertEquals(0.4f, progressSeen.last(), 0.001f)

        compose.runOnUiThread { enabled = false }
        compose.waitForIdle()
        assertEquals("外部禁用不得误派发 onCancel", 0, cancels)
        assertEquals(0, backs)
        assertTrue("外部禁用必须取消挂起中的 onProgress 协程", progressCancelled)
        assertTrue(activeProgressJob!!.isCancelled)

        compose.runOnUiThread { input.backCancelled() }
        compose.waitForIdle()
        assertEquals("禁用期派发 backCancelled 不得触发 onCancel", 0, cancels)
        assertEquals("禁用期派发 backCancelled 不得触发 onBack", 0, backs)

        progressCancelled = false
        activeProgressJob = null
        progressSeen.clear()
        compose.runOnUiThread { enabled = true }
        compose.waitForIdle()
        assertTrue("干净手势态重启用不得重放过期进度", progressSeen.isEmpty())

        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.3f),
            )
        }
        compose.waitForIdle()
        assertEquals(0.3f, progressSeen.last(), 0.001f)
        assertTrue(activeProgressJob!!.isActive)
        compose.runOnUiThread { input.backCancelled() }
        compose.waitForIdle()
        assertEquals("重新启用后真实手势取消应触发 onCancel", 1, cancels)
        assertEquals(0, backs)
        assertTrue("真实取消时应取消挂起中的 onProgress 协程", progressCancelled)

        // 场景 2：中途禁用后在禁用期派发 backCompleted()，不得触发 onBack，随后干净重启用应照常提交
        progressCancelled = false
        activeProgressJob = null
        progressSeen.clear()
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.6f),
            )
        }
        compose.waitForIdle()
        assertTrue(activeProgressJob!!.isActive)
        assertEquals(0.6f, progressSeen.last(), 0.001f)

        compose.runOnUiThread { enabled = false }
        compose.waitForIdle()
        assertTrue(progressCancelled)
        assertTrue(activeProgressJob!!.isCancelled)

        compose.runOnUiThread { input.backCompleted() }
        compose.waitForIdle()
        assertEquals("禁用期派发 backCompleted 不得触发 onBack", 0, backs)
        assertEquals("禁用期派发 backCompleted 不得触发 onCancel", 1, cancels)

        progressCancelled = false
        activeProgressJob = null
        progressSeen.clear()
        compose.runOnUiThread { enabled = true }
        compose.waitForIdle()
        assertTrue("干净手势态重启用不得重放过期进度", progressSeen.isEmpty())

        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.25f),
            )
        }
        compose.waitForIdle()
        assertEquals(0.25f, progressSeen.last(), 0.001f)
        assertTrue(activeProgressJob!!.isActive)
        compose.runOnUiThread { input.backCompleted() }
        compose.waitForIdle()
        assertEquals("重新启用后新一次完整手势提交应触发 onBack", 1, backs)
        assertEquals(1, cancels)
        assertTrue(progressCancelled)
    }

    @Test
    fun isolatingPageNavigationMidGestureSuppressesCancelAndBackUntilReenabled() {
        val (owner, input) = createDispatcher()
        var isolated by mutableStateOf(false)
        var cancels = 0
        var backs = 0
        var activeProgressJob: Job? = null
        var progressCancelled = false
        val progressSeen = mutableListOf<Float>()

        compose.setContent {
            CompositionLocalProvider(
                LocalNavigationEventDispatcherOwner provides owner,
                LocalPageNavigationIsolated provides isolated,
            ) {
                PredictiveBackHandler(
                    enabled = true,
                    onProgress = { progress, _ ->
                        progressSeen += progress
                        activeProgressJob = currentCoroutineContext().job
                        try {
                            awaitCancellation()
                        } finally {
                            progressCancelled = true
                        }
                    },
                    onCancel = { cancels++ },
                    onBack = { backs++ },
                )
            }
        }
        compose.waitForIdle()

        // 中途页面导航隔离后派发 backCompleted()：取消挂起进度且不得回调 onBack
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.4f),
            )
        }
        compose.waitForIdle()
        assertTrue(activeProgressJob!!.isActive)

        compose.runOnUiThread { isolated = true }
        compose.waitForIdle()
        assertTrue("页面导航隔离必须立即取消挂起中的 onProgress 协程", progressCancelled)
        assertTrue(activeProgressJob!!.isCancelled)
        assertEquals(0, cancels)
        assertEquals(0, backs)

        compose.runOnUiThread { input.backCompleted() }
        compose.waitForIdle()
        assertEquals("隔离期派发 backCompleted 不得触发 onBack", 0, backs)
        assertEquals(0, cancels)

        // 解除隔离后启动第二次手势，中途隔离并派发 backCancelled()：不得回调 onCancel
        progressCancelled = false
        activeProgressJob = null
        progressSeen.clear()
        compose.runOnUiThread { isolated = false }
        compose.waitForIdle()
        assertTrue(progressSeen.isEmpty())

        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.5f),
            )
        }
        compose.waitForIdle()
        assertTrue(activeProgressJob!!.isActive)

        compose.runOnUiThread { isolated = true }
        compose.waitForIdle()
        assertTrue(progressCancelled)
        assertTrue(activeProgressJob!!.isCancelled)

        compose.runOnUiThread { input.backCancelled() }
        compose.waitForIdle()
        assertEquals("隔离期派发 backCancelled 不得触发 onCancel", 0, cancels)
        assertEquals(0, backs)

        // 解除隔离后干净手势态应正常完成新一次完整手势
        progressCancelled = false
        activeProgressJob = null
        progressSeen.clear()
        compose.runOnUiThread { isolated = false }
        compose.waitForIdle()
        assertTrue(progressSeen.isEmpty())

        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.35f),
            )
        }
        compose.waitForIdle()
        assertEquals(0.35f, progressSeen.last(), 0.001f)
        assertTrue(activeProgressJob!!.isActive)
        compose.runOnUiThread { input.backCompleted() }
        compose.waitForIdle()
        assertEquals(1, backs)
        assertEquals(0, cancels)
        assertTrue(progressCancelled)
    }

    @Test
    fun disablingParentDispatcherMidGestureSuppressesProgressCancelAndBack() {
        val env = createHierarchicalDispatcher()
        var cancels = 0
        var backs = 0
        var activeProgressJob: Job? = null
        var progressCancelled = false
        val progressSeen = mutableListOf<Float>()

        compose.setContent {
            CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides env.childOwner) {
                PredictiveBackHandler(
                    enabled = true,
                    onProgress = { progress, _ ->
                        progressSeen += progress
                        activeProgressJob = currentCoroutineContext().job
                        try {
                            awaitCancellation()
                        } finally {
                            progressCancelled = true
                        }
                    },
                    onCancel = { cancels++ },
                    onBack = { backs++ },
                )
            }
        }
        compose.waitForIdle()

        // 场景 1：父级 dispatcher 非响应式置假后，后续 backProgressed 不得送达且须取消旧进度，backCompleted 不得触发 onBack
        compose.runOnUiThread {
            env.input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            env.input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.4f),
            )
        }
        compose.waitForIdle()
        assertTrue(activeProgressJob!!.isActive)
        assertEquals(0.4f, progressSeen.last(), 0.001f)

        progressSeen.clear()
        compose.runOnUiThread {
            env.parent.isEnabled = false
            env.input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.6f),
            )
        }
        compose.waitForIdle()
        assertTrue("父级 dispatcher 禁用后不得继续投递进度", progressSeen.isEmpty())
        assertTrue("父级 dispatcher 禁用后新进度到达应复位并取消旧进度协程", progressCancelled)
        assertTrue(activeProgressJob!!.isCancelled)

        compose.runOnUiThread { env.input.backCompleted() }
        compose.waitForIdle()
        assertEquals("父级 dispatcher 禁用期派发 backCompleted 不得触发 onBack", 0, backs)
        assertEquals(0, cancels)

        // 场景 2：父级 dispatcher 置假后直接派发 backCompleted()，须同步取消挂起进度且不得回调 onBack
        progressCancelled = false
        activeProgressJob = null
        progressSeen.clear()
        compose.runOnUiThread { env.parent.isEnabled = true }
        compose.waitForIdle()

        compose.runOnUiThread {
            env.input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            env.input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.45f),
            )
        }
        compose.waitForIdle()
        assertTrue(activeProgressJob!!.isActive)

        compose.runOnUiThread {
            env.parent.isEnabled = false
            env.input.backCompleted()
        }
        compose.waitForIdle()
        assertEquals(0, backs)
        assertEquals(0, cancels)
        assertTrue("父级 dispatcher 禁用期派发 backCompleted 须取消挂起进度", progressCancelled)
        assertTrue(activeProgressJob!!.isCancelled)

        // 场景 3：父级 dispatcher 置假后直接派发 backCancelled()，须同步取消挂起进度且不得回调 onCancel
        progressCancelled = false
        activeProgressJob = null
        progressSeen.clear()
        compose.runOnUiThread { env.parent.isEnabled = true }
        compose.waitForIdle()

        compose.runOnUiThread {
            env.input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            env.input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.5f),
            )
        }
        compose.waitForIdle()
        assertTrue(activeProgressJob!!.isActive)

        compose.runOnUiThread {
            env.parent.isEnabled = false
            env.input.backCancelled()
        }
        compose.waitForIdle()
        assertEquals("父级 dispatcher 禁用期派发 backCancelled 不得触发 onCancel", 0, cancels)
        assertEquals(0, backs)
        assertTrue("父级 dispatcher 禁用期派发 backCancelled 须取消挂起进度", progressCancelled)
        assertTrue(activeProgressJob!!.isCancelled)

        // 场景 4：恢复父级 dispatcher 后于干净手势态验证新一次完整手势
        progressCancelled = false
        activeProgressJob = null
        progressSeen.clear()
        compose.runOnUiThread { env.parent.isEnabled = true }
        compose.waitForIdle()
        assertTrue(progressSeen.isEmpty())

        compose.runOnUiThread {
            env.input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            env.input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.3f),
            )
        }
        compose.waitForIdle()
        assertEquals(0.3f, progressSeen.last(), 0.001f)
        assertTrue(activeProgressJob!!.isActive)

        compose.runOnUiThread { env.input.backCompleted() }
        compose.waitForIdle()
        assertEquals("恢复父级 dispatcher 后新一次完整手势应触发 onBack", 1, backs)
        assertEquals(0, cancels)
        assertTrue(progressCancelled)
    }

    @Test
    fun backHandlerSuppressesCompletionWhenDisabledIsolatedOrParentDispatcherDisabled() {
        val env = createHierarchicalDispatcher()
        var enabled by mutableStateOf(true)
        var isolated by mutableStateOf(false)
        var backs = 0

        compose.setContent {
            CompositionLocalProvider(
                LocalNavigationEventDispatcherOwner provides env.childOwner,
                LocalPageNavigationIsolated provides isolated,
            ) {
                BackHandler(enabled = enabled) { backs++ }
            }
        }
        compose.waitForIdle()

        // 中途 enabled = false
        compose.runOnUiThread {
            env.input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
        }
        compose.runOnUiThread { enabled = false }
        compose.waitForIdle()
        compose.runOnUiThread { env.input.backCompleted() }
        compose.waitForIdle()
        assertEquals("BackHandler 外部禁用期派发 backCompleted 不得触发 onBack", 0, backs)

        compose.runOnUiThread { enabled = true }
        compose.waitForIdle()

        // 中途 LocalPageNavigationIsolated = true
        compose.runOnUiThread {
            env.input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
        }
        compose.runOnUiThread { isolated = true }
        compose.waitForIdle()
        compose.runOnUiThread { env.input.backCompleted() }
        compose.waitForIdle()
        assertEquals("BackHandler 导航隔离期派发 backCompleted 不得触发 onBack", 0, backs)

        compose.runOnUiThread { isolated = false }
        compose.waitForIdle()

        // 中途父级 dispatcher.isEnabled = false
        compose.runOnUiThread {
            env.input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            env.parent.isEnabled = false
            env.input.backCompleted()
        }
        compose.waitForIdle()
        assertEquals("BackHandler 父级 dispatcher 禁用期派发 backCompleted 不得触发 onBack", 0, backs)

        // 恢复后干净手势态应照常回调 onBack
        compose.runOnUiThread { env.parent.isEnabled = true }
        compose.waitForIdle()
        compose.runOnUiThread {
            env.input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            env.input.backCompleted()
        }
        compose.waitForIdle()
        assertEquals("BackHandler 恢复后新一次完整手势应触发 onBack", 1, backs)
    }

    @Test
    fun leavingCompositionMidGestureDoesNotFireOnCancelAndCancelsSuspendedProgress() {
        val (owner, input) = createDispatcher()
        var mounted by mutableStateOf(true)
        var cancels = 0
        var activeProgressJob: Job? = null
        var progressCancelled = false

        compose.setContent {
            CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                if (mounted) {
                    PredictiveBackHandler(
                        enabled = true,
                        onProgress = { _, _ ->
                            activeProgressJob = currentCoroutineContext().job
                            try {
                                awaitCancellation()
                            } finally {
                                progressCancelled = true
                            }
                        },
                        onCancel = { cancels++ },
                        onBack = {},
                    )
                }
            }
        }
        compose.waitForIdle()

        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.5f),
            )
        }
        compose.waitForIdle()
        assertNotNull(activeProgressJob)
        assertTrue(activeProgressJob!!.isActive)

        // 组件离树：反序 onForgotten 先置 disposed，NavigationBackHandler 注销触发的同步取消不得派发 onCancel
        compose.runOnUiThread { mounted = false }
        compose.waitForIdle()
        assertEquals("组件离树不得误派发 onCancel", 0, cancels)
        assertTrue("组件离树必须取消挂起中的 onProgress 协程", progressCancelled)
        assertTrue(activeProgressJob!!.isCancelled)
    }

    @Test
    fun completedAndCancelledSynchronouslyCancelSuspendedProgressJob() {
        val (owner, input) = createDispatcher()
        var cancels = 0
        var backs = 0
        var activeProgressJob: Job? = null
        var cancelledBeforeOnBack = false
        var cancelledBeforeOnCancel = false

        compose.setContent {
            CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                PredictiveBackHandler(
                    enabled = true,
                    onProgress = { _, _ ->
                        activeProgressJob = currentCoroutineContext().job
                        awaitCancellation()
                    },
                    onCancel = {
                        cancelledBeforeOnCancel = activeProgressJob?.isCancelled == true
                        cancels++
                    },
                    onBack = {
                        cancelledBeforeOnBack = activeProgressJob?.isCancelled == true
                        backs++
                    },
                )
            }
        }
        compose.waitForIdle()

        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.6f),
            )
        }
        compose.waitForIdle()
        assertTrue(activeProgressJob!!.isActive)

        compose.runOnUiThread { input.backCompleted() }
        compose.waitForIdle()
        assertEquals(1, backs)
        assertEquals(0, cancels)
        assertTrue("onBackCompleted 必须同步取消挂起中的 progressJob", cancelledBeforeOnBack)

        activeProgressJob = null
        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.3f),
            )
        }
        compose.waitForIdle()
        assertTrue(activeProgressJob!!.isActive)

        compose.runOnUiThread { input.backCancelled() }
        compose.waitForIdle()
        assertEquals(1, cancels)
        assertTrue("onBackCancelled 必须同步取消挂起中的 progressJob", cancelledBeforeOnCancel)
    }

    @Test
    fun subsequentInProgressCancelsPreviousSuspendedProgressJob() {
        val (owner, input) = createDispatcher()
        val jobs = mutableListOf<Job>()
        val progressSeen = mutableListOf<Float>()

        compose.setContent {
            CompositionLocalProvider(LocalNavigationEventDispatcherOwner provides owner) {
                PredictiveBackHandler(
                    enabled = true,
                    onProgress = { p, _ ->
                        progressSeen += p
                        jobs += currentCoroutineContext().job
                        awaitCancellation()
                    },
                    onBack = {},
                )
            }
        }
        compose.waitForIdle()

        compose.runOnUiThread {
            input.backStarted(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0f),
            )
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.2f),
            )
        }
        compose.waitForIdle()
        assertTrue(jobs.isNotEmpty())
        val firstJob = jobs.last()
        assertTrue(firstJob.isActive)

        compose.runOnUiThread {
            input.backProgressed(
                NavigationEvent(swipeEdge = NavigationEvent.EDGE_RIGHT, progress = 0.7f),
            )
        }
        compose.waitForIdle()
        assertTrue("新 InProgress 到达时须先取消前一个挂起中的 progressJob", firstJob.isCancelled)
        assertEquals(0.7f, progressSeen.last(), 0.001f)
        assertTrue(jobs.last().isActive)

        compose.runOnUiThread { input.backCompleted() }
        compose.waitForIdle()
        assertTrue(jobs.last().isCancelled)
    }
}
