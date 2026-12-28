package dev.margbug.mydouyin.tv.ui

import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo

/** Canonical order for platform pickers across TV, Tablet, and Phone. */
internal fun canonicalModeOrder(): List<Mode> = ModeGroup.entries.flatMap { it.modes }

/** Shared channel account status label used by both TV and touch mode pickers. */
internal fun modeStatusText(info: ModeInfo, signedIn: Boolean = info.signedIn): String = when {
    !info.ready -> "未就绪"
    signedIn -> "已登录"
    info.needsLogin -> "需要登录"
    else -> "免登录"
}

/**
 * Top-level mode groups on Android TV, mapping the built-in [Mode] channels.
 */
enum class ModeGroup(
    val groupId: String,
    val title: String,
    val modes: List<Mode>,
) {
    HONGGUO("hongguo", "红果短剧", listOf(Mode.HONGGUO)),
    VIDEO_COMMUNITY("video_community", "视频社区", listOf(Mode.BILI)),
    VOD_DRAMA("vod_drama", "影视剧集", listOf(Mode.RENREN, Mode.TVBOX)),
    LIVE_HUB("live_hub", "聚合直播", listOf(Mode.LIVE));

    val isMulti: Boolean get() = modes.size > 1

    /** Modes in this group that are not in [hidden]. */
    fun visibleModes(hidden: Set<Mode> = emptySet()): List<Mode> =
        if (hidden.isEmpty()) modes else modes.filter { it !in hidden }

    /** Visible sibling modes in this group other than [mode], in group order. */
    fun siblingsOf(mode: Mode, hidden: Set<Mode> = emptySet()): List<Mode> =
        visibleModes(hidden).filter { it != mode }

    /** Returns the next visible mode in this group after [mode], cycling around, or null when no visible sibling exists. */
    fun siblingOf(mode: Mode, hidden: Set<Mode> = emptySet()): Mode? {
        val vis = visibleModes(hidden)
        val idx = vis.indexOf(mode)
        return when {
            vis.size <= 1 -> null
            idx >= 0 -> vis[(idx + 1) % vis.size]
            else -> vis.firstOrNull { it != mode }
        }
    }

    companion object {
        private val byMode: Map<Mode, ModeGroup> = buildMap {
            for (group in ModeGroup.entries) {
                for (mode in group.modes) {
                    put(mode, group)
                }
            }
        }

        fun fromGroupId(raw: String): ModeGroup = when (raw.trim().lowercase()) {
            "hongguo" -> HONGGUO
            "video_community" -> VIDEO_COMMUNITY
            "vod_drama" -> VOD_DRAMA
            "live_hub" -> LIVE_HUB
            else -> VOD_DRAMA
        }

        fun of(mode: Mode): ModeGroup = byMode[mode] ?: VOD_DRAMA

        /** Groups that have at least one visible mode after filtering out [hidden]. */
        fun visibleGroups(hidden: Set<Mode> = emptySet()): List<ModeGroup> =
            if (hidden.isEmpty()) entries else entries.filter { it.visibleModes(hidden).isNotEmpty() }

        /** All known channels in canonical order. */
        fun allModes(): List<Mode> = Mode.entries

        /** All visible modes in canonical order. */
        fun visibleModes(hidden: Set<Mode> = emptySet()): List<Mode> {
            val all = allModes()
            return if (hidden.isEmpty()) all else all.filter { it !in hidden }
        }
    }
}

/**
 * Tracks the last-used [Mode] within each [ModeGroup] so returning to a multi-mode group
 * restores the user's preferred sub-mode.
 */
data class ModeGroupMemory(
    private val remembered: Map<ModeGroup, Mode> = emptyMap(),
) {
    fun remember(mode: Mode): ModeGroupMemory {
        val group = ModeGroup.of(mode)
        return if (remembered[group] == mode) this else ModeGroupMemory(remembered + (group to mode))
    }

    /** Returns [currentMode] if it is visible in [group], else the remembered visible mode, else its first visible mode. */
    fun primaryMode(
        group: ModeGroup,
        currentMode: Mode,
        hidden: Set<Mode> = emptySet(),
    ): Mode {
        val allInGroup = group.modes
        val visible = group.visibleModes(hidden).ifEmpty { allInGroup }
        return when {
            currentMode in visible -> currentMode
            else -> remembered[group]?.takeIf { it in visible } ?: visible.first()
        }
    }

    fun encode(): String = remembered.entries
        .sortedBy { it.key.ordinal }
        .joinToString(",") { (group, mode) -> "${group.name}=${mode.id}" }

    companion object {
        fun decode(raw: String?): ModeGroupMemory {
            if (raw.isNullOrBlank()) return ModeGroupMemory()
            val parsed = buildMap {
                for (entry in raw.split(',')) {
                    val sep = entry.indexOf('=')
                    if (sep <= 0) continue
                    val group = ModeGroup.entries.firstOrNull { it.name == entry.substring(0, sep) } ?: continue
                    val mode = Mode.fromId(entry.substring(sep + 1)) ?: continue
                    if (mode in group.modes) put(group, mode)
                }
            }
            return ModeGroupMemory(parsed)
        }
    }
}
