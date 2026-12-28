package dev.margbug.mydouyin.tv.player

import android.content.Intent
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.commentTargetId

private val BVID = Regex("BV[0-9A-Za-z]{10}")
private val DIGITS = Regex("\\d+")

/** The public web page of a video or live room (#742), or null where the platform has no stable link for it. */
internal fun shareUrl(source: Mode, id: String): String? {
    val live = id.removePrefix("live:").takeIf { id.startsWith("live:") }
    return when (source) {
        Mode.BILI -> when {
            live != null -> live.takeIf { DIGITS.matches(it) }?.let { "https://live.bilibili.com/$it" }
            id.startsWith("ss") || id.startsWith("ep") -> id.takeIf { DIGITS.matches(it.drop(2)) }?.let { "https://www.bilibili.com/bangumi/play/$it" }
            else -> BVID.find(id)?.value?.let { "https://www.bilibili.com/video/$it" }
        }
        else -> null
    }
}

/** The playing item's link: the episode on screen (a Bili 合集 video) before the series. */
internal fun sessionShareUrl(s: PlaySession): String? = shareUrl(s.source, commentTargetId(s)) ?: shareUrl(s.source, s.id)

/** The system share sheet with the title and link as plain text. */
internal fun shareIntent(title: String, url: String): Intent {
    val send = Intent(Intent.ACTION_SEND)
        .setType("text/plain")
        .putExtra(Intent.EXTRA_SUBJECT, title)
        .putExtra(Intent.EXTRA_TEXT, listOf(title.trim(), url).filter { it.isNotEmpty() }.joinToString("\n"))
    return Intent.createChooser(send, "分享到").addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
}
