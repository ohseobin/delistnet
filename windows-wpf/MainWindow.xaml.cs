using System;
using System.ComponentModel;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using System.Windows.Input;
using System.Windows.Media;
using System.Windows.Media.Animation;
using System.Windows.Media.Effects;
using System.Windows.Shapes;
using System.Windows.Threading;
using NetMode.Models;
using NetMode.Services;

namespace NetMode;

/// <summary>
/// NetMode v0.3 main window: native WPF shell for the onboarding screen, the
/// Connect screen with its animated signature line, the settings drawer, the
/// system tray icon and the Go proxy engine / Windows system proxy lifecycle.
/// </summary>
public partial class MainWindow : Window
{
    private enum ConnectionState
    {
        Disconnected,
        Connecting,
        Connected,
    }

    // Signature line geometry constants (560 x 262 design space, same as the v0.2 web UI).
    private const double GeoW = 560;
    private const double GeoYB = 238;
    private const double GeoCX = 280;
    private const double GeoR = 84;
    private const double GeoH = 152;
    private const double GeoS = 46;
    private const double GeoK = 0.5523;
    private const double GeoStrokeThickness = 5.4;
    private const double MorphMs = 620;

    private readonly AppConfig _config;
    private readonly CoreProcessService _core = new();
    private readonly TrayService _tray;
    private readonly DispatcherTimer _timerTick = new() { Interval = TimeSpan.FromMilliseconds(250) };
    private readonly DispatcherTimer _morphTick = new() { Interval = TimeSpan.FromMilliseconds(15) };
    private readonly DispatcherTimer _toastTimer = new();
    private readonly DispatcherTimer _pulseDelayTimer = new();

    private ConnectionState _state = ConnectionState.Disconnected;
    private bool _busy;
    private bool _menuOpen;
    private bool _hoverConnect;
    private bool _isExiting;
    private bool _trayTipShown;
    private bool _loadingFields;
    private bool _updateBusy;
    private DateTime _connectedAt = DateTime.MinValue;

    // Signature line morph state (1 = rounded arch, 0 = flat straight line).
    private double _lift = 1.0;
    private double _liftFrom = 1.0;
    private double _liftTo = 1.0;
    private DateTime _morphStart;

    // ---------------------------------------------------------------------
    // Brushes and effects (frozen so they can be shared freely)
    // ---------------------------------------------------------------------

    private static readonly SolidColorBrush WhiteBrush = MakeBrush(0xFFFFFFFF);
    private static readonly SolidColorBrush MintBrush = MakeBrush(0xFF3DF56D);
    private static readonly SolidColorBrush MintSoftBrush = MakeBrush(0xFFD9FFE6);
    private static readonly SolidColorBrush NavInkBrush = MakeBrush(0xFF0D1E52);
    private static readonly SolidColorBrush MintInkBrush = MakeBrush(0xFF0A3A26);
    private static readonly SolidColorBrush IdleBorderBrush = MakeBrush(0x85193280);
    private static readonly SolidColorBrush ActiveBorderBrush = MakeBrush(0xF23DF56D);
    private static readonly SolidColorBrush NavActiveBrush = MakeBrush(0x33FFFFFF);
    private static readonly SolidColorBrush NavBorderBrush = MakeBrush(0x5CFFFFFF);
    private static readonly SolidColorBrush MintSelectedBrush = MakeBrush(0x293DF56D);

    private static readonly Brush ConnectBgIdle = MakeRadial(
        new[] { (0x6BFFFFFFu, 0.0), (0x1AFFFFFFu, 0.46), (0x0DFFFFFFu, 0.72), (0x29FFFFFFu, 1.0) },
        0.5,
        0.24);

    private static readonly Brush ConnectBgConnected = MakeRadial(
        new[] { (0x80FFFFFFu, 0.0), (0x47D6FFE4u, 0.46), (0x293DF56Du, 0.72), (0x423DF56Du, 1.0) },
        0.5,
        0.24);

    private static readonly Brush HaloIdle = MakeRadial(
        new[] { (0x59FFFFFFu, 0.0), (0x00FFFFFFu, 0.66) },
        0.5,
        0.5);

    private static readonly Brush HaloConnected = MakeRadial(
        new[] { (0x8C3DF56Du, 0.0), (0x003DF56Du, 0.7) },
        0.5,
        0.5);

    private static readonly Brush LineGradientBrush = CreateLineGradient();
    private static readonly Effect MarkShadowIdle = CreateMarkShadow(false);
    private static readonly Effect MarkShadowConnected = CreateMarkShadow(true);
    private static readonly Effect LineShadowEffect = CreateLineShadow();
    private static readonly Effect LineGlowEffect = CreateLineGlow();

    // ---------------------------------------------------------------------
    // Construction
    // ---------------------------------------------------------------------

    public MainWindow(AppConfig config)
    {
        _config = config;
        InitializeComponent();

        _tray = new TrayService();
        _tray.OpenRequested += ShowFromTray;
        _tray.ToggleConnectionRequested += () => { _ = ToggleConnectionAsync(); };
        _tray.ExitRequested += () => Dispatcher.BeginInvoke(new Action(ShutdownSafely));

        _timerTick.Tick += (_, _) =>
        {
            if (_state == ConnectionState.Connected)
            {
                TimerText.Text = FormatElapsed(DateTime.Now - _connectedAt);
            }
        };
        _morphTick.Tick += MorphTick_Tick;
        _toastTimer.Tick += (_, _) =>
        {
            _toastTimer.Stop();
            ToastBorder.BeginAnimation(OpacityProperty, new DoubleAnimation(0.0, TimeSpan.FromMilliseconds(220)));
        };
        _pulseDelayTimer.Tick += (_, _) =>
        {
            _pulseDelayTimer.Stop();
            if (_state == ConnectionState.Connected)
            {
                StartPulseRingCore(PulseRing2, PulseScale2);
            }
        };

        _lift = 1.0;
        _liftTo = 1.0;
        UpdateLineGeometry();
        UpdateModeUi();
        SetState(ConnectionState.Disconnected);

        if (_config.WelcomeCompleted)
        {
            ShowMainView(animate: false);
        }
        else
        {
            ShowWelcomeView();
        }
    }

    // ---------------------------------------------------------------------
    // Public lifecycle hooks (App.OnExit / tray / single-instance listener)
    // ---------------------------------------------------------------------

    /// <summary>Brings the window back from the tray (or restores it from minimized).</summary>
    public void ShowFromTray()
    {
        if (_isExiting)
        {
            return;
        }

        bool wasHidden = !IsVisible;
        if (wasHidden)
        {
            Show();
        }

        if (wasHidden || WindowState == WindowState.Minimized)
        {
            WindowState = WindowState.Normal;
        }

        Activate();
        try
        {
            Topmost = true;
            Topmost = false;
        }
        catch
        {
            // Ignore.
        }

        Focus();
    }

