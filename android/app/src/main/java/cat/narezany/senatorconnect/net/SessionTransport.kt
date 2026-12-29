package cat.narezany.senatorconnect.net

import cat.narezany.senatorconnect.data.Profile
import cat.narezany.senatorconnect.proto.Frame

/** Транспорт одной сессии устройства: подключение, аутентификация и обмен кадрами. */
interface SessionTransport {
    fun connect()
    fun send(frame: Frame): Boolean
    fun close()
}

interface SessionListener {
    fun onReady(info: AgentInfo)
    fun onFrame(frame: Frame)

    /**
     * @param fatal true — повторять подключение бессмысленно (неверный pin, отклонённая
     * авторизация, некорректный кадр сервера); false — временный обрыв, нужен backoff.
     */
    fun onClosed(reason: String?, fatal: Boolean)
}

fun interface TransportFactory {
    fun create(profile: Profile, listener: SessionListener): SessionTransport
}
