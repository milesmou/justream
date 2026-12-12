package dev.margbug.mydouyin.tv.player

internal data class EpisodeExit(val positionMs: Long, val durationMs: Long, val finished: Boolean)

internal fun episodeExit(automatic: Boolean, durationSec: Int, manual: EpisodeExit?): EpisodeExit {
    if (!automatic && manual != null) return manual
    val duration = durationSec.coerceAtLeast(0) * 1000L
    return EpisodeExit(if (automatic) duration else 0L, duration, automatic)
}

/** Tracks consecutive stalls within one episode, using the player's monotonic clock. */
internal class VodRecovery {
    var attempts = 0
        private set
    private var bufferingSince: Long? = null
    private var frameSince: Long? = null
    private var lastFrames = -1
    private var anchorMs = 0L

    fun reset() {
        attempts = 0
        resetObservation()
    }

    fun resetObservation() {
        bufferingSince = null
        frameSince = null
    }

    fun tryRecover(reopen: () -> Boolean): Boolean {
        if (attempts >= 2) return false
        attempts++
        resetObservation()
        if (reopen()) return true
        attempts--
        return false
    }

    fun stalled(now: Long, buffering: Boolean, positionMs: Long, renderedFrames: Int?): Boolean {
        if (buffering) {
            frameSince = null
            val since = bufferingSince ?: now.also { bufferingSince = it }
            return now - since >= 20_000
        }
        bufferingSince = null
        if (renderedFrames == null || renderedFrames <= 0) {
            frameSince = null
            return false
        }
        // Only treat a static decoder counter as a freeze if the media clock advances.
        if (frameSince == null || renderedFrames != lastFrames || positionMs < anchorMs) {
            lastFrames = renderedFrames
            anchorMs = positionMs
            frameSince = now
            return false
        }
        return now - checkNotNull(frameSince) >= 10_000 && positionMs - anchorMs >= 5_000
    }
}
