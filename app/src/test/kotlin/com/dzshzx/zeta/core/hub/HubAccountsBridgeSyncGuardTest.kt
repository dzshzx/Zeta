package com.dzshzx.zeta.core.hub

import android.app.Application
import android.os.Looper
import androidx.test.core.app.ApplicationProvider
import com.dzshzx.zeta.core.Backends
import com.dzshzx.zeta.core.ConversationHub
import com.dzshzx.zeta.core.TestDir
import com.dzshzx.zeta.core.awaitMain
import com.dzshzx.zeta.core.ssh.MemorySshKeyStore
import com.dzshzx.zeta.core.ssh.SshKey
import java.io.File
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.json.JsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/**
 * 验证 [HubAccountsBridge] 的前后台门控与显式 `accounts_changed` 过滤：
 * - 前台下，仅含 `chat` / `sessions` / `background` 或无载荷（如 `last_activity` 被剥离）的无关增量不会触发 `accounts` RPC；
 * - 携带 `accounts_changed: true`（无论单独还是与 `chat` 合并）或 `devices` 的增量立刻同步；
 * - 退后台时跳过全部被动同步（含仅经 `AccountService.refresh` 加入、未建 `QuotaService` 的目标），回前台再补同步。
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [37])
class HubAccountsBridgeSyncGuardTest {
    @get:Rule val tempDirRule = TestDir("zeta-hub-acct-sync-guard")
    private val app = ApplicationProvider.getApplicationContext<Application>()
    private val tempDir: File
        get() = tempDirRule.file

    private lateinit var rpcLog: File
    private lateinit var accountsReplyFile: File
    private lateinit var nextDeltaFile: File
    private lateinit var hub: ConversationHub
    private lateinit var client: ZetaHubClient
    private lateinit var bridge: HubAccountsBridge
    private var nextSeq = 1L

    @Before
    fun setUp() {
        val hubDir = File(tempDir, "hub").apply { mkdirs() }
        val assetsDir = fakeHubAssets(tempDir, "acct-sync-guard")
        rpcLog = File(tempDir, "rpc.jsonl")
        accountsReplyFile = File(tempDir, "accounts-reply.json")
        nextDeltaFile = File(tempDir, "next-delta.json")
        writeSettledAccountsReply("a@example.com")
        nextDeltaFile.writeText("{}")
        val script =
            writeFakeHubScript(
                script = File(tempDir, "fake-hub.sh"),
                logFile = rpcLog,
                accountsReply = accountsReplyFile,
                nextDelta = nextDeltaFile,
            )
        val key = SshKey.generate("zeta-acct-sync-guard")
        hub =
            ConversationHub(
                context = app,
                keyFactory = { key },
                keyStore = MemorySshKeyStore(),
                attachHubBridges = false,
            )
        client =
            ZetaHubClient(
                ownKey = { key },
                keyStore = MemorySshKeyStore(),
                initConfig = {
                    HubInitConfig(
                        dir = hubDir.path,
                        device = "Pixel-AcctGuard",
                        lang = "zh-Hans",
                        assetsDir = assetsDir.path,
                        timeZone = "UTC",
                        trackRunning = false,
                    )
                },
                program = { script },
            )
        bridge = HubAccountsBridge(hub) { client }
        hub.attachAccountsBridge(bridge)
    }

    @After
    fun tearDown() {
        runCatching { bridge.close() }.getOrNull()
        runCatching { client.shutdown() }.getOrNull()
        runCatching { hub.shutdownHub() }.getOrNull()
    }

    @Test
    fun foregroundSkipsUnrelatedStreamingDeltasAndSyncsAccountDeltas() {
        hub.foreground = true
        refreshLocalAccountAndWait()
        drainAll()

        // 连续到达对话、会话列表与无载荷（如 last_activity 剥离）增量：不触发任何 accounts RPC
        val beforeStreaming = accountsCallCount()
        emitDelta("""{"conversations":[{"conv_id":"c1","busy":true}]}""")
        emitDelta("""{"sessions":[]}""")
        emitDelta("""{"conversations":[{"conv_id":"c2","busy":true}]}""")
        emitDelta("{}")
        advanceAndFlush(3_000L)
        assertEquals(
            "前台下无关或空载荷增量不应触发 accounts RPC",
            beforeStreaming,
            accountsCallCount(),
        )

        // 中枢显式标记 accounts_changed -> 立刻同步
        writeSettledAccountsReply("b@example.com")
        emitDelta("""{"accounts_changed":true}""")
        drainAll()
        assertTrue("accounts_changed 增量应触发 accounts RPC", accountsCallCount() > beforeStreaming)
        awaitMain(5_000L) { hub.accounts(Backends.LOCAL).state?.current?.email == "b@example.com" }

        // devices 增量 -> 立刻同步
        val beforeDevices = accountsCallCount()
        emitDelta("""{"devices":[]}""")
        drainAll()
        assertTrue("devices 增量应触发 accounts RPC", accountsCallCount() > beforeDevices)
    }

    @Test
    fun foregroundCoalescedAccountsAndChatDeltaSyncsImmediately() {
        hub.foreground = true
        refreshLocalAccountAndWait()
        drainAll()

        // 账号/被动额度刷新与对话流式更新在同一增量合并：accounts_changed=true 立即触发同步，无需定时器
        writeSettledAccountsReply("b@example.com")
        val beforeCoalesced = accountsCallCount()
        emitDelta("""{"conversations":[{"conv_id":"c1","busy":true}],"accounts_changed":true}""")
        drainAll()
        assertTrue(
            "合并的 accounts_changed+conversations 增量应立即拉取 accounts",
            accountsCallCount() > beforeCoalesced,
        )
        awaitMain(5_000L) { hub.accounts(Backends.LOCAL).state?.current?.email == "b@example.com" }

        // 后续纯对话增量不再触发 accounts RPC
        val afterSynced = accountsCallCount()
        emitDelta("""{"conversations":[{"conv_id":"c1","busy":true}]}""")
        emitDelta("""{"conversations":[{"conv_id":"c1","busy":true}]}""")
        advanceAndFlush(3_000L)
        assertEquals("后续纯对话增量不应触发 accounts RPC", afterSynced, accountsCallCount())
    }

    @Test
    fun backgroundBlocksNonQuotaWatchedTargetsUntilForeground() {
        hub.foreground = true
        // 只调 AccountService.refresh，不创建 QuotaService
        refreshLocalAccountAndWait()
        drainAll()

        hub.foreground = false
        val afterBackground = accountsCallCount()

        // 退后台后即使收到 accounts_changed 或 devices 增量，也不触发任何 accounts RPC
        writeSettledAccountsReply("after-bg@example.com")
        emitDelta("""{"accounts_changed":true}""")
        emitDelta("""{"devices":[]}""")
        advanceAndFlush(3_000L)
        assertEquals(
            "退后台后不得对未建 QuotaService 的 watched 目标继续拉 accounts RPC",
            afterBackground,
            accountsCallCount(),
        )

        // 回到前台立刻对 watched 补同步
        hub.foreground = true
        drainAll()
        assertTrue("回到前台应对 watched 补同步", accountsCallCount() > afterBackground)
        awaitMain(5_000L) {
            hub.accounts(Backends.LOCAL).state?.current?.email == "after-bg@example.com"
        }
    }

    @Test
    fun coldBackgroundRefreshCompletesWithoutStartingPassiveBackgroundSync() {
        // 冷启动默认在后台（hub.foreground == false）
        assertEquals(false, hub.foreground)
        refreshLocalAccountAndWait()
        drainAll()

        val afterRefresh = accountsCallCount()
        emitDelta("""{"accounts_changed":true}""")
        emitDelta("""{"devices":[]}""")
        advanceAndFlush(3_000L)
        assertEquals("冷启动后台态不应被动同步 accounts RPC", afterRefresh, accountsCallCount())
    }

    private fun refreshLocalAccountAndWait() {
        val done = AtomicBoolean(false)
        hub.accounts(Backends.LOCAL).refresh { done.set(true) }
        awaitMain(5_000L) { done.get() }
    }

    private fun emitDelta(extraFieldsJson: String) {
        nextSeq++
        nextDeltaFile.writeText(extraFieldsJson)
        client.call("test.emit")
        awaitMain(5_000L) { client.stateSeq >= nextSeq }
    }

    private fun drainAll() {
        bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
        bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
    }

    private fun advanceAndFlush(ms: Long) {
        bridge.flush()
        shadowOf(Looper.getMainLooper()).idleFor(ms, TimeUnit.MILLISECONDS)
        bridge.flush()
        shadowOf(Looper.getMainLooper()).idle()
    }

    private fun accountsCallCount(): Int {
        if (!rpcLog.isFile) return 0
        return rpcLog.readLines().count { line ->
            if (line.isBlank()) return@count false
            val obj = ZetaHubProtocol.parseObject(line)
            (obj["method"] as? JsonPrimitive)?.content == "call" &&
                (obj["call"] as? JsonPrimitive)?.content == "accounts"
        }
    }

    private fun writeSettledAccountsReply(email: String) =
        writeAccountsReply(email = email, working = "", reading = false)

    private fun writeAccountsReply(email: String, working: String, reading: Boolean) {
        accountsReplyFile.writeText(
            """{"loaded":true,"reading":$reading,"working":"$working","problem":"","relay":"","accounts":[{"name":"claude","email":"$email","subscription":"max","current":true}],"relays":[]}""",
        )
    }

    private fun writeFakeHubScript(
        script: File,
        logFile: File,
        accountsReply: File,
        nextDelta: File,
    ): File {
        script.writeText(
            """
            #!/bin/sh
            echo '{"type":"hello","protocol":1,"pid":'$$'}'
            seq=1
            while IFS= read -r line; do
              printf '%s\n' "${'$'}line" >> "${logFile.path}"
              id=$(printf '%s' "${'$'}line" | sed -n 's/.*"id":\([0-9][0-9]*\).*/\1/p')
              case "${'$'}line" in
                *'"method":"init"'*)
                  echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":1}}' ;;
                *'"call":"test.emit"'*)
                  seq=$((seq + 1))
                  echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true,"seq":'${'$'}seq'}}'
                  echo '{"type":"changed","seq":'${'$'}seq'}' ;;
                *'"call":"state.delta"'*'"since":0'*)
                  echo '{"type":"reply","id":'${'$'}id',"result":{"seq":'${'$'}seq',"base_seq":0,"full":true,"cursor":"c-'${'$'}seq'","state":{"seq":'${'$'}seq',"devices":[],"listed":"","backend":"local","sessions":[],"problem":"","foreground_conv_id":"","conversations":[],"side":{"sort":"replied","searching":false,"search":"","background":[],"alerts":[],"failed":""}}}}' ;;
                *'"call":"state.delta"'*)
                  extra=$(cat "${nextDelta.path}")
                  if [ "${'$'}extra" = "{}" ] || [ -z "${'$'}extra" ]; then
                    echo '{"type":"reply","id":'${'$'}id',"result":{"seq":'${'$'}seq',"base_seq":'$((seq - 1))',"full":false}}'
                  else
                    inner=$(printf '%s' "${'$'}extra" | sed 's/^{//; s/}$//')
                    echo '{"type":"reply","id":'${'$'}id',"result":{"seq":'${'$'}seq',"base_seq":'$((seq - 1))',"full":false,'"${'$'}inner"'}}'
                  fi ;;
                *'"call":"accounts"'*)
                  body=$(cat "${accountsReply.path}")
                  echo '{"type":"reply","id":'${'$'}id',"result":'"${'$'}body"'}' ;;
                *)
                  echo '{"type":"reply","id":'${'$'}id',"result":{"ok":true}}' ;;
              esac
            done
            """
                .trimIndent() + "\n",
        )
        script.setExecutable(true)
        return script
    }
}
