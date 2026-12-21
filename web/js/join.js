"use strict";

const form = document.querySelector("#join-form");
const nicknameInput = document.querySelector("#nickname");
const joinButton = document.querySelector("#join-button");
const errorMessage = document.querySelector("#join-error");
const statusMessage = document.querySelector("#join-status");
const nicknameCount = document.querySelector("#nickname-count");
const nicknameMax = nicknameInput.maxLength;

// Shows a quiet counter near the limit, so a blocked keystroke is not a surprise.
function updateNicknameCount() {
  const length = nicknameInput.value.length;
  nicknameCount.classList.toggle("visible", length >= nicknameMax - 5);
  nicknameCount.textContent = `${length}/${nicknameMax}`;
}

function flashNicknameCount() {
  nicknameCount.classList.remove("flash");
  void nicknameCount.offsetWidth; // restart the animation
  nicknameCount.classList.add("flash");
}

// Flashes the counter once when typed or pasted text does not fit.
nicknameInput.addEventListener("beforeinput", event => {
  if (!event.inputType.startsWith("insert") || event.isComposing) return;
  const selected = nicknameInput.selectionEnd - nicknameInput.selectionStart;
  const room = nicknameMax - (nicknameInput.value.length - selected);
  const text = event.data ?? event.dataTransfer?.getData("text/plain") ?? "";
  if (text.length > room) flashNicknameCount();
});

// Mobile keyboards that compose words can go past maxlength until the word
// ends. Cut the overflow at the caret right away, so the limit always holds.
function trimNickname() {
  const value = nicknameInput.value;
  const overflow = value.length - nicknameMax;
  if (overflow <= 0) return;
  const caret = nicknameInput.selectionEnd ?? value.length;
  let cut = Math.max(0, caret - overflow);
  // Do not leave half of a surrogate pair (such as an emoji) behind.
  if (cut > 0 && /[\uD800-\uDBFF]/.test(value[cut - 1])) cut--;
  nicknameInput.value = value.slice(0, cut) + value.slice(caret).slice(0, nicknameMax - cut);
  nicknameInput.setSelectionRange(cut, cut);
  flashNicknameCount();
}

function showError(message) {
  errorMessage.textContent = message;
  errorMessage.hidden = false;
}

nicknameInput.addEventListener("input", () => {
  nicknameInput.removeAttribute("aria-invalid");
  errorMessage.hidden = true;
  trimNickname();
  updateNicknameCount();
});
updateNicknameCount();

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (joinButton.disabled) return;

  errorMessage.hidden = true;
  const nickname = nicknameInput.value.trim();
  if (!nickname) {
    nicknameInput.setAttribute("aria-invalid", "true");
    showError("Lütfen boşluklardan oluşmayan bir takma ad yaz.");
    nicknameInput.focus();
    return;
  }

  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), 12000);
  let joined = false;
  joinButton.disabled = true;
  joinButton.textContent = "Katılınıyor…";
  form.setAttribute("aria-busy", "true");
  statusMessage.textContent = "Yarışmaya katılınıyor.";

  try {
    const response = await fetch("/join", {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json", "Accept": "application/json, text/plain" },
      body: JSON.stringify({ nickname }),
      signal: controller.signal,
    });

    if (!response.ok) {
      // Existing Go handlers return plain-text errors through http.Error.
      const serverMessage = (await response.text()).trim();
      showError(serverMessage || "Yarışmaya katılamadın. Lütfen tekrar dene.");
      statusMessage.textContent = "";
      return;
    }

    joined = true;
    statusMessage.textContent = "Katıldın. Bekleme odası açılıyor.";
    window.location.assign("/play");
  } catch (error) {
    showError(error.name === "AbortError"
      ? "Sunucu zamanında yanıt vermedi. Lütfen tekrar dene."
      : "Sunucuya ulaşılamadı. Ağ bağlantını kontrol edip tekrar dene.");
    statusMessage.textContent = "";
  } finally {
    clearTimeout(timeout);
    if (!joined) {
      joinButton.disabled = false;
      joinButton.textContent = "Yarışmaya katıl";
      form.removeAttribute("aria-busy");
    }
  }
});
