package cat.narezany.senatorconnect.crypto

import cat.narezany.senatorconnect.proto.Hex
import net.i2p.crypto.eddsa.EdDSAEngine
import net.i2p.crypto.eddsa.EdDSAPrivateKey
import net.i2p.crypto.eddsa.spec.EdDSANamedCurveTable
import net.i2p.crypto.eddsa.spec.EdDSAPrivateKeySpec
import net.i2p.crypto.eddsa.spec.EdDSAPublicKeySpec
import java.security.KeyFactory
import java.security.MessageDigest
import java.security.SecureRandom

data class Ed25519KeyPair(val seedHex: String, val publicHex: String)

/** Ed25519 на чистом Java (net.i2p.crypto:eddsa) — Android Keystore до API 33 его не умеет. */
object Ed25519 {
    private val spec = EdDSANamedCurveTable.getByName(EdDSANamedCurveTable.ED_25519)
    private val keyFactory: KeyFactory by lazy {
        if (java.security.Security.getProvider("EdDSA") == null) {
            java.security.Security.addProvider(net.i2p.crypto.eddsa.EdDSASecurityProvider())
        }
        KeyFactory.getInstance("EdDSA", "EdDSA")
    }
    private val random = SecureRandom()

    fun generateKeyPair(): Ed25519KeyPair {
        val seed = ByteArray(32).also(random::nextBytes)
        return Ed25519KeyPair(Hex.encode(seed), Hex.encode(derivePublicKey(seed)))
    }

    fun derivePublicKey(seed: ByteArray): ByteArray {
        require(seed.size == 32) { "Ed25519 seed must be 32 bytes" }
        val privateKey = keyFactory.generatePrivate(EdDSAPrivateKeySpec(seed, spec)) as EdDSAPrivateKey
        return privateKey.abyte
    }

    fun sign(seedHex: String, message: ByteArray): ByteArray {
        val seed = Hex.decode(seedHex)
        require(seed.size == 32) { "Ed25519 seed must be 32 bytes" }
        val privateKey = keyFactory.generatePrivate(EdDSAPrivateKeySpec(seed, spec))
        val engine = EdDSAEngine(MessageDigest.getInstance("SHA-512"))
        engine.initSign(privateKey)
        engine.update(message)
        return engine.sign()
    }

    fun signHex(seedHex: String, message: ByteArray): String = Hex.encode(sign(seedHex, message))

    fun verify(publicHex: String, message: ByteArray, signature: ByteArray): Boolean {
        if (signature.size != 64 || !Hex.isPublicKey(publicHex)) return false
        return try {
            val publicKey = keyFactory.generatePublic(EdDSAPublicKeySpec(Hex.decode(publicHex), spec))
            val engine = EdDSAEngine(MessageDigest.getInstance("SHA-512"))
            engine.initVerify(publicKey)
            engine.update(message)
            engine.verify(signature)
        } catch (_: Exception) {
            false
        }
    }

    fun verifyHex(publicHex: String, message: ByteArray, signatureHex: String): Boolean {
        if (!Hex.isSignature(signatureHex)) return false
        return verify(publicHex, message, Hex.decode(signatureHex))
    }
}
