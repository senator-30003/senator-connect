package cat.narezany.senatorconnect

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.lifecycle.ViewModel
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.viewmodel.compose.viewModel
import cat.narezany.senatorconnect.crypto.KeystoreCipher
import cat.narezany.senatorconnect.data.Profile
import cat.narezany.senatorconnect.data.ProfileStore
import cat.narezany.senatorconnect.net.NetSessionTransport
import cat.narezany.senatorconnect.net.TransportFactory
import cat.narezany.senatorconnect.ui.MainScreen
import cat.narezany.senatorconnect.ui.SenatorConnectTheme
import cat.narezany.senatorconnect.vm.DeviceViewModel
import java.io.File

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val store = ProfileStore(File(filesDir, ProfileStore.FILE_NAME), KeystoreCipher())
        val transports = TransportFactory { profile, listener -> NetSessionTransport(profile, listener) }
        setContent {
            SenatorConnectTheme {
                val serverVm: DeviceViewModel = viewModel(
                    key = Profile.SLOT_SERVER,
                    factory = DeviceViewModelFactory(Profile.SLOT_SERVER, store, transports),
                )
                val laptopVm: DeviceViewModel = viewModel(
                    key = Profile.SLOT_LAPTOP,
                    factory = DeviceViewModelFactory(Profile.SLOT_LAPTOP, store, transports),
                )
                MainScreen(serverVm, laptopVm)
            }
        }
    }
}

private class DeviceViewModelFactory(
    private val slot: String,
    private val store: ProfileStore,
    private val transports: TransportFactory,
) : ViewModelProvider.Factory {
    @Suppress("UNCHECKED_CAST")
    override fun <T : ViewModel> create(modelClass: Class<T>): T {
        require(modelClass.isAssignableFrom(DeviceViewModel::class.java)) {
            "Unknown ViewModel class: ${modelClass.name}"
        }
        return DeviceViewModel(slot, store, transports) as T
    }
}
