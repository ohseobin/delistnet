; NetMode - Inno Setup installer script
; ---------------------------------------------------------------------------
; Builds NetMode-Setup.exe, the official Windows release format for NetMode.
;
; What this script packages (v0.3):
;   * NetMode.exe       - native C# / .NET 8 WPF desktop app (self-contained
;                         single-file publish, no .NET runtime install needed)
;   * netmode-core.exe  - the Go proxy engine (DoH / SNI split / ECH), launched
;                         by NetMode.exe and stopped cleanly when it exits
;   * NetMode.ico       - application icon used by shortcuts and the window
;
; What this script provides:
;   * Default install path: {autopf}\NetMode (Program Files\NetMode)
;   * Start Menu shortcut and an optional Desktop shortcut
;   * A proper uninstaller entry ("Apps & features" / Control Panel)
;   * Per-user install option via PrivilegesRequiredOverridesAllowed=dialog
;
; Uninstall note: close NetMode from the tray (Exit) before uninstalling so
; NetMode.exe / netmode-core.exe are not in use and the Windows system proxy
; is restored to its original value. The uninstaller removes the app files in
; {app}; user settings in %AppData%\NetMode are left alone on purpose.
;
; Build (Inno Setup 6 required, https://jrsoftware.org/isinfo.php):
;   iscc installer\NetMode.iss /DAppVersion=0.3.1
; Output: installer\dist\NetMode-Setup.exe
;
; CI: the windows-wpf-installer job in .github/workflows/build.yml publishes
; NetMode.exe into windows-wpf\publish, builds core\dist\netmode-core.exe and
; runs the command above on windows-latest.
; ---------------------------------------------------------------------------

#ifndef AppVersion
  #define AppVersion "0.3.1"
#endif

#define AppName "DelistNet"
#define AppPublisher "ohseobin"
#define AppExeName "NetMode.exe"
#define CoreExeName "netmode-core.exe"
#define AppURL "https://github.com/ohseobin/delistnet"
#define AppIdValue "{{8E6F2C6D-4C25-4B8E-9A5B-2F1D6B7A9C10}"

[Setup]
; AppId must stay constant across releases so upgrades replace the old version
; cleanly instead of installing side by side.
AppId={#AppIdValue}
AppName={#AppName}
AppVersion={#AppVersion}
AppVerName={#AppName} {#AppVersion}
AppPublisher={#AppPublisher}
AppPublisherURL={#AppURL}
AppSupportURL={#AppURL}/issues
AppUpdatesURL={#AppURL}/releases
DefaultDirName={autopf}\{#AppName}
DefaultGroupName={#AppName}
DisableProgramGroupPage=yes
; Administrators install for all users by default; regular users can choose a
; per-user install from the dialog.
PrivilegesRequired=admin
PrivilegesRequiredOverridesAllowed=dialog
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir=dist
OutputBaseFilename=DelistNet-Setup
SetupIconFile=assets\NetMode.ico
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
UninstallDisplayName={#AppName}
UninstallDisplayIcon={app}\{#AppExeName}

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
; Native WPF desktop app, published self-contained as a single NetMode.exe by
; the windows-wpf-installer CI job (`dotnet publish ... -o windows-wpf\publish`).
Source: "..\windows-wpf\publish\NetMode.exe"; DestDir: "{app}"; DestName: "{#AppExeName}"; Flags: ignoreversion

; Go proxy engine (GUI subsystem, built with -H=windowsgui): NetMode.exe starts
; it from the same folder and stops it on Disconnect / Exit.
Source: "..\core\dist\netmode-core.exe"; DestDir: "{app}"; DestName: "{#CoreExeName}"; Flags: ignoreversion

; Application icon (also embedded in NetMode.exe via ApplicationIcon).
Source: "assets\NetMode.ico"; DestDir: "{app}"; DestName: "NetMode.ico"; Flags: ignoreversion

[Icons]
; Start Menu shortcut
Name: "{group}\{#AppName}"; Filename: "{app}\{#AppExeName}"
Name: "{group}\Uninstall {#AppName}"; Filename: "{uninstallexe}"
; Optional Desktop shortcut (unchecked by default; see [Tasks])
Name: "{autodesktop}\{#AppName}"; Filename: "{app}\{#AppExeName}"; Tasks: desktopicon

[Run]
; Offer to launch NetMode after installation finishes.
Filename: "{app}\{#AppExeName}"; Description: "{cm:LaunchProgram,{#AppName}}"; Flags: nowait postinstall skipifsilent
