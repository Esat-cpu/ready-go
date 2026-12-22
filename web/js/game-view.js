const byId = id => document.getElementById(id);

// The client clock may differ from the server's: derive the remaining time from
// server values only (deadline - server_time) and anchor it to the monotonic clock.
const now = () => performance.now();
const localDeadline = (deadline, serverTime) => now() + (deadline - serverTime);

function element(tag, className, text) {
  const node = document.createElement(tag);
  node.className = className;
  node.textContent = text;
  return node;
}

function optionTile(tag, index, label) {
  const tile = document.createElement(tag);
  tile.className = "option-tile";
  tile.append(element("span", "option-letter", String.fromCharCode(65 + index)),
    element("span", "option-label", label));
  return tile;
}

function sortedEntries(players) {
  return [...players].sort((a, b) => b.score - a.score ||
    a.Nickname.localeCompare(b.Nickname, "tr") || a.ID.localeCompare(b.ID, "en"));
}

function rankRow(player, rank, currentId) {
  const row = document.createElement("li");
  row.className = "rank-row";
  row.dataset.playerId = player.ID;
  row.classList.toggle("offline", !player.online);
  row.classList.toggle("own-rank", player.ID === currentId);
  const name = element("span", "rank-name", player.Nickname);
  if (!player.online) name.append(element("span", "visually-hidden", " (çevrimdışı)"));
  row.append(element("span", "rank-number", rank + "."), name,
    element("strong", "rank-score", player.score + " puan"));
  return row;
}

export class GameView {
  constructor(isAdmin, currentId, send) {
    this.isAdmin = isAdmin;
    this.currentId = currentId;
    this.send = send;
    this.sections = document.querySelectorAll("[data-view]");
    this.actions = document.querySelectorAll("[data-command]");
    this.phase = null;
    this.connected = false;
    this.question = null;
    this.pending = null;
    this.selected = null;
    this.commandSent = false;
    this.cheats = 0;
    this.cheatPending = false;
    this.eliminated = [];
    this.cheatButton = byId("cheat-button");
    this.endButton = byId("end-game-button");
    this.endDialog = byId("end-game-dialog");
    this.helpButton = byId("help-button");
    this.helpDialog = byId("help-dialog");

    this.helpButton?.addEventListener("click", () => this.helpDialog.showModal());

    this.cheatButton?.addEventListener("click", () => this.useCheat());

    this.endButton?.addEventListener("click", () => {
      if (this.phase === "leaderboard" && this.connected && !this.commandSent) this.endDialog.showModal();
    });

    for (const button of this.actions) {
      button.addEventListener("click", () => {
        if (button.closest("[data-view]").dataset.view !== this.phase || button.disabled) return;
        if (this.send({ type: button.dataset.command })) {
          button.closest("dialog")?.close();
          this.commandSent = true;
          this.updateControls();
        }
      });
    }
  }

  show(phase) {
    if (this.phase === phase) return;
    clearTimeout(this.timer);
    this.endDialog?.close();
    this.helpDialog?.close();
    if (this.helpButton) this.helpButton.hidden = phase !== "lobby";
    this.phase = phase;
    this.commandSent = false;
    this.question = null;
    if (phase === "lobby") byId("ranking-list").replaceChildren();
    for (const section of this.sections) section.hidden = section.dataset.view !== phase;
    window.scrollTo(0, 0);
  }

  setConnected(connected) {
    this.connected = connected;
    if (!connected) {
      this.commandSent = false;
      this.cheatPending = false;
    }
    this.updateControls();
  }

  updateControls() {
    for (const button of this.actions) button.disabled = !this.connected || this.commandSent;
    if (this.endButton) this.endButton.disabled = !this.connected || this.commandSent;
    if (!this.isAdmin && this.phase === "question") {
      const locked = !this.connected || now() >= this.question.endsAt ||
        this.pending !== null || this.selected !== null;
      for (const [index, button] of Array.from(byId("question-options").children).entries()) {
        button.disabled = locked || this.eliminated.includes(index);
        button.setAttribute("aria-pressed", String(index === (this.selected ?? this.pending)));
      }
      if (this.cheatButton) {
        this.cheatButton.hidden = this.cheats <= 0;
        this.cheatButton.disabled = locked || this.cheatPending ||
          this.eliminated.length >= (this.question.cheat_limit ?? 0);
        this.cheatButton.textContent = `Joker · ${this.cheats}`;
        this.cheatButton.setAttribute("aria-label", `Joker kullan, ${this.cheats} hak kaldı`);
      }
    }
  }

