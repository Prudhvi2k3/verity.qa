// Lightweight client-side shell interactions (sidebar collapse, popovers, search filter, HTMX CSRF).
// Business data and navigation are driven by Go templates and HTMX.
(function () {
  // Attach per-session CSRF token to all HTMX requests.
  document.addEventListener("htmx:configRequest", function (event) {
    var meta = document.querySelector('meta[name="csrf-token"]');
    if (meta && meta.content) {
      event.detail.headers["X-CSRF-Token"] = meta.content;
    }
  });

  // Allow server responses with HX-Trigger: closeModals to dismiss open Bootstrap modals.
  document.addEventListener("closeModals", function () {
    if (!window.bootstrap) return;
    document.querySelectorAll(".modal.show").forEach(function (el) {
      var instance = window.bootstrap.Modal.getInstance(el);
      if (instance) instance.hide();
    });
  });

  document.addEventListener("DOMContentLoaded", function () {
    var sidebar = document.getElementById("app-sidebar");
    var collapseBtn = document.getElementById("sidebar-collapse-btn");
    var expandBtn = document.getElementById("sidebar-expand-btn");

    function setCollapsed(collapsed) {
      if (!sidebar) return;
      sidebar.classList.toggle("is-collapsed", collapsed);
      if (expandBtn) {
        expandBtn.classList.toggle("d-none", !collapsed);
      }
    }

    if (collapseBtn) {
      collapseBtn.addEventListener("click", function () {
        setCollapsed(true);
      });
    }
    if (expandBtn) {
      expandBtn.addEventListener("click", function () {
        setCollapsed(false);
      });
    }

    // Topbar section search dropdown
    var searchInput = document.getElementById("workspace-search");
    var searchClear = document.getElementById("workspace-search-clear");
    var searchResults = document.getElementById("workspace-search-results");
    var searchEmpty = document.getElementById("workspace-search-empty");

    if (searchInput && searchResults) {
      var items = Array.prototype.slice.call(searchResults.querySelectorAll("[data-search-label]"));

      function updateSearch() {
        var query = searchInput.value.trim().toLowerCase();
        if (!query) {
          searchResults.classList.add("d-none");
          if (searchClear) searchClear.classList.add("d-none");
          return;
        }
        if (searchClear) searchClear.classList.remove("d-none");

        var matches = 0;
        items.forEach(function (el) {
          var label = (el.getAttribute("data-search-label") || "").toLowerCase();
          var hit = label.indexOf(query) !== -1;
          el.classList.toggle("d-none", !hit);
          if (hit) matches++;
        });

        if (searchEmpty) {
          searchEmpty.classList.toggle("d-none", matches > 0);
        }
        searchResults.classList.remove("d-none");
      }

      searchInput.addEventListener("input", updateSearch);
      if (searchClear) {
        searchClear.addEventListener("click", function () {
          searchInput.value = "";
          updateSearch();
          searchInput.focus();
        });
      }
    }

    // Notification & profile popovers
    var notifBtn = document.getElementById("notif-toggle-btn");
    var notifPanel = document.getElementById("notif-popover");
    var notifClose = document.getElementById("notif-close-btn");

    if (notifBtn && notifPanel) {
      notifBtn.addEventListener("click", function () {
        notifPanel.classList.toggle("d-none");
      });
    }
    if (notifClose && notifPanel) {
      notifClose.addEventListener("click", function () {
        notifPanel.classList.add("d-none");
      });
    }

    var profileBtn = document.getElementById("profile-toggle-btn");
    var profileMenu = document.getElementById("profile-popover");
    var profileClose = document.getElementById("profile-close-btn");

    if (profileBtn && profileMenu) {
      profileBtn.addEventListener("click", function () {
        profileMenu.classList.toggle("d-none");
      });
    }
    if (profileClose && profileMenu) {
      profileClose.addEventListener("click", function () {
        profileMenu.classList.add("d-none");
      });
    }
  });
})();