    /// <summary>Idempotent emergency cleanup: stops the proxy engine and restores the proxy.</summary>
    public void EmergencyCleanup()
    {
        try
        {
            _timerTick.Stop();
            _morphTick.Stop();
            _toastTimer.Stop();
            _pulseDelayTimer.Stop();
        }
        catch
        {
            // Ignore.
        }

        try
        {
            _core.Stop();
        }
        catch
        {
            // Ignore.
        }

        try
        {
            SystemProxyService.Restore();
        }
        catch
        {
            // Ignore.
        }
    }

    /// <summary>
    /// Marks the exit as explicit (Windows session end, crash shutdown) so the
    /// window is allowed to close instead of hiding to the tray, and restores
    /// the proxy engine / Windows system proxy.
    /// </summary>
    public void PrepareForExit()
    {
        _isExiting = true;
        EmergencyCleanup();
    }

    /// <summary>
    /// Explicit exit path (tray Exit, app shutdown hook): stops the proxy engine,
    /// restores the Windows system proxy, disposes the tray icon and shuts the
    /// app down.
    /// </summary>
    public void ShutdownSafely()
    {
        if (_isExiting)
        {
            return;
        }

        _isExiting = true;

        try
        {
            ModePopup.IsOpen = false;
        }
        catch
        {
            // Ignore.
        }

        EmergencyCleanup();

        try
        {
            _tray.Dispose();
        }
        catch
        {
            // Ignore.
        }

        try
        {
            Application.Current.Shutdown();
        }
        catch
        {
            // Ignore.
        }
    }

    // ---------------------------------------------------------------------
    // Window chrome / keyboard
    // ---------------------------------------------------------------------

    private void Window_Loaded(object sender, RoutedEventArgs e)
    {
        ApplyLayout();
    }

    private void Window_Closing(object sender, CancelEventArgs e)
    {
        if (_isExiting)
        {
            return;
        }

        // Close button (X) and Alt+F4 hide the window to the system tray and
        // keep the proxy engine and the Windows system proxy running. Only an
        // explicit exit (tray Exit, Windows session end) quits the app.
        e.Cancel = true;
        HideToTray();
    }

    private void Window_PreviewKeyDown(object sender, KeyEventArgs e)
    {
        if (e.Key != Key.Escape)
        {
            return;
        }

        if (ModePopup.IsOpen)
        {
            ModePopup.IsOpen = false;
            e.Handled = true;
        }
        else if (_menuOpen)
        {
            CloseMenu();
            e.Handled = true;
        }
    }

    private void Window_PreviewMouseLeftButtonDown(object sender, MouseButtonEventArgs e)
    {
        // Clicking anywhere outside the mode dropdown closes it.
        if (!ModePopup.IsOpen)
        {
            return;
        }

        if (ModeButton.IsMouseOver || ModePopup.IsMouseOver)
        {
            return;
        }

        ModePopup.IsOpen = false;
    }

    private void Window_MouseLeftButtonDown(object sender, MouseButtonEventArgs e)
    {
        if (e.ChangedButton != MouseButton.Left)
        {
            return;
        }

        if (_menuOpen)
        {
            return;
        }

        if (IsInteractiveSource(e.OriginalSource as DependencyObject))
        {
            return;
        }

        if (e.ClickCount == 2)
        {
            WindowState = WindowState == WindowState.Maximized ? WindowState.Normal : WindowState.Maximized;
            return;
        }

        try
        {
            DragMove();
        }
        catch (InvalidOperationException)
        {
            // Mouse button was released before the drag started.
        }
    }

    private static bool IsInteractiveSource(DependencyObject? source)
    {
        int guard = 0;
        while (source != null && guard++ < 64)
        {
            if (source is ButtonBase || source is TextBoxBase || source is Thumb || source is ScrollBar)
            {
                return true;
            }

            if (source is Visual || source is System.Windows.Media.Media3D.Visual3D)
            {
                source = VisualTreeHelper.GetParent(source);
            }
            else
            {
                source = LogicalTreeHelper.GetParent(source);
            }
        }

        return false;
    }

    private void MinimizeButton_Click(object sender, RoutedEventArgs e)
    {
        WindowState = WindowState.Minimized;
    }

    private void CloseButton_Click(object sender, RoutedEventArgs e)
    {
        HideToTray();
    }

    /// <summary>
    /// Hides the window to the system tray while the proxy engine and the
    /// system proxy stay active. The first hide shows a one-time balloon tip.
    /// </summary>
    private void HideToTray()
    {
        if (_isExiting)
        {
            return;
        }

        try
        {
            ModePopup.IsOpen = false;
        }
        catch
        {
            // Ignore.
        }

        CloseMenu();
        Hide();

        if (!_trayTipShown)
        {
            _trayTipShown = true;
            _tray.ShowBalloonTip(
                "NetMode",
                "NetMode is still running in the system tray. Right-click the icon and choose Exit to quit.");
        }
    }

    // ---------------------------------------------------------------------
    // Responsive layout
    // ---------------------------------------------------------------------

    private void Window_SizeChanged(object sender, SizeChangedEventArgs e)
    {
        ApplyLayout();
    }