  // Called at game start and after a reconnect with the player's remaining jokers.
  setCheats(count) {
    this.cheats = Number.isInteger(count) && count > 0 ? count : 0;
    this.updateControls();
  }

  useCheat() {
    if (this.phase !== "question" || !this.connected || this.cheats <= 0 || this.cheatPending ||
        this.eliminated.length >= (this.question.cheat_limit ?? 0) || this.selected !== null ||
        this.pending !== null || now() >= this.question.endsAt) return;
    if (this.send({ type: "cheat", question_id: this.question.id })) {
      this.cheatPending = true;
      this.updateControls();
    }
  }

  cheatResult(message) {
    this.cheats = Number.isInteger(message.remaining_cheats) ? message.remaining_cheats : 0;
    if (this.phase === "question" && this.question.id === message.question_id) {
      this.cheatPending = false;
      this.eliminate(message.eliminated, true);
      if (!message.accepted) {
        byId("answer-status").textContent = this.cheats > 0 ? "Joker kullanılamadı." : "Joker hakkın kalmadı.";
      }
    }
    this.updateControls();
  }

  // Marks the given options as removed by a joker. Only newly removed ones animate.
  eliminate(options, animate) {
    if (!Array.isArray(options)) return;
    const tiles = byId("question-options").children;
    for (const index of options) {
      if (!Number.isInteger(index) || !tiles[index] || this.eliminated.includes(index)) continue;
      this.eliminated.push(index);
      tiles[index].classList.add("eliminated");
      tiles[index].classList.toggle("eliminating", animate);
      tiles[index].append(element("span", "visually-hidden", " (elendi)"));
    }
  }

  ready(deadline, serverTime) {
    if (this.phase === "ready" && this.readyDeadline === deadline) return;
    this.show("ready");
    this.readyDeadline = deadline;
    const endsAt = localDeadline(deadline, serverTime);
    const word = byId("ready-word");
    clearTimeout(this.timer);
    const tick = () => {
      const remaining = endsAt - now();
      // Phones often get the question a little late: keep "Go!" 300 ms longer.
      const cue = remaining > 1000 ? "ready" : remaining > -300 ? "go" : "wait";
      word.dataset.cue = cue;
      word.textContent = { ready: "Ready", go: "Go!", wait: "Soru bekleniyor…" }[cue];
      if (cue !== "wait") this.timer = setTimeout(tick, cue === "ready" ? remaining - 1000 : remaining + 300);
    };
    tick();
  }

  showQuestion(message, freshConnection) {
    const same = this.phase === "question" && this.question.id === message.id &&
      this.question.deadline === message.deadline;
    message.endsAt = same && !freshConnection ? this.question.endsAt
      : localDeadline(message.deadline, message.server_time);
    this.show("question");
    this.question = message;
    if (!same || freshConnection) {
      this.timerFill?.cancel();
      this.timerFill = byId("time-left").animate(
        [{ "--timer-angle": "0deg" }, { "--timer-angle": "360deg" }],
        { duration: Math.max(0, message.endsAt - now()), easing: "linear", fill: "forwards" }
      );
      this.pending = null;
      this.selected = null;
      this.cheatPending = false;
      if (!this.isAdmin) byId("answer-status").textContent = "";
    }
    if (Number.isInteger(message.selected_option)) {
      this.selected = message.selected_option;
      this.pending = null;
      if (!this.isAdmin) byId("answer-status").textContent = "Cevabın kabul edildi.";
    }
    if (!same) {
      this.eliminated = [];
      byId("question-text").textContent = message.text;
      byId("question-options").replaceChildren(...message.options.map((label, index) => {
        const tile = optionTile(this.isAdmin ? "div" : "button", index, label);
        if (!this.isAdmin) {
          tile.type = "button";
          tile.addEventListener("click", () => this.answer(index));
        }
        return tile;
      }));
    }
    if (!this.isAdmin) this.eliminate(message.eliminated, false);
    const tick = () => {
      const remaining = Math.max(0, message.endsAt - now());
      const timer = byId("time-left");
      timer.textContent = Math.ceil(remaining / 1000) + " sn";
      timer.classList.toggle("urgent", remaining <= 5000);
      this.updateControls();
      if (remaining > 0) this.timer = setTimeout(tick, remaining % 1000 || 1000);
    };
    clearTimeout(this.timer);
    tick();
  }

