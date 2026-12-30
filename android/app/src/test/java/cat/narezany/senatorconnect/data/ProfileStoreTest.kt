package cat.narezany.senatorconnect.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File

class ProfileStoreTest {

    @get:Rule
    val temp = TemporaryFolder()

    private class FakeCipher(private val key: Byte = 0x5A) : ProfileCipher {
        var failEncrypt = false

        override fun encrypt(plain: ByteArray): ByteArray {
            if (failEncrypt) throw IllegalStateException("keystore unavailable")
            return transform(plain)
        }

        override fun decrypt(blob: ByteArray): ByteArray = transform(blob)

        private fun transform(input: ByteArray): ByteArray =
            ByteArray(input.size) { index -> (input[index].toInt() xor key.toInt()).toByte() }
    }

    private fun profile(
        slot: String = Profile.SLOT_SERVER,
        name: String = "linux-host",
        host: String = "agent.local",
        port: Int = 8787,
    ) = Profile(
        slot = slot,
        name = name,
        host = host,
        port = port,
        serverPub = "d1".repeat(32),
        certSha256 = "dc".repeat(32),
        clientPub = "bc".repeat(32).take(64),
        clientPrivSeed = "ec".repeat(32),
        pairedAt = 1767000000L,
    )

    @Test
    fun `upsert saves profile that another store instance loads`() {
        val file = File(temp.root, ProfileStore.FILE_NAME)
        val store = ProfileStore(file, FakeCipher())
        val saved = profile()
        store.upsert(saved)

        assertTrue(file.exists())
        val reloaded = ProfileStore(file, FakeCipher())
        assertEquals(listOf(saved), reloaded.loadAll())
        assertEquals(saved, reloaded.get(Profile.SLOT_SERVER))
        assertNull(reloaded.get(Profile.SLOT_LAPTOP))
    }

    @Test
    fun `two slots are stored independently and update replaces only its slot`() {
        val store = ProfileStore(File(temp.root, ProfileStore.FILE_NAME), FakeCipher())
        val server = profile(Profile.SLOT_SERVER, name = "debian")
        val laptop = profile(Profile.SLOT_LAPTOP, name = "cachyos")
        store.upsert(server)
        store.upsert(laptop)
        assertEquals(setOf(server, laptop), store.loadAll().toSet())

        val updatedServer = server.copy(name = "debian-new", port = 9000)
        store.upsert(updatedServer)
        val loaded = store.loadAll().associateBy { it.slot }
        assertEquals(setOf(Profile.SLOT_SERVER, Profile.SLOT_LAPTOP), loaded.keys)
        assertEquals(updatedServer, loaded[Profile.SLOT_SERVER])
        assertEquals(laptop, loaded[Profile.SLOT_LAPTOP])
    }

    @Test
    fun `delete removes one slot and removes file when last profile is gone`() {
        val file = File(temp.root, ProfileStore.FILE_NAME)
        val store = ProfileStore(file, FakeCipher())
        store.upsert(profile(Profile.SLOT_SERVER))
        store.upsert(profile(Profile.SLOT_LAPTOP))

        store.delete(Profile.SLOT_SERVER)
        assertEquals(listOf(Profile.SLOT_LAPTOP), store.loadAll().map { it.slot })
        assertTrue(file.exists())

        store.delete(Profile.SLOT_LAPTOP)
        assertFalse(file.exists())
        assertTrue(store.loadAll().isEmpty())

        store.delete(Profile.SLOT_LAPTOP)
        assertFalse(file.exists())
    }

    @Test
    fun `corrupted file yields empty list without crash and can be overwritten`() {
        val file = File(temp.root, ProfileStore.FILE_NAME)
        file.writeBytes(byteArrayOf(1, 2, 3, 4, 5))
        val store = ProfileStore(file, FakeCipher())
        assertTrue(store.loadAll().isEmpty())
        assertNull(store.get(Profile.SLOT_SERVER))

        val fresh = profile()
        store.upsert(fresh)
        assertEquals(listOf(fresh), store.loadAll())
    }

    @Test
    fun `empty file and garbage plaintext are treated as lost profiles`() {
        val file = File(temp.root, ProfileStore.FILE_NAME)
        file.writeBytes(ByteArray(0))
        val store = ProfileStore(file, FakeCipher())
        assertTrue(store.loadAll().isEmpty())

        file.writeText("not encrypted json at all")
        assertTrue(store.loadAll().isEmpty())
    }

    @Test
    fun `wrong cipher key or unknown version yields empty list`() {
        val file = File(temp.root, ProfileStore.FILE_NAME)
        ProfileStore(file, FakeCipher(0x5A)).upsert(profile())
        assertTrue(ProfileStore(file, FakeCipher(0x33)).loadAll().isEmpty())

        val json = """{"version":2,"profiles":[]}""".toByteArray(Charsets.UTF_8)
        file.writeBytes(FakeCipher().encrypt(json))
        assertTrue(ProfileStore(file, FakeCipher()).loadAll().isEmpty())
    }

    @Test
    fun `plaintext private seed does not appear in encrypted file`() {
        val file = File(temp.root, ProfileStore.FILE_NAME)
        val saved = profile()
        ProfileStore(file, FakeCipher()).upsert(saved)
        val raw = String(file.readBytes(), Charsets.ISO_8859_1)
        assertFalse(raw.contains(saved.clientPrivSeed))
        assertFalse(raw.contains(saved.clientPub))
        assertFalse(raw.contains("profiles"))
    }

    @Test
    fun `atomic write leaves no temp file and creates missing directories`() {
        val dir = File(temp.root, "nested/files")
        val file = File(dir, ProfileStore.FILE_NAME)
        val store = ProfileStore(file, FakeCipher())
        store.upsert(profile(Profile.SLOT_SERVER))
        store.upsert(profile(Profile.SLOT_LAPTOP))
        assertTrue(file.exists())
        assertFalse(File(dir, ProfileStore.FILE_NAME + ".tmp").exists())
        assertEquals(ProfileStore.FILE_NAME, dir.list()!!.single())

        store.delete(Profile.SLOT_LAPTOP)
        assertEquals(listOf(Profile.SLOT_SERVER), store.loadAll().map { it.slot })
    }

    @Test
    fun `failed encryption keeps previous file intact`() {
        val dir = File(temp.root, "intact")
        val file = File(dir, ProfileStore.FILE_NAME)
        val cipher = FakeCipher()
        val store = ProfileStore(file, cipher)
        val first = profile(Profile.SLOT_SERVER, name = "first")
        store.upsert(first)

        cipher.failEncrypt = true
        assertThrows(IllegalStateException::class.java) {
            store.upsert(profile(Profile.SLOT_SERVER, name = "second"))
        }
        cipher.failEncrypt = false

        assertEquals(listOf(first), store.loadAll())
        assertFalse(File(dir, ProfileStore.FILE_NAME + ".tmp").exists())
        assertNotNull(ProfileStore(file, FakeCipher()).get(Profile.SLOT_SERVER))
    }
}
