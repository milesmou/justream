package dev.margbug.mydouyin.tv.state

import android.app.Application
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.ToastLevel
import dev.margbug.mydouyin.tv.core.runningAbi
import dev.margbug.mydouyin.tv.ui.ApkInstall
import dev.margbug.mydouyin.tv.ui.ApkInstallEvent
import dev.margbug.mydouyin.tv.ui.ApkInstallResult
import dev.margbug.mydouyin.tv.ui.UpdateUi
import dev.margbug.mydouyin.tv.ui.applyInstallEvent
import dev.margbug.mydouyin.tv.ui.checked
import dev.margbug.mydouyin.tv.ui.downloadStep
import dev.margbug.mydouyin.tv.ui.errorOf
import dev.margbug.mydouyin.tv.ui.installFailed
import dev.margbug.mydouyin.tv.ui.release
import java.io.File
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** Owns app update checks, APK download progress, and install-session state. */
internal class UpdateStore(
    private val app: Application,
    private val scope: CoroutineScope,
    private val clientProvider: () -> CoreClient?,
    private val showToast: (String, ToastLevel) -> Unit,
    private val recordDiagnostic: (String) -> Unit,
    private val nowMs: () -> Long = System::currentTimeMillis,
) {
    var state by mutableStateOf<UpdateUi>(UpdateUi.Idle)
        private set
    private var job: Job? = null
    private var checkedAtMs: Long = 0L

    fun observeInstallEvents() {
        scope.launch { ApkInstall.events.collect(::onInstallEvent) }
    }

    fun checkIfStale() {
        val readyInstalling = (state as? UpdateUi.Ready)?.installing == true
        val stale = checkedAtMs > 0L && nowMs() - checkedAtMs >= UPDATE_STALE_MS
        if (state == UpdateUi.Idle || (stale && state !is UpdateUi.Checking && state !is UpdateUi.Downloading && !readyInstalling)) {
            checkUpdate()
        }
    }

    fun checkUpdate() {
        val c = clientProvider() ?: return
        if (state is UpdateUi.Checking || state is UpdateUi.Downloading || (state as? UpdateUi.Ready)?.installing == true) return
        state = UpdateUi.Checking
        job?.cancel()
        job = scope.launch {
            val res = runCatching { c.checkUpdate(listOfNotNull(runningAbi(app))) }
                .onFailure { if (it is CancellationException) throw it }
            ensureActive()
            if (res.isSuccess) checkedAtMs = nowMs()
            state = res.fold(::checked) { UpdateUi.Failed("检查失败：" + errorOf(it).message) }
        }
    }

    /** Re-checks for the newest release before downloading so updates jump straight to latest. */
    fun downloadUpdate() {
        val c = clientProvider() ?: return
        val prev = state.release ?: return
        if (state is UpdateUi.Downloading) return
        state = UpdateUi.Downloading(prev, 0, 0)
        job?.cancel()
        job = scope.launch {
            val latest = runCatching { c.checkUpdate(listOfNotNull(runningAbi(app))) }
                .onFailure { if (it is CancellationException) throw it }
                .getOrNull()
            ensureActive()
            val u = if (latest == null) {
                prev
            } else {
                checkedAtMs = nowMs()
                val refreshed = checked(latest)
                if (refreshed !is UpdateUi.Found) {
                    state = refreshed
                    return@launch
                }
                refreshed.update
            }
            state = UpdateUi.Downloading(u, 0, 0)
            var d = runCatching { c.startUpdateDownload(u.asset) }
                .getOrElse {
                    if (it is CancellationException) throw it
                    ensureActive()
                    state = UpdateUi.Failed("下载失败：" + errorOf(it).message, u)
                    return@launch
                }
            while (true) {
                ensureActive()
                state = downloadStep(u, d)
                if (d.state != "downloading") break
                delay(500)
                d = runCatching { c.updateDownload() }
                    .getOrElse {
                        if (it is CancellationException) throw it
                        ensureActive()
                        state = UpdateUi.Failed("下载失败：" + errorOf(it).message, u)
                        return@launch
                    }
            }
            ensureActive()
            installUpdate()
        }
    }

    fun cancelUpdate() {
        val c = clientProvider() ?: return
        val u = state.release ?: return
        job?.cancel()
        state = UpdateUi.Found(u)
        scope.launch { runCatching { c.cancelUpdateDownload() } }
    }

    /** Opens the system installer on the checked APK, or asks for the permission Android 8 wants first. */
    fun installUpdate(force: Boolean = false) {
        val r = state as? UpdateUi.Ready ?: return
        if (r.installing) return
        val allowed = ApkInstall.allowed(app)
        if (!force && !allowed && !r.permissionAttempted) {
            state = r.copy(needsPermission = true, installing = false)
            return
        }
        state = r.copy(needsPermission = !allowed, installing = true)
        job?.cancel()
        job = scope.launch {
            val result = runCatching { withContext(Dispatchers.IO) { ApkInstall.start(app, File(r.path)) } }
                .getOrElse { t ->
                    if (t is CancellationException) throw t
                    ApkInstallResult.Failed(t.message ?: "启动安装失败")
                }
            val cur = state as? UpdateUi.Ready ?: return@launch
            state = when (result) {
                ApkInstallResult.SessionCommitted -> cur
                ApkInstallResult.StartedFallback -> cur.copy(installing = false)
                is ApkInstallResult.Failed -> installFailed(cur.update, result.message).also(::recordInstallFailure)
            }
        }
    }

    internal fun onInstallEvent(event: ApkInstallEvent) {
        val (next, notice) = applyInstallEvent(state, event)
        if (next is UpdateUi.Failed && next !== state) recordInstallFailure(next)
        state = next
        if (notice != null) showToast(notice, ToastLevel.INFO)
    }

    private fun recordInstallFailure(failed: UpdateUi.Failed) =
        recordDiagnostic("update_install ${failed.message}")

    fun allowInstalls() {
        val ready = state as? UpdateUi.Ready
        if (ApkInstall.openPermissionSettings(app)) {
            if (ready != null) state = ready.copy(permissionAttempted = true)
            return
        }
        if (ready != null) {
            state = ready.copy(permissionAttempted = true)
            showToast("打不开系统权限页，正在尝试直接调用安装器…", ToastLevel.INFO)
            installUpdate(force = true)
        } else {
            showToast("请在系统设置 › 安全里允许 聚合视频 安装未知应用", ToastLevel.INFO)
        }
    }

    fun onResumed() {
        (state as? UpdateUi.Ready)?.let { r ->
            when {
                r.needsPermission && ApkInstall.allowed(app) -> installUpdate()
                r.installing && job?.isActive != true -> state = r.copy(installing = false)
            }
        }
    }

    companion object {
        private const val UPDATE_STALE_MS = 2 * 60 * 1000L
    }
}
