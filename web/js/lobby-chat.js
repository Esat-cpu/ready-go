function formatCurrentTime() {
  const now = new Date();
  return [now.getHours(), now.getMinutes(), now.getSeconds()]
    .map(n => String(n).padStart(2, "0"))
    .join(":");
}

// Keep in sync with maxFeedItems in room.go.
const MAX_FEED_ITEMS = 50;

// Empty-state texts for the filtered tabs. "all" keeps the texts in the HTML.
const EMPTY_TEXTS = {
  chat: ["Henüz sohbet mesajı yok", "Lobi mesajları burada görünecek."],
  system: ["Henüz bildirim yok", "Oyuncu bağlantı bildirimleri burada görünecek."],
};

export class LobbyChat {
  constructor(isAdmin, currentPlayerId, send) {
    this.isAdmin = isAdmin;
    this.currentPlayerId = currentPlayerId;
    this.send = send;
    this.items = [];
    this.filter = "all";

    this.list = document.getElementById("lobby-feed-list");
    this.empty = document.getElementById("lobby-chat-empty");
    this.emptyTitle = this.empty?.querySelector("h3");
    this.emptyText = this.empty?.querySelector("p");
    this.defaultEmptyTexts = [this.emptyTitle?.textContent, this.emptyText?.textContent];
    this.filterButtons = document.querySelectorAll(".chat-filter-btn");
    this.form = document.getElementById("player-chat-form");
    this.input = document.getElementById("player-chat-input");
    this.sendButton = document.getElementById("player-chat-send");
    this.hint = document.getElementById("player-chat-hint");
    this.lastSent = "";
    this.hintTimer = 0;

    for (const button of this.filterButtons) {
      button.addEventListener("click", () => {
        this.filter = button.dataset.filter || "all";
        for (const btn of this.filterButtons) {
          btn.setAttribute("aria-pressed", String(btn === button));
        }
        this.updateEmptyTexts();
        this.render();
      });
    }

    this.form?.addEventListener("submit", event => {
      event.preventDefault();
      if (!this.input || this.input.disabled) return;
      const text = this.input.value.trim();
      if (!text) return;
      if (this.send({ type: "chat_message", text })) {
        this.lastSent = text;
        this.input.value = "";
        this.input.focus();
      }
    });

    this.input?.addEventListener("input", () => this.hideHint());

    this.render();
  }

  setEnabled(enabled) {
    if (!this.input || !this.sendButton) return;
    this.input.disabled = !enabled;
    this.sendButton.disabled = !enabled;
  }

  // The server dropped the last message because of the chat rate limit:
  // put it back into the input unless the player has started typing again.
  rejectLastMessage() {
    if (this.input && !this.input.value && this.lastSent) {
      this.input.value = this.lastSent;
    }
    this.lastSent = "";
    if (!this.hint) return;
    this.hint.textContent = "Çok hızlı mesaj gönderiyorsun, biraz bekle.";
    this.hint.hidden = false;
    clearTimeout(this.hintTimer);
    this.hintTimer = setTimeout(() => this.hideHint(), 3000);
  }

  hideHint() {
    if (!this.hint) return;
    clearTimeout(this.hintTimer);
    this.hint.hidden = true;
  }

  replaceHistory(items) {
    if (!Array.isArray(items)) return;
    this.items = items
      .filter(item => item && typeof item.text === "string" && item.text.trim())
      .slice(-MAX_FEED_ITEMS);
    this.render();
  }

  addSystemNotification(message) {
    if (!message || typeof message.text !== "string") return;
    const event = ["join", "leave", "game_ended"].includes(message.event) ? message.event : "join";
    this.appendItem({
      kind: "system",
      event,
      text: message.text,
      timestamp: typeof message.timestamp === "string" && message.timestamp ? message.timestamp : formatCurrentTime(),
    });
  }

  addChatMessage(message) {
    if (!message || typeof message.text !== "string" || !message.text.trim()) return;
    this.appendItem({
      kind: "chat",
      player_id: typeof message.player_id === "string" ? message.player_id : "",
      nickname: typeof message.nickname === "string" && message.nickname.trim() ? message.nickname.trim() : "Oyuncu",
      text: message.text,
      timestamp: typeof message.timestamp === "string" && message.timestamp ? message.timestamp : formatCurrentTime(),
    });
  }

  appendItem(item) {
    this.items.push(item);

    if (this.items.length > MAX_FEED_ITEMS) {
      const removed = this.items.shift();
      // The oldest item is the first rendered one if it passes the filter.
      if (this.matchesFilter(removed)) {
        this.list?.firstElementChild?.remove();
      }
    }

    if (!this.list || !this.matchesFilter(item)) return;
    this.list.append(this.createItemElement(item));
    this.updateVisibility();
  }

  matchesFilter(item) {
    return this.filter === "all" || item.kind === this.filter;
  }

  createItemElement(item) {
    const li = document.createElement("li");
    li.className = "feed-item";

    const time = document.createElement("span");
    time.className = "feed-time";
    time.textContent = item.timestamp || "";

    const text = document.createElement("span");
    text.className = "feed-text";
    text.textContent = item.text;

    if (item.kind === "system") {
      li.classList.add("feed-system", `feed-system-${item.event || "join"}`);

      const badge = document.createElement("span");
      badge.className = "feed-badge";
      badge.textContent = "Sistem";

      const sep = document.createElement("span");
      sep.className = "feed-sep";
      sep.setAttribute("aria-hidden", "true");
      sep.textContent = "—";

      li.append(time, badge, sep, text);
    } else {
      li.classList.add("feed-chat");
      if (this.currentPlayerId && item.player_id === this.currentPlayerId) {
        li.classList.add("feed-chat-self");
      }

      const nickBadge = document.createElement("span");
      nickBadge.className = "feed-badge feed-nickname-badge";
      nickBadge.textContent = item.nickname;

      li.append(time, nickBadge, text);
    }

    return li;
  }

  // Full rebuild: only on history replacement and filter changes.
  render() {
    if (!this.list || !this.empty) return;

    const fragment = document.createDocumentFragment();
    for (const item of this.items) {
      if (this.matchesFilter(item)) {
        fragment.append(this.createItemElement(item));
      }
    }

    this.list.replaceChildren(fragment);
    this.updateVisibility();
  }

  updateEmptyTexts() {
    const [title, text] = EMPTY_TEXTS[this.filter] || this.defaultEmptyTexts;
    if (this.emptyTitle) this.emptyTitle.textContent = title;
    if (this.emptyText) this.emptyText.textContent = text;
  }

  updateVisibility() {
    if (!this.list || !this.empty) return;
    const hasItems = this.list.childElementCount > 0;
    this.list.hidden = !hasItems;
    this.empty.hidden = hasItems;
    if (hasItems) {
      this.list.scrollTop = this.list.scrollHeight;
      requestAnimationFrame(() => {
        if (this.list) this.list.scrollTop = this.list.scrollHeight;
      });
    }
  }
}
