package dev.margbug.mydouyin.tv.player

import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.os.Build
import androidx.annotation.OptIn
import androidx.media3.common.ForwardingPlayer
import androidx.media3.common.MediaMetadata
import androidx.media3.common.Player
import androidx.media3.common.util.BitmapLoader
import androidx.media3.common.util.UnstableApi
import com.google.common.util.concurrent.ListenableFuture
import com.google.common.util.concurrent.MoreExecutors
import dev.margbug.mydouyin.tv.MainActivity
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.PlaySession
import java.io.IOException
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.ThreadPoolExecutor
import java.util.concurrent.TimeUnit
import okhttp3.OkHttpClient
import okhttp3.Request

/**
 * Loads artwork for Media3 [androidx.media3.session.MediaSession] notifications, lock screen,
 * Bluetooth displays and Android TV system UI through [CoreClient.http], carrying the loopback
 * Bearer token and requesting JPEG/PNG/WebP so HEIC covers transcode cleanly on all API levels.
 */
@OptIn(UnstableApi::class)
internal class CoreBitmapLoader(
    private val clientProvider: () -> CoreClient?,
) : BitmapLoader {
    private val cacheLock = Any()
    private var cachedUri: Uri? = null
    private var cachedBitmap: Bitmap? = null

    override fun supportsMimeType(mimeType: String): Boolean =
        mimeType.startsWith("image/", ignoreCase = true)

    override fun decodeBitmap(data: ByteArray): ListenableFuture<Bitmap> = executor.submit<Bitmap> {
        decodeDownsampled(data) ?: throw IOException("Unable to decode artwork bitmap")
    }

    override fun loadBitmap(uri: Uri): ListenableFuture<Bitmap> = executor.submit<Bitmap> {
        synchronized(cacheLock) {
            val cached = cachedBitmap
            if (cachedUri == uri && cached != null && !cached.isRecycled) return@submit cached
        }
        val scheme = uri.scheme?.lowercase().orEmpty()
        if (scheme != "http" && scheme != "https") {
            throw IOException("Unsupported artwork URI scheme: $scheme")
        }
        val http = clientProvider()?.http ?: fallbackHttp
        val req = Request.Builder()
            .url(uri.toString())
            .header("Accept", "image/jpeg, image/png, image/webp")
            .build()
        val bytes = http.newCall(req).execute().use { resp ->
            if (!resp.isSuccessful) throw IOException("Artwork HTTP ${resp.code}")
            val body = resp.body ?: throw IOException("Empty artwork body")
            val contentLength = body.contentLength()
            if (contentLength > MAX_ARTWORK_BYTES) throw IOException("Artwork too large")
            body.byteStream().use { input ->
                val out = java.io.ByteArrayOutputStream()
                val buf = ByteArray(16 * 1024)
                var total = 0L
                while (true) {
                    val n = input.read(buf)
                    if (n < 0) break
                    total += n
                    if (total > MAX_ARTWORK_BYTES) throw IOException("Artwork too large")
                    out.write(buf, 0, n)
                }
                out.toByteArray()
            }
        }
        val bmp = decodeDownsampled(bytes) ?: throw IOException("Unable to decode artwork")
        synchronized(cacheLock) {
            cachedUri = uri
            cachedBitmap = bmp
        }
        bmp
    }

    private fun decodeDownsampled(data: ByteArray): Bitmap? {
        if (data.isEmpty()) return null
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(data, 0, data.size, bounds)
        val width = bounds.outWidth
        val height = bounds.outHeight
        var sample = 1
        if (width > 0 && height > 0) {
            while (width / sample > MAX_ARTWORK_EDGE || height / sample > MAX_ARTWORK_EDGE) {
                sample *= 2
            }
        }
        val opts = BitmapFactory.Options().apply { inSampleSize = sample }
        return BitmapFactory.decodeByteArray(data, 0, data.size, opts)
    }

    private companion object {
        const val MAX_ARTWORK_BYTES = 8L * 1024 * 1024
        const val MAX_ARTWORK_EDGE = 512

        val executor = MoreExecutors.listeningDecorator(
            ThreadPoolExecutor(0, 2, 30, TimeUnit.SECONDS, LinkedBlockingQueue()) { runnable ->
                Thread(runnable, "justream-media-art").apply { isDaemon = true }
            }.apply { allowCoreThreadTimeOut(true) },
        )

        val fallbackHttp: OkHttpClient by lazy {
            OkHttpClient.Builder()
                .connectTimeout(10, TimeUnit.SECONDS)
                .readTimeout(15, TimeUnit.SECONDS)
                .callTimeout(20, TimeUnit.SECONDS)
                .build()
        }
    }
}

