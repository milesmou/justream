package dev.margbug.mydouyin.tv.player

import android.content.ContextWrapper
import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.audio.AudioProcessingPipeline
import androidx.media3.common.audio.AudioProcessor
import androidx.media3.common.audio.AudioProcessor.AudioFormat
import androidx.media3.common.util.UnstableApi
import com.google.common.collect.ImmutableList
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.TvSettings
import java.nio.ByteBuffer
import java.nio.ByteOrder
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(UnstableApi::class)
class LoudnessAndDefaultSpeedTest {
    private fun LoudnessAudioProcessor.setFixedGain(gain: Float) = setSession(
        PlaySession("s", Mode.BILI, "id", streamUrl = "video", volumeGain = gain), enabled = true, onTv = true,
    )

    private var prefs = TvSettings(defaultSpeed = 1.25f)
    private val playback = PlaybackController(
        ContextWrapper(null), CoroutineScope(Dispatchers.Unconfined), { null }, { prefs }, {},
    )

    private fun open(id: String, episode: Int = 0, live: Boolean = false, quality: String = "") {
        val source = if (live) Mode.LIVE else Mode.HONGGUO
        playback.applyOpenedState(
            PlaySession(
                "$id-$episode-$quality", source, id, isLive = live,
                streamUrl = "https://example.org/media", currentEpisodeIndex = episode,
            ),
            PlayRequest(source, id, episodeIndex = episode, quality = quality),
        )
    }

    @Test
    fun manualSpeedSurvivesEpisodeAndQualityChangesUntilAnotherShowOrClose() {
        open("first")
        assertEquals(1.25f, playback.rate)
        prefs = prefs.copy(defaultSpeed = 1.5f)
        assertEquals(1.5f, playback.rate)
        playback.setPlaybackSpeed(0.75f)
        prefs = prefs.copy(defaultSpeed = 2f)
        assertEquals(0.75f, playback.rate)
        open("first", episode = 1)
        assertEquals(0.75f, playback.rate)
        open("first", episode = 1, quality = "1080P")
        assertEquals(0.75f, playback.rate)
        open("second")
        assertEquals(2f, playback.rate)
        playback.setPlaybackSpeed(0.5f)
        playback.close()
        assertEquals(2f, playback.rate)
    }

    @Test
    fun liveAlwaysRunsAtNormalSpeedAndInvalidDefaultsFallBackToNormal() {
        open("video")
        playback.boost(true)
        open("room", live = true)
        assertEquals(1f, playback.rate)
        playback.setPlaybackSpeed(1.5f)
        playback.boost(true)
        assertEquals(1f, playback.rate)
        open("video")
        assertEquals(1.25f, playback.rate)
        prefs = prefs.copy(defaultSpeed = 1.75f)
        open("other")
        assertEquals(1f, playback.rate)
    }

    @Test
    fun pipelineCanPollOutputBeforeFirstPcmBuffer() {
        val pipeline = AudioProcessingPipeline(ImmutableList.of(LoudnessAudioProcessor()))
        pipeline.configure(AudioFormat(48_000, 1, C.ENCODING_PCM_16BIT))
        pipeline.flush()
        assertTrue(pipeline.isOperational)
        assertFalse(pipeline.output.hasRemaining())
    }

    @Test
    fun emptyInputProducesNoOutputAtUnityOrWithGain() {
        for (gain in listOf(1f, 2f)) {
            val processor = LoudnessAudioProcessor()
            processor.setFixedGain(gain)
            processor.configure(AudioFormat(48_000, 1, C.ENCODING_PCM_16BIT))
            processor.flush()
            processor.queueInput(AudioProcessor.EMPTY_BUFFER)
            assertFalse(processor.output.hasRemaining())
            processor.queueInput(ByteBuffer.allocateDirect(0))
            assertFalse(processor.output.hasRemaining())
        }
    }

    @Test
    fun emptyInputPreservesPendingPcm() {
        for (gain in listOf(1f, 2f)) {
            val processor = LoudnessAudioProcessor()
            processor.setFixedGain(gain)
            processor.configure(AudioFormat(48_000, 1, C.ENCODING_PCM_16BIT))
            processor.flush()
            val input = ByteBuffer.allocateDirect(2).order(ByteOrder.nativeOrder())
            input.putShort(1000).flip()
            processor.queueInput(input)
            processor.queueInput(AudioProcessor.EMPTY_BUFFER)
            val output = processor.output
            assertEquals(2, output.remaining())
            assertEquals((1000 * gain).toInt(), output.short.toInt())
        }
    }

