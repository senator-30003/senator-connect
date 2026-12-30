package cat.narezany.senatorconnect.data

import kotlinx.serialization.Serializable

@Serializable
data class Profile(
    val slot: String,
    val name: String,
    val host: String,
    val port: Int = 8787,
    @kotlinx.serialization.SerialName("server_pub") val serverPub: String,
    @kotlinx.serialization.SerialName("cert_sha256") val certSha256: String,
    @kotlinx.serialization.SerialName("client_pub") val clientPub: String,
    @kotlinx.serialization.SerialName("client_priv_seed") val clientPrivSeed: String,
    @kotlinx.serialization.SerialName("paired_at") val pairedAt: Long,
) {
    companion object {
        const val SLOT_SERVER = "server"
        const val SLOT_LAPTOP = "laptop"
        val SLOTS = listOf(SLOT_SERVER, SLOT_LAPTOP)
    }
}
