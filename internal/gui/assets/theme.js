// Apply the saved theme and text size (boot.js) before styles first apply.
// A theme requested by the page's address takes precedence. Waiting for
// app.js at the foot of the page let the header paint in the system theme
// and default size first, then change as the page loaded.
(function () {
  var asked = new URLSearchParams(location.search).get("theme");
  var prefs = window.bootPrefs;
  var saved = prefs && prefs.theme;
  var theme = asked || (saved && saved !== "system" ? saved : "");
  if (theme) document.documentElement.dataset.theme = theme;
  if (prefs && prefs.colorblind) document.documentElement.dataset.colorblind = "1";
  if (prefs && prefs.reduceMotion) document.documentElement.dataset.motion = "reduce";
  if (prefs && prefs.noBird) document.documentElement.dataset.bird = "off";
  if (prefs) document.documentElement.style.setProperty("--zoom", prefs.web ? 1 : (prefs.textSize || 100) / 100);
})();

// Settings' Reduce motion (#3813) applies the stylesheets' reduced-motion
// rules, their media set to all and back; calm() in app.js follows it.
// So does the window out of focus: a Routing page left in sight beside the
// app the user works in kept its magpies flying and its live dots pulsing
// at every frame, two cores of a busy machine's for nobody looking at it.
// Back in focus, it moves again. data-motion is "reduce" for either.
(function () {
  var held = [], set = false, away = false, still = false;
  function apply() {
    var on = set || away, root = document.documentElement;
    // written only when it changes: a page that holds still writes nothing
    if (on !== (root.dataset.motion === "reduce")) { if (on) root.dataset.motion = "reduce"; else delete root.dataset.motion; }
    if (on === still) return;
    still = on;
    held.forEach(function (h) { h[0].media.mediaText = h[1]; });
    held = [];
    if (on) for (var i = 0, s = document.styleSheets; i < s.length; i++) for (var j = 0, r = s[i].cssRules; j < r.length; j++)
      if (r[j].media && /reduced-motion: *reduce/.test(r[j].media.mediaText)) held.push([r[j], r[j].media.mediaText]), r[j].media.mediaText = "all";
  }
  window.holdStill = function (on) { set = !!on; apply(); };
  function seen(out) { if (away !== out) { away = out; apply(); } }
  window.addEventListener("blur", function () { seen(true); });
  window.addEventListener("focus", function () { seen(false); });
  // a click or key in the window is the user with it, whatever focus said
  window.addEventListener("pointerdown", function () { seen(false); }, true);
  window.addEventListener("keydown", function () { seen(false); }, true);
})();
