package dev.margbug.mydouyin.tv.core

import android.content.Context
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener

/**
 * Android capabilities the Go core asks for (contract §4.1 "Reverse Bridge"):
 * `local T3` requests arriving on `WS /api/v1/native/bridge`.
 */
class NativeReverseBridge(
    private val context: Context,
    private val client: CoreClient,
    private val scope: CoroutineScope,
) {
    @Volatile private var spider: SpiderConnection? = null

    @Synchronized fun setLocalT3(enabled: Boolean) {
        if (enabled && spider == null) spider = SpiderConnection(context.applicationContext)
        if (!enabled) {
            val old = spider
            spider = null
            old?.close()
        }
    }

    private var bridgeJob: Job? = null

    fun start() {
        bridgeJob?.cancel()
        bridgeJob = scope.launch { runBridge() }
    }

    fun stop() {
        setLocalT3(false)
        bridgeJob?.cancel()
        bridgeJob = null
    }

    private suspend fun runBridge() {
        var attempt = 0
        while (currentCoroutineContext().isActive) {
            val connScope = CoroutineScope(SupervisorJob(currentCoroutineContext()[Job]) + Dispatchers.IO)
            val closed = CompletableDeferred<Unit>()
            val socket = client.bridgeSocket(object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) { attempt = 0 }
                override fun onMessage(webSocket: WebSocket, text: String) {
                    connScope.launch { webSocket.send(handle(text)) }
                }
                override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                    webSocket.close(1000, null)
                    closed.complete(Unit)
                }
                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) { closed.complete(Unit) }
                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) { closed.complete(Unit) }
            })
            try {
                closed.await()
            } finally {
                connScope.cancel()
                socket.cancel()
            }
            delay((1000L shl attempt++.coerceAtMost(4)).coerceAtMost(15_000L))
        }
    }

    /** Answers one bridge frame; failures become the reply's `error`, never a dropped request. */
    internal suspend fun handle(frame: String): String {
        val request = runCatching { CoreJson.decodeFromString(BridgeRequest.serializer(), frame) }
            .getOrElse { return CoreJson.encodeToString(BridgeResponse.serializer(), BridgeResponse("", error = "bad request frame")) }
        val response = when (request.method) {
            "/health", "/spider/call", "/spider/cancel", "/spider/reset" -> {
                val runtime = spider
                if (runtime == null) BridgeResponse(request.id, error = "local T3 disabled")
                else try {
                    BridgeResponse(request.id, runtime.handle(request))
                } catch (e: CancellationException) {
                    throw e
                } catch (t: Throwable) {
                    BridgeResponse(request.id, error = "T3 service: ${t.javaClass.simpleName}")
                }
            }
            else -> BridgeResponse(request.id, error = "unsupported method: ${request.method}")
        }
        return CoreJson.encodeToString(BridgeResponse.serializer(), response)
    }
}
