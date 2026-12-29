package cat.narezany.senatorconnect.net

import cat.narezany.senatorconnect.crypto.Ed25519
import cat.narezany.senatorconnect.data.Profile
import cat.narezany.senatorconnect.proto.Canonical
import cat.narezany.senatorconnect.proto.ErrorFrame
import cat.narezany.senatorconnect.proto.Hex
import cat.narezany.senatorconnect.proto.PairBeginFrame
import cat.narezany.senatorconnect.proto.PairBeginPayload
import cat.narezany.senatorconnect.proto.PairChallengeFrame
import cat.narezany.senatorconnect.proto.PairFinishFrame
import cat.narezany.senatorconnect.proto.PairFinishPayload
import cat.narezany.senatorconnect.proto.PairOkFrame
import cat.narezany.senatorconnect.proto.ProtocolCodec
import cat.narezany.senatorconnect.proto.ProtocolException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.withTimeout

class PairingException(message: String) : Exception(message)

/** Привязка телефона к агенту одноразовым кодом (pair_begin → pair_challenge → pair_finish → pair_ok). */
class PairingClient(private val timeoutMs: Long = 15_000L) {

    suspend fun pair(
        slot: String,
        hostInput: String,
        port: Int,
        codeInput: String,
        clientName: String,
    ): Profile {
        val host = hostInput.trim()
        val code = Canonical.normalizeCode(codeInput)
        validateInputs(host, port, code, clientName)

        val keyPair = Ed25519.generateKeyPair()
        val clientNonce = Hex.randomHex(32)
        val requestId = "pair-${Hex.randomHex(8)}"
        val deferred = CompletableDeferred<Profile>()
        val client = TlsPinning.tofuClient()
        val wsClient = WsClient(client)
        val url = NetSessionTransport.buildWsUrl(host, port)
            ?: throw PairingException("Некорректный адрес агента")

        val session = PairingSession(
            slot = slot,
            host = host,
            port = port,
            code = code,
            clientName = clientName,
            requestId = requestId,
            keys = keyPair,
            clientNonce = clientNonce,
            result = deferred,
        )
        val connection = wsClient.connect(url, session)
        session.connection = connection
        try {
            return withTimeout(timeoutMs) { deferred.await() }
        } catch (_: TimeoutCancellationException) {
            throw PairingException("Нет связи с агентом: таймаут")
        } finally {
            connection.close()
        }
    }

    private fun validateInputs(host: String, port: Int, code: String, clientName: String) {
        if (host.isEmpty() || host.any { it.isWhitespace() || it == '/' || it == ':' }) {
            throw PairingException("Некорректный адрес агента")
        }
        if (port !in 1..65535) throw PairingException("Некорректный порт")
        if (!Canonical.isValidCode(code)) throw PairingException("Код должен состоять из 12 символов")
        if (clientName.isBlank() || clientName.length > 64) throw PairingException("Некорректное имя устройства")
    }
}

/** Состояние одного handshake привязки; держит только данные обмена, без Android API. */
private class PairingSession(
    private val slot: String,
    private val host: String,
    private val port: Int,
    private val code: String,
    private val clientName: String,
    private val requestId: String,
    private val keys: cat.narezany.senatorconnect.crypto.Ed25519KeyPair,
    private val clientNonce: String,
    private val result: CompletableDeferred<Profile>,
) : WsListener {
    @Volatile var connection: WsConnection? = null
    private var stage = 0
    private var serverPub = ""
    private var certSha256 = ""

    override fun onOpen(connection: WsConnection) {
        this.connection = connection
        val frame = PairBeginFrame(
            id = requestId,
            payload = PairBeginPayload(code, keys.publicHex, clientName, clientNonce),
        )
        connection.send(ProtocolCodec.encode(frame))
    }

    override fun onMessage(text: String) {
        val frame = try {
            ProtocolCodec.decode(text)
        } catch (_: ProtocolException) {
            fail("Сервер прислал некорректный ответ")
            return
        }
        if (frame.id != null && frame.id != requestId) {
            fail("Ответ сервера не соответствует запросу")
            return
        }
        if (frame is ErrorFrame) {
            fail(mapPairError(frame.payload.code, frame.payload.message))
            return
        }
        if (stage == 0) handleChallenge(frame) else handleResult(frame)
    }

    override fun onFailure(error: Throwable) {
        fail("Нет связи с агентом")
    }

    override fun onClosed(code: Int, reason: String) {
        fail("Соединение закрыто агентом")
    }

    private fun handleChallenge(frame: cat.narezany.senatorconnect.proto.Frame) {
        val challenge = frame as? PairChallengeFrame ?: run {
            fail("Неожиданный ответ сервера")
            return
        }
        val payload = challenge.payload
        val validHex = Hex.isPublicKey(payload.serverPub) &&
            Hex.isNonce(payload.serverNonce) &&
            Hex.isPublicKey(payload.proof) &&
            Hex.isPublicKey(payload.certSha256)
        if (!validHex) {
            fail("Сервер не прошёл проверку")
            return
        }
        val canonical = Canonical.build(
            Canonical.DOMAIN_PAIR,
            keys.publicHex,
            payload.serverPub,
            clientNonce,
            payload.serverNonce,
        )
        val expectedProof = Canonical.proof(code, canonical)
        if (!Hex.constantTimeEquals(expectedProof, payload.proof)) {
            fail("Сервер не подтвердил код")
            return
        }
        val signature = Ed25519.signHex(keys.seedHex, canonical.toByteArray(Charsets.UTF_8))
        serverPub = payload.serverPub
        certSha256 = payload.certSha256
        stage = 1
        val finish = PairFinishFrame(id = requestId, payload = PairFinishPayload(signature))
        connection?.send(ProtocolCodec.encode(finish))
    }

    private fun handleResult(frame: cat.narezany.senatorconnect.proto.Frame) {
        val ok = frame as? PairOkFrame ?: run {
            fail("Неожиданный ответ сервера")
            return
        }
        val payload = ok.payload
        if (!Hex.constantTimeEquals(payload.serverPub, serverPub) ||
            !Hex.constantTimeEquals(payload.certSha256, certSha256)
        ) {
            fail("Сервер не прошёл проверку")
            return
        }
        val profile = Profile(
            slot = slot,
            name = payload.serverName,
            host = host,
            port = port,
            serverPub = payload.serverPub,
            certSha256 = payload.certSha256,
            clientPub = keys.publicHex,
            clientPrivSeed = keys.seedHex,
            pairedAt = payload.pairedAt,
        )
        result.complete(profile)
        connection?.close()
    }

    private fun fail(message: String) {
        result.completeExceptionally(PairingException(message))
        connection?.close()
    }

    private fun mapPairError(code: String, message: String): String = when (code) {
        "pair_invalid_code" -> "Неверный код"
        "pair_expired" -> "Код истёк"
        "pair_too_many_attempts" -> "Слишком много попыток, запросите новый код"
        "pair_bad_signature" -> "Сервер отклонил подпись"
        "bad_request" -> "Агент отклонил запрос: ${message.take(120)}"
        else -> "Ошибка привязки: $code"
    }
}
