package dev.margbug.mydouyin.tv.player

import android.media.MediaCodec
import android.media.MediaCrypto
import androidx.annotation.OptIn
import androidx.media3.common.Format
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DecoderReuseEvaluation
import androidx.media3.exoplayer.FormatHolder
import androidx.media3.exoplayer.mediacodec.ForwardingMediaCodecAdapter
import androidx.media3.exoplayer.mediacodec.MediaCodecAdapter
import androidx.media3.exoplayer.mediacodec.MediaCodecInfo
import androidx.media3.exoplayer.source.MediaSource
import androidx.media3.exoplayer.video.MediaCodecVideoRenderer

internal val hasHisiliconDecoder: Boolean
    get() = hasDecoder { it.startsWith("OMX.hisi.", ignoreCase = true) }

/**
 * Starts the next episode on a new decoder when the last one played to its end (#1278). Media3 flushes
 * the ended decoder and decodes on with it. Old TV firmware can stall or fail there, though a flush in
 * the middle of a video is fine (google/ExoPlayer#2120): on HiSilicon TVs auto-play stalled for seconds
 * where picking a quality by hand did not. Media3 works around it only for decoders it knows by name.
 */
@OptIn(UnstableApi::class)
internal class HisiliconVideoRenderer(builder: Builder) : MediaCodecVideoRenderer(builder) {
    private var boundary = false
    private var reinitialize = false

    override fun onStreamChanged(
        formats: Array<out Format>, startPositionUs: Long, offsetUs: Long, mediaPeriodId: MediaSource.MediaPeriodId,
    ) {
        super.onStreamChanged(formats, startPositionUs, offsetUs, mediaPeriodId)
        boundary = true
    }

    override fun onInputFormatChanged(formatHolder: FormatHolder): DecoderReuseEvaluation? {
        val previous = codec
        val result = super.onInputFormatChanged(formatHolder)
        reinitialize = boundary && previous is EndWatchingAdapter && previous === codec
        boundary = false
        return result
    }

    override fun shouldReinitCodec(): Boolean = reinitialize || super.shouldReinitCodec()

    override fun getMediaCodecConfiguration(
        codecInfo: MediaCodecInfo, format: Format, crypto: MediaCrypto?, codecOperatingRate: Float,
    ): MediaCodecAdapter.Configuration {
        reinitialize = false
        return super.getMediaCodecConfiguration(codecInfo, format, crypto, codecOperatingRate)
    }

    override fun onDisabled() {
        boundary = false
        reinitialize = false
        if ((codec as? EndWatchingAdapter)?.ended == true) releaseCodec()
        super.onDisabled()
    }
}

@OptIn(UnstableApi::class)
internal class EndWatchingAdapter(delegate: MediaCodecAdapter) : ForwardingMediaCodecAdapter(delegate) {
    /** Whether the decoder was told its stream is over and has not been flushed since. */
    var ended = false
        private set

    override fun queueInputBuffer(index: Int, offset: Int, size: Int, presentationTimeUs: Long, flags: Int) {
        if (flags and MediaCodec.BUFFER_FLAG_END_OF_STREAM != 0) ended = true
        super.queueInputBuffer(index, offset, size, presentationTimeUs, flags)
    }

    override fun flush() {
        super.flush()
        ended = false
    }
}
