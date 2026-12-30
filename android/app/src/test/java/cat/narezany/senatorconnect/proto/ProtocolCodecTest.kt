package cat.narezany.senatorconnect.proto

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class ProtocolCodecTest {

    private fun badRequest(text: String): ProtocolException {
        val error = assertThrows(ProtocolException::class.java) { ProtocolCodec.decode(text) }
        assertEquals("bad_request", error.code)
        return error
    }

    @Test
    fun `all vector frames decode and roundtrip`() {
        val frames = vectorSection("frames")
        assertTrue(frames.size >= 17)
        frames.forEach { (type, element) ->
            val frame = ProtocolCodec.decode(element.toString())
            assertEquals(type, frame.type)

            val encoded = ProtocolCodec.encode(frame)
            assertEquals(frame, ProtocolCodec.decode(encoded))

            val envelope = Json.parseToJsonElement(encoded).jsonObject
            assertEquals(1, envelope.getValue("v").jsonPrimitive.int)
            assertEquals(type, envelope.getValue("type").jsonPrimitive.content)
            val originalId = (element as JsonObject)["id"]
            if (originalId == null) {
                assertFalse(envelope.containsKey("id"))
            } else {
                assertEquals(originalId.jsonPrimitive.content, envelope.getValue("id").jsonPrimitive.content)
            }
            assertTrue(envelope.getValue("payload") is JsonObject)
        }
    }

    @Test
    fun `metrics vector keeps every field`() {
        val frame = ProtocolCodec.decode(vectorFrame("metrics").toString()) as MetricsFrame
        val payload = frame.payload
        assertEquals("m-1", frame.id)
        assertEquals(1767000000L, payload.ts)
        assertEquals("linux-host", payload.hostname)
        assertEquals("Debian GNU/Linux 13", payload.os)
        assertEquals("6.12.0-1-amd64", payload.kernel)
        assertEquals("amd64", payload.arch)
        assertEquals(123456L, payload.uptimeSec)
        assertEquals(12.5, payload.cpu.percent, 0.0)
        assertEquals(0.42, payload.cpu.load1, 0.0)
        assertEquals(4, payload.cpu.cores)
        assertEquals(16_777_216_000L, payload.memory.total)
        assertEquals(8_000_000_000L, payload.memory.used)
        assertEquals(7_000_000_000L, payload.memory.available)
        assertEquals("/", payload.disk.path)
        assertEquals(42.0, payload.disk.percent, 0.0)
        assertEquals(1200.5, payload.network.rxBps, 0.0)
        assertEquals(340.2, payload.network.txBps, 0.0)
        assertEquals(1, payload.network.interfaces.size)
        assertEquals("enp0s25", payload.network.interfaces[0].name)
        assertEquals(41.0, payload.tempCpuC!!, 0.0)
        assertEquals("Test GPU", payload.gpu?.name)
        assertEquals(50.0, payload.gpu?.tempC!!, 0.0)
        assertEquals(3.0, payload.gpu?.utilPercent!!, 0.0)
        assertEquals(PowerCapabilities(reboot = true, shutdown = true, sleep = true), payload.power)
    }

    @Test
    fun `metrics optional sensors may be absent or null`() {
        val absent = """
            {"v":1,"type":"metrics","payload":{"ts":1,"hostname":"h","os":"o","kernel":"k","arch":"a",
            "uptime_sec":5,"cpu":{"percent":1,"load1":0.1,"load5":0.2,"load15":0.3,"cores":2},
            "memory":{"total":10,"used":4,"available":6},"disk":{"path":"/","total":10,"used":3,"percent":30},
            "network":{"rx_bps":0,"tx_bps":0}}}
        """.trimIndent()
        val frame = ProtocolCodec.decode(absent) as MetricsFrame
        assertNull(frame.payload.tempCpuC)
        assertNull(frame.payload.gpu)
        assertNull(frame.payload.power)
        assertTrue(frame.payload.network.interfaces.isEmpty())
        assertEquals(0L, frame.payload.memory.swapTotal)

        val explicitNulls = absent.replace(
            "\"network\":{\"rx_bps\":0,\"tx_bps\":0}",
            "\"network\":{\"rx_bps\":0,\"tx_bps\":0},\"temp_cpu_c\":null,\"gpu\":null",
        )
        val withNulls = ProtocolCodec.decode(explicitNulls) as MetricsFrame
        assertNull(withNulls.payload.tempCpuC)
        assertNull(withNulls.payload.gpu)
    }

    @Test
    fun `exec vector and defaults`() {
        val frame = ProtocolCodec.decode(vectorFrame("exec").toString()) as ExecFrame
        assertEquals("e-1", frame.id)
        assertEquals("req-1", frame.payload.requestId)
        assertEquals("uptime", frame.payload.command)
        assertEquals(15000, frame.payload.timeoutMs)
        assertEquals(65536, frame.payload.maxOutputBytes)

        val minimal = """{"v":1,"type":"exec","payload":{"request_id":"r","command":"ls"}}"""
        val decoded = ProtocolCodec.decode(minimal) as ExecFrame
        assertEquals(ProtocolCodec.DEFAULT_TIMEOUT_MS, decoded.payload.timeoutMs)
        assertEquals(ProtocolCodec.DEFAULT_OUTPUT_BYTES, decoded.payload.maxOutputBytes)
    }

    @Test
    fun `exec limits are validated`() {
        fun execFrame(command: String = "ls", timeout: Int = 15000, maxOutput: Int = 65536): String =
            """{"v":1,"type":"exec","payload":{"request_id":"r","command":"$command","timeout_ms":$timeout,"max_output_bytes":$maxOutput}}"""

        ProtocolCodec.decode(execFrame(command = "a".repeat(4096), timeout = 100, maxOutput = 1))
        ProtocolCodec.decode(execFrame(timeout = 60000, maxOutput = 262144))

        badRequest(execFrame(command = ""))
        badRequest(execFrame(command = "   "))
        badRequest(execFrame(command = "a".repeat(4097)))
        badRequest(execFrame(timeout = 99))
        badRequest(execFrame(timeout = 60001))
        badRequest(execFrame(maxOutput = 0))
        badRequest(execFrame(maxOutput = 262145))
        badRequest("""{"v":1,"type":"exec","payload":{"request_id":"r","command":"ls","timeout_ms":3000000000}}""")
    }

    @Test
    fun `power actions are validated`() {
        listOf("reboot", "shutdown", "sleep").forEach { action ->
            val text = """{"v":1,"type":"power","id":"p","payload":{"request_id":"r","action":"$action"}}"""
            val frame = ProtocolCodec.decode(text) as PowerFrame
            assertEquals(action, frame.payload.action)
        }
        badRequest("""{"v":1,"type":"power","payload":{"request_id":"r","action":"halt"}}""")
        badRequest("""{"v":1,"type":"power","payload":{"request_id":"r"}}""")
    }

    @Test
    fun `error frame allows optional references`() {
        val full = ProtocolCodec.decode(vectorFrame("error").toString()) as ErrorFrame
        assertEquals("e-2", full.id)
        assertEquals("req-3", full.payload.requestId)
        assertEquals("bad_request", full.payload.code)
        assertEquals("empty command", full.payload.message)

        val minimal = ProtocolCodec.decode("""{"v":1,"type":"error","payload":{"code":"internal","message":"oops"}}""") as ErrorFrame
        assertNull(minimal.id)
        assertNull(minimal.payload.requestId)
        assertEquals("internal", minimal.payload.code)
    }

    @Test
    fun `empty payload frames reject extra fields`() {
        badRequest("""{"v":1,"type":"ping","payload":{"x":1}}""")
        badRequest("""{"v":1,"type":"metrics_request","payload":{"x":1}}""")
        val ping = ProtocolCodec.decode("""{"v":1,"type":"ping","payload":{}}""") as PingFrame
        assertNull(ping.id)
    }

    @Test
    fun `encode omits absent id and emits envelope`() {
        val hello = HelloFrame(payload = HelloPayload(clientPub = "ab".repeat(32), clientNonce = "cd".repeat(32)))
        val encoded = Json.parseToJsonElement(ProtocolCodec.encode(hello)).jsonObject
        assertEquals(1, encoded.getValue("v").jsonPrimitive.int)
        assertEquals("hello", encoded.getValue("type").jsonPrimitive.content)
        assertFalse(encoded.containsKey("id"))
        val payload = encoded.getValue("payload").jsonObject
        assertEquals("ab".repeat(32), payload.getValue("client_pub").jsonPrimitive.content)
        assertEquals("cd".repeat(32), payload.getValue("client_nonce").jsonPrimitive.content)

        val ping = Json.parseToJsonElement(ProtocolCodec.encode(PingFrame(id = "p-1"))).jsonObject
        assertEquals("p-1", ping.getValue("id").jsonPrimitive.content)
        assertTrue(ping.getValue("payload").jsonObject.isEmpty())
    }

    @Test
    fun `broken json and malformed envelopes are rejected`() {
        badRequest("")
        badRequest("{not json")
        badRequest("[]")
        badRequest("{}")
        badRequest("""{"v":2,"type":"ping","payload":{}}""")
        badRequest("""{"v":"1","type":"ping","payload":{}}""")
        badRequest("""{"type":"ping","payload":{}}""")
        badRequest("""{"v":1,"payload":{}}""")
        badRequest("""{"v":1,"type":5,"payload":{}}""")
        badRequest("""{"v":1,"type":"ping","id":5,"payload":{}}""")
        badRequest("""{"v":1,"type":"ping"}""")
        badRequest("""{"v":1,"type":"ping","payload":[]}""")
        badRequest("""{"v":1,"type":"unknown","payload":{}}""")
        badRequest("""{"v":1,"type":"pair_begin","payload":{"code":"7K3M9Q2X4B8D"}}""")
        badRequest("""{"v":1,"type":"error","payload":{"code":"internal"}}""")
    }

    @Test
    fun `oversized frames are rejected by utf8 byte size`() {
        val ascii = "{\"v\":1,\"type\":\"ping\",\"id\":\"" + "a".repeat(ProtocolCodec.MAX_FRAME_BYTES) + "\",\"payload\":{}}"
        assertEquals("bad_request", badRequest(ascii).code)

        // Длина в символах меньше лимита, но в UTF-8 байтах — больше.
        val cyrillic = "{\"v\":1,\"type\":\"ping\",\"id\":\"" + "я".repeat(40000) + "\",\"payload\":{}}"
        assertTrue(cyrillic.length < ProtocolCodec.MAX_FRAME_BYTES)
        assertTrue(cyrillic.toByteArray(Charsets.UTF_8).size > ProtocolCodec.MAX_FRAME_BYTES)
        assertEquals("bad_request", badRequest(cyrillic).code)
    }

    @Test
    fun `frame close to limit is accepted`() {
        val overhead = "{\"v\":1,\"type\":\"ping\",\"id\":\"\",\"payload\":{}}".toByteArray(Charsets.UTF_8).size
        val id = "a".repeat(ProtocolCodec.MAX_FRAME_BYTES - overhead)
        val text = "{\"v\":1,\"type\":\"ping\",\"id\":\"$id\",\"payload\":{}}"
        assertEquals(ProtocolCodec.MAX_FRAME_BYTES, text.toByteArray(Charsets.UTF_8).size)
        val frame = ProtocolCodec.decode(text) as PingFrame
        assertEquals(id, frame.id)
    }

    @Test
    fun `pair vectors decode to typed payloads`() {
        val begin = ProtocolCodec.decode(vectorFrame("pair_begin").toString()) as PairBeginFrame
        assertEquals(vectorSection("pair").text("code"), begin.payload.code)
        assertEquals(vectorSection("pair").text("client_nonce"), begin.payload.clientNonce)

        val challenge = ProtocolCodec.decode(vectorFrame("pair_challenge").toString()) as PairChallengeFrame
        assertNotNull(challenge.payload.proof)
        assertEquals(vectorSection("cert_sha256_example").text("sha256_hex"), challenge.payload.certSha256)

        val ok = ProtocolCodec.decode(vectorFrame("pair_ok").toString()) as PairOkFrame
        assertEquals(1767000000L, ok.payload.pairedAt)
        assertEquals("linux-host", ok.payload.serverName)

        val authOk = ProtocolCodec.decode(vectorFrame("auth_ok").toString()) as AuthOkFrame
        assertEquals(listOf("reboot", "shutdown", "sleep"), authOk.payload.actions)
        assertEquals("0.1.0", authOk.payload.agentVersion)
    }
}
