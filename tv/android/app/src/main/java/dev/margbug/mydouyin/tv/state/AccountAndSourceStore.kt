package dev.margbug.mydouyin.tv.state

import android.os.SystemClock
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.margbug.mydouyin.tv.core.AddSourceRequest
import dev.margbug.mydouyin.tv.core.AuthStatus
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.ToastLevel
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.core.TvboxSources
import dev.margbug.mydouyin.tv.remote.ModalKind
import dev.margbug.mydouyin.tv.remote.RemoteState
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.BUILTIN_CINEFLOW_NAME
import dev.margbug.mydouyin.tv.ui.BUILTIN_CINEFLOW_URL
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.LoginUi
import dev.margbug.mydouyin.tv.ui.errorOf
import dev.margbug.mydouyin.tv.ui.modeSupportsQrLogin
import dev.margbug.mydouyin.tv.ui.valueOrNull
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** Owns core settings persistence, platform auth/QR login flows, and MyTV subscription sources. */
internal class AccountAndSourceStore(
    private val scope: CoroutineScope,
    private val clientProvider: () -> CoreClient?,
    private val showsTv: () -> Boolean,
    private val remoteState: () -> RemoteState,
    private val modeInfoOf: (Mode) -> ModeInfo,
    private val dispatchIntent: (UiIntent) -> Unit,
    private val onSettingsApplied: (prev: TvSettings, saved: TvSettings) -> Unit,
    private val onSyncSeamlessAutoAdvance: () -> Unit,
    private val onReloadModes: suspend () -> Unit,
    private val onInvalidateMode: (Mode) -> Unit,
    private val onReloadChannels: (Mode) -> Unit,
    private val showToast: (String, ToastLevel) -> Unit,
    private val showError: (Throwable) -> Unit,
    private val uptimeMs: () -> Long = SystemClock::uptimeMillis,
) {
    var settings by mutableStateOf(TvSettings())
        private set
    var auth by mutableStateOf(AuthStatus())
        private set
    var login by mutableStateOf<LoginUi?>(null)
        private set
    var accountMode by mutableStateOf(Mode.BILI)
        private set
    var sources by mutableStateOf<Load<TvboxSources>>(Load.Loading)
        private set

    private var loginJob: Job? = null

    fun setLoadedSettings(loaded: TvSettings) {
        settings = loaded
    }

    fun updateSettings(transform: (TvSettings) -> TvSettings) = saveSettings(transform) {}

    /** [then] runs once the core has the new settings. */
    fun saveSettings(transform: (TvSettings) -> TvSettings, then: () -> Unit) {
        val c = clientProvider() ?: return
        val prev = settings
        val next = transform(prev)
        settings = next
        onSyncSeamlessAutoAdvance()
        scope.launch {
            runCatching { c.saveSettings(next) }
                .onSuccess { saved ->
                    settings = saved
                    onSettingsApplied(prev, saved)
                    then()
                }
                .onFailure {
                    if (settings == next) settings = prev
                    showError(it)
                }
        }
    }

    suspend fun refreshAuth() {
        val c = clientProvider() ?: return
        runCatching { c.authStatus() }.onSuccess { auth = it }
    }

    fun isSignedIn(m: Mode): Boolean = auth.modes[m.id]?.signedIn ?: modeInfoOf(m).signedIn

    fun accountName(m: Mode): String = auth.modes[m.id]?.account.orEmpty()

    fun startLogin(m: Mode) {
        if (m !in Mode.available) return
        val c = clientProvider() ?: return
        if (!modeSupportsQrLogin(m)) {
            closeLogin()
            if (!showsTv()) {
                openAccount(m)
            } else {
                showToast("${modeInfoOf(m).label}暂不支持电视扫码登录", ToastLevel.INFO)
            }
            return
        }

        closeLogin()
        login = LoginUi(m)
        dispatchIntent(UiIntent.OpenModal(ModalKind.LOGIN))
        loginJob = scope.launch {
            val start = runCatching { c.qrStart(m) }.getOrElse {
                if (it is CancellationException) throw it
                login = login?.copy(start = Load.Failed(errorOf(it)))
                return@launch
            }
            var code = start
            val hasCode = code.qrUrl.isNotEmpty() || code.verificationUrl.isNotEmpty()
            login = login?.copy(
                start = Load.Ready(code),
                message = if (hasCode) "等待扫码…" else "正在获取二维码…",
            )
            val deadline = uptimeMs() + start.expiresInSec * 1000L
            var interval = start.pollIntervalSec.coerceAtLeast(2) * 1_000L
            var consecutiveErrors = 0
            while (uptimeMs() < deadline) {
                delay(interval)
                if (uptimeMs() >= deadline) break
                val poll = runCatching { c.qrPoll(m, start.sessionId) }.getOrElse {
                    if (it is CancellationException) throw it
                    consecutiveErrors++
                    val errMsg = errorOf(it).message
                    if (consecutiveErrors >= 3) {
                        login = login?.copy(message = "二维码获取失败：$errMsg", retry = true)
                        return@launch
                    }
                    login = login?.copy(message = "获取二维码重试中（$consecutiveErrors/3）：$errMsg")
                    continue
                }
                consecutiveErrors = 0
                if (poll.slowDown) interval += 5_000
                if (poll.qrUrl.isNotEmpty()) code = code.copy(qrUrl = poll.qrUrl)
                val readyCode = code.qrUrl.isNotEmpty() || code.verificationUrl.isNotEmpty()
                val label = poll.message.ifEmpty {
                    if (!readyCode && poll.status == "waiting") "正在获取二维码…" else pollLabel(poll.status)
                }
                login = login?.copy(start = Load.Ready(code), message = label, retry = poll.dead)
                if (poll.done) {
                    showToast("${modeInfoOf(m).label} 登录成功 ${poll.account}", ToastLevel.INFO)
                    refreshAuth()
                    onReloadModes()
                    onInvalidateMode(m)
                    closeLogin()
                    return@launch
                }
                if (poll.dead) return@launch
            }
            login = login?.copy(message = "二维码已过期", retry = true)
        }
    }

    private fun pollLabel(status: String) = when (status) {
        "scanned" -> "已扫码，请在手机上确认"
        "waiting" -> "等待扫码…"
        else -> status
    }

    fun closeLogin() {
        loginJob?.cancel()
        login = null
        if ((remoteState() as? RemoteState.Modal)?.kind == ModalKind.LOGIN) dispatchIntent(UiIntent.CloseModal)
    }

    fun openAccount(m: Mode) {
        if (m !in Mode.available) return
        accountMode = m
        dispatchIntent(UiIntent.OpenModal(ModalKind.LOGOUT))
    }

    fun logout(m: Mode) {
        val c = clientProvider() ?: return
        scope.launch {
            runCatching { c.logout(m) }.onSuccess {
                if ((remoteState() as? RemoteState.Modal)?.kind == ModalKind.LOGOUT) dispatchIntent(UiIntent.CloseModal)
                showToast("已退出 ${m.fallbackLabel}", ToastLevel.INFO)
                refreshAuth()
                onReloadModes()
                onInvalidateMode(m)
            }.onFailure(showError)
        }
    }

    fun refreshSources() {
        val c = clientProvider() ?: return
        scope.launch { sources = runCatching { c.tvboxSources() }.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) }) }
    }

    fun addSource(
        kind: String,
        name: String,
        url: String,
        userAgent: String = "",
        onError: (String) -> Unit = ::showErrorMessage,
        onDone: () -> Unit = {},
    ) {
        val c = clientProvider() ?: return
        val cleanUrl = url.trim()
        if (cleanUrl.isEmpty()) {
            onError("请填写片源地址")
            return
        }
        scope.launch {
            runCatching {
                c.addSource(
                    AddSourceRequest(
                        kind = kind,
                        name = name.trim(),
                        url = cleanUrl,
                        userAgent = userAgent.trim(),
                    ),
                )
            }.onSuccess { res ->
                showToast("已添加 ${res.name.ifEmpty { cleanUrl }}", ToastLevel.INFO)
                refreshSources()
                onInvalidateMode(Mode.TVBOX)
                if (kind == "sub") onReloadChannels(Mode.TVBOX)
                onDone()
            }.onFailure { err ->
                val detail = errorOf(err)
                onError(detail.message)
                showToast(detail.message, ToastLevel.ERROR)
            }
        }
    }

    private fun showErrorMessage(message: String) {
        if (message.isNotEmpty()) showToast(message, ToastLevel.ERROR)
    }

    fun activateSource(id: String) {
        val c = clientProvider() ?: return
        scope.launch {
            runCatching { c.activateSource(id) }.onSuccess {
                showToast("已切换片源", ToastLevel.INFO)
                refreshSources()
                onInvalidateMode(Mode.TVBOX)
                onReloadChannels(Mode.TVBOX)
            }.onFailure(showError)
        }
    }

    fun addBuiltinCineFlowSource() {
        val c = clientProvider() ?: return
        val existing = sources.valueOrNull?.subscriptions?.firstOrNull {
            it.url.equals(BUILTIN_CINEFLOW_URL, ignoreCase = true)
        }
        if (existing != null) {
            activateSource(existing.id)
            return
        }
        scope.launch {
            runCatching { c.addSource(AddSourceRequest(kind = "sub", name = BUILTIN_CINEFLOW_NAME, url = BUILTIN_CINEFLOW_URL)) }.onSuccess {
                showToast("已添加并启用 CineFlow 内置源", ToastLevel.INFO)
                refreshSources()
                onInvalidateMode(Mode.TVBOX)
                onReloadChannels(Mode.TVBOX)
            }.onFailure(showError)
        }
    }

    fun deleteSource(id: String, kind: String) {
        val c = clientProvider() ?: return
        scope.launch {
            runCatching { c.deleteSource(id, kind) }.onSuccess {
                showToast("已删除", ToastLevel.INFO)
                refreshSources()
            }.onFailure(showError)
        }
    }
}
