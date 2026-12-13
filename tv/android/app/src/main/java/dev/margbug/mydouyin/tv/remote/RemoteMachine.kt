package dev.margbug.mydouyin.tv.remote

import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.isDynamicPostCard
import dev.margbug.mydouyin.tv.core.isUserCard

/** The keys a 5-key remote has, plus the media/channel keys richer remotes add. */
enum class RemoteKey { UP, DOWN, LEFT, RIGHT, OK, BACK, MENU, PLAY_PAUSE, PLAY, PAUSE, CHANNEL_UP, CHANNEL_DOWN, FAST_FORWARD, REWIND, NEXT, PREVIOUS }

enum class KeyPhase { DOWN, UP }

/** One key event. [repeat] counts auto-repeats of a held key (0 for the first DOWN). */
data class KeyInput(val key: RemoteKey, val phase: KeyPhase = KeyPhase.DOWN, val repeat: Int = 0)

enum class ModalKind { PHONE_REMOTE, LOGIN, LOGOUT, SLEEP_TIMER, CONTEXT_MENU, DYNAMIC_POST }

/** Where remote input goes. Focus *inside* a layer (rows, drawers, lists) stays with Compose. */
sealed interface RemoteState {
    sealed interface Browse : RemoteState
    data object BrowseRail : Browse
    data object BrowseContent : Browse
    data class ModePicker(val returnTo: Browse) : RemoteState
    data object DetailSheet : RemoteState
    data object CreatorSheet : RemoteState
    data class Modal(val kind: ModalKind, val returnTo: RemoteState) : RemoteState
    sealed interface Player : RemoteState {
        val returnTo: RemoteState
        val pendingOk: Boolean
    }
    data class LongPlayer(
        val live: Boolean,
        override val returnTo: RemoteState,
        val phase: LongPhase = LongPhase.Playing,
        override val pendingOk: Boolean = false,
    ) : Player
    data class ShortFeed(
        override val returnTo: RemoteState,
        val phase: ShortPhase = ShortPhase.FEED_PLAYING,
        override val pendingOk: Boolean = false,
        val preview: LongPhase.SeekPreview? = null,
    ) : Player
    /** MyFanqie's reader. [overlay] is the settings menu or in-reader TOC; [pendingOk] a pressed OK not yet a tap or a hold. */
    data class Reader(
        val returnTo: RemoteState,
        val overlay: ReaderOverlay = ReaderOverlay.NONE,
        val pendingOk: Boolean = false,
    ) : RemoteState {
        val menu: Boolean get() = overlay == ReaderOverlay.MENU
        val toc: Boolean get() = overlay == ReaderOverlay.TOC
    }
}

sealed interface LongPhase {
    data object Playing : LongPhase
    /** ←/→ held: [offsetSec] is the pending seek, committed when [held] is released or OK is pressed. */
    data class SeekPreview(val offsetSec: Int, val held: RemoteKey) : LongPhase
    data object BottomDrawer : LongPhase
    data object ChannelList : LongPhase
}

/** [OPTIONS] is the quality and speed picker, opened from the action dock. */
enum class ShortPhase { FEED_PLAYING, SIDE_DRAWER, ACTION_DOCK, OPTIONS }

/** Mutually exclusive overlays on top of the MyFanqie reader. */
enum class ReaderOverlay { NONE, MENU, TOC }

