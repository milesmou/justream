package dev.margbug.mydouyin.tv.player

import androidx.media3.common.Player

/**
 * Tracks live buffering stalls after initial frames have rendered and triggers a one-step
 * quality downgrade when buffering lasts >= 12 s continuously or >= 3 separate stalls occur
 * within a 25 s rolling window, with a cooldown to prevent cascading downgrades.
 */
internal class LiveStallTracker(
    private val continuousBufferingMs: Long = CONTINUOUS_BUFFERING_MS,
    private val stallWindowMs: Long = STALL_WINDOW_MS,
    private val stallCountThreshold: Int = STALL_COUNT_THRESHOLD,
    private val cooldownMs: Long = COOLDOWN_MS,
) {
    private var bufferingStartedAtMs: Long? = null
    private val stallTimestampsMs = ArrayDeque<Long>()
    private var lastTriggerAtMs: Long = Long.MIN_VALUE

    fun reset(clearCooldown: Boolean = true) {
        bufferingStartedAtMs = null
        stallTimestampsMs.clear()
        if (clearCooldown) lastTriggerAtMs = Long.MIN_VALUE
    }

    fun observe(
        state: Int,
        isLive: Boolean,
        playWhenReady: Boolean,
        switching: Boolean,
        hasRenderedFirstFrame: Boolean,
        nowMs: Long,
    ): Boolean {
        if (!isLive || !playWhenReady || switching || !hasRenderedFirstFrame) {
            bufferingStartedAtMs = null
            return false
        }
        if (state != Player.STATE_BUFFERING) {
            bufferingStartedAtMs = null
            return false
        }
        if (bufferingStartedAtMs == null) {
            bufferingStartedAtMs = nowMs
            while (stallTimestampsMs.isNotEmpty() && nowMs - stallTimestampsMs.first() > stallWindowMs) {
                stallTimestampsMs.removeFirst()
            }
            stallTimestampsMs.addLast(nowMs)
        }
        if (lastTriggerAtMs != Long.MIN_VALUE && nowMs - lastTriggerAtMs < cooldownMs) {
            return false
        }
        val continuousElapsed = nowMs - (bufferingStartedAtMs ?: nowMs)
        if (continuousElapsed >= continuousBufferingMs || stallTimestampsMs.size >= stallCountThreshold) {
            lastTriggerAtMs = nowMs
            bufferingStartedAtMs = null
            stallTimestampsMs.clear()
            return true
        }
        return false
    }

    companion object {
        const val CONTINUOUS_BUFFERING_MS = 12_000L
        const val STALL_WINDOW_MS = 25_000L
        const val STALL_COUNT_THRESHOLD = 3
        const val COOLDOWN_MS = 20_000L
    }
}
