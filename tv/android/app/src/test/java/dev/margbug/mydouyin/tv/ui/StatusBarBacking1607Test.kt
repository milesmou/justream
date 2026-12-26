package dev.margbug.mydouyin.tv.ui

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.junit4.createComposeRule
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** #1607: layered status bar backings keep the topmost backing's contrast until it leaves composition. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class StatusBarBacking1607Test {
    @get:Rule
    val compose = createComposeRule()

    @Test fun topmostBackingControlsStatusBarContrast() {
        val backings = mutableStateListOf<StatusBarBacking>()
        var showLightOverlay by mutableStateOf(false)
        compose.setContent {
            CompositionLocalProvider(LocalStatusBarBackings provides backings) {
                StatusBarBackingEffect(dark = true)
                if (showLightOverlay) StatusBarBackingEffect(dark = false)
            }
        }
        compose.waitForIdle()
        assertEquals(true, backings.lastOrNull()?.dark)

        showLightOverlay = true
        compose.waitForIdle()
        assertEquals(false, backings.lastOrNull()?.dark)

        showLightOverlay = false
        compose.waitForIdle()
        assertEquals(true, backings.lastOrNull()?.dark)
    }
}
