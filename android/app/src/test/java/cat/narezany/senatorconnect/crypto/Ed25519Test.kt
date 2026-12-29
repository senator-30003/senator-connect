package cat.narezany.senatorconnect.crypto

import cat.narezany.senatorconnect.proto.Hex
import cat.narezany.senatorconnect.proto.text
import cat.narezany.senatorconnect.proto.vectorSection
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.security.MessageDigest

class Ed25519Test {

    @Test
    fun `public keys derive from vector seeds`() {
        val client = vectorSection("keys").getValue("client").let { it as kotlinx.serialization.json.JsonObject }
        val server = vectorSection("keys").getValue("server").let { it as kotlinx.serialization.json.JsonObject }
        assertEquals(client.text("pub_hex"), Hex.encode(Ed25519.derivePublicKey(Hex.decode(client.text("seed_hex")))))
        assertEquals(server.text("pub_hex"), Hex.encode(Ed25519.derivePublicKey(Hex.decode(server.text("seed_hex")))))
    }

    @Test
    fun `pair client signature matches vector`() {
        val pair = vectorSection("pair")
        val clientSeed = vectorSeed("client")
        val message = pair.text("canonical").toByteArray(Charsets.UTF_8)
        val signature = Ed25519.signHex(clientSeed, message)
        assertEquals(pair.text("client_signature_hex"), signature)
        assertTrue(Ed25519.verifyHex(pair.text("client_pub"), message, signature))
    }

    @Test
    fun `auth signatures match vectors`() {
        val auth = vectorSection("auth")
        val message = auth.text("canonical").toByteArray(Charsets.UTF_8)

        val serverSignature = Ed25519.signHex(vectorSeed("server"), message)
        assertEquals(auth.text("server_signature_hex"), serverSignature)
        assertTrue(Ed25519.verifyHex(auth.text("server_pub"), message, serverSignature))

        val clientSignature = Ed25519.signHex(vectorSeed("client"), message)
        assertEquals(auth.text("client_signature_hex"), clientSignature)
        assertTrue(Ed25519.verifyHex(auth.text("client_pub"), message, clientSignature))
    }

    @Test
    fun `tampered message signature or key fails verification`() {
        val auth = vectorSection("auth")
        val message = auth.text("canonical").toByteArray(Charsets.UTF_8)
        val signature = auth.text("server_signature_hex")

        val tamperedMessage = message.copyOf().also { it[it.lastIndex] = (it[it.lastIndex] + 1).toByte() }
        assertFalse(Ed25519.verifyHex(auth.text("server_pub"), tamperedMessage, signature))

        val tamperedSignature = (signature.dropLast(1) + if (signature.last() == '0') '1' else '0')
        assertFalse(Ed25519.verifyHex(auth.text("server_pub"), message, tamperedSignature))

        assertFalse(Ed25519.verifyHex(auth.text("client_pub"), message, signature))
        assertFalse(Ed25519.verifyHex("не-hex", message, signature))
        assertFalse(Ed25519.verifyHex(auth.text("server_pub"), message, "00".repeat(64)))
        assertFalse(Ed25519.verifyHex(auth.text("server_pub"), message, "zz".repeat(64)))
    }

    @Test
    fun `generated keypair signs and verifies`() {
        val first = Ed25519.generateKeyPair()
        val second = Ed25519.generateKeyPair()
        assertEquals(64, first.seedHex.length)
        assertEquals(64, first.publicHex.length)
        assertNotEquals(first.seedHex, second.seedHex)
        assertNotEquals(first.publicHex, second.publicHex)
        assertEquals(first.publicHex, Hex.encode(Ed25519.derivePublicKey(Hex.decode(first.seedHex))))

        val message = "senator-connect-v1\n\ntest".toByteArray(Charsets.UTF_8)
        val signature = Ed25519.signHex(first.seedHex, message)
        assertTrue(Ed25519.verifyHex(first.publicHex, message, signature))
        assertFalse(Ed25519.verifyHex(second.publicHex, message, signature))
    }

    @Test
    fun `certificate hash example matches vector`() {
        val example = vectorSection("cert_sha256_example")
        val digest = MessageDigest.getInstance("SHA-256")
            .digest(example.text("input_utf8").toByteArray(Charsets.UTF_8))
        assertEquals(example.text("sha256_hex"), Hex.encode(digest))
    }

    private fun vectorSeed(name: String): String =
        (vectorSection("keys").getValue(name) as kotlinx.serialization.json.JsonObject).text("seed_hex")
}