    private void ApplyLayout()
    {
        double w = ActualWidth;
        double h = ActualHeight;
        if (w < 1 || h < 1)
        {
            return;
        }

        bool narrow = w < 780;

        // ---- Bottom navigation bar ----
        double navHeight = Math.Clamp(h * 0.115, 62, 110);
        BottomNav.Height = navHeight;
        double navButtonWidth = Math.Clamp(w * 0.17, 104, 190);
        double navButtonHeight = Math.Clamp(navHeight - 24, 46, 70);
        NavHomeButton.Width = navButtonWidth;
        NavMenuButton.Width = navButtonWidth;
        NavHomeButton.Height = navButtonHeight;
        NavMenuButton.Height = navButtonHeight;
        NavHomeButton.Margin = new Thickness(0, 0, Math.Clamp(w * 0.21, 18, 340), 0);

        // ---- Brand ----
        BrandMark.Height = Math.Clamp(h * 0.052, 26, 50);
        BrandName.FontSize = Math.Clamp(w * 0.012, 14, 21);
        if (narrow)
        {
            BrandPanel.HorizontalAlignment = HorizontalAlignment.Center;
            BrandPanel.Margin = new Thickness(48, 18, 48, 0);
        }
        else
        {
            BrandPanel.HorizontalAlignment = HorizontalAlignment.Left;
            BrandPanel.Margin = new Thickness(
                Math.Clamp(w * 0.025, 18, 46),
                Math.Clamp(h * 0.03, 16, 34),
                0,
                0);
        }

        // ---- Stage grid: wide = two columns, narrow = stacked rows ----
        double circleDiameter;
        double sceneWidth;
        if (narrow)
        {
            StageCol0.Width = new GridLength(1, GridUnitType.Star);
            StageCol1.Width = new GridLength(0);
            StageRow0.Height = new GridLength(0.95, GridUnitType.Star);
            StageRow1.Height = new GridLength(1.05, GridUnitType.Star);

            Grid.SetRow(VisualPanel, 0);
            Grid.SetColumn(VisualPanel, 0);
            Grid.SetRow(ControlsPanel, 1);
            Grid.SetColumn(ControlsPanel, 0);

            StageGrid.Margin = new Thickness(16, 56, 16, navHeight);
            VisualPanel.Margin = new Thickness(0);
            ControlsPanel.Margin = new Thickness(0, 0, 0, 6);

            double available = Math.Max(240, h - navHeight - 64);
            double row0 = available * 0.475;
            double sceneHeight = Math.Max(110, row0 - 58);
            sceneWidth = Math.Min(w - 40, Math.Max(190, sceneHeight * (560.0 / 262.0)));
            circleDiameter = Math.Clamp(Math.Min(w * 0.46, available * 0.23), 116, 250);
        }
        else
        {
            StageCol0.Width = new GridLength(0.95, GridUnitType.Star);
            StageCol1.Width = new GridLength(1.5, GridUnitType.Star);
            StageRow0.Height = new GridLength(1, GridUnitType.Star);
            StageRow1.Height = new GridLength(0);

            Grid.SetRow(ControlsPanel, 0);
            Grid.SetColumn(ControlsPanel, 0);
            Grid.SetRow(VisualPanel, 0);
            Grid.SetColumn(VisualPanel, 1);

            StageGrid.Margin = new Thickness(
                Math.Clamp(w * 0.05, 24, 110),
                Math.Clamp(h * 0.08, 38, 90),
                Math.Clamp(w * 0.05, 24, 110),
                navHeight);
            ControlsPanel.Margin = new Thickness(0, 14, 0, 0);
            VisualPanel.Margin = new Thickness(0, -6, 0, 0);

            sceneWidth = Math.Min(820, Math.Max(300, Math.Min(w * 0.52, h * 0.64)));
            circleDiameter = Math.Clamp(Math.Min(w * 0.21, h * 0.39), 168, 420);
        }

        // ---- Connect circle ----
        ConnectButton.Width = circleDiameter;
        ConnectButton.Height = circleDiameter;
        ConnectHalo.Width = circleDiameter * 1.22;
        ConnectHalo.Height = circleDiameter * 1.22;
        PulseRing1.Width = circleDiameter;
        PulseRing1.Height = circleDiameter;
        PulseRing2.Width = circleDiameter;
        PulseRing2.Height = circleDiameter;

        double markHeight = circleDiameter * 0.37;
        ConnectMark.Height = markHeight;
        ConnectMark.Width = markHeight * (561.0 / 639.0);
        ConnectLabel.FontSize = Math.Clamp(circleDiameter * 0.105, 16, 34);
        ConnectLabel.Margin = new Thickness(0, Math.Clamp(circleDiameter * 0.025, 4, 12), 0, 0);

        // ---- Mode pill and timer ----
        ModeButton.Margin = new Thickness(0, Math.Clamp(circleDiameter * 0.075, 10, 22), 0, 0);
        ModeCurrentText.FontSize = Math.Clamp(circleDiameter * 0.064, 13, 19);
        ModeCurrentText.MinWidth = Math.Clamp(circleDiameter * 0.30, 54, 84);
        ModeChevron.Width = Math.Clamp(circleDiameter * 0.06, 12, 17);
        ModeChevron.Height = ModeChevron.Width;
        TimerText.FontSize = Math.Clamp(circleDiameter * 0.06, 12, 16);
        TimerCapsule.Margin = new Thickness(0, Math.Clamp(circleDiameter * 0.055, 8, 16), 0, 0);

        // ---- Signature line scene ----
        VisualScene.Width = sceneWidth;
        VisualScene.Height = sceneWidth * (262.0 / 560.0);
        if (narrow)
        {
            StatusText.FontSize = Math.Clamp(w * 0.05, 17, 26);
            StatusSubText.FontSize = 12.5;
        }
        else
        {
            StatusText.FontSize = Math.Clamp(w * 0.0185, 18, 32);
            StatusSubText.FontSize = Math.Clamp(w * 0.0105, 12, 19);
        }

        // ---- Menu drawer ----
        if (_menuOpen)
        {
            MenuPanel.Width = Math.Min(440, Math.Max(300, w * 0.94));
        }

        // ---- Welcome screen ----
        ApplyWelcomeLayout(narrow, w, h);
    }

    private void ApplyWelcomeLayout(bool narrow, double w, double h)
    {
        double sidePad = Math.Clamp(w * 0.044, 22, 84);
        if (narrow)
        {
            WelcomeArtHost.Margin = new Thickness(sidePad, Math.Clamp(h * 0.07, 28, 70), sidePad, 0);
            WelcomeBar.Margin = new Thickness(sidePad, 18, sidePad, Math.Clamp(h * 0.06, 24, 56));
            WelcomeTitle.FontSize = Math.Clamp(w * 0.068, 22, 38);
            WelcomeTitle.HorizontalAlignment = HorizontalAlignment.Center;
            WelcomeTitle.TextAlignment = TextAlignment.Center;
            WelcomeTitle.TextWrapping = TextWrapping.Wrap;
            WelcomeTitle.Margin = new Thickness(0, 0, 0, 22);

            Grid.SetColumn(LetsGoButton, 0);
            Grid.SetRow(LetsGoButton, 1);
            LetsGoButton.HorizontalAlignment = HorizontalAlignment.Center;
            LetsGoButton.Width = Math.Min(420, Math.Max(220, w - sidePad * 2));
            LetsGoButton.Padding = new Thickness(24, 18, 24, 18);
            LetsGoButton.FontSize = 24;
        }
        else
        {
            WelcomeArtHost.Margin = new Thickness(sidePad, Math.Clamp(h * 0.055, 24, 60), sidePad, 0);
            WelcomeBar.Margin = new Thickness(
                sidePad,
                0,
                sidePad,
                Math.Clamp(h * 0.05, 24, 54));
            WelcomeTitle.FontSize = Math.Clamp(w * 0.0355, 28, 60);
            WelcomeTitle.HorizontalAlignment = HorizontalAlignment.Left;
            WelcomeTitle.TextAlignment = TextAlignment.Left;
            WelcomeTitle.TextWrapping = TextWrapping.NoWrap;
            WelcomeTitle.Margin = new Thickness(0);

            Grid.SetColumn(LetsGoButton, 1);
            Grid.SetRow(LetsGoButton, 0);
            LetsGoButton.HorizontalAlignment = HorizontalAlignment.Right;
            LetsGoButton.Width = Math.Clamp(w * 0.30, 240, 480);
            LetsGoButton.Padding = new Thickness(30, 22, 30, 22);
            LetsGoButton.FontSize = Math.Clamp(w * 0.0205, 20, 34);
        }
    }

