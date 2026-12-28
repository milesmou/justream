package dev.margbug.mydouyin.tv.player

import dev.margbug.mydouyin.tv.core.Episode
import dev.margbug.mydouyin.tv.core.InteractAction
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.SubtitleTrack
import dev.margbug.mydouyin.tv.core.VideoScaleMode
import dev.margbug.mydouyin.tv.image.downloadCover
import dev.margbug.mydouyin.tv.remote.UiIntent
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.ShortDrawerTab
import dev.margbug.mydouyin.tv.ui.SleepTimerPreset

/**
 * Shared playback command facade used by both TV (`PlayerScreens`) and touch (`PhoneLongPlayerScreen`,
 * `PhoneShortFeedScreen`) shells so playback mutations live in one place instead of repeating direct
 * `AppViewModel` / `PlaybackController` calls across screens.
 */
interface PlayerActions {
    fun togglePlayPause()
    fun seekTo(positionMs: Long)
    fun seekBy(deltaSec: Int)
    fun selectQuality(id: String)
    fun selectAudioQuality(id: String)
    fun selectAudioTrack(id: String)
    fun selectRoute(id: String)
    fun playEpisode(index: Int)
    fun playRouteEpisode(routeId: String, episode: Episode)
    fun playNextEpisode(): Boolean
    fun setSpeed(speed: Float)
    fun setShortVideoScale(mode: VideoScaleMode, warnLandscapeClip: Boolean = false)
    fun toggleDanmaku()
    fun setDanmakuEnabled(enabled: Boolean)
    fun setDanmakuDensity(density: Float)
    fun setDanmakuArea(area: Float)
    fun setDanmakuFontScale(scale: Float)
    fun setDanmakuOpacity(opacity: Float)
    fun setDanmakuLines(lines: Int)
    fun selectSubtitle(track: SubtitleTrack?)
    fun selectEmbeddedSubtitle(track: EmbeddedSubtitle)
    fun setBilingualSubtitles(enabled: Boolean)
    fun toggleBilingualSubtitles()
    fun setSkipIntroOutro(enabled: Boolean)
    fun toggleSkipIntroOutro()
    fun setSkipRule(introSec: Int, outroSec: Int)
    fun setAutoplayNext(enabled: Boolean)
    fun setBackgroundVideoAudio(enabled: Boolean)
    fun selectSleepTimer(preset: SleepTimerPreset)
    fun openSleepTimer()
    fun interact(action: InteractAction)
    fun reconnectLive()
    fun retryVod()
    fun playLiveChannel(index: Int)
    fun downloadCover(session: PlaySession)
    fun shareCurrentVideo()
    fun openDetail()
    fun openCreator()
    fun openShortDrawer(tab: ShortDrawerTab)
    fun openPlaybackOptions()
    fun closePickedOverlay()
}

internal class DefaultPlayerActions(private val vm: AppViewModel) : PlayerActions {
    override fun togglePlayPause() = vm.playback.togglePlayPause()

    override fun seekTo(positionMs: Long) = vm.playback.seekTo(positionMs)

    override fun seekBy(deltaSec: Int) = vm.playback.seekBy(deltaSec)

    override fun selectQuality(id: String) = vm.switchQuality(id)

    override fun selectAudioQuality(id: String) = vm.switchAudioQuality(id)

    override fun selectAudioTrack(id: String) = vm.switchAudioTrack(id)

    override fun selectRoute(id: String) = vm.switchRoute(id)

    override fun playEpisode(index: Int) = vm.playEpisode(index)

    override fun playRouteEpisode(routeId: String, episode: Episode) = vm.playRouteEpisode(routeId, episode)

    override fun playNextEpisode(): Boolean {
        val s = vm.playback.session ?: return false
        val pos = s.episodes.indexOfFirst { it.index == s.currentEpisodeIndex }
        val next = s.episodes.getOrNull(pos + 1)
        if (next == null) {
            vm.showToast("已是最后一集")
            return false
        }
        vm.playEpisode(next.index)
        vm.showToast("已切换至 ${next.title.ifBlank { "第${pos + 2}集" }}")
        return true
    }

