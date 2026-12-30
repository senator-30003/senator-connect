package cat.narezany.senatorconnect.vm

import cat.narezany.senatorconnect.data.Profile
import cat.narezany.senatorconnect.data.ProfileCipher
import cat.narezany.senatorconnect.data.ProfileStore
import cat.narezany.senatorconnect.net.AgentInfo
import cat.narezany.senatorconnect.net.PairingException
import cat.narezany.senatorconnect.net.SessionListener
import cat.narezany.senatorconnect.net.SessionTransport
import cat.narezany.senatorconnect.net.TransportFactory
import cat.narezany.senatorconnect.proto.ErrorFrame
import cat.narezany.senatorconnect.proto.ErrorPayload
import cat.narezany.senatorconnect.proto.ExecFrame
import cat.narezany.senatorconnect.proto.ExecResultFrame
import cat.narezany.senatorconnect.proto.ExecResultPayload
import cat.narezany.senatorconnect.proto.Frame
import cat.narezany.senatorconnect.proto.GpuStats
import cat.narezany.senatorconnect.proto.MetricsFrame
import cat.narezany.senatorconnect.proto.MetricsRequestFrame
import cat.narezany.senatorconnect.proto.MetricsPayload
import cat.narezany.senatorconnect.proto.CpuStats
import cat.narezany.senatorconnect.proto.DiskStats
import cat.narezany.senatorconnect.proto.MemoryStats
import cat.narezany.senatorconnect.proto.NetworkInterfaceStats
import cat.narezany.senatorconnect.proto.NetworkStats
import cat.narezany.senatorconnect.proto.PowerAckFrame
import cat.narezany.senatorconnect.proto.PowerAckPayload
import cat.narezany.senatorconnect.proto.PowerCapabilities
import cat.narezany.senatorconnect.proto.PowerFrame
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File

@OptIn(ExperimentalCoroutinesApi::class)
class DeviceViewModelTest {

    @get:Rule
    val temp = TemporaryFolder()

    private val dispatcher = StandardTestDispatcher()
    private var clock = 1_000L
    private lateinit var store: ProfileStore
    private lateinit var transports: FakeTransportFactory

