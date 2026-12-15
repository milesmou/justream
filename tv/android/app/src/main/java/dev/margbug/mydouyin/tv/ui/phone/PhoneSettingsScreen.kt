package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.R
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.TapToPause
import dev.margbug.mydouyin.tv.core.TvSettings
import dev.margbug.mydouyin.tv.core.TvUpdate
import dev.margbug.mydouyin.tv.core.VideoScaleMode
import dev.margbug.mydouyin.tv.core.WebLoginSite
import dev.margbug.mydouyin.tv.core.pickId
import dev.margbug.mydouyin.tv.player.DANMAKU_LINES
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.player.danmakuLinesLabel
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.ModeGroup
import dev.margbug.mydouyin.tv.ui.ModeIcon
import dev.margbug.mydouyin.tv.ui.Page
import dev.margbug.mydouyin.tv.ui.UpdateUi
import dev.margbug.mydouyin.tv.ui.appVersionLine
import dev.margbug.mydouyin.tv.ui.biliAudioTierLabel
import dev.margbug.mydouyin.tv.ui.designsystem.CinemaColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinRadius
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneCard
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePrimaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSectionGroup
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSegmentedControl
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSlider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSwitch
import dev.margbug.mydouyin.tv.ui.modeSupportsQrLogin
import dev.margbug.mydouyin.tv.ui.nextBiliAudioTier
import dev.margbug.mydouyin.tv.ui.nextDefaultMode
import dev.margbug.mydouyin.tv.ui.nextYouTubeQuality
import dev.margbug.mydouyin.tv.ui.plainNotes
import dev.margbug.mydouyin.tv.ui.platformSettingsVisibility
import dev.margbug.mydouyin.tv.ui.release
import dev.margbug.mydouyin.tv.ui.shortVideoSettingsHeader
import dev.margbug.mydouyin.tv.ui.sleepTimerSettingsSummary
import dev.margbug.mydouyin.tv.ui.theme.AppThemeMode
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.youtubeQualityLabel
import kotlin.math.abs
import kotlin.math.roundToInt

private val PHONE_PREFERRED_QUALITIES = listOf("", "4K", "2K", "1080P", "720P", "540P")
private val PHONE_HONGGUO_RESOLUTIONS = listOf(0, 1080, 720, 540, 480, 360)
private val PHONE_TIKTOK_REGIONS = listOf("US", "JP", "GB", "SG", "TW", "KR", "DE")

private fun <T> cycleOption(options: List<T>, current: T): T =
    options[(options.indexOf(current) + 1).mod(options.size)]

private fun formatPct(v: Float): String = "${(v * 100f).roundToInt()}%"

private fun formatMb(bytes: Long): String = "%.1f MB".format(bytes / 1048576.0)

private fun normalizedSliderValue(value: Float, min: Float, max: Float): Float =
    ((value - min) / (max - min)).coerceIn(0f, 1f)

private fun quantizedSliderValue(normalized: Float, min: Float, max: Float, step: Float = 0.05f): Float {
    val raw = min + normalized.coerceIn(0f, 1f) * (max - min)
    val snapped = (raw / step).roundToInt() * step
    return ((snapped * 100f).roundToInt() / 100f).coerceIn(min, max)
}

private fun danmakuSummary(s: TvSettings): String = when {
    s.danmakuEnabled && s.subtitlesEnabled -> if (s.subtitlesBilingual) "弹幕开 · 双语字幕" else "弹幕开 · 字幕开"
    s.danmakuEnabled -> "仅弹幕开启"
    s.subtitlesEnabled -> if (s.subtitlesBilingual) "仅双语字幕" else "仅字幕开启"
    else -> "已关闭"
}

private fun phoneUpdateLabel(u: UpdateUi): String = when (u) {
    UpdateUi.Idle -> "检查"
    UpdateUi.Checking -> "检查中…"
    is UpdateUi.Latest -> "已是最新（${u.version}）"
    is UpdateUi.Found -> "发现新版本 ${u.update.latest}"
    is UpdateUi.Downloading -> "下载中"
    is UpdateUi.Ready -> when {
        u.installing -> "准备安装中…"
        u.needsPermission -> "等待允许安装"
        else -> "已下载"
    }
    is UpdateUi.Failed -> if (u.update == null) "${u.message} · 重试" else "更新出错"
}

