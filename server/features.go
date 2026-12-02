package server

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var errTransferRejected = errors.New("transferência recusada pelo receptor")

// NoteEntry represents a quick text/link snippet shared across local devices.
type NoteEntry struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	Sender    string    `json:"sender"`
	CreatedAt time.Time `json:"createdAt"`
}

// PendingItem represents an incoming file waiting for Accept/Reject approval.
type PendingItem struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
	decision  chan bool
}

func randomID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s *Server) handleNotes(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.Lock()
		out := make([]NoteEntry, len(s.notes))
		copy(out, s.notes)
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"notes": out})

	case http.MethodPost:
		var text, sender string
		ct := r.Header.Get("Content-Type")
		if strings.Contains(ct, "application/json") {
			var body struct {
				Text   string `json:"text"`
				Sender string `json:"sender"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
				return
			}
			text = body.Text
			sender = body.Sender
		} else {
			b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Erro ao ler texto"})
				return
			}
			text = string(b)
			sender = r.Header.Get("X-Sender")
		}

		text = strings.TrimSpace(text)
		if text == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Texto vazio"})
			return
		}
		if sender == "" {
			sender = "Dispositivo"
		}

		entry := NoteEntry{
			ID:        randomID(),
			Text:      text,
			Sender:    sender,
			CreatedAt: time.Now(),
		}

		s.mu.Lock()
		s.notes = append([]NoteEntry{entry}, s.notes...)
		if len(s.notes) > 50 {
			s.notes = s.notes[:50]
		}
		s.mu.Unlock()

		s.broadcast("notes_updated")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "note": entry})

	case http.MethodDelete:
		id := r.URL.Query().Get("id")
		s.mu.Lock()
		filtered := s.notes[:0]
		for _, n := range s.notes {
			if n.ID != id {
				filtered = append(filtered, n)
			}
		}
		s.notes = filtered
		s.mu.Unlock()

		s.broadcast("notes_updated")
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleDownloadAll(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("type")
	dir := s.sharedDir
	zipName := "droptche-compartilhados.zip"
	if kind == "received" {
		dir = s.receivedDir
		zipName = "droptche-recebidos.zip"
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": zipName}))

	zw := zip.NewWriter(w)
	defer zw.Close()

	buf := make([]byte, 256*1024)
	for _, e := range entries {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".droptche.part") || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			continue
		}
		hdr.Name = e.Name()
		hdr.Method = zip.Store // Fast, zero CPU overhead on LAN

		fw, err := zw.CreateHeader(hdr)
		if err != nil {
			return
		}
		f, err := os.Open(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		_, copyErr := io.CopyBuffer(fw, f, buf)
		_ = f.Close()
		if copyErr != nil {
			return
		}
	}
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.Lock()
		reqApp := s.requireApproval
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"requireApproval": reqApp})
	case http.MethodPost:
		var body struct {
			RequireApproval bool `json:"requireApproval"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
			return
		}
		s.mu.Lock()
		s.requireApproval = body.RequireApproval
		s.mu.Unlock()
		s.broadcast("settings_updated")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "requireApproval": body.RequireApproval})
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handlePending(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	list := make([]PendingItem, 0, len(s.pending))
	for _, p := range s.pending {
		list = append(list, PendingItem{
			ID:        p.ID,
			Name:      p.Name,
			Size:      p.Size,
			CreatedAt: p.CreatedAt,
		})
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"pending": list})
}

func (s *Server) handlePendingDecide(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := r.URL.Query().Get("id")
	accept := r.URL.Query().Get("accept") == "true"

	s.mu.Lock()
	item, ok := s.pending[id]
	if ok {
		delete(s.pending, id)
	}
	s.mu.Unlock()

	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Solicitação não encontrada ou expirada"})
		return
	}

	select {
	case item.decision <- accept:
	default:
	}
	s.broadcast("pending_updated")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) awaitApproval(ctx context.Context, name string, size int64) error {
	s.mu.Lock()
	need := s.requireApproval
	s.mu.Unlock()
	if !need {
		return nil
	}

	id := randomID()
	ch := make(chan bool, 1)
	s.mu.Lock()
	s.pending[id] = &PendingItem{
		ID:        id,
		Name:      name,
		Size:      size,
		CreatedAt: time.Now(),
		decision:  ch,
	}
	s.mu.Unlock()

	s.broadcast("pending_updated")

	defer func() {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		s.broadcast("pending_updated")
	}()

	timer := time.NewTimer(2 * time.Minute)
	defer timer.Stop()

	select {
	case accepted := <-ch:
		if !accepted {
			return errTransferRejected
		}
		return nil
	case <-timer.C:
		return errTransferRejected
	case <-ctx.Done():
		return ctx.Err()
	}
}
