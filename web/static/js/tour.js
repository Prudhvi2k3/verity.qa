// Joyride-style Guided Spotlight Tour for Verity QA.
// Highlights specific UI elements with a dimmed backdrop and anchored tooltip,
// persisting step state across page navigations via localStorage.
(function () {
  var STORAGE_STEP = "verity_tour_step";
  var STORAGE_DONE = "verity_tour_done";

  var metaBP = document.querySelector('meta[name="base-path"]');
  var BASE_PATH = metaBP ? metaBP.getAttribute("content") : (window.location.pathname.indexOf("/verity") === 0 ? "/verity" : "");
  function withBase(p) {
    return BASE_PATH ? BASE_PATH + p : p;
  }

  var steps = [
    {
      path: withBase("/"),
      selector: ".v-metrics-grid",
      placement: "bottom",
      title: "Portfolio KPIs",
      body: "Track your live accessible projects, active testing cycles, reusable test cases, and open defects at a glance."
    },
    {
      path: withBase("/"),
      selector: ".v-grid-health",
      placement: "top",
      title: "Execution health & defect risk",
      body: "Monitor 7-day Pass/Fail/Blocked trends alongside open defects broken down by severity."
    },
    {
      path: withBase("/"),
      selector: "#global-search-open-btn",
      placement: "bottom",
      title: "Quick workspace jump",
      body: "Click here (or press ⌘K / Ctrl+K) to jump straight to any section—Projects, Library, Executions, Defects, Traceability, or Releases."
    },
    {
      path: withBase("/projects"),
      selector: ".v-page-header",
      placement: "bottom",
      title: "Projects & team permissions",
      body: "Create software projects, assign team members with project-level roles, and archive or restore projects anytime."
    },
    {
      path: withBase("/library"),
      selector: ".v-page-header",
      placement: "bottom",
      title: "Reusable test case library",
      body: "Maintain versioned test cases (v1, v2...) shared across projects. Revising a case never alters historical test runs."
    },
    {
      path: withBase("/executions"),
      selector: ".v-page-header",
      placement: "bottom",
      title: "Testing instances & runs",
      body: "Create testing cycles, pull in pinned library test cases, assign QA engineers, record Pass/Fail/Blocked runs, and upload evidence."
    },
    {
      path: withBase("/defects"),
      selector: ".v-page-header",
      placement: "bottom",
      title: "Defect tracking",
      body: "Log BUG-XXXX issues linked to failed test runs and test cases, attach screenshots/logs, and track resolution."
    },
    {
      path: withBase("/traceability"),
      selector: ".v-page-header",
      placement: "bottom",
      title: "Requirements traceability",
      body: "Map product requirements (REQ-XXX) to test cases, monitor latest execution results, and spot uncovered gaps."
    },
    {
      path: withBase("/releases"),
      selector: ".v-page-header",
      placement: "bottom",
      title: "Release readiness gates",
      body: "Automatically evaluate release readiness from 100% test completion and zero unresolved Critical/High defects."
    },
    {
      path: withBase("/import"),
      selector: ".v-page-header",
      placement: "bottom",
      title: "Bulk import & Excel integration",
      body: "Onboard 20+ projects, 30+ users, and 100+ executions via CSV/Excel, or import/export 12-sheet QA workbooks."
    }
  ];

  var activeIdx = -1;

  function getStoredStep() {
    var raw = localStorage.getItem(STORAGE_STEP);
    if (raw === null) return -1;
    var idx = parseInt(raw, 10);
    return isNaN(idx) ? -1 : idx;
  }

  function cleanup() {
    ["v-tour-backdrop", "v-tour-spotlight", "v-tour-card"].forEach(function (id) {
      var el = document.getElementById(id);
      if (el) el.remove();
    });
  }

  function finishTour() {
    activeIdx = -1;
    localStorage.removeItem(STORAGE_STEP);
    localStorage.setItem(STORAGE_DONE, "1");
    cleanup();
  }

  function goToStep(idx) {
    if (idx < 0 || idx >= steps.length) {
      finishTour();
      return;
    }
    localStorage.setItem(STORAGE_STEP, String(idx));
    var step = steps[idx];
    if (window.location.pathname !== step.path) {
      window.location.href = step.path;
      return;
    }
    activeIdx = idx;
    renderStep(idx);
  }

  function positionElements(target, card, spotlight, preferredPlacement) {
    var pad = 6;
    var rect = target.getBoundingClientRect();
    var vw = window.innerWidth;
    var vh = window.innerHeight;

    spotlight.style.top = Math.max(4, rect.top - pad) + "px";
    spotlight.style.left = Math.max(4, rect.left - pad) + "px";
    spotlight.style.width = Math.min(vw - 8, rect.width + pad * 2) + "px";
    spotlight.style.height = Math.min(vh - 8, rect.height + pad * 2) + "px";

    var cardRect = card.getBoundingClientRect();
    var gap = 14;
    var top = rect.bottom + gap;
    var left = rect.left;

    if (preferredPlacement === "top" && rect.top - cardRect.height - gap > 12) {
      top = rect.top - cardRect.height - gap;
    } else if (top + cardRect.height > vh - 12) {
      if (rect.top - cardRect.height - gap > 12) {
        top = rect.top - cardRect.height - gap;
      } else {
        top = Math.max(12, vh - cardRect.height - 16);
      }
    }

    if (left + cardRect.width > vw - 12) {
      left = vw - cardRect.width - 12;
    }
    if (left < 12) left = 12;

    card.style.top = top + "px";
    card.style.left = left + "px";
  }

  function renderStep(idx) {
    cleanup();
    var step = steps[idx];
    if (!step) return;

    var target = document.querySelector(step.selector) || document.getElementById("main-content") || document.body;
    target.scrollIntoView({ behavior: "smooth", block: "center" });

    var backdrop = document.createElement("div");
    backdrop.id = "v-tour-backdrop";
    backdrop.className = "v-tour-backdrop";
    backdrop.addEventListener("click", finishTour);

    var spotlight = document.createElement("div");
    spotlight.id = "v-tour-spotlight";
    spotlight.className = "v-tour-spotlight";

    var card = document.createElement("aside");
    card.id = "v-tour-card";
    card.className = "v-tour-card";
    card.setAttribute("role", "dialog");
    card.setAttribute("aria-label", "Verity QA Guided Tour");

    var isLast = idx === steps.length - 1;
    card.innerHTML =
      '<div class="d-flex align-items-center justify-content-between mb-2">' +
        '<span class="v-eyebrow mb-0">Step ' + (idx + 1) + " of " + steps.length + "</span>" +
        '<button type="button" id="v-tour-close" class="v-icon-btn p-0" aria-label="Close tour" style="font-size:12px;">✕</button>' +
      "</div>" +
      '<h3 class="mb-1 fw-semibold" style="font-size:14px;">' + step.title + "</h3>" +
      '<p class="mb-3" style="font-size:12px;line-height:1.5;color:var(--muted-foreground);">' + step.body + "</p>" +
      '<div class="d-flex align-items-center justify-content-between gap-2">' +
        '<button type="button" id="v-tour-skip" class="btn btn-link p-0" style="font-size:11px;color:var(--muted-foreground);text-decoration:none;">Skip</button>' +
        '<div class="d-flex align-items-center gap-2">' +
          (idx > 0 ? '<button type="button" id="v-tour-prev" class="v-btn-outline-sm" style="height:28px;padding:0 10px;">Back</button>' : "") +
          '<button type="button" id="v-tour-next" class="v-btn-primary-sm" style="height:28px;padding:0 12px;">' + (isLast ? "Finish" : "Next") + "</button>" +
        "</div>" +
      "</div>";

    document.body.appendChild(backdrop);
    document.body.appendChild(spotlight);
    document.body.appendChild(card);

    requestAnimationFrame(function () {
      positionElements(target, card, spotlight, step.placement);
    });

    document.getElementById("v-tour-close").addEventListener("click", finishTour);
    document.getElementById("v-tour-skip").addEventListener("click", finishTour);
    var prevBtn = document.getElementById("v-tour-prev");
    if (prevBtn) {
      prevBtn.addEventListener("click", function () { goToStep(idx - 1); });
    }
    document.getElementById("v-tour-next").addEventListener("click", function () {
      if (isLast) finishTour(); else goToStep(idx + 1);
    });
  }

  window.addEventListener("resize", function () {
    if (activeIdx < 0) return;
    var step = steps[activeIdx];
    var target = document.querySelector(step.selector);
    var card = document.getElementById("v-tour-card");
    var spotlight = document.getElementById("v-tour-spotlight");
    if (target && card && spotlight) {
      positionElements(target, card, spotlight, step.placement);
    }
  });

  document.addEventListener("keydown", function (e) {
    if (e.key === "Escape" && activeIdx >= 0) {
      finishTour();
    }
  });

  document.addEventListener("DOMContentLoaded", function () {
    var trigger = document.getElementById("start-tour-btn");
    if (trigger) {
      trigger.addEventListener("click", function () {
        localStorage.removeItem(STORAGE_DONE);
        goToStep(0);
      });
    }

    var stored = getStoredStep();
    if (stored >= 0) {
      activeIdx = stored;
      renderStep(stored);
    } else if (!localStorage.getItem(STORAGE_DONE) && window.location.pathname === withBase("/")) {
      goToStep(0);
    }
  });
})();
