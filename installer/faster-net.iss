; Inno Setup script. Built by scripts/build.ps1 (needs dist/ filled first):
;   ISCC /DVersion=0.1.0 installer\faster-net.iss
#ifndef Version
  #define Version "3.0.0"
#endif

[Setup]
AppId={{1185D250-1698-4FD8-BBDD-761C6C3C0C1F}
AppName=FasterNet
AppVersion={#Version}
AppVerName=FasterNet v3.0
AppPublisher=Akshay Sharma
#ifdef RepoUrl
AppPublisherURL={#RepoUrl}
AppSupportURL={#RepoUrl}/issues
AppUpdatesURL={#RepoUrl}/releases
#endif
VersionInfoVersion={#Version}
DefaultDirName={autopf}\FasterNet
DefaultGroupName=FasterNet
DisableProgramGroupPage=yes
; The TUN adapter and routes need admin, and so does writing to Program Files.
PrivilegesRequired=admin
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0.17763
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
SourceDir=..
OutputDir=dist
OutputBaseFilename=FasterNet-Setup-v{#Version}
SetupIconFile=assets\faster-net.ico
UninstallDisplayIcon={app}\faster-net.ico
CloseApplications=no
; Uninstall removes %LOCALAPPDATA%\faster-net (status/log files) of the user who installed.
UsedUserAreasWarning=no

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "autostart"; Description: "Start faster-net when I sign in (no UAC prompt)"; GroupDescription: "Startup:"; Flags: unchecked
Name: "desktopicon"; Description: "Create a &desktop shortcut"; GroupDescription: "Shortcuts:"; Flags: unchecked

[Files]
Source: "dist\faster-net.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "dist\faster-net-tray.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "dist\wintun.dll"; DestDir: "{app}"; Flags: ignoreversion
Source: "dist\wintun-LICENSE.txt"; DestDir: "{app}"; Flags: ignoreversion
Source: "assets\faster-net.ico"; DestDir: "{app}"; Flags: ignoreversion
Source: "Run-FasterNet.bat"; DestDir: "{app}"; Flags: ignoreversion
Source: "Run-FasterNet-Cloudflare.bat"; DestDir: "{app}"; Flags: ignoreversion
Source: "FasterNet-App.bat"; DestDir: "{app}"; Flags: ignoreversion
Source: "Turbo-Download.bat"; DestDir: "{app}"; Flags: ignoreversion
Source: "Clipboard-Turbo-Downloader.bat"; DestDir: "{app}"; Flags: ignoreversion
Source: "scripts\watch-clipboard.ps1"; DestDir: "{app}\scripts"; Flags: ignoreversion
Source: "extensions\fasternet-turbo\*"; DestDir: "{app}\extensions\fasternet-turbo"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "NOTICE"; DestDir: "{app}"; Flags: ignoreversion
Source: "THIRD-PARTY-LICENSES.txt"; DestDir: "{app}"; Flags: ignoreversion
Source: "THIRD-PARTY-NOTICES.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "README.md"; DestDir: "{app}"; Flags: ignoreversion isreadme

[Icons]
Name: "{autoprograms}\FasterNet"; Filename: "{app}\faster-net-tray.exe"; Parameters: "app"; IconFilename: "{app}\faster-net.ico"; Comment: "Use Wi-Fi, Ethernet and phone internet at the same time"
Name: "{autodesktop}\FasterNet"; Filename: "{app}\faster-net-tray.exe"; Parameters: "app"; IconFilename: "{app}\faster-net.ico"; Tasks: desktopicon

[Run]
Filename: "{app}\faster-net.exe"; Parameters: "autostart on"; Flags: runhidden; Tasks: autostart; StatusMsg: "Enabling start at sign-in..."
; The installer is already elevated, so the app starts without a second UAC prompt.
Filename: "{app}\faster-net-tray.exe"; Parameters: "app"; Description: "Launch FasterNet v3.0 Desktop App"; Flags: nowait postinstall skipifsilent

[UninstallRun]
Filename: "{app}\faster-net.exe"; Parameters: "autostart off"; Flags: runhidden; RunOnceId: "AutostartOff"
Filename: "{app}\faster-net.exe"; Parameters: "cleanup"; Flags: runhidden; RunOnceId: "Cleanup"

[UninstallDelete]
Type: filesandordirs; Name: "{localappdata}\faster-net"

[Code]
// Turn faster-net off and make sure no copy is running before files are replaced or removed.
// Killing it is safe: the TUN adapter and its routes disappear with the process.
procedure StopFasterNet;
var
  rc: Integer;
begin
  if FileExists(ExpandConstant('{app}\faster-net.exe')) then
    Exec(ExpandConstant('{app}\faster-net.exe'), 'quit', '', SW_HIDE, ewWaitUntilTerminated, rc);
  Exec(ExpandConstant('{sys}\taskkill.exe'), '/F /IM faster-net-tray.exe', '', SW_HIDE, ewWaitUntilTerminated, rc);
  Exec(ExpandConstant('{sys}\taskkill.exe'), '/F /IM faster-net.exe', '', SW_HIDE, ewWaitUntilTerminated, rc);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  StopFasterNet;
  Result := '';
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usUninstall then
    StopFasterNet;
end;
