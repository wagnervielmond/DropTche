; Script de Instalação do DropTche para Windows (Inno Setup 6)
; Compile no Windows com o Inno Setup Compiler (https://jrsoftware.org/isinfo.php)

#define MyAppName "DropTche"
#define MyAppVersion "0.2.0"
#define MyAppPublisher "DropTche"
#define MyAppExeName "droptche.exe"

[Setup]
AppId={{8B4A7E2D-3F6C-4C1A-9D5B-2A8E1F0C4D91}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppPublisher={#MyAppPublisher}
DefaultDirName={autopf}\{#MyAppName}
DefaultGroupName={#MyAppName}
AllowNoIcons=yes
OutputDir=output
OutputBaseFilename=DropTche-Setup-{#MyAppVersion}
SetupIconFile=..\assets\droptche.ico
UninstallDisplayIcon={app}\droptche.ico
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
PrivilegesRequired=admin
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
CloseApplications=yes

[Languages]
Name: "portuguese"; MessagesFile: "compiler:Languages\BrazilianPortuguese.isl"
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked
Name: "autostart"; Description: "Iniciar automaticamente na bandeja (System Tray) com o Windows"; GroupDescription: "Execução em segundo plano:"
Name: "firewall"; Description: "Liberar porta 8080 no Firewall do Windows (Redes Privadas)"; GroupDescription: "Rede local:"
Name: "service"; Description: "Instalar como Serviço do Windows (roda mesmo sem usuário logado, sem ícone na bandeja)"; GroupDescription: "Execução em segundo plano:"; Flags: unchecked

[Files]
Source: "..\droptche.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\assets\droptche.ico"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\README.md"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; IconFilename: "{app}\droptche.ico"
Name: "{group}\Painel Web ({#MyAppName})"; Filename: "http://localhost:8080/host"; IconFilename: "{app}\droptche.ico"
Name: "{group}\{cm:UninstallProgram,{#MyAppName}}"; Filename: "{uninstallexe}"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; IconFilename: "{app}\droptche.ico"; Tasks: desktopicon

[Registry]
; Atalho de inicialização automática na bandeja (modo usuário)
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "DropTche"; ValueData: """{app}\{#MyAppExeName}"" -no-open"; Flags: uninsdeletevalue; Tasks: autostart and not service

[Run]
; Libera a porta 8080 no Firewall do Windows (todos os perfis de rede: Privada, Domínio e Pública)
Filename: "netsh"; Parameters: "advfirewall firewall add rule name=""DropTche (HTTP 8080)"" dir=in action=allow protocol=TCP localport=8080 profile=any"; Flags: runhidden waituntilterminated; Tasks: firewall

; Se o usuário escolheu rodar como Serviço do Windows (SCM) — salva em C:\Users\Public\Downloads\DropTche para acesso fácil
Filename: "sc.exe"; Parameters: "create DropTche binPath= ""\""{app}\{#MyAppExeName}\"" -service -no-open -no-tray -dir \""C:\Users\Public\Downloads\DropTche\"""" start= auto DisplayName= ""DropTche Local Transfer"""; Flags: runhidden waituntilterminated; Tasks: service
Filename: "sc.exe"; Parameters: "description DropTche ""Servidor local DropTche para transferência de arquivos entre Mac/iPhone e Windows."""; Flags: runhidden waituntilterminated; Tasks: service
Filename: "sc.exe"; Parameters: "start DropTche"; Flags: runhidden waituntilterminated; Tasks: service

; Inicia o DropTche na bandeja ao concluir a instalação (se não estiver em modo Serviço)
Filename: "{app}\{#MyAppExeName}"; Description: "{cm:LaunchProgram,{#StringChange(MyAppName, '&', '&&')}}"; Flags: nowait postinstall skipifsilent; Tasks: not service

[UninstallRun]
; Para o serviço e o processo da bandeja antes de remover arquivos
Filename: "sc.exe"; Parameters: "stop DropTche"; Flags: runhidden waituntilterminated; RunOnceId: "StopDropTcheSvc"
Filename: "sc.exe"; Parameters: "delete DropTche"; Flags: runhidden waituntilterminated; RunOnceId: "DelDropTcheSvc"
Filename: "taskkill.exe"; Parameters: "/F /IM {#MyAppExeName}"; Flags: runhidden waituntilterminated; RunOnceId: "KillDropTche"
Filename: "netsh"; Parameters: "advfirewall firewall delete rule name=""DropTche (HTTP 8080)"""; Flags: runhidden waituntilterminated; RunOnceId: "DelDropTcheFW"
