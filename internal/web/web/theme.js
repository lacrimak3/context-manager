"use strict";
try {
  var t = localStorage.getItem("ctm-theme") || "system";
  document.documentElement.dataset.theme = t;
  var dark = t === "dark" || (t === "system" && window.matchMedia("(prefers-color-scheme: dark)").matches);
  document.documentElement.classList.toggle("dark", dark);
} catch (_) {}