/** Standard Media3 metadata for [s], shared by phone/tablet and Android TV MediaSession. */
internal fun playSessionMediaMetadata(
    core: CoreClient?,
    s: PlaySession,
    origin: MediaCard? = null,
): MediaMetadata {
    val episode = s.episodes.indexOfFirst { it.index == s.currentEpisodeIndex }
    val epTitle = s.episodes.getOrNull(episode)?.title.orEmpty()
    val seriesTitle = s.title.ifBlank { origin?.title.orEmpty() }
    val title = when {
        s.subtitle.isNotBlank() && seriesTitle.isNotBlank() && s.subtitle != seriesTitle -> "$seriesTitle · ${s.subtitle}"
        seriesTitle.isNotBlank() && s.episodes.size > 1 && epTitle.isNotBlank() && !seriesTitle.endsWith(epTitle) ->
            "$seriesTitle · $epTitle"
        seriesTitle.isNotBlank() -> seriesTitle
        epTitle.isNotBlank() -> epTitle
        else -> "正在播放"
    }
    val artist = s.author.ifBlank { s.subtitle }.ifBlank { origin?.author.orEmpty() }
    val rawCover = s.cover.ifBlank { origin?.cover.orEmpty() }
    val coverUrl = if (rawCover.isNotBlank()) core?.imageUrl(rawCover, s.source) ?: rawCover else ""
    return MediaMetadata.Builder()
        .setTitle(title)
        .setDisplayTitle(title)
        .apply {
            if (artist.isNotBlank()) setArtist(artist)
            if (seriesTitle.isNotBlank()) setAlbumTitle(seriesTitle)
            if (!s.isLive && s.durationSec > 0) setDurationMs(s.durationSec * 1000L)
            if (!s.isLive && episode >= 0 && s.episodes.size > 1) {
                setTrackNumber(episode + 1)
                setTotalTrackCount(s.episodes.size)
            }
            if (coverUrl.isNotBlank()) setArtworkUri(Uri.parse(coverUrl))
        }
        .setIsPlayable(true)
        .setMediaType(if (s.isLive) MediaMetadata.MEDIA_TYPE_TV_SHOW else MediaMetadata.MEDIA_TYPE_VIDEO)
        .build()
}

internal fun openAppContentIntent(context: Context, requestCode: Int = 1): PendingIntent {
    val intent = Intent(context, MainActivity::class.java).apply {
        flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
    }
    val immutableFlag = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.M) PendingIntent.FLAG_IMMUTABLE else 0
    return PendingIntent.getActivity(context, requestCode, intent, PendingIntent.FLAG_UPDATE_CURRENT or immutableFlag)
}

/**
 * A player as the MediaSession sees it: next/previous step through a list of tracks or episodes
 * ([canStep] / [step]), seek back/forward are the wrapped player's increments, and [metadata],
 * when given, names what plays (a stream whose own media item carries none).
 */
@OptIn(UnstableApi::class)
internal open class StepSessionPlayer(
    player: Player,
    private val canStep: (Int) -> Boolean,
    private val step: (Int) -> Unit,
    private val metadata: (() -> MediaMetadata)? = null,
) : ForwardingPlayer(player) {
    override fun getAvailableCommands(): Player.Commands = super.getAvailableCommands().buildUpon()
        .add(Player.COMMAND_SEEK_TO_NEXT)
        .add(Player.COMMAND_SEEK_TO_NEXT_MEDIA_ITEM)
        .add(Player.COMMAND_SEEK_TO_PREVIOUS)
        .add(Player.COMMAND_SEEK_TO_PREVIOUS_MEDIA_ITEM)
        .add(Player.COMMAND_SEEK_BACK)
        .add(Player.COMMAND_SEEK_FORWARD)
        .build()

    override fun isCommandAvailable(command: Int): Boolean = availableCommands.contains(command)
    override fun hasNextMediaItem(): Boolean = canStep(1)
    override fun hasPreviousMediaItem(): Boolean = canStep(-1)
    override fun seekToNext() { if (canStep(1)) step(1) }
    override fun seekToNextMediaItem() { if (canStep(1)) step(1) }
    override fun seekToPrevious() { if (canStep(-1)) step(-1) else seekTo(0) }
    override fun seekToPreviousMediaItem() { if (canStep(-1)) step(-1) }
    override fun getMediaMetadata(): MediaMetadata = metadata?.invoke() ?: super.getMediaMetadata()
}
