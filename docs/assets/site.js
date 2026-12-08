(() => {
  const toggle = document.querySelector(".nav-toggle");
  const nav = document.getElementById("docs-nav");
  const mobile = window.matchMedia("(max-width: 62rem)");

  function updateNavigation() {
    const focusedLink = nav.contains(document.activeElement);
    toggle.hidden = !mobile.matches;
    nav.hidden = mobile.matches;
    toggle.setAttribute("aria-expanded", String(!nav.hidden));
    if (nav.hidden && focusedLink) toggle.focus();
  }

  if (toggle && nav) {
    toggle.addEventListener("click", () => {
      nav.hidden = !nav.hidden;
      toggle.setAttribute("aria-expanded", String(!nav.hidden));
    });
    nav.addEventListener("keydown", (event) => {
      if (event.key === "Escape" && mobile.matches) {
        nav.hidden = true;
        toggle.setAttribute("aria-expanded", "false");
        toggle.focus();
      }
    });
    mobile.addEventListener("change", updateNavigation);
    updateNavigation();
  }

  const toc = document.querySelector(".page-toc");
  const headings = document.querySelectorAll("main h2[id]");
  if (toc && headings.length > 1) {
    const list = toc.querySelector("ul");
    headings.forEach((heading) => {
      const item = document.createElement("li");
      const link = document.createElement("a");
      link.href = `#${heading.id}`;
      link.textContent = heading.textContent;
      item.append(link);
      list.append(item);
    });
    toc.hidden = false;
  }

  document.querySelectorAll("main h2[id], main h3[id]").forEach((heading) => {
    const link = document.createElement("a");
    link.className = "heading-link";
    link.href = `#${heading.id}`;
    link.setAttribute("aria-label", `Link to section: ${heading.textContent}`);
    link.textContent = "#";
    heading.append(" ", link);
  });

  if (navigator.clipboard && window.isSecureContext) {
    const feedback = document.createElement("span");
    feedback.className = "sr-only";
    feedback.setAttribute("role", "status");
    document.body.append(feedback);

    document.querySelectorAll("main pre").forEach((pre) => {
      const code = pre.querySelector("code");
      if (!code || pre.closest(".no-copy")) return;
      const language = pre.closest('[class*="language-"]') || code;
      // Only explicitly marked commands/configuration, not output or diagrams.
      if (!/\blanguage-(bash|sh|json|ini)\b/.test(language.className)) return;

      const wrapper = document.createElement("div");
      wrapper.className = "code-block";
      pre.before(wrapper);
      wrapper.append(pre);
      const button = document.createElement("button");
      button.className = "copy-button";
      button.type = "button";
      button.textContent = "Copy";
      button.setAttribute("aria-label", "Copy code");
      wrapper.prepend(button);
      button.addEventListener("click", async () => {
        feedback.textContent = "";
        try {
          await navigator.clipboard.writeText(code.textContent);
          button.textContent = "Copied";
          feedback.textContent = "Code copied to clipboard.";
        } catch {
          button.textContent = "Copy failed";
          feedback.textContent = "Copy unavailable. Select and copy the code manually.";
        }
      });
    });
  }

  // Make overflowing code and tables reachable by keyboard without adding
  // unnecessary tab stops when their contents fit.
  const scrollRegions = document.querySelectorAll("main pre, main table");
  function updateScrollRegions() {
    scrollRegions.forEach((region) => {
      if (region.scrollWidth > region.clientWidth) {
        region.setAttribute("tabindex", "0");
      } else {
        region.removeAttribute("tabindex");
      }
    });
  }
  window.addEventListener("resize", updateScrollRegions);
  updateScrollRegions();
})();