@Composable
internal fun PhoneSettingsScreen(vm: AppViewModel) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    val s = vm.settings
    val hidden = vm.hiddenModes
    val c = vm.companion
    val apiBaseUrl = vm.client?.endpoint?.apiBaseUrl
    val vis = remember(hidden, vm.modes) { platformSettingsVisibility(hidden, vm.modes) }
    val allModes = remember(vm.modes) { ModeGroup.allModes(vm.modes) }
    val visibleModeCount = remember(allModes, hidden) { allModes.count { it !in hidden } }
    val effectiveDefault = if (s.defaultMode in hidden) {
        ModeGroup.visibleModes(hidden, vm.modes).firstOrNull() ?: s.defaultMode
    } else {
        s.defaultMode
    }

    var danmakuExpanded by rememberSaveable { mutableStateOf(false) }
    var visibilityExpanded by rememberSaveable { mutableStateOf(false) }
    var picksExpanded by rememberSaveable { mutableStateOf(false) }

    fun set(transform: (TvSettings) -> TvSettings) = vm.updateSettings(transform)

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .background(tokens.canvas)
            .padding(bottom = 82.dp),
        contentPadding = PaddingValues(top = 8.dp, bottom = 24.dp, start = 16.dp, end = 16.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        item(key = "header") {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 4.dp, vertical = 2.dp),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                Text(
                    text = "设置",
                    style = MaterialTheme.typography.headlineSmall.copy(
                        fontSize = 24.sp,
                        fontWeight = FontWeight.Bold,
                    ),
                    color = tokens.textPrimary,
                )
                Text(
                    text = "JuStream · 手机端",
                    style = MaterialTheme.typography.bodySmall.copy(fontSize = 13.sp),
                    color = tokens.textTertiary,
                )
            }
        }

        vm.update.release?.let { release ->
            item(key = "update-card") {
                PhoneUpdateCard(vm = vm, u = vm.update, release = release)
            }
        }

        // Group 1: 客厅伴侣与同步
        item(key = "group-companion") {
            PhoneSectionGroup(title = "客厅伴侣与同步") {
                val dotColor = when {
                    c.online -> tokens.positive
                    c.paired -> tokens.warning
                    else -> tokens.textTertiary
                }
                val statusTitle = when {
                    c.online -> "已连接 ${c.peerName}"
                    c.paired -> "已配对 · 离线"
                    else -> "未配对 · 去连接"
                }
                val subtitle = when {
                    c.online && c.lastSyncAt.isNotEmpty() -> "上次同步：${c.lastSyncAt}"
                    c.online -> "点击管理同步与伴侣能力"
                    c.paired && c.peerName.isNotEmpty() -> "${c.peerName} · 离线缓存可用，点击查看"
                    c.paired -> "点击查看离线缓存与重连"
                    else -> "与桌面 / NAS 同步登录、订阅与观看历史"
                }
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clickable(role = Role.Button) { vm.showPage(Page.COMPANION) }
                        .padding(horizontal = 14.dp, vertical = 13.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    SettingsIconBadge(
                        icon = PhoneIcons.Tv,
                        tint = if (c.online) tokens.positive else if (c.paired) tokens.warning else accent,
                    )
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(3.dp),
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(7.dp),
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(8.dp)
                                    .clip(CircleShape)
                                    .background(dotColor),
                            )
                            Text(
                                text = statusTitle,
                                style = MaterialTheme.typography.bodyMedium.copy(
                                    fontSize = 15.sp,
                                    fontWeight = FontWeight.SemiBold,
                                ),
                                color = tokens.textPrimary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        Text(
                            text = subtitle,
                            style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.5.sp),
                            color = tokens.textSecondary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    PhoneIcon(
                        icon = PhoneIcons.ChevronRight,
                        modifier = Modifier.size(16.dp),
                        tint = tokens.textTertiary,
                    )
                }
            }
        }

        // Group 2: 外观与体验
        item(key = "group-appearance") {
            PhoneSectionGroup(title = "外观与体验") {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 14.dp, vertical = 12.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        SettingsIconBadge(icon = PhoneIcons.Sliders, tint = accent)
                        Text(
                            text = "外观主题",
                            style = MaterialTheme.typography.bodyMedium.copy(
                                fontSize = 15.sp,
                                fontWeight = FontWeight.Medium,
                            ),
                            color = tokens.textPrimary,
                            modifier = Modifier.weight(1f),
                        )
                        Text(
                            text = vm.themeMode.label,
                            style = MaterialTheme.typography.bodySmall.copy(fontSize = 13.sp),
                            color = tokens.textSecondary,
                        )
                    }
                    PhoneSegmentedControl(
                        items = listOf(AppThemeMode.SYSTEM, AppThemeMode.DARK, AppThemeMode.LIGHT),
                        selected = vm.themeMode,
                        label = { it.label },
                        onSelect = vm::chooseThemeMode,
                    )
                }
                PhoneHairlineDivider()
                SettingsValueRow(
                    icon = PhoneIcons.Discover,
                    iconTint = Color(0xFF0A84FF),
                    title = "默认启动平台",
                    value = vm.modeInfo(effectiveDefault).label,
                    onClick = {
                        set { it.copy(defaultMode = nextDefaultMode(it.defaultMode, hidden, vm.modes)) }
                    },
                )
                PhoneHairlineDivider()
                SettingsValueRow(
                    icon = PhoneIcons.Maximize,
                    iconTint = Color(0xFF10B981),
                    title = "屏幕方向",
                    value = vm.touchOrientation.label,
                    onClick = vm::cycleTouchOrientation,
                )
                PhoneHairlineDivider()
                SettingsSwitchRow(
                    icon = PhoneIcons.Star,
                    iconTint = Color(0xFF8B6FFF),
                    title = "竖屏氛围光",
                    subtitle = if (s.oledPureBlack) "已关闭 · OLED 纯黑背景" else "播放竖屏视频时展示柔和背景光",
                    checked = !s.oledPureBlack,
                    onCheckedChange = { enabled -> set { it.copy(oledPureBlack = !enabled) } },
                )
                PhoneHairlineDivider()
                SettingsValueRow(
                    icon = PhoneIcons.Maximize,
                    iconTint = Color(0xFFD97706),
                    title = "短视频画面缩放",
                    value = s.shortVideoScale.label,
                    onClick = {
                        set { it.copy(shortVideoScale = cycleOption(VideoScaleMode.entries, it.shortVideoScale)) }
                    },
                )
            }
        }

        // Group 3: 播放与弹幕
        item(key = "group-playback") {
            PhoneSectionGroup(title = "播放与弹幕") {
                val normalizedSpeed = PlaybackController.normalizeDefaultSpeed(s.defaultSpeed)
                SettingsValueRow(
                    icon = PhoneIcons.Play,
                    iconTint = accent,
                    title = "默认播放倍速",
                    value = "${normalizedSpeed}x",
                    onClick = {
                        set {
                            it.copy(
                                defaultSpeed = cycleOption(
                                    PlaybackController.SPEEDS,
                                    PlaybackController.normalizeDefaultSpeed(it.defaultSpeed),
                                ),
                            )
                        }
                    },
                )
                PhoneHairlineDivider()
                SettingsValueRow(
                    icon = PhoneIcons.Pause,
                    iconTint = Color(0xFFEC4899),
                    title = "暂停手势",
                    value = s.tapToPause.label,
                    onClick = { set { it.copy(tapToPause = cycleOption(TapToPause.entries, it.tapToPause)) } },
                )
                PhoneHairlineDivider()
                SettingsSwitchRow(
                    icon = PhoneIcons.Headphones,
                    iconTint = Color(0xFF14B8A6),
                    title = "后台播放",
                    subtitle = "离开应用或锁屏后继续播放声音，通知栏可暂停和切换",
                    checked = s.backgroundPlayback,
                    onCheckedChange = { checked -> set { it.copy(backgroundPlayback = checked) } },
                )
                PhoneHairlineDivider()
                SettingsSwitchRow(
                    icon = PhoneIcons.SkipForward,
                    iconTint = Color(0xFF0A84FF),
                    title = "自动连播下一集",
                    checked = s.autoplayNext,
                    onCheckedChange = { checked -> set { it.copy(autoplayNext = checked) } },
                )
                PhoneHairlineDivider()
                SettingsSwitchRow(
                    icon = PhoneIcons.SkipForward,
                    iconTint = Color(0xFF10B981),
                    title = "跳过片头片尾",
                    checked = s.skipIntroOutro,
                    onCheckedChange = { checked -> set { it.copy(skipIntroOutro = checked) } },
                )
                PhoneHairlineDivider()
                SettingsSwitchRow(
                    icon = PhoneIcons.Headphones,
                    iconTint = Color(0xFF8B6FFF),
                    title = "音量均衡",
                    checked = s.loudnessNorm,
                    onCheckedChange = { checked -> set { it.copy(loudnessNorm = checked) } },
                )
                PhoneHairlineDivider()
                SettingsValueRow(
                    icon = PhoneIcons.Timer,
                    iconTint = Color(0xFFD97706),
                    title = "定时关闭",
                    value = sleepTimerSettingsSummary(vm.sleepTimer.state),
                    valueColor = if (vm.sleepTimer.state.isActive) accent else tokens.textSecondary,
                    onClick = vm::openSleepTimerModal,
                )
                PhoneHairlineDivider()
                val danmakuChevronRotation by animateFloatAsState(
                    targetValue = if (danmakuExpanded) 180f else 0f,
                    animationSpec = tween(180),
                    label = "danmakuChevron",
                )
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clickable(role = Role.Button) { danmakuExpanded = !danmakuExpanded }
                        .padding(horizontal = 14.dp, vertical = 12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    SettingsIconBadge(icon = PhoneIcons.Subtitles, tint = Color(0xFFFB7299))
                    Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(
                            text = "弹幕与双语字幕",
                            style = MaterialTheme.typography.bodyMedium.copy(
                                fontSize = 15.sp,
                                fontWeight = FontWeight.Medium,
                            ),
                            color = tokens.textPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Text(
                            text = danmakuSummary(s),
                            style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.5.sp),
                            color = tokens.textSecondary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    PhoneIcon(
                        icon = PhoneIcons.ChevronDown,
                        modifier = Modifier
                            .size(16.dp)
                            .rotate(danmakuChevronRotation),
                        tint = tokens.textTertiary,
                    )
                }
                AnimatedVisibility(
                    visible = danmakuExpanded,
                    enter = expandVertically(tween(200)) + fadeIn(tween(160)),
                    exit = shrinkVertically(tween(180)) + fadeOut(tween(120)),
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = 14.dp, end = 14.dp, bottom = 14.dp),
                        verticalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        DanmakuCinemaPreview(settings = s)

                        InlineSwitchRow(
                            title = "弹幕",
                            subtitle = "播放时默认叠加滚动弹幕",
                            checked = s.danmakuEnabled,
                            onCheckedChange = { checked -> set { it.copy(danmakuEnabled = checked) } },
                        )
                        SettingsSliderRow(
                            title = "密度",
                            valueLabel = formatPct(s.danmakuDensity),
                            normalizedValue = normalizedSliderValue(s.danmakuDensity, 0.3f, 1.0f),
                            enabled = s.danmakuEnabled,
                            onNormalizedChange = { norm ->
                                val next = quantizedSliderValue(norm, 0.3f, 1.0f)
                                if (abs(next - s.danmakuDensity) >= 0.001f) {
                                    set { it.copy(danmakuDensity = next) }
                                }
                            },
                        )
                        SettingsSliderRow(
                            title = "字号",
                            valueLabel = formatPct(s.danmakuFontScale),
                            normalizedValue = normalizedSliderValue(s.danmakuFontScale, 0.8f, 1.4f),
                            enabled = s.danmakuEnabled,
                            onNormalizedChange = { norm ->
                                val next = quantizedSliderValue(norm, 0.8f, 1.4f)
                                if (abs(next - s.danmakuFontScale) >= 0.001f) {
                                    set { it.copy(danmakuFontScale = next) }
                                }
                            },
                        )
                        SettingsSliderRow(
                            title = "不透明度",
                            valueLabel = formatPct(s.danmakuOpacity),
                            normalizedValue = normalizedSliderValue(s.danmakuOpacity, 0.5f, 1.0f),
                            enabled = s.danmakuEnabled,
                            onNormalizedChange = { norm ->
                                val next = quantizedSliderValue(norm, 0.5f, 1.0f)
                                if (abs(next - s.danmakuOpacity) >= 0.001f) {
                                    set { it.copy(danmakuOpacity = next) }
                                }
                            },
                        )
                        SettingsSliderRow(
                            title = "显示区域",
                            valueLabel = "顶部 ${formatPct(s.danmakuArea)}",
                            normalizedValue = normalizedSliderValue(s.danmakuArea, 0.25f, 1.0f),
                            enabled = s.danmakuEnabled,
                            onNormalizedChange = { norm ->
                                val next = quantizedSliderValue(norm, 0.25f, 1.0f)
                                if (abs(next - s.danmakuArea) >= 0.001f) {
                                    set { it.copy(danmakuArea = next) }
                                }
                            },
                        )
                        SettingsSliderRow(
                            title = "最多行数",
                            valueLabel = danmakuLinesLabel(s.danmakuLines),
                            normalizedValue = DANMAKU_LINES.indexOf(s.danmakuLines).coerceAtLeast(0).toFloat() / DANMAKU_LINES.lastIndex,
                            enabled = s.danmakuEnabled,
                            onNormalizedChange = { norm ->
                                val next = DANMAKU_LINES[(norm * DANMAKU_LINES.lastIndex).roundToInt()]
                                if (next != s.danmakuLines) set { it.copy(danmakuLines = next) }
                            },
                        )

                        PhoneHairlineDivider(Modifier)

                        InlineSwitchRow(
                            title = "字幕",
                            checked = s.subtitlesEnabled,
                            onCheckedChange = { checked -> set { it.copy(subtitlesEnabled = checked) } },
                        )
                        InlineSwitchRow(
                            title = "中英双语",
                            subtitle = "优先展示中英双行对照字幕",
                            checked = s.subtitlesBilingual,
                            enabled = s.subtitlesEnabled,
                            onCheckedChange = { checked -> set { it.copy(subtitlesBilingual = checked) } },
                        )
                        SettingsSliderRow(
                            title = "字幕字号",
                            valueLabel = formatPct(s.subtitleFontScale),
                            normalizedValue = normalizedSliderValue(s.subtitleFontScale, 0.8f, 1.5f),
                            enabled = s.subtitlesEnabled,
                            onNormalizedChange = { norm ->
                                val next = quantizedSliderValue(norm, 0.8f, 1.5f)
                                if (abs(next - s.subtitleFontScale) >= 0.001f) {
                                    set { it.copy(subtitleFontScale = next) }
                                }
                            },
                        )
                    }
                }
            }
        }

        // Group 4: 平台与账号
        item(key = "group-platforms") {
            PhoneSectionGroup(title = "平台与账号") {
                if (Mode.TVBOX !in hidden) {
                    SettingsSwitchRow(
                        icon = PhoneIcons.ShieldCheck,
                        iconTint = Color(0xFF10B981),
                        title = "本机 T3 DEX 引擎（实验）",
                        subtitle = "独立隔离进程运行 JAR 源",
                        checked = s.tvboxLocalT3,
                        onCheckedChange = { checked -> set { it.copy(tvboxLocalT3 = checked) } },
                    )
                    if (s.tvboxLocalT3) {
                        Text(
                            text = "仅支持含 classes.dex 的 JAR，不支持 Python / JS 脚本；请仅启用可信订阅。",
                            style = MaterialTheme.typography.bodySmall.copy(fontSize = 11.5.sp),
                            color = tokens.textTertiary,
                            modifier = Modifier.padding(start = 54.dp, end = 14.dp, bottom = 10.dp),
                        )
                    }
                }

                // Per-platform preferences respecting platformSettingsVisibility
                if (vis.showShortVideoQuality) {
                    PhoneHairlineDivider()
                    SettingsValueRow(
                        icon = PhoneIcons.Play,
                        iconTint = Color(0xFFFE2C55),
                        title = "短视频偏好分辨率",
                        subtitle = shortVideoSettingsHeader(hidden),
                        value = s.preferredQuality.ifEmpty { "自动" },
                        onClick = {
                            set { it.copy(preferredQuality = cycleOption(PHONE_PREFERRED_QUALITIES, it.preferredQuality)) }
                        },
                    )
                }
                if (vis.showShortVideoSkipLive) {
                    PhoneHairlineDivider()
                    SettingsSwitchRow(
                        icon = PhoneIcons.EyeOff,
                        iconTint = Color(0xFFFE2C55),
                        title = "刷视频时跳过直播",
                        checked = s.skipLive,
                        onCheckedChange = { checked -> set { it.copy(skipLive = checked) } },
                    )
                }
                if (vis.showShortVideoQuality) {
                    PhoneHairlineDivider()
                    SettingsValueRow(
                        icon = PhoneIcons.Grid,
                        iconTint = Color(0xFFFE2C55),
                        title = "短视频封面大小",
                        subtitle = "手机上浏览抖音等竖版视频列表时",
                        value = if (vm.shortCoversLarge) "大图（2 列）" else "紧凑（3 列）",
                        onClick = vm::toggleShortCoversSize,
                    )
                }
                if (vis.showDouyinOptions) {
                    LaunchedEffect(Unit) { vm.loadDouyinChannelCatalog() }
                    PhoneHairlineDivider()
                    SettingsSwitchRow(
                        icon = PhoneIcons.Search,
                        iconTint = Color(0xFFFE2C55),
                        title = "隐藏抖音热搜",
                        checked = s.hideDouyinHot,
                        onCheckedChange = { hide -> set { it.copy(hideDouyinHot = hide) } },
                    )
                    vm.douyinChannelCatalog.forEach { tab ->
                        PhoneHairlineDivider()
                        SettingsSwitchRow(
                            icon = PhoneIcons.Star,
                            iconTint = Color(0xFFFE2C55),
                            title = "抖音「${tab.title}」栏目",
                            checked = tab.id !in s.hiddenDouyinChannels,
                            onCheckedChange = { vm.toggleDouyinChannel(tab.id) },
                        )
                    }
                    if (s.douyinPickTabs.isNotEmpty()) {
                        PhoneHairlineDivider()
                        SettingsValueRow(
                            icon = PhoneIcons.Star,
                            iconTint = Color(0xFFFE2C55),
                            title = stringResource(R.string.pick_tabs_manage),
                            value = stringResource(if (picksExpanded) R.string.pick_tabs_collapse else R.string.pick_tabs_expand),
                            onClick = { picksExpanded = !picksExpanded },
                        )
                        if (picksExpanded) {
                            PhoneHairlineDivider()
                            SettingsValueRow(
                                icon = PhoneIcons.Star,
                                iconTint = Color(0xFFFE2C55),
                                title = stringResource(R.string.pick_tabs_reset),
                                value = "",
                                onClick = { set { it.copy(hiddenDouyinPickTabs = emptyList()) } },
                            )
                            s.douyinPickTabs.forEach { tab ->
                                PhoneHairlineDivider()
                                SettingsSwitchRow(
                                    icon = PhoneIcons.Star,
                                    iconTint = Color(0xFFFE2C55),
                                    title = tab.label,
                                    checked = tab.pickId !in s.hiddenDouyinPickTabs,
                                    onCheckedChange = { vm.toggleDouyinPickTab(tab.pickId) },
                                )
                            }
                        }
                    }
                }
                if (vis.showTikTokRegion) {
                    PhoneHairlineDivider()
                    SettingsValueRow(
                        icon = PhoneIcons.Globe,
                        iconTint = Color(0xFF008A82),
                        title = "TikTok 地区",
                        value = s.tiktokRegion,
                        onClick = {
                            set { it.copy(tiktokRegion = cycleOption(PHONE_TIKTOK_REGIONS, it.tiktokRegion)) }
                        },
                    )
                }
                if (Mode.HONGGUO !in hidden) {
                    PhoneHairlineDivider()
                    SettingsValueRow(
                        icon = PhoneIcons.Play,
                        iconTint = Color(0xFFFF4D3D),
                        title = "红果偏好分辨率",
                        value = if (s.hongguoResolution == 0) "自动" else "${s.hongguoResolution}p",
                        onClick = {
                            set { it.copy(hongguoResolution = cycleOption(PHONE_HONGGUO_RESOLUTIONS, it.hongguoResolution)) }
                        },
                    )
                }
                if (Mode.BILI !in hidden) {
                    PhoneHairlineDivider()
                    SettingsValueRow(
                        icon = PhoneIcons.Headphones,
                        iconTint = Color(0xFFFB7299),
                        title = "B 站默认最高音质",
                        value = biliAudioTierLabel(s.biliAudioQuality),
                        onClick = {
                            set { it.copy(biliAudioQuality = nextBiliAudioTier(it.biliAudioQuality)) }
                        },
                    )
                }

                // Expandable 平台显隐与分组
                PhoneHairlineDivider()
                val visChevronRotation by animateFloatAsState(
                    targetValue = if (visibilityExpanded) 180f else 0f,
                    animationSpec = tween(180),
                    label = "visibilityChevron",
                )
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clickable(role = Role.Button) { visibilityExpanded = !visibilityExpanded }
                        .padding(horizontal = 14.dp, vertical = 12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    SettingsIconBadge(icon = PhoneIcons.Grid, tint = Color(0xFF6366F1))
                    Text(
                        text = "平台显隐与分组",
                        style = MaterialTheme.typography.bodyMedium.copy(
                            fontSize = 15.sp,
                            fontWeight = FontWeight.Medium,
                        ),
                        color = tokens.textPrimary,
                        modifier = Modifier.weight(1f),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = "$visibleModeCount/${allModes.size}",
                        style = MaterialTheme.typography.bodySmall.copy(fontSize = 13.sp),
                        color = tokens.textSecondary,
                    )
                    PhoneIcon(
                        icon = PhoneIcons.ChevronDown,
                        modifier = Modifier
                            .size(16.dp)
                            .rotate(visChevronRotation),
                        tint = tokens.textTertiary,
                    )
                }
                AnimatedVisibility(
                    visible = visibilityExpanded,
                    enter = expandVertically(tween(200)) + fadeIn(tween(160)),
                    exit = shrinkVertically(tween(180)) + fadeOut(tween(120)),
                ) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = 14.dp, end = 14.dp, bottom = 12.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        InlineSwitchRow(
                            title = "后续新增平台默认隐藏",
                            subtitle = "新版本增加平台时保持隐藏，按需手动开启",
                            checked = s.newModesDisabled,
                            onCheckedChange = { checked -> set { it.copy(newModesDisabled = checked) } },
                        )
                        ModeGroup.entries.forEach { group ->
                            val groupModes = group.modes(vm.modes)
                            if (groupModes.isEmpty()) return@forEach
                            Text(
                                text = group.title,
                                style = MaterialTheme.typography.labelSmall.copy(
                                    fontSize = 12.sp,
                                    fontWeight = FontWeight.SemiBold,
                                ),
                                color = tokens.textTertiary,
                                modifier = Modifier.padding(top = 4.dp),
                            )
                            groupModes.forEach { m ->
                                val enabled = m !in hidden
                                val info = vm.modeInfo(m)
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(MyDouyinRadius.tile))
                                        .background(tokens.surfaceElevated)
                                        .clickable(role = Role.Switch) { vm.toggleModeVisibility(m) }
                                        .padding(horizontal = 12.dp, vertical = 9.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    ModeIcon(
                                        mode = m,
                                        info = info,
                                        apiBaseUrl = apiBaseUrl,
                                        modifier = Modifier
                                            .size(24.dp)
                                            .clip(RoundedCornerShape(6.dp)),
                                    )
                                    Column(modifier = Modifier.weight(1f)) {
                                        Text(
                                            text = info.label,
                                            style = MaterialTheme.typography.bodyMedium.copy(
                                                fontSize = 14.sp,
                                                fontWeight = FontWeight.Medium,
                                            ),
                                            color = if (enabled) tokens.textPrimary else tokens.textSecondary,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                        Text(
                                            text = info.name,
                                            style = MaterialTheme.typography.labelSmall.copy(fontSize = 11.5.sp),
                                            color = tokens.textTertiary,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                    PhoneSwitch(
                                        checked = enabled,
                                        onCheckedChange = { vm.toggleModeVisibility(m) },
                                    )
                                }
                            }
                        }
                    }
                }

                // 平台账号 rows
                if (vis.accountModes.isNotEmpty()) {
                    PhoneHairlineDivider()
                    val signedInCount = vis.accountModes.count { m ->
                        val st = vm.auth.modes[m.id]
                        st?.signedIn ?: vm.modeInfo(m).signedIn
                    }
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = 14.dp, end = 14.dp, top = 12.dp, bottom = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            PhoneIcon(PhoneIcons.User, null, Modifier.size(15.dp), tint = tokens.textSecondary)
                            Text(
                                text = "平台账号",
                                style = MaterialTheme.typography.labelLarge.copy(
                                    fontSize = 13.sp,
                                    fontWeight = FontWeight.SemiBold,
                                ),
                                color = tokens.textSecondary,
                            )
                        }
                        Text(
                            text = "$signedInCount/${vis.accountModes.size} 已登录",
                            style = MaterialTheme.typography.labelSmall.copy(fontSize = 12.sp),
                            color = if (signedInCount > 0) tokens.positive else tokens.textTertiary,
                        )
                    }
                    vis.accountModes.forEachIndexed { idx, m ->
                        if (idx > 0) PhoneHairlineDivider(Modifier.padding(start = 52.dp))
                        val st = vm.auth.modes[m.id]
                        val info = vm.modeInfo(m)
                        val signedIn = st?.signedIn ?: info.signedIn
                        val accountText = st?.account?.takeIf { it.isNotBlank() }
                        val (badgeText, badgeColor) = when {
                            signedIn -> "已登录" to tokens.positive
                            m == Mode.LIVE -> "导入 Cookie" to tokens.textSecondary
                            WebLoginSite.forMode(m) != null -> "网页登录" to accent
                            !modeSupportsQrLogin(m, info) -> "导入 / 伴侣" to tokens.textSecondary
                            else -> "扫码登录" to accent
                        }
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clickable(role = Role.Button) {
                                    when {
                                        signedIn -> vm.openAccount(m)
                                        m == Mode.LIVE -> vm.openPhoneRemote()
                                        WebLoginSite.forMode(m) != null -> vm.startLogin(m, preferWeb = true)
                                        !modeSupportsQrLogin(m, info) -> vm.openPhoneRemote(m)
                                        else -> vm.startLogin(m, preferWeb = true)
                                    }
                                }
                                .padding(horizontal = 14.dp, vertical = 11.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            ModeIcon(
                                mode = m,
                                info = info,
                                apiBaseUrl = apiBaseUrl,
                                modifier = Modifier
                                    .size(26.dp)
                                    .clip(RoundedCornerShape(7.dp)),
                            )
                            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(1.dp)) {
                                Text(
                                    text = info.label,
                                    style = MaterialTheme.typography.bodyMedium.copy(
                                        fontSize = 14.5.sp,
                                        fontWeight = FontWeight.Medium,
                                    ),
                                    color = tokens.textPrimary,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                if (signedIn && accountText != null) {
                                    Text(
                                        text = accountText,
                                        style = MaterialTheme.typography.labelSmall.copy(fontSize = 12.sp),
                                        color = tokens.textSecondary,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                            Text(
                                text = badgeText,
                                style = MaterialTheme.typography.labelSmall.copy(
                                    fontSize = 11.5.sp,
                                    fontWeight = FontWeight.Medium,
                                ),
                                color = badgeColor,
                                maxLines = 1,
                                modifier = Modifier
                                    .clip(RoundedCornerShape(MyDouyinRadius.badge))
                                    .background(badgeColor.copy(alpha = if (tokens.isDark) 0.18f else 0.12f))
                                    .padding(horizontal = 8.dp, vertical = 3.dp),
                            )
                            PhoneIcon(
                                icon = PhoneIcons.ChevronRight,
                                modifier = Modifier.size(15.dp),
                                tint = tokens.textTertiary,
                            )
                        }
                    }
                }
            }
        }

        // Group 5: 关于与诊断
        item(key = "group-about") {
            PhoneSectionGroup(title = "关于与诊断") {
                SettingsValueRow(
                    icon = PhoneIcons.Settings,
                    iconTint = Color(0xFF64748B),
                    title = "当前版本",
                    value = appVersionLine(),
                    showChevron = false,
                    onClick = vm::checkUpdate,
                )
                PhoneHairlineDivider()
                val updateColor = when (vm.update) {
                    is UpdateUi.Found, is UpdateUi.Downloading, is UpdateUi.Ready -> accent
                    is UpdateUi.Latest -> tokens.positive
                    is UpdateUi.Failed -> tokens.danger
                    else -> tokens.textSecondary
                }
                SettingsValueRow(
                    icon = PhoneIcons.Refresh,
                    iconTint = accent,
                    title = "检查更新",
                    value = phoneUpdateLabel(vm.update),
                    valueColor = updateColor,
                    onClick = vm::checkUpdate,
                )
                PhoneHairlineDivider()
                SettingsValueRow(
                    icon = PhoneIcons.Sliders,
                    iconTint = Color(0xFF0A84FF),
                    title = "诊断信息",
                    value = "查看与复制",
                    onClick = vm::openDiagnostics,
                )
            }
        }
    }
}