    // ---------------------------------------------------------------------
    // Welcome screen
    // ---------------------------------------------------------------------

    private void LetsGoButton_Click(object sender, RoutedEventArgs e)
    {
        _config.WelcomeCompleted = true;
        ConfigService.Save(_config);
        ShowMainView(animate: true);
    }

    private void ResetWelcomeButton_Click(object sender, RoutedEventArgs e)
    {
        _config.WelcomeCompleted = false;
        ConfigService.Save(_config);
        ShowWelcomeView();
    }

    private void ShowMainView(bool animate)
    {
        WelcomeLayer.Visibility = Visibility.Collapsed;
        AppLayer.Visibility = Visibility.Visible;
        WindowButtons.Visibility = Visibility.Visible;
        if (animate)
        {
            AppLayer.BeginAnimation(OpacityProperty, new DoubleAnimation(0.0, 1.0, TimeSpan.FromMilliseconds(350)));
        }
        else
        {
            AppLayer.BeginAnimation(OpacityProperty, null);
            AppLayer.Opacity = 1;
        }

        ApplyLayout();
    }

    private void ShowWelcomeView()
    {
        CloseMenu();
        AppLayer.Visibility = Visibility.Collapsed;
        WelcomeLayer.Visibility = Visibility.Visible;
        WindowButtons.Visibility = Visibility.Visible;
        ApplyLayout();
    }

    // ---------------------------------------------------------------------
    // Connection lifecycle
    // ---------------------------------------------------------------------

    private async void ConnectButton_Click(object sender, RoutedEventArgs e)
    {
        await ToggleConnectionAsync();
    }

    private void ConnectButton_MouseEnter(object sender, MouseEventArgs e)
    {
        _hoverConnect = true;
        if (_state == ConnectionState.Connected)
        {
            UpdateConnectButtonVisual();
        }
    }

    private void ConnectButton_MouseLeave(object sender, MouseEventArgs e)
    {
        _hoverConnect = false;
        if (_state == ConnectionState.Connected)
        {
            UpdateConnectButtonVisual();
        }
    }

    private async Task ToggleConnectionAsync()
    {
        if (_busy)
        {
            return;
        }

        if (_state == ConnectionState.Connected)
        {
            Disconnect();
            return;
        }

        if (_state == ConnectionState.Connecting)
        {
            return;
        }

        await ConnectAsync();
    }

    private async Task ConnectAsync()
    {
        _busy = true;
        try
        {
            // Start from a clean slate: no stale engine, no stale proxy backup.
            _core.Stop();
            SystemProxyService.Restore();
            SetState(ConnectionState.Connecting);

            CoreStartResult result = await Task.Run(() => _core.Start(_config, _config.ProxyPort));
            if (!result.Ok)
            {
                FailConnect(result.Error ?? "Could not start the local proxy.");
                return;
            }

            if (_config.SystemProxyEnabled)
            {
                if (!SystemProxyService.Apply(_config.ProxyPort, out string? proxyError))
                {
                    FailConnect("Could not enable the Windows system proxy: " + (proxyError ?? "unknown error"));
                    return;
                }
            }

            _connectedAt = DateTime.MinValue;
            SetState(ConnectionState.Connected);
        }
        catch (Exception ex)
        {
            FailConnect(ex.Message);
        }
        finally
        {
            _busy = false;
        }
    }

    private void FailConnect(string message)
    {
        try
        {
            _core.Stop();
        }
        catch
        {
            // Ignore.
        }

        try
        {
            SystemProxyService.Restore();
        }
        catch
        {
            // Ignore.
        }

        SetState(ConnectionState.Disconnected);
        ShowToast(message);
    }

    private void Disconnect()
    {
        try
        {
            _core.Stop();
        }
        catch
        {
            // Ignore.
        }

        try
        {
            SystemProxyService.Restore();
        }
        catch
        {
            // Ignore.
        }

        SetState(ConnectionState.Disconnected);
    }

    /// <summary>
    /// Restarts the proxy with the current settings while staying connected:
    /// gives the system proxy back, restarts the Go core and re-applies it.
    /// </summary>
    private async Task ApplyConfigLiveAsync()
    {
        if (_state != ConnectionState.Connected)
        {
            return;
        }

        _busy = true;
        try
        {
            SystemProxyService.Restore();
            SetState(ConnectionState.Connecting);

            CoreStartResult result = await Task.Run(() => _core.Start(_config, _config.ProxyPort));
            if (!result.Ok)
            {
                FailConnect(result.Error ?? "Could not restart the local proxy.");
                return;
            }

            if (_config.SystemProxyEnabled)
            {
                if (!SystemProxyService.Apply(_config.ProxyPort, out string? proxyError))
                {
                    FailConnect("Could not enable the Windows system proxy: " + (proxyError ?? "unknown error"));
                    return;
                }
            }

            SetState(ConnectionState.Connected);
        }
        catch (Exception ex)
        {
            FailConnect(ex.Message);
        }
        finally
        {
            _busy = false;
        }
    }

    private void SetState(ConnectionState state)
    {
        _state = state;
        bool connected = state == ConnectionState.Connected;
        bool connecting = state == ConnectionState.Connecting;

        UpdateConnectButtonVisual();

        // ---- Status copy ----
        if (connecting)
        {
            StatusText.Text = "Connecting...";
        }
        else if (connected)
        {
            StatusText.Text = "Connected \u00B7 " + ModeDisplayName(_config.Mode);
        }
        else
        {
            StatusText.Text = "Not connected...";
        }

        StatusSubText.Text = "Local proxy \u00B7 127.0.0.1:" + _config.ProxyPort
            + (connected && SystemProxyService.IsApplied ? " \u00B7 System proxy on" : string.Empty);
        StatusSubText.Opacity = connected ? 1.0 : 0.0;

        // ---- Live timer ----
        if (connected)
        {
            if (_connectedAt == DateTime.MinValue)
            {
                _connectedAt = DateTime.Now;
            }

            TimerText.Text = FormatElapsed(DateTime.Now - _connectedAt);
            TimerCapsule.Opacity = 1.0;
            if (!_timerTick.IsEnabled)
            {
                _timerTick.Start();
            }
        }
        else
        {
            _timerTick.Stop();
            if (!connecting)
            {
                _connectedAt = DateTime.MinValue;
                TimerText.Text = "00:00:00";
            }

            TimerCapsule.Opacity = 0.0;
        }

        // ---- Signature line ----
        SetLiftTarget(connected || connecting ? 0.0 : 1.0);
        ApplyLineStyle(connected, connecting);

        // ---- Pulse rings ----
        if (connected)
        {
            StartPulseRings();
        }
        else
        {
            StopPulseRings();
        }

        // ---- Tray ----
        try
        {
            _tray.SetState(connected, ModeDisplayName(_config.Mode));
        }
        catch
        {
            // Tray is cosmetic.
        }
    }

