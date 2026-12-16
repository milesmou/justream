package dev.margbug.mydouyin.tv.ui.phone

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.Mode
import androidx.compose.ui.text.input.ImeAction
import dev.margbug.mydouyin.tv.ui.PillButton
import dev.margbug.mydouyin.tv.ui.SystemInputField
import dev.margbug.mydouyin.tv.ui.searchResultItems
import dev.margbug.mydouyin.tv.ui.renderAsGrid
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.ErrorPane
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.ModeGroup
import dev.margbug.mydouyin.tv.ui.StatusMessage
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinRadius
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneCard
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIconButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSectionGroup
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSegmentedControl
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.designsystem.modeAccentFor
import dev.margbug.mydouyin.tv.ui.modeSupportsSearch
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.valueOrNull
import kotlinx.coroutines.launch

@Composable
internal fun PhoneSearchScreen(vm: AppViewModel) {
    val tokens = MyDouyinColors.current
    val state = vm.search
    val locked = state.lockedMode
    val lockedInfo = locked?.let { vm.modeInfo(it) }
    val keyboard = LocalSoftwareKeyboardController.current
    val focus = LocalFocusManager.current
    val activeAccent = locked?.let { modeAccentFor(it, lockedInfo, tokens.isDark) } ?: LocalAccent.current
    val visibleModes = remember(vm.hiddenModes, vm.modes) {
        ModeGroup.visibleModes(vm.hiddenModes, vm.modes).filter { modeSupportsSearch(it, vm.modeInfo(it)) }
    }

    // A plugin declaring `ai_search` also answers plain-words questions (iOS 「搜索 / AI 找片」).
    val aiCapable = locked != null && lockedInfo?.capabilities?.any { it.equals("ai_search", ignoreCase = true) } == true
    var aiMode by rememberSaveable(locked?.id) { mutableStateOf(false) }
    val aiActive = aiCapable && aiMode
    var menu by remember { mutableStateOf<CardMenuTarget?>(null) }
    val hotModes = remember(visibleModes) { HotSearchModes.filter { it in visibleModes } }
    val hotByMode = remember { mutableStateMapOf<Mode, List<String>>() }
    LaunchedEffect(locked == null, hotModes) {
        if (locked != null) return@LaunchedEffect
        val c = vm.client ?: return@LaunchedEffect
        hotModes.filter { it !in hotByMode }.forEach { m ->
            launch { hotByMode[m] = runCatching { c.suggest("", m).hot }.getOrDefault(emptyList()) }
        }
    }

    BackHandler(enabled = locked != null) { vm.exitModeSearch() }

    fun submit(word: String, allSources: Boolean = locked == null) {
        val trimmed = word.trim()
        if (trimmed.isEmpty()) return
        if (trimmed != state.text) vm.setSearchText(trimmed)
        if (aiActive) vm.aiSearch(locked, trimmed) else vm.submitSearch(trimmed, allSources = allSources)
        keyboard?.hide()
        focus.clearFocus()
    }

    BoxWithConstraints(Modifier.fillMaxSize().imePadding().padding(horizontal = 10.dp, vertical = 6.dp)) {
        val wide = maxWidth >= 760.dp && maxHeight >= 250.dp
        val controls: @Composable () -> Unit = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    if (lockedInfo != null) {
                        PhoneIconButton(PhoneIcons.ArrowLeft, "返回", { vm.exitModeSearch() }, size = 40.dp)
                    }
                    SystemInputField(
                        value = state.text,
                        onValueChange = vm::setSearchText,
                        placeholder = if (lockedInfo == null) "搜索视频、剧集或作者" else "搜索 ${lockedInfo.label}",
                        modifier = Modifier.weight(1f),
                        imeAction = ImeAction.Search,
                        onSubmit = { submit(state.text) },
                    )
                    if (!wide) PillButton("搜索", { submit(state.text) }, selected = true)
                }
                if (wide) {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        PillButton("搜索", { submit(state.text) }, selected = true)
                        PillButton("清空", vm::clearInput)
                    }
                }
                // Horizontal platform scope chip strip
                val chipRowState = rememberLazyListState()
                val clearVisible = !wide && state.text.isNotEmpty()
                LaunchedEffect(locked, visibleModes, clearVisible) {
                    val targetIndex = if (locked == null) 0 else {
                        val idx = visibleModes.indexOf(locked)
                        if (idx >= 0) idx + (if (clearVisible) 2 else 1) else 0
                    }
                    val layout = chipRowState.layoutInfo
                    val item = layout.visibleItemsInfo.firstOrNull { it.index == targetIndex }
                    if (item == null || item.offset < 0 || item.offset + item.size > layout.viewportEndOffset) {
                        chipRowState.scrollToItem(targetIndex)
                    }
                }
                LazyRow(
                    state = chipRowState,
                    contentPadding = PaddingValues(vertical = 2.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (clearVisible) item(key = "clear") { PillButton("清空", vm::clearInput) }
                    item(key = "scope-all") {
                        PillButton(
                            text = "全部",
                            selected = locked == null,
                            onClick = {
                                val query = state.text.trim().ifEmpty { state.submission?.query.orEmpty() }
                                val alreadyGlobal = locked == null && (
                                    query.isEmpty() ||
                                        (state.submission?.mode == null && state.submission?.query == query)
                                    )
                                if (!alreadyGlobal) {
                                    vm.openGlobalSearch()
                                    if (query.isNotEmpty()) {
                                        if (vm.search.text != query) vm.setSearchText(query)
                                        vm.submitSearch(query, allSources = true)
                                        keyboard?.hide()
                                        focus.clearFocus()
                                    }
                                }
                            },
                        )
                    }
                    items(visibleModes, key = { it.id }) { m ->
                        val info = vm.modeInfo(m)
                        PillButton(
                            text = info.label,
                            selected = locked == m,
                            onClick = {
                                if (locked != m) {
                                    val prevQuery = state.text.trim().ifEmpty { state.submission?.query.orEmpty() }
                                    val hadSubmission = state.submission != null
                                    vm.openModeSearch(m)
                                    if (prevQuery.isNotEmpty()) {
                                        vm.setSearchText(prevQuery)
                                        if (hadSubmission) {
                                            vm.submitSearch(prevQuery, allSources = false)
                                            keyboard?.hide()
                                            focus.clearFocus()
                                        }
                                    }
                                }
                            },
                        )
                    }
                }

                if (aiCapable) {
                    PhoneSegmentedControl(
                        items = listOf(false, true),
                        selected = aiMode,
                        label = { if (it) "AI 找片" else "搜索" },
                        onSelect = {
                            aiMode = it
                            if (!it) vm.clearAiSearch()
                        },
                        modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 10.dp),
                    )
                }
            }
        }
        val results: @Composable () -> Unit = {
            BoxWithConstraints(Modifier.fillMaxSize()) {
                val availableWidth = maxWidth
                val listState = rememberLazyListState()
                val submission = state.submission
                val ready = submission?.load?.valueOrNull
                val primaryGridSection = remember(submission?.mode, ready) {
                    if (submission?.mode == null) null
                    else ready?.sections?.lastOrNull { it.renderAsGrid(singleMode = true) && it.nextCursor.isNotEmpty() }
                }
                if (primaryGridSection != null) {
                    LaunchedEffect(
                        listState,
                        primaryGridSection.sectionKey,
                        primaryGridSection.nextCursor,
                        primaryGridSection.items.size,
                    ) {
                        snapshotFlow {
                            val layout = listState.layoutInfo
                            val total = layout.totalItemsCount
                            val last = layout.visibleItemsInfo.lastOrNull()?.index
                            last != null && total > 0 && last >= total - 3
                        }.collect { nearEnd ->
                            if (nearEnd) vm.loadMoreSearch(primaryGridSection)
                        }
                    }
                }

                LazyColumn(
                    state = listState,
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(top = 12.dp, bottom = phoneListBottomPadding()),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    if (aiActive) {
                        phoneAiSearchItems(vm, locked, activeAccent, availableWidth) { menu = it }
                    } else if (submission == null) {
                        if (state.text.isBlank()) {
                            val recent = state.suggest.recent.distinct()
                            // 全部 shows each hot-search platform's top five; one platform shows its whole list.
                            val previews = if (locked == null) hotModes.mapNotNull { m -> hotByMode[m]?.takeIf { it.isNotEmpty() }?.let { m to it.take(5) } } else emptyList()
                            val hot = if (locked == null) emptyList() else state.suggest.hot.distinct()
                            previews.forEach { (m, words) ->
                                item(key = "idle-hot:${m.id}") {
                                    HotTrendsSection(
                                        title = "${vm.modeInfo(m).label}热搜",
                                        words = words,
                                        accent = modeAccentFor(m, vm.modeInfo(m), tokens.isDark),
                                        onPick = { word ->
                                            vm.openModeSearch(m)
                                            vm.setSearchText(word)
                                            vm.submitSearch(word, allSources = false)
                                            keyboard?.hide()
                                            focus.clearFocus()
                                        },
                                        actionLabel = "查看全部",
                                        onAction = { vm.openModeSearch(m) },
                                    )
                                }
                            }
                            if (recent.isNotEmpty()) {
                                item(key = "idle-recent") {
                                    RecentSearchSection(
                                        words = recent,
                                        onPick = { submit(it) },
                                        onDelete = vm::deleteRecent,
                                        onClearAll = { vm.deleteRecent("") },
                                    )
                                }
                            }
                            if (hot.isNotEmpty()) {
                                item(key = "idle-hot") {
                                    HotTrendsSection(
                                        title = "${lockedInfo?.label.orEmpty()}热搜榜",
                                        words = hot,
                                        accent = activeAccent,
                                        onPick = { submit(it) },
                                    )
                                }
                            }
                            if (recent.isEmpty() && hot.isEmpty() && previews.isEmpty()) {
                                item(key = "idle-empty") {
                                    StatusMessage(
                                        if (lockedInfo != null) "输入关键词搜索 ${lockedInfo.label}" else "输入关键词搜索全平台内容",
                                    )
                                }
                            }
                        } else {
                            val suggestions = state.suggest.suggestions.distinct()
                            if (suggestions.isNotEmpty()) {
                                item(key = "typing-suggestions") {
                                    SuggestionsSection(
                                        words = suggestions,
                                        onPick = { submit(it) },
                                    )
                                }
                            } else {
                                item(key = "typing-direct") {
                                    PhoneSectionGroup(
                                        modifier = Modifier.padding(horizontal = 16.dp),
                                    ) {
                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .clickable(role = Role.Button) { submit(state.text) }
                                                .padding(horizontal = 14.dp, vertical = 13.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                                        ) {
                                            PhoneIcon(
                                                icon = PhoneIcons.Search,
                                                contentDescription = null,
                                                modifier = Modifier.size(16.dp),
                                                tint = activeAccent,
                                            )
                                            Text(
                                                text = "搜索「${state.text.trim()}」",
                                                style = MaterialTheme.typography.bodyMedium.copy(
                                                    fontSize = 14.5.sp,
                                                    fontWeight = FontWeight.Medium,
                                                ),
                                                color = tokens.textPrimary,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                                modifier = Modifier.weight(1f),
                                            )
                                            PhoneIcon(
                                                icon = PhoneIcons.ArrowUpRight,
                                                contentDescription = null,
                                                modifier = Modifier.size(16.dp),
                                                tint = tokens.textTertiary,
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    } else {
                        when (val result = submission.load) {
                            Load.Loading -> item(key = "res-loading") {
                                StatusMessage("正在搜索「${submission.query}」…")
                            }
                            is Load.Failed -> item(key = "res-error") {
                                ErrorPane(vm, result.error, retry = vm::retrySearch)
                            }
                            is Load.Ready -> searchResultItems(vm, submission, result.value, availableWidth, isTv = false) { menu = it }
                        }
                    }
                }
            }
        }
        if (wide) {
            Row(Modifier.fillMaxSize(), horizontalArrangement = Arrangement.spacedBy(20.dp)) {
                Column(Modifier.width(288.dp)) { controls() }
                Box(Modifier.weight(1f)) { results() }
            }
        } else {
            Column(Modifier.fillMaxSize()) {
                controls()
                Box(Modifier.weight(1f)) { results() }
            }
        }
    }
    menu?.let { PhoneCardActionSheet(vm, it) { menu = null } }
}

/** Built-in platforms whose core adapter has a hot-search list (`Hot` in internal/core). */
private val HotSearchModes = listOf(Mode.DOUYIN, Mode.BILI, Mode.HONGGUO, Mode.RENREN, Mode.XIMALAYA)

@Composable
private fun RecentSearchSection(
    words: List<String>,
    onPick: (String) -> Unit,
    onDelete: (String) -> Unit,
    onClearAll: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 4.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "最近搜索",
                style = MaterialTheme.typography.labelLarge.copy(
                    fontSize = 13.sp,
                    fontWeight = FontWeight.SemiBold,
                ),
                color = tokens.textSecondary,
            )
            Row(
                modifier = Modifier
                    .clip(CircleShape)
                    .clickable(role = Role.Button, onClick = onClearAll)
                    .padding(horizontal = 6.dp, vertical = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                PhoneIcon(
                    icon = PhoneIcons.Trash,
                    contentDescription = null,
                    modifier = Modifier.size(13.dp),
                    tint = tokens.textTertiary,
                )
                Text(
                    text = "清空",
                    style = MaterialTheme.typography.labelMedium.copy(fontSize = 12.5.sp),
                    color = tokens.textTertiary,
                )
            }
        }

        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            words.forEach { word ->
                Row(
                    modifier = Modifier
                        .height(32.dp)
                        .clip(CircleShape)
                        .background(tokens.surface)
                        .border(1.dp, tokens.hairline, CircleShape)
                        .clickable(role = Role.Button) { onPick(word) }
                        .padding(start = 12.dp, end = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Text(
                        text = word,
                        style = MaterialTheme.typography.labelMedium.copy(fontSize = 13.sp),
                        color = tokens.textPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    Box(
                        modifier = Modifier
                            .size(22.dp)
                            .clip(CircleShape)
                            .semantics { contentDescription = "删除最近搜索 $word" }
                            .clickable(role = Role.Button) { onDelete(word) },
                        contentAlignment = Alignment.Center,
                    ) {
                        PhoneIcon(
                            icon = PhoneIcons.Close,
                            contentDescription = null,
                            modifier = Modifier.size(12.dp),
                            tint = tokens.textTertiary,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun HotTrendsSection(
    title: String,
    words: List<String>,
    accent: Color,
    onPick: (String) -> Unit,
    actionLabel: String? = null,
    onAction: () -> Unit = {},
) {
    val tokens = MyDouyinColors.current
    PhoneSectionGroup(
        title = title,
        modifier = Modifier.padding(horizontal = 16.dp),
        trailingHeader = actionLabel?.let {
            {
                PhoneText(
                    it,
                    Modifier.clip(CircleShape).clickable(role = Role.Button, onClick = onAction).padding(horizontal = 6.dp, vertical = 2.dp),
                    style = PhoneTypography.meta.copy(fontWeight = FontWeight.Medium),
                    color = accent,
                    maxLines = 1,
                )
            }
        },
    ) {
        words.forEachIndexed { index, word ->
            val topRank = index < 3
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clickable(role = Role.Button) { onPick(word) }
                    .padding(horizontal = 14.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Text(
                    text = "${index + 1}",
                    style = MaterialTheme.typography.labelLarge.copy(
                        fontSize = 14.sp,
                        fontWeight = if (topRank) FontWeight.Bold else FontWeight.Medium,
                        fontFeatureSettings = "tnum",
                    ),
                    color = if (topRank) accent else tokens.textTertiary,
                    modifier = Modifier.width(24.dp),
                )
                Text(
                    text = word,
                    style = MaterialTheme.typography.bodyMedium.copy(
                        fontSize = 14.5.sp,
                        fontWeight = if (topRank) FontWeight.Medium else FontWeight.Normal,
                    ),
                    color = tokens.textPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                PhoneIcon(
                    icon = PhoneIcons.ArrowUpRight,
                    contentDescription = null,
                    modifier = Modifier.size(15.dp),
                    tint = tokens.textTertiary,
                )
            }
            if (index < words.lastIndex) {
                PhoneHairlineDivider(Modifier.padding(start = 48.dp))
            }
        }
    }
}

@Composable
private fun SuggestionsSection(
    words: List<String>,
    onPick: (String) -> Unit,
) {
    val tokens = MyDouyinColors.current
    PhoneSectionGroup(
        title = "猜你想搜",
        modifier = Modifier.padding(horizontal = 16.dp),
    ) {
        words.forEachIndexed { index, word ->
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clickable(role = Role.Button) { onPick(word) }
                    .padding(horizontal = 14.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                PhoneIcon(
                    icon = PhoneIcons.Search,
                    contentDescription = null,
                    modifier = Modifier.size(15.dp),
                    tint = tokens.textTertiary,
                )
                Text(
                    text = word,
                    style = MaterialTheme.typography.bodyMedium.copy(fontSize = 14.5.sp),
                    color = tokens.textPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                PhoneIcon(
                    icon = PhoneIcons.ArrowUpRight,
                    contentDescription = null,
                    modifier = Modifier.size(15.dp),
                    tint = tokens.textTertiary,
                )
            }
            if (index < words.lastIndex) {
                PhoneHairlineDivider(Modifier.padding(start = 39.dp))
            }
        }
    }
}

/** The plugin's AI answer above the titles it found (iOS `SearchAIAnswerCell`). */
@Composable
private fun SearchAIAnswerCell(answer: String, label: String, accent: Color) {
    PhoneCard(Modifier.fillMaxWidth().padding(horizontal = 16.dp), shape = RoundedCornerShape(MyDouyinRadius.control)) {
        Column(Modifier.padding(horizontal = 16.dp, vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            PhoneText("AI 找片 · $label", style = PhoneTypography.badge, color = accent)
            PhoneText(answer, style = PhoneTypography.body)
        }
    }
}

/** 「AI 找片」 results: the question's state, the answer, and the titles as the platform's cards. */
private fun LazyListScope.phoneAiSearchItems(
    vm: AppViewModel,
    mode: Mode,
    accent: Color,
    availableWidth: Dp,
    onLongPress: (CardMenuTarget) -> Unit,
) {
    val ui = vm.aiSearchUi?.takeIf { it.mode == mode }
    val label = vm.modeInfo(mode).label
    when (val load = ui?.load) {
        null -> item(key = "ai-idle") { StatusMessage("用一句话描述想看的内容，$label 帮你找片") }
        Load.Loading -> item(key = "ai-loading") { StatusMessage("AI 正在找「${ui.prompt}」…") }
        is Load.Failed -> item(key = "ai-error") { ErrorPane(vm, load.error) { vm.aiSearch(mode, ui.prompt) } }
        is Load.Ready -> {
            val found = load.value
            if (found.answer.isNotBlank()) item(key = "ai-answer") { SearchAIAnswerCell(found.answer, label, accent) }
            if (found.items.isEmpty() && found.answer.isBlank()) {
                item(key = "ai-empty") { StatusMessage("没有找到「${ui.prompt}」相关内容") }
            }
            val style = phoneCardStyleFor(mode, vm.hongguoList, found.items.firstOrNull())
            val contentWidth = (availableWidth - 32.dp).coerceAtLeast(240.dp)
            phoneCardRows(
                vm, "ai-items", style, found.items, phoneGridColumns(style, contentWidth),
                { vm.openCard(it, found.items) },
            ) { onLongPress(CardMenuTarget(it, found.items, null)) }
        }
    }
}
