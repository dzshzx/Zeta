package com.dzshzx.zeta.ui.setup

import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.text.input.KeyboardType
import com.dzshzx.zeta.core.DiskImageController
import com.dzshzx.zeta.core.DiskImageOp
import com.dzshzx.zeta.core.DiskImageStatus
import com.dzshzx.zeta.core.EnvController
import com.dzshzx.zeta.core.WallClock
import com.dzshzx.zeta.core.formatBytes
import com.dzshzx.zeta.i18n.Strings
import com.dzshzx.zeta.ui.components.LocalConversations
import com.dzshzx.zeta.ui.components.LocalPlatform
import com.dzshzx.zeta.ui.components.miuix.ActionRow
import com.dzshzx.zeta.ui.components.miuix.ConfirmDialog
import com.dzshzx.zeta.ui.components.miuix.MiuixPage
import com.dzshzx.zeta.ui.components.miuix.PreferenceGroup
import com.dzshzx.zeta.ui.components.miuix.PreferenceValue
import com.dzshzx.zeta.ui.components.miuix.StepRow
import com.dzshzx.zeta.ui.components.miuix.StepState
import com.dzshzx.zeta.ui.components.miuix.TextInputDialog
import com.dzshzx.zeta.ui.components.miuix.ValueRow
import com.dzshzx.zeta.ui.components.rememberNow
import top.yukonga.miuix.kmp.basic.BasicComponent

private enum class ImageAsk {
    Convert,
    Resize,
    Check,
    DeleteOld,
}

@Composable
internal fun DiskImageScreen(onBack: () -> Unit) {
    val image = LocalPlatform.current.environment.image
    LaunchedEffect(image) { image.refresh() }
    DiskImageContent(image, image.status, onBack)
}

@Composable
internal fun DiskImageContent(
    image: DiskImageController,
    status: DiskImageStatus?,
    onBack: () -> Unit,
) {
    var asking by remember { mutableStateOf<ImageAsk?>(null) }
    var lastAsking by remember { mutableStateOf(ImageAsk.Check) }
    asking?.let { lastAsking = it }
    var sizeDraft by remember { mutableStateOf("") }
    var dismissed by remember { mutableStateOf<DiskImageOp?>(null) }
    val ask: (ImageAsk) -> Unit = { kind ->
        if (kind == ImageAsk.Convert || kind == ImageAsk.Resize)
            sizeDraft =
                if (kind == ImageAsk.Resize)
                    (status?.sizeBytes?.div(DiskImageStatus.GB) ?: 0).toString()
                else DiskImageStatus.defaultSizeGb(status?.freeBytes).toString()
        asking = kind
    }

    MiuixPage(
        title = Strings.setupImageTitle(),
        onBack = onBack,
        dialogs = {
            ImageDialogs(
                asking = asking,
                kind = lastAsking,
                status = status,
                sizeDraft = sizeDraft,
                onSizeDraft = { sizeDraft = it },
                onConfirm = { kind ->
                    asking = null
                    when (kind) {
                        ImageAsk.Convert -> sizeDraft.toIntOrNull()?.let(image::convert)
                        ImageAsk.Resize -> sizeDraft.toIntOrNull()?.let(image::resize)
                        ImageAsk.Check -> image.check()
                        ImageAsk.DeleteOld -> image.deleteOld()
                    }
                },
                onDismiss = { asking = null },
            )
        },
    ) {
        when {
            status == null -> item(key = "reading") { ReadingGroup() }
            status.image -> {
                item(key = "image") { ImageGroup(status) }
                item(key = "maintain") { MaintainGroup(image, status, ask) }
            }
            status.convertible ->
                item(key = "convert") {
                    ConvertGroup(image, converting = status.op?.running == true, ask)
                }
            else -> item(key = "none") { NoImageGroup() }
        }
        status
            ?.op
            ?.takeIf { it != dismissed && recent(it) }
            ?.let { op ->
                item(key = "op") { OpGroup(op, onDismiss = { dismissed = op }) }
            }
        image.notice?.let { notice ->
            item(key = "notice") {
                MaintenanceGroup(
                    EnvController.Maintenance(
                        Strings.setupImageTitle(),
                        running = false,
                        detail = notice.text,
                        ok = notice.ok,
                    ),
                    onDismiss = image::dismissNotice,
                )
            }
        }
    }
}

@Composable
private fun ReadingGroup() {
    PreferenceGroup {
        item { ValueRow(Strings.setupStatus(), Strings.commonReading()) }
    }
}

@Composable
private fun NoImageGroup() {
    PreferenceGroup(footer = Strings.setupImageNoneFooter()) {
        item { ValueRow(Strings.setupStatus(), Strings.setupImageNone()) }
    }
}

