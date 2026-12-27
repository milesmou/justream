package dev.margbug.mydouyin.tv.player

import android.media.MediaCodecInfo
import android.media.MediaCodecList
import android.os.Build
import androidx.annotation.OptIn
import androidx.media3.common.Format
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DecoderReuseEvaluation
import androidx.media3.exoplayer.analytics.AnalyticsListener
import androidx.media3.exoplayer.mediacodec.MediaCodecInfo as Media3CodecInfo
import androidx.media3.exoplayer.mediacodec.MediaCodecSelector
import java.util.Locale

@Volatile private var cachedCodecInfos: Array<MediaCodecInfo>? = null

private fun allCodecInfos(): Array<MediaCodecInfo> {
    if ("robolectric".equals(Build.FINGERPRINT, ignoreCase = true)) {
        return MediaCodecList(MediaCodecList.ALL_CODECS).codecInfos
    }
    return cachedCodecInfos ?: MediaCodecList(MediaCodecList.ALL_CODECS).codecInfos.also {
        cachedCodecInfos = it
    }
}

/** Whether the device has a decoder whose name [matches]. */
internal fun hasDecoder(matches: (String) -> Boolean): Boolean =
    allCodecInfos().any { !it.isEncoder && matches(it.name) }

/**
 * Whether the device's [decoderName] decodes [mimeType] at [width]×[height] exactly as given, the
 * height being the height, or null when the platform does not say.
 *
 * Media3 asks the same question but, when a decoder refuses a portrait size, accepts it if the
 * decoder takes the size on its side (MediaCodecInfo's rotated-resolution workaround). A Sony
 * BRAVIA (MT5891, Android 9) has `OMX.MTK.VIDEO.DECODER.AVC` take 1920×1080 but not 1080×1920,
 * so Media3 handed it a 1080×1920 1080P stream, which it drew as two side-by-side halves
 * without failing (#1030).
 */
internal fun decoderTakesSize(decoderName: String, mimeType: String, width: Int, height: Int): Boolean? {
    val info = allCodecInfos()
        .firstOrNull { !it.isEncoder && it.name == decoderName } ?: return null
    val video = runCatching { info.getCapabilitiesForType(mimeType) }.getOrNull()?.videoCapabilities ?: return null
    return video.isSizeSupported(width, height)
}

/**
 * Whether [info] is a software-only video decoder (`softwareOnly` or Google/AOSP CPU decoders
 * such as `OMX.google.*` / `c2.android.*`).
 */
@OptIn(UnstableApi::class)
internal fun isSoftwareVideoDecoder(info: Media3CodecInfo): Boolean {
    if (info.softwareOnly) return true
    val lower = info.name.lowercase(Locale.ROOT)
    return lower.startsWith("omx.google.") ||
        lower.startsWith("c2.android.") ||
        lower.startsWith("c2.google.")
}

/**
 * [delegate] restricted to hardware video decoders only: software video decoders (`OMX.google.*`,
 * `c2.android.*`, or any codec flagged `softwareOnly`) are excluded. Audio decoders are untouched.
 */
@OptIn(UnstableApi::class)
internal fun hardwareOnlyVideoCodecSelector(delegate: MediaCodecSelector = MediaCodecSelector.DEFAULT) =
    MediaCodecSelector { mime, secure, tunneling ->
        val codecs = delegate.getDecoderInfos(mime, secure, tunneling)
        if (!MimeTypes.isVideo(mime)) codecs else codecs.filterNot(::isSoftwareVideoDecoder)
    }

/**
 * The hardware HEVC decoders Media3 can use here; null when the platform cannot say. Devices with no
 * hardware HEVC decoder report `noHevc = true` to the core so it picks H.264 instead of playing sound
 * over black (#1431, #1088).
 */
@OptIn(UnstableApi::class)
internal fun hevcDecoders(delegate: MediaCodecSelector = MediaCodecSelector.DEFAULT): List<String>? = runCatching {
    hardwareOnlyVideoCodecSelector(delegate)
        .getDecoderInfos(MimeTypes.VIDEO_H265, false, false)
        .map { it.name }
}.getOrNull()

/**
 * Whether [decoderName] is an old MediaTek TV OMX H.264 decoder on a portrait frame it lays out at the
 * wrong stride. Such a decoder's media_codecs.xml declares 1920×1920 or 4096×2160, so it says yes to
 * isSizeSupported(1080, 1920), yet a portrait frame 1080 wide or more than 1280 high comes out as two
 * side-by-side halves without an error: the plain size check never fired on the BRAVIA (#1030). Phones
 * carry the same decoder names and draw such frames fine, and newer TVs decode on Codec2 `c2.mtk.*`,
 * so only a TV's `OMX.MTK.VIDEO.DECODER.AVC` counts. Its HEVC sibling plays portrait 4K whole on the
 * same set, so it is left alone.
 */
internal fun mtkTvPortraitStrideDefect(decoderName: String, width: Int, height: Int, isTv: Boolean): Boolean =
    isTv && decoderName.equals(MTK_TV_AVC_DECODER, ignoreCase = true) &&
        height > width && (height > 1280 || width >= 1080)

private const val MTK_TV_AVC_DECODER = "OMX.MTK.VIDEO.DECODER.AVC"

/**
 * Reports each video format a player's decoder would garble at its size to [onUnsupported], with
 * why: the platform declares the size on neither side, or [mtkTvPortraitStrideDefect] (#1030).
 */
@OptIn(UnstableApi::class)
internal class DecoderSizeWatch(
    private val isTv: Boolean,
    private val onUnsupported: (decoderName: String, format: Format, reason: String) -> Unit,
) : AnalyticsListener {
    private var decoderName: String? = null

    override fun onVideoDecoderInitialized(eventTime: AnalyticsListener.EventTime, decoderName: String, initializedTimestampMs: Long, initializationDurationMs: Long) {
        this.decoderName = decoderName
    }

    override fun onVideoInputFormatChanged(eventTime: AnalyticsListener.EventTime, format: Format, decoderReuseEvaluation: DecoderReuseEvaluation?) {
        // The first format of a codec arrives after its onVideoDecoderInitialized; a reused codec names itself.
        val decoder = decoderReuseEvaluation?.decoderName ?: decoderName ?: return
        val mime = format.sampleMimeType ?: return
        if (format.width <= 0 || format.height <= 0) return
        val declared = decoderTakesSize(decoder, mime, format.width, format.height)
        val reason = when {
            // Old boxes declare only landscape sizes: rk3128's `OMX.rk.video_decoder.avc` refuses 720×1280 yet
            // decodes it whole (#1150), so a portrait size counts as beyond the decoder only on both sides.
            declared == false && decoderTakesSize(decoder, mime, format.height, format.width) == false ->
                "isSizeSupported=false"
            mtkTvPortraitStrideDefect(decoder, format.width, format.height, isTv) ->
                "mtk_tv_portrait_stride isSizeSupported=$declared"
            else -> return
        }
        onUnsupported(decoder, format, reason)
    }
}
