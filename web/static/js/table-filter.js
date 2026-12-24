(function () {
  function cellText(cell) {
    if (!cell) return "";
    var sel = cell.querySelector("select");
    if (sel && sel.selectedIndex >= 0) {
      return (sel.options[sel.selectedIndex].textContent || "").trim().toLowerCase();
    }
    return (cell.textContent || "").trim().toLowerCase();
  }

  function applyFilter(scope) {
    if (!scope) return;
    var searchEl = scope.querySelector("[data-filter-search]");
    var query = searchEl ? (searchEl.value || "").trim().toLowerCase() : "";
    var colFilters = scope.querySelectorAll("[data-filter-col]");

    var rows = scope.querySelectorAll("tbody tr");
    var items = rows.length > 0 ? rows : scope.querySelectorAll("[data-filter-item]");
    var visible = 0;
    var total = 0;

    items.forEach(function (item) {
      if (item.tagName === "TR" && item.querySelector("td[colspan]")) {
        return;
      }
      total++;

      var show = true;
      if (query) {
        var rowTxt = (item.textContent || "").toLowerCase();
        if (rowTxt.indexOf(query) === -1) {
          show = false;
        }
      }

      if (show && colFilters.length > 0) {
        colFilters.forEach(function (flt) {
          if (!show) return;
          var val = (flt.value || "").trim().toLowerCase();
          if (!val) return;
          var colAttr = flt.getAttribute("data-filter-col");
          if (item.tagName === "TR" && colAttr !== "all") {
            var idx = parseInt(colAttr, 10);
            var txt = cellText(item.children[idx]);
            if (txt.indexOf(val) === -1) {
              show = false;
            }
          } else {
            var txtAll = (item.textContent || "").toLowerCase();
            if (txtAll.indexOf(val) === -1) {
              show = false;
            }
          }
        });
      }

      item.style.display = show ? "" : "none";
      if (show) visible++;
    });

    var countEl = scope.querySelector("[data-filter-count]");
    if (countEl) {
      countEl.textContent = visible + " / " + total + " shown";
    }
  }

  function onFilterEvent(e) {
    var target = e.target;
    if (!target || (!target.hasAttribute("data-filter-search") && !target.hasAttribute("data-filter-col"))) {
      return;
    }
    var scope = target.closest("[data-filter-scope]");
    if (scope) {
      applyFilter(scope);
    }
  }

  document.addEventListener("input", onFilterEvent);
  document.addEventListener("change", onFilterEvent);
})();
