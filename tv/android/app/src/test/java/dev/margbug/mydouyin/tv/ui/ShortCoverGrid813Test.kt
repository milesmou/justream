package dev.margbug.mydouyin.tv.ui

import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Aspect
import dev.margbug.mydouyin.tv.core.Mode
import org.junit.Assert.assertEquals
import org.junit.Test

class ShortCoverGrid813Test {
    @Test fun phonesShowThreeColumnsOfVerticalCovers() {
        for (width in listOf(360.dp, 390.dp, 412.dp)) {
            assertEquals(3, feedGridColumns(Mode.BILI, width, 0.dp, Aspect.VERTICAL, false, false, 16.dp))
            assertEquals(2, feedGridColumns(Mode.BILI, width, 0.dp, Aspect.LANDSCAPE, false, false, 16.dp))
        }
        assertEquals(2, feedGridColumns(Mode.BILI, 299.dp, 0.dp, Aspect.VERTICAL, false, false, 16.dp))
        assertEquals(6, feedGridColumns(Mode.BILI, 960.dp, 0.dp, Aspect.VERTICAL, true, false, 16.dp))
        val tablet = feedGridColumns(Mode.BILI, 800.dp, 0.dp, Aspect.VERTICAL, false, false, 16.dp)
    }
}