    private void UpdateConnectButtonVisual()
    {
        bool connected = _state == ConnectionState.Connected;
        bool connecting = _state == ConnectionState.Connecting;

        if (connected)
        {
            ConnectLabel.Text = _hoverConnect ? "Disconnect" : "Connected";
        }
        else
        {
            ConnectLabel.Text = connecting ? "Connecting..." : "Connect";
        }

        ConnectLabel.Foreground = connected ? MintInkBrush : NavInkBrush;
        ConnectButton.BorderBrush = connected ? ActiveBorderBrush : IdleBorderBrush;
        ConnectButton.Background = connected ? ConnectBgConnected : ConnectBgIdle;
        ConnectHalo.Fill = connected ? HaloConnected : HaloIdle;
        ConnectHalo.Opacity = connected ? 1.0 : 0.9;
        ConnectMark.Effect = connected ? MarkShadowConnected : MarkShadowIdle;
    }

    private static string FormatElapsed(TimeSpan span)
    {
        if (span < TimeSpan.Zero)
        {
            span = TimeSpan.Zero;
        }

        int hours = (int)span.TotalHours;
        return string.Format("{0:00}:{1:00}:{2:00}", hours, span.Minutes, span.Seconds);
    }

    // ---------------------------------------------------------------------
    // Signature line: arch <-> flat flowing line
    // ---------------------------------------------------------------------

    private void SetLiftTarget(double target)
    {
        if (Math.Abs(target - _liftTo) < 1e-6 && (_morphTick.IsEnabled || Math.Abs(_lift - target) < 1e-4))
        {
            return;
        }

        _liftFrom = _lift;
        _liftTo = target;
        _morphStart = DateTime.UtcNow;

        if (Math.Abs(_liftFrom - target) < 1e-4)
        {
            _morphTick.Stop();
            _lift = target;
            UpdateLineGeometry();
            return;
        }

        if (!_morphTick.IsEnabled)
        {
            _morphTick.Start();
        }
    }

    private void MorphTick_Tick(object? sender, EventArgs e)
    {
        double progress = Math.Min(1.0, (DateTime.UtcNow - _morphStart).TotalMilliseconds / MorphMs);
        _lift = _liftFrom + (_liftTo - _liftFrom) * EaseMorph(progress);
        UpdateLineGeometry();
        if (progress >= 1.0)
        {
            _morphTick.Stop();
            _lift = _liftTo;
            UpdateLineGeometry();
        }
    }

    /// <summary>Cubic-bezier(0.65, 0, 0.35, 1) easing, solved the same way as the web UI.</summary>
    private static double EaseMorph(double p)
    {
        if (p <= 0)
        {
            return 0;
        }

        if (p >= 1)
        {
            return 1;
        }

        const double x1 = 0.65;
        const double y1 = 0.0;
        const double x2 = 0.35;
        const double y2 = 1.0;

        double cx = 3 * x1;
        double bx = 3 * (x2 - x1) - cx;
        double ax = 1 - cx - bx;
        double cy = 3 * y1;
        double by = 3 * (y2 - y1) - cy;
        double ay = 1 - cy - by;

        double SampleX(double t) => ((ax * t + bx) * t + cx) * t;
        double SampleY(double t) => ((ay * t + by) * t + cy) * t;
        double SampleDX(double t) => (3 * ax * t + 2 * bx) * t + cx;

        double x = p;
        for (int i = 0; i < 8; i++)
        {
            double err = SampleX(x) - p;
            if (Math.Abs(err) < 1e-6)
            {
                return SampleY(x);
            }

            double d = SampleDX(x);
            if (Math.Abs(d) < 1e-6)
            {
                break;
            }

            x -= err / d;
        }

        double lo = 0;
        double hi = 1;
        x = p;
        for (int i = 0; i < 24; i++)
        {
            double v = SampleX(x);
            if (Math.Abs(v - p) < 1e-6)
            {
                break;
            }

            if (v < p)
            {
                lo = x;
            }
            else
            {
                hi = x;
            }

            x = (lo + hi) / 2;
        }

        return SampleY(x);
    }

    private void UpdateLineGeometry()
    {
        double lift = _lift;
        double xl = GeoCX - GeoR;
        double xr = GeoCX + GeoR;

        double Y(double height) => GeoYB - lift * height;

        var geometry = new StreamGeometry();
        using (StreamGeometryContext ctx = geometry.Open())
        {
            ctx.BeginFigure(new Point(0, Y(0)), false, false);
            ctx.LineTo(new Point(xl - GeoS, Y(0)), true, true);
            ctx.BezierTo(
                new Point(xl - GeoS * 0.45, Y(0)),
                new Point(xl, Y(GeoS * 0.45)),
                new Point(xl, Y(GeoS)),
                true,
                true);
            ctx.LineTo(new Point(xl, Y(GeoH - GeoR)), true, true);
            ctx.BezierTo(
                new Point(xl, Y(GeoH - GeoR + GeoR * GeoK)),
                new Point(GeoCX - GeoR * GeoK, Y(GeoH)),
                new Point(GeoCX, Y(GeoH)),
                true,
                true);
            ctx.BezierTo(
                new Point(GeoCX + GeoR * GeoK, Y(GeoH)),
                new Point(xr, Y(GeoH - GeoR + GeoR * GeoK)),
                new Point(xr, Y(GeoH - GeoR)),
                true,
                true);
            ctx.LineTo(new Point(xr, Y(GeoS)), true, true);
            ctx.BezierTo(
                new Point(xr, Y(GeoS * 0.45)),
                new Point(xr + GeoS * 0.45, Y(0)),
                new Point(xr + GeoS, Y(0)),
                true,
                true);
            ctx.LineTo(new Point(GeoW, Y(0)), true, true);
        }

        geometry.Freeze();
        StatusLine.Data = geometry;
        StatusLineGlow.Data = geometry;
    }

