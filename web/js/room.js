import { PlayerList } from "./player-list.js";
import { bindQuizControls } from "./quiz-controls.js";
import { GameView } from "./game-view.js";
import { LobbyChat } from "./lobby-chat.js";

const isAdmin = document.body.dataset.screen === "admin";
const currentId = document.body.dataset.playerId;
const players = new PlayerList(document.querySelector(".players-card"), currentId);
window.quizRoom = Object.freeze({ players });

const path = isAdmin ? "/admin/ws" : "/ws";
const protocol = location.protocol === "https:" ? "wss:" : "ws:";
const game = new GameView(isAdmin, currentId, send);
const lobbyChat = new LobbyChat(isAdmin, currentId, send);
let socket;
let synced = false;
let retryTimer;
let retries = 0;

function send(message) {
  if (!synced || socket?.readyState !== WebSocket.OPEN) return false;
  socket.send(JSON.stringify(message));
  return true;
}

const updateStartButton = isAdmin ? bindQuizControls(players, send,
  () => synced && socket.readyState === WebSocket.OPEN && game.phase === "lobby") : null;

function updateLobbyChatAvailability() {
  lobbyChat.setEnabled(!isAdmin && synced && socket?.readyState === WebSocket.OPEN && game.phase === "lobby");
}

function receive(message) {
  const fresh = !synced;
  switch (message?.type) {
    case "lobby_players":
      if (!Array.isArray(message.players)) return;
      if (isAdmin && (fresh || game.phase !== "lobby")) {
        document.getElementById("game-status").textContent = "Yarışma başlamadı.";
      }
      game.show("lobby");
      players.replace(message.players.map(p => ({ id: p.ID, nickname: p.Nickname, online: true })));
      break;
    case "lobby_feed_history":
      lobbyChat.replaceHistory(message.items);
      return;
    case "lobby_notification":
      lobbyChat.addSystemNotification(message);
      return;
    case "lobby_chat":
      lobbyChat.addChatMessage(message);
      return;
    case "chat_reject":
      lobbyChat.rejectLastMessage();
      return;
    case "ready":
      game.ready(message.deadline, message.server_time);
      break;
    case "question":
      game.showQuestion(message, fresh);
      break;
    case "remaining_cheats":
      if (!isAdmin) game.setCheats(message.remaining_cheats);
      return;
    case "cheat_response":
      if (!isAdmin) game.cheatResult(message);
      return;
    case "answer_ack":
      if (!isAdmin && synced) game.acknowledge(message);
      return;
    case "question_result":
      game.result(message);
      break;
    case "leaderboard":
    case "game_finished":
      game.standings(message);
      break;
    default:
      return;
  }
  synced = true;
  game.setConnected(true);
  updateLobbyChatAvailability();
  updateStartButton?.();
  document.getElementById("connection").hidden = true;
}

function connect() {
  const ws = new WebSocket(`${protocol}//${location.host}${path}`);
  socket = ws;
  const started = performance.now();
  ws.onmessage = event => {
    if (ws !== socket) return;
    let message;
    try {
      message = JSON.parse(event.data);
    } catch {
      return;
    }
    receive(message);
  };
  ws.onclose = event => {
    if (ws !== socket) return;
    if (synced && performance.now() - started > 10000) retries = 0;
    synced = false;
    game.setConnected(false);
    players.setUnavailable();
    updateLobbyChatAvailability();
    updateStartButton?.();
    const replaced = event.code === 4001;
    const retry = !replaced && retries < 4;
    document.getElementById("connection-text").textContent = replaced
      ? "Bu sayfa başka bir sekmede açıldı."
      : retry ? "Bağlantı kesildi. Yeniden bağlanılıyor…" : "Bağlantı kurulamadı.";
    document.getElementById("retry-link").hidden = retry;
    document.getElementById("connection").hidden = false;
    if (retry) {
      retryTimer = setTimeout(connect, 400 * 2 ** retries);
      retries++;
    }
  };
}

window.addEventListener("pagehide", () => {
  clearTimeout(retryTimer);
  const previous = socket;
  socket = null;
  synced = false;
  previous?.close();
  game.setConnected(false);
  updateLobbyChatAvailability();
  updateStartButton?.();
});
window.addEventListener("pageshow", event => {
  if (event.persisted) {
    retries = 0;
    document.getElementById("connection").hidden = false;
    connect();
  }
});
connect();
