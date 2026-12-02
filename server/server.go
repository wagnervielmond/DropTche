package server

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const Version = "0.1.0-mvp"

// Config configures the DropTche HTTP server.
type Config struct {
	Port            int
	BaseDir         string
	Pin             string
	RequireApproval bool
	StaticFS        fs.FS
	OnFileReceived  func(FileEntry)
}

// FileEntry describes a received or shared file.
type FileEntry struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
	Type    string    `json:"type"` // "received" or "shared"
}

// Server handles local network file transfers.
type Server struct {
	cfg         Config
	receivedDir string
	sharedDir   string
	mux         *http.ServeMux

	mu              sync.Mutex
	clients         map[chan string]struct{}
	notes           []NoteEntry
	pending         map[string]*PendingItem
	pin             string
	requireApproval bool
}

// New creates and initializes a DropTche Server.
func New(cfg Config) (*Server, error) {
	receivedDir := filepath.Join(cfg.BaseDir, "Recebidos")
	sharedDir := filepath.Join(cfg.BaseDir, "Compartilhados")

	if err := os.MkdirAll(receivedDir, 0o755); err != nil {
		return nil, fmt.Errorf("create received dir: %w", err)
	}
	if err := os.MkdirAll(sharedDir, 0o755); err != nil {
		return nil, fmt.Errorf("create shared dir: %w", err)
	}

	s := &Server{
		cfg:             cfg,
		receivedDir:     receivedDir,
		sharedDir:       sharedDir,
		mux:             http.NewServeMux(),
		clients:         make(map[chan string]struct{}),
		pending:         make(map[string]*PendingItem),
		requireApproval: cfg.RequireApproval,
	}
	s.loadOrInitConfig()
	s.routes()
	return s, nil
}

// Handler returns the HTTP handler for the server.
func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) routes() {
	fileServer := http.FileServer(http.FS(s.cfg.StaticFS))

	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			s.serveStaticFile(w, r, "index.html", "text/html; charset=utf-8")
			return
		}
		if r.URL.Path == "/host" || r.URL.Path == "/host/" {
			if !isLocalRequest(r) {
				http.Error(w, "Painel administrativo disponível apenas no computador local (localhost)", http.StatusForbidden)
				return
			}
			s.serveStaticFile(w, r, "host.html", "text/html; charset=utf-8")
			return
		}
		if r.URL.Path == "/atalho" || r.URL.Path == "/atalho/" {
			s.serveStaticFile(w, r, "atalho.html", "text/html; charset=utf-8")
			return
		}
		fileServer.ServeHTTP(w, r)
	})

	s.mux.HandleFunc("/api/ping", s.handlePing)
	s.mux.HandleFunc("/api/info", s.handleInfo)
	s.mux.HandleFunc("/api/qr.svg", s.handleQR)
	s.mux.HandleFunc("/api/upload", s.requirePin(s.handleUpload("received")))
	s.mux.HandleFunc("/api/share", s.requireLocal(s.handleUpload("shared")))
	s.mux.HandleFunc("/api/files", s.requirePin(s.handleListFiles))
	s.mux.HandleFunc("/api/download", s.requirePin(s.handleDownload))
	s.mux.HandleFunc("/api/download-all", s.requirePin(s.handleDownloadAll))
	s.mux.HandleFunc("/api/delete", s.requireLocal(s.handleDelete))
	s.mux.HandleFunc("/api/notes", s.requirePin(s.handleNotes))
	s.mux.HandleFunc("/api/settings", s.requireLocal(s.handleSettings))
	s.mux.HandleFunc("/api/pending", s.requireLocal(s.handlePending))
	s.mux.HandleFunc("/api/pending/decide", s.requireLocal(s.handlePendingDecide))
	s.mux.HandleFunc("/api/events", s.requirePin(s.handleSSE))
}

