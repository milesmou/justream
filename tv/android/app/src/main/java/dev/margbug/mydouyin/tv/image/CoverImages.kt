package dev.margbug.mydouyin.tv.image

import android.app.ActivityManager
import android.content.Context
import android.graphics.ImageDecoder
import android.os.Build
import android.util.Base64
import android.util.Log
import androidx.annotation.RequiresApi
import coil3.ImageLoader
import coil3.asImage
import coil3.decode.DecodeResult
import coil3.decode.Decoder
import coil3.decode.ImageSource
import coil3.disk.DiskCache
import coil3.fetch.SourceFetchResult
import coil3.memory.MemoryCache
import coil3.network.okhttp.OkHttpNetworkFetcherFactory
import coil3.request.Options
import coil3.request.crossfade
import coil3.size.pxOrElse
import dev.margbug.mydouyin.tv.core.CoreClient
import java.nio.ByteBuffer
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.concurrent.thread
import okio.BufferedSource
import okio.Path.Companion.toOkioPath

// 16×16 opaque black HEIC encoded with gen2brain/h265/heic.
internal const val PROBE_HEIC_BASE64 =
    "AAAAGGZ0eXBoZWljAAAAAG1pZjFoZWljAAABSm1ldGEAAAAAAAAAIWhkbHIAAAAAAAAAAHBpY3QAAAAAAAAAAAAAAAAAAAAA" +
        "DnBpdG0AAAAAAAEAAAAoaWluZgAAAAAAAQAAABppbmZlAgAAAAABAABodmMxaW1hZ2UAAAAAHmlsb2MAAAAARAAAAQABAAAA" +
        "AQAAAWoAAAAPAAAAyWlwcnAAAACqaXBjbwAAABRpc3BlAAAAAAAAABAAAAAQAAAAEHBpeGkAAAAAAwgICAAAAGtodmNDAQFg" +
        "AAAAsAAAAAAAHvAA/P34+AAADwOgAAEAF0ABDAH//wFgAAADALAAAAMAAAMAHqwJoQABAB9CAQEBYAAAAwCwAAADAAADAB6g" +
        "iEWWtOSwibgIaDAEogABAAdEAcBxgZkgAAAAE2NvbHJuY2x4AAEADQAGgAAAABdpcG1hAAAAAAAAAAEAAQSBgoMEAAAAF21k" +
        "YXQAAAALKAGsXudNv+bwzXA="

internal fun buildAcceptHeader(sdkInt: Int, heifEnabled: Boolean): String = buildString {
    if (sdkInt >= 31) append("image/avif,")
    if (sdkInt >= 28 && heifEnabled) append("image/heic,image/heif,")
    append("image/webp,image/jpeg,image/png;q=0.9")
}

object CoverImages {
    internal val heifSupported by lazy { AtomicBoolean(probePlatformHeif()) }

    private fun probePlatformHeif(): Boolean {
        if (Build.VERSION.SDK_INT < 28) return false
        val supported = runCatching {
            val bytes = Base64.decode(PROBE_HEIC_BASE64, Base64.DEFAULT)
            val bitmap = ImageDecoder.decodeBitmap(ImageDecoder.createSource(ByteBuffer.wrap(bytes))) { decoder, _, _ ->
                decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                decoder.isMutableRequired = false
            }
            bitmap.width > 0 && bitmap.height > 0
        }.getOrDefault(false)
        if (!supported) Log.i("CoverImages", "Platform HEIF ImageDecoder unavailable, requesting JPEG from core")
        return supported
    }

    internal fun disableHeif(reason: Throwable? = null) {
        if (heifSupported.getAndSet(false)) {
            Log.w("CoverImages", "HEIF cover decode failed, requesting JPEG from core", reason)
        }
    }

    private fun acceptHeader() = buildAcceptHeader(Build.VERSION.SDK_INT, heifSupported.get())

