// Progressive enhancement: without JavaScript, every page stays usable (links, first photo of
// the carousel, large image opened by a link).

// Keyboard arrows (F-05): follow the "previous" and "next" links of the photo page.
document.addEventListener("keydown", (event) => {
  if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
  const target = event.target;
  if (target instanceof HTMLElement && (target.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(target.tagName))) return;
  const rel = event.key === "ArrowLeft" ? "prev" : event.key === "ArrowRight" ? "next" : null;
  const link = rel && document.querySelector(`a[rel="${rel}"]`);
  if (!link) return;
  event.preventDefault();
  const viewer = document.querySelector("dialog.viewer[open]");
  const url = new URL(link.href);
  if (viewer) url.searchParams.set("fullscreen", "");
  window.location.href = url.href;
});

// "Featured" carousel (F-01): moves every 6 s, pause, previous, next.
for (const carousel of document.querySelectorAll("[data-carousel]")) {
  const slides = [...carousel.querySelectorAll(".carousel__slide")];
  const bars = [...carousel.querySelectorAll(".carousel__bar")];
  const index = carousel.querySelector("[data-carousel-index]");
  const pause = carousel.querySelector("[data-carousel-pause]");
  const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  let current = 0;
  let paused = reduced;
  let timer = null;

  carousel.querySelector(".carousel__controls").hidden = false;
  carousel.querySelector(".carousel__bars").hidden = false;

  const show = (next) => {
    current = (next + slides.length) % slides.length;
    slides.forEach((slide, i) => {
      const active = i === current;
      slide.hidden = !active;
      slide.classList.toggle("is-active", active);
    });
    bars.forEach((bar, i) => {
      bar.classList.toggle("is-done", i < current);
      bar.classList.remove("is-current");
    });
    void bars[current].offsetWidth; // restarts the animation of the bar
    bars[current].classList.add("is-current");
    index.textContent = String(current + 1);
    schedule();
  };
  const schedule = () => {
    clearTimeout(timer);
    if (!paused) timer = setTimeout(() => show(current + 1), 6000);
  };
  const setPaused = (value) => {
    paused = value;
    carousel.classList.toggle("is-paused", paused);
    pause.setAttribute("aria-label", paused ? pause.dataset.labelResume : pause.dataset.labelPause);
    pause.firstElementChild.textContent = paused ? "▶" : "❚❚";
    schedule();
  };

  carousel.querySelector("[data-carousel-prev]").addEventListener("click", () => show(current - 1));
  carousel.querySelector("[data-carousel-next]").addEventListener("click", () => show(current + 1));
  pause.addEventListener("click", () => setPaused(!paused));
  // The carousel stops when the visitor hovers over it or moves through it with the keyboard.
  carousel.addEventListener("focusin", () => clearTimeout(timer));
  carousel.addEventListener("focusout", schedule);
  carousel.addEventListener("mouseenter", () => clearTimeout(timer));
  carousel.addEventListener("mouseleave", schedule);
  setPaused(paused);
  show(0);
}

// Full-screen viewer of the photo page.
const viewer = document.querySelector("dialog.viewer");
if (viewer && typeof viewer.showModal === "function") {
  const image = viewer.querySelector(".viewer__image");
  const open = () => {
    if (!image.src) image.src = image.dataset.src;
    viewer.showModal();
  };
  for (const link of document.querySelectorAll("[data-viewer]")) {
    link.addEventListener("click", (event) => {
      event.preventDefault();
      open();
    });
  }
  viewer.querySelector("[data-viewer-close]").addEventListener("click", () => viewer.close());
  image.addEventListener("click", () => viewer.close());
  if (new URLSearchParams(window.location.search).has("fullscreen")) open();
}
