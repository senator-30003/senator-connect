package cat.narezany.senatorconnect.vm

import cat.narezany.senatorconnect.data.Profile
import cat.narezany.senatorconnect.proto.ExecResultPayload
import cat.narezany.senatorconnect.proto.MetricsPayload

/** Состояние подключения одного слота устройства. */
sealed interface ConnectionState {
    data object NotPaired : ConnectionState

    data object Connecting : ConnectionState

    data class Online(
        val actions: Set<String> = emptySet(),
        val metrics: MetricsPayload? = null,
        val lastMetricsAtMs: Long? = null,
        val metricsError: String? = null,
    ) : ConnectionState

    data class Offline(val reason: String) : ConnectionState

    data class Backoff(val seconds: Int, val reason: String?) : ConnectionState
}

data class ConsoleEntry(
    val command: String,
    val result: ExecResultPayload? = null,
    val error: String? = null,
)

data class ConsoleState(
    val running: Boolean = false,
    val entries: List<ConsoleEntry> = emptyList(),
    val history: List<String> = emptyList(),
    val timeoutMs: Int = 15_000,
    val inputError: String? = null,
)

data class Notice(val message: String, val isError: Boolean)

sealed interface PairingUiState {
    data object Idle : PairingUiState

    data object InProgress : PairingUiState

    data class Error(val message: String) : PairingUiState
}

data class DeviceUiState(
    val profile: Profile? = null,
    val connection: ConnectionState = ConnectionState.NotPaired,
    val powerBusyAction: String? = null,
    val notice: Notice? = null,
    val pairing: PairingUiState = PairingUiState.Idle,
)

/** Тексты состояний и ошибок — в VM, чтобы их проверяли JVM-тесты без Android-ресурсов. */
object DeviceMessages {
    const val PAUSED = "Подключение приостановлено"
    const val OFFLINE = "Нет подключения"
    const val NOT_CONNECTED = "Нет подключения к устройству"
    const val POWER_IN_PROGRESS = "Отправка команды…"
    const val POWER_ACCEPTED = "Команда принята агентом"
    const val POWER_LOST = "Соединение прервано, команда не подтверждена"
    const val POWER_TIMEOUT = "Агент не ответил на команду"
    const val POWER_FAILED = "Не удалось отправить команду"
    const val POWER_DENIED = "Агент запретил это действие"
    const val POWER_FAILED_REMOTE = "Агенту не удалось выполнить действие"
    const val POWER_UNSUPPORTED = "Действие не поддерживается агентом"
    const val EXEC_EMPTY = "Введите команду"
    const val EXEC_TOO_LONG = "Команда длиннее 4096 символов"
    const val EXEC_NO_CONNECTION = "Нет подключения к устройству"
    const val EXEC_SEND_FAILED = "Не удалось отправить команду"
    const val EXEC_LOST = "Соединение прервано во время выполнения"
    const val EXEC_TIMEOUT = "Агент не ответил на команду"
    const val PAIR_HOST = "Укажите адрес агента"
    const val PAIR_PORT = "Порт должен быть от 1 до 65535"
    const val PAIR_CODE = "Код должен состоять из 12 символов (A–Z, 0–9)"
    const val PAIR_NETWORK = "Нет связи с агентом"
    const val PROFILE_MISSING = "Профиль устройства не найден"
}
