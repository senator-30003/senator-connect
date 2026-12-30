package cat.narezany.senatorconnect.net

import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener

interface WsListener {
    fun onOpen(connection: WsConnection)
    fun onMessage(text: String)
    fun onFailure(error: Throwable)
    fun onClosed(code: Int, reason: String)
}

interface WsConnection {
    val isOpen: Boolean
    fun send(text: String): Boolean
    fun close()
}

class WsClient(private val client: OkHttpClient) {
    fun connect(url: String, listener: WsListener): WsConnection {
        val request = Request.Builder().url(url).build()
        val connection = OkHttpConnection()
        client.newWebSocket(request, object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) {
                connection.attach(webSocket)
                listener.onOpen(connection)
            }

            override fun onMessage(webSocket: WebSocket, text: String) {
                listener.onMessage(text)
            }

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                connection.markClosed()
                listener.onFailure(t)
            }

            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                webSocket.close(1000, null)
            }

            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                connection.markClosed()
                listener.onClosed(code, reason)
            }
        })
        return connection
    }

    private class OkHttpConnection : WsConnection {
        @Volatile private var socket: WebSocket? = null
        @Volatile private var open = false
        @Volatile private var closing = false

        fun attach(webSocket: WebSocket) {
            socket = webSocket
            open = true
        }

        fun markClosed() {
            open = false
        }

        override val isOpen: Boolean get() = open

        override fun send(text: String): Boolean {
            val current = socket ?: return false
            if (closing) return false
            return current.send(text)
        }

        override fun close() {
            if (closing) return
            closing = true
            open = false
            socket?.close(1000, "client closed")
        }
    }
}