func (s *Server) serveStaticFile(w http.ResponseWriter, r *http.Request, name, contentType string) {
	data, err := fs.ReadFile(s.cfg.StaticFS, name)
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func isLocalRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	return ip != nil && ip.IsLoopback()
}

func (s *Server) currentPin() string {
	s.mu.Lock()
	p := s.pin
	s.mu.Unlock()
	return p
}

func (s *Server) requireLocal(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLocalRequest(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": "Acesso permitido apenas localmente",
			})
			return
		}
		next(w, r)
	}
}

func (s *Server) requirePin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		activePin := s.currentPin()
		if activePin == "" || isLocalRequest(r) {
			next(w, r)
			return
		}
		pin := r.Header.Get("X-DropTche-Pin")
		if pin == "" {
			pin = r.URL.Query().Get("pin")
		}
		if subtle.ConstantTimeCompare([]byte(pin), []byte(activePin)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{
				"error": "PIN inválido ou ausente",
			})
			return
		}
		next(w, r)
	}
}

func (s *Server) handlePing(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "ok",
		"app":         "DropTche",
		"version":     Version,
		"pinRequired": s.currentPin() != "",
	})
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	info := GetNetInfo(s.cfg.Port)
	activePin := s.currentPin()
	payload := map[string]any{
		"hostname":    info.Hostname,
		"mdnsUrl":     info.MDNSUrl,
		"urls":        info.URLs,
		"port":        info.Port,
		"pinRequired": activePin != "",
		"baseDir":     s.cfg.BaseDir,
		"version":     Version,
	}
	if isLocalRequest(r) {
		payload["pin"] = activePin
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleQR(w http.ResponseWriter, r *http.Request) {
	target := r.URL.Query().Get("url")
	if target == "" {
		info := GetNetInfo(s.cfg.Port)
		if len(info.URLs) > 0 {
			target = info.URLs[0]
		} else {
			target = info.MDNSUrl
		}
	}
	svg, err := GenerateQRSVG(target)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(svg))
}

func (s *Server) handleUpload(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		destDir := s.receivedDir
		if kind == "shared" {
			destDir = s.sharedDir
		}

		ct := r.Header.Get("Content-Type")
		mediaType, _, _ := mime.ParseMediaType(ct)

		var saved []FileEntry
		if strings.HasPrefix(mediaType, "multipart/") {
			mr, err := r.MultipartReader()
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Falha ao ler multipart: " + err.Error()})
				return
			}
			for {
				part, err := mr.NextPart()
				if err == io.EOF {
					break
				}
				if err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Erro no stream: " + err.Error()})
					return
				}
				filename := part.FileName()
				if filename == "" {
					_ = part.Close()
					continue
				}
				partCT, _, _ := mime.ParseMediaType(part.Header.Get("Content-Type"))
				entry, err := s.streamToFile(r.Context(), destDir, filename, partCT, part, kind)
				_ = part.Close()
				if err != nil {
					status := http.StatusInternalServerError
					if err == errTransferRejected {
						status = http.StatusForbidden
					}
					writeJSON(w, status, map[string]string{"error": "Erro ao salvar: " + err.Error()})
					return
				}
				saved = append(saved, entry)
			}
		} else {
			// Raw body upload (ideal for Apple Shortcuts)
			filename := r.Header.Get("X-Filename")
			if filename == "" {
				filename = r.URL.Query().Get("filename")
			}
			if decoded, err := url.QueryUnescape(filename); err == nil && decoded != "" {
				filename = decoded
			}
			if filename == "" {
				filename = "arquivo_" + time.Now().Format("20060102_150405")
			}
			entry, err := s.streamToFile(r.Context(), destDir, filename, mediaType, r.Body, kind)
			if err != nil {
				status := http.StatusInternalServerError
				if err == errTransferRejected {
					status = http.StatusForbidden
				}
				writeJSON(w, status, map[string]string{"error": "Erro ao salvar: " + err.Error()})
				return
			}
			saved = append(saved, entry)
		}

		if len(saved) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Nenhum arquivo enviado"})
			return
		}

		for _, f := range saved {
			fmt.Printf("[%s] %s (%s) -> %s\n", time.Now().Format("15:04:05"), strings.ToUpper(kind), formatBytes(f.Size), f.Name)
			if kind == "received" && s.cfg.OnFileReceived != nil {
				go s.cfg.OnFileReceived(f)
			}
		}
		s.broadcast("files_updated")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"count": len(saved),
			"files": saved,
		})
	}
}

