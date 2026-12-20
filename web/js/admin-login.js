"use strict";

const form = document.querySelector("#admin-login");
const codeInput = form.elements.namedItem("code");
const button = form.querySelector("button");
const errorMessage = document.querySelector("#login-error");

codeInput.addEventListener("input", () => {
  errorMessage.hidden = true;
  codeInput.removeAttribute("aria-invalid");
});

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (button.disabled) return;

  button.disabled = true;
  button.textContent = "Giriş yapılıyor…";
  errorMessage.hidden = true;

  try {
    const response = await fetch(form.action, {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ code: codeInput.value.trim() }),
    });

    if (response.status === 204) {
      codeInput.value = "";
      window.location.replace("/admin");
      return;
    }

    if (response.status === 401) {
      errorMessage.textContent = "Giriş kodu yanlış. Kodu kontrol edip tekrar dene.";
      codeInput.setAttribute("aria-invalid", "true");
      codeInput.select();
    } else if (response.status === 429) {
      errorMessage.textContent = "Çok fazla deneme yaptın, biraz bekle.";
    } else if (response.status === 400) {
      errorMessage.textContent = "Sunucu giriş isteğini okuyamadı. Sayfayı yenileyip tekrar dene.";
    } else {
      errorMessage.textContent = "Giriş yapılamadı. Lütfen tekrar dene.";
    }
  } catch {
    errorMessage.textContent = "Sunucuya ulaşılamadı. Bağlantını kontrol edip tekrar dene.";
  }

  errorMessage.hidden = false;
  button.textContent = "Giriş yap";
  button.disabled = false;
});