/** Things the UI tells the machine that are not keys. */
sealed interface UiIntent {
    data object FocusedRail : UiIntent
    data object FocusedContent : UiIntent
    /** A destination was confirmed on the left rail and focus should move into the right-hand content pane. */
    data object EnterContent : UiIntent
    data object OpenModePicker : UiIntent
    data object ModeChosen : UiIntent
    data object OpenDetail : UiIntent
    data object OpenCreator : UiIntent
    data class PlayLong(val live: Boolean) : UiIntent
    data object PlayShort : UiIntent
    data object PlayerSurfaceClick : UiIntent
    /** An item in the bottom drawer or channel list was chosen. */
    data object PickedFromList : UiIntent
    /** ← in the short feed's side drawer found nothing left of the focus to move to. */
    data object LeftDrawerEdge : UiIntent
    /** The vertical feed's 「画质 · 倍速」 button. */
    data object OpenPlaybackOptions : UiIntent
    data object OpenShortDrawer : UiIntent
    data class OpenModal(val kind: ModalKind) : UiIntent
    data object CloseModal : UiIntent
    data object ClosePlayer : UiIntent
    data object OpenReader : UiIntent
    /** Opens the reader settings menu. */
    data object OpenReaderMenu : UiIntent
    data object CloseReaderMenu : UiIntent
    /** Opens the in-reader chapter table of contents drawer without closing the reader. */
    data object OpenReaderToc : UiIntent
    data object CloseReaderToc : UiIntent
    data object CloseReader : UiIntent
}

/** Work the UI performs after a transition. */
sealed interface Effect {
    data object FocusRail : Effect
    data object FocusContent : Effect
    data object RequestExit : Effect
    data object ClosePlayer : Effect
    data object TogglePlayPause : Effect
    data class SetPlaying(val playing: Boolean) : Effect
    data class SeekBy(val seconds: Int) : Effect
    data class FeedStep(val delta: Int) : Effect
    data class VideoStep(val delta: Int) : Effect
    data class ChannelStep(val delta: Int) : Effect
    /** A page down (+1) or up (-1) in the reader; past either end of a chapter it turns to the next or previous one. */
    data class PageStep(val delta: Int) : Effect
    data object CloseReader : Effect
}

/** [consumed] false means the key belongs to Compose focus navigation. */
data class Transition(val state: RemoteState, val effects: List<Effect> = emptyList(), val consumed: Boolean = true)

object RemoteMachine {
    const val SEEK_STEP_SEC = 10
    const val SKIP_STEP_SEC = 30

    fun onKey(state: RemoteState, input: KeyInput): Transition = when (state) {
        is RemoteState.Browse -> browse(state, input)
        is RemoteState.ModePicker -> onDown(state, input) {
            when (it) {
                RemoteKey.BACK, RemoteKey.MENU -> Transition(state.returnTo, listOf(focusOf(state.returnTo)))
                else -> pass(state)
            }
        }
        RemoteState.DetailSheet -> onDown(state, input) {
            when (it) {
                RemoteKey.BACK -> Transition(RemoteState.BrowseContent, listOf(Effect.FocusContent))
                RemoteKey.MENU -> Transition(RemoteState.Modal(ModalKind.CONTEXT_MENU, state))
                else -> pass(state)
            }
        }
        RemoteState.CreatorSheet -> onDown(state, input) {
            when (it) {
                RemoteKey.BACK -> Transition(RemoteState.BrowseContent, listOf(Effect.FocusContent))
                RemoteKey.MENU -> Transition(RemoteState.Modal(ModalKind.CONTEXT_MENU, state))
                else -> pass(state)
            }
        }
        is RemoteState.Modal -> onDown(state, input) {
            when {
                it == RemoteKey.BACK -> closeModal(state)
                it == RemoteKey.MENU && state.kind == ModalKind.CONTEXT_MENU -> closeModal(state)
                else -> pass(state)
            }
        }
        is RemoteState.Player -> player(state, input)
        is RemoteState.Reader -> reader(state, input)
    }