func (s *Server) streamToFile(ctx context.Context, dir, rawName, mediaType string, src io.Reader, kind string) (FileEntry, error) {
	safeName := sanitizeFilename(rawName)
	if filepath.Ext(safeName) == "" {
		head := make([]byte, 512)
		n, _ := io.ReadFull(src, head)
		head = head[:n]
		src = io.MultiReader(bytes.NewReader(head), src)
		if ext := detectExtension(head, mediaType); ext != "" {
			safeName += ext
		}
	}
	targetPath, finalName := uniquePath(dir, safeName)

	tmpPath := targetPath + ".droptche.part"
	f, err := os.Create(tmpPath)
	if err != nil {
		return FileEntry{}, err
	}

	// 1 MB buffer for fast LAN streaming with low memory footprint
	buf := make([]byte, 1024*1024)
	written, copyErr := io.CopyBuffer(f, src, buf)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return FileEntry{}, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return FileEntry{}, closeErr
	}

	if kind == "received" {
		if err := s.awaitApproval(ctx, finalName, written); err != nil {
			_ = os.Remove(tmpPath)
			return FileEntry{}, err
		}
		// Re-check uniquePath in case another file with the same name landed while waiting
		targetPath, finalName = uniquePath(dir, safeName)
	}

	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return FileEntry{}, err
	}

	return FileEntry{
		Name:    finalName,
		Size:    written,
		ModTime: time.Now(),
		Type:    kind,
	}, nil
}

func (s *Server) handleListFiles(w http.ResponseWriter, r *http.Request) {
	received := []FileEntry{}
	if isLocalRequest(r) {
		var err error
		received, err = listDirFiles(s.receivedDir, "received")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}
	shared, err := listDirFiles(s.sharedDir, "shared")
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"received": received,
		"shared":   shared,
	})
}

func listDirFiles(dir, kind string) ([]FileEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]FileEntry, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".droptche.part") || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, FileEntry{
			Name:    e.Name(),
			Size:    info.Size(),
			ModTime: info.ModTime(),
			Type:    kind,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ModTime.After(out[j].ModTime)
	})
	return out, nil
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("type")
	name := filepath.Base(r.URL.Query().Get("name"))
	if name == "" || name == "." || name == ".." {
		http.Error(w, "Invalid filename", http.StatusBadRequest)
		return
	}

	dir := s.sharedDir
	if kind == "received" {
		if !isLocalRequest(r) {
			http.Error(w, "Acesso permitido apenas localmente", http.StatusForbidden)
			return
		}
		dir = s.receivedDir
	}

	fullPath := filepath.Join(dir, name)
	f, err := os.Open(fullPath)
	if err != nil {
		http.Error(w, "File not found", http.StatusNotFound)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.Error(w, "File not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	http.ServeContent(w, r, name, info.ModTime(), f)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete && r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	kind := r.URL.Query().Get("type")
	name := filepath.Base(r.URL.Query().Get("name"))
	if name == "" || name == "." || name == ".." {
		http.Error(w, "Invalid filename", http.StatusBadRequest)
		return
	}
	dir := s.sharedDir
	if kind == "received" {
		if !isLocalRequest(r) {
			http.Error(w, "Acesso permitido apenas localmente", http.StatusForbidden)
			return
		}
		dir = s.receivedDir
	}
	if err := os.Remove(filepath.Join(dir, name)); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	s.broadcast("files_updated")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan string, 16)
	s.mu.Lock()
	s.clients[ch] = struct{}{}
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.clients, ch)
		s.mu.Unlock()
	}()

	_, _ = fmt.Fprintf(w, "event: connected\ndata: ok\n\n")
	flusher.Flush()

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			_, _ = fmt.Fprintf(w, "event: %s\ndata: now\n\n", msg)
			flusher.Flush()
		case <-ticker.C:
			_, _ = fmt.Fprintf(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) broadcast(event string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.clients {
		select {
		case ch <- event:
		default:
		}
	}
}

func sanitizeFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(name)
	invalid := `<>:"/\|?*`
	var sb strings.Builder
	for _, r := range name {
		if r < 32 || strings.ContainsRune(invalid, r) {
			sb.WriteRune('_')
		} else {
			sb.WriteRune(r)
		}
	}
	res := strings.TrimSpace(sb.String())
	if res == "" || res == "." || res == ".." {
		return "arquivo_" + time.Now().Format("150405")
	}
	return res
}

func uniquePath(dir, name string) (string, string) {
	full := filepath.Join(dir, name)
	if _, err := os.Stat(full); os.IsNotExist(err) {
		return full, name
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 10000; i++ {
		cand := fmt.Sprintf("%s (%d)%s", base, i, ext)
		p := filepath.Join(dir, cand)
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return p, cand
		}
	}
	cand := fmt.Sprintf("%s_%d%s", base, time.Now().UnixNano(), ext)
	return filepath.Join(dir, cand), cand
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func detectExtension(head []byte, mediaType string) string {
	// 1. Magic-byte detection for common media and document formats
	if len(head) >= 3 && head[0] == 0xFF && head[1] == 0xD8 && head[2] == 0xFF {
		return ".jpg"
	}
	if len(head) >= 8 && string(head[:8]) == "\x89PNG\r\n\x1a\n" {
		return ".png"
	}
	if len(head) >= 6 && (string(head[:6]) == "GIF87a" || string(head[:6]) == "GIF89a") {
		return ".gif"
	}
	if len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
		return ".webp"
	}
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		brand := string(head[8:12])
		switch brand {
		case "heic", "heix", "hevc", "hevx", "mif1", "msf1":
			return ".heic"
		case "qt  ":
			return ".mov"
		case "mp41", "mp42", "isom", "iso2", "avc1", "M4V ", "M4A ":
			if brand == "M4A " {
				return ".m4a"
			}
			return ".mp4"
		}
	}
	if len(head) >= 4 && string(head[:4]) == "%PDF" {
		return ".pdf"
	}
	if len(head) >= 4 && string(head[:4]) == "PK\x03\x04" {
		return ".zip"
	}

	// 2. Curated MIME map (avoids Windows registry returning odd extensions like .jpe/.jfif/.iss)
	mimeMap := map[string]string{
		"image/jpeg":               ".jpg",
		"image/jpg":                ".jpg",
		"image/png":                ".png",
		"image/gif":                ".gif",
		"image/webp":               ".webp",
		"image/heic":               ".heic",
		"image/heif":               ".heif",
		"video/quicktime":          ".mov",
		"video/mp4":                ".mp4",
		"audio/mp4":                ".m4a",
		"audio/mpeg":               ".mp3",
		"application/pdf":          ".pdf",
		"application/zip":          ".zip",
		"text/plain":               ".txt",
		"application/json":         ".json",
	}
	if ext, ok := mimeMap[strings.ToLower(mediaType)]; ok {
		return ext
	}

	// 3. Standard net/http content sniffing as last resort
	if len(head) > 0 {
		sniffed := http.DetectContentType(head)
		if idx := strings.Index(sniffed, ";"); idx != -1 {
			sniffed = strings.TrimSpace(sniffed[:idx])
		}
		if ext, ok := mimeMap[sniffed]; ok {
			return ext
		}
	}
	return ""
}

func formatBytes(b int64) string {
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
