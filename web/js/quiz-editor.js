// Quiz editor: builds a quiz in the same JSON format the -quiz flag reads,
// adds it to the running server and lets the admin download it.

const maxOptions = 6;
const minOptions = 2; // must match minOptions in quiz_file.go
const defaultDuration = 15;
const maxDuration = 600; // must match maxQuestionDurationSeconds in quiz_file.go
const maxFileBytes = 1 << 20; // must match maxQuizBodyBytes in handlers.go
const maxShownErrors = 6;

const byId = (id) => document.getElementById(id);
const form = byId("quiz-form");
const fieldset = byId("editor-fieldset");
const titleInput = byId("quiz-title");
const questionList = byId("question-list");
const addQuestionButton = byId("add-question");
const submitButton = byId("submit-button");
const summary = byId("editor-summary");
const formErrors = byId("form-errors");
const editorBar = form.querySelector(".editor-bar");
const done = byId("editor-done");
const doneTitle = byId("done-title");
const importInput = byId("import-input");
const importStatus = byId("import-status");
const dropOverlay = byId("drop-overlay");
const replaceDialog = byId("replace-dialog");
const questionTemplate = byId("question-template");
const optionTemplate = byId("option-template");

let uid = 0;
let dirty = false;
let addedJSON = null; // the exact JSON the server accepted, kept for download
let submitting = false;

const nextId = (prefix) => `${prefix}-${++uid}`;
const letter = (index) => String.fromCharCode(65 + index);
const questions = () => Array.from(questionList.children);
const optionsOf = (question) => Array.from(question.querySelector(".option-editor-list").children);

function createOption(question, text = "") {
  const option = optionTemplate.content.firstElementChild.cloneNode(true);
  const radio = option.querySelector('[data-field="correct"]');
  radio.name = question.dataset.radioName;
  option.querySelector('[data-field="option"]').value = text;
  question.querySelector(".option-editor-list").append(option);
  return option;
}

function createQuestion({ text = "", options = ["", "", "", ""], correct = null, duration = defaultDuration } = {}) {
  const question = questionTemplate.content.firstElementChild.cloneNode(true);
  question.dataset.radioName = nextId("correct");

  for (const field of ["text", "duration"]) {
    const input = question.querySelector(`[data-field="${field}"]`);
    input.id = nextId(field);
    question.querySelector(`[data-for="${field}"]`).htmlFor = input.id;
  }

  question.querySelector('[data-field="text"]').value = text;
  question.querySelector('[data-field="duration"]').value = String(duration);

  for (const label of options) createOption(question, label);
  while (optionsOf(question).length < minOptions) createOption(question);

  if (Number.isInteger(correct) && correct >= 0 && correct < options.length) {
    optionsOf(question)[correct].querySelector('[data-field="correct"]').checked = true;
  }

  questionList.append(question);
  return question;
}

// Refreshes numbers, letters, labels and button states after any structural change.
function refresh() {
  const all = questions();

  all.forEach((question, qIndex) => {
    const number = qIndex + 1;
    question.querySelector(".question-number").textContent = `Soru ${number}`;
    question.querySelector('[data-action="up"]').disabled = qIndex === 0;
    question.querySelector('[data-action="down"]').disabled = qIndex === all.length - 1;
    question.querySelector('[data-action="remove"]').disabled = all.length === 1;

    const options = optionsOf(question);
    options.forEach((option, oIndex) => {
      const name = `Soru ${number}, ${letter(oIndex)} şıkkı`;
      option.querySelector(".option-letter").textContent = letter(oIndex);
      option.querySelector('[data-field="correct"]').setAttribute("aria-label", `${name} doğru`);
      const input = option.querySelector('[data-field="option"]');
      input.setAttribute("aria-label", name);
      input.placeholder = `${letter(oIndex)} şıkkı`;
      const remove = option.querySelector('[data-action="remove-option"]');
      remove.setAttribute("aria-label", `${name}nı sil`);
      remove.title = "Şıkkı sil";
      remove.disabled = options.length <= minOptions;
    });
    question.querySelector('[data-action="add-option"]').disabled = options.length >= maxOptions;
  });

  const count = all.length;
  summary.textContent = `${count} soru`;
}

