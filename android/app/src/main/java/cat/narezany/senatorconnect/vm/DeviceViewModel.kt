package cat.narezany.senatorconnect.vm

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import cat.narezany.senatorconnect.data.Profile
import cat.narezany.senatorconnect.data.ProfileStore
import cat.narezany.senatorconnect.net.AgentInfo
import cat.narezany.senatorconnect.net.PairingClient
import cat.narezany.senatorconnect.net.SessionListener
import cat.narezany.senatorconnect.net.SessionTransport
import cat.narezany.senatorconnect.net.TransportFactory
import cat.narezany.senatorconnect.proto.Canonical
import cat.narezany.senatorconnect.proto.ErrorFrame
import cat.narezany.senatorconnect.proto.ExecResultFrame
import cat.narezany.senatorconnect.proto.Frame
import cat.narezany.senatorconnect.proto.MetricsFrame
import cat.narezany.senatorconnect.proto.MetricsRequestFrame
import cat.narezany.senatorconnect.proto.PowerAckFrame
import cat.narezany.senatorconnect.proto.PowerFrame
import cat.narezany.senatorconnect.proto.PowerPayload
import cat.narezany.senatorconnect.proto.ProtocolCodec
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlin.math.ceil

fun interface PairingService {
    suspend fun pair(slot: String, host: String, port: Int, code: String, clientName: String): Profile
}

