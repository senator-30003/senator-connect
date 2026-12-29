package cat.narezany.senatorconnect.vm

import cat.narezany.senatorconnect.proto.ExecFrame
import cat.narezany.senatorconnect.proto.ExecResultPayload
import cat.narezany.senatorconnect.proto.Frame
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ConsoleControllerTest {

    private fun TestScope.newController(
        online: Boolean = true,
        sendResult: Boolean = true,
    ): Pair<ConsoleController, MutableList<Frame>> {
        val sent = mutableListOf<Frame>()
        val controller = ConsoleController(
            scope = this,
            sendFrame = { frame ->
                if (sendResult) sent.add(frame)
                sendResult
            },
            isOnline = { online },
        )
        return controller to sent
    }

    @Test
    fun `empty and too long commands are rejected locally`() = runTest {
        val (controller, sent) = newController()
        assertFalse(controller.runCommand("   "))
        assertEquals(DeviceMessages.EXEC_EMPTY, controller.state.value.inputError)
        assertTrue(sent.isEmpty())

        assertFalse(controller.runCommand("a".repeat(4097)))
        assertEquals(DeviceMessages.EXEC_TOO_LONG, controller.state.value.inputError)
        assertTrue(sent.isEmpty())

        controller.clearError()
        assertNull(controller.state.value.inputError)
    }

    @Test
    fun `offline and send failure do not create pending command`() = runTest {
        val (offline, offlineSent) = newController(online = false)
        assertFalse(offline.runCommand("uptime"))
        assertEquals(DeviceMessages.EXEC_NO_CONNECTION, offline.state.value.inputError)
        assertFalse(offline.state.value.running)
        assertTrue(offlineSent.isEmpty())

        val (failing, _) = newController(sendResult = false)
        assertFalse(failing.runCommand("uptime"))
        assertEquals(DeviceMessages.EXEC_SEND_FAILED, failing.state.value.inputError)
        assertFalse(failing.state.value.running)
        assertTrue(failing.state.value.entries.isEmpty())
    }

    @Test
    fun `accepted command sends one exec and blocks repeats until result`() = runTest {
        val (controller, sent) = newController()
        assertTrue(controller.runCommand("  uptime  "))
        assertEquals(1, sent.size)
        val frame = sent.single() as ExecFrame
        assertEquals("uptime", frame.payload.command)
        assertEquals(15000, frame.payload.timeoutMs)
        assertEquals(65536, frame.payload.maxOutputBytes)
        assertNotNull(frame.id)
        assertEquals(frame.id, frame.payload.requestId)
        assertTrue(controller.state.value.running)
        assertNull(controller.state.value.inputError)
        assertEquals(listOf("uptime"), controller.state.value.history)

        assertFalse(controller.runCommand("ls"))
        assertEquals(1, sent.size)
        assertTrue(controller.state.value.running)

        val result = ExecResultPayload(
            requestId = frame.payload.requestId,
            exitCode = 0,
            stdout = "up 1 day\n",
            stderr = "",
            truncated = false,
            timedOut = false,
            durationMs = 12,
        )
        controller.onResult(result)
        assertFalse(controller.state.value.running)
        assertEquals(result, controller.state.value.entries.last().result)
        assertNull(controller.state.value.entries.last().error)

        assertTrue(controller.runCommand("ls"))
        assertEquals(2, sent.size)
        assertEquals(listOf("uptime", "ls"), controller.state.value.history)
    }

    @Test
    fun `result with foreign request id is ignored`() = runTest {
        val (controller, sent) = newController()
        assertTrue(controller.runCommand("uptime"))
        val frame = sent.single() as ExecFrame
        controller.onResult(
            ExecResultPayload("foreign", 0, "x", "", false, false, 1),
        )
        assertTrue(controller.state.value.running)
        assertNull(controller.state.value.entries.last().result)

        controller.onResult(
            ExecResultPayload(frame.payload.requestId, 0, "ok", "", false, false, 1),
        )
        assertFalse(controller.state.value.running)
    }

    @Test
    fun `duplicate history entries move to the end without duplicates`() = runTest {
        val (controller, sent) = newController()
        listOf("uptime", "ls", "uptime").forEach { command ->
            assertTrue(controller.runCommand(command))
            val frame = sent.last() as ExecFrame
            controller.onResult(ExecResultPayload(frame.payload.requestId, 0, "", "", false, false, 1))
        }
        assertEquals(listOf("ls", "uptime"), controller.state.value.history)
        assertEquals(listOf("uptime", "ls", "uptime"), controller.state.value.entries.map { it.command })
    }

    @Test
    fun `timeout guard fails command and late result is ignored`() = runTest {
        val (controller, sent) = newController()
        controller.setTimeout(5000)
        assertTrue(controller.runCommand("sleep 100"))
        val frame = sent.single() as ExecFrame
        assertEquals(5000, frame.payload.timeoutMs)

        advanceTimeBy(5000 + ConsoleController.EXEC_GUARD_GRACE_MS - 1)
        runCurrent()
        assertTrue(controller.state.value.running)

        advanceTimeBy(1)
        runCurrent()
        assertFalse(controller.state.value.running)
        assertEquals(DeviceMessages.EXEC_TIMEOUT, controller.state.value.entries.last().error)

        controller.onResult(ExecResultPayload(frame.payload.requestId, 0, "late", "", false, false, 1))
        assertNull(controller.state.value.entries.last().result)
        assertEquals(DeviceMessages.EXEC_TIMEOUT, controller.state.value.entries.last().error)
    }

    @Test
    fun `unknown timeout value is ignored`() = runTest {
        val (controller, _) = newController()
        controller.setTimeout(1000)
        assertEquals(15000, controller.state.value.timeoutMs)
        controller.setTimeout(60000)
        assertEquals(60000, controller.state.value.timeoutMs)
    }

    @Test
    fun `error and disconnect finish pending command`() = runTest {
        val (controller, sent) = newController()
        assertTrue(controller.runCommand("uptime"))
        controller.onError("exec failed")
        assertFalse(controller.state.value.running)
        assertEquals("exec failed", controller.state.value.entries.last().error)

        assertTrue(controller.runCommand("ls"))
        assertTrue(controller.state.value.running)
        controller.onDisconnected()
        assertFalse(controller.state.value.running)
        assertEquals(DeviceMessages.EXEC_LOST, controller.state.value.entries.last().error)
        assertEquals(2, sent.size)
    }

    @Test
    fun `entries and history are trimmed to limits`() = runTest {
        val (controller, sent) = newController()
        repeat(ConsoleController.MAX_ENTRIES + 5) { index ->
            assertTrue(controller.runCommand("cmd-$index"))
            val frame = sent.last() as ExecFrame
            controller.onResult(ExecResultPayload(frame.payload.requestId, 0, "out", "", false, false, 1))
        }
        assertEquals(ConsoleController.MAX_ENTRIES, controller.state.value.entries.size)
        assertEquals("cmd-5", controller.state.value.entries.first().command)
        assertEquals("cmd-${ConsoleController.MAX_ENTRIES + 4}", controller.state.value.entries.last().command)
        assertEquals(ConsoleController.MAX_HISTORY, controller.state.value.history.size)
        assertEquals("cmd-${ConsoleController.MAX_ENTRIES + 4}", controller.state.value.history.last())
    }

    @Test
    fun `reset clears pending and entries but can keep timeout`() = runTest {
        val (controller, _) = newController()
        controller.setTimeout(60000)
        assertTrue(controller.runCommand("uptime"))
        controller.reset(keepTimeout = true)
        assertFalse(controller.state.value.running)
        assertTrue(controller.state.value.entries.isEmpty())
        assertEquals(60000, controller.state.value.timeoutMs)

        controller.reset(keepTimeout = false)
        assertEquals(15000, controller.state.value.timeoutMs)
    }
}