    private void ApplyLineStyle(bool connected, bool connecting)
    {
        if (connected || connecting)
        {
            StatusLine.StrokeDashArray = CreateDashArray();
            StatusLine.BeginAnimation(Shape.StrokeDashOffsetProperty, CreateDashFlowAnimation());

            StatusLineGlow.StrokeDashArray = CreateDashArray();
            StatusLineGlow.BeginAnimation(Shape.StrokeDashOffsetProperty, CreateDashFlowAnimation());
            StatusLineGlow.BeginAnimation(OpacityProperty, null);

            if (connected)
            {
                StatusLine.Stroke = LineGradientBrush;
                StatusLine.Effect = LineGlowEffect;
                StatusLineGlow.Stroke = MintBrush;
                StatusLineGlow.Opacity = 0.8;
            }
            else
            {
                StatusLine.Stroke = WhiteBrush;
                StatusLine.Effect = LineShadowEffect;
                StatusLineGlow.Stroke = MintSoftBrush;
                StatusLineGlow.Opacity = 0.55;
            }
        }
        else
        {
            StatusLine.Stroke = WhiteBrush;
            StatusLine.Effect = LineShadowEffect;
            StatusLine.StrokeDashArray = new DoubleCollection();
            StatusLine.BeginAnimation(Shape.StrokeDashOffsetProperty, null);
            StatusLine.StrokeDashOffset = 0;

            StatusLineGlow.Stroke = WhiteBrush;
            StatusLineGlow.StrokeDashArray = new DoubleCollection();
            StatusLineGlow.BeginAnimation(Shape.StrokeDashOffsetProperty, null);
            StatusLineGlow.StrokeDashOffset = 0;

            // Gentle breathing glow behind the solid arch.
            var breathe = new DoubleAnimation(0.28, 0.5, TimeSpan.FromSeconds(2.6))
            {
                AutoReverse = true,
                RepeatBehavior = RepeatBehavior.Forever,
            };
            StatusLineGlow.BeginAnimation(OpacityProperty, breathe);
        }
    }

    private static DoubleCollection CreateDashArray()
    {
        // 15 17 user units, expressed in multiples of the stroke thickness.
        return new DoubleCollection { 15.0 / GeoStrokeThickness, 17.0 / GeoStrokeThickness };
    }

    private static DoubleAnimation CreateDashFlowAnimation()
    {
        return new DoubleAnimation(0, -32.0 / GeoStrokeThickness, TimeSpan.FromSeconds(0.82))
        {
            RepeatBehavior = RepeatBehavior.Forever,
        };
    }

    // ---------------------------------------------------------------------
    // Outer pulse rings (connected only)
    // ---------------------------------------------------------------------

    private void StartPulseRings()
    {
        StartPulseRingCore(PulseRing1, PulseScale1);
        _pulseDelayTimer.Stop();
        _pulseDelayTimer.Interval = TimeSpan.FromSeconds(1.45);
        _pulseDelayTimer.Start();
    }

    private static void StartPulseRingCore(Ellipse ring, ScaleTransform scale)
    {
        TimeSpan duration = TimeSpan.FromSeconds(2.9);
        var easing = new CubicEase { EasingMode = EasingMode.EaseOut };

        var scaleX = new DoubleAnimation(1.0, 1.42, duration) { RepeatBehavior = RepeatBehavior.Forever, EasingFunction = easing };
        var scaleY = new DoubleAnimation(1.0, 1.42, duration) { RepeatBehavior = RepeatBehavior.Forever, EasingFunction = easing };

        var opacity = new DoubleAnimationUsingKeyFrames { Duration = duration, RepeatBehavior = RepeatBehavior.Forever };
        opacity.KeyFrames.Add(new LinearDoubleKeyFrame(0.72, KeyTime.FromPercent(0.0)));
        opacity.KeyFrames.Add(new LinearDoubleKeyFrame(0.10, KeyTime.FromPercent(0.70)));
        opacity.KeyFrames.Add(new LinearDoubleKeyFrame(0.0, KeyTime.FromPercent(1.0)));

        scale.BeginAnimation(ScaleTransform.ScaleXProperty, scaleX);
        scale.BeginAnimation(ScaleTransform.ScaleYProperty, scaleY);
        ring.BeginAnimation(OpacityProperty, opacity);
    }

    private void StopPulseRings()
    {
        _pulseDelayTimer.Stop();
        StopPulseRing(PulseRing1, PulseScale1);
        StopPulseRing(PulseRing2, PulseScale2);
    }

    private static void StopPulseRing(Ellipse ring, ScaleTransform scale)
    {
        scale.BeginAnimation(ScaleTransform.ScaleXProperty, null);
        scale.BeginAnimation(ScaleTransform.ScaleYProperty, null);
        scale.ScaleX = 1.0;
        scale.ScaleY = 1.0;
        ring.BeginAnimation(OpacityProperty, null);
        ring.Opacity = 0.0;
    }

    // ---------------------------------------------------------------------
    // Mode selector
    // ---------------------------------------------------------------------

    private static string ModeDisplayName(string mode)
    {
        switch (mode)
        {
            case "split":
                return "SNI Split";
            case "ech":
                return "ECH";
            default:
                return "DoH";
        }
    }

    private void UpdateModeUi()
    {
        ModeCurrentText.Text = ModeDisplayName(_config.Mode);

        ModeOptionDoh.Background = _config.Mode == "doh" ? MintSelectedBrush : Brushes.Transparent;
        ModeOptionSplit.Background = _config.Mode == "split" ? MintSelectedBrush : Brushes.Transparent;
        ModeOptionEch.Background = _config.Mode == "ech" ? MintSelectedBrush : Brushes.Transparent;

        CheckDoh.Visibility = _config.Mode == "doh" ? Visibility.Visible : Visibility.Collapsed;
        CheckSplit.Visibility = _config.Mode == "split" ? Visibility.Visible : Visibility.Collapsed;
        CheckEch.Visibility = _config.Mode == "ech" ? Visibility.Visible : Visibility.Collapsed;
    }

    private void ModeButton_Click(object sender, RoutedEventArgs e)
    {
        if (ModePopup.IsOpen)
        {
            ModePopup.IsOpen = false;
            return;
        }

        ModePopup.PlacementTarget = ModeButton;

        double popupWidth = ModePopupBorder.Width + ModePopupBorder.Margin.Left + ModePopupBorder.Margin.Right;
        ModePopup.HorizontalOffset = -((popupWidth - ModeButton.ActualWidth) / 2.0);

        bool openUp = false;
        try
        {
            Point bottom = ModeButton.TransformToAncestor(this).Transform(
                new Point(ModeButton.ActualWidth / 2.0, ModeButton.ActualHeight));
            openUp = (ActualHeight - bottom.Y) < 250;
        }
        catch
        {
            openUp = false;
        }

        ModePopup.Placement = openUp ? PlacementMode.Top : PlacementMode.Bottom;
        ModePopup.VerticalOffset = openUp ? -10 : 10;

        ModePopup.IsOpen = true;
        ModeChevronRotate.Angle = 180;
    }

