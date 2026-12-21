package dev.margbug.mydouyin.tv.ui

import android.view.ViewGroup
import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.AndroidComposeTestRule
import androidx.compose.ui.test.junit4.ComposeTestRule
import androidx.test.ext.junit.rules.ActivityScenarioRule
import org.robolectric.shadows.ShadowLooper

/** True once `compose.setContent` has attached a Compose root to the activity's content frame. */
internal fun ComposeTestRule.hasContentRoot(): Boolean {
    val rule = this as? AndroidComposeTestRule<*, *> ?: return true
    val content = rule.activity.findViewById<ViewGroup>(android.R.id.content)
    return content != null && content.childCount > 0
}

/**
 * Like [ComposeTestRule.runOnIdle], but avoids Compose's 2-second empty-root
 * `CountDownLatch.await(2, SECONDS)` stall on Robolectric's main thread when no Compose root is
 * mounted yet (pre-`setContent` setup, ViewModel-only tests, or `@After` cleanup).
 */
internal fun <R> ComposeTestRule.runMain(block: () -> R): R {
    if (hasContentRoot()) return runOnIdle(block)
    val result = block()
    ShadowLooper.idleMainLooper()
    return result
}

/** Like [ComposeTestRule.waitForIdle], avoiding the 2-second empty-root stall before `setContent`. */
internal fun ComposeTestRule.idleMain() {
    if (hasContentRoot()) waitForIdle() else ShadowLooper.idleMainLooper()
}

/** Polls [ready] on Robolectric's main looper, avoiding the 2-second empty-root stall before `setContent`. */
internal fun ComposeTestRule.awaitMain(
    timeoutMs: Long = 5_000L,
    ready: () -> Boolean,
) {
    if (hasContentRoot()) {
        waitUntil(timeoutMs) {
            ShadowLooper.idleMainLooper()
            ready()
        }
        waitForIdle()
        return
    }
    val deadline = System.currentTimeMillis() + timeoutMs
    while (!ready()) {
        check(System.currentTimeMillis() < deadline) { "awaitMain timed out after ${timeoutMs}ms" }
        ShadowLooper.idleMainLooper()
        Thread.sleep(2)
    }
    ShadowLooper.idleMainLooper()
}
