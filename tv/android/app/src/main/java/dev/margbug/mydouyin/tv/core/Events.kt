package dev.margbug.mydouyin.tv.core

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.decodeFromJsonElement

/** A frame of `WS /api/v1/events` (contract §6), parsed into one case per event type. */
sealed interface CoreEvent {
    @Serializable data class AuthUpdated(val mode: Mode, val signedIn: Boolean = false, val account: String = "") : CoreEvent
    @Serializable data class Toast(val message: String, val level: ToastLevel = ToastLevel.INFO) : CoreEvent
    data class Unknown(val type: String) : CoreEvent

    companion object {
        /** Parses one frame; a frame that does not match its type's payload becomes [Unknown]. */
        fun parse(text: String): CoreEvent {
            val frame = runCatching { CoreJson.decodeFromString(EventFrame.serializer(), text) }
                .getOrElse { return Unknown("malformed") }
            val p = frame.payload
            return runCatching {
                when (frame.type) {
                    "auth.updated" -> CoreJson.decodeFromJsonElement<AuthUpdated>(p)
                    "toast" -> CoreJson.decodeFromJsonElement<Toast>(p)
                    else -> Unknown(frame.type)
                }
            }.getOrElse { Unknown(frame.type) }
        }
    }
}

@Serializable
enum class ToastLevel {
    @kotlinx.serialization.SerialName("info") INFO,
    @kotlinx.serialization.SerialName("warn") WARN,
    @kotlinx.serialization.SerialName("error") ERROR,
}

@Serializable
private data class EventFrame(val type: String, val payload: JsonObject = JsonObject(emptyMap()))