    private void ModePopup_Closed(object sender, EventArgs e)
    {
        ModeChevronRotate.Angle = 0;
    }

    private async void ModeOption_Click(object sender, RoutedEventArgs e)
    {
        if (sender is not Button button || button.Tag is not string mode)
        {
            return;
        }

        ModePopup.IsOpen = false;
        if (mode == _config.Mode)
        {
            return;
        }

        _config.Mode = mode;
        ConfigService.Save(_config);
        UpdateModeUi();

        if (_state == ConnectionState.Connected)
        {
            await ApplyConfigLiveAsync();
        }
        else
        {
            SetState(_state);
        }
    }

    // ---------------------------------------------------------------------
    // Menu drawer
    // ---------------------------------------------------------------------

    private void NavHomeButton_Click(object sender, RoutedEventArgs e)
    {
        CloseMenu();
    }

    private void NavMenuButton_Click(object sender, RoutedEventArgs e)
    {
        if (_menuOpen)
        {
            CloseMenu();
        }
        else
        {
            OpenMenu();
        }
    }

    private void MenuCloseButton_Click(object sender, RoutedEventArgs e)
    {
        CloseMenu();
    }

    private void MenuScrim_MouseLeftButtonDown(object sender, MouseButtonEventArgs e)
    {
        e.Handled = true;
        CloseMenu();
    }

    private void OpenMenu()
    {
        if (_menuOpen)
        {
            return;
        }

        _menuOpen = true;
        ModePopup.IsOpen = false;

        _loadingFields = true;
        DohUrlBox.Text = _config.DoHUrl;
        SplitSizeBox.Text = _config.SplitSize.ToString();
        PortBox.Text = _config.ProxyPort.ToString();
        SystemProxyToggle.IsChecked = _config.SystemProxyEnabled;
        StartMinimizedToggle.IsChecked = _config.StartMinimized;
        _loadingFields = false;
        SaveStatusText.Text = string.Empty;
        SaveStatusText.Foreground = MakeBrush(0xFF0F8A41);

        MenuPanel.Width = Math.Min(440, Math.Max(300, ActualWidth * 0.94));
        MenuScrim.Visibility = Visibility.Visible;
        MenuPanel.Visibility = Visibility.Visible;
        MainContentGrid.Effect = new BlurEffect
        {
            Radius = 14,
            KernelType = KernelType.Gaussian,
            RenderingBias = RenderingBias.Performance,
        };

        MenuTranslate.X = 60;
        MenuTranslate.BeginAnimation(
            TranslateTransform.XProperty,
            new DoubleAnimation(0.0, TimeSpan.FromMilliseconds(320))
            {
                EasingFunction = new CubicEase { EasingMode = EasingMode.EaseOut },
            });
        MenuPanel.BeginAnimation(OpacityProperty, new DoubleAnimation(0.0, 1.0, TimeSpan.FromMilliseconds(220)));
        MenuScrim.BeginAnimation(OpacityProperty, new DoubleAnimation(0.0, 1.0, TimeSpan.FromMilliseconds(260)));

        WindowButtons.Visibility = Visibility.Collapsed;
        SetNavActive(activeHome: false);
    }

    private void CloseMenu()
    {
        if (!_menuOpen)
        {
            return;
        }

        _menuOpen = false;
        MainContentGrid.Effect = null;
        MenuScrim.Visibility = Visibility.Collapsed;
        MenuPanel.Visibility = Visibility.Collapsed;
        MenuScrim.BeginAnimation(OpacityProperty, null);
        MenuPanel.BeginAnimation(OpacityProperty, null);
        MenuTranslate.BeginAnimation(TranslateTransform.XProperty, null);

        if (WelcomeLayer.Visibility != Visibility.Visible)
        {
            WindowButtons.Visibility = Visibility.Visible;
        }

        SetNavActive(activeHome: true);
    }

    private void SetNavActive(bool activeHome)
    {
        if (activeHome)
        {
            NavHomeButton.Background = NavActiveBrush;
            NavHomeButton.BorderBrush = NavBorderBrush;
            NavMenuButton.Background = Brushes.Transparent;
            NavMenuButton.BorderBrush = Brushes.Transparent;
        }
        else
        {
            NavMenuButton.Background = NavActiveBrush;
            NavMenuButton.BorderBrush = NavBorderBrush;
            NavHomeButton.Background = Brushes.Transparent;
            NavHomeButton.BorderBrush = Brushes.Transparent;
        }
    }

    // ---------------------------------------------------------------------
    // Settings
    // ---------------------------------------------------------------------

    private void SettingField_Changed(object sender, TextChangedEventArgs e)
    {
        if (_loadingFields || SaveStatusText == null)
        {
            return;
        }

        SaveStatusText.Text = string.Empty;
    }

    private void SplitMinus_Click(object sender, RoutedEventArgs e)
    {
        NudgeSplitSize(-1);
    }

    private void SplitPlus_Click(object sender, RoutedEventArgs e)
    {
        NudgeSplitSize(1);
    }

    private void NudgeSplitSize(int delta)
    {
        int current;
        if (!int.TryParse(SplitSizeBox.Text.Trim(), out current))
        {
            current = _config.SplitSize;
        }

        int next = Math.Clamp(current + delta, AppConfig.MinSplitSize, AppConfig.MaxSplitSize);
        SplitSizeBox.Text = next.ToString();
    }

    private void SetSaveStatus(string message, bool isError)
    {
        SaveStatusText.Text = message;
        SaveStatusText.Foreground = isError ? MakeBrush(0xFFC33A3A) : MakeBrush(0xFF0F8A41);
    }