    @Before
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        store = ProfileStore(File(temp.root, ProfileStore.FILE_NAME), FakeCipher())
        transports = FakeTransportFactory()
    }

    @After
    fun tearDown() {
        Dispatchers.resetMain()
    }

    // --- Фейковые внешние границы ---

    private class FakeCipher : ProfileCipher {
        override fun encrypt(plain: ByteArray): ByteArray =
            ByteArray(plain.size) { index -> (plain[index].toInt() xor 0x5A).toByte() }

        override fun decrypt(blob: ByteArray): ByteArray = encrypt(blob)
    }

    private class FakeTransport(
        val profile: Profile,
        val listener: SessionListener,
    ) : SessionTransport {
        val sent = mutableListOf<Frame>()
        var connected = false
        var closed = false

        override fun connect() {
            connected = true
        }

        override fun send(frame: Frame): Boolean {
            if (!connected || closed) return false
            sent.add(frame)
            return true
        }

        override fun close() {
            closed = true
        }

        fun ready(actions: List<String> = listOf("reboot", "shutdown", "sleep")) {
            listener.onReady(AgentInfo("0.1.0", "linux-host", actions))
        }

        fun deliver(frame: Frame) {
            listener.onFrame(frame)
        }

        fun disconnect(reason: String? = "обрыв", fatal: Boolean = false) {
            listener.onClosed(reason, fatal)
        }
    }

    private class FakeTransportFactory : TransportFactory {
        val created = mutableListOf<FakeTransport>()
        val current: FakeTransport get() = created.last()

        override fun create(profile: Profile, listener: SessionListener): SessionTransport =
            FakeTransport(profile, listener).also { created.add(it) }
    }

    private data class PairCall(
        val slot: String,
        val host: String,
        val port: Int,
        val code: String,
        val clientName: String,
    )

    private class FakePairingService(
        private val result: (String, String, Int, String, String) -> Profile,
    ) : PairingService {
        val calls = mutableListOf<PairCall>()

        override suspend fun pair(slot: String, host: String, port: Int, code: String, clientName: String): Profile {
            calls.add(PairCall(slot, host, port, code, clientName))
            return result(slot, host, port, code, clientName)
        }
    }

    // --- Данные для тестов ---

    private fun profile(
        slot: String = Profile.SLOT_SERVER,
        host: String = "agent.local",
        port: Int = 8787,
    ) = Profile(
        slot = slot,
        name = "linux-host",
        host = host,
        port = port,
        serverPub = "d1".repeat(32),
        certSha256 = "dc".repeat(32),
        clientPub = "bc".repeat(32).take(64),
        clientPrivSeed = "ec".repeat(32),
        pairedAt = 1767000000L,
    )

    private fun sampleMetrics(
        tempCpuC: Double? = 41.0,
        gpu: GpuStats? = GpuStats("Test GPU", 50.0, 3.0),
    ) = MetricsPayload(
        ts = 1767000000L,
        hostname = "linux-host",
        os = "Debian GNU/Linux 13",
        kernel = "6.12.0-1-amd64",
        arch = "amd64",
        uptimeSec = 123456L,
        cpu = CpuStats(12.5, 0.42, 0.38, 0.31, 4),
        memory = MemoryStats(16_777_216_000L, 8_000_000_000L, 7_000_000_000L, 0L, 0L),
        disk = DiskStats("/", 500_000_000_000L, 210_000_000_000L, 42.0),
        network = NetworkStats(1200.5, 340.2, listOf(NetworkInterfaceStats("enp0s25", 1000L, 2000L))),
        tempCpuC = tempCpuC,
        gpu = gpu,
        power = PowerCapabilities(reboot = true, shutdown = true, sleep = true),
    )

    private fun createVm(
        slot: String = Profile.SLOT_SERVER,
        pairing: PairingService = FakePairingService { s, h, p, _, _ -> profile(s, h, p) },
        backoffDelaysMs: List<Long> = listOf(1_000L, 2_000L, 5_000L, 10_000L),
        powerAckTimeoutMs: Long = 8_000L,
        metricsIntervalMs: Long = 2_000L,
    ) = DeviceViewModel(
        slot = slot,
        store = store,
        transportFactory = transports,
        pairingService = pairing,
        ioDispatcher = dispatcher,
        clockMs = { clock },
        backoffDelaysMs = backoffDelaysMs,
        metricsIntervalMs = metricsIntervalMs,
        powerAckTimeoutMs = powerAckTimeoutMs,
    )

    private fun TestScope.startConnecting(vm: DeviceViewModel): FakeTransport {
        vm.onStart()
        runCurrent()
        val transport = transports.current
        assertTrue(transport.connected)
        return transport
    }

    private fun TestScope.startOnline(
        vm: DeviceViewModel,
        actions: List<String> = listOf("reboot", "shutdown", "sleep"),
    ): FakeTransport {
        val transport = startConnecting(vm)
        transport.ready(actions)
        runCurrent()
        return transport
    }

    private fun TestScope.advance(ms: Long) {
        advanceTimeBy(ms)
        runCurrent()
    }

    private fun TestScope.end(vm: DeviceViewModel) {
        vm.onStop()
        runCurrent()
    }

    // --- Тесты ---

    @Test
    fun `no profile means NotPaired and no connection attempts`() = runTest(dispatcher) {
        val vm = createVm()
        vm.onStart()
        runCurrent()
        assertNull(vm.state.value.profile)
        assertEquals(ConnectionState.NotPaired, vm.state.value.connection)
        assertTrue(transports.created.isEmpty())
        end(vm)
    }

    @Test
    fun `stored profile loads paused and connects on start`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm()
        runCurrent()
        assertEquals(profile(), vm.state.value.profile)
        assertEquals(ConnectionState.Offline(DeviceMessages.PAUSED), vm.state.value.connection)
        assertTrue(transports.created.isEmpty())

        val transport = startConnecting(vm)
        assertEquals(ConnectionState.Connecting, vm.state.value.connection)
        transport.ready()
        runCurrent()
        val online = vm.state.value.connection as ConnectionState.Online
        assertEquals(setOf("reboot", "shutdown", "sleep"), online.actions)
        end(vm)
        assertTrue(transport.closed)
        assertEquals(ConnectionState.Offline(DeviceMessages.PAUSED), vm.state.value.connection)
    }

    @Test
    fun `new view model reads profile saved earlier`() = runTest(dispatcher) {
        store.upsert(profile(slot = Profile.SLOT_LAPTOP, host = "laptop.local"))
        val first = createVm(slot = Profile.SLOT_LAPTOP)
        runCurrent()
        assertEquals("laptop.local", first.state.value.profile?.host)

        val second = createVm(slot = Profile.SLOT_LAPTOP)
        runCurrent()
        assertEquals(first.state.value.profile, second.state.value.profile)
        end(first)
        end(second)
    }

    @Test
    fun `pair validation rejects bad input before calling service`() = runTest(dispatcher) {
        val pairing = FakePairingService { s, h, p, _, _ -> profile(s, h, p) }
        val vm = createVm(pairing = pairing)
        runCurrent()

        vm.pair("", "8787", "7K3M9Q2X4B8D", "Android")
        assertEquals(PairingUiState.Error(DeviceMessages.PAIR_HOST), vm.state.value.pairing)
        vm.pair("agent.local", "0", "7K3M9Q2X4B8D", "Android")
        assertEquals(PairingUiState.Error(DeviceMessages.PAIR_PORT), vm.state.value.pairing)
        vm.pair("agent.local", "65536", "7K3M9Q2X4B8D", "Android")
        assertEquals(PairingUiState.Error(DeviceMessages.PAIR_PORT), vm.state.value.pairing)
        vm.pair("agent.local", "abc", "7K3M9Q2X4B8D", "Android")
        assertEquals(PairingUiState.Error(DeviceMessages.PAIR_PORT), vm.state.value.pairing)
        vm.pair("agent.local", "8787", "SHORT", "Android")
        assertEquals(PairingUiState.Error(DeviceMessages.PAIR_CODE), vm.state.value.pairing)
        vm.pair("agent.local", "8787", "7K3M9Q2X4B8I", "Android")
        assertEquals(PairingUiState.Error(DeviceMessages.PAIR_CODE), vm.state.value.pairing)
        assertTrue(pairing.calls.isEmpty())

        vm.dismissPairingError()
        assertEquals(PairingUiState.Idle, vm.state.value.pairing)
        end(vm)
    }

    @Test
    fun `successful pair saves profile and connects when started`() = runTest(dispatcher) {
        val pairing = FakePairingService { s, h, p, _, _ -> profile(s, h, p) }
        val vm = createVm(pairing = pairing)
        vm.onStart()
        runCurrent()
        assertEquals(ConnectionState.NotPaired, vm.state.value.connection)

        vm.pair(" agent.local ", "8787", "7k3m9q2x4b8d", "Android")
        assertEquals(PairingUiState.InProgress, vm.state.value.pairing)
        runCurrent()

        assertEquals(PairingUiState.Idle, vm.state.value.pairing)
        assertEquals(
            PairCall(Profile.SLOT_SERVER, "agent.local", 8787, "7K3M9Q2X4B8D", "Android"),
            pairing.calls.single(),
        )
        val stored = store.get(Profile.SLOT_SERVER)
        assertNotNull(stored)
        assertEquals(profile(), stored)
        assertEquals(profile(), vm.state.value.profile)
        assertEquals(ConnectionState.Connecting, vm.state.value.connection)
        assertEquals(1, transports.created.size)
        assertEquals("agent.local", transports.current.profile.host)

        transports.current.ready()
        runCurrent()
        assertTrue(vm.state.value.connection is ConnectionState.Online)
        end(vm)
    }

    @Test
    fun `successful pair without foreground stays paused until start`() = runTest(dispatcher) {
        val vm = createVm()
        runCurrent()
        vm.pair("agent.local", "8787", "7K3M9Q2X4B8D", "Android")
        runCurrent()
        assertNotNull(vm.state.value.profile)
        assertEquals(ConnectionState.Offline(DeviceMessages.PAUSED), vm.state.value.connection)
        assertTrue(transports.created.isEmpty())

        val transport = startConnecting(vm)
        transport.ready()
        runCurrent()
        assertTrue(vm.state.value.connection is ConnectionState.Online)
        end(vm)
    }

    @Test
    fun `pair failure shows service message and keeps profile empty`() = runTest(dispatcher) {
        val pairing = FakePairingService { _, _, _, _, _ -> throw PairingException("Неверный код") }
        val vm = createVm(pairing = pairing)
        runCurrent()
        vm.pair("agent.local", "8787", "7K3M9Q2X4B8D", "Android")
        runCurrent()
        assertEquals(PairingUiState.Error("Неверный код"), vm.state.value.pairing)
        assertNull(vm.state.value.profile)
        assertTrue(store.loadAll().isEmpty())
        end(vm)

        val broken = createVm(pairing = FakePairingService { _, _, _, _, _ -> throw IllegalStateException() })
        runCurrent()
        broken.pair("agent.local", "8787", "7K3M9Q2X4B8D", "Android")
        runCurrent()
        assertEquals(PairingUiState.Error(DeviceMessages.PAIR_NETWORK), broken.state.value.pairing)
        end(broken)
    }

    @Test
    fun `online state receives metrics every interval and records errors`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm()
        val transport = startOnline(vm)

        val firstRequest = transport.sent.filterIsInstance<MetricsRequestFrame>().single()
        assertNotNull(firstRequest.id)
        clock = 5_000L
        val metrics = sampleMetrics()
        transport.deliver(MetricsFrame(id = firstRequest.id, payload = metrics))
        runCurrent()
        var online = vm.state.value.connection as ConnectionState.Online
        assertEquals(metrics, online.metrics)
        assertEquals(5_000L, online.lastMetricsAtMs)
        assertNull(online.metricsError)

        advance(2_000L)
        val requests = transport.sent.filterIsInstance<MetricsRequestFrame>()
        assertEquals(2, requests.size)
        val secondRequest = requests.last()
        transport.deliver(
            ErrorFrame(
                id = secondRequest.id,
                payload = ErrorPayload(requestId = secondRequest.id, code = "internal", message = "boom"),
            ),
        )
        runCurrent()
        online = vm.state.value.connection as ConnectionState.Online
        assertEquals(metrics, online.metrics)
        assertEquals("boom", online.metricsError)

        advance(2_000L)
        val thirdRequest = transport.sent.filterIsInstance<MetricsRequestFrame>().last()
        val withoutSensors = sampleMetrics(tempCpuC = null, gpu = null)
        transport.deliver(MetricsFrame(id = thirdRequest.id, payload = withoutSensors))
        runCurrent()
        online = vm.state.value.connection as ConnectionState.Online
        assertEquals(withoutSensors, online.metrics)
        assertNull(online.metricsError)
        end(vm)
    }

    @Test
    fun `disconnect resets backoff after successful session`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm()
        val first = startOnline(vm)

        first.disconnect("обрыв")
        runCurrent()
        assertEquals(ConnectionState.Backoff(1, "обрыв"), vm.state.value.connection)
        assertTrue(first.closed)
        assertEquals(1, transports.created.size)

        advance(999L)
        assertEquals(1, transports.created.size)
        advance(1L)
        assertEquals(2, transports.created.size)
        assertEquals(ConnectionState.Connecting, vm.state.value.connection)

        transports.current.ready()
        runCurrent()
        assertTrue(vm.state.value.connection is ConnectionState.Online)
        end(vm)
    }

    @Test
    fun `failed handshakes back off one two five ten seconds`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm()
        vm.onStart()
        runCurrent()

        val expected = listOf(1, 2, 5, 10, 10)
        expected.forEachIndexed { index, seconds ->
            assertEquals(ConnectionState.Connecting, vm.state.value.connection)
            assertEquals(index + 1, transports.created.size)
            transports.current.disconnect("нет связи")
            runCurrent()
            assertEquals(ConnectionState.Backoff(seconds, "нет связи"), vm.state.value.connection)
            advance(seconds * 1_000L)
        }
        assertEquals(ConnectionState.Connecting, vm.state.value.connection)
        assertEquals(6, transports.created.size)
        end(vm)
    }

    @Test
    fun `fatal error stops reconnect loop until manual retry`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm()
        vm.onStart()
        runCurrent()
        val reason = "Сертификат агента не совпадает с сохранённым"

        transports.current.disconnect(reason, fatal = true)
        runCurrent()
        assertEquals(ConnectionState.Offline(reason), vm.state.value.connection)
        assertEquals(1, transports.created.size)

        advance(60_000L)
        assertEquals(1, transports.created.size)
        assertEquals(ConnectionState.Offline(reason), vm.state.value.connection)

        vm.retry()
        runCurrent()
        assertEquals(2, transports.created.size)
        assertEquals(ConnectionState.Connecting, vm.state.value.connection)
        transports.current.ready()
        runCurrent()
        assertTrue(vm.state.value.connection is ConnectionState.Online)
        end(vm)
    }

    @Test
    fun `stop pauses connection and metrics and start reconnects`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm()
        val first = startOnline(vm)
        val sentBeforeStop = first.sent.size

        end(vm)
        assertTrue(first.closed)
        assertEquals(ConnectionState.Offline(DeviceMessages.PAUSED), vm.state.value.connection)
        advance(10_000L)
        assertEquals(sentBeforeStop, first.sent.size)
        assertEquals(1, transports.created.size)

        val second = startConnecting(vm)
        assertEquals(2, transports.created.size)
        assertEquals(ConnectionState.Connecting, vm.state.value.connection)
        second.ready()
        runCurrent()
        assertTrue(vm.state.value.connection is ConnectionState.Online)
        end(vm)
    }

    @Test
    fun `power sends single request blocks repeats and accepts ack`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm()
        val transport = startOnline(vm)

        vm.requestPower("reboot")
        val frame = transport.sent.filterIsInstance<PowerFrame>().single()
        assertEquals("reboot", frame.payload.action)
        assertEquals(frame.id, frame.payload.requestId)
        assertEquals("reboot", vm.state.value.powerBusyAction)

        vm.requestPower("reboot")
        vm.requestPower("sleep")
        assertEquals(1, transport.sent.filterIsInstance<PowerFrame>().size)

        transport.deliver(PowerAckFrame(id = frame.id, payload = PowerAckPayload(frame.payload.requestId, "reboot")))
        runCurrent()
        assertNull(vm.state.value.powerBusyAction)
        assertEquals(Notice(DeviceMessages.POWER_ACCEPTED, false), vm.state.value.notice)

        vm.clearNotice()
        assertNull(vm.state.value.notice)
        end(vm)
    }

    @Test
    fun `power maps remote errors and ignores foreign ack`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm()
        val transport = startOnline(vm)

        vm.requestPower("sleep")
        val sleepFrame = transport.sent.filterIsInstance<PowerFrame>().single()
        transport.deliver(PowerAckFrame(id = "other", payload = PowerAckPayload("other", "sleep")))
        runCurrent()
        assertEquals("sleep", vm.state.value.powerBusyAction)

        transport.deliver(
            ErrorFrame(
                id = sleepFrame.id,
                payload = ErrorPayload(requestId = sleepFrame.payload.requestId, code = "power_denied", message = "no"),
            ),
        )
        runCurrent()
        assertNull(vm.state.value.powerBusyAction)
        assertEquals(Notice(DeviceMessages.POWER_DENIED, true), vm.state.value.notice)

        vm.requestPower("shutdown")
        val shutdownFrame = transport.sent.filterIsInstance<PowerFrame>().last()
        transport.deliver(
            ErrorFrame(
                id = shutdownFrame.id,
                payload = ErrorPayload(requestId = shutdownFrame.payload.requestId, code = "power_failed", message = "x"),
            ),
        )
        runCurrent()
        assertEquals(Notice(DeviceMessages.POWER_FAILED_REMOTE, true), vm.state.value.notice)
        end(vm)
    }

    @Test
    fun `power timeout clears busy state`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm(powerAckTimeoutMs = 8_000L)
        startOnline(vm)

        vm.requestPower("reboot")
        assertEquals("reboot", vm.state.value.powerBusyAction)
        advance(7_999L)
        assertEquals("reboot", vm.state.value.powerBusyAction)
        advance(1L)
        assertNull(vm.state.value.powerBusyAction)
        assertEquals(Notice(DeviceMessages.POWER_TIMEOUT, true), vm.state.value.notice)
        end(vm)
    }

    @Test
    fun `power rejects unsupported action and offline request`() = runTest(dispatcher) {
        store.upsert(profile())
        val offlineVm = createVm()
        runCurrent()
        offlineVm.requestPower("reboot")
        assertEquals(Notice(DeviceMessages.NOT_CONNECTED, true), offlineVm.state.value.notice)
        assertTrue(transports.created.isEmpty())
        end(offlineVm)

        val restrictedVm = createVm()
        val transport = startOnline(restrictedVm, actions = listOf("sleep"))
        restrictedVm.requestPower("reboot")
        assertEquals(Notice(DeviceMessages.POWER_UNSUPPORTED, true), restrictedVm.state.value.notice)
        assertTrue(transport.sent.filterIsInstance<PowerFrame>().isEmpty())
        end(restrictedVm)
    }

    @Test
    fun `disconnect while power pending reports lost`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm()
        val transport = startOnline(vm)
        vm.requestPower("reboot")
        assertEquals("reboot", vm.state.value.powerBusyAction)

        transport.disconnect("обрыв")
        runCurrent()
        assertNull(vm.state.value.powerBusyAction)
        assertEquals(Notice(DeviceMessages.POWER_LOST, true), vm.state.value.notice)
        end(vm)
    }

    @Test
    fun `console validates sends once and shows result`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm()
        val transport = startOnline(vm)

        assertFalse(vm.runCommand("   "))
        assertEquals(DeviceMessages.EXEC_EMPTY, vm.console.value.inputError)
        assertFalse(vm.runCommand("a".repeat(4097)))
        assertEquals(DeviceMessages.EXEC_TOO_LONG, vm.console.value.inputError)
        assertTrue(transport.sent.filterIsInstance<ExecFrame>().isEmpty())

        assertTrue(vm.runCommand(" uptime "))
        val frame = transport.sent.filterIsInstance<ExecFrame>().single()
        assertEquals("uptime", frame.payload.command)
        assertEquals(15_000, frame.payload.timeoutMs)
        assertEquals(65_536, frame.payload.maxOutputBytes)
        assertTrue(vm.console.value.running)

        assertFalse(vm.runCommand("ls"))
        assertEquals(1, transport.sent.filterIsInstance<ExecFrame>().size)

        val result = ExecResultPayload(
            requestId = frame.payload.requestId,
            exitCode = 0,
            stdout = "up 1 day\n",
            stderr = "",
            truncated = false,
            timedOut = false,
            durationMs = 12L,
        )
        transport.deliver(ExecResultFrame(id = frame.id, payload = result))
        runCurrent()
        assertFalse(vm.console.value.running)
        assertEquals(result, vm.console.value.entries.last().result)
        assertEquals(listOf("uptime"), vm.console.value.history)
        end(vm)
    }

    @Test
    fun `console timeout guard and remote error finish command`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm()
        val transport = startOnline(vm)

        vm.setConsoleTimeout(5_000)
        assertTrue(vm.runCommand("sleep 10"))
        val first = transport.sent.filterIsInstance<ExecFrame>().single()
        assertEquals(5_000, first.payload.timeoutMs)
        advance(5_000L + ConsoleController.EXEC_GUARD_GRACE_MS)
        assertFalse(vm.console.value.running)
        assertEquals(DeviceMessages.EXEC_TIMEOUT, vm.console.value.entries.last().error)

        assertTrue(vm.runCommand("false"))
        val second = transport.sent.filterIsInstance<ExecFrame>().last()
        transport.deliver(
            ErrorFrame(
                id = second.id,
                payload = ErrorPayload(requestId = second.payload.requestId, code = "exec_failed", message = "exec failed"),
            ),
        )
        runCurrent()
        assertFalse(vm.console.value.running)
        assertEquals("exec failed", vm.console.value.entries.last().error)

        vm.clearConsoleError()
        assertNull(vm.console.value.inputError)
        end(vm)
    }

    @Test
    fun `console offline and lost connection`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm()
        runCurrent()
        assertFalse(vm.runCommand("uptime"))
        assertEquals(DeviceMessages.EXEC_NO_CONNECTION, vm.console.value.inputError)

        val transport = startOnline(vm)
        assertTrue(vm.runCommand("top"))
        assertTrue(vm.console.value.running)
        transport.disconnect("обрыв")
        runCurrent()
        assertFalse(vm.console.value.running)
        assertEquals(DeviceMessages.EXEC_LOST, vm.console.value.entries.last().error)
        end(vm)
    }

    @Test
    fun `update address validates persists and reconnects`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm()
        val first = startOnline(vm)

        assertEquals(DeviceMessages.PAIR_HOST, vm.updateAddress("", "8787"))
        assertEquals(DeviceMessages.PAIR_PORT, vm.updateAddress("agent.local", "70000"))
        assertEquals(DeviceMessages.PAIR_PORT, vm.updateAddress("agent.local", ""))
        assertNull(vm.updateAddress("agent.local", "8787"))
        assertEquals(1, transports.created.size)

        assertNull(vm.updateAddress("10.0.0.2", "9000"))
        runCurrent()
        assertEquals("10.0.0.2", vm.state.value.profile?.host)
        assertEquals(9000, vm.state.value.profile?.port)
        assertEquals("10.0.0.2", store.get(Profile.SLOT_SERVER)?.host)
        assertEquals(9000, store.get(Profile.SLOT_SERVER)?.port)
        assertTrue(first.closed)
        assertEquals(2, transports.created.size)
        assertEquals("10.0.0.2", transports.current.profile.host)
        assertEquals(9000, transports.current.profile.port)
        assertEquals(ConnectionState.Connecting, vm.state.value.connection)
        end(vm)

        val emptyVm = createVm(slot = Profile.SLOT_LAPTOP)
        runCurrent()
        assertEquals(DeviceMessages.PROFILE_MISSING, emptyVm.updateAddress("agent.local", "8787"))
        end(emptyVm)
    }

    @Test
    fun `unpair deletes profile stops transport and resets console`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm()
        val transport = startOnline(vm)
        assertTrue(vm.runCommand("uptime"))

        vm.unpair()
        runCurrent()
        assertNull(vm.state.value.profile)
        assertEquals(ConnectionState.NotPaired, vm.state.value.connection)
        assertTrue(store.loadAll().isEmpty())
        assertFalse(File(temp.root, ProfileStore.FILE_NAME).exists())
        assertTrue(transport.closed)
        assertFalse(vm.console.value.running)
        assertTrue(vm.console.value.entries.isEmpty())
        end(vm)
    }

    @Test
    fun `forgetting notice clears power message`() = runTest(dispatcher) {
        store.upsert(profile())
        val vm = createVm()
        startOnline(vm)
        vm.requestPower("reboot")
        vm.clearNotice()
        assertNull(vm.state.value.notice)
        end(vm)
    }
}
