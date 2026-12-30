package cat.narezany.senatorconnect.proto

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class CanonicalTest {

    @Test
    fun `pair canonical matches vector`() {
        val pair = vectorSection("pair")
        val canonical = Canonical.build(
            domain = Canonical.DOMAIN_PAIR,
            clientPub = pair.text("client_pub"),
            serverPub = pair.text("server_pub"),
            clientNonce = pair.text("client_nonce"),
            serverNonce = pair.text("server_nonce"),
        )
        assertEquals(pair.text("canonical"), canonical)
        assertArrayEquals(pair.text("canonical").toByteArray(Charsets.UTF_8), Canonical.buildBytes(
            Canonical.DOMAIN_PAIR,
            pair.text("client_pub"),
            pair.text("server_pub"),
            pair.text("client_nonce"),
            pair.text("server_nonce"),
        ))
    }

    @Test
    fun `auth canonical matches vector`() {
        val auth = vectorSection("auth")
        val canonical = Canonical.build(
            Canonical.DOMAIN_AUTH,
            auth.text("client_pub"),
            auth.text("server_pub"),
            auth.text("client_nonce"),
            auth.text("server_nonce"),
        )
        assertEquals(auth.text("canonical"), canonical)
        val lines = canonical.split("\n")
        assertEquals("senator-connect-v1", lines[0])
        assertEquals("auth", lines[1])
        assertEquals(6, lines.size)
    }

    @Test
    fun `pair proof matches vector and normalizes code`() {
        val pair = vectorSection("pair")
        val code = pair.text("code")
        val canonical = pair.text("canonical")
        val expected = pair.text("proof_hex")
        assertEquals(expected, Canonical.proof(code, canonical))
        assertEquals(expected, Canonical.proof("  " + code.lowercase() + "\n", canonical))
        assertFalse(expected == Canonical.proof("000000000000", canonical))
    }

    @Test
    fun `code validation accepts crockford base32 only`() {
        val code = vectorSection("pair").text("code")
        assertTrue(Canonical.isValidCode(code))
        assertTrue(Canonical.isValidCode(code.lowercase()))
        assertTrue(Canonical.isValidCode("  $code "))
        assertFalse(Canonical.isValidCode(code.dropLast(1)))
        assertFalse(Canonical.isValidCode(code + "0"))
        assertFalse(Canonical.isValidCode("7K3M9Q2X4B8I"))
        assertFalse(Canonical.isValidCode("7K3M9Q2X4B8L"))
        assertFalse(Canonical.isValidCode(""))
        assertEquals(code, Canonical.normalizeCode(" ${code.lowercase()} "))
    }

    @Test
    fun `invalid canonical inputs are rejected`() {
        val pair = vectorSection("pair")
        val clientPub = pair.text("client_pub")
        val serverPub = pair.text("server_pub")
        val clientNonce = pair.text("client_nonce")
        val serverNonce = pair.text("server_nonce")

        assertThrows(IllegalArgumentException::class.java) {
            Canonical.build("other", clientPub, serverPub, clientNonce, serverNonce)
        }
        assertThrows(IllegalArgumentException::class.java) {
            Canonical.build(Canonical.DOMAIN_AUTH, clientPub.uppercase(), serverPub, clientNonce, serverNonce)
        }
        assertThrows(IllegalArgumentException::class.java) {
            Canonical.build(Canonical.DOMAIN_AUTH, clientPub.dropLast(2), serverPub, clientNonce, serverNonce)
        }
        assertThrows(IllegalArgumentException::class.java) {
            Canonical.build(Canonical.DOMAIN_AUTH, clientPub, serverPub, "abc", serverNonce)
        }
        assertThrows(IllegalArgumentException::class.java) {
            Canonical.build(Canonical.DOMAIN_AUTH, clientPub, serverPub, clientNonce, "zz".repeat(32))
        }
    }

    @Test
    fun `hex helpers validate length case and parity`() {
        val bytes = byteArrayOf(0x00, 0x0f, 0x7f, 0x80.toByte(), 0xff.toByte())
        val encoded = Hex.encode(bytes)
        assertEquals("000f7f80ff", encoded)
        assertArrayEquals(bytes, Hex.decode(encoded))
        assertThrows(IllegalArgumentException::class.java) { Hex.decode("abc") }
        assertThrows(IllegalArgumentException::class.java) { Hex.decode("AB") }
        assertThrows(IllegalArgumentException::class.java) { Hex.decode("0g") }

        assertTrue(Hex.isPublicKey("ab".repeat(32)))
        assertFalse(Hex.isPublicKey("AB".repeat(32)))
        assertFalse(Hex.isPublicKey("ab".repeat(31)))
        assertTrue(Hex.isNonce("ab".repeat(8)))
        assertTrue(Hex.isNonce("ab".repeat(64)))
        assertFalse(Hex.isNonce("ab".repeat(7)))
        assertFalse(Hex.isNonce("abc"))
        assertTrue(Hex.isSignature("ab".repeat(64)))
        assertFalse(Hex.isSignature("ab".repeat(32)))

        val random = Hex.randomHex(32)
        assertEquals(64, random.length)
        assertTrue(Hex.isPublicKey(random))
        assertTrue(Hex.constantTimeEquals(random, random))
        assertFalse(Hex.constantTimeEquals(random, Hex.randomHex(32)))
    }
}
