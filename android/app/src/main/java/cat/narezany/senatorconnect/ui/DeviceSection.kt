package cat.narezany.senatorconnect.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import cat.narezany.senatorconnect.R
import cat.narezany.senatorconnect.data.Profile
import cat.narezany.senatorconnect.vm.ConnectionState
import cat.narezany.senatorconnect.vm.DeviceUiState

@Composable
fun DeviceSection(
    slot: String,
    title: String,
    expanded: Boolean,
    onToggle: () -> Unit,
    state: DeviceUiState,
    onPairClick: () -> Unit,
    onEditAddress: () -> Unit,
    onUnpair: () -> Unit,
    onOpenConsole: () -> Unit,
    onRetry: () -> Unit,
    onRequestPower: (String) -> Unit,
) {
    var pendingPower by rememberSaveable { mutableStateOf<String?>(null) }
    var confirmUnpair by rememberSaveable { mutableStateOf(false) }

    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(16.dp),
        color = MaterialTheme.colorScheme.surface,
    ) {
        Column(Modifier.fillMaxWidth()) {
            SectionHeader(
                title = title,
                profile = state.profile,
                connection = state.connection,
                expanded = expanded,
                onToggle = onToggle,
            )
            if (expanded) {
                Column(
                    modifier = Modifier.padding(start = 12.dp, end = 12.dp, bottom = 12.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    val profile = state.profile
                    if (profile == null) {
                        NotPairedContent(onPairClick)
                    } else {
                        PairedContent(
                            state = state,
                            profile = profile,
                            onEditAddress = onEditAddress,
                            onUnpair = { confirmUnpair = true },
                            onOpenConsole = onOpenConsole,
                            onRetry = onRetry,
                            onPowerClick = { pendingPower = it },
                        )
                    }
                }
            }
        }
    }

    pendingPower?.let { action ->
        ConfirmDialog(
            title = powerTitle(slot, action),
            text = stringResource(R.string.confirm_power_text),
            confirmLabel = powerActionLabel(action),
            onConfirm = {
                pendingPower = null
                onRequestPower(action)
            },
            onDismiss = { pendingPower = null },
        )
    }

    if (confirmUnpair) {
        ConfirmDialog(
            title = stringResource(R.string.confirm_unpair_title),
            text = stringResource(R.string.confirm_unpair_text),
            confirmLabel = stringResource(R.string.action_unpair),
            onConfirm = {
                confirmUnpair = false
                onUnpair()
            },
            onDismiss = { confirmUnpair = false },
        )
    }
}

@Composable
private fun SectionHeader(
    title: String,
    profile: Profile?,
    connection: ConnectionState,
    expanded: Boolean,
    onToggle: () -> Unit,
) {
    val (statusLabel, statusColor) = statusOf(connection)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onToggle)
            .padding(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
            Text(
                text = if (profile == null) stringResource(R.string.status_not_paired)
                else "${profile.name} · ${profile.host}:${profile.port}",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        StatusPill(statusLabel, statusColor)
        Spacer(Modifier.width(8.dp))
        Text(
            text = if (expanded) "▾" else "▸",
            style = MaterialTheme.typography.titleMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun statusOf(connection: ConnectionState): Pair<String, Color> = when (connection) {
    ConnectionState.NotPaired -> stringResource(R.string.status_not_paired) to StatusColors.Muted
    ConnectionState.Connecting -> stringResource(R.string.status_connecting) to StatusColors.Warn
    is ConnectionState.Online -> stringResource(R.string.status_online) to StatusColors.Online
    is ConnectionState.Offline -> stringResource(R.string.status_offline) to StatusColors.Offline
    is ConnectionState.Backoff ->
        stringResource(R.string.status_backoff, connection.seconds) to StatusColors.Warn
}

@Composable
private fun NotPairedContent(onPairClick: () -> Unit) {
    Text(
        text = stringResource(R.string.not_paired_hint),
        style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
    Button(onClick = onPairClick) {
        Text(stringResource(R.string.action_pair))
    }
}

@Composable
private fun PairedContent(
    state: DeviceUiState,
    profile: Profile,
    onEditAddress: () -> Unit,
    onUnpair: () -> Unit,
    onOpenConsole: () -> Unit,
    onRetry: () -> Unit,
    onPowerClick: (String) -> Unit,
) {
    val connection = state.connection
    val online = connection as? ConnectionState.Online

    when (connection) {
        is ConnectionState.Offline -> {
            Text(
                text = connection.reason,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error,
            )
            TextButton(onClick = onRetry) { Text(stringResource(R.string.action_retry)) }
        }
        is ConnectionState.Backoff -> {
            connection.reason?.let { reason ->
                Text(
                    text = reason,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error,
                )
            }
        }
        else -> Unit
    }

    if (online != null) {
        val metrics = online.metrics
        if (metrics != null) {
            MetricsGrid(metrics)
            val updated = online.lastMetricsAtMs
            if (updated != null) {
                Text(
                    text = stringResource(R.string.metrics_updated, Formatters.timeOfDay(updated)),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        } else {
            Text(
                text = stringResource(R.string.metrics_waiting),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        online.metricsError?.let { error ->
            Text(error, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
        }
    }

    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Button(onClick = onOpenConsole, modifier = Modifier.weight(1f)) {
            Text(stringResource(R.string.action_console), maxLines = 1)
        }
        OutlinedButton(onClick = onEditAddress, modifier = Modifier.weight(1f)) {
            Text(stringResource(R.string.action_edit_address), maxLines = 1)
        }
        OutlinedButton(onClick = onUnpair, modifier = Modifier.weight(1f)) {
            Text(stringResource(R.string.action_unpair), maxLines = 1)
        }
    }

    if (state.powerBusyAction != null) {
        Text(
            text = stringResource(R.string.power_in_progress),
            style = MaterialTheme.typography.bodySmall,
            color = StatusColors.Warn,
        )
    }
    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        POWER_ACTIONS.forEach { action ->
            val enabled = online != null &&
                action in online.actions &&
                state.powerBusyAction == null
            OutlinedButton(
                onClick = { onPowerClick(action) },
                enabled = enabled,
                contentPadding = PaddingValues(horizontal = 6.dp, vertical = 8.dp),
                modifier = Modifier.weight(1f),
            ) {
                Text(
                    text = powerActionLabel(action),
                    style = MaterialTheme.typography.labelMedium,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }
    }
}

private val POWER_ACTIONS = listOf("reboot", "shutdown", "sleep")

@Composable
private fun powerActionLabel(action: String): String = stringResource(
    when (action) {
        "reboot" -> R.string.action_reboot
        "shutdown" -> R.string.action_shutdown
        else -> R.string.action_sleep
    },
)

@Composable
private fun powerTitle(slot: String, action: String): String {
    val isLaptop = slot == Profile.SLOT_LAPTOP
    val res = when (action) {
        "reboot" -> if (isLaptop) R.string.confirm_reboot_laptop else R.string.confirm_reboot_title
        "shutdown" -> if (isLaptop) R.string.confirm_shutdown_laptop else R.string.confirm_shutdown_title
        else -> if (isLaptop) R.string.confirm_sleep_laptop else R.string.confirm_sleep_title
    }
    return stringResource(res)
}
