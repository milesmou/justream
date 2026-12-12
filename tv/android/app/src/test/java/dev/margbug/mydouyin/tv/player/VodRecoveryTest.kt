package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.ui.EpisodeRetry
import org.junit.Assert.*
import org.junit.Test

class VodRecoveryTest {
    @Test fun manualAndNaturalTransitionsKeepDifferentResumePoints() {
        repeat(1000) { index ->
            val manual = EpisodeExit(65_000L + index, 100_000L, false)
            assertEquals(manual, episodeExit(false, 100, manual))
            assertEquals(EpisodeExit(100_000, 100_000, true), episodeExit(true, 100, manual))
        }
    }

    @Test fun prefetchBackoffStopsAndResetsForANewEpisode() {
        val retry = EpisodeRetry()
        var now = 0L
        for (delay in listOf(3000L, 10000L, 30000L)) {
            assertTrue(retry.allowed("a", now))
            retry.failed("a", now)
            now += delay
            assertFalse(retry.allowed("a", now - 1))
        }
        assertTrue(retry.allowed("a", now))
        retry.failed("a", now)
        assertFalse(retry.allowed("a", Long.MAX_VALUE))
        assertTrue(retry.allowed("b", now))
        retry.reset()
        assertTrue(retry.allowed("a", now))
    }

    @Test fun stalledDecoderNeedsAnAdvancingClockAndNoNewFrames() {
        val monitor = VodRecovery()
        assertFalse(monitor.stalled(0, false, 0, 20))
        assertFalse(monitor.stalled(10000, false, 0, 20))
        assertFalse(monitor.stalled(11000, false, 5000, 21))
        assertTrue(monitor.stalled(21000, false, 15000, 21))
        monitor.resetObservation()
        assertFalse(monitor.stalled(35000, false, 29000, 21))
        assertFalse(monitor.stalled(50000, false, 44000, null))
    }

    @Test fun bufferingTimeoutAndRecoveryBudget() {
        val monitor = VodRecovery()
        assertFalse(monitor.stalled(0, true, 0, null))
        assertFalse(monitor.stalled(19999, true, 0, null))
        assertTrue(monitor.stalled(20000, true, 0, null))
        assertFalse(monitor.tryRecover { false })
        repeat(2) { assertTrue(monitor.tryRecover { true }) }
        assertFalse(monitor.tryRecover { error("retry loop") })
        monitor.reset()
        assertTrue(monitor.tryRecover { true })
    }
}
