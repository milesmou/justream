package dev.margbug.mydouyin.tv.ui

import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PlaybackNavigationTest {
    @Test
    fun startupUsesTheConfiguredDefaultOrTheFirstVisiblePlatformInListOrder() {
        val retired = Mode.of("youtube")
        val available = listOf(ModeInfo(Mode.BILI), ModeInfo(Mode.TVBOX))

        assertEquals(Mode.TVBOX, startupMode(Mode.TVBOX, available))
        assertEquals(Mode.BILI, startupMode(retired, available))
        assertEquals(Mode.HONGGUO, startupMode(retired, emptyList()))
    }

    @Test
    fun longVideoQueueStepsInFeedOrderAndSkipsLiveCardsOnTheNextPage() {
        val first = MediaCard(Mode.BILI, "first")
        val second = MediaCard(Mode.BILI, "second")
        val live = MediaCard(Mode.BILI, "live", isLive = true)
        val third = MediaCard(Mode.BILI, "third")
        val queue = PlaybackQueue(listOf(first, second), 1, "bili/home").append(listOf(live, third))

        assertEquals(first, queue.step(-1)?.current)
        val next = queue.step(1)
        assertEquals(third, next?.current)
        assertNull(next?.step(1))
    }

    @Test
    fun liveChannelsStepAcrossGroupsAndRoundPastEitherEnd() {
        fun ch(id: String) = MediaCard(Mode.TVBOX, id, isLive = true)
        val list = LiveList(listOf("央视" to listOf(ch("1"), ch("2")), "卫视" to listOf(ch("3"))), 1)

        assertEquals(2, list.step(1))
        assertEquals(0, list.step(-1))
        assertEquals(0, list.copy(index = 2).step(1))
        assertEquals(2, list.copy(index = 0).step(-1))
        assertNull(LiveList(listOf("" to listOf(ch("only"))), 0).step(1))
    }

    @Test
    fun liveModeCardsGroupBySubscriptionGroupAndKeepSelectedIndex() {
        fun liveCard(id: String, group: String) = MediaCard(
            source = Mode.LIVE,
            id = id,
            isLive = true,
            extra = buildJsonObject { if (group.isNotEmpty()) put("group", group) },
        )
        val c1 = liveCard("huya:660000", "LOL")
        val c2 = liveCard("douyu:9999", "户外")
        val c3 = liveCard("bilibili:6", "LOL")
        val grouped = liveListFor(c2, listOf(c1, c2, c3))

        assertEquals(listOf("LOL", "户外"), grouped.groups.map { it.first })
        assertEquals(listOf("huya:660000", "bilibili:6", "douyu:9999"), grouped.flat.map { it.id })
        assertEquals(2, grouped.index)
        assertEquals("douyu:9999", grouped.flat[grouped.index].id)
    }
}
