// Quiz music for the admin screen. One loop plays during the whole game:
// clear from "Go!" until the answer is shown, muffled the rest of the time.
// It only watches the page, so no other script needs to know about it.
"use strict";

const musicFile = "/audio/muzik.ogg";
const muffledFrequency = 900; // Hz; lower sounds more covered
const muffledVolume = 1;
const openFrequency = 20000;

const context = new AudioContext();
const filters = [context.createBiquadFilter(), context.createBiquadFilter()];
const level = context.createGain(); // follows the game
const master = context.createGain(); // mute button
for (const filter of filters) {
  filter.type = "lowpass";
  filter.frequency.value = muffledFrequency;
}
level.gain.value = muffledVolume;
filters[0].connect(filters[1]).connect(level).connect(master).connect(context.destination);

let source = null;
const buffer = fetch(musicFile)
  .then(response => {
    if (!response.ok) throw new Error(`${musicFile}: ${response.status}`);
    return response.arrayBuffer();
  })
  .then(data => context.decodeAudioData(data));
buffer.catch(error => console.error("Music could not be loaded:", error));

// Browsers keep audio off until the first click, for example after a refresh.
for (const type of ["pointerdown", "keydown"]) {
  document.addEventListener(type, () => context.resume(), { capture: true });
}

function ramp(param, value, seconds) {
  const start = context.currentTime;
  const current = param.value;
  param.cancelScheduledValues(start);
  param.setValueAtTime(current, start);
  param.exponentialRampToValueAtTime(value, start + seconds);
}

function setTone(clear, seconds) {
  for (const filter of filters) ramp(filter.frequency, clear ? openFrequency : muffledFrequency, seconds);
  ramp(level.gain, clear ? 1 : muffledVolume, seconds);
}

let wanted = false;

async function play() {
  if (wanted) return;
  wanted = true;
  let music;
  try {
    music = await buffer;
  } catch {
    return;
  }
  if (!wanted || source) return;
  source = context.createBufferSource();
  source.buffer = music;
  source.loop = true;
  source.connect(filters[0]);
  source.start();
}

function stop() {
  wanted = false;
  source?.stop();
  source = null;
}

const views = [...document.querySelectorAll("[data-view]")];
const readyWord = document.getElementById("ready-word");
let state = "";

function update() {
  const view = views.find(section => !section.hidden)?.dataset.view ?? "";
  const clear = view === "question" || (view === "ready" && readyWord.dataset.cue !== "ready");
  const next = view === "" || view === "lobby" ? "stop" : clear ? "clear" : "muffled";
  if (next === state) return;
  state = next;
  if (next === "stop") {
    stop();
    return;
  }
  setTone(clear, clear ? 0.15 : 0.5);
  play();
}

const observer = new MutationObserver(update);
for (const view of views) observer.observe(view, { attributeFilter: ["hidden"] });
observer.observe(readyWord, { attributeFilter: ["data-cue"] });
update();

// Mute button, next to the theme button.
const button = document.createElement("button");
button.type = "button";
button.className = "help-button";
button.innerHTML = `<svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false"><path d="M4 9.5v5h3.5L12 18.5v-13L7.5 9.5z"/><path class="on" d="M15.5 9a4.5 4.5 0 0 1 0 6M18 6.5a8 8 0 0 1 0 11"/><path class="off" d="m16 9.5 5 5m0-5-5 5"/></svg>`;
button.style.marginInlineStart = "auto";
const themeButton = document.querySelector(".theme-button");
themeButton.style.marginInlineStart = ".25rem";
themeButton.before(button);

const mutedKey = "music-muted"; // survives a page refresh
let muted = false;

function setMuted(value) {
  muted = value;
  master.gain.setTargetAtTime(muted ? 0 : 1, context.currentTime, 0.03);
  button.querySelector(".on").style.display = muted ? "none" : "";
  button.querySelector(".off").style.display = muted ? "" : "none";
  button.title = muted ? "Müziği aç (M)" : "Müziği kapat (M)";
  button.setAttribute("aria-label", button.title);
}

function toggle() {
  setMuted(!muted);
  sessionStorage.setItem(mutedKey, muted ? "1" : "");
}

button.addEventListener("click", toggle);
document.addEventListener("keydown", event => {
  if (event.key.toLowerCase() !== "m" || event.repeat || event.ctrlKey || event.metaKey || event.altKey) return;
  if (event.target.closest?.("input, textarea, select, [contenteditable]")) return; // typing in the chat
  toggle();
});
setMuted(sessionStorage.getItem(mutedKey) === "1");
master.gain.cancelScheduledValues(0);
master.gain.value = muted ? 0 : 1; // no fade at page load
