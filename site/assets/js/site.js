(function () {
  var mermaidURL = "https://cdn.jsdelivr.net/npm/mermaid@11.17.2/dist/mermaid.esm.min.mjs";
  var mermaidLib = null;

  function theme() {
    return document.documentElement.getAttribute("data-theme") === "light" ? "light" : "dark";
  }

  function label() {
    return theme() === "dark" ? "Light mode" : "Dark mode";
  }

  function mountToggle() {
    var header = document.querySelector(".site-header .wrapper");
    if (!header || header.querySelector(".theme-toggle")) return;
    var button = document.createElement("button");
    button.type = "button";
    button.className = "theme-toggle";
    button.textContent = label();
    button.setAttribute("aria-pressed", theme() === "dark" ? "true" : "false");
    button.addEventListener("click", function () {
      var next = theme() === "dark" ? "light" : "dark";
      document.documentElement.setAttribute("data-theme", next);
      try {
        localStorage.setItem("contextport-theme", next);
      } catch (err) {}
      button.textContent = label();
      button.setAttribute("aria-pressed", next === "dark" ? "true" : "false");
      renderDiagrams();
    });
    header.appendChild(button);
  }

  function mountDiagrams() {
    var blocks = document.querySelectorAll("pre > code.language-mermaid");
    Array.prototype.forEach.call(blocks, function (code) {
      var source = code.textContent.replace(/^\n/, "").replace(/\s+$/, "");
      var diagram = document.createElement("div");
      diagram.className = "mermaid diagram-fallback";
      diagram.dataset.source = source;
      diagram.textContent = source;
      code.parentNode.replaceWith(diagram);
    });
  }

  function markFallback() {
    Array.prototype.forEach.call(document.querySelectorAll(".mermaid"), function (node) {
      node.classList.add("diagram-fallback");
      if (node.dataset.source) node.textContent = node.dataset.source;
    });
  }

  function renderDiagrams() {
    var nodes = Array.prototype.slice.call(document.querySelectorAll(".mermaid"));
    if (!nodes.length || !mermaidLib) {
      markFallback();
      return Promise.resolve();
    }
    mermaidLib.initialize({
      startOnLoad: false,
      securityLevel: "strict",
      theme: theme() === "dark" ? "dark" : "default",
    });
    nodes.forEach(function (node) {
      node.removeAttribute("data-processed");
      node.textContent = node.dataset.source || node.textContent;
    });
    return mermaidLib.run({ nodes: nodes }).then(function () {
      nodes.forEach(function (node) {
        node.classList.remove("diagram-fallback");
      });
    }).catch(function () {
      markFallback();
    });
  }

  function boot() {
    mountToggle();
    mountDiagrams();
    import(mermaidURL).then(function (mod) {
      mermaidLib = mod.default;
      return renderDiagrams();
    }).catch(function () {
      markFallback();
    });
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", boot);
  } else {
    boot();
  }
})();
