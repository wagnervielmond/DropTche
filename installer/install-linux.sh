#!/usr/bin/env bash
set -euo pipefail

# Instalador leve do DropTche para Linux (serviço em segundo plano via systemd --user)
# Uso:
#   ./install-linux.sh            -> instala e inicia em segundo plano
#   ./install-linux.sh --uninstall -> remove o serviço e o binário

BIN_DIR="$HOME/.local/bin"
BIN_PATH="$BIN_DIR/droptche"
SYSTEMD_DIR="$HOME/.config/systemd/user"
SERVICE_FILE="$SYSTEMD_DIR/droptche.service"
DESKTOP_DIR="$HOME/.local/share/applications"
DESKTOP_FILE="$DESKTOP_DIR/droptche.desktop"

if [[ "${1:-}" == "--uninstall" ]]; then
  echo "Removendo serviço DropTche..."
  systemctl --user disable --now droptche.service 2>/dev/null || true
  rm -f "$SERVICE_FILE" "$DESKTOP_FILE" "$BIN_PATH"
  systemctl --user daemon-reload 2>/dev/null || true
  echo "DropTche removido."
  exit 0
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SRC_BIN=""
for cand in "$SCRIPT_DIR/droptche-linux-amd64" "$SCRIPT_DIR/../droptche-linux-amd64" "$PWD/droptche-linux-amd64"; do
  if [[ -f "$cand" ]]; then
    SRC_BIN="$cand"
    break
  fi
done

if [[ -z "$SRC_BIN" ]]; then
  echo "Erro: arquivo 'droptche-linux-amd64' não encontrado ao lado do script."
  echo "Baixe o droptche-linux-amd64 ou compile com: GOOS=linux GOARCH=amd64 go build -o droptche-linux-amd64 ."
  exit 1
fi

mkdir -p "$BIN_DIR" "$SYSTEMD_DIR" "$DESKTOP_DIR"
cp "$SRC_BIN" "$BIN_PATH"
chmod +x "$BIN_PATH"

cat > "$SERVICE_FILE" <<EOF
[Unit]
Description=DropTche - Servidor Local de Transferencia de Arquivos
After=network-online.target

[Service]
ExecStart=$BIN_PATH -no-open
Restart=on-failure
RestartSec=3

[Install]
WantedBy=default.target
EOF

cat > "$DESKTOP_FILE" <<EOF
[Desktop Entry]
Type=Application
Name=DropTche (Painel)
Comment=Abrir painel local do DropTche
Exec=xdg-open http://localhost:8080/host
Terminal=false
Categories=Network;Utility;
EOF

systemctl --user daemon-reload
systemctl --user enable --now droptche.service

echo ""
echo "DropTche instalado e rodando em segundo plano!"
echo "Painel local: http://localhost:8080/host"
echo "Logs:         journalctl --user -u droptche -f"
echo "Desinstalar:  $0 --uninstall"
