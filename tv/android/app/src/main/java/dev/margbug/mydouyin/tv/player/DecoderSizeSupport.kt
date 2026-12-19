package dev.margbug.mydouyin.tv.player

import android.media.MediaCodecList
import androidx.annotation.OptIn
import androidx.media3.common.Format
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DecoderReuseEvaluation
import androidx.media3.exoplayer.analytics.AnalyticsListener

/**
 * Whether the device's [decoderName] decodes [mimeType] at [width]×[height] exactly as given, the
 * height being the height, or null when the platform does not say.
 *
 * Media3 asks the same question but, when a decoder refuses a portrait size, accepts it if the
 * decoder takes the size on its side (MediaCodecInfo's rotated-resolution workaround). A Sony
 * BRAVIA (MT5891, Android 9) has `OMX.MTK.VIDEO.DECODER.AVC` take 1920×1080 but not 1080×1920,
 * so Media3 handed it Douyin's 1080×1920 1080P stream, which it drew as two side-by-side halves
 * without failing (#1030).
 */
internal fun decoderTakesSize(decoderName: String, mimeType: String, width: Int, height: Int): Boolean? {
    val info = MediaCodecList(MediaCodecList.ALL_CODECS).codecInfos
        .firstOrNull { !it.isEncoder && it.name == decoderName } ?: return null
    val video = runCatching { info.getCapabilitiesForType(mimeType) }.getOrNull()?.videoCapabilities ?: return null
    return video.isSizeSupported(width, height)
}

/** Reports each video format a player's decoder cannot take at its size to [onUnsupported] (#1030). */
@OptIn(UnstableApi::class)
internal class DecoderSizeWatch(private val onUnsupported: (decoderName: String, format: Format) -> Unit) : AnalyticsListener {
    private var decoderName: String? = null

    override fun onVideoDecoderInitialized(eventTime: AnalyticsListener.EventTime, decoderName: String, initializedTimestampMs: Long, initializationDurationMs: Long) {
        this.decoderName = decoderName
    }

    override fun onVideoInputFormatChanged(eventTime: AnalyticsListener.EventTime, format: Format, decoderReuseEvaluation: DecoderReuseEvaluation?) {
        // The first format of a codec arrives after its onVideoDecoderInitialized; a reused codec names itself.
        val decoder = decoderReuseEvaluation?.decoderName ?: decoderName ?: return
        val mime = format.sampleMimeType ?: return
        if (format.width <= 0 || format.height <= 0) return
        if (decoderTakesSize(decoder, mime, format.width, format.height) == false) onUnsupported(decoder, format)
    }
}
