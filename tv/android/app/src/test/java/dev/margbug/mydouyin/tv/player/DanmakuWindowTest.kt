package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.core.DanmakuItem
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class DanmakuWindowTest {
    @Test
    fun twelveHoursOfSegmentsKeepAtMostThreeInMemory() {
        val scheduler = DanmakuScheduler()
        val segmentMs = 360_000L
        repeat(120) { segment ->
            scheduler.retainWindow((segment - 1) * segmentMs, (segment + 2) * segmentMs)
            for (index in segment..segment + 1) {
                scheduler.add(List(360) { DanmakuItem(timeSec = index * 360.0 + it, text = "$index-$it") })
            }
            scheduler.tick(segment * segmentMs)
            assertTrue(scheduler.retainedCount <= 1080)
        }
    }

    @Test
    fun liveBacklogIsBoundedAndSeekCanReloadEvictedComments() {
        val scheduler = DanmakuScheduler()
        repeat(3000) { scheduler.pushLive(DanmakuItem(text = "$it"), it.toLong()) }
        assertTrue(scheduler.retainedCount <= 512)
        assertTrue(scheduler.tick(2999).isNotEmpty())
        scheduler.clear()
        val items = List(4) { DanmakuItem(timeSec = it.toDouble(), text = "$it") }
        scheduler.add(items)
        scheduler.retainWindow(1000, 3000)
        assertEquals(2, scheduler.retainedCount)
        scheduler.add(items)
        assertEquals(4, scheduler.retainedCount)
    }
}
