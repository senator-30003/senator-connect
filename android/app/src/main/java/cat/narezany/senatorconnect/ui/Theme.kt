package cat.narezany.senatorconnect.ui

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

private val SenatorDarkColors = darkColorScheme(
    primary = Color(0xFF4FA8FF),
    onPrimary = Color(0xFF06121F),
    secondary = Color(0xFF6FD3A2),
    onSecondary = Color(0xFF06150E),
    background = Color(0xFF0E1116),
    onBackground = Color(0xFFE6EDF3),
    surface = Color(0xFF151A21),
    onSurface = Color(0xFFE6EDF3),
    surfaceVariant = Color(0xFF1E252F),
    onSurfaceVariant = Color(0xFFA7B1BD),
    outline = Color(0xFF303A46),
    error = Color(0xFFFF6B6B),
    onError = Color(0xFF1F0707),
)

/** Цвета статусов и предупреждений поверх тёмной темы. */
object StatusColors {
    val Online = Color(0xFF5BD68A)
    val Offline = Color(0xFFFF6B6B)
    val Warn = Color(0xFFF2B950)
    val Muted = Color(0xFF8B95A1)
}

@Composable
fun SenatorConnectTheme(content: @Composable () -> Unit) {
    MaterialTheme(colorScheme = SenatorDarkColors, content = content)
}
