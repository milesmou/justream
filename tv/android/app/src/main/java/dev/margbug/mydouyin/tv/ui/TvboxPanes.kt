package dev.margbug.mydouyin.tv.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.SourceEntry
import dev.margbug.mydouyin.tv.ui.theme.Glyph
import dev.margbug.mydouyin.tv.ui.theme.GlyphIcon
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.TvColors

@Composable
internal fun LocalT3Setting(vm: AppViewModel) {
    val enabled = vm.settings.tvboxLocalT3
    SettingRow(
        label = "允许电视本机解析 T3 源（实验）",
        value = if (enabled) "开" else "关",
        valueColor = if (enabled) LocalAccent.current else TvColors.textDim,
    ) { vm.updateSettings { it.copy(tvboxLocalT3 = !it.tvboxLocalT3) } }
    Text(
        "电脑关机、未配对或桌面引擎不可用时，由这台设备下载并运行订阅代码，只支持含 classes.dex 的 JAR，不支持 Python 或 JS 脚本。请仅使用可信订阅。",
        style = MaterialTheme.typography.bodySmall,
        color = TvColors.textDim,
    )
}

@Composable
internal fun T3Diagnostics(local: List<String>, skipped: List<String>) {
    if (local.isNotEmpty()) {
        Text("本机可解析 · " + local.joinToString("、", limit = 6, truncated = "等"), style = MaterialTheme.typography.bodySmall, color = LocalAccent.current)
    }
    if (skipped.isNotEmpty()) {
        Text("本机已跳过 · " + skipped.joinToString("、", limit = 6, truncated = "等"), style = MaterialTheme.typography.bodySmall, color = TvColors.textDim)
    }
}

/** Subscriptions, disks and live sources. Supports both phone push and inline adding with custom User-Agent. */
@Composable
fun SourcesPane(vm: AppViewModel) {
    val isTv = LocalIsTv.current
    var addFormOpen by rememberSaveable { mutableStateOf(false) }
    var addKind by rememberSaveable { mutableStateOf("sub") }
    var addName by rememberSaveable { mutableStateOf("") }
    var addUrl by rememberSaveable { mutableStateOf("") }
    var addUserAgent by rememberSaveable { mutableStateOf("") }
    var addError by rememberSaveable { mutableStateOf("") }
    var submitting by rememberSaveable { mutableStateOf(false) }

    Column(Modifier.fillMaxSize().imePadding().padding(top = 8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("片源管理", style = MaterialTheme.typography.headlineSmall, color = TvColors.text)
            Spacer(Modifier.width(16.dp))
            if (isTv) {
                KeyHint("OK", "启用")
                Spacer(Modifier.width(12.dp))
                KeyHint("长按 OK", "删除")
            } else Text("长按删除", style = MaterialTheme.typography.labelSmall, color = TvColors.textDim)
        }
        when (val s = vm.sources) {
            Load.Loading -> StatusMessage("加载中…")
            is Load.Failed -> ErrorPane(vm, s.error, retry = vm::refreshSources)
            is Load.Ready -> LazyColumn(Modifier.fillMaxSize().focusRestorer(), verticalArrangement = Arrangement.spacedBy(18.dp), contentPadding = PaddingValues(top = 16.dp, bottom = 120.dp)) {
                item {
                    val hasBuiltin = s.value.subscriptions.any { it.url.equals(BUILTIN_CINEFLOW_URL, ignoreCase = true) }
                    Row(
                        modifier = if (isTv) Modifier else Modifier.horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        PillButton("用手机添加订阅", vm::openPhoneRemote, selected = true, leading = Glyph.Phone)
                        if (!hasBuiltin) {
                            PillButton("添加 CineFlow 内置源", vm::addBuiltinCineFlowSource)
                        }
                        PillButton(
                            if (addFormOpen) "收起添加表单" else "添加订阅",
                            {
                                addFormOpen = !addFormOpen
                                addError = ""
                            },
                            selected = addFormOpen,
                        )
                    }
                }
                if (addFormOpen) {
                    item {
                        AddSourceForm(
                            kind = addKind,
                            name = addName,
                            url = addUrl,
                            userAgent = addUserAgent,
                            error = addError,
                            submitting = submitting,
                            onKindChange = {
                                addKind = it
                                addError = ""
                            },
                            onNameChange = {
                                addName = it
                                addError = ""
                            },
                            onUrlChange = {
                                addUrl = it
                                addError = ""
                            },
                            onUserAgentChange = {
                                addUserAgent = it
                                addError = ""
                            },
                            onSubmit = {
                                if (submitting) return@AddSourceForm
                                val cleanUrl = addUrl.trim()
                                if (cleanUrl.isEmpty()) {
                                    addError = "请填写片源地址"
                                    return@AddSourceForm
                                }
                                submitting = true
                                addError = ""
                                vm.addSource(
                                    kind = addKind,
                                    name = addName,
                                    url = cleanUrl,
                                    userAgent = addUserAgent,
                                    onError = { msg ->
                                        submitting = false
                                        addError = msg
                                    },
                                    onDone = {
                                        submitting = false
                                        addName = ""
                                        addUrl = ""
                                        addUserAgent = ""
                                        addError = ""
                                        addFormOpen = false
                                    },
                                )
                            },
                            onCancel = {
                                addFormOpen = false
                                addError = ""
                            },
                        )
                    }
                }
                item { SourceRow("订阅", "sub", s.value.subscriptions, s.value.activeSubId, vm) { vm.activateSource(it.id) } }
                item(key = "tvbox-local-t3") {
                    LocalT3Setting(vm)
                    if (vm.settings.tvboxLocalT3) T3Diagnostics(s.value.localType3, s.value.skippedType3)
                }
                if (!vm.settings.tvboxLocalT3 && s.value.skippedType3.isNotEmpty()) item {
                    val names = s.value.skippedType3
                    Text(
                        "已跳过 ${names.size} 个安卓源（type-3）：${names.take(6).joinToString("、")}${if (names.size > 6) " 等" else ""}。" +
                            "打开上面的「允许电视本机解析 T3 源」后，其中含 classes.dex 的 JAR 源可在本机运行；Python / JS 源暂不支持本机解析，请换用 DEX、CMS 或 T4 片源。",
                        style = MaterialTheme.typography.bodySmall,
                        color = TvColors.textDim,
                    )
                }
                item {
                    Text(
                        if (s.value.tmdbKey.isEmpty()) "TMDB Key 未设置：海报与评分来自片源本身" else "TMDB 已启用",
                        style = MaterialTheme.typography.bodySmall,
                        color = TvColors.textDim,
                    )
                }
            }
        }
    }
}

