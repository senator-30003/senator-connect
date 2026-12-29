package cat.narezany.senatorconnect.data

import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import java.io.File
import java.io.FileOutputStream
import java.io.IOException

@Serializable
data class StoredProfiles(
    val version: Int = 1,
    val profiles: List<Profile> = emptyList(),
)

/**
 * Хранилище профилей: один шифрованный файл, запись атомарная (tmp + fsync + rename).
 * Битый файл или ошибка расшифровки — пустой список без падения: приложение предложит привязать заново.
 */
class ProfileStore(
    private val file: File,
    private val cipher: ProfileCipher,
) {
    private val json = Json {
        ignoreUnknownKeys = true
        encodeDefaults = true
        explicitNulls = false
    }

    @Synchronized
    fun loadAll(): List<Profile> {
        if (!file.exists()) return emptyList()
        return try {
            val plain = cipher.decrypt(file.readBytes())
            val stored = json.decodeFromString<StoredProfiles>(plain.toString(Charsets.UTF_8))
            if (stored.version != CURRENT_VERSION) emptyList() else stored.profiles
        } catch (_: Exception) {
            emptyList()
        }
    }

    fun get(slot: String): Profile? = loadAll().firstOrNull { it.slot == slot }

    @Synchronized
    fun upsert(profile: Profile) {
        val updated = loadAll().filterNot { it.slot == profile.slot } + profile
        saveAll(updated)
    }

    @Synchronized
    fun delete(slot: String) {
        val remaining = loadAll().filterNot { it.slot == slot }
        if (remaining.isEmpty()) {
            if (file.exists() && !file.delete()) throw IOException("cannot delete profile file")
            return
        }
        saveAll(remaining)
    }

    private fun saveAll(profiles: List<Profile>) {
        val parent = file.parentFile ?: throw IOException("profile file has no parent directory")
        if (!parent.exists() && !parent.mkdirs()) throw IOException("cannot create profile directory")
        val plain = json.encodeToString(StoredProfiles(version = CURRENT_VERSION, profiles = profiles))
        val encrypted = cipher.encrypt(plain.toByteArray(Charsets.UTF_8))
        val tmp = File(parent, file.name + ".tmp")
        try {
            FileOutputStream(tmp).use { stream ->
                stream.write(encrypted)
                stream.flush()
                stream.fd.sync()
            }
            if (!tmp.renameTo(file)) throw IOException("cannot replace profile file")
        } catch (error: Exception) {
            tmp.delete()
            throw error
        }
    }

    companion object {
        private const val CURRENT_VERSION = 1
        const val FILE_NAME = "profiles.enc"
    }
}
