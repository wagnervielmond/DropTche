package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"droptche/server"
	"droptche/web"
)

func main() {
	defaultDir := defaultBaseDir()

	port := flag.Int("port", 8080, "Porta HTTP local")
	dir := flag.String("dir", defaultDir, "Pasta base para salvar e compartilhar arquivos")
	pin := flag.String("pin", "", "PIN opcional para proteger uploads e downloads")
	confirm := flag.Bool("confirm", false, "Exigir aprovação (Aceitar/Recusar) antes de salvar arquivos recebidos")
	noOpen := flag.Bool("no-open", false, "Não abrir o painel no navegador automaticamente")
	noTray := flag.Bool("no-tray", false, "Executar sem ícone na bandeja do sistema (Windows)")
	asService := flag.Bool("service", false, "Executar como Serviço do Windows (SCM)")
	installAuto := flag.Bool("install-autostart", false, "Registrar inicialização automática com o Windows e sair")
	uninstallAuto := flag.Bool("uninstall-autostart", false, "Remover inicialização automática com o Windows e sair")
	flag.Parse()

	if *installAuto {
		if err := setAutostart(true); err != nil {
			log.Fatalf("Erro ao ativar autostart: %v", err)
		}
		return
	}
	if *uninstallAuto {
		if err := setAutostart(false); err != nil {
			log.Fatalf("Erro ao remover autostart: %v", err)
		}
		return
	}

	if err := os.MkdirAll(*dir, 0o755); err == nil && runtime.GOOS == "windows" {
		if lf, err := os.OpenFile(filepath.Join(*dir, "droptche.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			log.SetOutput(lf)
		}
	}

	srv, err := server.New(server.Config{
		Port:            *port,
		BaseDir:         *dir,
		Pin:             *pin,
		RequireApproval: *confirm,
		StaticFS:        web.StaticFS(),
		OnFileReceived: func(f server.FileEntry) {
			notifyTray("DropTche — Arquivo recebido", fmt.Sprintf("%s (%s)", f.Name, humanBytes(f.Size)))
		},
	})
	if err != nil {
		log.Fatalf("Erro ao inicializar DropTche: %v", err)
	}

	addr := fmt.Sprintf("0.0.0.0:%d", *port)
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 30 * time.Second,
	}

	hostURL := fmt.Sprintf("http://localhost:%d/host", *port)
	if *pin != "" {
		hostURL += "?pin=" + *pin
	}
	receivedDir := filepath.Join(*dir, "Recebidos")

	shutdownFn := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
	}

	if *asService && runtime.GOOS == "windows" {
		handled, err := runAsWindowsService(func() error {
			if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				return err
			}
			return nil
		}, shutdownFn)
		if handled {
			if err != nil {
				log.Fatalf("Erro no serviço Windows: %v", err)
			}
			return
		}
	}

	info := server.GetNetInfo(*port)
	fmt.Println("==========================================")
	fmt.Printf("  DropTche v%s (100%% Local)\n", server.Version)
	fmt.Println("==========================================")
	fmt.Printf("  Pasta: %s\n", *dir)
	if *pin != "" {
		fmt.Printf("  PIN ativo: %s\n", *pin)
	}
	fmt.Println("  Endereços para abrir no iPhone / Mac:")
	for _, u := range info.URLs {
		fmt.Printf("    -> %s\n", u)
	}
	fmt.Printf("    -> %s (mDNS)\n", info.MDNSUrl)
	fmt.Println("------------------------------------------")
	fmt.Printf("  Painel local: %s\n", hostURL)
	fmt.Println("==========================================")

	if !*noOpen {
		go func() {
			time.Sleep(400 * time.Millisecond)
			openBrowser(hostURL)
		}()
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	if runtime.GOOS == "windows" && !*noTray {
		go func() {
			if err := <-errCh; err != nil {
				log.Printf("Erro no servidor HTTP: %v", err)
			}
		}()
		runTray(hostURL, receivedDir, shutdownFn)
		return
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errCh:
		log.Fatalf("Erro no servidor HTTP: %v", err)
	case <-sigCh:
		fmt.Println("\nEncerrando DropTche...")
		shutdownFn()
	}
}

func defaultBaseDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".", "DropTche-Files")
	}
	return filepath.Join(home, "Downloads", "DropTche")
}

func openBrowser(target string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", target)
	case "darwin":
		cmd = exec.Command("open", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	_ = cmd.Start()
}

func humanBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}