    @Test
    fun requeuedOutputConsumesOnlyItsRemainingSamples() {
        val processor = LoudnessAudioProcessor()
        processor.configure(AudioFormat(48_000, 1, C.ENCODING_PCM_16BIT))
        processor.flush()
        val input = ByteBuffer.allocateDirect(6).order(ByteOrder.nativeOrder())
        input.putShort(100).putShort(200).putShort(300).flip()
        processor.queueInput(input)
        val previous = processor.output
        previous.position(2)
        previous.limit(4)
        processor.queueInput(previous)
        assertEquals(4, previous.position())
        assertFalse(previous.hasRemaining())
        val output = processor.output
        assertEquals(2, output.remaining())
        assertEquals(200, output.short.toInt())
    }

    @Test
    fun unityConsumesOnlyRemainingPcmAcrossFlushAndReset() {
        val processor = LoudnessAudioProcessor()
        fun passThrough(encoding: Int) {
            processor.configure(AudioFormat(48_000, 1, encoding))
            processor.flush()
            assertFalse(processor.isEnded)
            val input = ByteBuffer.allocateDirect(12).order(ByteOrder.nativeOrder())
            input.putFloat(0f).putFloat(-0.75f).flip()
            input.position(4)
            val expected = ByteBuffer.allocate(4).order(ByteOrder.nativeOrder())
            expected.putFloat(-0.75f).flip()
            processor.queueInput(input)
            assertEquals(8, input.position())
            assertFalse(input.hasRemaining())
            assertEquals(expected, processor.output)
            processor.queueEndOfStream()
            assertTrue(processor.isEnded)
        }
        passThrough(C.ENCODING_PCM_16BIT)
        passThrough(C.ENCODING_PCM_FLOAT)
        processor.reset()
        assertFalse(processor.isActive)
        passThrough(C.ENCODING_PCM_16BIT)
    }

    @Test
    fun pcm16AttenuatesBoostsAndBypassesWithoutReconfiguring() {
        val processor = LoudnessAudioProcessor()
        processor.configure(AudioFormat(48_000, 1, C.ENCODING_PCM_16BIT))
        processor.flush()
        fun samples(gain: Float, vararg values: Int): List<Int> {
            processor.setFixedGain(gain)
            val input = ByteBuffer.allocateDirect(values.size * 2).order(ByteOrder.nativeOrder())
            for (value in values) input.putShort(value.toShort())
            input.flip()
            processor.queueInput(input)
            val output = processor.output
            return List(output.remaining() / 2) { output.short.toInt() }
        }
        assertEquals(listOf(6000, -6000), samples(0.5f, 12000, -12000))
        assertEquals(listOf(24000, -24000), samples(2f, 12000, -12000))
        assertEquals(listOf(29984, -29984, 32393, -32393), samples(2f, 15000, -15000, 32767, -32768))
        assertEquals(listOf(32767, -32768), samples(1.005f, 32767, -32768))
    }

    @Test
    fun tvHongguoLevelsPcmWithoutClippingOrCarryingGainAcrossEpisodes() {
        val processor = LoudnessAudioProcessor()
        val session = PlaySession("s1", Mode.HONGGUO, "episode", streamUrl = "video")
        processor.setSession(session, enabled = true, onTv = true)
        processor.configure(AudioFormat(48_000, 2, C.ENCODING_PCM_16BIT))
        processor.flush()
        fun block(left: Int, right: Int = -left): Pair<Int, Int> {
            val input = ByteBuffer.allocateDirect(960 * 4).order(ByteOrder.nativeOrder())
            repeat(960) { input.putShort(left.toShort()).putShort(right.toShort()) }
            input.flip()
            processor.queueInput(input)
            assertFalse(input.hasRemaining())
            val out = processor.output
            assertEquals(960 * 4, out.remaining())
            out.position(out.limit() - 4)
            return out.short.toInt() to out.short.toInt()
        }
        repeat(50) { assertEquals(32 to -32, block(32)) }
        // -18.3 dBFS is inside the unity band, including just after silence.
        assertEquals(4000 to -4000, block(4000))
        assertTrue(block(1000).first in 1000..1050)
        repeat(100) { block(1000) }
        processor.setSession(session, enabled = true, onTv = true)
        val (left, right) = block(1000, -500)
        assertTrue(left in 2725..2740)
        assertTrue(kotlin.math.abs(left + 2 * right) <= 1)
        repeat(5) { assertEquals(0 to 0, block(0)) }
        assertTrue(block(1000).first in 2735..2755)
        assertEquals(32767 to -32768, block(32767, -32768))
        assertEquals(5000 to -5000, block(5000))
        repeat(60) { block(16000) }
        assertTrue(block(16000).first in 11320..11335)
        repeat(50) { block(1000) }
        processor.flush()
        assertTrue(block(1000).first in 1001..1050)
        repeat(50) { block(1000) }
        processor.setSession(session.copy(sessionId = "s2"), enabled = true, onTv = true)
        assertTrue(block(1000).first in 1001..1050)
        processor.setSession(session, enabled = false, onTv = true)
        assertEquals(1000 to -1000, block(1000))
    }