function resetForm(quiz = { title: "", questions: [{}] }) {
  titleInput.value = quiz.title;
  questionList.replaceChildren();
  for (const question of quiz.questions) createQuestion(question);
  clearErrors();
  refresh();
}

function collect() {
  return {
    title: titleInput.value.trim(),
    questions: questions().map((question) => {
      const options = optionsOf(question);
      const correct = options.findIndex((option) => option.querySelector('[data-field="correct"]').checked);
      return {
        text: question.querySelector('[data-field="text"]').value.trim(),
        options: options.map((option) => option.querySelector('[data-field="option"]').value.trim()),
        correct_option: correct === -1 ? null : correct,
        duration_seconds: Number(question.querySelector('[data-field="duration"]').value),
      };
    }),
  };
}

function clearErrors() {
  formErrors.hidden = true;
  formErrors.replaceChildren();
  for (const element of form.querySelectorAll('[aria-invalid="true"]')) element.removeAttribute("aria-invalid");
  for (const element of form.querySelectorAll(".invalid")) element.classList.remove("invalid");
}

// Mirrors quizFile.validate in quiz_file.go, with messages for the admin.
function validate(quiz) {
  const errors = [];
  const fail = (element, message, marker = element) => {
    errors.push({ element, message });
    if (marker === element) element.setAttribute("aria-invalid", "true");
    else marker.classList.add("invalid");
  };

  if (!quiz.title) fail(titleInput, "Yarışma adı boş.");

  questions().forEach((question, qIndex) => {
    const data = quiz.questions[qIndex];
    const prefix = `Soru ${qIndex + 1}`;
    const options = optionsOf(question);

    if (!data.text) fail(question.querySelector('[data-field="text"]'), `${prefix}: soru metni boş.`);

    data.options.forEach((label, oIndex) => {
      if (!label) fail(options[oIndex].querySelector('[data-field="option"]'), `${prefix}: ${letter(oIndex)} şıkkı boş.`);
    });

    if (data.correct_option === null) {
      fail(options[0].querySelector('[data-field="correct"]'), `${prefix}: doğru şık işaretlenmedi.`,
        question.querySelector(".option-fieldset"));
    }

    const duration = data.duration_seconds;
    if (!Number.isInteger(duration) || duration < 1 || duration > maxDuration) {
      fail(question.querySelector('[data-field="duration"]'), `${prefix}: süre 1 ile ${maxDuration} saniye arasında bir tam sayı olmalı.`);
    }
  });

  return errors;
}

function showErrors(title, errors = []) {
  const heading = document.createElement("strong");
  heading.textContent = title;
  formErrors.replaceChildren(heading);

  if (errors.length > 0) {
    const list = document.createElement("ul");
    for (const { element, message } of errors.slice(0, maxShownErrors)) {
      const item = document.createElement("li");
      const link = document.createElement("button");
      link.type = "button";
      link.className = "error-link";
      link.textContent = message;
      link.addEventListener("click", () => focusField(element));
      item.append(link);
      list.append(item);
    }
    if (errors.length > maxShownErrors) {
      const item = document.createElement("li");
      item.textContent = `ve ${errors.length - maxShownErrors} hata daha`;
      list.append(item);
    }
    formErrors.append(list);
  }

  formErrors.hidden = false;
}