    private async void SaveSettings_Click(object sender, RoutedEventArgs e)
    {
        string doh = DohUrlBox.Text.Trim();
        if (!ConfigService.IsValidDoHUrl(doh))
        {
            SetSaveStatus("Enter a valid DoH URL that starts with https:// or http://.", isError: true);
            return;
        }

        if (!int.TryParse(SplitSizeBox.Text.Trim(), out int split)
            || split < AppConfig.MinSplitSize
            || split > AppConfig.MaxSplitSize)
        {
            SetSaveStatus(
                "SNI split size must be a whole number between " + AppConfig.MinSplitSize + " and " + AppConfig.MaxSplitSize + ".",
                isError: true);
            return;
        }

        if (!int.TryParse(PortBox.Text.Trim(), out int port) || port < 1 || port > 65535)
        {
            SetSaveStatus("Port must be a whole number between 1 and 65535.", isError: true);
            return;
        }

        bool systemProxyOn = SystemProxyToggle.IsChecked == true;
        bool startMinimized = StartMinimizedToggle.IsChecked == true;

        bool changed = doh != _config.DoHUrl
            || split != _config.SplitSize
            || port != _config.ProxyPort
            || systemProxyOn != _config.SystemProxyEnabled
            || startMinimized != _config.StartMinimized;

        _config.DoHUrl = doh;
        _config.SplitSize = split;
        _config.ProxyPort = port;
        _config.SystemProxyEnabled = systemProxyOn;
        _config.StartMinimized = startMinimized;
        ConfigService.Save(_config);

        SetSaveStatus("Saved.", isError: false);
        SetState(_state);

        if (_state == ConnectionState.Connected && changed)
        {
            await ApplyConfigLiveAsync();
            SetSaveStatus("Saved and applied.", isError: false);
        }
    }

    // ---------------------------------------------------------------------
    // Updates and links
    // ---------------------------------------------------------------------

    private async void CheckUpdateButton_Click(object sender, RoutedEventArgs e)
    {
        if (_updateBusy)
        {
            return;
        }

        _updateBusy = true;
        CheckUpdateButton.IsEnabled = false;
        UpdateStatusText.Text = UpdateService.StatusLabel(new UpdateResult(UpdateStatus.Checking, null, null, null));
        try
        {
            UpdateResult result = await UpdateService.CheckAsync();
            UpdateStatusText.Text = UpdateService.StatusLabel(result);

            if (result.Status == UpdateStatus.Available && result.Latest != null)
            {
                string message = "A new version of NetMode is available (" + result.Latest + ").\n"
                    + "You are currently running " + UpdateService.CurrentVersion + ".\n\n"
                    + "Open the download page now?";
                MessageBoxResult answer = MessageBox.Show(
                    this,
                    message,
                    "NetMode Update Available",
                    MessageBoxButton.YesNo,
                    MessageBoxImage.Information);
                if (answer == MessageBoxResult.Yes
                    && !string.IsNullOrEmpty(result.ReleaseUrl)
                    && UpdateService.IsAllowedUrl(result.ReleaseUrl))
                {
                    UpdateService.OpenInBrowser(result.ReleaseUrl!);
                }
            }
            else if (result.Status == UpdateStatus.Error)
            {
                ShowToast(UpdateService.StatusLabel(result));
            }
        }
        finally
        {
            _updateBusy = false;
            CheckUpdateButton.IsEnabled = true;
        }
    }

    private void OpenReleasesButton_Click(object sender, RoutedEventArgs e)
    {
        UpdateService.OpenInBrowser(UpdateService.ReleasesUrl);
    }

    private void OpenRepoButton_Click(object sender, RoutedEventArgs e)
    {
        UpdateService.OpenInBrowser(UpdateService.RepoUrl);
    }

    // ---------------------------------------------------------------------
    // Toast
    // ---------------------------------------------------------------------

    private void ShowToast(string message)
    {
        if (string.IsNullOrWhiteSpace(message))
        {
            return;
        }

        ToastText.Text = message;
        ToastBorder.BeginAnimation(OpacityProperty, new DoubleAnimation(1.0, TimeSpan.FromMilliseconds(180)));
        _toastTimer.Stop();
        _toastTimer.Interval = TimeSpan.FromSeconds(Math.Clamp(2.6 + message.Length * 0.05, 3.0, 8.0));
        _toastTimer.Start();
    }

    // ---------------------------------------------------------------------
    // Static brush / effect factories
    // ---------------------------------------------------------------------

    private static Color Argb(uint value)
    {
        return Color.FromArgb(
            (byte)(value >> 24),
            (byte)(value >> 16),
            (byte)(value >> 8),
            (byte)value);
    }

    private static SolidColorBrush MakeBrush(uint argb)
    {
        var brush = new SolidColorBrush(Argb(argb));
        brush.Freeze();
        return brush;
    }

    private static RadialGradientBrush MakeRadial((uint argb, double offset)[] stops, double cx, double cy)
    {
        var brush = new RadialGradientBrush
        {
            Center = new Point(cx, cy),
            GradientOrigin = new Point(cx, cy),
            RadiusX = 0.5,
            RadiusY = 0.5,
        };
        foreach ((uint argb, double offset) in stops)
        {
            brush.GradientStops.Add(new GradientStop(Argb(argb), offset));
        }

        brush.Freeze();
        return brush;
    }

    private static LinearGradientBrush CreateLineGradient()
    {
        var brush = new LinearGradientBrush
        {
            MappingMode = BrushMappingMode.Absolute,
            StartPoint = new Point(0, 235),
            EndPoint = new Point(560, 235),
        };
        brush.GradientStops.Add(new GradientStop(Argb(0xFFFFFFFF), 0.0));
        brush.GradientStops.Add(new GradientStop(Argb(0xFFDBFFE8), 0.2));
        brush.GradientStops.Add(new GradientStop(Argb(0xFF5CF98A), 0.5));
        brush.GradientStops.Add(new GradientStop(Argb(0xFFDBFFE8), 0.8));
        brush.GradientStops.Add(new GradientStop(Argb(0xFFFFFFFF), 1.0));
        brush.Freeze();
        return brush;
    }

    private static Effect CreateMarkShadow(bool connected)
    {
        DropShadowEffect effect = connected
            ? new DropShadowEffect
            {
                Color = Argb(0xFF3DF56D),
                BlurRadius = 14,
                ShadowDepth = 0,
                Opacity = 0.65,
            }
            : new DropShadowEffect
            {
                Color = Argb(0xFF102A7C),
                BlurRadius = 5,
                ShadowDepth = 2,
                Direction = 270,
                Opacity = 0.16,
            };
        effect.Freeze();
        return effect;
    }

    private static Effect CreateLineShadow()
    {
        var effect = new DropShadowEffect
        {
            Color = Argb(0xFF102A7C),
            BlurRadius = 3,
            ShadowDepth = 1,
            Direction = 270,
            Opacity = 0.2,
        };
        effect.Freeze();
        return effect;
    }

    private static Effect CreateLineGlow()
    {
        var effect = new DropShadowEffect
        {
            Color = Argb(0xFF3DF56D),
            BlurRadius = 6,
            ShadowDepth = 0,
            Opacity = 0.6,
        };
        effect.Freeze();
        return effect;
    }
}
