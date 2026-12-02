package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func testStaticFS() fstest.MapFS {
	return fstest.MapFS{
		"index.html": {Data: []byte("<html>client</html>")},
		"host.html":  {Data: []byte("<html>host</html>")},
	}
}

func TestGenerateQRSVG(t *testing.T) {
	svg, err := GenerateQRSVG("http://192.168.1.100:8080")
	if err != nil {
		t.Fatalf("GenerateQRSVG failed: %v", err)
	}
	if !strings.HasPrefix(svg, "<svg ") || !strings.HasSuffix(svg, "</svg>") {
		t.Fatalf("invalid SVG output")
	}
}

func TestUploadListDownloadAndPin(t *testing.T) {
	dir := t.TempDir()
	srv, err := New(Config{
		Port:     8080,
		BaseDir:  dir,
		Pin:      "1234",
		StaticFS: testStaticFS(),
	})
	if err != nil {
		t.Fatalf("New server failed: %v", err)
	}
	h := srv.Handler()

	// 1. Ping should succeed without PIN
	req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("ping failed: status=%d", rec.Code)
	}

	// 2. Files list without PIN should return 401
	req = httptest.NewRequest(http.MethodGet, "/api/files", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without PIN, got %d", rec.Code)
	}

	// 3. Raw upload (Apple Shortcut style) with PIN
	req = httptest.NewRequest(http.MethodPost, "/api/upload", strings.NewReader("ola droptche!"))
	req.Header.Set("X-DropTche-Pin", "1234")
	req.Header.Set("X-Filename", "teste_atalho.txt")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("raw upload failed: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 4. Multipart upload with PIN
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "foto.jpg")
	_, _ = fw.Write([]byte("fake-jpeg-bytes"))
	_ = mw.Close()

	req = httptest.NewRequest(http.MethodPost, "/api/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-DropTche-Pin", "1234")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("multipart upload failed: status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 5. Verify files on disk and via /api/files
	if _, err := os.Stat(filepath.Join(dir, "Recebidos", "teste_atalho.txt")); err != nil {
		t.Fatalf("expected teste_atalho.txt on disk: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/files", nil)
	req.Header.Set("X-DropTche-Pin", "1234")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list files failed: status=%d", rec.Code)
	}
	var listRes struct {
		Received []FileEntry `json:"received"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&listRes); err != nil {
		t.Fatalf("decode files: %v", err)
	}
	if len(listRes.Received) != 2 {
		t.Fatalf("expected 2 received files, got %d", len(listRes.Received))
	}

	// 6. Download file
	req = httptest.NewRequest(http.MethodGet, "/api/download?type=received&name=teste_atalho.txt&pin=1234", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("download failed: status=%d", rec.Code)
	}
	if rec.Body.String() != "ola droptche!" {
		t.Fatalf("unexpected downloaded content: %q", rec.Body.String())
	}
}

func TestShortcutExtensionDetection(t *testing.T) {
	dir := t.TempDir()
	srv, err := New(Config{
		Port:     8080,
		BaseDir:  dir,
		StaticFS: testStaticFS(),
	})
	if err != nil {
		t.Fatalf("New server failed: %v", err)
	}
	h := srv.Handler()

	cases := []struct {
		name     string
		header   []byte
		mimeType string
		wantFile string
	}{
		{
			name:     "IMG_0001",
			header:   []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10},
			mimeType: "image/jpeg",
			wantFile: "IMG_0001.jpg",
		},
		{
			name:     "Screenshot",
			header:   []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"),
			mimeType: "application/octet-stream",
			wantFile: "Screenshot.png",
		},
		{
			name:     "Foto_HEIC",
			header:   []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00"),
			mimeType: "application/octet-stream",
			wantFile: "Foto_HEIC.heic",
		},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/upload", bytes.NewReader(tc.header))
		req.Header.Set("X-Filename", tc.name)
		req.Header.Set("Content-Type", tc.mimeType)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("upload %s failed: status=%d body=%s", tc.name, rec.Code, rec.Body.String())
		}
		savedPath := filepath.Join(dir, "Recebidos", tc.wantFile)
		got, err := os.ReadFile(savedPath)
		if err != nil {
			t.Fatalf("expected file %s on disk: %v", tc.wantFile, err)
		}
		if !bytes.Equal(got, tc.header) {
			t.Fatalf("content mismatch for %s", tc.wantFile)
		}
	}
}

func TestNotesAndZipDownload(t *testing.T) {
	dir := t.TempDir()
	srv, err := New(Config{
		Port:     8080,
		BaseDir:  dir,
		StaticFS: testStaticFS(),
	})
	if err != nil {
		t.Fatalf("New server failed: %v", err)
	}
	h := srv.Handler()

	// 1. Post note
	req := httptest.NewRequest(http.MethodPost, "/api/notes", strings.NewReader(`{"text":"https://exemplo.com","sender":"iPhone"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("post note failed: %d", rec.Code)
	}

	// 2. List notes
	req = httptest.NewRequest(http.MethodGet, "/api/notes", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var notesRes struct {
		Notes []NoteEntry `json:"notes"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&notesRes); err != nil || len(notesRes.Notes) != 1 {
		t.Fatalf("expected 1 note, got %v err=%v", notesRes.Notes, err)
	}

	// 3. Upload two files and download all as ZIP
	for _, name := range []string{"a.txt", "b.txt"} {
		req = httptest.NewRequest(http.MethodPost, "/api/upload", strings.NewReader("conteudo-"+name))
		req.Header.Set("X-Filename", name)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("upload %s failed: %d", name, rec.Code)
		}
	}

	req = httptest.NewRequest(http.MethodGet, "/api/download-all?type=received", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("zip download failed: %d", rec.Code)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatalf("invalid zip: %v", err)
	}
	if len(zr.File) != 2 {
		t.Fatalf("expected 2 files in zip, got %d", len(zr.File))
	}
}

func TestApprovalFlow(t *testing.T) {
	dir := t.TempDir()
	srv, err := New(Config{
		Port:            8080,
		BaseDir:         dir,
		RequireApproval: true,
		StaticFS:        testStaticFS(),
	})
	if err != nil {
		t.Fatalf("New server failed: %v", err)
	}
	h := srv.Handler()

	// Test Accept
	done := make(chan int, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/api/upload", strings.NewReader("aprovado"))
		req.Header.Set("X-Filename", "ok.txt")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		done <- rec.Code
	}()

	var pendingID string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		req := httptest.NewRequest(http.MethodGet, "/api/pending", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var res struct {
			Pending []PendingItem `json:"pending"`
		}
		_ = json.NewDecoder(rec.Body).Decode(&res)
		if len(res.Pending) > 0 {
			pendingID = res.Pending[0].ID
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pendingID == "" {
		t.Fatalf("pending item did not appear")
	}

	req := httptest.NewRequest(http.MethodPost, "/api/pending/decide?id="+pendingID+"&accept=true", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("decide failed: %d", rec.Code)
	}
	if code := <-done; code != http.StatusOK {
		t.Fatalf("expected 200 after accept, got %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "Recebidos", "ok.txt")); err != nil {
		t.Fatalf("expected ok.txt on disk: %v", err)
	}
}