@Composable
private fun ImageGroup(status: DiskImageStatus) {
    PreferenceGroup(title = Strings.setupImageGroup(), footer = Strings.setupImageFooter()) {
        item {
            ValueRow(
                Strings.setupStatus(),
                if (status.mounted) Strings.setupImageMounted() else Strings.setupImageNotMounted(),
            )
        }
        item { ValueRow(Strings.setupImageLimit(), limitText(status.sizeBytes)) }
        val used = status.usedBytes
        val available = status.availableBytes
        if (used != null && available != null) {
            item {
                ValueRow(
                    Strings.setupImageUsed(),
                    Strings.setupImageUsedValue(formatBytes(used), formatBytes(available)),
                )
            }
        }
        item { ValueRow(Strings.setupImageAllocated(), formatBytes(status.allocatedBytes)) }
    }
}

@Composable
private fun MaintainGroup(
    image: DiskImageController,
    status: DiskImageStatus,
    ask: (ImageAsk) -> Unit,
) {
    val conversations = LocalConversations.current
    val canStop = image.canStopDebian
    PreferenceGroup(
        title = Strings.setupImageMaintain(),
        footer =
            if (conversations.conversationsWorking) Strings.setupImageChatRunning()
            else Strings.setupImageMaintainFooter(),
    ) {
        item {
            ActionRow(
                title = Strings.setupImageTrim(),
                summary = Strings.setupImageTrimSummary(),
                enabled = image.idle && status.mounted,
                onClick = image::trim,
            )
        }
        item {
            ActionRow(
                title = Strings.setupImageResize(),
                summary = Strings.setupImageResizeSummary(),
                enabled = canStop,
                onClick = { ask(ImageAsk.Resize) },
            )
        }
        item {
            ActionRow(
                title = Strings.setupImageCheck(),
                summary = Strings.setupImageCheckSummary(),
                enabled = canStop,
                onClick = { ask(ImageAsk.Check) },
            )
        }
        if (status.oldDirectory) {
            item {
                ActionRow(
                    title = Strings.setupImageDeleteOld(),
                    summary = Strings.setupImageDeleteOldSummary(),
                    enabled = image.idle && status.mounted,
                    onClick = { ask(ImageAsk.DeleteOld) },
                )
            }
        }
    }
}

@Composable
private fun ConvertGroup(
    image: DiskImageController,
    converting: Boolean,
    ask: (ImageAsk) -> Unit,
) {
    if (converting) return
    val conversations = LocalConversations.current
    PreferenceGroup(
        title = Strings.setupImageConvertGroup(),
        footer =
            Strings.setupImageConvertSummary() +
                "\n\n" +
                if (conversations.conversationsWorking) Strings.setupImageConvertChatRunning()
                else Strings.setupImageConvertFooter(),
    ) {
        item { ValueRow(Strings.setupStatus(), Strings.setupImageDirectory()) }
        item {
            ActionRow(
                title = Strings.setupImageConvert(),
                enabled = image.canStopDebian,
                onClick = { ask(ImageAsk.Convert) },
            )
        }
    }
}

@Composable
private fun ImageDialogs(
    asking: ImageAsk?,
    kind: ImageAsk,
    status: DiskImageStatus?,
    sizeDraft: String,
    onSizeDraft: (String) -> Unit,
    onConfirm: (ImageAsk) -> Unit,
    onDismiss: () -> Unit,
) {
    val sizing = kind == ImageAsk.Convert || kind == ImageAsk.Resize
    val size = sizeDraft.toIntOrNull()
    TextInputDialog(
        show = asking != null && sizing,
        title =
            if (kind == ImageAsk.Convert) Strings.setupImageConvert()
            else Strings.setupImageResize(),
        summary = sizeHint(kind, status),
        value = sizeDraft,
        onValueChange = { draft -> onSizeDraft(draft.filter(Char::isDigit).take(4)) },
        label = Strings.setupImageSizeLabel(),
        confirmText = Strings.setupImageStart(),
        confirmEnabled = size != null && size in 1..4096,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
        onConfirm = { onConfirm(kind) },
        onDismissRequest = onDismiss,
    )
    ConfirmDialog(
        show = asking != null && !sizing,
        title =
            if (kind == ImageAsk.DeleteOld) Strings.setupImageDeleteOldTitle()
            else Strings.setupImageCheckTitle(),
        summary =
            if (kind == ImageAsk.DeleteOld) Strings.setupImageDeleteOldConfirm()
            else Strings.setupImageCheckConfirm(),
        confirmText =
            if (kind == ImageAsk.DeleteOld) Strings.setupImageDelete()
            else Strings.setupImageStart(),
        destructive = kind == ImageAsk.DeleteOld,
        onConfirm = { onConfirm(kind) },
        onDismissRequest = onDismiss,
    )
}

private fun sizeHint(kind: ImageAsk, status: DiskImageStatus?): String {
    val free = status?.freeBytes?.let(::formatBytes) ?: "?"
    return if (kind == ImageAsk.Convert) Strings.setupImageConvertHint(free)
    else Strings.setupImageResizeHint(status?.usedBytes?.let(::formatBytes) ?: "?", free)
}

private fun recent(op: DiskImageOp): Boolean =
    op.running || WallClock.millis() / 1000 - op.time < 3600

