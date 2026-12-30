package cat.narezany.senatorconnect.net

import cat.narezany.senatorconnect.crypto.Ed25519
import cat.narezany.senatorconnect.data.Profile
import cat.narezany.senatorconnect.proto.AuthFrame
import cat.narezany.senatorconnect.proto.AuthOkFrame
import cat.narezany.senatorconnect.proto.AuthPayload
import cat.narezany.senatorconnect.proto.Canonical
import cat.narezany.senatorconnect.proto.ChallengeFrame
import cat.narezany.senatorconnect.proto.ErrorFrame
import cat.narezany.senatorconnect.proto.Frame
import cat.narezany.senatorconnect.proto.HelloFrame
import cat.narezany.senatorconnect.proto.HelloPayload
import cat.narezany.senatorconnect.proto.Hex

data class AgentInfo(
    val agentVersion: String,
    val hostname: String,
    val actions: List<String>,
)

sealed interface HandshakeOutcome {
    data class SendAuth(val frame: AuthFrame) : HandshakeOutcome
    data class Ready(val info: AgentInfo) : HandshakeOutcome
    data class Failed(val message: String) : HandshakeOutcome
}

/** Клиентская часть обычного подключения: hello → challenge → verify server → auth → auth_ok. */
class AuthHandshake(
    private val profile: Profile,
    private val clientNonce: String = Hex.randomHex(32),
) {
    fun helloFrame(): HelloFrame = HelloFrame(payload = HelloPayload(profile.clientPub, clientNonce))

    fun onFrame(frame: Frame): HandshakeOutcome = when (frame) {
        is ChallengeFrame -> onChallenge(frame)
        is AuthOkFrame -> HandshakeOutcome.Ready(
            AgentInfo(frame.payload.agentVersion, frame.payload.hostname, frame.payload.actions),
        )
        is ErrorFrame -> HandshakeOutcome.Failed(authErrorMessage(frame.payload.code, frame.payload.message))
        else -> HandshakeOutcome.Failed("Неожиданный кадр от сервера: ${frame.type}")
    }

    private fun onChallenge(frame: ChallengeFrame): HandshakeOutcome {
        val payload = frame.payload
        if (!Hex.constantTimeEquals(payload.serverPub, profile.serverPub)) {
            return HandshakeOutcome.Failed("Ключ сервера не совпадает с сохранённым")
        }
        if (!Hex.isNonce(payload.serverNonce) || !Hex.isSignature(payload.sig)) {
            return HandshakeOutcome.Failed("Некорректный challenge от сервера")
        }
        val canonical = try {
            Canonical.buildBytes(
                Canonical.DOMAIN_AUTH,
                profile.clientPub,
                profile.serverPub,
                clientNonce,
                payload.serverNonce,
            )
        } catch (_: IllegalArgumentException) {
            return HandshakeOutcome.Failed("Некорректные ключи или nonce")
        }
        if (!Ed25519.verifyHex(payload.serverPub, canonical, payload.sig)) {
            return HandshakeOutcome.Failed("Неверная подпись сервера")
        }
        val clientSignature = Ed25519.signHex(profile.clientPrivSeed, canonical)
        return HandshakeOutcome.SendAuth(AuthFrame(payload = AuthPayload(clientSignature)))
    }

    companion object {
        fun authErrorMessage(code: String, serverMessage: String): String = when (code) {
            "unauthorized" -> "Устройство не авторизовано на агенте — привяжите заново"
            "bad_request" -> "Агент отклонил рукопожатие: ${serverMessage.take(120)}"
            else -> "Ошибка авторизации: $code"
        }
    }
}
