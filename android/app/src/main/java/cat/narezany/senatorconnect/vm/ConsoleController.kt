package cat.narezany.senatorconnect.vm

import cat.narezany.senatorconnect.proto.ExecFrame
import cat.narezany.senatorconnect.proto.ExecPayload
import cat.narezany.senatorconnect.proto.ExecResultPayload
import cat.narezany.senatorconnect.proto.Frame
import cat.narezany.senatorconnect.proto.ProtocolCodec
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** Состояние консоли одного устройства: отправка exec, защита от повтора, история, таймауты. */
class ConsoleController(
    private val scope: CoroutineScope,
    private val sendFrame: (Frame) -> Boolean,
    private val isOnline: () -> Boolean,
) {
    private val _state = MutableStateFlow(ConsoleState())
    val state: StateFlow<ConsoleState> = _state.asStateFlow()

    private var requestCounter = 0
    private var pendingId: String? = null
    private var guardJob: Job? = null

    /** Отправляет команду; возвращает true, если она принята в выполнение. */
    fun runCommand(rawCommand: String): Boolean {
        val current = _state.value
        if (current.running) return false
        val command = rawCommand.trim()
        when {
            command.isEmpty() -> {
                setInputError(DeviceMessages.EXEC_EMPTY)
                return false
            }
            command.length > ProtocolCodec.MAX_COMMAND_LENGTH -> {
                setInputError(DeviceMessages.EXEC_TOO_LONG)
                return false
            }
        }
        if (!isOnline()) {
            setInputError(DeviceMessages.EXEC_NO_CONNECTION)
            return false
        }
        val timeoutMs = current.timeoutMs
        requestCounter += 1
        val requestId = "exec-$requestCounter"
        val payload = ExecPayload(
            requestId = requestId,
            command = command,
            timeoutMs = timeoutMs,
            maxOutputBytes = ProtocolCodec.DEFAULT_OUTPUT_BYTES,
        )
        if (!sendFrame(ExecFrame(id = requestId, payload = payload))) {
            setInputError(DeviceMessages.EXEC_SEND_FAILED)
            return false
        }
        pendingId = requestId
        _state.update { console ->
            console.copy(
                running = true,
                inputError = null,
                entries = (console.entries + ConsoleEntry(command)).takeLast(MAX_ENTRIES),
                history = (console.history.filterNot { it == command } + command).takeLast(MAX_HISTORY),
            )
        }
        guardJob?.cancel()
        guardJob = scope.launch {
            delay(timeoutMs.toLong() + EXEC_GUARD_GRACE_MS)
            if (pendingId == requestId) finishPending(error = DeviceMessages.EXEC_TIMEOUT)
        }
        return true
    }

    fun isPending(requestId: String?): Boolean = requestId != null && requestId == pendingId

    fun onResult(result: ExecResultPayload) {
        if (result.requestId != pendingId) return
        pendingId = null
        cancelGuard()
        _state.update { console ->
            console.copy(running = false, entries = replaceLast(console.entries) { it.copy(result = result) })
        }
    }

    fun onError(message: String) {
        if (pendingId == null) return
        finishPending(error = message)
    }

    fun onDisconnected() {
        if (pendingId == null) return
        finishPending(error = DeviceMessages.EXEC_LOST)
    }

    fun reset(keepTimeout: Boolean) {
        pendingId = null
        cancelGuard()
        _state.update { console ->
            ConsoleState(timeoutMs = if (keepTimeout) console.timeoutMs else ProtocolCodec.DEFAULT_TIMEOUT_MS)
        }
    }

    fun setTimeout(timeoutMs: Int) {
        if (timeoutMs !in CONSOLE_TIMEOUTS) return
        _state.update { it.copy(timeoutMs = timeoutMs, inputError = null) }
    }

    fun clearError() {
        _state.update { it.copy(inputError = null) }
    }

    private fun finishPending(error: String) {
        pendingId = null
        cancelGuard()
        _state.update { console ->
            console.copy(running = false, entries = replaceLast(console.entries) { it.copy(error = error) })
        }
    }

    private fun cancelGuard() {
        guardJob?.cancel()
        guardJob = null
    }

    private fun setInputError(message: String) {
        _state.update { it.copy(inputError = message) }
    }

    private fun replaceLast(
        entries: List<ConsoleEntry>,
        transform: (ConsoleEntry) -> ConsoleEntry,
    ): List<ConsoleEntry> = if (entries.isEmpty()) entries else entries.dropLast(1) + transform(entries.last())

    companion object {
        const val MAX_ENTRIES = 50
        const val MAX_HISTORY = 50
        const val EXEC_GUARD_GRACE_MS = 3_000L
        val CONSOLE_TIMEOUTS = setOf(5_000, 15_000, 60_000)
    }
}
