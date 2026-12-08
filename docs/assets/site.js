(() => {
  const toggle = document.querySelector(".nav-toggle");
  const nav = document.getElementById("docs-nav");
  const mobile = window.matchMedia("(max-width: 62rem)");

  function updateNavigation() {
    toggle.hidden = !mobile.matches;
    nav.hidden = mobile.matches;
    toggle.setAttribute("aria-expanded", String(!nav.hidden));
  }

  toggle.addEventListener("click", () => {
    nav.hidden = !nav.hidden;
    toggle.setAttribute("aria-expanded", String(!nav.hidden));
  });
  mobile.addEventListener("change", updateNavigation);
  updateNavigation();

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