    fun onIntent(state: RemoteState, intent: UiIntent): Transition = when (intent) {
        UiIntent.FocusedRail -> if (state is RemoteState.BrowseContent) Transition(RemoteState.BrowseRail) else Transition(state)
        UiIntent.FocusedContent -> if (state is RemoteState.BrowseRail) Transition(RemoteState.BrowseContent) else Transition(state)
        UiIntent.EnterContent -> if (state is RemoteState.Browse) Transition(RemoteState.BrowseContent, listOf(Effect.FocusContent)) else Transition(state)
        UiIntent.OpenModePicker -> openModePicker(state)
        UiIntent.ModeChosen -> Transition(RemoteState.BrowseContent, listOf(Effect.FocusContent))
        UiIntent.OpenDetail -> when (baseOf(state)) {
            is RemoteState.LongPlayer, is RemoteState.ShortFeed -> Transition(RemoteState.DetailSheet, listOf(Effect.ClosePlayer))
            is RemoteState.Reader -> Transition(RemoteState.DetailSheet, listOf(Effect.CloseReader))
            else -> Transition(RemoteState.DetailSheet)
        }
        UiIntent.OpenCreator -> when (baseOf(state)) {
            is RemoteState.LongPlayer, is RemoteState.ShortFeed -> Transition(RemoteState.CreatorSheet, listOf(Effect.ClosePlayer))
            is RemoteState.Reader -> Transition(RemoteState.CreatorSheet, listOf(Effect.CloseReader))
            else -> Transition(RemoteState.CreatorSheet)
        }
        is UiIntent.PlayLong -> Transition(RemoteState.LongPlayer(intent.live, returnTarget(state)))
        UiIntent.PlayShort -> Transition(RemoteState.ShortFeed(returnTarget(state)))
        UiIntent.PlayerSurfaceClick -> playerSurfaceClick(state)
        UiIntent.PickedFromList -> when (state) {
            is RemoteState.Player -> Transition(state.playing())
            else -> Transition(state)
        }
        UiIntent.LeftDrawerEdge ->
            if (state is RemoteState.ShortFeed && state.phase == ShortPhase.SIDE_DRAWER) Transition(state.copy(phase = ShortPhase.FEED_PLAYING)) else Transition(state)
        UiIntent.OpenPlaybackOptions ->
            (state as? RemoteState.ShortFeed)?.let { Transition(it.copy(phase = ShortPhase.OPTIONS)) } ?: Transition(state)
        UiIntent.OpenShortDrawer ->
            (state as? RemoteState.ShortFeed)?.let {
                Transition(it.copy(phase = ShortPhase.SIDE_DRAWER, pendingOk = false, preview = null))
            } ?: Transition(state)
        is UiIntent.OpenModal -> Transition(RemoteState.Modal(intent.kind, state))
        UiIntent.CloseModal -> (state as? RemoteState.Modal)?.let(::closeModal) ?: Transition(state)
        UiIntent.ClosePlayer -> when (state) {
            is RemoteState.LongPlayer -> Transition(state.returnTo, listOf(Effect.ClosePlayer))
            is RemoteState.ShortFeed -> Transition(state.returnTo, listOf(Effect.ClosePlayer))
            else -> Transition(state)
        }
        UiIntent.OpenReader -> if (state is RemoteState.Reader) Transition(state.copy(overlay = ReaderOverlay.NONE)) else Transition(RemoteState.Reader(returnTarget(state)))
        UiIntent.OpenReaderMenu -> (state as? RemoteState.Reader)?.let { Transition(it.copy(overlay = ReaderOverlay.MENU)) } ?: Transition(state)
        UiIntent.CloseReaderMenu -> (state as? RemoteState.Reader)?.let { Transition(it.copy(overlay = ReaderOverlay.NONE)) } ?: Transition(state)
        UiIntent.OpenReaderToc -> (state as? RemoteState.Reader)?.let { Transition(it.copy(overlay = ReaderOverlay.TOC)) } ?: Transition(state)
        UiIntent.CloseReaderToc -> (state as? RemoteState.Reader)?.let { Transition(it.copy(overlay = ReaderOverlay.NONE)) } ?: Transition(state)
        UiIntent.CloseReader -> (state as? RemoteState.Reader)?.let { Transition(it.returnTo, listOf(Effect.CloseReader)) } ?: Transition(state)
    }