@Composable
private fun PhoneUpdateCard(
    vm: AppViewModel,
    u: UpdateUi,
    release: TvUpdate,
) {
    val tokens = MyDouyinColors.current
    val accent = LocalAccent.current
    val notesScroll = rememberScrollState()
    PhoneCard(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(MyDouyinRadius.group),
        containerColor = accent.copy(alpha = if (tokens.isDark) 0.14f else 0.08f),
        borderColor = accent.copy(alpha = 0.34f),
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                SettingsIconBadge(icon = PhoneIcons.Download, tint = accent)
                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(
                        text = "新版本 ${release.latest}",
                        style = MaterialTheme.typography.titleMedium.copy(
                            fontSize = 16.sp,
                            fontWeight = FontWeight.Bold,
                        ),
                        color = tokens.textPrimary,
                    )
                    Text(
                        text = "当前版本 ${release.current} · 覆盖安装保留全部数据",
                        style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.sp),
                        color = tokens.textSecondary,
                    )
                }
            }

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(max = 180.dp)
                    .clip(RoundedCornerShape(MyDouyinRadius.tile))
                    .background(tokens.surface.copy(alpha = if (tokens.isDark) 0.78f else 0.92f))
                    .border(1.dp, tokens.hairline, RoundedCornerShape(MyDouyinRadius.tile))
                    .verticalScroll(notesScroll)
                    .padding(12.dp),
            ) {
                Text(
                    text = plainNotes(release.notes).ifEmpty { "这个版本没有更新说明" },
                    style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.5.sp, lineHeight = 18.sp),
                    color = tokens.textSecondary,
                )
            }

            when (u) {
                is UpdateUi.Downloading -> {
                    val fraction = if (u.total > 0) (u.done.toFloat() / u.total).coerceIn(0f, 1f) else 0f
                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(6.dp)
                                .clip(CircleShape)
                                .background(tokens.hairlineStrong),
                        ) {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth(fraction)
                                    .fillMaxHeight()
                                    .clip(CircleShape)
                                    .background(accent),
                            )
                        }
                        Text(
                            text = if (u.total > 0) {
                                "${(fraction * 100).toInt()}% · ${formatMb(u.done)} / ${formatMb(u.total)}"
                            } else {
                                "已下载 ${formatMb(u.done)}"
                            },
                            style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.sp),
                            color = tokens.textSecondary,
                        )
                    }
                }
                is UpdateUi.Ready -> when {
                    u.installing -> Text(
                        text = "正在校验并写入系统安装程序…",
                        style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.5.sp),
                        color = tokens.textSecondary,
                    )
                    u.needsPermission -> Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(
                            text = "系统尚未允许 JuStream 安装应用：可点「去允许安装」开启权限；若找不到开关，可点「直接尝试安装」。",
                            style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.5.sp),
                            color = tokens.textSecondary,
                        )
                        if (u.path.isNotBlank()) {
                            Text(
                                text = "安装包路径：${u.path}",
                                style = MaterialTheme.typography.labelSmall.copy(fontSize = 11.sp),
                                color = tokens.textTertiary,
                            )
                        }
                    }
                }
                is UpdateUi.Failed -> Text(
                    text = u.message,
                    style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.5.sp),
                    color = tokens.danger,
                )
                else -> Unit
            }

            if (u is UpdateUi.Ready && u.needsPermission && !u.installing) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    if (!u.permissionAttempted) {
                        PhonePrimaryButton(
                            label = "去允许安装",
                            onClick = vm::allowInstalls,
                            modifier = Modifier.weight(1f),
                            height = 40.dp,
                        )
                        PhoneSecondaryButton(
                            label = "直接尝试安装",
                            onClick = { vm.installUpdate(force = true) },
                            modifier = Modifier.weight(1f),
                            height = 40.dp,
                        )
                    } else {
                        PhoneSecondaryButton(
                            label = "去允许安装",
                            onClick = vm::allowInstalls,
                            modifier = Modifier.weight(1f),
                            height = 40.dp,
                        )
                        PhonePrimaryButton(
                            label = "直接尝试安装",
                            onClick = { vm.installUpdate(force = true) },
                            modifier = Modifier.weight(1f),
                            height = 40.dp,
                        )
                    }
                }
            } else {
                when (u) {
                    is UpdateUi.Downloading -> PhoneSecondaryButton(
                        label = "取消下载",
                        onClick = vm::cancelUpdate,
                        modifier = Modifier.fillMaxWidth(),
                        height = 40.dp,
                    )
                    is UpdateUi.Ready -> if (u.installing) {
                        PhoneSecondaryButton(
                            label = "准备安装中…",
                            onClick = {},
                            modifier = Modifier.fillMaxWidth(),
                            height = 40.dp,
                        )
                    } else {
                        PhonePrimaryButton(
                            label = "安装",
                            onClick = { vm.installUpdate() },
                            modifier = Modifier.fillMaxWidth(),
                            leadingIcon = PhoneIcons.Download,
                            height = 40.dp,
                        )
                    }
                    is UpdateUi.Failed -> PhonePrimaryButton(
                        label = "重试下载",
                        onClick = vm::downloadUpdate,
                        modifier = Modifier.fillMaxWidth(),
                        leadingIcon = PhoneIcons.Refresh,
                        height = 40.dp,
                    )
                    else -> PhonePrimaryButton(
                        label = "下载并安装",
                        onClick = vm::downloadUpdate,
                        modifier = Modifier.fillMaxWidth(),
                        leadingIcon = PhoneIcons.Download,
                        height = 40.dp,
                    )
                }
            }
        }
    }
}

