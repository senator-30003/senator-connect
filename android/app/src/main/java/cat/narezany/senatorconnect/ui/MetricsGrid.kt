package cat.narezany.senatorconnect.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import cat.narezany.senatorconnect.R
import cat.narezany.senatorconnect.proto.MetricsPayload

private data class MetricCellData(val label: String, val value: String, val detail: String? = null)

@Composable
fun MetricsGrid(metrics: MetricsPayload) {
    val cpuLabel = stringResource(R.string.metrics_cpu)
    val ramLabel = stringResource(R.string.metrics_ram)
    val diskLabel = stringResource(R.string.metrics_disk)
    val networkLabel = stringResource(R.string.metrics_network)
    val uptimeLabel = stringResource(R.string.metrics_uptime)
    val tempLabel = stringResource(R.string.metrics_temp)
    val gpuLabel = stringResource(R.string.metrics_gpu)

    val cells = buildList {
        add(
            MetricCellData(
                label = cpuLabel,
                value = Formatters.percent(metrics.cpu.percent),
                detail = "load ${Formatters.decimal(metrics.cpu.load1)} · ${metrics.cpu.cores} яд.",
            ),
        )
        add(
            MetricCellData(
                label = ramLabel,
                value = "${Formatters.bytes(metrics.memory.used)} / ${Formatters.bytes(metrics.memory.total)}",
            ),
        )
        add(
            MetricCellData(
                label = diskLabel,
                value = Formatters.percent(metrics.disk.percent),
                detail = "${Formatters.bytes(metrics.disk.used)} / ${Formatters.bytes(metrics.disk.total)}",
            ),
        )
        add(
            MetricCellData(
                label = networkLabel,
                value = "↓ ${Formatters.rate(metrics.network.rxBps)}",
                detail = "↑ ${Formatters.rate(metrics.network.txBps)}",
            ),
        )
        add(
            MetricCellData(
                label = uptimeLabel,
                value = Formatters.uptime(metrics.uptimeSec),
            ),
        )
        add(
            MetricCellData(
                label = tempLabel,
                value = Formatters.temperature(metrics.tempCpuC),
            ),
        )
        metrics.gpu?.let { gpu ->
            val detail = listOfNotNull(
                gpu.tempC?.let { Formatters.temperature(it) },
                gpu.utilPercent?.let { Formatters.percent(it) },
            ).joinToString(" · ").ifEmpty { null }
            add(MetricCellData(label = gpuLabel, value = gpu.name, detail = detail))
        }
    }

    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        cells.chunked(2).forEach { rowCells ->
            Row(
                modifier = Modifier.height(IntrinsicSize.Min),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                rowCells.forEach { cell ->
                    MetricCell(cell, Modifier.weight(1f).fillMaxHeight())
                }
                if (rowCells.size == 1) Spacer(Modifier.weight(1f))
            }
        }
    }
}

@Composable
private fun MetricCell(cell: MetricCellData, modifier: Modifier = Modifier) {
    Surface(
        modifier = modifier,
        shape = RoundedCornerShape(10.dp),
        color = MaterialTheme.colorScheme.surfaceVariant,
    ) {
        Column(Modifier.padding(horizontal = 10.dp, vertical = 8.dp)) {
            Text(
                text = cell.label,
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            Text(
                text = cell.value,
                style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.SemiBold,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
            cell.detail?.let { detail ->
                Text(
                    text = detail,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}