    /**
     * Coil loader for posters and covers. Requests go through [CoreClient.http], so `/api/v1/image`
     * calls carry the Bearer token. Each request advertises the current HEIF capability.
     */
    fun loader(context: Context, client: CoreClient): ImageLoader {
        val oldDir = context.cacheDir.resolve("covers")
        thread(name = "cover-cache-cleanup", priority = Thread.MIN_PRIORITY) {
            runCatching { oldDir.deleteRecursively() }
        }
        val http = client.http.newBuilder()
            .addInterceptor { chain ->
                val req = chain.request()
                if (client.isCoreUrl(req.url)) {
                    chain.proceed(req.newBuilder().header("Accept", acceptHeader()).build())
                } else {
                    chain.proceed(req)
                }
            }
            .build()
        return ImageLoader.Builder(context)
            .components {
                if (Build.VERSION.SDK_INT >= 28) add(HeifDecoder.Factory())
                add(OkHttpNetworkFetcherFactory(callFactory = { http }))
            }
            .memoryCache {
                MemoryCache.Builder()
                    .maxSizeBytes(memoryCacheBytes(context))
                    .build()
            }
            .diskCache {
                DiskCache.Builder()
                    .directory(context.cacheDir.resolve("covers-v2").toOkioPath())
                    .maxSizeBytes(192L * 1024 * 1024)
                    .build()
            }
            .crossfade(true)
            .build()
    }

    /**
     * Bounds Coil's bitmap cache against the standard per-app `memoryClass` instead of
     * `largeMemoryClass`: `android:largeHeap="true"` keeps headroom for 4K manifests without
     * letting `maxSizePercent` inflate cached posters to 60–80 MiB on 2 GB TV boxes.
     */
    private fun memoryCacheBytes(context: Context): Long {
        val am = context.getSystemService(Context.ACTIVITY_SERVICE) as? ActivityManager
        val memoryClassMb = am?.memoryClass ?: 128
        val lowRam = am?.isLowRamDevice ?: false
        return coverMemoryCacheMaxBytes(memoryClassMb, lowRam)
    }

    internal fun coverMemoryCacheMaxBytes(memoryClassMb: Int, lowRam: Boolean): Long {
        val raw = (memoryClassMb.coerceAtLeast(0).toLong() * 1024L * 1024L * 15L) / 100L
        val minBytes = (if (lowRam) 8L else 12L) * 1024L * 1024L
        val maxBytes = (if (lowRam) 16L else 24L) * 1024L * 1024L
        return raw.coerceIn(minBytes, maxBytes)
    }
}

/** Coil's own StaticImageDecoder only starts at API 29. */
@RequiresApi(28)
class HeifDecoder(private val source: ImageSource, private val options: Options) : Decoder {
    override suspend fun decode(): DecodeResult {
        val bytes = source.source().use { it.readByteArray() }
        try {
            return decodeBitmap(bytes, ImageDecoder.ALLOCATOR_DEFAULT)
        } catch (_: Exception) {
            // Some TV firmwares can only allocate a software bitmap for this cover.
        }
        try {
            return decodeBitmap(bytes, ImageDecoder.ALLOCATOR_SOFTWARE)
        } catch (e: Exception) {
            CoverImages.disableHeif(e)
            throw e
        }
    }

    private fun decodeBitmap(bytes: ByteArray, allocator: Int): DecodeResult {
        var sampled = false
        val bitmap = ImageDecoder.decodeBitmap(ImageDecoder.createSource(ByteBuffer.wrap(bytes))) { decoder, info, _ ->
            decoder.allocator = allocator
            val w = info.size.width
            val h = info.size.height
            val tw = options.size.width.pxOrElse { w }
            val th = options.size.height.pxOrElse { h }
            val scale = minOf(tw.toFloat() / w, th.toFloat() / h)
            if (scale < 1f) {
                sampled = true
                decoder.setTargetSize((w * scale).toInt().coerceAtLeast(1), (h * scale).toInt().coerceAtLeast(1))
            }
            decoder.isMutableRequired = false
        }
        return DecodeResult(image = bitmap.asImage(), isSampled = sampled)
    }

    class Factory : Decoder.Factory {
        override fun create(result: SourceFetchResult, options: Options, imageLoader: ImageLoader): Decoder? =
            if (isHeif(result.source.source())) HeifDecoder(result.source, options) else null
    }

    companion object {
        private val BRANDS = setOf("heic", "heix", "hevc", "hevx", "heim", "heis", "mif1", "msf1")

        /** ISO-BMFF `ftyp` box with a HEIF major brand, read without consuming [source]. */
        fun isHeif(source: BufferedSource): Boolean {
            val peek = source.peek()
            if (!peek.request(12)) return false
            val header = peek.readByteArray(12)
            if (String(header, 4, 4, Charsets.US_ASCII) != "ftyp") return false
            return String(header, 8, 4, Charsets.US_ASCII) in BRANDS
        }
    }
}
