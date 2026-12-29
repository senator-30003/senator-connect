package cat.narezany.senatorconnect.net

import cat.narezany.senatorconnect.data.Profile
import cat.narezany.senatorconnect.proto.Frame
import cat.narezany.senatorconnect.proto.ProtocolCodec
import cat.narezany.senatorconnect.proto.ProtocolException
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import java.net.ConnectException
import java.net.SocketTimeoutException
import java.net.UnknownHostException
import java.util.concurrent.atomic.AtomicBoolean

/** Соединение с агентом: OkHttp WebSocket с pinning + Ed25519-хендшейк. */
class NetSessionTransport(
    private val profile: Profile,
    private val listener: SessionListener,
) : SessionTransport {
    private val handshake = AuthHandshake(profile)
    private val wsClient = WsClient(TlsPinning.pinnedClient(profile.certSha256))
    private val closedReported = AtomicBoolean(false)

    @Volatile private var connection: WsConnection? = null
    @Volatile private var authenticated = false
    @Volatile private var handshakeFailed = false

    override fun connect() {
        val url = buildWsUrl(profile.host, profile.port)
        if (url == null) {
            reportClosed("Некорректный адрес агента", fatal = true)
            return
        }
        connection = wsClient.connect(url, object : WsListener {
            override fun onOpen(connection: WsConnection) {
                connection.send(ProtocolCodec.encode(handshake.helloFrame()))
            }

            override fun onMessage(text: String) = handleMessage(text)

            override fun onFailure(error: Throwable) {
                reportClosed(describeFailure(error), fatal = handshakeFailed || error.hasPinningFailure())
            }

            override fun onClosed(code: Int, reason: String) {
                val text = reason.ifBlank { "Соединение закрыто агентом" }
                reportClosed(text, fatal = handshakeFailed)
            }
        })
    }

    override fun send(frame: Frame): Boolean {
        val current = connection ?: return false
        if (!authenticated) return false
        return current.send(ProtocolCodec.encode(frame))
    }

    override fun close() {
        connection?.close()
    }

    private fun handleMessage(text: String) {
        val frame = try {
            ProtocolCodec.decode(text)
        } catch (error: ProtocolException) {
            handshakeFailed = true
            connection?.close()
            reportClosed("Агент прислал некорректный кадр: ${error.message}", fatal = true)
            return
        }
        if (authenticated) {
            listener.onFrame(frame)
            return
        }
        when (val outcome = handshake.onFrame(frame)) {
            is HandshakeOutcome.SendAuth -> connection?.send(ProtocolCodec.encode(outcome.frame))
            is HandshakeOutcome.Ready -> {
                authenticated = true
                listener.onReady(outcome.info)
            }
            is HandshakeOutcome.Failed -> {
                handshakeFailed = true
                connection?.close()
                reportClosed(outcome.message, fatal = true)
            }
        }
    }

    private fun reportClosed(reason: String?, fatal: Boolean) {
        if (closedReported.compareAndSet(false, true)) {
            listener.onClosed(reason, fatal)
        }
    }

    private fun describeFailure(error: Throwable): String = when {
        error.hasPinningFailure() -> "Сертификат агента не совпадает с сохранённым"
        error is SocketTimeoutException -> "Агент не отвечает"
        error is UnknownHostException -> "Адрес не найден"
        error is ConnectException -> "Нет связи с агентом"
        else -> error.message?.take(160) ?: "Ошибка соединения"
    }

    companion object {
        fun buildWsUrl(host: String, port: Int): String? {
            val clean = host.trim()
            if (clean.isEmpty() || clean.any { it.isWhitespace() || it == '/' || it == ':' }) return null
            if (port !in 1..65535) return null
            val httpsUrl = "https://$clean:$port/ws".toHttpUrlOrNull() ?: return null
            return "wss" + httpsUrl.toString().removePrefix("https")
        }
    }
}
