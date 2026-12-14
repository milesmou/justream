package dev.margbug.mydouyin.tv.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.Episode
import kotlinx.serialization.json.JsonPrimitive

internal val Episode.issueNumber: Int?
    get() = (extra["tvIssue"] as? JsonPrimitive)?.content?.toIntOrNull()
internal val Episode.isVarietyCut: Boolean
    get() = (extra["tvCut"] as? JsonPrimitive)?.content == "true"
private val Episode.edition: String
    get() = (extra["tvEdition"] as? JsonPrimitive)?.content ?: title

@OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)
@Composable
internal fun IssuePicker(
    episodes: List<Episode>,
    index: Int,
    focusTick: Int? = null,
    onPick: (Episode) -> Unit,
) {
    val mains = remember(episodes) { episodes.filterNot { it.isVarietyCut }.groupBy { it.issueNumber } }
    val current = episodes.firstOrNull { it.index == index } ?: episodes.first()
    val issue = current.issueNumber
    val parts = mains[issue].orEmpty()
    val cuts = episodes.filter { it.isVarietyCut && (it.issueNumber == issue || it.issueNumber == 0) }
    var expanded by remember(index) { mutableStateOf(current.isVarietyCut) }
    val isTv = LocalIsTv.current
    val focus = remember { FocusRequester() }
    val position = mains.keys.indexOf(issue).coerceAtLeast(0)
    val list = rememberLazyListState(initialFirstVisibleItemIndex = position)
    LaunchedEffect(index, focusTick) {
        list.scrollToItem(position)
        if (isTv && focusTick != null) {
            repeat(3) {
                withFrameNanos { }
                if (runCatching { focus.requestFocus() }.getOrDefault(false)) return@LaunchedEffect
            }
        }
    }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        LazyRow(state = list, horizontalArrangement = Arrangement.spacedBy(8.dp),
            contentPadding = PaddingValues(4.dp), modifier = Modifier.focusRestorer()) {
            items(mains.keys.toList()) { n ->
                PillButton("第${n}期", { onPick(mains.getValue(n).first()) },
                    modifier = if (n == issue || (issue == 0 && n == mains.keys.first())) Modifier.focusRequester(focus) else Modifier,
                    selected = n == issue)
            }
        }
        LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp), contentPadding = PaddingValues(4.dp)) {
            items(parts) { part ->
                PillButton(part.edition, { onPick(part) }, selected = part.index == index)
            }
            if (cuts.isNotEmpty()) item {
                PillButton("纯享", { expanded = !expanded }, selected = expanded || current.isVarietyCut)
            }
        }
        if (expanded) {
            LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp), contentPadding = PaddingValues(4.dp)) {
                items(cuts.sortedBy { it.issueNumber == 0 }) { ep ->
                    val label = if (ep.issueNumber == 0) "其他纯享 · ${ep.edition}" else ep.edition
                    PillButton(label, { onPick(ep) }, selected = ep.index == index)
                }
            }
        }
    }
}
