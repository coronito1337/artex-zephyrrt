/**
 * Boot script that applies the saved theme (dark by default, light optional)
 * before hydration so the first paint never flashes the wrong theme.
 * Kept fully static: no server actions or next/headers.
 */
import { PREFERENCE_DEFAULTS } from "@/lib/preferences/preferences-config";

export function ThemeBootScript() {
  const defaults = JSON.stringify({ theme_mode: PREFERENCE_DEFAULTS.theme_mode });

  const code = `
    (function () {
      try {
        var root = document.documentElement;
        var DEFAULTS = ${defaults};
        var mode = DEFAULTS.theme_mode;
        var match = document.cookie.split("; ").find(function(c) {
          return c.indexOf("theme_mode=") === 0;
        });
        if (match) {
          var saved = match.slice("theme_mode=".length);
          if (saved === "dark" || saved === "light") mode = saved;
        }
        root.classList.toggle("dark", mode === "dark");
        root.setAttribute("data-theme-mode", mode);
        root.style.colorScheme = mode;
      } catch (e) {
        console.warn("ThemeBootScript error:", e);
      }
    })();
  `;

  /* biome-ignore lint/security/noDangerouslySetInnerHtml: required for pre-hydration boot script */
  return <script dangerouslySetInnerHTML={{ __html: code }} />;
}
