package dev.margbug.mydouyin.tv.player

import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.audio.AudioProcessor.AudioFormat
import androidx.media3.common.audio.AudioProcessor.StreamMetadata
import androidx.media3.common.audio.BaseAudioProcessor
import androidx.media3.common.util.UnstableApi
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import java.nio.ByteBuffer
import kotlin.math.abs
import kotlin.math.exp
import kotlin.math.log10
import kotlin.math.pow
import kotlin.math.roundToInt
import kotlin.math.sqrt
import kotlin.math.tanh

@OptIn(UnstableApi::class)
internal class LoudnessAudioProcessor(private val series: DialogueSeries = DialogueSeries()) : BaseAudioProcessor() {
    private class Gain(val fixed: Float, val dialogue: DialogueLeveler? = null)
    @Volatile private var gainSettings = Gain(1f)

    fun setSession(session: PlaySession, enabled: Boolean, onTv: Boolean) {
        val normalize = enabled && !session.isLive
        val fixed = if (normalize && session.volumeGain > 0f) session.volumeGain else 1f
        // Hongguo has no loudness metadata. Keep the envelope across unrelated
        // settings changes, but never carry it into another episode.
        gainSettings = if (normalize && onTv && session.source == Mode.HONGGUO && fixed == 1f) {
            gainSettings.takeIf { it.dialogue?.episode?.matches(session) == true }
                ?: Gain(1f, DialogueLeveler(series.activate(session)))
        } else {
            series.clear()
            Gain(fixed)
        }
    }

    fun audioSessionChanged() {
        val active = gainSettings.dialogue ?: return
        // The playback thread may still be finishing the previous buffer.
        // Replace the detector instead of mutating it from the UI thread.
        gainSettings = Gain(1f, DialogueLeveler(series.rebind(active.episode)))
    }

    override fun onFlush(streamMetadata: StreamMetadata) {
        gainSettings.dialogue?.reset()
    }

    // Stay in the PCM chain at unity so a settings change needs no sink rebuild.
    override fun onConfigure(inputAudioFormat: AudioFormat): AudioFormat = when (inputAudioFormat.encoding) {
        C.ENCODING_PCM_16BIT, C.ENCODING_PCM_FLOAT -> inputAudioFormat
        else -> AudioFormat.NOT_SET
    }

    override fun queueInput(inputBuffer: ByteBuffer) {
        // Media3 polls with EMPTY_BUFFER, which is also the initial output buffer.
        if (!inputBuffer.hasRemaining()) return

        val settings = gainSettings
        val gain = settings.fixed
        val position = inputBuffer.position()
        val limit = inputBuffer.limit()
        var output = replaceOutputBuffer(limit - position)
        if (output === inputBuffer) {
            // Reusing our own previous output cleared its range. Restore it and force a distinct buffer.
            inputBuffer.limit(limit)
            inputBuffer.position(position)
            output = replaceOutputBuffer(inputBuffer.capacity() + 1)
        }
        when {
            settings.dialogue != null -> settings.dialogue.process(inputBuffer, output, inputAudioFormat)
            abs(gain - 1f) < 0.01f -> output.put(inputBuffer)
            inputAudioFormat.encoding == C.ENCODING_PCM_16BIT -> {
                while (inputBuffer.hasRemaining()) {
                    val sample = inputBuffer.short * (gain / 32768f)
                    output.putShort((softLimit(sample) * 32768f).roundToInt().toShort())
                }
            }
            inputAudioFormat.encoding == C.ENCODING_PCM_FLOAT -> {
                while (inputBuffer.hasRemaining()) output.putFloat(softLimit(inputBuffer.float * gain))
            }
            else -> output.put(inputBuffer)
        }
        output.flip()
    }

    // Same -1 dBFS knee and -0.1 dBFS asymptote as internal/media/loudness.go.
    private fun softLimit(sample: Float): Float {
        val ceiling = 0.89125f
        val knee = 0.98855f - ceiling
        val magnitude = abs(sample)
        if (magnitude <= ceiling) return sample
        val limited = ceiling + knee * tanh((magnitude - ceiling) / knee)
        return if (sample < 0f) -limited else limited
    }
}

/** Controller-owned, with one publication per audio sink and episode. */
internal class DialogueSeries {
    class Episode(val seriesId: String, val index: Int, val sessionId: String, val reference: Double) {
        @Volatile var measured = 0.0

        fun matches(session: PlaySession) = sessionId == session.sessionId &&
            seriesId == session.id && index == session.currentEpisodeIndex
    }

    private var current: Episode? = null

    fun activate(session: PlaySession): Episode {
        val reference = current?.takeIf {
            it.seriesId.isNotBlank() && it.seriesId == session.id && it.index != session.currentEpisodeIndex
        }?.measured ?: 0.0
        return Episode(session.id, session.currentEpisodeIndex, session.sessionId, reference).also { current = it }
    }