    override fun setSpeed(speed: Float) = vm.playback.setPlaybackSpeed(speed)

    override fun setShortVideoScale(mode: VideoScaleMode, warnLandscapeClip: Boolean) {
        vm.updateSettings { it.copy(shortVideoScale = mode) }
        if (warnLandscapeClip && mode.forVideo(vm.playback.isLandscapeVideo) != mode) {
            vm.showToast("铺满裁剪只用于竖屏视频，横屏视频仍完整显示")
        }
    }

    override fun toggleDanmaku() = setDanmakuEnabled(!vm.settings.danmakuEnabled)

    override fun setDanmakuEnabled(enabled: Boolean) {
        vm.updateSettings { it.copy(danmakuEnabled = enabled) }
    }

    override fun setDanmakuDensity(density: Float) {
        vm.updateSettings { it.copy(danmakuDensity = density) }
        vm.playback.danmaku.density = density
    }

    override fun setDanmakuArea(area: Float) {
        vm.updateSettings { it.copy(danmakuArea = area) }
    }

    override fun setDanmakuFontScale(scale: Float) {
        vm.updateSettings { it.copy(danmakuFontScale = scale) }
    }

    override fun setDanmakuOpacity(opacity: Float) {
        vm.updateSettings { it.copy(danmakuOpacity = opacity) }
    }

    override fun setDanmakuLines(lines: Int) {
        vm.updateSettings { it.copy(danmakuLines = lines) }
    }

    override fun selectSubtitle(track: SubtitleTrack?) = vm.chooseSubtitle(track)

    override fun selectEmbeddedSubtitle(track: EmbeddedSubtitle) = vm.chooseSubtitle(track)

    override fun setBilingualSubtitles(enabled: Boolean) {
        vm.updateSettings { it.copy(subtitlesBilingual = enabled) }
    }

    override fun toggleBilingualSubtitles() = setBilingualSubtitles(!vm.settings.subtitlesBilingual)

    override fun setSkipIntroOutro(enabled: Boolean) {
        vm.updateSettings { it.copy(skipIntroOutro = enabled) }
    }

    override fun toggleSkipIntroOutro() = setSkipIntroOutro(!vm.settings.skipIntroOutro)

    override fun setSkipRule(introSec: Int, outroSec: Int) = vm.setSkip(introSec, outroSec)

    override fun setAutoplayNext(enabled: Boolean) {
        vm.updateSettings { it.copy(autoplayNext = enabled) }
    }

    override fun setBackgroundVideoAudio(enabled: Boolean) {
        vm.playback.backgroundVideoAudio = enabled
        vm.showToast(if (enabled) "已开启后台听视频（锁屏/切后台继续播放声音）" else "已关闭后台听视频")
    }

    override fun selectSleepTimer(preset: SleepTimerPreset) = vm.selectSleepTimer(preset)

    override fun openSleepTimer() = vm.openSleepTimerModal()

    override fun interact(action: InteractAction) = vm.interact(action)

    override fun reconnectLive() = vm.reconnectLive()

    override fun retryVod() = vm.retryVod()

    override fun playLiveChannel(index: Int) = vm.playLiveChannel(index)

    override fun downloadCover(session: PlaySession) {
        val url = vm.sessionCoverUrl(session)
        if (url.isNotBlank()) vm.downloadCover(url)
    }

    override fun shareCurrentVideo() = vm.shareCurrentVideo()

    override fun openDetail() = vm.openCurrentPlayerDetail()

    override fun openCreator() = vm.openCurrentPlayerCreator()

    override fun openShortDrawer(tab: ShortDrawerTab) = vm.openShortDrawer(tab)

    override fun openPlaybackOptions() = vm.intent(UiIntent.OpenPlaybackOptions)

    override fun closePickedOverlay() = vm.intent(UiIntent.PickedFromList)
}
