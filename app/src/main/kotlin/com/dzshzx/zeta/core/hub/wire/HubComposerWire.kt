package com.dzshzx.zeta.core.hub.wire

import kotlinx.serialization.EncodeDefault
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
internal data class DraftImageWire(
    val id: String = "",
    val type: String? = null,
    val bytes: Long = 0L,
)

@Serializable internal data class DraftFileWire(val entry: String = "", val label: String? = null)

@Serializable
internal data class DraftRecordWire(
    val key: String = "",
    val text: String = "",
    val selection: List<Int>? = null,
    val images: List<DraftImageWire>? = null,
    val files: List<DraftFileWire>? = null,
    val at: Long = 0L,
)

@Serializable
internal data class DraftsReplyWire(
    val drafts: List<DraftRecordWire>? = null,
    val previews: Map<String, String>? = null,
)

@Serializable
internal data class DraftSaveImageWire(
    val id: String,
    val type: String,
    val bytes: Long,
    val data: String? = null,
)

@Serializable
internal data class DraftSaveParamsWire(
    val key: String,
    val text: String,
    val selection: List<Int>,
    val images: List<DraftSaveImageWire>,
    val files: List<DraftFileWire>,
    val at: Long? = null,
)

@Serializable internal data class DraftRekeyParamsWire(val from: String, val to: String)

@Serializable internal data class DraftForgetParamsWire(val keys: List<String>)

@Serializable internal data class DraftImageReplyWire(val data: String = "")

@Serializable
internal data class SavedPromptWire(
    val id: String = "",
    val name: String = "",
    val text: String = "",
)

@Serializable internal data class PromptsReplyWire(val list: List<SavedPromptWire>? = null)

@Serializable internal data class PromptsReplaceParamsWire(val list: List<SavedPromptWire>)

@Serializable
internal data class PromptAddParamsWire(
    val name: String,
    val text: String,
    val dedupe: Boolean = false,
)

@Serializable
internal data class PromptUpdateParamsWire(val id: String, val name: String, val text: String)

@Serializable internal data class PromptMoveParamsWire(val id: String, val delta: Int)

@Serializable
internal data class ComposerUploadParamsWire(
    val backend: String,
    val local: String = "",
    val name: String = "",
    val data: String = "",
    val limit: Long = 0L,
)

@Serializable
internal data class ComposerUploadReplyWire(
    val path: String = "",
    @SerialName("too_large") val tooLarge: Boolean = false,
)

@Serializable
internal data class ComposerRemoveUploadParamsWire(val backend: String, val path: String)

@Serializable
internal data class ComposerCheckPathsParamsWire(val backend: String, val paths: List<String>)

@Serializable internal data class ComposerCheckPathsReplyWire(val kinds: List<String?>? = null)

@OptIn(ExperimentalSerializationApi::class)
@Serializable
internal data class ComposerSuggestParamsWire(
    @SerialName("conv_id") val convId: String = "",
    val text: String,
    val caret: Int,
    @SerialName("allow_settings") val allowSettings: Boolean = false,
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) val harness: String = "",
    val commands: List<SlashCommandWire>? = null,
)

@Serializable
internal data class SlashViewWire(
    val typing: Boolean = false,
    @SerialName("can_prepare") val canPrepare: Boolean = false,
    val trigger: String = "",
    val commands: List<SlashCommandWire>? = null,
)

@OptIn(ExperimentalSerializationApi::class)
@Serializable
internal data class ComposerCompleteParamsWire(
    @SerialName("conv_id") val convId: String = "",
    val text: String,
    val caret: Int,
    val name: String,
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) val harness: String = "",
)

@Serializable internal data class CompletedWire(val text: String = "", val caret: Int = 0)

@OptIn(ExperimentalSerializationApi::class)
@Serializable
internal data class ComposerSettingsCommandParamsWire(
    @SerialName("conv_id") val convId: String = "",
    val text: String,
    val editing: Boolean = false,
    @EncodeDefault(EncodeDefault.Mode.ALWAYS) val harness: String = "",
)

@Serializable internal data class SettingsCommandReplyWire(val command: String = "")