private fun opCard(op: DiskImageOp): EnvController.Maintenance =
    EnvController.Maintenance(
        title = opTitle(op.name),
        running = false,
        detail = if (op.interrupted) Strings.setupImageInterrupted() else opDetail(op),
        ok = !op.interrupted && op.succeeded,
    )

@Composable
private fun OpGroup(op: DiskImageOp, onDismiss: () -> Unit) {
    if (op.running) OpProgressGroup(op) else MaintenanceGroup(opCard(op), onDismiss = onDismiss)
}

@Composable
private fun OpProgressGroup(op: DiskImageOp) {
    PreferenceGroup(title = opTitle(op.name)) {
        item(key = "total") {
            BasicComponent(
                title = Strings.setupMaintenanceRunning(),
                endActions =
                    op.started
                        .takeIf { it > 0 }
                        ?.let { started ->
                            {
                                PreferenceValue(
                                    Strings.setupImageElapsed(clockText(nowSeconds() - started)),
                                )
                            }
                        },
            )
        }
        op.steps.forEachIndexed { index, step ->
            item(key = step) { OpStepRow(op, step, index) }
        }
    }
}

@Composable
private fun OpStepRow(op: DiskImageOp, step: String, index: Int) {
    val current = index == op.stepIndex
    val now = if (current) nowSeconds() else 0L
    StepRow(
        title = stepTitle(step),
        state =
            when {
                current -> StepState.Running
                index < op.stepIndex -> StepState.Done
                else -> StepState.Pending
            },
        summary =
            when {
                current -> runningStepText(op, now)
                step == "finish" -> Strings.setupImageStepFinishSummary()
                else -> null
            },
        fraction = op.fraction,
    )
}

internal fun runningStepText(op: DiskImageOp, now: Long): String {
    val progress = op.progress
    if (op.message == "copy" && progress != null) {
        val (done, total) = progress
        return listOfNotNull(
                Strings.setupImageCopied(formatBytes(done * 1024), formatBytes(total * 1024)),
                op.bytesPerSecond?.let { Strings.setupImageSpeed(formatBytes(it)) },
                op.secondsLeft?.let { leftText(it) },
            )
            .joinToString(" · ")
    }
    return listOfNotNull(
            op.stepStarted
                .takeIf { it > 0 }
                ?.let { Strings.setupImageElapsed(clockText(now - it)) },
            Strings.setupImageMeasureHint().takeIf { op.message == "measure" },
        )
        .joinToString(" · ")
}

internal fun installImageText(op: DiskImageOp, now: Long): String =
    listOf(stepTitle(op.steps[op.stepIndex]), runningStepText(op, now))
        .filter { it.isNotEmpty() }
        .joinToString("\n")

@Composable internal fun nowSeconds(): Long = rememberNow() / 1000

internal fun clockText(seconds: Long): String {
    val s = seconds.coerceAtLeast(0)
    val h = s / 3600
    val m = s / 60 % 60
    val sec = (s % 60).toString().padStart(2, '0')
    return if (h > 0) "$h:${m.toString().padStart(2, '0')}:$sec" else "$m:$sec"
}

private fun leftText(seconds: Long): String =
    keepTogether(
        if (seconds < 60) Strings.setupImageLeftUnderMinute()
        else Strings.setupImageLeftMinutes(((seconds + 59) / 60).toInt()),
    )

private fun opTitle(name: String): String =
    when (name) {
        "convert" -> Strings.setupImageConvertGroup()
        "resize" -> Strings.setupImageResize()
        "delete-old" -> Strings.setupImageDeleteOld()
        else -> Strings.setupImageCheck()
    }

private fun opDetail(op: DiskImageOp): String = if (op.succeeded) resultText(op) else op.message

private fun stepTitle(step: String): String =
    when (step) {
        "stop" -> Strings.setupImageStepStop()
        "measure" -> Strings.setupImageStepMeasure()
        "copy" -> Strings.setupImageStepCopy()
        "finish" -> Strings.setupImageStepFinish()
        "check" -> Strings.setupImageStepCheck()
        "resize" -> Strings.setupImageStepResize()
        "delete" -> Strings.setupImageStepDelete()
        else -> step
    }

private fun resultText(op: DiskImageOp): String =
    when (op.name) {
        "convert" -> Strings.setupImageResultConverted()
        "delete-old" -> Strings.setupImageResultDeleted()
        "resize" -> Strings.setupImageResultResized(op.message.toIntOrNull() ?: 0)
        else ->
            if (op.message == "clean") Strings.setupImageResultClean()
            else Strings.setupImageResultFixed()
    }

internal fun diskImageSummary(status: DiskImageStatus?): String =
    when {
        status == null -> Strings.setupImageSummaryIdle()
        status.busy -> Strings.setupMaintenanceRunning()
        status.image ->
            status.usedBytes?.let {
                Strings.setupImageSummaryOn(limitText(status.sizeBytes), formatBytes(it))
            } ?: Strings.setupImageNotMounted()
        status.convertible -> Strings.setupImageSummaryOff()
        else -> Strings.setupImageNone()
    }

private fun limitText(bytes: Long): String = "${bytes / DiskImageStatus.GB} GB"
