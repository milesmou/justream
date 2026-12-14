package dev.margbug.mydouyin.tv.ui

import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Test

class IssuePickerTest {
    @Test
    fun mainHalvesAdvanceButCutsStayManual() {
        val episodes = (0..4).map { i ->
            Episode(index = i, extra = buildJsonObject {
                put("tvIssue", if (i == 4) 1 else i / 2 + 1)
                put("tvCut", i == 4)
            })
        }
        val session = PlaySession(sessionId = "test", source = Mode.TVBOX, id = "show",
            streamUrl = "https://example.org/test.mp4", episodes = episodes)
        fun after(i: Int) = nextPlaybackAfterEnd(session.copy(currentEpisodeIndex = i), false, true)
        assertEquals(EndOfPlaybackAction.Episode(1), after(0))
        assertEquals(EndOfPlaybackAction.Episode(2), after(1))
        assertEquals(EndOfPlaybackAction.None, after(3))
        assertEquals(EndOfPlaybackAction.None, after(4))
    }
}
