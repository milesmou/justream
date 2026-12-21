package dev.margbug.mydouyin.tv.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusRestorer
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.core.CompanionPeer
import dev.margbug.mydouyin.tv.ui.theme.TvColors
import java.net.Inet4Address
import java.net.NetworkInterface

sealed interface ManualAddressResult {
    data class Valid(val host: String, val port: Int, val label: String) : ManualAddressResult
    data class Invalid(val message: String) : ManualAddressResult
}

private const val MAX_MANUAL_ADDR_LEN = 64

/**
 * Parses a manually entered desktop address ("192.168.31.88:54321" or "192.168.31.88").
 * Leaving out the port produces port = 0 so the Go core probes UDP 43219 for the live port.
 */
internal fun parseManualCompanionAddress(raw: String): ManualAddressResult {
    var s = raw.trim().replace('：', ':').replace('。', '.')
    for (prefix in listOf("http://", "https://")) {
        if (s.startsWith(prefix, ignoreCase = true)) {
            s = s.substring(prefix.length)
            break
        }
    }
    s = s.trimEnd('/')
    if (s.isEmpty()) {
        return ManualAddressResult.Invalid("请先输入电脑地址，例如 192.168.31.88:54321")
    }

    var hostPart = s
    var port = 0
    if (s.startsWith("[")) {
        val close = s.indexOf(']')
        if (close <= 1) {
            return ManualAddressResult.Invalid("地址格式不对，请填写 IP 或 IP:端口")
        }
        hostPart = s.substring(1, close)
        val rest = s.substring(close + 1)
        if (rest.isNotEmpty()) {
            if (!rest.startsWith(":")) {
                return ManualAddressResult.Invalid("地址格式不对，请填写 IP 或 IP:端口")
            }
            val parsedPort = rest.substring(1).toIntOrNull()
            if (parsedPort == null || parsedPort !in 1..65535) {
                return ManualAddressResult.Invalid("端口请填 1 到 65535 之间的数字")
            }
            port = parsedPort
        }
    } else {
        val colonCount = s.count { it == ':' }
        if (colonCount == 1) {
            val idx = s.indexOf(':')
            hostPart = s.substring(0, idx).trim()
            val portText = s.substring(idx + 1).trim()
            val parsedPort = portText.toIntOrNull()
            if (parsedPort == null || parsedPort !in 1..65535) {
                return ManualAddressResult.Invalid("端口请填 1 到 65535 之间的数字")
            }
            port = parsedPort
        } else if (colonCount > 1) {
            if (!isSimpleIpv6(s)) {
                return ManualAddressResult.Invalid("地址格式不对，请填写 IP 或 IP:端口")
            }
            hostPart = s
        }
    }

    if (hostPart.isEmpty() || hostPart.any { it.isWhitespace() || it == '/' || it == '?' || it == '#' }) {
        return ManualAddressResult.Invalid("地址格式不对，请填写 IP 或 IP:端口")
    }
    if (hostPart.all { it.isDigit() || it == '.' }) {
        if (!isValidIpv4(hostPart)) {
            return ManualAddressResult.Invalid("IP 地址格式不对，应为 4 段数字，例如 192.168.31.88")
        }
    } else if (!isSimpleIpv6(hostPart) && !isValidHostname(hostPart)) {
        return ManualAddressResult.Invalid("地址格式不对，请填写 IP 或 IP:端口")
    }

    val label = if (port > 0) "$hostPart:$port" else hostPart
    return ManualAddressResult.Valid(host = hostPart, port = port, label = label)
}

private fun isValidIpv4(s: String): Boolean {
    val parts = s.split('.')
    if (parts.size != 4) return false
    return parts.all { seg ->
        if (seg.isEmpty() || seg.length > 3) return false
        val n = seg.toIntOrNull() ?: return false
        n in 0..255
    }
}

private fun isSimpleIpv6(s: String): Boolean =
    s.contains(':') && s.all { it in '0'..'9' || it in 'a'..'f' || it in 'A'..'F' || it == ':' }