  answer(option) {
    if (this.phase !== "question" || !this.connected || this.eliminated.includes(option) || this.selected !== null ||
        this.pending !== null || now() >= this.question.endsAt) return;
    if (this.send({ type: "answer", question_id: this.question.id, option })) {
      this.pending = option;
      byId("answer-status").textContent = "Cevabın gönderildi.";
      this.updateControls();
    }
  }

  acknowledge(message) {
    if (this.phase !== "question" || this.question.id !== message.question_id || this.pending === null) return;
    if (message.accepted) this.selected = this.pending;
    this.pending = null;
    byId("answer-status").textContent = message.accepted ? "Cevabın kabul edildi." : "Cevabın kabul edilmedi.";
    this.updateControls();
  }

  result(message) {
    const reveal = this.phase !== "question_result" || this.resultId !== message.question_id;
    this.show("question_result");
    this.resultId = message.question_id;
    byId("result-text").textContent = message.text;
    const options = byId("result-options");
    const votes = message.distribution.reduce((sum, count) => sum + count, 0);
    options.classList.toggle("reveal", reveal);
    options.replaceChildren(...message.options.map((label, index) => {
      const tile = optionTile("div", index, label);
      tile.style.setProperty("--share", votes ? message.distribution[index] / votes : 0);
      const correct = index === message.correct_option;
      const wrongAnswer = !this.isAdmin && !correct && index === message.selected_option;
      tile.classList.toggle("correct", correct);
      tile.classList.toggle("wrong-answer", wrongAnswer);
      const count = message.distribution[index] + " kişi";
      let caption = count;
      if (correct) caption = "Doğru · " + count;
      if (wrongAnswer) caption = "Cevabın · " + count;
      tile.append(element("span", "option-count", caption));
      return tile;
    }));
    if (!this.isAdmin) {
      byId("my-answer").textContent = Number.isInteger(message.selected_option)
        ? message.options[message.selected_option] : "Cevap verilmedi";
      byId("points-gained").textContent = "+" + message.gained_score;
      byId("total-points").textContent = message.total_score;
    }
  }

  standings(message) {
    this.show(message.type);
    const entries = sortedEntries(message.players);
    const rows = entries.map((p, i) => rankRow(p, i + 1, this.currentId));
    if (this.phase === "leaderboard") {
      const list = byId("ranking-list");
      const previous = new Map();
      if (window.matchMedia("(prefers-reduced-motion: no-preference)").matches && list.animate) {
        for (const row of list.children) {
          previous.set(row.dataset.playerId, row.getBoundingClientRect().top);
        }
      }
      list.replaceChildren(...rows);
      if (previous.size) {
        for (const row of rows) {
          const oldTop = previous.get(row.dataset.playerId);
          if (oldTop === undefined) continue;
          const distance = oldTop - row.getBoundingClientRect().top;
          if (Math.abs(distance) < 1) continue;
          row.animate([{ transform: `translateY(${distance}px)` }, { transform: "none" }],
            { duration: 320, easing: "cubic-bezier(.2,.75,.25,1)" });
        }
      }
    } else {
      byId("podium").replaceChildren(...rows.slice(0, 3));
      byId("remaining-ranks").replaceChildren(...rows.slice(3));
      if (!this.isAdmin) {
        const i = entries.findIndex(p => p.ID === this.currentId);
        const summary = byId("personal-rank");
        summary.hidden = i < 0;
        if (i >= 0) summary.textContent = `Sıralaman: ${i + 1}. · Toplam puanın: ${entries[i].score}`;
      }
    }
  }
}
