package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.SourceEntry
import dev.margbug.mydouyin.tv.core.TvboxSources
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.hasBuiltinCineFlow
import dev.margbug.mydouyin.tv.ui.normalizedSubscriptions
import dev.margbug.mydouyin.tv.ui.validateSubscriptionUrl
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinRadius
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePrimaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSectionGroup
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography

/** One section of the source list: its wire kind (`sub`) and the entries. */
internal data class SourceGroup(val title: String, val kind: String, val entries: List<SourceEntry>)

internal fun sourceGroups(s: TvboxSources): List<SourceGroup> = listOf(
    SourceGroup("订阅源", "sub", normalizedSubscriptions(s)),
).filter { it.entries.isNotEmpty() }

/**
 * MyTV's subscription sources as phone rows (iOS 片库 › 影视源): tap activates a subscription,
 * long-press or trash deletes it after confirmation, and 「+ 添加订阅」 opens [AddSourceSheet].
 */
internal fun LazyListScope.phoneSourceItems(
    vm: AppViewModel,
    @Suppress("UNUSED_PARAMETER") inBrowse: Boolean,
    onAdd: () -> Unit,
    onDelete: (SourceEntry, String) -> Unit,
) {
    when (val s = vm.sources) {
        Load.Loading -> item(key = "sources-loading") { SourcesHint("正在读取影视源…") }
        is Load.Failed -> item(key = "sources-error") {
            SourcesHint(s.error.message.ifEmpty { "读取影视源失败" }, actionLabel = "重试", onAction = vm::refreshSources)
        }
        is Load.Ready -> {
            val groups = sourceGroups(s.value)
            if (groups.isEmpty()) {
                item(key = "sources-empty") { SourcesHint("还没有影视源：添加 TVBox 订阅源") }
            }
            groups.forEach { group ->
                item(key = "sources-${group.kind}") {
                    PhoneSectionGroup(title = "${group.title} · ${group.entries.size}", modifier = Modifier.padding(horizontal = 16.dp)) {
                        group.entries.forEachIndexed { i, entry ->
                            BrowseSourceRow(
                                entry = entry,
                                kind = group.kind,
                                onClick = { if (!entry.active) vm.activateSource(entry.id) },
                                onDelete = { onDelete(entry, group.kind) },
                            )
                            if (i < group.entries.lastIndex) PhoneHairlineDivider(Modifier.padding(start = 62.dp))
                        }
                    }
                }
            }
        }
    }
    val readySources = (vm.sources as? Load.Ready)?.value
    item(key = "sources-add") {
        Column(
            Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (readySources != null && !hasBuiltinCineFlow(readySources)) {
                PhoneSecondaryButton(
                    label = "添加 CineFlow 内置源",
                    onClick = vm::addBuiltinCineFlowSource,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            PhonePrimaryButton(label = "+ 添加订阅", onClick = onAdd, modifier = Modifier.fillMaxWidth())
        }
    }
}

@Composable
private fun SourcesHint(text: String, actionLabel: String? = null, onAction: () -> Unit = {}) {
    Column(
        Modifier.fillMaxWidth().padding(horizontal = 24.dp, vertical = 20.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        PhoneText(text, style = PhoneTypography.caption, color = MyDouyinColors.current.textSecondary)
        if (actionLabel != null) PhoneSecondaryButton(label = actionLabel, onClick = onAction, height = 34.dp)
    }
}

/** The whole source manager as one list, for MyTV's 片源 channel and the library's 影视源 tab. */
@Composable
internal fun PhoneSourcesList(vm: AppViewModel, inBrowse: Boolean, bottomPadding: Dp) {
    var adding by rememberSaveable { mutableStateOf(false) }
    var deleting by remember { mutableStateOf<Pair<SourceEntry, String>?>(null) }
    LaunchedEffect(Unit) { vm.refreshSources() }
    LazyColumn(
        Modifier.fillMaxSize(),
        contentPadding = PaddingValues(top = 12.dp, bottom = bottomPadding),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        phoneSourceItems(vm, inBrowse, onAdd = { adding = true }, onDelete = { entry, kind -> deleting = entry to kind })
    }
    if (adding) AddSourceSheet(vm) { adding = false }
    deleting?.let { (entry, kind) ->
        PhoneConfirmSheet(
            title = "删除「${entry.name.ifBlank { entry.url }}」？",
            message = "删除后需要重新添加才能使用。",
            onConfirm = { vm.deleteSource(entry.id, kind) },
        ) { deleting = null }
    }
}

/** A destructive yes/no question as a small sheet (iOS's destructive alert). */
@Composable
internal fun PhoneConfirmSheet(title: String, message: String, onConfirm: () -> Unit, confirmLabel: String = "删除", onDismiss: () -> Unit) {
    PhoneRootSheet { PhoneBottomSheet(onDismiss = onDismiss) {
        val sheet = this
        Column(Modifier.fillMaxWidth().padding(20.dp).navigationBarsPadding(), verticalArrangement = Arrangement.spacedBy(14.dp)) {
            PhoneText(title, style = PhoneTypography.sheetTitle)
            if (message.isNotEmpty()) PhoneText(message, style = PhoneTypography.caption, color = MyDouyinColors.current.textSecondary)
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                PhoneSecondaryButton(label = "取消", onClick = { sheet.dismiss() }, modifier = Modifier.weight(1f))
                PhonePrimaryButton(
                    label = confirmLabel,
                    onClick = { sheet.dismiss(onConfirm) },
                    modifier = Modifier.weight(1f),
                    accent = MyDouyinColors.current.danger,
                )
            }
        }
    } }
}

/** Adds a TVBox subscription (`POST /api/v1/tvbox/sources`). */
@Composable
internal fun AddSourceSheet(vm: AppViewModel, onDismiss: () -> Unit) {
    val tokens = MyDouyinColors.current
    var name by rememberSaveable { mutableStateOf("") }
    var url by rememberSaveable { mutableStateOf("") }
    var userAgent by rememberSaveable { mutableStateOf("") }
    var submitting by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    PhoneRootSheet { PhoneBottomSheet(onDismiss = onDismiss) {
        val sheet = this
        Column(
            Modifier.fillMaxWidth().imePadding().navigationBarsPadding().padding(horizontal = 20.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            PhoneText("添加 TVBox 订阅", style = PhoneTypography.sheetTitle)
            SheetField(name, { name = it }, "名称（可留空）")
            SheetField(url, { url = it }, "TVBox / 影视仓订阅 JSON 地址", keyboard = KeyboardType.Uri)
            SheetField(userAgent, { userAgent = it }, "User-Agent（选填，留空使用默认）")
            if (error.isNotEmpty()) PhoneText(error, style = PhoneTypography.caption, color = tokens.danger)
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                PhoneSecondaryButton(label = "取消", onClick = { sheet.dismiss() }, modifier = Modifier.weight(1f))
                PhonePrimaryButton(
                    label = if (submitting) "添加中…" else "添加",
                    onClick = {
                        if (submitting) return@PhonePrimaryButton
                        val validationError = validateSubscriptionUrl(url, requireHttpScheme = true)
                        if (validationError != null) {
                            error = validationError
                            return@PhonePrimaryButton
                        }
                        submitting = true
                        error = ""
                        vm.addSource(
                            kind = "sub",
                            name = name,
                            url = url,
                            userAgent = userAgent,
                            onError = { error = it; submitting = false },
                            onDone = { submitting = false; sheet.dismiss() },
                        )
                    },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    } }
}

@Composable
internal fun SheetField(
    value: String,
    onChange: (String) -> Unit,
    placeholder: String,
    keyboard: KeyboardType = KeyboardType.Text,
    secret: Boolean = false,
    minHeight: Dp = 44.dp,
    singleLine: Boolean = true,
) {
    val tokens = MyDouyinColors.current
    BasicTextField(
        value = value,
        onValueChange = onChange,
        singleLine = singleLine,
        textStyle = PhoneTypography.body.copy(color = tokens.textPrimary),
        cursorBrush = SolidColor(tokens.textPrimary),
        keyboardOptions = KeyboardOptions(keyboardType = keyboard, autoCorrectEnabled = false),
        visualTransformation = if (secret) PasswordVisualTransformation() else VisualTransformation.None,
        modifier = Modifier.fillMaxWidth(),
        decorationBox = { inner ->
            Box(
                Modifier.fillMaxWidth().height(if (singleLine) minHeight else minHeight.coerceAtLeast(120.dp))
                    .clip(RoundedCornerShape(MyDouyinRadius.control))
                    .background(tokens.surface)
                    .border(1.dp, tokens.hairlineStrong, RoundedCornerShape(MyDouyinRadius.control))
                    .padding(horizontal = 14.dp, vertical = 12.dp),
                contentAlignment = if (singleLine) Alignment.CenterStart else Alignment.TopStart,
            ) {
                if (value.isEmpty()) PhoneText(placeholder, style = PhoneTypography.body, color = tokens.textTertiary, maxLines = if (singleLine) 1 else 3)
                inner()
            }
        },
    )
}