@Composable
private fun AddSourceForm(
    kind: String,
    name: String,
    url: String,
    userAgent: String,
    error: String,
    submitting: Boolean,
    onKindChange: (String) -> Unit,
    onNameChange: (String) -> Unit,
    onUrlChange: (String) -> Unit,
    onUserAgentChange: (String) -> Unit,
    onSubmit: () -> Unit,
    onCancel: () -> Unit,
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(TvColors.surface, RoundedCornerShape(14.dp))
            .padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text(
            "添加 TVBox 订阅",
            style = MaterialTheme.typography.titleMedium,
            color = TvColors.text,
        )
        SourceInputField(
            label = "名称（选填）",
            value = name,
            placeholder = "例如：家用订阅",
            onValueChange = onNameChange,
        )
        SourceInputField(
            label = "地址",
            value = url,
            placeholder = "https://...",
            keyboardType = KeyboardType.Uri,
            onValueChange = onUrlChange,
        )
        SourceInputField(
            label = "User-Agent（选填）",
            value = userAgent,
            placeholder = "例如：AptvPlayer/1.4.10（留空使用默认）",
            imeAction = ImeAction.Done,
            onDone = onSubmit,
            onValueChange = onUserAgentChange,
        )
        if (error.isNotEmpty()) {
            Text(error, color = TvColors.danger, style = MaterialTheme.typography.bodySmall)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            PillButton(
                text = if (submitting) "添加中…" else "添加订阅",
                onClick = onSubmit,
                selected = true,
            )
            PillButton("取消", onCancel)
        }
    }
}

@Composable
internal fun SourceInputField(
    label: String,
    value: String,
    placeholder: String,
    keyboardType: KeyboardType = KeyboardType.Text,
    imeAction: ImeAction = ImeAction.Next,
    onDone: (() -> Unit)? = null,
    onValueChange: (String) -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(label, style = MaterialTheme.typography.labelSmall, color = TvColors.textDim)
        SystemInputField(
            value = value,
            onValueChange = onValueChange,
            placeholder = placeholder,
            keyboardType = keyboardType,
            imeAction = imeAction,
            onSubmit = onDone,
        )
    }
}

@Composable
private fun SourceRow(title: String, kind: String, list: List<SourceEntry>, activeId: String, vm: AppViewModel, onOpen: (SourceEntry) -> Unit) {
    val accent = LocalAccent.current
    Column {
        SectionTitle("$title · ${list.size}")
        if (list.isEmpty()) {
            Text("还没有$title", style = MaterialTheme.typography.bodySmall, color = TvColors.textFaint)
            return@Column
        }
        LazyRow(horizontalArrangement = Arrangement.spacedBy(12.dp), contentPadding = PaddingValues(6.dp), modifier = Modifier.focusRestorer()) {
            itemsIndexed(list, key = { i, src -> "${src.id}:$i" }) { _, src ->
                val active = src.active || src.id == activeId
                TvSurface(
                    onClick = { onOpen(src) },
                    onLongClick = { vm.deleteSource(src.id, src.kind.ifEmpty { kind }) },
                    modifier = Modifier.size(width = 236.dp, height = 84.dp),
                    shape = RoundedCornerShape(14.dp),
                ) {
                    Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            if (active) GlyphIcon(Glyph.Check, accent, size = 15.dp)
                            Text(
                                src.name.ifEmpty { src.id },
                                style = MaterialTheme.typography.titleSmall,
                                color = TvColors.text,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f, fill = false),
                            )
                            if (src.userAgent.isNotEmpty()) {
                                Text(
                                    "自定义 UA",
                                    style = MaterialTheme.typography.labelSmall,
                                    color = accent,
                                    maxLines = 1,
                                    modifier = Modifier
                                        .background(accent.copy(alpha = 0.16f), RoundedCornerShape(6.dp))
                                        .padding(horizontal = 6.dp, vertical = 1.dp),
                                )
                            }
                        }
                        Text(src.url, style = MaterialTheme.typography.labelSmall, color = TvColors.textDim, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        }
    }
}
