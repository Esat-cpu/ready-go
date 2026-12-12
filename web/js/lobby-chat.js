function formatCurrentTime() {
  const now = new Date();
  return [now.getHours(), now.getMinutes(), now.getSeconds()]
    .map(n => String(n).padStart(2, "0"))
    .join(":");
}

export class LobbyChat {
  constructor(isAdmin, currentPlayerId, send) {
    this.isAdmin = isAdmin;
    this.currentPlayerId = currentPlayerId;
    this.send = send;
    this.items = [];
    this.filter = "all";

    this.list = document.getElementById("lobby-feed-list");
    this.empty = document.getElementById("lobby-chat-empty");
    this.filterButtons = document.querySelectorAll(".chat-filter-btn");
    this.form = document.getElementById("player-chat-form");
    this.input = document.getElementById("player-chat-input");
    this.sendButton = document.getElementById("player-chat-send");

    for (const button of this.filterButtons) {
      button.addEventListener("click", () => {
        this.filter = button.dataset.filter || "all";
        for (const btn of this.filterButtons) {
          btn.setAttribute("aria-pressed", String(btn === button));
        }
        this.render();
      });
    }

    this.form?.addEventListener("submit", event => {
      event.preventDefault();
      if (!this.input || this.input.disabled) return;
      const text = this.input.value.trim();
      if (!text) return;
      if (this.send({ type: "chat_message", text })) {
        this.input.value = "";
        this.input.focus();
      }
    });

    this.render();
  }

  setEnabled(enabled) {
    if (!this.input || !this.sendButton) return;
    this.input.disabled = !enabled;
    this.sendButton.disabled = !enabled;
  }

  replaceHistory(items) {
    if (!Array.isArray(items)) return;
    this.items = items
      .filter(item => item && typeof item.text === "string" && item.text.trim());
    this.render();
  }

  addSystemNotification(message) {
    if (!message || typeof message.text !== "string") return;
    const event = ["join", "leave", "reconnect"].includes(message.event) ? message.event : "join";
    this.appendItem({
      kind: "system",
      event,
      nickname: typeof message.nickname === "string" ? message.nickname : "",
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
    this.render();
  }

  render() {
    if (!this.list || !this.empty) return;
    const visible = this.items.filter(item => {
      if (this.filter === "all") return true;
      return item.kind === this.filter;
    });

    const fragment = document.createDocumentFragment();
    for (const item of visible) {
      const li = document.createElement("li");
      li.className = "feed-item";

      const time = document.createElement("span");
      time.className = "feed-time";
      time.textContent = item.timestamp || "";

      if (item.kind === "system") {
        li.classList.add("feed-system", `feed-system-${item.event || "join"}`);

        const badge = document.createElement("span");
        badge.className = "feed-badge";
        badge.textContent = "Sistem";

        const sep = document.createElement("span");
        sep.className = "feed-sep";
        sep.setAttribute("aria-hidden", "true");
        sep.textContent = "—";

        const text = document.createElement("span");
        text.className = "feed-text";
        text.textContent = item.text;

        li.append(time, badge, sep, text);
      } else {
        li.classList.add("feed-chat");
        if (this.currentPlayerId && item.player_id === this.currentPlayerId) {
          li.classList.add("feed-chat-self");
        }

        const nickBadge = document.createElement("span");
        nickBadge.className = "feed-badge feed-nickname-badge";
        nickBadge.textContent = item.nickname;

        const text = document.createElement("span");
        text.className = "feed-text";
        text.textContent = item.text;

        li.append(time, nickBadge, text);
      }

      fragment.append(li);
    }

    this.list.replaceChildren(fragment);
    this.list.hidden = visible.length === 0;
    this.empty.hidden = visible.length > 0;
    if (visible.length > 0) {
      this.list.scrollTop = this.list.scrollHeight;
      requestAnimationFrame(() => {
        if (this.list) this.list.scrollTop = this.list.scrollHeight;
      });
    }
  }
}
