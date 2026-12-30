package com.netmode.app

import android.Manifest
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.RenderEffect
import android.graphics.Shader
import android.net.Uri
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.view.View
import android.view.ViewGroup
import android.view.animation.DecelerateInterpolator
import android.view.inputmethod.InputMethodManager
import android.widget.EditText
import android.widget.PopupMenu
import android.widget.TextView
import android.widget.Toast
import androidx.activity.OnBackPressedCallback
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AlertDialog
import androidx.appcompat.app.AppCompatActivity
import androidx.core.content.ContextCompat
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.updatePadding
import com.netmode.core.mobile.Mobile
import java.util.Locale
import kotlin.math.sin

/**
 * Single-screen NetMode UI: first-launch welcome, the Connect home screen
 * with the signature line animation and live timer, and the settings sheet.
 */
class MainActivity : AppCompatActivity(), NetModeState.Listener {

    private lateinit var config: NetModeConfig

    private lateinit var rootView: View
    private lateinit var welcomeRoot: View
    private lateinit var homeRoot: View
    private lateinit var brandBar: View
    private lateinit var bottomNav: View
    private lateinit var signatureLine: SignatureLineView
    private lateinit var statusText: TextView
    private lateinit var detailText: TextView
    private lateinit var connectButton: ConnectButtonView
    private lateinit var modePill: View
    private lateinit var modePillText: TextView
    private lateinit var timerChip: View
    private lateinit var timerDot: View
    private lateinit var timerText: TextView

    private lateinit var menuOverlay: View
    private lateinit var menuScrim: View
    private lateinit var menuSheet: View
    private lateinit var etDohUrl: EditText
    private lateinit var etPort: EditText
    private lateinit var tvSplitSize: TextView
    private lateinit var chipModeDoh: TextView
    private lateinit var chipModeSplit: TextView
    private lateinit var chipModeEch: TextView
    private lateinit var tvUpdateStatus: TextView
    private lateinit var tvVersion: TextView

    private var menuOpen = false
    private var pendingMode = NetModeConfig.MODE_DOH
    private var pendingSplitSize = NetModeConfig.DEFAULT_SPLIT_SIZE
    private var updateBusy = false

    private val main = Handler(Looper.getMainLooper())
    private var timerRunning = false
    private val timerTick = object : Runnable {
        override fun run() {
            updateTimer()
            if (timerRunning) main.postDelayed(this, 500)
        }
    }

