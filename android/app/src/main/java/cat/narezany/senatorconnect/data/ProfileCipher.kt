package cat.narezany.senatorconnect.data

/** Абстракция шифрования профилей: в приложении — Android Keystore, в JVM-тестах — фейк. */
interface ProfileCipher {
    fun encrypt(plain: ByteArray): ByteArray

    fun decrypt(blob: ByteArray): ByteArray
}