    fun rebind(old: Episode): Episode {
        val next = Episode(old.seriesId, old.index, old.sessionId, old.reference)
        if (current === old) current = next
        return next
    }

    fun clear() {
        current = null
    }
}

/** Same linked compression curve as dialogueEnvelope in internal/media/loudness_windows.go. */
private class DialogueLeveler(val episode: DialogueSeries.Episode) {
    private var power = 0.0
    private var gainDb = 0.0
    private var last = 1.0
    private var gap = 0.0
    private var sceneDb = 0.0
    private var meanDb = 0.0
    private var activeSeconds = 0.0

    fun reset() {
        power = 0.0
        gainDb = 0.0
        last = 1.0
        gap = 0.0
        sceneDb = 0.0
        meanDb = 0.0
        activeSeconds = 0.0
    }

    private fun targetDb(db: Double, seconds: Double): Double {
        var delta = 0.0
        var trim = 0.0
        if (db >= -38) {
            if (activeSeconds == 0.0) sceneDb = db
            sceneDb += (db - sceneDb) * (1 - exp(-seconds / 3))
            delta = db - sceneDb
            activeSeconds += seconds
            meanDb += (db - meanDb) * seconds / activeSeconds
            if (activeSeconds >= 3) {
                val ref = episode.reference
                episode.measured = if (ref < 0) meanDb + 0.75 * (ref - meanDb) else meanDb
                if (ref < 0) {
                    trim = ((ref - meanDb) * 0.35).coerceIn(-0.75, 0.75) * minOf(1.0, (activeSeconds - 3) / 2)
                }
            }
        }
        val gate = ((db + 48) / 10).coerceIn(0.0, 1.0)
        val lift = (-19.5 - db) * 0.75 + 0.25 * maxOf(0.0, -delta - 4)
        val cut = minOf(1.5, (db + 16.5) * 0.55) + 0.40 * maxOf(0.0, delta - 3)
        return (gate * lift.coerceIn(0.0, 9.0) - maxOf(0.0, cut) + trim).coerceIn(-3.0, 9.0)
    }

    private fun sample(input: ByteBuffer, pcm16: Boolean): Float {
        if (pcm16) return input.short / 32768f
        val value = input.float
        return if (value.isFinite()) value.coerceIn(-1f, 1f) else 0f
    }

    fun process(input: ByteBuffer, output: ByteBuffer, format: AudioFormat) {
        val pcm16 = format.encoding == C.ENCODING_PCM_16BIT
        val channels = format.channelCount
        val bytes = format.bytesPerFrame
        val blockFrames = (format.sampleRate / 50).coerceAtLeast(1)
        while (input.remaining() >= bytes) {
            val frames = minOf(input.remaining() / bytes, blockFrames)
            val start = input.position()
            var energy = 0.0
            var peak = 0f
            repeat(frames * channels) {
                val value = sample(input, pcm16)
                energy += value.toDouble() * value
                peak = maxOf(peak, abs(value))
            }
            input.position(start)
            val blockPower = energy / (frames * channels)
            val seconds = frames.toDouble() / format.sampleRate
            val noisePower = 0.005 * 0.005
            // Do not mistake the first normal syllable after silence for quiet audio.
            if (power < noisePower) power = blockPower
            power += (blockPower - power) * (1 - exp(-seconds / 0.035))
            val target = targetDb(10 * log10(maxOf(power, 1e-10)), seconds)
            if (blockPower < noisePower) {
                // Keep the same gain between syllables. Longer pauses decay to unity.
                gap += seconds
                if (gap > 0.1) gainDb *= exp(-seconds / 0.4)
            } else {
                gap = 0.0
                val tau = if (target < gainDb) 0.035 else 0.120
                gainDb += (target - gainDb) * (1 - exp(-seconds / tau))
            }
            // A peak immediately limits the boost without resetting the slow gain.
            val limit = maxOf(1.0, minOf(0.89125 / maxOf(peak, 1e-5f), 0.14 / sqrt(maxOf(blockPower, 1e-10))))
            val from = minOf(last, limit)
            val end = minOf(10.0.pow(gainDb / 20), limit, from * exp(2.4 * seconds))
            val step = (end - from) / frames
            repeat(frames) { frame ->
                val scale = from + step * (frame + 1)
                repeat(channels) {
                    if (pcm16) {
                        output.putShort((input.short * scale).roundToInt().coerceIn(-32768, 32767).toShort())
                    } else {
                        output.putFloat((sample(input, false) * scale).toFloat().coerceIn(-1f, 1f))
                    }
                }
            }
            last = end
        }
        output.put(input)
    }
}
