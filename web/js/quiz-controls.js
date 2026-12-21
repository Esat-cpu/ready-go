export function bindQuizControls(playerList, send, lobbyConnected) {
  const select = document.querySelector("#quiz-select");
  const placeholder = select.options[0];
  const cheatOutput = document.querySelector("#cheat-count");
  const cheatMinus = document.querySelector("#cheat-minus");
  const cheatPlus = document.querySelector("#cheat-plus");
  const maxCheats = 20; // must match maxCheats in room.go
  let cheats = 0;
  const button = document.querySelector("#start-button");
  const status = document.querySelector("#game-status");
  const qrImage = document.querySelector("#join-qr");
  const qrPlaceholder = document.querySelector("#qr-placeholder");
  const joinUrl = document.querySelector("#join-url");
  const networkField = document.querySelector("#network-field");
  const networkSelect = document.querySelector("#network-select");

  function setCheats(value) {
    cheats = Math.min(maxCheats, Math.max(0, value));
    cheatOutput.textContent = cheats;
    cheatMinus.disabled = cheats === 0;
    cheatPlus.disabled = cheats === maxCheats;
  }

  function canStart() {
    return select.selectedIndex > 0 && lobbyConnected() && playerList.players.size > 0;
  }

  function updateStartButton() {
    button.disabled = !canStart();
  }

  function showAddress(entry) {
    if (!entry || typeof entry.ip !== "string" || typeof entry.url !== "string") {
      joinUrl.textContent = "Yerel ağ adresi bulunamadı";
      qrImage.hidden = true;
      qrPlaceholder.textContent = "Aktif yerel ağ bağlantısı yok";
      qrPlaceholder.hidden = false;
      return;
    }

    joinUrl.textContent = entry.url;
    qrPlaceholder.textContent = "QR kodu yükleniyor…";
    qrPlaceholder.hidden = false;
    qrImage.hidden = true;
    qrImage.src = `/admin/qr?ip=${encodeURIComponent(entry.ip)}`;
  }

  qrImage.addEventListener("load", () => {
    qrPlaceholder.hidden = true;
    qrImage.hidden = false;
  });

  qrImage.addEventListener("error", () => {
    qrImage.hidden = true;
    qrPlaceholder.textContent = "QR kodu yüklenemedi";
    qrPlaceholder.hidden = false;
  });

  async function loadNetworkInfo() {
    try {
      const response = await fetch("/admin/network", { credentials: "same-origin" });
      if (!response.ok) throw new Error("Network info request failed");
      const info = await response.json();
      const candidates = Array.isArray(info?.candidates) ? info.candidates : [];

      if (candidates.length > 1 && !info?.configured) {
        networkSelect.replaceChildren();
        for (const candidate of candidates) {
          const label = `${candidate.interface} (${candidate.ip})`;
          const option = new Option(label, candidate.ip);
          if (info.selected && candidate.ip === info.selected.ip) {
            option.selected = true;
          }
          networkSelect.add(option);
        }
        networkField.hidden = false;
        networkSelect.addEventListener("change", () => {
          const chosen = candidates.find(c => c.ip === networkSelect.value);
          showAddress(chosen || null);
        });
      } else {
        networkField.hidden = true;
      }

      showAddress(info?.selected || null);
    } catch {
      joinUrl.textContent = "Ağ adresi alınamadı";
      qrImage.hidden = true;
      qrPlaceholder.textContent = "QR kodu yüklenemedi";
      qrPlaceholder.hidden = false;
    }
  }

  // Rebuilds the list and keeps the current choice, so it can run again when a quiz is added.
  async function loadQuizzes() {
    try {
      const response = await fetch("/admin/quizzes");
      if (!response.ok) throw new Error("Quiz catalog request failed");
      const quizzes = await response.json();
      const selected = select.value;
      select.replaceChildren(placeholder);
      for (const quiz of quizzes) {
        if (!Number.isSafeInteger(quiz?.id) || typeof quiz.title !== "string" || !quiz.title.trim()) continue;
        select.add(new Option(quiz.title, String(quiz.id)));
      }
      select.value = selected;
      if (select.selectedIndex === -1) select.selectedIndex = 0;
      select.disabled = select.options.length === 1;
      placeholder.textContent = select.disabled ? "Kayıtlı yarışma yok" : "Yarışma seç";
    } catch {
      placeholder.textContent = "Yarışmalar yüklenemedi";
    }
    updateStartButton();
  }

  select.addEventListener("change", updateStartButton);
  cheatMinus.addEventListener("click", () => setCheats(cheats - 1));
  cheatPlus.addEventListener("click", () => setCheats(cheats + 1));
  button.addEventListener("click", () => {
    if (!canStart()) return;
    if (send({ type: "start_game", quiz_id: Number(select.value), cheats })) {
      status.textContent = "Başlatma isteği gönderildi.";
    }
  });

  if ("BroadcastChannel" in window) {
    new BroadcastChannel("ready-go-quizzes").addEventListener("message", (event) => {
      if (event.data?.type === "quiz_added") loadQuizzes();
    });
  }

  setCheats(0);
  loadNetworkInfo();
  loadQuizzes();
  return updateStartButton;
}