function focusField(element) {
  element.scrollIntoView({ behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth", block: "center" });
  element.focus({ preventScroll: true });
}

function setLocked(locked) {
  fieldset.disabled = locked;
  editorBar.hidden = locked;
  done.hidden = !locked;
  byId("import-button").disabled = false;
}

async function submit() {
  if (submitting) return;
  clearErrors();

  const quiz = collect();
  const errors = validate(quiz);
  if (errors.length > 0) {
    showErrors(errors.length === 1 ? "Eklemeden önce bunu düzelt:" : "Eklemeden önce bunları düzelt:", errors);
    focusField(errors[0].element);
    return;
  }

  const body = JSON.stringify(quiz, null, 2);
  submitting = true;
  submitButton.disabled = true;
  submitButton.textContent = "Ekleniyor…";

  try {
    const response = await fetch("/admin/quizzes", {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body,
    });

    if (response.status === 201) {
      const added = await response.json();
      addedJSON = body;
      dirty = false;
      doneTitle.textContent = `“${added.title}” eklendi`;
      setLocked(true);
      done.focus();
      announceAdded(added);
      return;
    }

    if (response.status === 401) {
      showErrors("Yönetici oturumu bulunamadı. Yönetici sayfasından yeniden giriş yapıp tekrar dene.");
    } else if (response.status === 413) {
      showErrors("Yarışma çok büyük, sunucu kabul etmedi.");
    } else if (response.status === 400) {
      const reason = (await response.text()).trim();
      showErrors(`Sunucu yarışmayı kabul etmedi${reason ? `: ${reason}` : "."}`);
    } else {
      showErrors("Yarışma eklenemedi. Lütfen tekrar dene.");
    }
  } catch {
    showErrors("Sunucuya ulaşılamadı. Bağlantını kontrol edip tekrar dene.");
  } finally {
    submitting = false;
    submitButton.disabled = false;
    submitButton.textContent = "Yarışmayı ekle";
  }

  formErrors.focus();
}

// Lets an open admin lobby refresh its quiz list without reloading.
function announceAdded(quiz) {
  if (!("BroadcastChannel" in window)) return;
  const channel = new BroadcastChannel("ready-go-quizzes");
  channel.postMessage({ type: "quiz_added", id: quiz.id });
  channel.close();
}

function fileName(title) {
  const base = title.toLocaleLowerCase("tr")
    .replace(/[çğıöşü]/g, (c) => ({ ç: "c", ğ: "g", ı: "i", ö: "o", ş: "s", ü: "u" })[c])
    .normalize("NFKD").replace(/[\u0300-\u036f]/g, "")
    .replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
  return `${base || "yarisma"}.json`;
}

function download() {
  if (addedJSON === null) return;
  const quiz = JSON.parse(addedJSON);
  const url = URL.createObjectURL(new Blob([addedJSON + "\n"], { type: "application/json" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = fileName(quiz.title);
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 0);
}

// Reads a quiz file leniently so a half-finished or hand-written file can still be fixed in the form.
function quizFromFile(data) {
  if (data === null || typeof data !== "object" || !Array.isArray(data.questions)) return null;

  const text = (value) => (typeof value === "string" ? value : "");
  const questions = data.questions.filter((q) => q !== null && typeof q === "object").map((q) => ({
    text: text(q.text),
    options: Array.isArray(q.options) ? q.options.map((o) => (typeof o === "number" ? String(o) : text(o))) : [],
    correct: q.correct_option,
    duration: Number.isInteger(q.duration_seconds) && q.duration_seconds > 0 ? q.duration_seconds : defaultDuration,
  }));

  return { title: text(data.title), questions: questions.length > 0 ? questions : [{}] };
}

function showImportStatus(message, error = false) {
  importStatus.textContent = message;
  importStatus.classList.toggle("form-error", error);
  importStatus.hidden = false;
}

function confirmReplace() {
  if (!dirty) return Promise.resolve(true);
  return new Promise((resolve) => {
    replaceDialog.addEventListener("close", () => resolve(replaceDialog.returnValue === "replace"), { once: true });
    replaceDialog.returnValue = "";
    replaceDialog.showModal();
  });
}

async function importFile(file) {
  if (!file) return;

  if (file.size > maxFileBytes) {
    showImportStatus(`“${file.name}” çok büyük; en fazla 1 MB olabilir.`, true);
    return;
  }

  let quiz;
  try {
    quiz = quizFromFile(JSON.parse(await file.text()));
  } catch {
    quiz = null;
  }

  if (quiz === null) {
    showImportStatus(`“${file.name}” bir yarışma dosyası olarak okunamadı.`, true);
    return;
  }

  if (!(await confirmReplace())) return;

  resetForm(quiz);
  addedJSON = null;
  dirty = false;
  setLocked(false);
  showImportStatus(`“${file.name}” yüklendi: ${quiz.questions.length} soru. Kontrol edip ekleyebilirsin.`);
  titleInput.focus();
}

form.addEventListener("submit", (event) => {
  event.preventDefault();
  submit();
});

form.addEventListener("input", (event) => {
  dirty = true;
  importStatus.hidden = true;
  const target = event.target;
  if (target.getAttribute("aria-invalid") === "true") target.removeAttribute("aria-invalid");
  if (target.matches('[data-field="correct"]')) target.closest(".option-fieldset").classList.remove("invalid");
});

// Enter moves through the form instead of submitting it half-finished.
form.addEventListener("keydown", (event) => {
  if (event.key !== "Enter" || event.isComposing || event.target.tagName !== "INPUT") return;
  event.preventDefault();

  const target = event.target;
  if (target === titleInput) {
    questions()[0]?.querySelector('[data-field="text"]').focus();
    return;
  }

  if (target.matches('[data-field="option"]')) {
    const option = target.closest(".option-editor");
    const next = option.nextElementSibling;
    if (next) {
      next.querySelector('[data-field="option"]').focus();
      return;
    }
    const question = option.closest(".question-card");
    if (optionsOf(question).length < maxOptions && target.value.trim()) {
      createOption(question).querySelector('[data-field="option"]').focus();
      refresh();
      return;
    }
    question.querySelector('[data-field="duration"]').focus();
  }
});

questionList.addEventListener("click", (event) => {
  const button = event.target.closest("button[data-action]");
  if (!button || button.disabled) return;

  const question = button.closest(".question-card");
  switch (button.dataset.action) {
    case "up":
      question.previousElementSibling?.before(question);
      break;
    case "down":
      question.nextElementSibling?.after(question);
      break;
    case "remove": {
      const next = question.nextElementSibling ?? question.previousElementSibling;
      question.remove();
      next?.querySelector('[data-field="text"]').focus();
      break;
    }
    case "add-option":
      createOption(question).querySelector('[data-field="option"]').focus();
      break;
    case "remove-option": {
      const option = button.closest(".option-editor");
      const sibling = option.nextElementSibling ?? option.previousElementSibling;
      option.remove();
      sibling?.querySelector('[data-field="option"]').focus();
      break;
    }
  }

  dirty = true;
  refresh();

  // A move to the top or bottom disables the pressed button, so keep focus inside the question.
  if (button.dataset.action === "up" || button.dataset.action === "down") {
    (button.disabled ? question.querySelector('[data-field="text"]') : button).focus();
  }
});

addQuestionButton.addEventListener("click", () => {
  const last = questions().at(-1);
  const duration = Number(last?.querySelector('[data-field="duration"]').value) || defaultDuration;
  const question = createQuestion({ duration });
  dirty = true;
  refresh();
  focusField(question.querySelector('[data-field="text"]'));
});

byId("import-button").addEventListener("click", () => importInput.click());
importInput.addEventListener("change", () => {
  importFile(importInput.files[0]);
  importInput.value = "";
});

byId("save-quiz").addEventListener("click", download);
byId("new-quiz").addEventListener("click", () => {
  addedJSON = null;
  dirty = false;
  importStatus.hidden = true;
  resetForm();
  setLocked(false);
  titleInput.focus();
});

let dragDepth = 0;
const hasFiles = (event) => event.dataTransfer?.types.includes("Files");

window.addEventListener("dragenter", (event) => {
  if (!hasFiles(event)) return;
  event.preventDefault();
  dragDepth++;
  dropOverlay.hidden = false;
});

window.addEventListener("dragover", (event) => {
  if (!hasFiles(event)) return;
  event.preventDefault();
  event.dataTransfer.dropEffect = "copy";
});

window.addEventListener("dragleave", (event) => {
  if (!hasFiles(event)) return;
  dragDepth = Math.max(0, dragDepth - 1);
  if (dragDepth === 0) dropOverlay.hidden = true;
});

window.addEventListener("drop", (event) => {
  if (!hasFiles(event)) return;
  event.preventDefault();
  dragDepth = 0;
  dropOverlay.hidden = true;
  importFile(event.dataTransfer.files[0]);
});

window.addEventListener("beforeunload", (event) => {
  if (dirty && addedJSON === null) event.preventDefault();
});

resetForm();