/** Состояние и логика одного слота устройства: подключение, метрики, power, консоль, привязка. */
class DeviceViewModel(
    private val slot: String,
    private val store: ProfileStore,
    private val transportFactory: TransportFactory,
    private val pairingService: PairingService = PairingService { s, h, p, c, n -> PairingClient().pair(s, h, p, c, n) },
    private val ioDispatcher: CoroutineDispatcher = Dispatchers.IO,
    private val clockMs: () -> Long = { System.currentTimeMillis() },
    private val backoffDelaysMs: List<Long> = listOf(1_000L, 2_000L, 5_000L, 10_000L),
    private val metricsIntervalMs: Long = 2_000L,
    private val powerAckTimeoutMs: Long = 8_000L,
) : ViewModel() {
    private val _state = MutableStateFlow(DeviceUiState())
    val state: StateFlow<DeviceUiState> = _state.asStateFlow()
    val console: StateFlow<ConsoleState> get() = consoleController.state

    private val consoleController = ConsoleController(
        scope = viewModelScope,
        sendFrame = { frame -> activeTransport?.send(frame) ?: false },
        isOnline = { _state.value.connection is ConnectionState.Online && activeTransport != null },
    )

    private var profile: Profile? = null
    private var foreground = false
    private var connectionLoop: Job? = null
    private var activeTransport: SessionTransport? = null
    private var requestCounter = 0
    private var lastMetricsRequestId: String? = null
    private var pendingPowerId: String? = null
    private var pendingPowerTimeout: Job? = null

    init {
        loadProfile()
    }

    fun onStart() {
        foreground = true
        if (profile != null && connectionLoop?.isActive != true) startConnectionLoop()
    }

    fun onStop() {
        foreground = false
        stopSession(ConnectionState.Offline(DeviceMessages.PAUSED))
    }

    fun retry() {
        if (profile == null) return
        if (connectionLoop?.isActive == true) return
        foreground = true
        startConnectionLoop()
    }

    private fun loadProfile() {
        viewModelScope.launch {
            val loaded = withContext(ioDispatcher) { store.get(slot) }
            profile = loaded
            _state.update {
                it.copy(
                    profile = loaded,
                    connection = if (loaded == null) ConnectionState.NotPaired else ConnectionState.Offline(DeviceMessages.PAUSED),
                )
            }
            if (loaded != null && foreground) startConnectionLoop()
        }
    }

    private fun startConnectionLoop() {
        if (!foreground || profile == null || connectionLoop?.isActive == true) return
        connectionLoop = viewModelScope.launch {
            var attempt = 0
            while (isActive && foreground) {
                val current = profile
                if (current == null) {
                    _state.update { it.copy(connection = ConnectionState.NotPaired) }
                    break
                }
                _state.update { it.copy(connection = ConnectionState.Connecting) }
                val events = Channel<SessionEvent>(Channel.UNLIMITED)
                val end = try {
                    runSession(current, events)
                } catch (error: CancellationException) {
                    throw error
                } catch (error: Exception) {
                    SessionEnd(fatal = false, reason = error.message?.take(120), wasAuthenticated = false)
                }
                if (!isActive || !foreground) break
                if (end.fatal) {
                    _state.update { it.copy(connection = ConnectionState.Offline(end.reason ?: DeviceMessages.OFFLINE)) }
                    break
                }
                if (end.wasAuthenticated) attempt = 0
                val delayMs = backoffDelaysMs[attempt.coerceIn(0, backoffDelaysMs.lastIndex)]
                _state.update {
                    it.copy(connection = ConnectionState.Backoff(ceil(delayMs / 1000.0).toInt(), end.reason))
                }
                delay(delayMs)
                attempt = (attempt + 1).coerceAtMost(backoffDelaysMs.lastIndex)
            }
        }
    }

    private fun stopSession(connectionState: ConnectionState) {
        connectionLoop?.cancel()
        connectionLoop = null
        val transport = activeTransport
        activeTransport = null
        failPendingPower(DeviceMessages.POWER_LOST)
        consoleController.onDisconnected()
        transport?.close()
        _state.update { it.copy(connection = connectionState) }
    }

    private suspend fun runSession(current: Profile, events: Channel<SessionEvent>): SessionEnd {
        val listener = object : SessionListener {
            override fun onReady(info: AgentInfo) {
                events.trySend(SessionEvent.Ready(info))
            }

            override fun onFrame(frame: Frame) {
                events.trySend(SessionEvent.Incoming(frame))
            }

            override fun onClosed(reason: String?, fatal: Boolean) {
                events.trySend(SessionEvent.Closed(reason, fatal))
            }
        }
        val transport = transportFactory.create(current, listener)
        activeTransport = transport
        return try {
            transport.connect()
            coroutineScope { awaitSession(events, transport) }
        } finally {
            if (activeTransport === transport) activeTransport = null
            transport.close()
            failPendingPower(DeviceMessages.POWER_LOST)
            consoleController.onDisconnected()
        }
    }

    private suspend fun CoroutineScope.awaitSession(
        events: Channel<SessionEvent>,
        transport: SessionTransport,
    ): SessionEnd {
        var authenticated = false
        var metricsJob: Job? = null
        try {
            while (true) {
                when (val event = events.receive()) {
                    is SessionEvent.Ready -> {
                        authenticated = true
                        _state.update {
                            it.copy(connection = ConnectionState.Online(actions = event.info.actions.toSet()))
                        }
                        metricsJob?.cancel()
                        metricsJob = launch { pollMetrics(transport) }
                    }
                    is SessionEvent.Incoming -> handleFrame(event.frame)
                    is SessionEvent.Closed -> return SessionEnd(
                        fatal = event.fatal,
                        reason = event.reason,
                        wasAuthenticated = authenticated,
                    )
                }
            }
        } finally {
            metricsJob?.cancel()
        }
    }

    private suspend fun pollMetrics(transport: SessionTransport) {
        while (true) {
            val requestId = nextId("metrics")
            lastMetricsRequestId = requestId
            if (!transport.send(MetricsRequestFrame(id = requestId))) return
            delay(metricsIntervalMs)
        }
    }

    private fun handleFrame(frame: Frame) {
        when (frame) {
            is MetricsFrame -> onMetrics(frame)
            is PowerAckFrame -> onPowerAck(frame)
            is ExecResultFrame -> consoleController.onResult(frame.payload)
            is ErrorFrame -> onError(frame)
            else -> Unit
        }
    }

    private fun onMetrics(frame: MetricsFrame) {
        val now = clockMs()
        _state.update { state ->
            val online = state.connection as? ConnectionState.Online ?: return@update state
            state.copy(
                connection = online.copy(
                    metrics = frame.payload,
                    lastMetricsAtMs = now,
                    metricsError = null,
                ),
            )
        }
    }

    private fun onError(frame: ErrorFrame) {
        val requestId = frame.payload.requestId
        when {
            requestId != null && requestId == pendingPowerId -> onPowerError(frame.payload.code, frame.payload.message)
            consoleController.isPending(requestId) -> consoleController.onError(errorText(frame.payload.message, frame.payload.code))
            lastMetricsRequestId != null && (requestId == lastMetricsRequestId || frame.id == lastMetricsRequestId) -> {
                _state.update { state ->
                    val online = state.connection as? ConnectionState.Online ?: return@update state
                    state.copy(connection = online.copy(metricsError = errorText(frame.payload.message, frame.payload.code)))
                }
            }
        }
    }

    private fun errorText(message: String, code: String): String = message.ifBlank { code }

    // --- Power ---

    fun requestPower(action: String) {
        if (action !in ProtocolCodec.POWER_ACTIONS) return
        val current = _state.value
        if (current.powerBusyAction != null) return
        val online = current.connection as? ConnectionState.Online
        val transport = activeTransport
        if (online == null || transport == null) {
            _state.update { it.copy(notice = Notice(DeviceMessages.NOT_CONNECTED, true)) }
            return
        }
        if (action !in online.actions) {
            _state.update { it.copy(notice = Notice(DeviceMessages.POWER_UNSUPPORTED, true)) }
            return
        }
        val requestId = nextId("pw")
        val frame = PowerFrame(id = requestId, payload = PowerPayload(requestId, action))
        if (!transport.send(frame)) {
            _state.update { it.copy(notice = Notice(DeviceMessages.POWER_FAILED, true)) }
            return
        }
        pendingPowerId = requestId
        _state.update { it.copy(powerBusyAction = action) }
        pendingPowerTimeout?.cancel()
        pendingPowerTimeout = viewModelScope.launch {
            delay(powerAckTimeoutMs)
            if (pendingPowerId == requestId) {
                pendingPowerId = null
                pendingPowerTimeout = null
                _state.update {
                    it.copy(powerBusyAction = null, notice = Notice(DeviceMessages.POWER_TIMEOUT, true))
                }
            }
        }
    }

    private fun onPowerAck(frame: PowerAckFrame) {
        if (frame.payload.requestId != pendingPowerId) return
        clearPendingPower()
        _state.update { it.copy(notice = Notice(DeviceMessages.POWER_ACCEPTED, false)) }
    }

    private fun onPowerError(code: String, message: String) {
        clearPendingPower()
        val text = when (code) {
            "power_denied" -> DeviceMessages.POWER_DENIED
            "power_failed" -> DeviceMessages.POWER_FAILED_REMOTE
            "unsupported_action" -> DeviceMessages.POWER_UNSUPPORTED
            else -> errorText(message, code)
        }
        _state.update { it.copy(notice = Notice(text, true)) }
    }

    private fun clearPendingPower() {
        pendingPowerId = null
        pendingPowerTimeout?.cancel()
        pendingPowerTimeout = null
        _state.update { it.copy(powerBusyAction = null) }
    }

    private fun failPendingPower(message: String) {
        if (pendingPowerId == null) return
        pendingPowerId = null
        pendingPowerTimeout?.cancel()
        pendingPowerTimeout = null
        _state.update { it.copy(powerBusyAction = null, notice = Notice(message, true)) }
    }

    fun clearNotice() {
        _state.update { it.copy(notice = null) }
    }

    // --- Консоль ---

    fun runCommand(rawCommand: String): Boolean = consoleController.runCommand(rawCommand)

    fun setConsoleTimeout(timeoutMs: Int) = consoleController.setTimeout(timeoutMs)

    fun clearConsoleError() = consoleController.clearError()

    // --- Профиль и привязка ---

    fun pair(hostInput: String, portInput: String, codeInput: String, clientName: String) {
        if (_state.value.pairing is PairingUiState.InProgress) return
        val host = hostInput.trim()
        val port = portInput.trim().toIntOrNull()
        if (host.isEmpty() || host.any { it.isWhitespace() || it == '/' || it == ':' }) {
            setPairingError(DeviceMessages.PAIR_HOST)
            return
        }
        if (port == null || port !in 1..65535) {
            setPairingError(DeviceMessages.PAIR_PORT)
            return
        }
        if (!Canonical.isValidCode(codeInput)) {
            setPairingError(DeviceMessages.PAIR_CODE)
            return
        }
        _state.update { it.copy(pairing = PairingUiState.InProgress) }
        viewModelScope.launch {
            try {
                val paired = pairingService.pair(slot, host, port, codeInput.trim().uppercase(), clientName.trim())
                withContext(ioDispatcher) { store.upsert(paired) }
                stopSession(ConnectionState.NotPaired)
                profile = paired
                _state.update { it.copy(profile = paired, pairing = PairingUiState.Idle) }
                consoleController.reset(keepTimeout = true)
                if (foreground) {
                    startConnectionLoop()
                } else {
                    _state.update { it.copy(connection = ConnectionState.Offline(DeviceMessages.PAUSED)) }
                }
            } catch (error: CancellationException) {
                throw error
            } catch (error: Exception) {
                _state.update {
                    it.copy(pairing = PairingUiState.Error(error.message?.take(160) ?: DeviceMessages.PAIR_NETWORK))
                }
            }
        }
    }

    fun dismissPairingError() {
        if (_state.value.pairing is PairingUiState.Error) {
            _state.update { it.copy(pairing = PairingUiState.Idle) }
        }
    }

    private fun setPairingError(message: String) {
        _state.update { it.copy(pairing = PairingUiState.Error(message)) }
    }

    fun unpair() {
        stopSession(ConnectionState.NotPaired)
        profile = null
        consoleController.reset(keepTimeout = false)
        _state.update {
            it.copy(profile = null, connection = ConnectionState.NotPaired, notice = null, pairing = PairingUiState.Idle)
        }
        viewModelScope.launch {
            try {
                withContext(ioDispatcher) { store.delete(slot) }
            } catch (error: Exception) {
                _state.update {
                    it.copy(notice = Notice("Не удалось удалить профиль: ${error.message?.take(80)}", true))
                }
            }
        }
    }

    fun updateAddress(hostInput: String, portInput: String): String? {
        val current = profile ?: return DeviceMessages.PROFILE_MISSING
        val host = hostInput.trim()
        val port = portInput.trim().toIntOrNull()
        if (host.isEmpty() || host.any { it.isWhitespace() || it == '/' || it == ':' }) return DeviceMessages.PAIR_HOST
        if (port == null || port !in 1..65535) return DeviceMessages.PAIR_PORT
        if (host == current.host && port == current.port) return null
        val updated = current.copy(host = host, port = port)
        profile = updated
        _state.update { it.copy(profile = updated) }
        viewModelScope.launch {
            try {
                withContext(ioDispatcher) { store.upsert(updated) }
            } catch (error: Exception) {
                _state.update {
                    it.copy(notice = Notice("Не удалось сохранить адрес: ${error.message?.take(80)}", true))
                }
            }
        }
        if (foreground) {
            stopSession(ConnectionState.Connecting)
            startConnectionLoop()
        }
        return null
    }

    private fun nextId(prefix: String): String {
        requestCounter += 1
        return "$prefix-$requestCounter"
    }

    private data class SessionEnd(val fatal: Boolean, val reason: String?, val wasAuthenticated: Boolean)

    private sealed interface SessionEvent {
        data class Ready(val info: AgentInfo) : SessionEvent

        data class Incoming(val frame: Frame) : SessionEvent

        data class Closed(val reason: String?, val fatal: Boolean) : SessionEvent
    }
}