private fun isValidHostname(s: String): Boolean {
    if (s.startsWith('.') || s.endsWith('.') || s.startsWith('-') || s.endsWith('-')) return false
    return s.all { it.isLetterOrDigit() || it == '.' || it == '-' || it == '_' }
}


internal fun lanPrefixFromIpv4(ip: String): String? {
    if (!isValidIpv4(ip)) return null
    val parts = ip.split('.').map { it.toInt() }
    val isPrivate = parts[0] == 10 ||
        (parts[0] == 192 && parts[1] == 168) ||
        (parts[0] == 172 && parts[1] in 16..31)
    if (!isPrivate) return null
    return "${parts[0]}.${parts[1]}.${parts[2]}."
}

private fun detectLocalLanPrefixes(): List<String> = runCatching {
    val ips = mutableListOf<String>()
    val ifaces = NetworkInterface.getNetworkInterfaces() ?: return emptyList()
    for (ifc in ifaces.toList()) {
        if (!ifc.isUp || ifc.isLoopback || ifc.isPointToPoint) continue
        for (addr in ifc.inetAddresses.toList()) {
            val v4 = addr as? Inet4Address ?: continue
            val host = v4.hostAddress ?: continue
            if (lanPrefixFromIpv4(host) != null) ips += host
        }
    }
    ips.sortedWith(
        compareBy<String>(
            { if (it.startsWith("192.168.")) 0 else if (it.startsWith("10.")) 1 else 2 },
            { it },
        ),
    ).mapNotNull(::lanPrefixFromIpv4).distinct().take(2)
}.getOrDefault(emptyList())

@Composable
internal fun ManualCompanionField(
    value: String,
    onValueChange: (String) -> Unit,
    error: String,
    onError: (String) -> Unit,
    onConfirm: (CompanionPeer) -> Unit,
    onCancel: () -> Unit,
) {
    val prefixes = remember { detectLocalLanPrefixes().ifEmpty { listOf("192.168.") } }
    val fieldFocus = remember { FocusRequester() }

    fun edit(text: String) {
        onError("")
        onValueChange(text.take(MAX_MANUAL_ADDR_LEN))
    }

    fun submit() {
        when (val result = parseManualCompanionAddress(value)) {
            is ManualAddressResult.Invalid -> onError(result.message)
            is ManualAddressResult.Valid -> {
                onError("")
                onConfirm(CompanionPeer(name = result.label, host = result.host, port = result.port))
            }
        }
    }

    LaunchedEffect(Unit) {
        withFrameNanos { }
        runCatching { fieldFocus.requestFocus() }
    }
    BackHandler(onBack = onCancel)

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(TvColors.surface, RoundedCornerShape(14.dp))
            .border(1.dp, TvColors.focusFill, RoundedCornerShape(14.dp))
            .padding(18.dp)
            .focusRestorer(),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Text("手动输入电脑地址", style = MaterialTheme.typography.titleMedium, color = TvColors.text)
        Text(
            "填写电脑「设置 › 客厅伴侣服务」里显示的 IP:端口（如 192.168.31.88:54321），也可只填 IP 自动查端口。",
            style = MaterialTheme.typography.bodySmall,
            color = TvColors.textDim,
        )
        SystemInputField(
            value = value,
            onValueChange = ::edit,
            placeholder = "例如 ${prefixes.first()}88:54321",
            modifier = Modifier.focusRequester(fieldFocus),
            keyboardType = KeyboardType.Uri,
            imeAction = ImeAction.Go,
            onSubmit = ::submit,
        )
        if (error.isNotEmpty()) {
            Text(error, color = TvColors.danger, style = MaterialTheme.typography.bodySmall)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            Text("快捷填入", style = MaterialTheme.typography.labelMedium, color = TvColors.textDim)
            prefixes.forEach { prefix ->
                PillButton(prefix, { edit(prefix) })
            }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            PillButton("清空", { edit("") })
            PillButton("下一步：输入配对码", ::submit, selected = true)
            PillButton("取消", onCancel)
        }
    }
}
