package cat.narezany.senatorconnect.proto

import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put

class ProtocolException(val code: String, message: String) : Exception(message)

/** Кодирование/декодирование конверта {"v":1,"type","id","payload"} с проверкой лимитов. */
object ProtocolCodec {
    const val VERSION = 1
    const val MAX_FRAME_BYTES = 65536
    const val MAX_COMMAND_LENGTH = 4096
    const val MIN_TIMEOUT_MS = 100
    const val MAX_TIMEOUT_MS = 60000
    const val DEFAULT_TIMEOUT_MS = 15000
    const val MAX_OUTPUT_BYTES = 262144
    const val DEFAULT_OUTPUT_BYTES = 65536

    private val json = Json {
        ignoreUnknownKeys = true
        encodeDefaults = false
        explicitNulls = false
    }

    fun encode(frame: Frame): String = encodeToElement(frame).toString()

    fun encodeToElement(frame: Frame): JsonObject = buildJsonObject {
        put("v", VERSION)
        put("type", frame.type)
        frame.id?.let { put("id", it) }
        put("payload", encodePayload(frame))
    }

    fun decode(text: String): Frame {
        if (text.toByteArray(Charsets.UTF_8).size > MAX_FRAME_BYTES) {
            throw ProtocolException("bad_request", "frame too large")
        }
        val root = try {
            json.parseToJsonElement(text)
        } catch (error: SerializationException) {
            throw ProtocolException("bad_request", "invalid json")
        }
        val obj = root as? JsonObject ?: throw ProtocolException("bad_request", "envelope must be object")
        val versionPrimitive = obj["v"] as? JsonPrimitive
        val version = if (versionPrimitive != null && !versionPrimitive.isString) versionPrimitive.intOrNull else null
        if (version != VERSION) throw ProtocolException("bad_request", "unsupported protocol version")
        val type = (obj["type"] as? JsonPrimitive)?.takeIf { it.isString }?.content
            ?: throw ProtocolException("bad_request", "missing type")
        val id = when (val raw = obj["id"]) {
            null -> null
            is JsonPrimitive -> if (raw.isString) raw.content else throw ProtocolException("bad_request", "id must be string")
            else -> throw ProtocolException("bad_request", "id must be string")
        }
        val payload = obj["payload"] as? JsonObject
            ?: throw ProtocolException("bad_request", "payload must be object")
        return decodePayload(type, id, payload)
    }

    private fun encodePayload(frame: Frame): JsonElement = when (frame) {
        is PairBeginFrame -> json.encodeToJsonElement(PairBeginPayload.serializer(), frame.payload)
        is PairChallengeFrame -> json.encodeToJsonElement(PairChallengePayload.serializer(), frame.payload)
        is PairFinishFrame -> json.encodeToJsonElement(PairFinishPayload.serializer(), frame.payload)
        is PairOkFrame -> json.encodeToJsonElement(PairOkPayload.serializer(), frame.payload)
        is HelloFrame -> json.encodeToJsonElement(HelloPayload.serializer(), frame.payload)
        is ChallengeFrame -> json.encodeToJsonElement(ChallengePayload.serializer(), frame.payload)
        is AuthFrame -> json.encodeToJsonElement(AuthPayload.serializer(), frame.payload)
        is AuthOkFrame -> json.encodeToJsonElement(AuthOkPayload.serializer(), frame.payload)
        is PingFrame -> json.encodeToJsonElement(EmptyPayload.serializer(), EmptyPayload)
        is PongFrame -> json.encodeToJsonElement(PongPayload.serializer(), frame.payload)
        is MetricsRequestFrame -> json.encodeToJsonElement(EmptyPayload.serializer(), EmptyPayload)
        is MetricsFrame -> json.encodeToJsonElement(MetricsPayload.serializer(), frame.payload)
        is ExecFrame -> json.encodeToJsonElement(ExecPayload.serializer(), frame.payload)
        is ExecResultFrame -> json.encodeToJsonElement(ExecResultPayload.serializer(), frame.payload)
        is PowerFrame -> json.encodeToJsonElement(PowerPayload.serializer(), frame.payload)
        is PowerAckFrame -> json.encodeToJsonElement(PowerAckPayload.serializer(), frame.payload)
        is ErrorFrame -> json.encodeToJsonElement(ErrorPayload.serializer(), frame.payload)
    }

    private fun decodePayload(type: String, id: String?, payload: JsonObject): Frame = try {
        when (type) {
            "pair_begin" -> PairBeginFrame(id, decode(PairBeginPayload.serializer(), payload))
            "pair_challenge" -> PairChallengeFrame(id, decode(PairChallengePayload.serializer(), payload))
            "pair_finish" -> PairFinishFrame(id, decode(PairFinishPayload.serializer(), payload))
            "pair_ok" -> PairOkFrame(id, decode(PairOkPayload.serializer(), payload))
            "hello" -> HelloFrame(id, decode(HelloPayload.serializer(), payload))
            "challenge" -> ChallengeFrame(id, decode(ChallengePayload.serializer(), payload))
            "auth" -> AuthFrame(id, decode(AuthPayload.serializer(), payload))
            "auth_ok" -> AuthOkFrame(id, decode(AuthOkPayload.serializer(), payload))
            "ping" -> { requireEmpty(payload); PingFrame(id) }
            "pong" -> PongFrame(id, decode(PongPayload.serializer(), payload))
            "metrics_request" -> { requireEmpty(payload); MetricsRequestFrame(id) }
            "metrics" -> MetricsFrame(id, decode(MetricsPayload.serializer(), payload))
            "exec" -> ExecFrame(id, decodeValidatedExec(payload))
            "exec_result" -> ExecResultFrame(id, decode(ExecResultPayload.serializer(), payload))
            "power" -> PowerFrame(id, decodeValidatedPower(payload))
            "power_ack" -> PowerAckFrame(id, decode(PowerAckPayload.serializer(), payload))
            "error" -> ErrorFrame(id, decode(ErrorPayload.serializer(), payload))
            else -> throw ProtocolException("bad_request", "unknown frame type")
        }
    } catch (error: SerializationException) {
        throw ProtocolException("bad_request", "invalid payload: ${error.message?.take(120)}")
    } catch (error: IllegalArgumentException) {
        throw ProtocolException("bad_request", error.message ?: "invalid payload")
    }

    private fun requireEmpty(payload: JsonObject) {
        if (payload.isNotEmpty()) throw ProtocolException("bad_request", "payload must be empty")
    }

    private fun decodeValidatedExec(payload: JsonObject): ExecPayload {
        val exec = decode(ExecPayload.serializer(), payload)
        if (exec.command.isBlank() || exec.command.length > MAX_COMMAND_LENGTH) {
            throw ProtocolException("bad_request", "invalid command length")
        }
        if (exec.timeoutMs !in MIN_TIMEOUT_MS..MAX_TIMEOUT_MS) {
            throw ProtocolException("bad_request", "invalid timeout_ms")
        }
        if (exec.maxOutputBytes !in 1..MAX_OUTPUT_BYTES) {
            throw ProtocolException("bad_request", "invalid max_output_bytes")
        }
        return exec
    }

    private fun decodeValidatedPower(payload: JsonObject): PowerPayload {
        val power = decode(PowerPayload.serializer(), payload)
        if (power.action !in POWER_ACTIONS) {
            throw ProtocolException("bad_request", "unsupported power action")
        }
        return power
    }

    private fun <T> decode(serializer: KSerializer<T>, payload: JsonObject): T =
        json.decodeFromJsonElement(serializer, payload)

    val POWER_ACTIONS = setOf("reboot", "shutdown", "sleep")
}