    private val vpnConsentLauncher = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult()
    ) { result ->
        if (result.resultCode == RESULT_OK) {
            startVpnService()
        } else {
            showToast(getString(R.string.error_vpn_permission))
        }
    }

    private val notificationPermissionLauncher = registerForActivityResult(
        ActivityResultContracts.RequestPermission()
    ) { _ ->
        // Whether or not notifications are allowed, continue to the VPN prompt.
        requestVpnConsent()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        config = NetModeConfig(this)
        WindowCompat.setDecorFitsSystemWindows(window, false)
        setContentView(R.layout.activity_main)

        bindViews()
        setupWindow()
        setupInsets()
        setupListeners()
        setupBackHandling()

        menuOverlay.visibility = View.GONE
        applyWelcomeState(animate = false)
        refreshHome(NetModeState.snapshot)
        tvVersion.text = getString(R.string.about_version_fmt, BuildConfig.VERSION_NAME, Mobile.version())
    }

    override fun onStart() {
        super.onStart()
        NetModeState.addListener(this)
    }

    override fun onStop() {
        super.onStop()
        NetModeState.removeListener(this)
    }

    override fun onDestroy() {
        stopTimer()
        main.removeCallbacks(timerTick)
        super.onDestroy()
    }

    // ---------------------------------------------------------------------
    // Setup
    // ---------------------------------------------------------------------

    private fun bindViews() {
        rootView = findViewById(R.id.root)
        welcomeRoot = findViewById(R.id.welcomeRoot)
        homeRoot = findViewById(R.id.homeRoot)
        brandBar = findViewById(R.id.brandBar)
        bottomNav = findViewById(R.id.bottomNav)
        signatureLine = findViewById(R.id.signatureLine)
        statusText = findViewById(R.id.statusText)
        detailText = findViewById(R.id.detailText)
        connectButton = findViewById(R.id.connectButton)
        modePill = findViewById(R.id.modePill)
        modePillText = findViewById(R.id.modePillText)
        timerChip = findViewById(R.id.timerChip)
        timerDot = findViewById(R.id.timerDot)
        timerText = findViewById(R.id.timerText)

        menuOverlay = findViewById(R.id.menuOverlay)
        menuScrim = findViewById(R.id.menuScrim)
        menuSheet = findViewById(R.id.menuSheet)
        etDohUrl = findViewById(R.id.etDohUrl)
        etPort = findViewById(R.id.etPort)
        tvSplitSize = findViewById(R.id.tvSplitSize)
        chipModeDoh = findViewById(R.id.chipModeDoh)
        chipModeSplit = findViewById(R.id.chipModeSplit)
        chipModeEch = findViewById(R.id.chipModeEch)
        tvUpdateStatus = findViewById(R.id.tvUpdateStatus)
        tvVersion = findViewById(R.id.tvVersion)
    }

    private fun setupWindow() {
        val controller = WindowCompat.getInsetsController(window, window.decorView)
        controller.isAppearanceLightStatusBars = true
        controller.isAppearanceLightNavigationBars = true
    }

    private fun setupInsets() {
        val baseBrandTop = (10 * resources.displayMetrics.density).toInt()
        ViewCompat.setOnApplyWindowInsetsListener(rootView) { _, insets ->
            val bars = insets.getInsets(WindowInsetsCompat.Type.systemBars())
            val ime = insets.getInsets(WindowInsetsCompat.Type.ime())

            brandBar.updatePadding(top = baseBrandTop + bars.top)
            val navLp = bottomNav.layoutParams as ViewGroup.MarginLayoutParams
            if (navLp.bottomMargin != bars.bottom) {
                navLp.bottomMargin = bars.bottom
                bottomNav.layoutParams = navLp
            }
            welcomeRoot.updatePadding(top = bars.top, bottom = bars.bottom)
            menuSheet.updatePadding(bottom = maxOf(bars.bottom, ime.bottom))
            insets
        }
    }

    private fun setupListeners() {
        findViewById<View>(R.id.btnLetsGo).setOnClickListener {
            config.welcomeCompleted = true
            applyWelcomeState(animate = true)
        }
        connectButton.setOnClickListener { onConnectClicked() }
        modePill.setOnClickListener { showModeMenu() }
        findViewById<View>(R.id.navHome).setOnClickListener { closeMenu() }
        findViewById<View>(R.id.navMenu).setOnClickListener { openMenu() }
        findViewById<View>(R.id.btnCloseMenu).setOnClickListener { closeMenu() }
        menuScrim.setOnClickListener { closeMenu() }

        chipModeDoh.setOnClickListener { selectPendingMode(NetModeConfig.MODE_DOH) }
        chipModeSplit.setOnClickListener { selectPendingMode(NetModeConfig.MODE_SPLIT) }
        chipModeEch.setOnClickListener { selectPendingMode(NetModeConfig.MODE_ECH) }

        findViewById<View>(R.id.btnSplitMinus).setOnClickListener { changePendingSplitSize(-1) }
        findViewById<View>(R.id.btnSplitPlus).setOnClickListener { changePendingSplitSize(1) }

        findViewById<View>(R.id.btnSave).setOnClickListener { saveSettings() }
        findViewById<View>(R.id.btnCheckUpdates).setOnClickListener { runUpdateCheck() }
        findViewById<View>(R.id.tvOpenReleases).setOnClickListener { openUrl(UpdateChecker.RELEASES_URL) }
        findViewById<View>(R.id.tvGithub).setOnClickListener { openUrl(UpdateChecker.REPO_URL) }
        findViewById<View>(R.id.btnResetWelcome).setOnClickListener {
            config.welcomeCompleted = false
            closeMenu()
            applyWelcomeState(animate = true)
        }
    }

    private fun setupBackHandling() {
        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                if (menuOpen) {
                    closeMenu()
                } else {
                    isEnabled = false
                    onBackPressedDispatcher.onBackPressed()
                }
            }
        })
    }

    // ---------------------------------------------------------------------
    // Welcome + home state
    // ---------------------------------------------------------------------

    private fun applyWelcomeState(animate: Boolean) {
        val showWelcome = !config.welcomeCompleted
        welcomeRoot.visibility = if (showWelcome) View.VISIBLE else View.GONE
        homeRoot.visibility = if (showWelcome) View.GONE else View.VISIBLE
        if (animate) {
            val shown = if (showWelcome) welcomeRoot else homeRoot
            shown.alpha = 0f
            shown.animate().alpha(1f).setDuration(260).start()
        }
    }

    override fun onStateChanged(snapshot: NetModeState.Snapshot) {
        refreshHome(snapshot)
    }

    private fun refreshHome(snapshot: NetModeState.Snapshot) {
        val modeLabel = NetModeConfig.modeLabel(snapshot.mode)
        when (snapshot.phase) {
            NetModeState.Phase.DISCONNECTED -> {
                signatureLine.setPhase(SignatureLineView.Phase.DISCONNECTED)
                connectButton.setPhase(ConnectButtonView.Phase.DISCONNECTED)
                statusText.text = getString(R.string.status_not_connected)
                detailText.visibility = View.GONE
                connectButton.contentDescription = getString(R.string.cd_connect_button)
                timerChip.visibility = View.GONE
                stopTimer()
            }
            NetModeState.Phase.CONNECTING -> {
                signatureLine.setPhase(SignatureLineView.Phase.CONNECTING)
                connectButton.setPhase(ConnectButtonView.Phase.CONNECTING)
                statusText.text = getString(R.string.status_connecting)
                detailText.visibility = View.VISIBLE
                detailText.text = getString(R.string.detail_local_proxy_fmt, snapshot.port)
                connectButton.contentDescription = getString(R.string.cd_connect_button)
                timerChip.visibility = View.GONE
                stopTimer()
            }
            NetModeState.Phase.CONNECTED -> {
                signatureLine.setPhase(SignatureLineView.Phase.CONNECTED)
                connectButton.setPhase(ConnectButtonView.Phase.CONNECTED)
                statusText.text = getString(R.string.status_connected_fmt, modeLabel)
                detailText.visibility = View.VISIBLE
                detailText.text = getString(R.string.detail_local_proxy_fmt, snapshot.port)
                connectButton.contentDescription = getString(R.string.cd_disconnect_button)
                timerChip.visibility = View.VISIBLE
                startTimer()
            }
            NetModeState.Phase.ERROR -> {
                signatureLine.setPhase(SignatureLineView.Phase.DISCONNECTED)
                connectButton.setPhase(ConnectButtonView.Phase.DISCONNECTED)
                statusText.text = getString(R.string.status_not_connected)
                detailText.visibility = View.VISIBLE
                detailText.text = snapshot.message ?: getString(R.string.detail_idle_fmt, snapshot.port)
                connectButton.contentDescription = getString(R.string.cd_connect_button)
                timerChip.visibility = View.GONE
                stopTimer()
            }
        }
        modePillText.text = NetModeConfig.modeLabel(config.mode)
    }

    // ---------------------------------------------------------------------
    // Connect / disconnect
    // ---------------------------------------------------------------------

    private fun onConnectClicked() {
        when (NetModeState.snapshot.phase) {
            NetModeState.Phase.CONNECTING -> return
            NetModeState.Phase.CONNECTED -> disconnect()
            else -> {
                if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
                    showToast(getString(R.string.error_needs_android10))
                    return
                }
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
                    ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) !=
                    PackageManager.PERMISSION_GRANTED
                ) {
                    notificationPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
                } else {
                    requestVpnConsent()
                }
            }
        }
    }

    private fun requestVpnConsent() {
        val prepareIntent = VpnService.prepare(this)
        if (prepareIntent != null) {
            vpnConsentLauncher.launch(prepareIntent)
        } else {
            startVpnService()
        }
    }

    private fun startVpnService() {
        val intent = Intent(this, NetModeVpnService::class.java).setAction(NetModeVpnService.ACTION_START)
        ContextCompat.startForegroundService(this, intent)
    }

    private fun disconnect() {
        val intent = Intent(this, NetModeVpnService::class.java).setAction(NetModeVpnService.ACTION_STOP)
        startService(intent)
    }

    // ---------------------------------------------------------------------
    // Mode selector
    // ---------------------------------------------------------------------

    private fun showModeMenu() {
        if (NetModeState.snapshot.phase == NetModeState.Phase.CONNECTING) return
        val modes = listOf(
            NetModeConfig.MODE_DOH to getString(R.string.mode_doh),
            NetModeConfig.MODE_SPLIT to getString(R.string.mode_split),
            NetModeConfig.MODE_ECH to getString(R.string.mode_ech)
        )
        val popup = PopupMenu(this, modePill)
        for ((index, entry) in modes.withIndex()) {
            val title = if (entry.first == config.mode) "✓ ${entry.second}" else entry.second
            popup.menu.add(0, index, index, title)
        }
        popup.setOnMenuItemClickListener { item ->
            applyMode(modes[item.itemId].first)
            true
        }
        popup.show()
    }

    private fun applyMode(mode: String) {
        if (config.mode == mode) return
        config.mode = mode
        modePillText.text = NetModeConfig.modeLabel(mode)
        if (NetModeState.snapshot.phase == NetModeState.Phase.CONNECTED) {
            // Restart the tunnel in place with the new mode.
            startVpnService()
        }
    }

    // ---------------------------------------------------------------------
    // Timer
    // ---------------------------------------------------------------------

    private fun startTimer() {
        if (timerRunning) return
        timerRunning = true
        main.removeCallbacks(timerTick)
        main.post(timerTick)
    }

    private fun stopTimer() {
        timerRunning = false
        main.removeCallbacks(timerTick)
    }

    private fun updateTimer() {
        val snapshot = NetModeState.snapshot
        if (snapshot.phase != NetModeState.Phase.CONNECTED) return
        val elapsedMs = (SystemClock.elapsedRealtime() - snapshot.connectedAtElapsed).coerceAtLeast(0L)
        val totalSeconds = elapsedMs / 1000
        val hours = totalSeconds / 3600
        val minutes = (totalSeconds % 3600) / 60
        val seconds = totalSeconds % 60
        timerText.text = String.format(Locale.US, "%02d:%02d:%02d", hours, minutes, seconds)

        // Gentle pulse on the mint dot.
        val wave = 0.5f + 0.5f * sin((elapsedMs % 1600) / 1600f * 2f * Math.PI.toFloat())
        timerDot.alpha = 0.45f + 0.55f * wave
    }

    // ---------------------------------------------------------------------
    // Menu sheet
    // ---------------------------------------------------------------------

    private fun openMenu() {
        if (menuOpen) return
        menuOpen = true

        pendingMode = config.mode
        pendingSplitSize = config.splitSize
        etDohUrl.setText(config.dohUrl)
        etDohUrl.error = null
        etPort.setText(config.proxyPort.toString())
        etPort.error = null
        refreshMenuSelection()

        val sheetHeight = (rootView.height * 0.90f).toInt()
        val lp = menuSheet.layoutParams
        lp.height = sheetHeight
        menuSheet.layoutParams = lp

        menuOverlay.visibility = View.VISIBLE
        menuSheet.translationY = sheetHeight.toFloat()
        menuSheet.animate().translationY(0f).setDuration(280).setInterpolator(DecelerateInterpolator()).start()
        menuScrim.alpha = 0f
        menuScrim.animate().alpha(1f).setDuration(280).start()
        applyBlur(true)
    }

    private fun closeMenu() {
        if (!menuOpen) return
        menuOpen = false
        hideKeyboard()
        menuSheet.animate()
            .translationY(menuSheet.height.toFloat())
            .setDuration(220)
            .withEndAction {
                if (!menuOpen) menuOverlay.visibility = View.GONE
            }
            .start()
        menuScrim.animate().alpha(0f).setDuration(220).start()
        applyBlur(false)
    }

    private fun applyBlur(enabled: Boolean) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            homeRoot.setRenderEffect(
                if (enabled) RenderEffect.createBlurEffect(22f, 22f, Shader.TileMode.CLAMP) else null
            )
        }
    }

    private fun hideKeyboard() {
        val imm = getSystemService(Context.INPUT_METHOD_SERVICE) as InputMethodManager
        imm.hideSoftInputFromWindow(menuSheet.windowToken, 0)
        currentFocus?.clearFocus()
    }

    private fun selectPendingMode(mode: String) {
        pendingMode = mode
        refreshMenuSelection()
    }

    private fun changePendingSplitSize(delta: Int) {
        pendingSplitSize = (pendingSplitSize + delta)
            .coerceIn(NetModeConfig.MIN_SPLIT_SIZE, NetModeConfig.MAX_SPLIT_SIZE)
        refreshMenuSelection()
    }

    private fun refreshMenuSelection() {
        chipModeDoh.isSelected = pendingMode == NetModeConfig.MODE_DOH
        chipModeSplit.isSelected = pendingMode == NetModeConfig.MODE_SPLIT
        chipModeEch.isSelected = pendingMode == NetModeConfig.MODE_ECH
        tvSplitSize.text = pendingSplitSize.toString()
    }

    private fun saveSettings() {
        val dohUrl = etDohUrl.text.toString().trim()
        if (!NetModeConfig.isValidDoHUrl(dohUrl)) {
            etDohUrl.error = getString(R.string.error_doh_url)
            etDohUrl.requestFocus()
            return
        }
        val port = etPort.text.toString().trim().toIntOrNull()
        if (port == null || port < NetModeConfig.MIN_PORT || port > NetModeConfig.MAX_PORT) {
            etPort.error = getString(R.string.error_port)
            etPort.requestFocus()
            return
        }
        if (pendingSplitSize < NetModeConfig.MIN_SPLIT_SIZE || pendingSplitSize > NetModeConfig.MAX_SPLIT_SIZE) {
            showToast(getString(R.string.error_split_size))
            return
        }

        val phase = NetModeState.snapshot.phase
        val wasRunning = phase == NetModeState.Phase.CONNECTED || phase == NetModeState.Phase.CONNECTING
        val changed = config.mode != pendingMode ||
            config.dohUrl != dohUrl ||
            config.splitSize != pendingSplitSize ||
            config.proxyPort != port

        config.mode = pendingMode
        config.dohUrl = dohUrl
        config.splitSize = pendingSplitSize
        config.proxyPort = port

        closeMenu()
        showToast(getString(R.string.toast_settings_saved))
        refreshHome(NetModeState.snapshot)
        if (wasRunning && changed) {
            startVpnService()
        }
    }

    // ---------------------------------------------------------------------
    // Update check
    // ---------------------------------------------------------------------

    private fun runUpdateCheck() {
        if (updateBusy) return
        updateBusy = true
        tvUpdateStatus.text = getString(R.string.update_checking)
        UpdateChecker.check(BuildConfig.VERSION_NAME) { result ->
            updateBusy = false
            if (!result.ok) {
                tvUpdateStatus.text = getString(R.string.update_failed)
                return@check
            }
            val latest = result.latestVersion ?: ""
            if (result.updateAvailable) {
                tvUpdateStatus.text = getString(R.string.update_available_fmt, latest)
                val url = result.releaseUrl
                if (url != null && UpdateChecker.isAllowedReleaseUrl(url)) {
                    AlertDialog.Builder(this)
                        .setTitle(R.string.update_dialog_title)
                        .setMessage(getString(R.string.update_dialog_message_fmt, latest))
                        .setPositiveButton(R.string.action_open) { _, _ -> openUrl(url) }
                        .setNegativeButton(R.string.action_later, null)
                        .show()
                }
            } else {
                tvUpdateStatus.text = getString(R.string.update_up_to_date_fmt, latest)
            }
        }
    }

    private fun openUrl(url: String) {
        try {
            startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        } catch (_: ActivityNotFoundException) {
            // No browser installed; nothing else to do.
        }
    }

    private fun showToast(message: String) {
        Toast.makeText(this, message, Toast.LENGTH_SHORT).show()
    }
}
