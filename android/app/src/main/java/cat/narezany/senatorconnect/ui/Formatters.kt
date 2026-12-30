package cat.narezany.senatorconnect.ui

import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

/** Человекочитаемое форматирование метрик для UI. */
object Formatters {
    private val BYTE_UNITS = listOf("Б", "КБ", "МБ", "ГБ", "ТБ")
    private val TIME_FORMAT: DateTimeFormatter = DateTimeFormatter.ofPattern("HH:mm:ss")

    fun bytes(value: Long): String {
        if (value < 1024) return "$value Б"
        var scaled = value.toDouble()
        var unit = 0
        while (scaled >= 1024.0 && unit < BYTE_UNITS.lastIndex) {
            scaled /= 1024.0
            unit += 1
        }
        return String.format(Locale.ROOT, "%.1f %s", scaled, BYTE_UNITS[unit])
    }

    fun rate(bytesPerSecond: Double): String = "${bytes(bytesPerSecond.toLong())}/с"

    fun percent(value: Double): String = String.format(Locale.ROOT, "%.0f%%", value)

    fun decimal(value: Double): String = String.format(Locale.ROOT, "%.2f", value)

    fun temperature(celsius: Double?): String =
        if (celsius == null) "—" else String.format(Locale.ROOT, "%.1f °C", celsius)

    fun uptime(seconds: Long): String {
        if (seconds < 60) return "$seconds с"
        val minutes = seconds / 60
        val hours = minutes / 60
        val days = hours / 24
        return when {
            days > 0 -> "$days д ${hours % 24} ч"
            hours > 0 -> "$hours ч ${minutes % 60} мин"
            else -> "$minutes мин"
        }
    }

    fun timeOfDay(epochMillis: Long): String =
        TIME_FORMAT.format(Instant.ofEpochMilli(epochMillis).atZone(ZoneId.systemDefault()))
}
