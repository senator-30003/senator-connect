package cat.narezany.senatorconnect.proto

import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

/**
 * Каноническая строка подписи из протокола v1:
 * senator-connect-v1\n<domain>\n<client_pub>\n<server_pub>\n<client_nonce>\n<server_nonce>
 */
object Canonical {
    private const val PREFIX = "senator-connect-v1"
    const val DOMAIN_PAIR = "pair"
    const val DOMAIN_AUTH = "auth"

    fun build(
        domain: String,
        clientPub: String,
        serverPub: String,
        clientNonce: String,
        serverNonce: String,
    ): String {
        require(domain == DOMAIN_PAIR || domain == DOMAIN_AUTH) { "unknown domain" }
        require(Hex.isPublicKey(clientPub)) { "invalid client_pub" }
        require(Hex.isPublicKey(serverPub)) { "invalid server_pub" }
        require(Hex.isNonce(clientNonce)) { "invalid client_nonce" }
        require(Hex.isNonce(serverNonce)) { "invalid server_nonce" }
        return "$PREFIX\n$domain\n$clientPub\n$serverPub\n$clientNonce\n$serverNonce"
    }

    fun buildBytes(
        domain: String,
        clientPub: String,
        serverPub: String,
        clientNonce: String,
        serverNonce: String,
    ): ByteArray = build(domain, clientPub, serverPub, clientNonce, serverNonce).toByteArray(Charsets.UTF_8)

    fun proof(code: String, canonical: String): String {
        val normalized = normalizeCode(code)
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(normalized.toByteArray(Charsets.US_ASCII), "HmacSHA256"))
        return Hex.encode(mac.doFinal(canonical.toByteArray(Charsets.UTF_8)))
    }

    fun normalizeCode(code: String): String = code.trim().uppercase()

    fun isValidCode(code: String): Boolean {
        val normalized = normalizeCode(code)
        return normalized.length == 12 && normalized.all { it in CROCKFORD }
    }

    private const val CROCKFORD = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
}
