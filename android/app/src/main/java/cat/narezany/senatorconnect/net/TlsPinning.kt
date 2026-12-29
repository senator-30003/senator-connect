package cat.narezany.senatorconnect.net

import cat.narezany.senatorconnect.proto.Hex
import okhttp3.OkHttpClient
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.util.concurrent.TimeUnit
import javax.net.ssl.HostnameVerifier
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLHandshakeException
import javax.net.ssl.SSLSession
import javax.net.ssl.X509TrustManager

class CertificatePinningException(message: String) : SSLHandshakeException(message)

/**
 * Принимает только лист с сохранённым SHA-256 DER сертификата (constant-time).
 * Аутентификация соединения — pin + подпись Ed25519, поэтому hostname не проверяется.
 */
class PinnedTrustManager(expectedSha256Hex: String) : X509TrustManager {
    private val expected = expectedSha256Hex.trim().lowercase()

    init {
        require(Hex.isPublicKey(expected)) { "cert_sha256 must be 64 lowercase hex characters" }
    }

    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        val leaf = chain?.firstOrNull() ?: throw CertificateException("empty certificate chain")
        val actual = Hex.encode(MessageDigest.getInstance("SHA-256").digest(leaf.encoded))
        if (!Hex.constantTimeEquals(actual, expected)) {
            throw CertificatePinningException("certificate pin mismatch")
        }
    }

    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        throw CertificateException("client certificates are not accepted")
    }

    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
}

/** TOFU-исключение только для шага привязки: доверие доказывается кодом и proof. */
class TofuTrustManager : X509TrustManager {
    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) = Unit
    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) = Unit
    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
}

object PinnedHostnameVerifier : HostnameVerifier {
    override fun verify(hostname: String?, session: SSLSession?): Boolean = true
}

object TlsPinning {
    private const val CONNECT_TIMEOUT_SECONDS = 10L
    private const val PING_INTERVAL_SECONDS = 20L

    fun pinnedClient(certSha256Hex: String): OkHttpClient {
        val trustManager = PinnedTrustManager(certSha256Hex)
        val socketFactory = sslContext(trustManager).socketFactory
        return baseBuilder()
            .sslSocketFactory(socketFactory, trustManager)
            .hostnameVerifier(PinnedHostnameVerifier)
            .build()
    }

    fun tofuClient(): OkHttpClient {
        val trustManager = TofuTrustManager()
        val socketFactory = sslContext(trustManager).socketFactory
        return baseBuilder()
            .sslSocketFactory(socketFactory, trustManager)
            .hostnameVerifier(PinnedHostnameVerifier)
            .build()
    }

    private fun baseBuilder(): OkHttpClient.Builder = OkHttpClient.Builder()
        .connectTimeout(CONNECT_TIMEOUT_SECONDS, TimeUnit.SECONDS)
        .readTimeout(0, TimeUnit.MILLISECONDS)
        .writeTimeout(CONNECT_TIMEOUT_SECONDS, TimeUnit.SECONDS)
        .pingInterval(PING_INTERVAL_SECONDS, TimeUnit.SECONDS)

    private fun sslContext(trustManager: X509TrustManager): SSLContext =
        SSLContext.getInstance("TLS").apply {
            init(null, arrayOf(trustManager), SecureRandom())
        }
}

/** Проверка, что ошибка рукопожатия вызвана именно несовпадением pin. */
fun Throwable.hasPinningFailure(): Boolean {
    var current: Throwable? = this
    while (current != null) {
        if (current is CertificatePinningException) return true
        current = current.cause
    }
    return false
}
