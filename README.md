# DropTche

Transferência de arquivos **100% local**, sem limites de tamanho e gratuita entre **Mac / iPhone** e **Windows / Android**, sem precisar instalar aplicativos no Mac ou iPhone.

## Como testar no Windows agora
1. Copie o arquivo `droptche.exe` para o Windows.
2. Dê um duplo clique no `droptche.exe`.
   - Se o **Firewall do Windows** perguntar na primeira execução, marque **Redes Privadas** e clique em **Permitir acesso**.
3. O painel (`http://localhost:8080/host`) abrirá automaticamente com um **QR Code**.
4. No **iPhone** ou **Mac** (no mesmo Wi-Fi), aponte a câmera para o QR Code ou abra o endereço exibido (ex: `http://192.168.x.x:8080`).
5. Os arquivos recebidos ficam em `Downloads\DropTche\Recebidos`.

### Opções de linha de comando (opcional)
```bat
droptche.exe -port 8080 -pin 1234 -dir C:\MeusArquivos
```

---

## Como deixar igual ao AirDrop no iPhone/Mac (Atalho nativo)
Para enviar fotos/arquivos direto do menu **Compartilhar** do iPhone ou das **Ações Rápidas** do Mac sem abrir o navegador:

### Instalação rápida (1 toque via iCloud)
1. Abra o link no iPhone ou Mac: https://www.icloud.com/shortcuts/94600ff6b59244b999517dc3d7df14b5
2. Na tela de configuração do atalho, cole a URL `/api/upload` já com o PIN exibida no painel do seu PC (ex: `http://192.168.x.x:8080/api/upload?pin=1234`).
3. Pronto! Agora qualquer foto, PDF, vídeo ou arquivo aparece com a opção **DropTche** no menu **Compartilhar**.

### Ou crie manualmente (passo a passo)

1. Abra o app nativo **Atalhos (Shortcuts)** no iPhone ou Mac e crie um novo atalho chamado **DropTche**.
2. Nas configurações do atalho (`i`), ative **Mostrar na Folha de Compartilhamento** (aceitando *Qualquer* tipo).
3. Adicione as ações:
   - **Repetir com cada item** em `Entrada de Atalho`
   - **Obter Conteúdo de URL**:
     - **URL:** `http://192.168.1.50:8080/api/upload?pin=1234` (copie a URL com o PIN direto da tela `/atalho` do seu PC)
     - **Método:** `POST`
     - **Cabeçalhos:** `X-Filename` = `Item de Repetição (Nome)` *(e `X-DropTche-Pin` se usar `-pin`)*
     - **Corpo da Solicitação:** `Arquivo` -> `Item de Repetição`
   - **Fim da Repetição**
   - **Mostrar Notificação:** `"Enviado para o DropTche!"`

Pronto! Agora qualquer foto, vídeo ou arquivo pode ser enviado com 2 toques pelo menu Compartilhar.