private data class SampleDanmakuLine(
    val text: String,
    val alignment: TextAlign,
    val color: Color,
)

private val SAMPLE_DANMAKU_LINES = listOf(
    SampleDanmakuLine("原生硬解开 4K 真的丝滑，完全不掉帧", TextAlign.Start, Color.White),
    SampleDanmakuLine("前方高能名场面！弹幕护体", TextAlign.Center, Color(0xFF7DD3FC)),
    SampleDanmakuLine("这个转场构图太高级了", TextAlign.End, Color.White),
    SampleDanmakuLine("暗色影院配双语字幕太舒服了", TextAlign.Start, Color(0xFFFDE68A)),
    SampleDanmakuLine("已一键三连，下期继续！", TextAlign.End, Color.White),
)

/** 148dp live dark cinema stage reflecting danmaku size/opacity/density/area and bilingual subtitles. */
@Composable
private fun DanmakuCinemaPreview(settings: TvSettings) {
    val areaFraction = settings.danmakuArea.coerceIn(0.25f, 1f)
    val opacity = settings.danmakuOpacity.coerceIn(0.2f, 1f)
    val areaTracks = when {
        areaFraction <= 0.30f -> 2
        areaFraction <= 0.45f -> 3
        areaFraction <= 0.72f -> 4
        else -> 5
    }
    val maxTracks = if (settings.danmakuLines > 0) minOf(areaTracks, settings.danmakuLines) else areaTracks
    val visibleCount = (maxTracks * settings.danmakuDensity.coerceIn(0.1f, 1f))
        .roundToInt()
        .coerceIn(1, SAMPLE_DANMAKU_LINES.size)
    val lineSpacing = (8f - settings.danmakuDensity.coerceIn(0.3f, 1f) * 5f).coerceIn(2f, 7f).dp
    val danmakuFontSp = (11.5f * settings.danmakuFontScale.coerceIn(0.8f, 1.4f)).sp
    val enSubtitleSp = (10f * settings.subtitleFontScale.coerceIn(0.8f, 1.5f)).sp
    val zhSubtitleSp = (12f * settings.subtitleFontScale.coerceIn(0.8f, 1.5f)).sp
    val danmakuShadow = remember {
        Shadow(color = Color.Black.copy(alpha = 0.88f), offset = Offset(0f, 1f), blurRadius = 2.5f)
    }

    Box(
        modifier = Modifier
            .fillMaxWidth()
            .height(148.dp)
            .clip(RoundedCornerShape(MyDouyinRadius.card))
            .background(
                Brush.linearGradient(
                    colors = listOf(
                        CinemaColors.panel,
                        Color(0xFF131A2A),
                        CinemaColors.panel,
                    ),
                ),
            )
            .border(1.dp, CinemaColors.hairline, RoundedCornerShape(MyDouyinRadius.card))
            .clipToBounds(),
    ) {
        if (settings.danmakuEnabled) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .fillMaxHeight(areaFraction)
                    .background(Color.White.copy(alpha = 0.04f))
                    .clipToBounds(),
            ) {
                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(horizontal = 10.dp, vertical = 6.dp),
                    verticalArrangement = Arrangement.spacedBy(lineSpacing),
                ) {
                    SAMPLE_DANMAKU_LINES.take(visibleCount).forEach { sample ->
                        Text(
                            text = sample.text,
                            style = TextStyle(
                                fontSize = danmakuFontSp,
                                fontWeight = FontWeight.Medium,
                                color = sample.color.copy(alpha = opacity),
                                textAlign = sample.alignment,
                                shadow = danmakuShadow,
                            ),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
                Box(
                    modifier = Modifier
                        .align(Alignment.BottomCenter)
                        .fillMaxWidth()
                        .height(1.dp)
                        .background(Color.White.copy(alpha = 0.16f)),
                )
            }
        }

        Text(
            text = if (settings.danmakuEnabled) "实时预览 · 区域 ${formatPct(areaFraction)}" else "实时预览 · 影院画幅",
            style = MaterialTheme.typography.labelSmall.copy(fontSize = 10.5.sp),
            color = Color.White.copy(alpha = 0.82f),
            modifier = Modifier
                .align(Alignment.TopEnd)
                .padding(8.dp)
                .clip(RoundedCornerShape(MyDouyinRadius.badge))
                .background(Color.Black.copy(alpha = 0.56f))
                .padding(horizontal = 7.dp, vertical = 2.dp),
        )

        if (!settings.danmakuEnabled && !settings.subtitlesEnabled) {
            Text(
                text = "弹幕与字幕均已关闭",
                style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.5.sp),
                color = CinemaColors.textSecondary,
                modifier = Modifier.align(Alignment.Center),
            )
        }

        if (settings.subtitlesEnabled) {
            Column(
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .padding(horizontal = 12.dp, vertical = 8.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .background(Color.Black.copy(alpha = 0.64f))
                    .padding(horizontal = 10.dp, vertical = 5.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                if (settings.subtitlesBilingual) {
                    Text(
                        text = "Hardware decode keeps 4K playback effortless.",
                        style = TextStyle(
                            fontSize = enSubtitleSp,
                            color = Color(0xE6DCDCE6),
                            textAlign = TextAlign.Center,
                        ),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                Text(
                    text = "原生硬解让 4K 播放保持极低功耗与丝滑帧率",
                    style = TextStyle(
                        fontSize = zhSubtitleSp,
                        fontWeight = FontWeight.SemiBold,
                        color = Color.White,
                        textAlign = TextAlign.Center,
                    ),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Composable
private fun SettingsIconBadge(
    icon: ImageVector,
    tint: Color,
) {
    val tokens = MyDouyinColors.current
    Box(
        modifier = Modifier
            .size(28.dp)
            .clip(RoundedCornerShape(8.dp))
            .background(tint.copy(alpha = if (tokens.isDark) 0.22f else 0.13f)),
        contentAlignment = Alignment.Center,
    ) {
        PhoneIcon(icon = icon, modifier = Modifier.size(16.dp), tint = tint)
    }
}

@Composable
private fun SettingsValueRow(
    icon: ImageVector,
    iconTint: Color,
    title: String,
    value: String,
    subtitle: String? = null,
    valueColor: Color = MyDouyinColors.current.textSecondary,
    showChevron: Boolean = true,
    onClick: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        SettingsIconBadge(icon = icon, tint = iconTint)
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                text = title,
                style = MaterialTheme.typography.bodyMedium.copy(
                    fontSize = 15.sp,
                    fontWeight = FontWeight.Medium,
                ),
                color = tokens.textPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (subtitle != null) {
                Text(
                    text = subtitle,
                    style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.sp),
                    color = tokens.textSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        Text(
            text = value,
            style = MaterialTheme.typography.bodySmall.copy(fontSize = 13.5.sp),
            color = valueColor,
            textAlign = TextAlign.End,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.widthIn(max = if (showChevron) 156.dp else 184.dp),
        )
        if (showChevron) {
            PhoneIcon(
                icon = PhoneIcons.ChevronRight,
                modifier = Modifier.size(15.dp),
                tint = tokens.textTertiary,
            )
        }
    }
}

@Composable
private fun SettingsSwitchRow(
    icon: ImageVector,
    iconTint: Color,
    title: String,
    checked: Boolean,
    subtitle: String? = null,
    onCheckedChange: (Boolean) -> Unit,
) {
    val tokens = MyDouyinColors.current
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(role = Role.Switch) { onCheckedChange(!checked) }
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        SettingsIconBadge(icon = icon, tint = iconTint)
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                text = title,
                style = MaterialTheme.typography.bodyMedium.copy(
                    fontSize = 15.sp,
                    fontWeight = FontWeight.Medium,
                ),
                color = tokens.textPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (subtitle != null) {
                Text(
                    text = subtitle,
                    style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.sp),
                    color = tokens.textSecondary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        PhoneSwitch(checked = checked, onCheckedChange = onCheckedChange)
    }
}

@Composable
private fun InlineSwitchRow(
    title: String,
    checked: Boolean,
    subtitle: String? = null,
    enabled: Boolean = true,
    onCheckedChange: (Boolean) -> Unit,
) {
    val tokens = MyDouyinColors.current
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .alpha(if (enabled) 1f else 0.45f)
            .clip(RoundedCornerShape(MyDouyinRadius.tile))
            .then(
                if (enabled) Modifier.clickable(role = Role.Switch) { onCheckedChange(!checked) } else Modifier,
            )
            .padding(vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(1.dp)) {
            Text(
                text = title,
                style = MaterialTheme.typography.bodyMedium.copy(
                    fontSize = 14.5.sp,
                    fontWeight = FontWeight.Medium,
                ),
                color = tokens.textPrimary,
            )
            if (subtitle != null) {
                Text(
                    text = subtitle,
                    style = MaterialTheme.typography.bodySmall.copy(fontSize = 12.sp),
                    color = tokens.textSecondary,
                )
            }
        }
        PhoneSwitch(
            checked = checked,
            onCheckedChange = { if (enabled) onCheckedChange(it) },
        )
    }
}

@Composable
private fun SettingsSliderRow(
    title: String,
    valueLabel: String,
    normalizedValue: Float,
    enabled: Boolean = true,
    onNormalizedChange: (Float) -> Unit,
) {
    val tokens = MyDouyinColors.current
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .alpha(if (enabled) 1f else 0.42f),
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = title,
                style = MaterialTheme.typography.bodySmall.copy(
                    fontSize = 13.5.sp,
                    fontWeight = FontWeight.Medium,
                ),
                color = tokens.textPrimary,
            )
            Text(
                text = valueLabel,
                style = MaterialTheme.typography.labelMedium.copy(
                    fontSize = 12.5.sp,
                    fontWeight = FontWeight.SemiBold,
                ),
                color = tokens.textSecondary,
            )
        }
        PhoneSlider(
            value = normalizedValue,
            onValueChange = { if (enabled) onNormalizedChange(it) },
        )
    }
}