    /**
     * Reading: every arrow, the channel and media keys turn pages (→ ↓ forward, ← ↑ back); a tap of OK
     * turns forward and a held OK or MENU opens the panel, whose buttons Compose focus walks.
     */
    private fun reader(state: RemoteState.Reader, input: KeyInput): Transition {
        val key = input.key
        if (state.overlay != ReaderOverlay.NONE) {
            return onDown(state, input) {
                if (it == RemoteKey.BACK || it == RemoteKey.MENU) Transition(state.copy(overlay = ReaderOverlay.NONE)) else pass(state)
            }
        }
        if (key == RemoteKey.OK) {
            return when {
                input.phase == KeyPhase.UP -> if (state.pendingOk) Transition(state.copy(pendingOk = false), listOf(Effect.PageStep(+1))) else Transition(state)
                input.repeat > 0 -> if (state.pendingOk) Transition(state.copy(overlay = ReaderOverlay.MENU, pendingOk = false)) else Transition(state)
                else -> Transition(state.copy(pendingOk = true))
            }
        }
        return onDown(state, input) {
            when (it) {
                RemoteKey.RIGHT, RemoteKey.DOWN, RemoteKey.CHANNEL_DOWN, RemoteKey.NEXT, RemoteKey.FAST_FORWARD, RemoteKey.PLAY_PAUSE ->
                    Transition(state, listOf(Effect.PageStep(+1)))
                RemoteKey.LEFT, RemoteKey.UP, RemoteKey.CHANNEL_UP, RemoteKey.PREVIOUS, RemoteKey.REWIND ->
                    Transition(state, listOf(Effect.PageStep(-1)))
                RemoteKey.MENU -> Transition(state.copy(overlay = ReaderOverlay.MENU))
                RemoteKey.BACK -> Transition(state.returnTo, listOf(Effect.CloseReader))
                RemoteKey.OK, RemoteKey.PLAY, RemoteKey.PAUSE -> Transition(state)
            }
        }
    }

    private fun playerSurfaceClick(state: RemoteState): Transition = when (state) {
        is RemoteState.LongPlayer -> when (state.phase) {
            LongPhase.Playing -> Transition(state.playing(), listOf(Effect.TogglePlayPause))
            LongPhase.BottomDrawer, LongPhase.ChannelList -> Transition(state.copy(phase = LongPhase.Playing))
            is LongPhase.SeekPreview -> Transition(state)
        }
        is RemoteState.ShortFeed -> when (state.phase) {
            ShortPhase.FEED_PLAYING -> Transition(state.playing(), listOf(Effect.TogglePlayPause))
            ShortPhase.SIDE_DRAWER, ShortPhase.ACTION_DOCK, ShortPhase.OPTIONS ->
                Transition(state.copy(phase = ShortPhase.FEED_PLAYING))
        }
        else -> Transition(state)
    }

    /** Where a player returns on Back: the detail or creator page it came from, else the content area. */
    private fun returnTarget(state: RemoteState): RemoteState = when (state) {
        RemoteState.DetailSheet -> RemoteState.DetailSheet
        RemoteState.CreatorSheet -> RemoteState.CreatorSheet
        is RemoteState.LongPlayer -> state.returnTo
        is RemoteState.ShortFeed -> state.returnTo
        is RemoteState.Reader -> state.returnTo
        else -> RemoteState.BrowseContent
    }

    private fun browse(state: RemoteState.Browse, input: KeyInput) = onDown(state, input) {
        when (it) {
            RemoteKey.BACK -> if (state == RemoteState.BrowseContent) {
                Transition(RemoteState.BrowseRail, listOf(Effect.FocusRail))
            } else {
                Transition(state, listOf(Effect.RequestExit))
            }
            RemoteKey.MENU -> Transition(RemoteState.Modal(ModalKind.CONTEXT_MENU, state))
            else -> pass(state)
        }
    }

    private fun RemoteState.Player.playing(pending: Boolean = false, preview: LongPhase.SeekPreview? = null): RemoteState.Player = when (this) {
        is RemoteState.LongPlayer -> copy(phase = preview ?: LongPhase.Playing, pendingOk = pending)
        is RemoteState.ShortFeed -> copy(phase = ShortPhase.FEED_PLAYING, pendingOk = pending, preview = preview)
    }

