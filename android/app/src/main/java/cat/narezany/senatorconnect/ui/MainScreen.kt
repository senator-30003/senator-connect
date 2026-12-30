package cat.narezany.senatorconnect.ui

import android.os.Build
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import cat.narezany.senatorconnect.R
import cat.narezany.senatorconnect.data.Profile
import cat.narezany.senatorconnect.vm.DeviceViewModel
import cat.narezany.senatorconnect.vm.Notice

@Composable
fun MainScreen(serverVm: DeviceViewModel, laptopVm: DeviceViewModel) {
    val serverState by serverVm.state.collectAsStateWithLifecycle()
    val laptopState by laptopVm.state.collectAsStateWithLifecycle()
    val serverConsole by serverVm.console.collectAsStateWithLifecycle()
    val laptopConsole by laptopVm.console.collectAsStateWithLifecycle()

    val lifecycleOwner = LocalLifecycleOwner.current
    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_START -> {
                    serverVm.onStart()
                    laptopVm.onStart()
                }
                Lifecycle.Event.ON_STOP -> {
                    serverVm.onStop()
                    laptopVm.onStop()
                }
                else -> Unit
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    val snackbarHostState = remember { SnackbarHostState() }
    ObserveNotice(serverState.notice, serverVm::clearNotice, snackbarHostState)
    ObserveNotice(laptopState.notice, laptopVm::clearNotice, snackbarHostState)

    var serverExpanded by rememberSaveable { mutableStateOf(true) }
    var laptopExpanded by rememberSaveable { mutableStateOf(true) }
    var consoleSlot by rememberSaveable { mutableStateOf<String?>(null) }
    var pairSlot by rememberSaveable { mutableStateOf<String?>(null) }
    var editSlot by rememberSaveable { mutableStateOf<String?>(null) }
    val clientName = remember {
        "Android ${Build.MODEL}".trim().take(64).ifBlank { "Android" }
    }

    val serverTitle = stringResource(R.string.section_server)
    val laptopTitle = stringResource(R.string.section_laptop)

    if (consoleSlot != null) {
        val isServer = consoleSlot == Profile.SLOT_SERVER
        val vm = if (isServer) serverVm else laptopVm
        val state = if (isServer) serverState else laptopState
        val console = if (isServer) serverConsole else laptopConsole
        BackHandler { consoleSlot = null }
        ConsoleScreen(
            deviceName = state.profile?.name ?: if (isServer) serverTitle else laptopTitle,
            console = console,
            onBack = { consoleSlot = null },
            onRun = vm::runCommand,
            onTimeout = vm::setConsoleTimeout,
            onClearError = vm::clearConsoleError,
        )
        return
    }

    Scaffold(
        snackbarHost = { SnackbarHost(snackbarHostState) },
        containerColor = MaterialTheme.colorScheme.background,
    ) { padding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
                .verticalScroll(rememberScrollState())
                .padding(12.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                text = stringResource(R.string.app_name),
                style = MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.Bold,
                color = MaterialTheme.colorScheme.onBackground,
            )
            DeviceSection(
                slot = Profile.SLOT_SERVER,
                title = serverTitle,
                expanded = serverExpanded,
                onToggle = { serverExpanded = !serverExpanded },
                state = serverState,
                onPairClick = { pairSlot = Profile.SLOT_SERVER },
                onEditAddress = { editSlot = Profile.SLOT_SERVER },
                onUnpair = serverVm::unpair,
                onOpenConsole = { consoleSlot = Profile.SLOT_SERVER },
                onRetry = serverVm::retry,
                onRequestPower = serverVm::requestPower,
            )
            DeviceSection(
                slot = Profile.SLOT_LAPTOP,
                title = laptopTitle,
                expanded = laptopExpanded,
                onToggle = { laptopExpanded = !laptopExpanded },
                state = laptopState,
                onPairClick = { pairSlot = Profile.SLOT_LAPTOP },
                onEditAddress = { editSlot = Profile.SLOT_LAPTOP },
                onUnpair = laptopVm::unpair,
                onOpenConsole = { consoleSlot = Profile.SLOT_LAPTOP },
                onRetry = laptopVm::retry,
                onRequestPower = laptopVm::requestPower,
            )
        }
    }

    PairSlotDialogs(
        pairSlot = pairSlot,
        onPairSlotChange = { pairSlot = it },
        serverVm = serverVm,
        laptopVm = laptopVm,
        clientName = clientName,
    )
    EditSlotDialogs(
        editSlot = editSlot,
        onEditSlotChange = { editSlot = it },
        serverVm = serverVm,
        laptopVm = laptopVm,
    )
}

@Composable
private fun ObserveNotice(
    notice: Notice?,
    onShown: () -> Unit,
    snackbarHostState: SnackbarHostState,
) {
    LaunchedEffect(notice) {
        if (notice != null) {
            snackbarHostState.showSnackbar(notice.message)
            onShown()
        }
    }
}

@Composable
private fun PairSlotDialogs(
    pairSlot: String?,
    onPairSlotChange: (String?) -> Unit,
    serverVm: DeviceViewModel,
    laptopVm: DeviceViewModel,
    clientName: String,
) {
    val isServer = pairSlot == Profile.SLOT_SERVER
    val vm = if (isServer) serverVm else laptopVm
    val state by vm.state.collectAsStateWithLifecycle()
    val title = stringResource(R.string.pair_title) + " · " +
        stringResource(if (isServer) R.string.section_server else R.string.section_laptop)

    LaunchedEffect(pairSlot, state.profile) {
        if (pairSlot != null && state.profile != null) onPairSlotChange(null)
    }

    if (pairSlot != null) {
        PairingDialog(
            title = title,
            state = state.pairing,
            onDismiss = {
                vm.dismissPairingError()
                onPairSlotChange(null)
            },
            onPair = { host, port, code -> vm.pair(host, port, code, clientName) },
        )
    }
}

@Composable
private fun EditSlotDialogs(
    editSlot: String?,
    onEditSlotChange: (String?) -> Unit,
    serverVm: DeviceViewModel,
    laptopVm: DeviceViewModel,
) {
    if (editSlot == null) return
    val isServer = editSlot == Profile.SLOT_SERVER
    val vm = if (isServer) serverVm else laptopVm
    val state by vm.state.collectAsStateWithLifecycle()
    val profile = state.profile
    if (profile == null) {
        LaunchedEffect(editSlot) { onEditSlotChange(null) }
        return
    }
    AddressDialog(
        currentHost = profile.host,
        currentPort = profile.port,
        onDismiss = { onEditSlotChange(null) },
        onSave = { host, port -> vm.updateAddress(host, port) },
    )
}
