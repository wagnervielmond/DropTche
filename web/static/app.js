(function () {
  const urlParams = new URLSearchParams(window.location.search);
  if (urlParams.has("pin")) {
    localStorage.setItem("droptche_pin", urlParams.get("pin"));
  }

  function getPin() {
    return localStorage.getItem("droptche_pin") || "";
  }

  function withPin(path) {
    const pin = getPin();
    if (!pin) return path;
    const sep = path.includes("?") ? "&" : "?";
    return `${path}${sep}pin=${encodeURIComponent(pin)}`;
  }

  function formatBytes(bytes) {
    if (bytes === 0) return "0 B";
    const k = 1024;
    const sizes = ["B", "KB", "MB", "GB", "TB"];
    const i = Math.floor(Math.log(bytes) / Math.log(k));
    return `${(bytes / Math.pow(k, i)).toFixed(i === 0 ? 0 : 1)} ${sizes[i]}`;
  }

  function formatDate(iso) {
    try {
      return new Date(iso).toLocaleString("pt-BR", {
        day: "2-digit",
        month: "2-digit",
        hour: "2-digit",
        minute: "2-digit",
      });
    } catch {
      return "";
    }
  }

  async function apiFetch(path, opts = {}) {
    const headers = Object.assign({}, opts.headers || {});
    const pin = getPin();
    if (pin) headers["X-DropTche-Pin"] = pin;
    const res = await fetch(path, Object.assign({}, opts, { headers }));
    if (res.status === 401) {
      showPinPrompt();
      throw new Error("PIN inválido ou necessário");
    }
    return res;
  }

  function showPinPrompt() {
    const box = document.getElementById("pin-card");
    if (box) box.classList.remove("hidden");
  }

  function hidePinPrompt() {
    const box = document.getElementById("pin-card");
    if (box) box.classList.add("hidden");
  }

  window.DropTche = {
    init(mode) {
      const dropzone = document.getElementById("dropzone");
      const fileInput = document.getElementById("file-input");
      const progressList = document.getElementById("progress-list");
      const pinForm = document.getElementById("pin-form");

      if (pinForm) {
        pinForm.addEventListener("submit", (e) => {
          e.preventDefault();
          const val = document.getElementById("pin-input").value.trim();
          localStorage.setItem("droptche_pin", val);
          hidePinPrompt();
          loadFiles();
          connectSSE();
        });
      }

      if (dropzone && fileInput) {
        dropzone.addEventListener("click", () => fileInput.click());
        fileInput.addEventListener("change", () => {
          if (fileInput.files.length > 0) {
            uploadFiles(fileInput.files, mode === "host" ? "/api/share" : "/api/upload");
            fileInput.value = "";
          }
        });

        ["dragenter", "dragover"].forEach((ev) => {
          dropzone.addEventListener(ev, (e) => {
            e.preventDefault();
            dropzone.classList.add("dragover");
          });
        });

        ["dragleave", "drop"].forEach((ev) => {
          dropzone.addEventListener(ev, (e) => {
            e.preventDefault();
            dropzone.classList.remove("dragover");
          });
        });

        dropzone.addEventListener("drop", (e) => {
          if (e.dataTransfer && e.dataTransfer.files.length > 0) {
            uploadFiles(e.dataTransfer.files, mode === "host" ? "/api/share" : "/api/upload");
          }
        });
      }

      function uploadFiles(files, endpoint) {
        Array.from(files).forEach((file) => uploadSingle(file, endpoint));
      }

      function uploadSingle(file, endpoint) {
        const item = document.createElement("div");
        item.className = "progress-item";
        item.innerHTML = `
          <div class="progress-top">
            <span class="progress-name"></span>
            <span class="progress-pct">0%</span>
          </div>
          <div class="bar-track"><div class="bar-fill"></div></div>
        `;
        item.querySelector(".progress-name").textContent = `${file.name} (${formatBytes(file.size)})`;
        const pctEl = item.querySelector(".progress-pct");
        const fillEl = item.querySelector(".bar-fill");
        progressList.prepend(item);

        const xhr = new XMLHttpRequest();
        const startTime = Date.now();
        xhr.open("POST", endpoint, true);
        const pin = getPin();
        if (pin) xhr.setRequestHeader("X-DropTche-Pin", pin);

        xhr.upload.onprogress = (e) => {
          if (!e.lengthComputable) return;
          const pct = Math.round((e.loaded / e.total) * 100);
          const elapsed = Math.max((Date.now() - startTime) / 1000, 0.1);
          const speed = formatBytes(e.loaded / elapsed) + "/s";
          pctEl.textContent = `${pct}% • ${speed}`;
          fillEl.style.width = `${pct}%`;
        };

        xhr.onload = () => {
          if (xhr.status >= 200 && xhr.status < 300) {
            pctEl.textContent = "Concluído ✓";
            fillEl.style.width = "100%";
            setTimeout(() => item.remove(), 3500);
            loadFiles();
          } else if (xhr.status === 401) {
            pctEl.textContent = "PIN necessário";
            showPinPrompt();
          } else {
            pctEl.textContent = `Erro (${xhr.status})`;
            fillEl.style.background = "var(--danger)";
          }
        };

        xhr.onerror = () => {
          pctEl.textContent = "Falha de rede";
          fillEl.style.background = "var(--danger)";
        };

        const fd = new FormData();
        fd.append("file", file, file.name);
        xhr.send(fd);
      }

      async function loadInfo() {
        try {
          const res = await fetch("/api/info");
          const info = await res.json();
          const hostEl = document.getElementById("host-name");
          if (hostEl) hostEl.textContent = info.hostname;

          if (mode === "host") {
            const urlList = document.getElementById("url-list");
            const qrImg = document.getElementById("qr-img");
            const primary = (info.urls && info.urls[0]) || info.mdnsUrl;
            const activePin = info.pin || "";
            const qrTarget = activePin
              ? `${primary}?pin=${encodeURIComponent(activePin)}`
              : primary;

            const pinBadge = document.getElementById("pin-status-badge");
            const pinManageInput = document.getElementById("pin-manage-input");
            if (pinBadge) {
              if (activePin) {
                pinBadge.textContent = `🔒 PIN ativo: ${activePin}`;
                pinBadge.classList.remove("offline");
              } else {
                pinBadge.textContent = "🔓 Sem PIN (rede aberta)";
                pinBadge.classList.add("offline");
              }
            }
            if (pinManageInput && activePin) {
              pinManageInput.value = activePin;
            }

            if (qrImg) {
              qrImg.src = `/api/qr.svg?url=${encodeURIComponent(qrTarget)}`;
            }
            if (urlList) {
              urlList.innerHTML = "";
              const all = [...(info.urls || []), info.mdnsUrl].filter(Boolean);
              all.forEach((u) => {
                const pill = document.createElement("div");
                pill.className = "url-pill";
                const span = document.createElement("span");
                span.textContent = u;
                const btn = document.createElement("button");
                btn.className = "btn";
                btn.textContent = "Copiar";
                btn.onclick = () => {
                  navigator.clipboard?.writeText(u);
                  btn.textContent = "Copiado!";
                  setTimeout(() => (btn.textContent = "Copiar"), 1500);
                };
                pill.append(span, btn);
                urlList.appendChild(pill);
              });
            }
            const dirEl = document.getElementById("base-dir");
            if (dirEl) dirEl.textContent = info.baseDir;
          }
        } catch (err) {
          console.error(err);
        }
      }

      async function loadFiles() {
        try {
          const res = await apiFetch("/api/files");
          const data = await res.json();
          const shared = data.shared || [];
          const received = data.received || [];
          renderList("shared-list", shared, "shared", mode === "host");
          renderList("received-list", received, "received", mode === "host");

          const zipShared = document.getElementById("zip-shared-btn");
          if (zipShared) {
            zipShared.classList.toggle("hidden", shared.length < 1);
            zipShared.href = withPin("/api/download-all?type=shared");
          }
          const zipReceived = document.getElementById("zip-received-btn");
          if (zipReceived) {
            zipReceived.classList.toggle("hidden", received.length < 1);
            zipReceived.href = withPin("/api/download-all?type=received");
          }
        } catch (err) {
          console.error(err);
        }
      }

      async function loadNotes() {
        const container = document.getElementById("notes-list");
        if (!container) return;
        try {
          const res = await apiFetch("/api/notes");
          const data = await res.json();
          const notes = data.notes || [];
          if (notes.length === 0) {
            container.innerHTML = `<div class="empty">Nenhum texto enviado ainda.</div>`;
            return;
          }
          container.innerHTML = "";
          notes.forEach((n) => {
            const row = document.createElement("div");
            row.className = "file-row";

            const meta = document.createElement("div");
            meta.className = "file-meta";
            const textEl = document.createElement("div");
            textEl.className = "note-text";
            textEl.textContent = n.text;
            const infoEl = document.createElement("div");
            infoEl.className = "file-info";
            infoEl.textContent = `${n.sender} • ${formatDate(n.createdAt)}`;
            meta.append(textEl, infoEl);

            const actions = document.createElement("div");
            actions.className = "file-actions";

            const copyBtn = document.createElement("button");
            copyBtn.className = "btn btn-primary";
            copyBtn.textContent = "Copiar";
            copyBtn.onclick = () => {
              navigator.clipboard?.writeText(n.text);
              copyBtn.textContent = "Copiado!";
              setTimeout(() => (copyBtn.textContent = "Copiar"), 1500);
            };
            actions.appendChild(copyBtn);

            if (/^https?:\/\/\S+$/i.test(n.text.trim())) {
              const openBtn = document.createElement("a");
              openBtn.className = "btn";
              openBtn.textContent = "Abrir";
              openBtn.href = n.text.trim();
              openBtn.target = "_blank";
              openBtn.rel = "noopener";
              actions.appendChild(openBtn);
            }

            const delBtn = document.createElement("button");
            delBtn.className = "btn btn-danger";
            delBtn.textContent = "Remover";
            delBtn.onclick = async () => {
              await apiFetch(`/api/notes?id=${encodeURIComponent(n.id)}`, { method: "DELETE" });
              loadNotes();
            };
            actions.appendChild(delBtn);

            row.append(meta, actions);
            container.appendChild(row);
          });
        } catch (err) {
          console.error(err);
        }
      }

      const noteForm = document.getElementById("note-form");
      const noteInput = document.getElementById("note-input");
      if (noteForm && noteInput) {
        const submitNote = async () => {
          const text = noteInput.value.trim();
          if (!text) return;
          await apiFetch("/api/notes", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              text,
              sender: mode === "host" ? "Windows/Host" : "iPhone/Mac",
            }),
          });
          noteInput.value = "";
          loadNotes();
        };
        noteForm.addEventListener("submit", (e) => {
          e.preventDefault();
          submitNote();
        });
        noteInput.addEventListener("keydown", (e) => {
          if ((e.ctrlKey || e.metaKey) && e.key === "Enter") {
            e.preventDefault();
            submitNote();
          }
        });
      }

      const approvalToggle = document.getElementById("approval-toggle");
      async function loadSettings() {
        if (!approvalToggle) return;
        try {
          const res = await apiFetch("/api/settings");
          const data = await res.json();
          approvalToggle.checked = !!data.requireApproval;
        } catch (err) {
          console.error(err);
        }
      }
      if (approvalToggle) {
        approvalToggle.addEventListener("change", async () => {
          await apiFetch("/api/settings", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ requireApproval: approvalToggle.checked }),
          });
        });
      }

      const pinManageForm = document.getElementById("pin-manage-form");
      const pinManageInput = document.getElementById("pin-manage-input");
      const genPinBtn = document.getElementById("gen-pin-btn");
      const disablePinBtn = document.getElementById("disable-pin-btn");

      async function updateHostPin(payload) {
        await apiFetch("/api/settings", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
        loadInfo();
      }

      if (pinManageForm && pinManageInput) {
        pinManageForm.addEventListener("submit", async (e) => {
          e.preventDefault();
          await updateHostPin({ pin: pinManageInput.value.trim() });
        });
      }
      if (genPinBtn) {
        genPinBtn.addEventListener("click", () => updateHostPin({ generatePin: true }));
      }
      if (disablePinBtn) {
        disablePinBtn.addEventListener("click", () => {
          if (pinManageInput) pinManageInput.value = "";
          updateHostPin({ pin: "" });
        });
      }

      async function loadPending() {
        const card = document.getElementById("pending-card");
        const list = document.getElementById("pending-list");
        if (!card || !list) return;
        try {
          const res = await apiFetch("/api/pending");
          const data = await res.json();
          const pending = data.pending || [];
          card.classList.toggle("hidden", pending.length === 0);
          list.innerHTML = "";
          pending.forEach((p) => {
            const row = document.createElement("div");
            row.className = "file-row";
            const meta = document.createElement("div");
            meta.className = "file-meta";
            const nameEl = document.createElement("div");
            nameEl.className = "file-name";
            nameEl.textContent = p.name;
            const infoEl = document.createElement("div");
            infoEl.className = "file-info";
            infoEl.textContent = `${formatBytes(p.size)} • Aguardando decisão`;
            meta.append(nameEl, infoEl);

            const actions = document.createElement("div");
            actions.className = "file-actions";

            const acceptBtn = document.createElement("button");
            acceptBtn.className = "btn btn-primary";
            acceptBtn.textContent = "✓ Aceitar";
            acceptBtn.onclick = async () => {
              await apiFetch(`/api/pending/decide?id=${encodeURIComponent(p.id)}&accept=true`, {
                method: "POST",
              });
              loadPending();
              loadFiles();
            };

            const rejectBtn = document.createElement("button");
            rejectBtn.className = "btn btn-danger";
            rejectBtn.textContent = "✕ Recusar";
            rejectBtn.onclick = async () => {
              await apiFetch(`/api/pending/decide?id=${encodeURIComponent(p.id)}&accept=false`, {
                method: "POST",
              });
              loadPending();
            };

            actions.append(acceptBtn, rejectBtn);
            row.append(meta, actions);
            list.appendChild(row);
          });
        } catch (err) {
          console.error(err);
        }
      }

      function renderList(elId, files, type, canDelete) {
        const container = document.getElementById(elId);
        if (!container) return;
        if (!files || files.length === 0) {
          container.innerHTML = `<div class="empty">Nenhum arquivo ainda.</div>`;
          return;
        }
        container.innerHTML = "";
        files.forEach((f) => {
          const row = document.createElement("div");
          row.className = "file-row";

          const meta = document.createElement("div");
          meta.className = "file-meta";
          const nameEl = document.createElement("div");
          nameEl.className = "file-name";
          nameEl.textContent = f.name;
          const infoEl = document.createElement("div");
          infoEl.className = "file-info";
          infoEl.textContent = `${formatBytes(f.size)} • ${formatDate(f.modTime)}`;
          meta.append(nameEl, infoEl);

          const actions = document.createElement("div");
          actions.className = "file-actions";

          const dl = document.createElement("a");
          dl.className = "btn btn-primary";
          dl.textContent = "Baixar";
          dl.href = withPin(`/api/download?type=${type}&name=${encodeURIComponent(f.name)}`);
          actions.appendChild(dl);

          if (canDelete) {
            const del = document.createElement("button");
            del.className = "btn btn-danger";
            del.textContent = "Remover";
            del.onclick = async () => {
              await apiFetch(`/api/delete?type=${type}&name=${encodeURIComponent(f.name)}`, {
                method: "DELETE",
              });
              loadFiles();
            };
            actions.appendChild(del);
          }

          row.append(meta, actions);
          container.appendChild(row);
        });
      }

      let sse = null;
      function connectSSE() {
        if (sse) sse.close();
        const badge = document.getElementById("status-badge");
        sse = new EventSource(withPin("/api/events"));
        sse.addEventListener("connected", () => {
          if (badge) {
            badge.textContent = "● Conectado na rede local";
            badge.classList.remove("offline");
          }
        });
        sse.addEventListener("files_updated", () => {
          loadFiles();
        });
        sse.addEventListener("notes_updated", () => {
          loadNotes();
        });
        sse.addEventListener("pending_updated", () => {
          loadPending();
        });
        sse.addEventListener("settings_updated", () => {
          loadSettings();
        });
        sse.onerror = () => {
          if (badge) {
            badge.textContent = "● Reconectando...";
            badge.classList.add("offline");
          }
        };
      }

      loadInfo();
      loadFiles();
      loadNotes();
      loadSettings();
      loadPending();
      connectSSE();
    },
  };
})();
