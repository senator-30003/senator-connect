package cat.narezany.senatorconnect.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import cat.narezany.senatorconnect.R
import cat.narezany.senatorconnect.vm.ConsoleController
import cat.narezany.senatorconnect.vm.ConsoleEntry
import cat.narezany.senatorconnect.vm.ConsoleState

@Composable
fun ConsoleScreen(
    deviceName: String,
    console: ConsoleState,
    onBack: () -> Unit,
    onRun: (String) -> Boolean,
    onTimeout: (Int) -> Unit,
    onClearError: () -> Unit,
) {
    var input by rememberSaveable { mutableStateOf("") }
    val listState = rememberLazyListState()

    LaunchedEffect(console.entries.size, console.running) {
        val itemCount = maxOf(console.entries.size, 1) + if (console.running) 1 else 0
        listState.animateScrollToItem(itemCount - 1)
    }

    val submit = {
        if (!console.running && input.isNotBlank()) {
            if (onRun(input)) input = ""
        }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            TextButton(onClick = onBack) { Text(stringResource(R.string.console_back)) }
            Text(
                text = stringResource(R.string.console_title, deviceName),
                style = MaterialTheme.typography.titleMedium,
                fontWeight = FontWeight.SemiBold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
        }

        ConsoleOutput(
            console = console,
            listState = listState,
            modifier = Modifier.weight(1f).fillMaxWidth(),
        )

        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(
                text = stringResource(R.string.console_timeout),
                style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Spacer(Modifier.width(8.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                ConsoleController.CONSOLE_TIMEOUTS.forEach { timeoutMs ->
                    TimeoutChip(
                        label = stringResource(R.string.console_timeout_value, timeoutMs / 1000),
                        selected = timeoutMs == console.timeoutMs,
                        enabled = !console.running,
                        onClick = { onTimeout(timeoutMs) },
                    )
                }
            }
        }

        if (console.history.isNotEmpty()) {
            Row(
                modifier = Modifier.horizontalScroll(rememberScrollState()),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    text = stringResource(R.string.console_history),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                console.history.reversed().forEach { command ->
                    HistoryChip(
                        command = command,
                        enabled = !console.running,
                        onClick = {
                            input = command
                            onClearError()
                        },
                    )
                }
            }
        }

        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            OutlinedTextField(
                value = input,
                onValueChange = {
                    input = it
                    if (console.inputError != null) onClearError()
                },
                label = { Text(stringResource(R.string.console_input)) },
                singleLine = true,
                enabled = !console.running,
                isError = console.inputError != null,
                supportingText = if (console.inputError != null) {
                    { Text(console.inputError) }
                } else {
                    null
                },
                keyboardOptions = KeyboardOptions(
                    keyboardType = KeyboardType.Ascii,
                    imeAction = ImeAction.Send,
                ),
                keyboardActions = KeyboardActions(onSend = { submit() }),
                modifier = Modifier.weight(1f),
            )
            Button(
                onClick = { submit() },
                enabled = !console.running && input.isNotBlank(),
            ) {
                Text(stringResource(R.string.action_send), maxLines = 1)
            }
        }
    }
}

@Composable
private fun ConsoleOutput(
    console: ConsoleState,
    listState: androidx.compose.foundation.lazy.LazyListState,
    modifier: Modifier = Modifier,
) {
    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(12.dp),
        color = MaterialTheme.colorScheme.surface,
    ) {
        LazyColumn(
            state = listState,
            contentPadding = androidx.compose.foundation.layout.PaddingValues(10.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
            modifier = Modifier.fillMaxSize(),
        ) {
            if (console.entries.isEmpty()) {
                item {
                    Text(
                        text = stringResource(R.string.console_empty),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            items(console.entries) { entry ->
                ConsoleEntryView(entry)
            }
            if (console.running) {
                item {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp)
                        Text(
                            text = stringResource(R.string.console_running),
                            style = MaterialTheme.typography.bodySmall,
                            color = StatusColors.Warn,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun ConsoleEntryView(entry: ConsoleEntry) {
    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Text(
            text = "\$ ${entry.command}",
            fontFamily = FontFamily.Monospace,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.primary,
        )
        val error = entry.error
        val result = entry.result
        when {
            error != null -> Text(
                text = error,
                fontFamily = FontFamily.Monospace,
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error,
            )
            result != null -> {
                if (result.stdout.isNotEmpty()) {
                    Text(
                        text = result.stdout.trimEnd('\n'),
                        fontFamily = FontFamily.Monospace,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                if (result.stderr.isNotEmpty()) {
                    Text(
                        text = result.stderr.trimEnd('\n'),
                        fontFamily = FontFamily.Monospace,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.error,
                    )
                }
                val exitText = stringResource(R.string.console_exit, result.exitCode)
                val durationText = stringResource(R.string.console_duration, result.durationMs)
                val truncatedText = if (result.truncated) stringResource(R.string.console_truncated) else null
                val timedOutText = if (result.timedOut) stringResource(R.string.console_timed_out) else null
                val meta = listOfNotNull(exitText, durationText, truncatedText, timedOutText)
                    .joinToString(" · ")
                Text(
                    text = meta,
                    style = MaterialTheme.typography.labelSmall,
                    color = if (result.timedOut || result.exitCode != 0) StatusColors.Warn else StatusColors.Muted,
                )
            }
        }
    }
}

@Composable
private fun TimeoutChip(label: String, selected: Boolean, enabled: Boolean, onClick: () -> Unit) {
    val background = if (selected) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surfaceVariant
    val foreground = if (selected) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurfaceVariant
    Surface(
        shape = RoundedCornerShape(50),
        color = if (enabled) background else background.copy(alpha = 0.4f),
        contentColor = if (enabled) foreground else foreground.copy(alpha = 0.5f),
        modifier = Modifier.clickable(enabled = enabled, onClick = onClick),
    ) {
        Text(
            text = label,
            style = MaterialTheme.typography.labelMedium,
            modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
        )
    }
}

@Composable
private fun HistoryChip(command: String, enabled: Boolean, onClick: () -> Unit) {
    Surface(
        shape = RoundedCornerShape(8.dp),
        color = MaterialTheme.colorScheme.surfaceVariant,
        contentColor = if (enabled) MaterialTheme.colorScheme.onSurface else Color.Gray,
        modifier = Modifier.clickable(enabled = enabled, onClick = onClick),
    ) {
        Text(
            text = command.replace('\n', ' '),
            style = MaterialTheme.typography.labelSmall,
            fontFamily = FontFamily.Monospace,
            maxLines = 1,
            modifier = Modifier.padding(horizontal = 8.dp, vertical = 5.dp),
        )
    }
}