    private fun settings(state: RemoteState.Player) = Transition(when (state) {
        is RemoteState.LongPlayer -> state.copy(phase = LongPhase.BottomDrawer, pendingOk = false)
        is RemoteState.ShortFeed -> state.copy(phase = ShortPhase.ACTION_DOCK, pendingOk = false, preview = null)
    })

    private fun player(state: RemoteState.Player, input: KeyInput): Transition {
        val key = input.key
        // Holding Menu or Back must not close the layer just opened or dismissed.
        if (input.repeat > 0 && (key == RemoteKey.MENU || key == RemoteKey.BACK)) return Transition(state)
        val preview = when (state) {
            is RemoteState.LongPlayer -> when (val phase = state.phase) {
                LongPhase.Playing -> null
                is LongPhase.SeekPreview -> phase
                else -> return panel(state, input)
            }
            is RemoteState.ShortFeed -> if (state.phase == ShortPhase.FEED_PLAYING) state.preview else return panel(state, input)
        }
        val live = state is RemoteState.LongPlayer && state.live
        if (preview != null) {
            return when {
                key == preview.held && input.phase == KeyPhase.UP ||
                    key == RemoteKey.OK && input.phase == KeyPhase.DOWN ->
                    Transition(state.playing(), listOfNotNull(preview.offsetSec.takeIf { it != 0 }?.let { Effect.SeekBy(it) }))
                key == RemoteKey.BACK && input.phase == KeyPhase.DOWN -> Transition(state.playing())
                (key == RemoteKey.LEFT || key == RemoteKey.RIGHT) && input.phase == KeyPhase.DOWN ->
                    Transition(state.playing(preview = LongPhase.SeekPreview(preview.offsetSec + direction(key) * seekStep(input.repeat), key)))
                else -> Transition(state)
            }
        }
        if (key == RemoteKey.OK) {
            return when {
                input.phase == KeyPhase.UP && state.pendingOk -> Transition(state.playing(), listOf(Effect.TogglePlayPause))
                input.phase == KeyPhase.UP -> pass(state)
                input.repeat == 0 -> Transition(state.playing(pending = true))
                state.pendingOk -> settings(state)
                else -> Transition(state)
            }
        }
        return onDown(state, input) {
            if (input.repeat > 0) return@onDown Transition(state)
            val playing = state.playing()
            when (key) {
                RemoteKey.LEFT, RemoteKey.RIGHT ->
                    if (state is RemoteState.LongPlayer && state.live) Transition(state.copy(phase = LongPhase.ChannelList, pendingOk = false))
                    else Transition(state.playing(preview = LongPhase.SeekPreview(direction(key) * SEEK_STEP_SEC, key)))
                RemoteKey.UP, RemoteKey.CHANNEL_UP, RemoteKey.PREVIOUS,
                RemoteKey.DOWN, RemoteKey.CHANNEL_DOWN, RemoteKey.NEXT -> {
                    val delta = if (key == RemoteKey.UP || key == RemoteKey.CHANNEL_UP || key == RemoteKey.PREVIOUS) -1 else 1
                    val step = when {
                        live -> Effect.ChannelStep(delta)
                        state is RemoteState.ShortFeed -> Effect.FeedStep(delta)
                        else -> Effect.VideoStep(delta)
                    }
                    Transition(playing, listOf(step))
                }
                RemoteKey.MENU -> settings(state)
                RemoteKey.PLAY_PAUSE -> Transition(playing, listOf(Effect.TogglePlayPause))
                RemoteKey.PLAY, RemoteKey.PAUSE -> Transition(playing, listOf(Effect.SetPlaying(key == RemoteKey.PLAY)))
                RemoteKey.FAST_FORWARD, RemoteKey.REWIND -> {
                    val offset = if (key == RemoteKey.FAST_FORWARD) SKIP_STEP_SEC else -SKIP_STEP_SEC
                    Transition(playing, if (live) emptyList() else listOf(Effect.SeekBy(offset)))
                }
                RemoteKey.BACK -> Transition(state.returnTo, listOf(Effect.ClosePlayer))
                RemoteKey.OK -> Transition(state)
            }
        }
    }