    @Test
    fun dialogueLevelingOnlyAppliesToTvHongguoVodWithoutMetadata() {
        val session = PlaySession("s1", Mode.HONGGUO, "episode", streamUrl = "video")
        val processor = LoudnessAudioProcessor()
        processor.configure(AudioFormat(48_000, 1, C.ENCODING_PCM_FLOAT))
        processor.flush()
        fun level(s: PlaySession, tv: Boolean = true): Float {
            processor.setSession(s, enabled = true, onTv = tv)
            val input = ByteBuffer.allocateDirect(48_000 * 4).order(ByteOrder.nativeOrder())
            repeat(48_000) { input.putFloat(0.03f) }
            input.flip()
            processor.queueInput(input)
            val out = processor.output
            return out.getFloat(out.limit() - 4)
        }
        assertTrue(level(session) in 0.076f..0.078f)
        assertEquals(0.03f, level(session, tv = false))
        assertEquals(0.03f, level(session.copy(isLive = true)))
        assertEquals(0.03f, level(session.copy(source = Mode.TVBOX)))
        assertEquals(0.015f, level(session.copy(volumeGain = 0.5f)))
    }

    @Test
    fun dialogueReferenceIsBoundedAndIsolatedFromRetiredSinks() {
        val series = DialogueSeries()
        val session = PlaySession("one", Mode.HONGGUO, "series", streamUrl = "video")
        fun processor(s: PlaySession) = LoudnessAudioProcessor(series).apply {
            setSession(s, true, true)
            configure(AudioFormat(48_000, 1, C.ENCODING_PCM_FLOAT))
            flush()
        }
        fun play(sink: LoudnessAudioProcessor, value: Float, blocks: Int): Float {
            val input = ByteBuffer.allocateDirect(960 * 4).order(ByteOrder.nativeOrder())
            repeat(960) { input.putFloat(value) }
            var last = 0f
            repeat(blocks) {
                input.rewind()
                sink.queueInput(input)
                last = sink.output.getFloat(959 * 4)
            }
            return last
        }
        val old = processor(session)
        play(old, 0.04f, 300)
        val second = session.copy(sessionId = "two", currentEpisodeIndex = 1)
        val current = processor(second)
        assertEquals(0.12f, play(current, 0.12f, 100), 0.0001f)
        play(old, 0.5f, 300)
        old.flush()
        // The quieter preceding episode requests no more than 0.75 dB of cut.
        assertEquals(0.1101f, play(current, 0.12f, 200), 0.0003f)
        play(current, 0.03f, 80)
        current.audioSessionChanged()
        assertTrue(play(current, 0.03f, 1) in 0.030f..0.032f)
        play(current, 0.03f, 240)
        current.setSession(second.copy(id = "another", currentEpisodeIndex = 2), true, true)
        assertEquals(0.12f, play(current, 0.12f, 300), 0.0001f)
        current.setSession(second, false, true)
        current.setSession(second, true, true)
        assertEquals(0.12f, play(current, 0.12f, 300), 0.0001f)
    }

    @Test
    fun dialogueRangeMatchesDesktopAcrossBufferSizes() {
        for (frames in listOf(240, 480, 960)) {
            val processor = LoudnessAudioProcessor()
            processor.setSession(PlaySession("s", Mode.HONGGUO, "id", streamUrl = "video"), true, true)
            processor.configure(AudioFormat(48_000, 1, C.ENCODING_PCM_FLOAT))
            processor.flush()
            val buffer = ByteBuffer.allocateDirect(frames * 4).order(ByteOrder.nativeOrder())
            fun play(level: Float, seconds: Int): Float {
                var result = 0f
                repeat(seconds * 48_000 / frames) {
                    buffer.clear()
                    repeat(frames) { buffer.putFloat(level) }
                    buffer.flip()
                    processor.queueInput(buffer)
                    val output = processor.output
                    result = output.getFloat(output.limit() - 4)
                }
                return result
            }
            assertEquals(0.1705f, play(0.2f, 2), 0.001f)
            assertEquals(0.0825f, play(0.03f, 3), 0.001f)
            assertEquals(0.1518f, play(0.2f, 2), 0.001f)
            assertEquals(0f, play(Float.NaN, 1), 0f)
            assertTrue(play(0.03f, 3) in 0.073f..0.085f)
        }
    }

    @Test
    fun floatPcmLimitsPeaksAtMaximumBoost() {
        val processor = LoudnessAudioProcessor()
        processor.configure(AudioFormat(48_000, 2, C.ENCODING_PCM_FLOAT))
        processor.flush()
        processor.setFixedGain(2.81838f)
        val input = ByteBuffer.allocateDirect(8).order(ByteOrder.nativeOrder())
        input.putFloat(0.1f).putFloat(-1f).flip()
        processor.queueInput(input)
        val output = processor.output
        assertEquals(0.281838f, output.float, 0.00001f)
        assertEquals(-0.98855f, output.float, 0.00001f)
    }
}
