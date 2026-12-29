package cat.narezany.senatorconnect.proto

import java.security.MessageDigest
import java.security.SecureRandom

/** Шестнадцатеричные строки в нижнем регистре — единственный формат байтов в протоколе. */
object Hex {
    private val HEX_DIGITS = "0123456789abcdef".toCharArray()
    private val random = SecureRandom()

    fun encode(bytes: ByteArray): String {
        val out = CharArray(bytes.size * 2)
        for (i in bytes.indices) {
            val value = bytes[i].toInt() and 0xff
            out[i * 2] = HEX_DIGITS[value ushr 4]
            out[i * 2 + 1] = HEX_DIGITS[value and 0x0f]
        }
        return String(out)
    }

    fun decode(text: String): ByteArray {
        require(text.length % 2 == 0) { "hex length must be even" }
        val out = ByteArray(text.length / 2)
        for (i in out.indices) {
            val high = digit(text[i * 2])
            val low = digit(text[i * 2 + 1])
            out[i] = ((high shl 4) or low).toByte()
        }
        return out
    }

    fun isLowerHex(text: String, minLength: Int, maxLength: Int = minLength): Boolean {
        if (text.length !in minLength..maxLength || text.length % 2 != 0) return false
        return text.all { it in '0'..'9' || it in 'a'..'f' }
    }

    fun isPublicKey(text: String): Boolean = isLowerHex(text, 64)

    fun isNonce(text: String): Boolean = isLowerHex(text, 16, 128)

    fun isSignature(text: String): Boolean = isLowerHex(text, 128)

    fun randomHex(byteCount: Int): String {
        val bytes = ByteArray(byteCount)
        random.nextBytes(bytes)
        return encode(bytes)
    }

    fun constantTimeEquals(a: String, b: String): Boolean =
        MessageDigest.isEqual(a.toByteArray(Charsets.UTF_8), b.toByteArray(Charsets.UTF_8))

    private fun digit(c: Char): Int = when (c) {
        in '0'..'9' -> c - '0'
        in 'a'..'f' -> c - 'a' + 10
        else -> throw IllegalArgumentException("invalid lowercase hex character")
    }
}