    private fun panel(state: RemoteState.Player, input: KeyInput): Transition = onDown(state, input) { key ->
        when {
            key == RemoteKey.BACK -> Transition(state.playing())
            key == RemoteKey.MENU && (state is RemoteState.ShortFeed && state.phase == ShortPhase.SIDE_DRAWER ||
                state is RemoteState.LongPlayer && state.phase == LongPhase.ChannelList) -> settings(state)
            key == RemoteKey.MENU -> Transition(state.playing())
            state is RemoteState.LongPlayer && state.phase == LongPhase.ChannelList &&
                (key == RemoteKey.CHANNEL_UP || key == RemoteKey.CHANNEL_DOWN) -> {
                val step = Effect.ChannelStep(if (key == RemoteKey.CHANNEL_UP) -1 else 1)
                Transition(state, if (input.repeat == 0) listOf(step) else emptyList())
            }
            state is RemoteState.ShortFeed && state.phase == ShortPhase.ACTION_DOCK && key == RemoteKey.RIGHT ->
                Transition(state.playing())
            else -> pass(state)
        }
    }

    private fun closeModal(state: RemoteState.Modal) =
        Transition(state.returnTo, listOfNotNull((state.returnTo as? RemoteState.Browse)?.let(::focusOf)))

    private fun openModePicker(state: RemoteState): Transition = when (state) {
        is RemoteState.Browse -> Transition(RemoteState.ModePicker(state))
        is RemoteState.ModePicker -> Transition(state)
        is RemoteState.Modal -> openModePicker(state.returnTo)
        is RemoteState.LongPlayer, is RemoteState.ShortFeed ->
            Transition(RemoteState.ModePicker(RemoteState.BrowseContent), listOf(Effect.ClosePlayer))
        is RemoteState.Reader ->
            Transition(RemoteState.ModePicker(RemoteState.BrowseContent), listOf(Effect.CloseReader))
        RemoteState.DetailSheet, RemoteState.CreatorSheet ->
            Transition(RemoteState.ModePicker(RemoteState.BrowseContent))
    }

    private fun baseOf(state: RemoteState): RemoteState =
        if (state is RemoteState.Modal) baseOf(state.returnTo) else state

    /** Seek grows from 10 s taps to 30 s and then 60 s steps the longer ←/→ is held. */
    fun seekStep(repeat: Int): Int = when {
        repeat < 10 -> SEEK_STEP_SEC
        repeat < 30 -> 30
        else -> 60
    }

    private fun direction(key: RemoteKey) = if (key == RemoteKey.LEFT) -1 else 1

    private fun focusOf(state: RemoteState.Browse): Effect =
        if (state == RemoteState.BrowseRail) Effect.FocusRail else Effect.FocusContent

    private fun pass(state: RemoteState) = Transition(state, consumed = false)

    /** Most layers act on DOWN only; their UP events go to whoever got the DOWN. */
    private inline fun onDown(state: RemoteState, input: KeyInput, block: (RemoteKey) -> Transition): Transition =
        if (input.phase == KeyPhase.DOWN) block(input.key) else pass(state)
}

/** What OK on a card does (contract §6.3 state diagram). */
enum class OpenAction { DETAIL, LONG_PLAYER, LIVE_PLAYER, SHORT_FEED, CREATOR, DYNAMIC_POST }

fun openActionFor(card: MediaCard): OpenAction = when {
    card.isDynamicPostCard -> OpenAction.DYNAMIC_POST
    card.isUserCard -> OpenAction.CREATOR
    card.isLive || card.source == Mode.LIVE -> OpenAction.LIVE_PLAYER
    card.isCollection -> OpenAction.DETAIL
    card.source.vertical || card.isVertical -> OpenAction.SHORT_FEED
    card.source == Mode.BILI || card.source == Mode.YOUTUBE ->
        if (card.totalEpisodes > 1) OpenAction.DETAIL else OpenAction.LONG_PLAYER
    else -> OpenAction.DETAIL
}
