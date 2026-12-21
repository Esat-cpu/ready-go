// A select-like quiz list that also shows each quiz's question count.
// The list opens over the page, so the card keeps its height.
export class QuizPicker {
  constructor(root, onChange) {
    this.button = root.querySelector(".quiz-picker-button");
    this.title = root.querySelector(".quiz-picker-title");
    this.count = root.querySelector(".quiz-picker-count");
    this.list = root.querySelector(".quiz-picker-list");
    this.onChange = onChange;
    this.quizzes = [];
    this.selectedId = null;
    this.active = -1;

    this.button.addEventListener("click", () => (this.list.hidden ? this.open() : this.close()));
    this.button.addEventListener("keydown", (event) => this.keydown(event));
    this.button.addEventListener("blur", () => this.close());
    // Keeps focus on the button, so a click in the list does not close it first.
    this.list.addEventListener("mousedown", (event) => event.preventDefault());
    this.list.addEventListener("click", (event) => {
      const item = event.target.closest('[role="option"]');
      if (item) this.choose(Array.from(this.list.children).indexOf(item));
    });
  }

  // Replaces the list and keeps the current choice if it still exists.
  setQuizzes(quizzes) {
    this.close();
    this.quizzes = quizzes;
    if (!quizzes.some((quiz) => quiz.id === this.selectedId)) this.selectedId = null;

    this.list.replaceChildren(...quizzes.map((quiz, index) => {
      const item = document.createElement("li");
      item.id = `quiz-option-${index}`;
      item.className = "quiz-picker-option";
      item.setAttribute("role", "option");
      const title = document.createElement("span");
      title.className = "quiz-picker-title";
      title.textContent = quiz.title;
      const count = document.createElement("span");
      count.className = "quiz-picker-count";
      count.textContent = `${quiz.question_count} soru`;
      item.append(title, " ", count);
      return item;
    }));
    this.button.disabled = quizzes.length === 0;
    this.render(quizzes.length === 0 ? "Kayıtlı yarışma yok" : "Yarışma seç");
  }

  render(placeholder) {
    const selected = this.quizzes.find((quiz) => quiz.id === this.selectedId);
    this.title.textContent = selected ? selected.title : placeholder;
    this.count.textContent = selected ? `${selected.question_count} soru` : "";
    this.button.classList.toggle("empty", !selected);
    this.quizzes.forEach((quiz, index) => {
      this.list.children[index].setAttribute("aria-selected", String(quiz.id === this.selectedId));
    });
  }

  open() {
    if (this.button.disabled) return;
    this.list.hidden = false;
    this.button.setAttribute("aria-expanded", "true");
    this.setActive(Math.max(0, this.quizzes.findIndex((quiz) => quiz.id === this.selectedId)));
  }

  close() {
    this.list.hidden = true;
    this.button.setAttribute("aria-expanded", "false");
    this.button.removeAttribute("aria-activedescendant");
  }

  setActive(index) {
    this.list.children[this.active]?.classList.remove("active");
    this.active = Math.min(this.quizzes.length - 1, Math.max(0, index));
    const item = this.list.children[this.active];
    item.classList.add("active");
    item.scrollIntoView({ block: "nearest" });
    this.button.setAttribute("aria-activedescendant", item.id);
  }

  choose(index) {
    this.selectedId = this.quizzes[index].id;
    this.render();
    this.close();
    this.onChange();
  }

  keydown(event) {
    if (this.list.hidden) {
      if (event.key === "ArrowDown" || event.key === "ArrowUp") {
        event.preventDefault();
        this.open();
      }
      return;
    }

    switch (event.key) {
      case "ArrowDown": this.setActive(this.active + 1); break;
      case "ArrowUp": this.setActive(this.active - 1); break;
      case "Home": this.setActive(0); break;
      case "End": this.setActive(this.quizzes.length - 1); break;
      case "Enter":
      case " ": this.choose(this.active); break;
      case "Escape": this.close(); break;
      default: return;
    }
    event.preventDefault();
  }
}
