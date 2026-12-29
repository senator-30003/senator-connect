package cat.narezany.senatorconnect.proto

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
object EmptyPayload

@Serializable
data class PairBeginPayload(
    val code: String,
    @SerialName("client_pub") val clientPub: String,
    @SerialName("client_name") val clientName: String,
    @SerialName("client_nonce") val clientNonce: String,
)

@Serializable
data class PairChallengePayload(
    @SerialName("server_pub") val serverPub: String,
    @SerialName("server_nonce") val serverNonce: String,
    val proof: String,
    @SerialName("cert_sha256") val certSha256: String,
)

@Serializable
data class PairFinishPayload(val sig: String)

@Serializable
data class PairOkPayload(
    @SerialName("server_pub") val serverPub: String,
    @SerialName("server_name") val serverName: String,
    @SerialName("cert_sha256") val certSha256: String,
    @SerialName("paired_at") val pairedAt: Long,
)

@Serializable
data class HelloPayload(
    @SerialName("client_pub") val clientPub: String,
    @SerialName("client_nonce") val clientNonce: String,
)

@Serializable
data class ChallengePayload(
    @SerialName("server_pub") val serverPub: String,
    @SerialName("server_nonce") val serverNonce: String,
    val sig: String,
)

@Serializable
data class AuthPayload(val sig: String)

@Serializable
data class AuthOkPayload(
    @SerialName("agent_version") val agentVersion: String,
    val hostname: String,
    val actions: List<String>,
)

@Serializable
data class PongPayload(val t: Long)

@Serializable
data class CpuStats(
    val percent: Double,
    val load1: Double,
    val load5: Double,
    val load15: Double,
    val cores: Int,
)

@Serializable
data class MemoryStats(
    val total: Long,
    val used: Long,
    val available: Long,
    @SerialName("swap_total") val swapTotal: Long = 0,
    @SerialName("swap_used") val swapUsed: Long = 0,
)

@Serializable
data class DiskStats(
    val path: String,
    val total: Long,
    val used: Long,
    val percent: Double,
)

@Serializable
data class NetworkInterfaceStats(
    val name: String,
    @SerialName("rx_bytes") val rxBytes: Long,
    @SerialName("tx_bytes") val txBytes: Long,
)

@Serializable
data class NetworkStats(
    @SerialName("rx_bps") val rxBps: Double,
    @SerialName("tx_bps") val txBps: Double,
    val interfaces: List<NetworkInterfaceStats> = emptyList(),
)

@Serializable
data class GpuStats(
    val name: String,
    @SerialName("temp_c") val tempC: Double? = null,
    @SerialName("util_percent") val utilPercent: Double? = null,
)

@Serializable
data class PowerCapabilities(
    val reboot: Boolean = false,
    val shutdown: Boolean = false,
    val sleep: Boolean = false,
)

@Serializable
data class MetricsPayload(
    val ts: Long,
    val hostname: String,
    val os: String,
    val kernel: String,
    val arch: String,
    @SerialName("uptime_sec") val uptimeSec: Long,
    val cpu: CpuStats,
    val memory: MemoryStats,
    val disk: DiskStats,
    val network: NetworkStats,
    @SerialName("temp_cpu_c") val tempCpuC: Double? = null,
    val gpu: GpuStats? = null,
    val power: PowerCapabilities? = null,
)

@Serializable
data class ExecPayload(
    @SerialName("request_id") val requestId: String,
    val command: String,
    @SerialName("timeout_ms") val timeoutMs: Int = 15000,
    @SerialName("max_output_bytes") val maxOutputBytes: Int = 65536,
)

@Serializable
data class ExecResultPayload(
    @SerialName("request_id") val requestId: String,
    @SerialName("exit_code") val exitCode: Int,
    val stdout: String,
    val stderr: String,
    val truncated: Boolean = false,
    @SerialName("timed_out") val timedOut: Boolean = false,
    @SerialName("duration_ms") val durationMs: Long = 0,
)

@Serializable
data class PowerPayload(
    @SerialName("request_id") val requestId: String,
    val action: String,
)

@Serializable
data class PowerAckPayload(
    @SerialName("request_id") val requestId: String,
    val action: String,
)

@Serializable
data class ErrorPayload(
    @SerialName("request_id") val requestId: String? = null,
    val code: String,
    val message: String,
)

/** Типизированные кадры протокола v1. */
sealed interface Frame {
    val type: String
    val id: String?
}

data class PairBeginFrame(override val id: String? = null, val payload: PairBeginPayload) : Frame {
    override val type: String = "pair_begin"
}

data class PairChallengeFrame(override val id: String? = null, val payload: PairChallengePayload) : Frame {
    override val type: String = "pair_challenge"
}

data class PairFinishFrame(override val id: String? = null, val payload: PairFinishPayload) : Frame {
    override val type: String = "pair_finish"
}

data class PairOkFrame(override val id: String? = null, val payload: PairOkPayload) : Frame {
    override val type: String = "pair_ok"
}

data class HelloFrame(override val id: String? = null, val payload: HelloPayload) : Frame {
    override val type: String = "hello"
}

data class ChallengeFrame(override val id: String? = null, val payload: ChallengePayload) : Frame {
    override val type: String = "challenge"
}

data class AuthFrame(override val id: String? = null, val payload: AuthPayload) : Frame {
    override val type: String = "auth"
}

data class AuthOkFrame(override val id: String? = null, val payload: AuthOkPayload) : Frame {
    override val type: String = "auth_ok"
}

data class PingFrame(override val id: String? = null, val payload: EmptyPayload = EmptyPayload) : Frame {
    override val type: String = "ping"
}

data class PongFrame(override val id: String? = null, val payload: PongPayload) : Frame {
    override val type: String = "pong"
}

data class MetricsRequestFrame(override val id: String? = null, val payload: EmptyPayload = EmptyPayload) : Frame {
    override val type: String = "metrics_request"
}

data class MetricsFrame(override val id: String? = null, val payload: MetricsPayload) : Frame {
    override val type: String = "metrics"
}

data class ExecFrame(override val id: String? = null, val payload: ExecPayload) : Frame {
    override val type: String = "exec"
}

data class ExecResultFrame(override val id: String? = null, val payload: ExecResultPayload) : Frame {
    override val type: String = "exec_result"
}

data class PowerFrame(override val id: String? = null, val payload: PowerPayload) : Frame {
    override val type: String = "power"
}

data class PowerAckFrame(override val id: String? = null, val payload: PowerAckPayload) : Frame {
    override val type: String = "power_ack"
}

data class ErrorFrame(override val id: String? = null, val payload: ErrorPayload) : Frame {
    override val type: String = "error"
}
